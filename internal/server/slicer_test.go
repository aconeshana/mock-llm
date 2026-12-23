package server_test

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"gateway/mock-llm/internal/server"
	"gateway/mock-llm/internal/sse"
)

// readRawHTTPChunked sends a raw HTTP/1.1 POST over TCP and parses the wire-level
// Transfer-Encoding: chunked frames individually so tests prove real HTTP chunk boundaries
// rather than relying on net/http's transparent reassembly.
func readRawHTTPChunked(t *testing.T, serverURL, path, body string) (headers http.Header, chunks [][]byte, wireBody []byte) {
	t.Helper()
	u, err := url.Parse(serverURL)
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	conn, err := net.Dial("tcp", u.Host)
	if err != nil {
		t.Fatalf("dial %s: %v", u.Host, err)
	}
	defer conn.Close()

	reqStr := fmt.Sprintf(
		"POST %s HTTP/1.1\r\nHost: %s\r\nContent-Type: application/json\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s",
		path, u.Host, len(body), body,
	)
	if _, err := io.WriteString(conn, reqStr); err != nil {
		t.Fatalf("write raw request: %v", err)
	}

	br := bufio.NewReader(conn)
	statusLine, err := br.ReadString('\n')
	if err != nil {
		t.Fatalf("read status line: %v", err)
	}
	if !strings.Contains(statusLine, "200") {
		t.Fatalf("expected HTTP 200, got %q", statusLine)
	}

	headers = make(http.Header)
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatalf("read header line: %v", err)
		}
		trimmed := strings.TrimRight(line, "\r\n")
		if trimmed == "" {
			break
		}
		if k, v, ok := strings.Cut(trimmed, ":"); ok {
			headers.Add(strings.TrimSpace(k), strings.TrimSpace(v))
		}
	}

	if !strings.EqualFold(headers.Get("Transfer-Encoding"), "chunked") {
		t.Fatalf("expected Transfer-Encoding: chunked, got %q", headers.Get("Transfer-Encoding"))
	}

	var combined bytes.Buffer
	for {
		sizeLine, err := br.ReadString('\n')
		if err != nil {
			t.Fatalf("read chunk size: %v", err)
		}
		hexSize := strings.TrimSpace(strings.Split(sizeLine, ";")[0])
		n, err := strconv.ParseInt(hexSize, 16, 64)
		if err != nil {
			t.Fatalf("parse hex chunk size %q: %v", hexSize, err)
		}
		if n == 0 {
			// Consume trailing CRLF
			_, _ = br.ReadString('\n')
			break
		}
		buf := make([]byte, n)
		if _, err := io.ReadFull(br, buf); err != nil {
			t.Fatalf("read chunk payload (%d bytes): %v", n, err)
		}
		crlf := make([]byte, 2)
		if _, err := io.ReadFull(br, crlf); err != nil {
			t.Fatalf("read chunk trailing CRLF: %v", err)
		}
		chunks = append(chunks, buf)
		combined.Write(buf)
	}
	return headers, chunks, combined.Bytes()
}

func TestStreamSlicingHalfPacketAndUTF8WireChunks(t *testing.T) {
	ts := startTestServer(t)

	// 1. Fixed-width half-packet slicing (split_bytes=7) on Anthropic Messages
	hdrs, chunks, wire := readRawHTTPChunked(t, ts.URL, "/v1/messages", `{
		"model": "claude-sonnet-4-5",
		"stream": true,
		"messages": [{"role": "user", "content": "[mock:sse_half_packet,split_bytes=7]"}]
	}`)
	if hdrs.Get("X-Mock-Slice-Mode") != "fixed" {
		t.Fatalf("expected X-Mock-Slice-Mode=fixed, got %q", hdrs.Get("X-Mock-Slice-Mode"))
	}
	if len(chunks) < 10 {
		t.Fatalf("expected >=10 fixed-size chunks, got %d", len(chunks))
	}
	for i := 0; i < len(chunks)-1; i++ {
		if len(chunks[i]) != 7 {
			t.Fatalf("chunk[%d] len=%d, want 7", i, len(chunks[i]))
		}
	}
	if !utf8.Valid(wire) || !strings.Contains(string(wire), "你好，网关流式半包") || !strings.Contains(string(wire), "😀🚀") {
		t.Fatalf("reassembled half-packet stream corrupted or missing CJK/emoji: %q", string(wire))
	}

	// 2. Dedicated multi-byte UTF-8 boundary slicing on OpenAI Responses
	hdrs2, chunks2, wire2 := readRawHTTPChunked(t, ts.URL, "/v1/responses", `{
		"model": "gpt-5",
		"stream": true,
		"input": "[mock:sse_utf8_split]"
	}`)
	if hdrs2.Get("X-Mock-Slice-Mode") != "utf8" {
		t.Fatalf("expected X-Mock-Slice-Mode=utf8, got %q", hdrs2.Get("X-Mock-Slice-Mode"))
	}
	sawSplitUTF8 := false
	for _, c := range chunks2 {
		if !utf8.Valid(c) {
			sawSplitUTF8 = true
			break
		}
	}
	if !sawSplitUTF8 {
		t.Fatalf("expected at least one wire chunk cut mid-UTF-8 rune (got %d chunks)", len(chunks2))
	}
	if !utf8.Valid(wire2) || !strings.Contains(string(wire2), "😀🚀") {
		t.Fatalf("Responses UTF-8 split stream invalid or missing emoji after reassembly: %q", string(wire2))
	}
}

