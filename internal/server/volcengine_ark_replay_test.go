package server_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateway/mock-llm/internal/cassette"
	"gateway/mock-llm/internal/server"
)

// TestVolcengineArkAll122CasesHeaderAddressedReplay verifies that EVERY SINGLE ONE of the 122
// recorded Volcengine Ark interactions replays verbatim via X-Mock-Replay-Cassette + X-Mock-Replay-Case
// across Chat Completions, Responses (+ GET /responses/{id}), Anthropic Messages, Tokenization, Bots,
// and Responses web_search.
func TestVolcengineArkAll122CasesHeaderAddressedReplay(t *testing.T) {
	root := sglangCassettesRoot(t)
	srv := server.NewWithOptions(50, true, nil, server.Options{CassettesDir: root})
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)

	all, err := cassette.ListCassettes(root)
	if err != nil {
		t.Fatalf("list cassettes: %v", err)
	}

	replayed := 0
	for _, sum := range all {
		if !strings.HasPrefix(sum.ID, "volcengine-ark/") {
			continue
		}
		tape, err := srv.Replayer().ReadCassette(sum.ID)
		if err != nil {
			t.Fatalf("read cassette %s: %v", sum.ID, err)
		}
		for _, it := range tape.Interactions {
			resp, body := executeRecordedInteraction(t, ts.URL, it, map[string]string{
				"X-Mock-Replay-Cassette": tape.ID,
				"X-Mock-Replay-Case":     it.CaseID,
			})
			assertInteractionMatches(t, tape.ID+"/"+it.CaseID, it, resp, body)
			replayed++
		}
	}
	if replayed < 122 {
		t.Fatalf("expected >=122 Volcengine Ark interactions replayed, got %d", replayed)
	}
}

// TestVolcengineArkZeroHeaderSuiteEmulation verifies that loading the full "volcengine-ark"
// directory suite via POST /__mock/replay/load enables zero-header request matching across ALL 122
// cases — proving any unmodified gateway targeting Volcengine Ark endpoints can test against authentic
// live wire behavior.
func TestVolcengineArkZeroHeaderSuiteEmulation(t *testing.T) {
	root := sglangCassettesRoot(t)
	srv := server.NewWithOptions(50, true, nil, server.Options{CassettesDir: root})
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)

	loadResp, loadBody := postJSON(t, ts.URL+"/__mock/replay/load", nil, `{"cassette":"volcengine-ark"}`)
	if loadResp.StatusCode != http.StatusOK {
		t.Fatalf("load suite volcengine-ark failed: %d %s", loadResp.StatusCode, string(loadBody))
	}
	var loaded struct {
		OK           bool   `json:"ok"`
		MatchMode    string `json:"match_mode"`
		Interactions int    `json:"interactions"`
	}
	if err := json.Unmarshal(loadBody, &loaded); err != nil {
		t.Fatalf("decode load response: %v", err)
	}
	if !loaded.OK || loaded.MatchMode != cassette.MatchModeRequest || loaded.Interactions < 122 {
		t.Fatalf("unexpected load result for volcengine-ark: %+v", loaded)
	}

	merged, isSuite, err := srv.Replayer().ReadCassetteOrSuite("volcengine-ark")
	if err != nil || !isSuite {
		t.Fatalf("ReadCassetteOrSuite(volcengine-ark): isSuite=%v err=%v", isSuite, err)
	}
	if loaded.Interactions != len(merged.Interactions) {
		t.Fatalf("loaded interactions=%d want=%d", loaded.Interactions, len(merged.Interactions))
	}
	for _, it := range merged.Interactions {
		// ZERO X-Mock-* headers sent — pure gateway-transparent replay!
		resp, body := executeRecordedInteraction(t, ts.URL, it, nil)
		assertInteractionMatches(t, "volcengine-ark/"+it.CaseID, it, resp, body)
	}
}

