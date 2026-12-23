package server_test

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateway/mock-llm/internal/server"
)

func startTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(server.New(200, true, nil))
	t.Cleanup(srv.Close)
	return srv
}

func postJSON(t *testing.T, url string, headers map[string]string, body string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do request %s: %v", url, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp, data
}

func TestMultiProtocolSyncAndStreamRichFeatures(t *testing.T) {
	ts := startTestServer(t)

	// 1. P1 OpenAI Chat — Sync parallel_tools + thinking
	resp, data := postJSON(t, ts.URL+"/v1/chat/completions", nil, `{
		"model": "gpt-4o",
		"messages": [{"role": "user", "content": "Check weather [mock:thinking,parallel_tools,cache_usage]"}],
		"tools": [
			{"type": "function", "function": {"name": "lookup_weather"}},
			{"type": "function", "function": {"name": "lookup_clock"}}
		]
	}`)
	if resp.StatusCode != 200 {
		t.Fatalf("P1 sync status = %d, body=%s", resp.StatusCode, string(data))
	}
	var p1 map[string]any
	if err := json.Unmarshal(data, &p1); err != nil {
		t.Fatalf("P1 json: %v", err)
	}
	choice := p1["choices"].([]any)[0].(map[string]any)
	if choice["finish_reason"] != "tool_calls" {
		t.Fatalf("expected finish_reason=tool_calls, got %v", choice["finish_reason"])
	}
	msg := choice["message"].(map[string]any)
	if msg["reasoning_content"] == "" {
		t.Fatalf("expected reasoning_content on P1 thinking")
	}
	tcs := msg["tool_calls"].([]any)
	if len(tcs) != 2 {
		t.Fatalf("expected 2 parallel tool_calls, got %d", len(tcs))
	}

	// 2. P2 OpenAI Responses — Stream thinking_then_tool
	resp, data = postJSON(t, ts.URL+"/v1/responses", nil, `{
		"model": "gpt-5",
		"stream": true,
		"input": "Run tool [mock:thinking_then_tool]",
		"tools": [{"type": "function", "name": "query_metrics"}]
	}`)
	if resp.StatusCode != 200 {
		t.Fatalf("P2 stream status = %d", resp.StatusCode)
	}
	s2 := string(data)
	for _, token := range []string{"event: response.created", "response.reasoning_summary_text.delta", "query_metrics", "event: response.completed"} {
		if !strings.Contains(s2, token) {
			t.Fatalf("P2 stream missing %q in:\n%s", token, s2)
		}
	}

	// 3. P3 Anthropic Messages — Stream thinking (index 0) -> tool_use (index 1)
	resp, data = postJSON(t, ts.URL+"/v1/messages", nil, `{
		"model": "claude-sonnet-4-5",
		"max_tokens": 1024,
		"stream": true,
		"thinking": {"type": "enabled", "budget_tokens": 2048},
		"messages": [{"role": "user", "content": "Call tool [mock:thinking_then_tool]"}],
		"tools": [{"name": "search_docs"}]
	}`)
	if resp.StatusCode != 200 {
		t.Fatalf("P3 stream status = %d", resp.StatusCode)
	}
	s3 := string(data)
	for _, token := range []string{"event: message_start", `"thinking_delta"`, `"signature_delta"`, `"name":"search_docs"`, `"stop_reason":"tool_use"`, "event: message_stop"} {
		if !strings.Contains(s3, token) {
			t.Fatalf("P3 stream missing %q in:\n%s", token, s3)
		}
	}

	// 4. P4 Gemini — Sync & Stream
	resp, data = postJSON(t, ts.URL+"/v1beta/models/gemini-2.5-pro:generateContent", nil, `{
		"contents": [{"role": "user", "parts": [{"text": "Hi [mock:thinking]"}]}]
	}`)
	if resp.StatusCode != 200 || !strings.Contains(string(data), `"thought":true`) {
		t.Fatalf("P4 sync unexpected: %d %s", resp.StatusCode, string(data))
	}
	resp, data = postJSON(t, ts.URL+"/v1beta/models/gemini-2.5-pro:streamGenerateContent?alt=sse", nil, `{
		"contents": [{"role": "user", "parts": [{"text": "Stream Gemini"}]}]
	}`)
	if resp.StatusCode != 200 || !strings.Contains(string(data), `"finishReason":"STOP"`) {
		t.Fatalf("P4 stream unexpected: %d %s", resp.StatusCode, string(data))
	}
}