func TestStreamSlicingEOLVariantsAndEOFUnterminated(t *testing.T) {
	ts := startTestServer(t)

	// 1. CRLF (\r\n\r\n) line endings
	hdrs, _, crlfWire := readRawHTTPChunked(t, ts.URL, "/v1/messages", `{
		"model": "claude-sonnet-4-5",
		"stream": true,
		"messages": [{"role": "user", "content": "[mock:sse_crlf]"}]
	}`)
	if hdrs.Get("X-Mock-EOL-Mode") != "crlf" {
		t.Fatalf("expected X-Mock-EOL-Mode=crlf, got %q", hdrs.Get("X-Mock-EOL-Mode"))
	}
	if !utf8.Valid(crlfWire) || !strings.Contains(string(crlfWire), "\r\n\r\n") || !strings.Contains(string(crlfWire), "😀🚀") {
		t.Fatalf("reassembled CRLF stream invalid: %q", string(crlfWire))
	}

	// 2. Mixed EOL rotates \n\n, \r\n\r\n, \n\r\n, \r\n\n
	hdrsMix, _, mixedWire := readRawHTTPChunked(t, ts.URL, "/v1/messages", `{
		"model": "claude-sonnet-4-5",
		"stream": true,
		"messages": [{"role": "user", "content": "[mock:sse_mixed_eol]"}]
	}`)
	if hdrsMix.Get("X-Mock-EOL-Mode") != "mixed" {
		t.Fatalf("expected X-Mock-EOL-Mode=mixed, got %q", hdrsMix.Get("X-Mock-EOL-Mode"))
	}
	for _, delim := range []string{"\n\n", "\r\n\r\n", "\n\r\n", "\r\n\n"} {
		if !strings.Contains(string(mixedWire), delim) {
			t.Fatalf("mixed EOL stream missing delimiter %q", delim)
		}
	}

	// 3. EOF unterminated final event (closes directly after data: [DONE] with no trailing newline)
	_, _, eofWire := readRawHTTPChunked(t, ts.URL, "/v1/chat/completions", `{
		"model": "gpt-4o",
		"stream": true,
		"messages": [{"role": "user", "content": "[mock:sse_eof_unterminated]"}]
	}`)
	if strings.HasSuffix(string(eofWire), "\r") || strings.HasSuffix(string(eofWire), "\n") {
		t.Fatalf("eof_unterminated stream should not end with trailing delimiter: %q", string(eofWire[len(eofWire)-10:]))
	}
	if !strings.HasSuffix(string(eofWire), "data: [DONE]") {
		t.Fatalf("expected unterminated tail 'data: [DONE]', got suffix %q", string(eofWire[len(eofWire)-20:]))
	}
}

func TestStreamSlicingLinesCoalescedAndOversizedResync(t *testing.T) {
	ts := startTestServer(t)

	// 1. Lines mode: each chunk ends with newline and has no internal newline
	_, lineChunks, _ := readRawHTTPChunked(t, ts.URL, "/v1/messages", `{
		"model": "claude-sonnet-4-5",
		"stream": true,
		"messages": [{"role": "user", "content": "[mock:sse_lines]"}]
	}`)
	if len(lineChunks) < 10 {
		t.Fatalf("expected >=10 line chunks for Anthropic stream, got %d", len(lineChunks))
	}
	for i, c := range lineChunks {
		if bytes.Count(c, []byte("\n")) > 1 {
			t.Fatalf("line chunk[%d] contains >1 newline: %q", i, string(c))
		}
	}

	// 2. Coalesced mode: first chunk holds frame 0 + partial frame 1 (no trailing \n\n)
	_, coalChunks, coalWire := readRawHTTPChunked(t, ts.URL, "/v1/chat/completions", `{
		"model": "gpt-4o",
		"stream": true,
		"messages": [{"role": "user", "content": "[mock:sse_coalesced]"}]
	}`)
	if len(coalChunks) < 2 {
		t.Fatalf("expected >=2 coalesced chunks, got %d", len(coalChunks))
	}
	if bytes.HasSuffix(coalChunks[0], []byte("\n\n")) {
		t.Fatalf("coalesced chunk[0] should split mid-frame, got suffix %q", string(coalChunks[0][len(coalChunks[0])-10:]))
	}
	if !strings.Contains(string(coalWire), "[DONE]") {
		t.Fatalf("coalesced wire missing [DONE]")
	}

	// 3. Oversized event (tests RESYNC recovery setup)
	_, _, overWire := readRawHTTPChunked(t, ts.URL, "/v1/messages", `{
		"model": "claude-sonnet-4-5",
		"stream": true,
		"messages": [{"role": "user", "content": "[mock:sse_oversized_event,oversized_bytes=4096]"}]
	}`)
	if len(overWire) < 4096 || !strings.Contains(string(overWire), "event: message_stop") {
		t.Fatalf("oversized resync stream missing payload or follow-up message_stop (len=%d)", len(overWire))
	}
}

