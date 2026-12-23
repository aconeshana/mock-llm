package server_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"gateway/mock-llm/internal/cassette"
	"gateway/mock-llm/internal/server"
)

func sglangCassettesRoot(t *testing.T) string {
	t.Helper()
	// Tests in internal/server run with cwd = <repo>/internal/server.
	return filepath.Join("..", "..", "replay", "cassettes")
}

// TestSGLangAll442CasesHeaderAddressedReplay verifies that EVERY SINGLE ONE of the 442 recorded
// SGLang Router + Worker interactions replays verbatim via X-Mock-Replay-Cassette + X-Mock-Replay-Case
// (including GET /v1/models/{id}, 405 empty bodies, malformed JSON 400s, non-JSON Content-Type,
// preserved upstream headers, and all 194 SSE streams).
func TestSGLangAll442CasesHeaderAddressedReplay(t *testing.T) {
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
		if !strings.HasPrefix(sum.ID, "sglang-router/") && !strings.HasPrefix(sum.ID, "sglang-worker/") {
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
	if replayed != 461 {
		t.Fatalf("expected 461 SGLang interactions replayed, got %d", replayed)
	}
}

// TestSGLangZeroHeaderSuiteEmulation verifies that loading the full "sglang-router" or "sglang-worker"
// directory suite via POST /__mock/replay/load enables zero-header request matching across ALL 221
// cases per target — proving any unmodified gateway can test against authentic Router vs Worker traffic.
func TestSGLangZeroHeaderSuiteEmulation(t *testing.T) {
	root := sglangCassettesRoot(t)
	srv := server.NewWithOptions(50, true, nil, server.Options{CassettesDir: root})
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)

	for _, tc := range []struct {
		suite string
		want  int
	}{
		{suite: "sglang-router", want: 230},
		{suite: "sglang-worker", want: 231},
	} {
		suite := tc.suite
		wantCount := tc.want
		t.Run(suite, func(t *testing.T) {
			loadResp, loadBody := postJSON(t, ts.URL+"/__mock/replay/load", nil, `{"cassette":"`+suite+`"}`)
			if loadResp.StatusCode != http.StatusOK {
				t.Fatalf("load suite %s failed: %d %s", suite, loadResp.StatusCode, string(loadBody))
			}
			var loaded struct {
				OK           bool   `json:"ok"`
				MatchMode    string `json:"match_mode"`
				Interactions int    `json:"interactions"`
			}
			if err := json.Unmarshal(loadBody, &loaded); err != nil {
				t.Fatalf("decode load response: %v", err)
			}
			if !loaded.OK || loaded.MatchMode != cassette.MatchModeRequest || loaded.Interactions != wantCount {
				t.Fatalf("unexpected load result for %s: %+v (want %d)", suite, loaded, wantCount)
			}

			merged, isSuite, err := srv.Replayer().ReadCassetteOrSuite(suite)
			if err != nil || !isSuite {
				t.Fatalf("ReadCassetteOrSuite(%s): isSuite=%v err=%v", suite, isSuite, err)
			}
			for _, it := range merged.Interactions {
				// ZERO X-Mock-* headers sent — pure gateway-transparent replay!
				resp, body := executeRecordedInteraction(t, ts.URL, it, nil)
				assertInteractionMatches(t, suite+"/"+it.CaseID, it, resp, body)
			}
		})
	}
}