func TestAuthAndStrictParamValidation(t *testing.T) {
	ts := startTestServer(t)

	// Missing x-api-key on Anthropic with [mock:require_auth] -> 401
	resp, _ := postJSON(t, ts.URL+"/v1/messages", nil, `{
		"model": "claude-sonnet-4-5",
		"messages": [{"role": "user", "content": "Hello [mock:require_auth]"}]
	}`)
	if resp.StatusCode != 401 {
		t.Fatalf("expected 401 without x-api-key, got %d", resp.StatusCode)
	}

	// Valid Anthropic x-api-key + anthropic-version -> 200
	resp, _ = postJSON(t, ts.URL+"/v1/messages", map[string]string{
		"x-api-key":         "sk-ant-test",
		"anthropic-version": "2023-06-01",
	}, `{
		"model": "claude-sonnet-4-5",
		"messages": [{"role": "user", "content": "Hello [mock:require_auth]"}]
	}`)
	if resp.StatusCode != 200 {
		t.Fatalf("expected 200 with valid Anthropic headers, got %d", resp.StatusCode)
	}

	// Azure Classic missing api-version -> 401, with api-version + api-key -> 200
	resp, _ = postJSON(t, ts.URL+"/openai/deployments/gpt4o/chat/completions", map[string]string{"api-key": "az"}, `{
		"messages": [{"role": "user", "content": "[mock:require_auth]"}]
	}`)
	if resp.StatusCode != 401 {
		t.Fatalf("expected 401 when Azure api-version missing, got %d", resp.StatusCode)
	}
	resp, _ = postJSON(t, ts.URL+"/openai/deployments/gpt4o/chat/completions?api-version=2024-12-01-preview", map[string]string{"api-key": "az"}, `{
		"messages": [{"role": "user", "content": "[mock:require_auth]"}]
	}`)
	if resp.StatusCode != 200 {
		t.Fatalf("expected 200 with valid Azure Classic auth, got %d", resp.StatusCode)
	}

	// Strict parameter conflict: Anthropic temperature + top_p -> 400
	resp, data := postJSON(t, ts.URL+"/v1/messages", nil, `{
		"model": "claude-sonnet-4-5",
		"temperature": 0.7,
		"top_p": 0.9,
		"messages": [{"role": "user", "content": "[mock:strict_params]"}]
	}`)
	if resp.StatusCode != 400 {
		t.Fatalf("expected 400 on Claude temp+top_p conflict, got %d (%s)", resp.StatusCode, string(data))
	}

	// Strict foreign unstripped param: OpenAI Chat receiving top_k -> 400
	resp, _ = postJSON(t, ts.URL+"/v1/chat/completions", nil, `{
		"model": "gpt-4o",
		"top_k": 40,
		"messages": [{"role": "user", "content": "[mock:strict_params]"}]
	}`)
	if resp.StatusCode != 400 {
		t.Fatalf("expected 400 on unstripped top_k, got %d", resp.StatusCode)
	}
}