func TestStreamSlicingCompositionWithFaultsBedrockAndTrace(t *testing.T) {
	ts := startTestServer(t)

	// 1. Half-packet slicing composed with sse_mid_error
	_, chunks, wire := readRawHTTPChunked(t, ts.URL, "/v1/messages", `{
		"model": "claude-sonnet-4-5",
		"stream": true,
		"messages": [{"role": "user", "content": "[mock:sse_half_packet,split_bytes=7,sse_mid_error,after_chunks=2]"}]
	}`)
	if len(chunks) < 10 || !strings.Contains(string(wire), "overloaded_error") || strings.Contains(string(wire), "message_stop") {
		t.Fatalf("half_packet + mid_error failed: chunks=%d wire=%q", len(chunks), string(wire))
	}

	// 2. Half-packet slicing composed with sse_tcp_reset by exact byte offset (reset_after_bytes=80)
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/chat/completions", strings.NewReader(`{
		"stream": true,
		"messages": [{"role": "user", "content": "[mock:sse_half_packet,split_bytes=7,sse_tcp_reset,reset_after_bytes=80]"}]
	}`))
	req.Header.Set("Content-Type", "application/json")
	rstResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do tcp_reset request: %v", err)
	}
	partial, readErr := io.ReadAll(rstResp.Body)
	_ = rstResp.Body.Close()
	if readErr == nil && strings.Contains(string(partial), "[DONE]") {
		t.Fatalf("expected truncated stream before [DONE], got full %d bytes", len(partial))
	}
	if len(partial) > 80 {
		t.Fatalf("reset_after_bytes=80 emitted %d bytes", len(partial))
	}

	// 3. Bedrock Binary EventStream sliced with half-packet fixed chunks still reassembles with valid IEEE CRC32!
	_, bedChunks, bedWire := readRawHTTPChunked(t, ts.URL, "/model/anthropic.claude-sonnet-4-5-v1:0/invoke-with-response-stream", `{
		"anthropic_version": "bedrock-2023-05-31",
		"max_tokens": 256,
		"messages": [{"role": "user", "content": "[mock:sse_half_packet,split_bytes=7]"}]
	}`)
	if len(bedChunks) < 10 || len(bedChunks[0]) != 7 || len(bedChunks[1]) != 7 {
		t.Fatalf("bedrock half-packet chunks not sliced as expected: count=%d", len(bedChunks))
	}
	buf := bedWire
	framesDecoded := 0
	for len(buf) > 0 {
		totalLen := binary.BigEndian.Uint32(buf[0:4])
		preludeCRC := binary.BigEndian.Uint32(buf[8:12])
		if crc32.ChecksumIEEE(buf[0:8]) != preludeCRC {
			t.Fatalf("bedrock sliced prelude CRC mismatch on frame %d", framesDecoded)
		}
		buf = buf[totalLen:]
		framesDecoded++
	}
	if framesDecoded < 4 {
		t.Fatalf("expected >=4 bedrock frames after reassembly, got %d", framesDecoded)
	}

	// 4. Verify StreamTrace recorded in /__mock/requests?last=1
	histResp, err := http.Get(ts.URL + "/__mock/requests?last=1")
	if err != nil {
		t.Fatalf("get last request: %v", err)
	}
	defer histResp.Body.Close()
	var hist struct {
		Items []server.CapturedRequest `json:"items"`
	}
	if err := json.NewDecoder(histResp.Body).Decode(&hist); err != nil {
		t.Fatalf("decode history: %v", err)
	}
	if len(hist.Items) != 1 || hist.Items[0].StreamTrace == nil {
		t.Fatalf("expected StreamTrace on last captured request, got %+v", hist.Items)
	}
	tr := hist.Items[0].StreamTrace
	if tr.SliceMode != sse.SliceFixed || tr.WireBytes != len(bedWire) || tr.ChunkCount != len(bedChunks) {
		t.Fatalf("unexpected StreamTrace: %+v", tr)
	}
}
