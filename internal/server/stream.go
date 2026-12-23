package server

import (
	"bytes"
	"net"
	"net/http"
	"strconv"
	"time"

	"gateway/mock-llm/internal/directive"
	"gateway/mock-llm/internal/fault"
	"gateway/mock-llm/internal/protocol"
	"gateway/mock-llm/internal/sse"
)

// streamResponse writes the streaming response for P1..P4, applying frame mutations,
// EOL encoding, transport chunk slicing, and mid-stream TCP/timing faults in a composable pipeline.
func streamResponse(w http.ResponseWriter, r *http.Request, d *directive.Directive) (status int, note string, trace *sse.StreamTrace) {
	frames := protocol.BuildStreamFrames(d, sse.HasSlicingDirective(d))
	return streamCustomFrames(w, r, d, frames, nil, "")
}

// streamCustomFrames streams either synthetic frames or recorded cassette SSE frames through the
// full SSE mutation, EOL, and chunk-slicing pipeline.
func streamCustomFrames(
	w http.ResponseWriter,
	r *http.Request,
	d *directive.Directive,
	frames []sse.Frame,
	extraHeaders map[string]string,
	noteOverride string,
) (status int, note string, trace *sse.StreamTrace) {
	chunkDelay := time.Duration(d.IntParam("chunk_delay_ms", 0)) * time.Millisecond
	sliceCfg := sse.ResolveConfig(d)

	// Bedrock Binary EventStream framing mode (also supports transport chunk slicing).
	if d.BedrockBinary || d.Has("bedrock_eventstream") {
		return streamBedrockBinary(w, r, frames, d, sliceCfg, chunkDelay)
	}

	// Stage 1: Frame-level mutations (all composable with transport slicing).
	frames = fault.ApplyFrameMutations(frames, d)

	// Stage 2: Wire encoding (LF / CRLF / mixed + optional EOF unterminated tail).
	perFrame, fullWire := sse.RenderFrames(frames, sliceCfg)

	// Stage 3: Transport chunk slicing (frame / fixed / lines / coalesced / utf8).
	chunks := sse.SliceWireBytes(perFrame, fullWire, sliceCfg)

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	for hk, hv := range extraHeaders {
		w.Header().Set(hk, hv)
	}
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Mock-Protocol", string(d.Protocol))
	w.Header().Set("X-Mock-Scenario", d.PrimaryScenario())
	w.Header().Set("X-Mock-Slice-Mode", string(sliceCfg.Mode))
	w.Header().Set("X-Mock-EOL-Mode", string(sliceCfg.EOL))
	w.Header().Set("X-Mock-Wire-Bytes", strconv.Itoa(len(fullWire)))
	w.Header().Set("X-Mock-Chunk-Count", strconv.Itoa(len(chunks)))
	w.WriteHeader(http.StatusOK)

	// Stage 4: Transport delivery with optional mid-stream stall or TCP RST.
	note, emittedSizes := deliverChunks(w, r, chunks, d, chunkDelay)
	if noteOverride != "" && note == d.PrimaryScenario() {
		note = noteOverride
	}
	trace = sse.BuildTrace(sliceCfg, len(fullWire), emittedSizes)
	return http.StatusOK, note, trace
}

func streamBedrockBinary(w http.ResponseWriter, r *http.Request, frames []sse.Frame, d *directive.Directive, sliceCfg sse.SliceConfig, delay time.Duration) (int, string, *sse.StreamTrace) {
	perFrame := make([][]byte, 0, len(frames))
	var full bytes.Buffer
	for _, f := range frames {
		binFrame := protocol.EncodeBedrockEventStreamFrame([]byte(f.Data))
		perFrame = append(perFrame, binFrame)
		full.Write(binFrame)
	}
	fullBytes := full.Bytes()
	chunks := sse.SliceWireBytes(perFrame, fullBytes, sliceCfg)

	w.Header().Set("Content-Type", "application/vnd.amazon.eventstream")
	w.Header().Set("X-Mock-Protocol", "P3_BEDROCK_EVENTSTREAM")
	w.Header().Set("X-Mock-Slice-Mode", string(sliceCfg.Mode))
	w.Header().Set("X-Mock-Wire-Bytes", strconv.Itoa(len(fullBytes)))
	w.Header().Set("X-Mock-Chunk-Count", strconv.Itoa(len(chunks)))
	w.WriteHeader(http.StatusOK)

	note, emittedSizes := deliverChunks(w, r, chunks, d, delay)
	if note == "sse_tcp_reset" {
		note = "bedrock_tcp_reset"
	} else if note == d.PrimaryScenario() {
		note = "bedrock_eventstream"
	}
	trace := sse.BuildTrace(sliceCfg, len(fullBytes), emittedSizes)
	return http.StatusOK, note, trace
}

func deliverChunks(w http.ResponseWriter, r *http.Request, chunks [][]byte, d *directive.Directive, chunkDelay time.Duration) (note string, emittedSizes []int) {
	flusher, _ := w.(http.Flusher)
	flush := func() {
		if flusher != nil {
			flusher.Flush()
		}
	}
	flush()

	afterChunks := d.IntParam("after_chunks", 2)
	resetAfterBytes := d.IntParam("reset_after_bytes", -1)
	stallAfter := d.IntParam("stall_after_chunk", 1)
	stallMs := d.IntParam("delay_ms", 600)

	emittedSizes = make([]int, 0, len(chunks))
	emittedBytes := 0

	for i, chunk := range chunks {
		select {
		case <-r.Context().Done():
			return "client_disconnected", emittedSizes
		default:
		}

		// Abrupt TCP RST by chunk count (when reset_after_bytes is not specified).
		if d.Has("sse_tcp_reset") && resetAfterBytes < 0 && i == afterChunks {
			hijackAndResetTCP(w)
			return "sse_tcp_reset", emittedSizes
		}

		// Mid-stream idle stall.
		if d.Has("sse_stall") && i == stallAfter {
			select {
			case <-time.After(time.Duration(stallMs) * time.Millisecond):
			case <-r.Context().Done():
				return "client_timeout_during_sse_stall", emittedSizes
			}
		}

		// Abrupt TCP RST by exact byte offset (can slice mid-chunk before sending RST).
		if d.Has("sse_tcp_reset") && resetAfterBytes >= 0 && emittedBytes+len(chunk) >= resetAfterBytes {
			remain := resetAfterBytes - emittedBytes
			if remain > 0 {
				_, _ = w.Write(chunk[:remain])
				flush()
				emittedSizes = append(emittedSizes, remain)
			}
			hijackAndResetTCP(w)
			return "sse_tcp_reset", emittedSizes
		}

		_, _ = w.Write(chunk)
		flush()
		emittedSizes = append(emittedSizes, len(chunk))
		emittedBytes += len(chunk)

		if chunkDelay > 0 {
			select {
			case <-time.After(chunkDelay):
			case <-r.Context().Done():
				return "client_disconnected", emittedSizes
			}
		}
	}

	if d.Has("sse_mid_error") {
		return "sse_mid_error", emittedSizes
	}
	return d.PrimaryScenario(), emittedSizes
}

func hijackAndResetTCP(w http.ResponseWriter) {
	hj, ok := w.(http.Hijacker)
	if !ok {
		return
	}
	conn, _, err := hj.Hijack()
	if err != nil || conn == nil {
		return
	}
	// SetLinger(0) forces kernel to send TCP RST instead of graceful FIN.
	if tcpConn, ok := conn.(*net.TCPConn); ok {
		_ = tcpConn.SetLinger(0)
	}
	_ = conn.Close()
}