func TestBedrockBinaryEventStreamCRC32Framing(t *testing.T) {
	ts := startTestServer(t)
	resp, raw := postJSON(t, ts.URL+"/model/anthropic.claude-sonnet-4-5-v1:0/invoke-with-response-stream", nil, `{
		"anthropic_version": "bedrock-2023-05-31",
		"max_tokens": 256,
		"messages": [{"role": "user", "content": "Hello Bedrock binary stream"}]
	}`)
	if resp.StatusCode != 200 {
		t.Fatalf("bedrock stream status = %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/vnd.amazon.eventstream" {
		t.Fatalf("unexpected content-type: %s", ct)
	}

	// Decode and verify IEEE CRC32 on every AWS EventStream binary frame
	buf := raw
	frameCount := 0
	var decodedPayloads []string
	for len(buf) > 0 {
		if len(buf) < 16 {
			t.Fatalf("truncated eventstream frame: %d bytes left", len(buf))
		}
		totalLen := binary.BigEndian.Uint32(buf[0:4])
		headersLen := binary.BigEndian.Uint32(buf[4:8])
		preludeCRC := binary.BigEndian.Uint32(buf[8:12])
		if gotCRC := crc32.ChecksumIEEE(buf[0:8]); gotCRC != preludeCRC {
			t.Fatalf("prelude CRC mismatch: got %x want %x", gotCRC, preludeCRC)
		}
		frame := buf[:totalLen]
		msgCRC := binary.BigEndian.Uint32(frame[totalLen-4 : totalLen])
		if gotMsgCRC := crc32.ChecksumIEEE(frame[:totalLen-4]); gotMsgCRC != msgCRC {
			t.Fatalf("message CRC mismatch: got %x want %x", gotMsgCRC, msgCRC)
		}
		payloadBytes := frame[12+headersLen : totalLen-4]
		var wrapper struct {
			Bytes string `json:"bytes"`
		}
		if err := json.Unmarshal(payloadBytes, &wrapper); err != nil {
			t.Fatalf("unmarshal bedrock wrapper: %v", err)
		}
		inner, err := base64.StdEncoding.DecodeString(wrapper.Bytes)
		if err != nil {
			t.Fatalf("base64 decode bedrock chunk: %v", err)
		}
		decodedPayloads = append(decodedPayloads, string(inner))
		frameCount++
		buf = buf[totalLen:]
	}
	if frameCount < 4 {
		t.Fatalf("expected >=4 bedrock binary frames, got %d", frameCount)
	}
	joined := strings.Join(decodedPayloads, "\n")
	if !strings.Contains(joined, `"message_start"`) || !strings.Contains(joined, `"message_stop"`) {
		t.Fatalf("decoded bedrock stream missing start/stop: %s", joined)
	}
}

func TestHTTPFaultsAndSSEAnomalies(t *testing.T) {
	ts := startTestServer(t)

	// 1. HTTP 429 with Retry-After
	resp, _ := postJSON(t, ts.URL+"/v1/chat/completions", nil, `{
		"messages": [{"role": "user", "content": "[mock:http_429,retry_after=5]"}]
	}`)
	if resp.StatusCode != 429 || resp.Header.Get("Retry-After") != "5" {
		t.Fatalf("429 fault failed: status=%d retry-after=%s", resp.StatusCode, resp.Header.Get("Retry-After"))
	}

	// 2. HTTP 502 HTML Bad Gateway
	resp, data := postJSON(t, ts.URL+"/v1/chat/completions", nil, `{
		"messages": [{"role": "user", "content": "[mock:http_502_html]"}]
	}`)
	if resp.StatusCode != 502 || !strings.Contains(string(data), "<html>") {
		t.Fatalf("502 html fault failed: %d %s", resp.StatusCode, string(data))
	}

	// 3. SSE Half-Packet UTF-8 Splitting (7-byte chunks reassemble cleanly without corrupted runes)
	resp, data = postJSON(t, ts.URL+"/v1/chat/completions", nil, `{
		"stream": true,
		"messages": [{"role": "user", "content": "[mock:sse_half_packet,split_bytes=7,chunk_delay_ms=1]"}]
	}`)
	if resp.StatusCode != 200 || !strings.Contains(string(data), "你好，网关流式半包") || !strings.Contains(string(data), "[DONE]") {
		t.Fatalf("sse_half_packet reassembly failed:\n%s", string(data))
	}

	// 4. SSE Mid-Stream Error (HTTP 200 + initial chunk + overloaded_error, no [DONE])
	resp, data = postJSON(t, ts.URL+"/v1/messages", nil, `{
		"stream": true,
		"messages": [{"role": "user", "content": "[mock:sse_mid_error,after_chunks=2]"}]
	}`)
	sMid := string(data)
	if resp.StatusCode != 200 || !strings.Contains(sMid, "event: message_start") || !strings.Contains(sMid, "overloaded_error") || strings.Contains(sMid, "event: message_stop") {
		t.Fatalf("sse_mid_error unexpected:\n%s", sMid)
	}

	// 5. SSE Abrupt TCP Reset mid-stream (must surface read error / unexpected EOF after initial chunks)
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/chat/completions", strings.NewReader(`{
		"stream": true,
		"messages": [{"role": "user", "content": "[mock:sse_tcp_reset,after_chunks=2]"}]
	}`))
	req.Header.Set("Content-Type", "application/json")
	rstResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("initial headers before tcp_reset should succeed: %v", err)
	}
	partialBytes, readErr := io.ReadAll(rstResp.Body)
	_ = rstResp.Body.Close()
	if readErr == nil && strings.Contains(string(partialBytes), "[DONE]") {
		t.Fatalf("expected abrupt stream termination without [DONE], got full body: %s", string(partialBytes))
	}
	if !strings.Contains(string(partialBytes), "chat.completion.chunk") {
		t.Fatalf("expected partial chunks before TCP reset, got: %s (err=%v)", string(partialBytes), readErr)
	}

	// 6. SSE Missing [DONE], Missing Usage, Corrupt Chunk, Keepalive Flood, Malformed Tool JSON
	for _, tc := range []struct {
		name      string
		directive string
		mustHave  string
		mustLack  string
	}{
		{"missing_done", "sse_missing_done", "chat.completion.chunk", "[DONE]"},
		{"missing_usage", "sse_missing_usage", "[DONE]", `"total_tokens"`},
		{"corrupt_chunk", "sse_corrupt_chunk", "BROKEN_JSON", ""},
		{"keepalive_flood", "sse_keepalive_flood", ": keep-alive-0", ""},
		{"malformed_tool", "sse_malformed_tool_json", `"Shang`, `"celsius"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, body := postJSON(t, ts.URL+"/v1/chat/completions", nil, `{
				"stream": true,
				"messages": [{"role": "user", "content": "[mock:`+tc.directive+`]"}]
			}`)
			s := string(body)
			if tc.mustHave != "" && !strings.Contains(s, tc.mustHave) {
				t.Fatalf("missing %q in:\n%s", tc.mustHave, s)
			}
			if tc.mustLack != "" && strings.Contains(s, tc.mustLack) {
				t.Fatalf("should NOT contain %q in:\n%s", tc.mustLack, s)
			}
		})
	}
}

func TestRequestWireCaptureAndQueuedFaults(t *testing.T) {
	ts := startTestServer(t)

	// Clear history
	delReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/__mock/requests", nil)
	_, _ = http.DefaultClient.Do(delReq)

	// Queue a 529 fault without modifying the client prompt
	qResp, _ := http.Post(ts.URL+"/__mock/scenarios", "application/json", bytes.NewBufferString(`{"scenario":"http_529","times":1}`))
	_ = qResp.Body.Close()

	// First request hits queued 529
	r1, _ := postJSON(t, ts.URL+"/v1/messages", map[string]string{"x-api-key": "secret"}, `{
		"model": "claude-sonnet-4-5",
		"messages": [{"role": "user", "content": "Clean prompt without tags"}]
	}`)
	if r1.StatusCode != 529 {
		t.Fatalf("expected queued 529, got %d", r1.StatusCode)
	}

	// Second request succeeds normally
	r2, _ := postJSON(t, ts.URL+"/v1/messages", map[string]string{"x-api-key": "secret"}, `{
		"model": "claude-sonnet-4-5",
		"messages": [{"role": "user", "content": "Clean prompt without tags"}]
	}`)
	if r2.StatusCode != 200 {
		t.Fatalf("expected normal 200 after queue drained, got %d", r2.StatusCode)
	}

	// Inspect /__mock/requests
	histResp, err := http.Get(ts.URL + "/__mock/requests")
	if err != nil {
		t.Fatalf("get history: %v", err)
	}
	defer histResp.Body.Close()
	var hist struct {
		Count int                      `json:"count"`
		Items []server.CapturedRequest `json:"items"`
	}
	_ = json.NewDecoder(histResp.Body).Decode(&hist)
	if hist.Count != 2 {
		t.Fatalf("expected 2 captured requests, got %d", hist.Count)
	}
	if hist.Items[0].ResultStatus != 529 || hist.Items[1].ResultStatus != 200 {
		t.Fatalf("unexpected captured statuses: %+v", hist.Items)
	}
	if hist.Items[1].Headers["X-Api-Key"][0] != "secret" {
		t.Fatalf("captured header missing X-Api-Key")
	}
}
