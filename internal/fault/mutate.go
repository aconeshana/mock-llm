package fault

import (
	"fmt"

	"gateway/mock-llm/internal/directive"
	"gateway/mock-llm/internal/protocol"
	"gateway/mock-llm/internal/sse"
)

// ApplyFrameMutations applies logical SSE frame-level anomalies prior to wire encoding and slicing.
func ApplyFrameMutations(frames []sse.Frame, d *directive.Directive) []sse.Frame {
	// Fault 1: Keep-alive comment & ping flood interleaved before/between frames.
	if d.Has("sse_keepalive_flood") {
		mutated := make([]sse.Frame, 0, len(frames)*3)
		for i, f := range frames {
			mutated = append(mutated, sse.Frame{Comment: fmt.Sprintf("keep-alive-%d", i)})
			if d.Protocol == directive.ProtoAnthropic {
				mutated = append(mutated, sse.Frame{Event: "ping", Data: `{"type":"ping"}`})
			}
			mutated = append(mutated, f)
		}
		frames = mutated
	}

	// Fault 2: Oversized SSE event injected mid-stream (tests bounded buffer RESYNC recovery).
	if d.Has("sse_oversized_event") && len(frames) >= 2 {
		oversizedBytes := d.IntParam("oversized_bytes", 70000)
		oversized := protocol.BuildOversizedFrame(d.Protocol, oversizedBytes)
		insertAt := 1
		if len(frames) > 2 {
			insertAt = 2
		}
		frames = append(frames[:insertAt], append([]sse.Frame{oversized}, frames[insertAt:]...)...)
	}

	// Fault 3: Corrupt JSON SSE frame injected after first content frame.
	if d.Has("sse_corrupt_chunk") && len(frames) >= 2 {
		corrupt := sse.Frame{RawLine: "data: {\"id\":\"corrupt_chunk\",\"choices\":[{\"delta\":BROKEN_JSON\n\n"}
		insertAt := 1
		if len(frames) > 2 {
			insertAt = 2
		}
		frames = append(frames[:insertAt], append([]sse.Frame{corrupt}, frames[insertAt:]...)...)
	}

	// Fault 4: Mid-stream error event after N logical frames (truncates remainder and appends error frame).
	if d.Has("sse_mid_error") {
		afterChunks := d.IntParam("after_chunks", 2)
		if afterChunks < 0 {
			afterChunks = 0
		}
		if afterChunks > len(frames) {
			afterChunks = len(frames)
		}
		errFrame := protocol.BuildMidStreamErrorFrame(d.Protocol)
		truncated := make([]sse.Frame, 0, afterChunks+1)
		truncated = append(truncated, frames[:afterChunks]...)
		truncated = append(truncated, errFrame)
		return truncated
	}

	// Fault 5: Out-of-order / duplicate terminal event.
	if d.Has("sse_out_of_order") && len(frames) >= 2 {
		last := frames[len(frames)-1]
		trailing := sse.Frame{Data: `{"late_trailing_delta":"out_of_order_after_done"}`}
		frames = append(frames, trailing, last)
	}

	// Fault 6: Missing terminal [DONE] / message_stop / response.completed.
	if d.Has("sse_missing_done") && len(frames) > 0 {
		trimmed := make([]sse.Frame, 0, len(frames))
		for _, f := range frames {
			if f.IsDone && (f.Data == "[DONE]" || f.Event == "message_stop" || f.Event == "response.completed") {
				continue
			}
			trimmed = append(trimmed, f)
		}
		frames = trimmed
	}

	return frames
}