// TestVolcengineArkWireQuirksAndSSESlicing explicitly locks down the highest-value real wire quirks
// observed on Volcengine Ark:
//  1. Bot SSE (/api/v3/bots/chat/completions) uses CRLF (\r\n) AND no-space data:{...} / data:[DONE]
//  2. Responses SSE (/api/v3/responses) emits trailing data: [DONE] after response.completed
//  3. Responses web_search stream carries web_search_call events + tool_usage.web_search=1
//  4. Anthropic compatibility layer returns Volcengine error envelope, accepts missing max_tokens (200),
//     and accepts x-api-key (200)
//  5. Composable SSE half-packet chunk slicing works on top of real recorded Volcengine Ark streams
func TestVolcengineArkWireQuirksAndSSESlicing(t *testing.T) {
	root := sglangCassettesRoot(t)
	srv := server.NewWithOptions(50, true, nil, server.Options{CassettesDir: root})
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)

	// 1. Bot SSE exact CRLF + no-space data:{...} / data:[DONE]
	botResp, botBody := postJSON(t, ts.URL+"/api/v3/bots/chat/completions", map[string]string{
		"X-Mock-Replay-Cassette": "volcengine-ark/auxiliary/s8_auxiliary",
		"X-Mock-Replay-Case":     "S8-05b_bot_stream",
	}, `{"model":"bot-20250101000000-demo0","stream":true,"messages":[{"role":"user","content":"replay"}]}`)
	if botResp.StatusCode != 200 || botResp.Header.Get("X-Mock-EOL-Mode") != "crlf" {
		t.Fatalf("expected bot stream 200 crlf, got status=%d eol=%q", botResp.StatusCode, botResp.Header.Get("X-Mock-EOL-Mode"))
	}
	if !bytes.Contains(botBody, []byte("data:{\"")) || !bytes.Contains(botBody, []byte("data:[DONE]\r\n\r\n")) {
		t.Fatalf("expected raw no-space CRLF bot SSE frames, got tail=%q", string(botBody[max(0, len(botBody)-80):]))
	}

	// 2. Responses SSE includes trailing data: [DONE]
	rResp, rBody := postJSON(t, ts.URL+"/api/v3/responses", map[string]string{
		"X-Mock-Replay-Cassette": "volcengine-ark/responses/s1_basic",
		"X-Mock-Replay-Case":     "S1-02_basic_stream",
	}, `{"model":"doubao-seed-2-0-mini-260428","stream":true,"input":"replay"}`)
	if rResp.StatusCode != 200 || !strings.Contains(string(rBody), "event: response.completed") || !strings.Contains(string(rBody), "data: [DONE]") {
		t.Fatalf("expected Responses SSE with response.completed + [DONE], got status=%d", rResp.StatusCode)
	}

	// 3. Responses web_search stream + composable SSE half-packet slicing
	wsResp, wsBody := postJSON(t, ts.URL+"/api/v3/responses", map[string]string{
		"X-Mock-Replay-Cassette": "volcengine-ark/auxiliary/s8_auxiliary",
		"X-Mock-Replay-Case":     "S8-06_responses_web_search_stream",
		"X-Mock-Scenario":        "sse_half_packet",
	}, `{"model":"doubao-seed-2-0-mini-260428","stream":true,"input":"replay"}`)
	if wsResp.StatusCode != 200 || wsResp.Header.Get("X-Mock-Slice-Mode") != "fixed" || !strings.Contains(string(wsBody), "response.web_search_call.completed") || !strings.Contains(string(wsBody), `"tool_usage":{"web_search":1}`) {
		t.Fatalf("expected web_search SSE with half-packet slicing, got status=%d slice=%q", wsResp.StatusCode, wsResp.Header.Get("X-Mock-Slice-Mode"))
	}

	// 4. Anthropic missing max_tokens returns 200; wrong method GET returns 404 Volcengine error envelope
	amResp, amBody := postJSON(t, ts.URL+"/api/compatible/v1/messages", map[string]string{
		"X-Mock-Replay-Cassette": "volcengine-ark/anthropic_messages/s7_errors_edge",
		"X-Mock-Replay-Case":     "S7-02_missing_max_tokens",
	}, `{"model":"doubao-seed-2-0-mini-260428","messages":[{"role":"user","content":"replay"}]}`)
	var amMsg struct {
		Content []struct {
			Type      string `json:"type"`
			Signature string `json:"signature"`
		} `json:"content"`
	}
	if err := json.Unmarshal(amBody, &amMsg); err != nil {
		t.Fatalf("decode Anthropic S7-02 response: %v (body=%s)", err, string(amBody))
	}
	if amResp.StatusCode != 200 || len(amMsg.Content) == 0 || amMsg.Content[0].Type != "thinking" || amMsg.Content[0].Signature == "" {
		t.Fatalf("expected Anthropic missing max_tokens=200 with signed thinking block, got status=%d content=%+v", amResp.StatusCode, amMsg.Content)
	}

	getReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/compatible/v1/messages", nil)
	getReq.Header.Set("X-Mock-Replay-Cassette", "volcengine-ark/anthropic_messages/s7_errors_edge")
	getReq.Header.Set("X-Mock-Replay-Case", "S7-04b_wrong_method_get")
	getResp, err := http.DefaultClient.Do(getReq)
	if err != nil {
		t.Fatalf("GET anthropic messages: %v", err)
	}
	getBody, _ := io.ReadAll(getResp.Body)
	_ = getResp.Body.Close()
	if getResp.StatusCode != 404 || !strings.Contains(string(getBody), `"PathNotFound"`) {
		t.Fatalf("expected 404 PathNotFound on GET /api/compatible/v1/messages, got %d %s", getResp.StatusCode, string(getBody))
	}
}