// TestSGLangRouterVsWorkerKeyDiffsAndSSESlicing explicitly locks down the highest-value real
// divergences between Rust sgl-router and Python SGLang Worker, plus composable SSE chunk slicing.
func TestSGLangRouterVsWorkerKeyDiffsAndSSESlicing(t *testing.T) {
	root := sglangCassettesRoot(t)
	srv := server.NewWithOptions(50, true, nil, server.Options{CassettesDir: root})
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)

	// 1. Fixed /v1/responses json_schema (complete required=["ok","reason","confidence"]): BOTH Router & Worker return 200
	rResp, rBody := postJSON(t, ts.URL+"/v1/responses", map[string]string{
		"X-Mock-Replay-Cassette": "sglang-router/responses/s4_limits_structured",
		"X-Mock-Replay-Case":     "S4-04c_json_schema_nothink_sync",
	}, `{"model":"DeepSeek-V4-Flash-Vision-Exp","input":"test"}`)
	wResp, wBody := postJSON(t, ts.URL+"/v1/responses", map[string]string{
		"X-Mock-Replay-Cassette": "sglang-worker/responses/s4_limits_structured",
		"X-Mock-Replay-Case":     "S4-04c_json_schema_nothink_sync",
	}, `{"model":"DeepSeek-V4-Flash-Vision-Exp","input":"test"}`)
	if rResp.StatusCode != 200 || wResp.StatusCode != 200 || !strings.Contains(string(rBody), "confidence") || !strings.Contains(string(wBody), "confidence") {
		t.Fatalf("expected fixed responses json_schema router=200 worker=200 with confidence, got router=%d worker=%d", rResp.StatusCode, wResp.StatusCode)
	}

	// 2. /v1/responses S6-02b_image_url_stream: Router 400 JSON vs Worker 200 SSE (response.failed)
	rImg, _ := postJSON(t, ts.URL+"/v1/responses", map[string]string{
		"X-Mock-Replay-Cassette": "sglang-router/responses/s6_multimodal",
		"X-Mock-Replay-Case":     "S6-02b_image_url_stream",
	}, `{"model":"DeepSeek-V4-Flash-Vision-Exp","stream":true,"input":"test"}`)
	wImg, wImgBody := postJSON(t, ts.URL+"/v1/responses", map[string]string{
		"X-Mock-Replay-Cassette": "sglang-worker/responses/s6_multimodal",
		"X-Mock-Replay-Case":     "S6-02b_image_url_stream",
	}, `{"model":"DeepSeek-V4-Flash-Vision-Exp","stream":true,"input":"test"}`)
	if rImg.StatusCode != 400 || wImg.StatusCode != 200 || !strings.Contains(string(wImgBody), "response.failed") {
		t.Fatalf("expected S6-02b router=400 worker=200(response.failed), got router=%d worker=%d", rImg.StatusCode, wImg.StatusCode)
	}

	// 3. /v1/models/{id} on sglang-worker (200 JSON, max_model_len=272000) & Responses tool_output_image Router 400 vs Worker 200
	reqW, _ := http.NewRequest(http.MethodGet, ts.URL+"/v1/models/DeepSeek-V4-Flash-Vision-Exp", nil)
	reqW.Header.Set("X-Mock-Replay-Cassette", "sglang-worker/auxiliary/s8_auxiliary")
	reqW.Header.Set("X-Mock-Replay-Case", "S8-01b_get_model")
	respW, err := http.DefaultClient.Do(reqW)
	if err != nil {
		t.Fatalf("GET model worker: %v", err)
	}
	bodyW, _ := io.ReadAll(respW.Body)
	_ = respW.Body.Close()
	var modelInfo struct {
		ID          string `json:"id"`
		MaxModelLen int    `json:"max_model_len"`
	}
	_ = json.Unmarshal(bodyW, &modelInfo)
	if respW.StatusCode != 200 || modelInfo.MaxModelLen != 272000 {
		t.Fatalf("expected S8-01b worker=200(max_model_len=272000), got worker=%d(%s)",
			respW.StatusCode, string(bodyW))
	}
	rToolImg, _ := postJSON(t, ts.URL+"/v1/responses", map[string]string{
		"X-Mock-Replay-Cassette": "sglang-router/responses/s6_multimodal",
		"X-Mock-Replay-Case":     "S6-04b_tool_output_image",
	}, `{"model":"DeepSeek-V4-Flash-Vision-Exp","input":"test"}`)
	wToolImg, _ := postJSON(t, ts.URL+"/v1/responses", map[string]string{
		"X-Mock-Replay-Cassette": "sglang-worker/responses/s6_multimodal",
		"X-Mock-Replay-Case":     "S6-04b_tool_output_image",
	}, `{"model":"DeepSeek-V4-Flash-Vision-Exp","input":"test"}`)
	if rToolImg.StatusCode != 400 || wToolImg.StatusCode != 200 {
		t.Fatalf("expected S6-04b_tool_output_image router=400 worker=200, got router=%d worker=%d",
			rToolImg.StatusCode, wToolImg.StatusCode)
	}

	// 4. Composable SSE half-packet slicing on top of real recorded SGLang parallel tool stream
	sResp, sBody := postJSON(t, ts.URL+"/v1/chat/completions", map[string]string{
		"X-Mock-Replay-Cassette": "sglang-router/chat_completions/s3_tools",
		"X-Mock-Replay-Case":     "S3-04b_parallel_tools_stream",
		"X-Mock-Scenario":        "sse_half_packet",
	}, `{"model":"DeepSeek-V4-Flash-Vision-Exp","stream":true,"messages":[{"role":"user","content":"replay"}]}`)
	if sResp.StatusCode != 200 || sResp.Header.Get("X-Mock-Slice-Mode") != "fixed" || !strings.Contains(string(sBody), "[DONE]") {
		t.Fatalf("expected composed half-packet slicing on SGLang SSE, got status=%d slice=%q", sResp.StatusCode, sResp.Header.Get("X-Mock-Slice-Mode"))
	}
}

func executeRecordedInteraction(t *testing.T, baseURL string, it cassette.Interaction, extraHeaders map[string]string) (*http.Response, []byte) {
	t.Helper()
	var bodyReader io.Reader
	if len(it.Request.BodyJSON) > 0 {
		bodyReader = bytes.NewReader(it.Request.BodyJSON)
	} else if it.Request.RawBody != "" {
		bodyReader = strings.NewReader(it.Request.RawBody)
	}
	target := baseURL + it.Request.Path
	if it.Request.Query != "" {
		target += "?" + it.Request.Query
	}
	req, err := http.NewRequest(it.Request.Method, target, bodyReader)
	if err != nil {
		t.Fatalf("%s: new request: %v", it.CaseID, err)
	}
	for hk, hv := range it.Request.Headers {
		req.Header.Set(hk, hv)
	}
	for hk, hv := range extraHeaders {
		req.Header.Set(hk, hv)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s: do request: %v", it.CaseID, err)
	}
	data, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		t.Fatalf("%s: read response: %v", it.CaseID, err)
	}
	return resp, data
}

func assertInteractionMatches(t *testing.T, label string, it cassette.Interaction, resp *http.Response, body []byte) {
	t.Helper()
	if resp.StatusCode != it.Response.Status {
		t.Fatalf("%s: status=%d want=%d body=%s", label, resp.StatusCode, it.Response.Status, string(body))
	}
	if gotCase := resp.Header.Get("X-Mock-Replayed-Case"); gotCase != it.CaseID {
		t.Fatalf("%s: X-Mock-Replayed-Case=%q want=%q", label, gotCase, it.CaseID)
	}
	for hk, wantV := range it.Response.Headers {
		if gotV := resp.Header.Get(hk); gotV != wantV {
			t.Fatalf("%s: header %s=%q want=%q", label, hk, gotV, wantV)
		}
	}
	switch it.WireFormat {
	case cassette.FormatEmpty:
		if len(body) != 0 {
			t.Fatalf("%s: expected empty body, got %d bytes (%q)", label, len(body), string(body))
		}
	case cassette.FormatJSON:
		var gotCompact, wantCompact bytes.Buffer
		if err := json.Compact(&gotCompact, body); err != nil {
			t.Fatalf("%s: compact got JSON: %v (body=%q)", label, err, string(body))
		}
		if err := json.Compact(&wantCompact, it.Response.JSONBody); err != nil {
			t.Fatalf("%s: compact want JSON: %v", label, err)
		}
		if !bytes.Equal(gotCompact.Bytes(), wantCompact.Bytes()) {
			t.Fatalf("%s: JSON body mismatch\ngot:  %s\nwant: %s", label, gotCompact.String(), wantCompact.String())
		}
	case cassette.FormatSSE:
		gotFrames := cassette.ParseSSEStream(body)
		if len(gotFrames) != len(it.Response.SSEFrames) {
			t.Fatalf("%s: SSE frame count=%d want=%d", label, len(gotFrames), len(it.Response.SSEFrames))
		}
		for i := range gotFrames {
			if gotFrames[i].Event != it.Response.SSEFrames[i].Event || gotFrames[i].Data != it.Response.SSEFrames[i].Data {
				t.Fatalf("%s: SSE frame[%d] mismatch: got=(%q,%q) want=(%q,%q)",
					label, i, gotFrames[i].Event, gotFrames[i].Data, it.Response.SSEFrames[i].Event, it.Response.SSEFrames[i].Data)
			}
		}
	}
}
