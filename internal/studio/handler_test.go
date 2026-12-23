package studio_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gateway/mock-llm/internal/server"
	"gateway/mock-llm/internal/studio"
)

func setupStudioTestServer(t *testing.T) (*httptest.Server, *studio.Service, string) {
	t.Helper()
	ctx := context.Background()
	dataDir := t.TempDir()
	repoRoot := filepath.Join("..", "..")
	cassettesDir := filepath.Join(repoRoot, "replay", "cassettes")
	replaySpec, _ := os.ReadFile(filepath.Join(repoRoot, "replay", "openapi.yaml"))

	repo, err := studio.OpenRepository(ctx, studio.StorageConfig{
		Backend: "file",
		DataDir: dataDir,
	})
	if err != nil {
		t.Fatalf("OpenRepository: %v", err)
	}
	t.Cleanup(func() { _ = repo.Close() })

	mockSrv := server.NewWithOptions(200, true, nil, server.Options{
		CassettesDir: cassettesDir,
	})
	svc := studio.NewService(repo, mockSrv, studio.ImportSources{
		CassettesDir:      cassettesDir,
		ReplayOpenAPIYAML: replaySpec,
	})
	mockSrv.SetStudioHandler(studio.NewHandler(svc))
	ts := httptest.NewServer(mockSrv)
	t.Cleanup(ts.Close)
	svc.SetSelfBaseURL(ts.URL)
	return ts, svc, dataDir
}

func doJSON(t *testing.T, method, url string, payload any) (*http.Response, []byte) {
	t.Helper()
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal payload: %v", err)
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do %s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp, data
}

func TestParseCurlAllFourProtocols(t *testing.T) {
	cases := []struct {
		name      string
		curl      string
		wantProto string
		wantBase  string
		wantKey   string
		wantModel string
		wantTools bool
		wantThink bool
		wantMM    bool
	}{
		{
			name: "openai_chat_tools_multimodal",
			curl: `curl -X POST 'https://ark.cn-beijing.volces.com/api/v3/v1/chat/completions' \
  -H 'Content-Type: application/json' \
  -H 'Authorization: Bearer sk-volc-secret-123' \
  -d '{"model":"doubao-vision","stream":true,"tools":[{"type":"function","function":{"name":"get_weather"}}],"messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"data:image/png;base64,AAA"}}]}]}'`,
			wantProto: studio.ProtoChat,
			wantBase:  "https://ark.cn-beijing.volces.com/api/v3",
			wantKey:   "sk-volc-secret-123",
			wantModel: "doubao-vision",
			wantTools: true,
			wantMM:    true,
		},
		{
			name: "anthropic_messages_thinking",
			curl: `curl -sS https://api.anthropic.com/v1/messages \
  -H "x-api-key: sk-ant-secret-xyz" \
  -H "anthropic-version: 2023-06-01" \
  --data-raw '{"model":"claude-sonnet-4-5","max_tokens":1024,"stream":true,"thinking":{"type":"enabled","budget_tokens":2048},"messages":[{"role":"user","content":"hi"}]}'`,
			wantProto: studio.ProtoMessage,
			wantBase:  "https://api.anthropic.com",
			wantKey:   "sk-ant-secret-xyz",
			wantModel: "claude-sonnet-4-5",
			wantThink: true,
		},
		{
			name:      "openai_responses",
			curl:      `curl -X POST http://127.0.0.1:30000/v1/responses -H 'Authorization: Bearer sgl-key' -d '{"model":"DeepSeek-V4-Flash-Vision-Exp","input":"hello","reasoning":{"effort":"high"}}'`,
			wantProto: studio.ProtoResponses,
			wantBase:  "http://127.0.0.1:30000",
			wantKey:   "sgl-key",
			wantModel: "DeepSeek-V4-Flash-Vision-Exp",
			wantThink: true,
		},
		{
			name:      "gemini_query_key",
			curl:      `curl -X POST "https://generativelanguage.googleapis.com/v1beta/models/gemini-2.5-pro:streamGenerateContent?alt=sse&key=AIzaSecretKey" -d '{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}'`,
			wantProto: studio.ProtoGemini,
			wantBase:  "https://generativelanguage.googleapis.com",
			wantKey:   "AIzaSecretKey",
			wantModel: "gemini-2.5-pro",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			parsed, err := studio.ParseCurlCommand(tc.curl)
			if err != nil {
				t.Fatalf("ParseCurlCommand: %v", err)
			}
			if parsed.Protocol != tc.wantProto {
				t.Errorf("protocol=%q want=%q", parsed.Protocol, tc.wantProto)
			}
			if parsed.APIBaseURL != tc.wantBase {
				t.Errorf("base=%q want=%q", parsed.APIBaseURL, tc.wantBase)
			}
			if parsed.APIKey != tc.wantKey {
				t.Errorf("api_key=%q want=%q", parsed.APIKey, tc.wantKey)
			}
			if parsed.Model != tc.wantModel {
				t.Errorf("model=%q want=%q", parsed.Model, tc.wantModel)
			}
			if parsed.HasTools != tc.wantTools || parsed.HasThinking != tc.wantThink || parsed.HasMultimodal != tc.wantMM {
				t.Errorf("traits got (tools=%v,think=%v,mm=%v) want (%v,%v,%v)",
					parsed.HasTools, parsed.HasThinking, parsed.HasMultimodal, tc.wantTools, tc.wantThink, tc.wantMM)
			}
		})
	}
}

func TestHeadlessStudioAPIEndToEnd(t *testing.T) {
	ts, _, dataDir := setupStudioTestServer(t)

	// 1. OpenAPI spec route parity
	resp, specRaw := doJSON(t, http.MethodGet, ts.URL+"/api/v1/openapi.json", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/openapi.json status=%d", resp.StatusCode)
	}
	var specDoc struct {
		OpenAPI string                    `json:"openapi"`
		Paths   map[string]map[string]any `json:"paths"`
	}
	if err := json.Unmarshal(specRaw, &specDoc); err != nil {
		t.Fatalf("decode studio openapi: %v", err)
	}
	for _, route := range studio.StudioRouteCatalog() {
		ops, ok := specDoc.Paths[route.Path]
		if !ok {
			t.Errorf("studio openapi missing path %q", route.Path)
			continue
		}
		if _, ok := ops[strings.ToLower(route.Method)]; !ok {
			t.Errorf("studio openapi missing method %s on %s", route.Method, route.Path)
		}
	}

	// 2. Headless Parse cURL endpoint
	resp, body := doJSON(t, http.MethodPost, ts.URL+"/api/v1/record/parse-curl", map[string]string{
		"curl": `curl -X POST ` + ts.URL + `/v1/chat/completions -H 'Authorization: Bearer sk-never-persist' -d '{"model":"DeepSeek-V4-Flash-Vision-Exp","stream":true,"messages":[{"role":"user","content":"[mock:thinking] hi"}]}'`,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("parse-curl failed: %d %s", resp.StatusCode, string(body))
	}
	var parsed studio.ParseCurlResponse
	_ = json.Unmarshal(body, &parsed)
	if parsed.Protocol != studio.ProtoChat || parsed.APIKey != "sk-never-persist" || !parsed.Stream {
		t.Fatalf("unexpected parse-curl response: %+v", parsed)
	}

	// 3. Headless Live Record execution against local mock-llm (with secret API key that MUST NOT persist to disk!)
	resp, body = doJSON(t, http.MethodPost, ts.URL+"/api/v1/record/execute", map[string]any{
		"name":         "单轮 SSE 思考实录",
		"suite":        "smoke-recorded",
		"protocol":     "chat",
		"api_base_url": ts.URL,
		"api_key":      "sk-ultra-secret-must-not-write",
		"model":        "DeepSeek-V4-Flash-Vision-Exp",
		"provider":     "vllm",
		"has_thinking": true,
		"request_body": json.RawMessage(`{"model":"DeepSeek-V4-Flash-Vision-Exp","stream":true,"messages":[{"role":"user","content":"[mock:thinking] Explain TCP RST"}]}`),
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("record/execute failed: %d %s", resp.StatusCode, string(body))
	}
	var recOut struct {
		Scenario studio.Scenario `json:"scenario"`
		Curl     string          `json:"curl"`
	}
	if err := json.Unmarshal(body, &recOut); err != nil {
		t.Fatalf("decode record/execute: %v", err)
	}
	if recOut.Scenario.WireFormat != "SSE" || recOut.Scenario.Response.FrameCount == 0 || !recOut.Scenario.HasThinking {
		t.Fatalf("unexpected recorded scenario: wire=%s frames=%d think=%v", recOut.Scenario.WireFormat, recOut.Scenario.Response.FrameCount, recOut.Scenario.HasThinking)
	}

	// Verify API key NEVER appeared on disk inside the SSOT cassette file!
	diskRaw, err := os.ReadFile(filepath.Join(dataDir, "cassettes", recOut.Scenario.CassetteID+".json"))
	if err != nil {
		t.Fatalf("read persisted cassette json: %v", err)
	}
	if strings.Contains(string(diskRaw), "sk-ultra-secret-must-not-write") {
		t.Fatalf("SECURITY VIOLATION: API key leaked into persisted cassette file!")
	}

	// 4. Headless Mount Studio suite into mock-llm Replayer & verify zero-header replay!
	resp, body = doJSON(t, http.MethodPost, ts.URL+"/api/v1/replay/mount", map[string]any{
		"suite": "smoke-recorded",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("replay/mount failed: %d %s", resp.StatusCode, string(body))
	}
	reqReplay, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/chat/completions", strings.NewReader(`{"model":"DeepSeek-V4-Flash-Vision-Exp","stream":true,"messages":[{"role":"user","content":"[mock:thinking] Explain TCP RST"}]}`))
	reqReplay.Header.Set("Content-Type", "application/json")
	repResp, err := http.DefaultClient.Do(reqReplay)
	if err != nil {
		t.Fatalf("mounted replay call: %v", err)
	}
	_ = repResp.Body.Close()
	if repResp.Header.Get("X-Mock-Replay-Cassette") != "studio/smoke-recorded" {
		t.Fatalf("expected X-Mock-Replay-Cassette=studio/smoke-recorded, got %q", repResp.Header.Get("X-Mock-Replay-Cassette"))
	}

	// Unmount cleanly
	resp, _ = doJSON(t, http.MethodPost, ts.URL+"/api/v1/replay/unmount", map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("replay/unmount status=%d", resp.StatusCode)
	}

	// 5. Headless Replay Batch Run (with interval_ms & assertions)
	resp, body = doJSON(t, http.MethodPost, ts.URL+"/api/v1/replay/runs", map[string]any{
		"suite":        "smoke-recorded",
		"api_base_url": ts.URL,
		"model":        "DeepSeek-V4-Flash-Vision-Exp",
		"protocol":     "chat",
		"interval_ms":  10,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("replay/runs failed: %d %s", resp.StatusCode, string(body))
	}
	var run studio.ReplayRun
	if err := json.Unmarshal(body, &run); err != nil {
		t.Fatalf("decode replay run: %v", err)
	}
	if run.Total != 1 || run.Passed != 1 || run.Failed != 0 || run.Status != "completed" {
		t.Fatalf("unexpected replay run result: %+v", run)
	}

	// 6. Verify /api/v1/meta & /api/v1/scenarios filter + GET /api/v1/scenarios/{id} + PUT + DELETE
	resp, body = doJSON(t, http.MethodGet, ts.URL+"/api/v1/scenarios?provider=vllm&has_thinking=true&page=1&page_size=10", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/scenarios failed: %d", resp.StatusCode)
	}
	var page studio.ScenarioPage
	_ = json.Unmarshal(body, &page)
	if page.Total != 1 || page.Items[0].ID != recOut.Scenario.ID {
		t.Fatalf("unexpected list result: %+v", page)
	}

	resp, body = doJSON(t, http.MethodPut, ts.URL+"/api/v1/scenarios/"+recOut.Scenario.ID, map[string]any{
		"name":     "已编辑场景名",
		"provider": "tensor-RT",
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "已编辑场景名") {
		t.Fatalf("PUT scenario failed: %d %s", resp.StatusCode, string(body))
	}

	resp, _ = doJSON(t, http.MethodDelete, ts.URL+"/api/v1/scenarios/"+recOut.Scenario.ID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE scenario failed: %d", resp.StatusCode)
	}
}

func TestHeadlessRecordExecuteWriteCassetteAndRawPayload(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	tmpCassettes := t.TempDir()

	repo, err := studio.OpenRepository(ctx, studio.StorageConfig{
		Backend: "file",
		DataDir: dataDir,
	})
	if err != nil {
		t.Fatalf("OpenRepository: %v", err)
	}
	t.Cleanup(func() { _ = repo.Close() })

	mockSrv := server.NewWithOptions(50, true, nil, server.Options{
		CassettesDir: tmpCassettes,
	})
	svc := studio.NewService(repo, mockSrv, studio.ImportSources{
		CassettesDir: tmpCassettes,
	})
	mockSrv.SetStudioHandler(studio.NewHandler(svc))
	ts := httptest.NewServer(mockSrv)
	t.Cleanup(ts.Close)
	svc.SetSelfBaseURL(ts.URL)

	// 1. Live record with case_id + category + vendor_only + write_cassette (updates both Studio & disk cassette)
	resp, body := doJSON(t, http.MethodPost, ts.URL+"/api/v1/record/execute", map[string]any{
		"case_id":        "S2-02b_thinking_disabled_stream",
		"suite":          "volcengine-ark",
		"provider":       "volcanoEngine",
		"protocol":       "chat",
		"category":       "s2_thinking",
		"vendor_only":    "doubao",
		"write_cassette": "volcengine-ark/chat_completions/s2_thinking",
		"api_base_url":   ts.URL,
		"api_key":        "sk-ark-secret-never-write",
		"path":           "/v1/chat/completions",
		"request_body":   json.RawMessage(`{"model":"doubao-seed-2-0-mini-260428","stream":true,"messages":[{"role":"user","content":"hi"}]}`),
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("record/execute write_cassette failed: %d %s", resp.StatusCode, string(body))
	}
	var out struct {
		Scenario studio.Scenario `json:"scenario"`
	}
	_ = json.Unmarshal(body, &out)
	if out.Scenario.Provider != "volcengine-ark" {
		t.Fatalf("expected legacy provider alias volcanoEngine normalized to volcengine-ark, got %q", out.Scenario.Provider)
	}
	if lbl := studio.ProviderDisplayLabel(out.Scenario.Provider); lbl != "火山方舟" {
		t.Fatalf("expected ProviderDisplayLabel(volcengine-ark)=火山方舟, got %q", lbl)
	}
	if out.Scenario.Category != studio.CatThinking || out.Scenario.VendorOnly != "doubao" || out.Scenario.CassetteID != "volcengine-ark/chat_completions/s2_thinking" {
		t.Fatalf("unexpected scenario metadata: %+v", out.Scenario)
	}
	if out.Scenario.Response.ContentType == "" {
		t.Fatalf("expected Response.ContentType populated")
	}
	if _, dup := out.Scenario.Response.Headers["Content-Type"]; dup {
		t.Fatalf("Response.Headers must not duplicate Content-Type (already in Response.ContentType): %+v", out.Scenario.Response.Headers)
	}
	cassetteRaw, err := os.ReadFile(filepath.Join(tmpCassettes, "volcengine-ark", "chat_completions", "s2_thinking.json"))
	if err != nil {
		t.Fatalf("expected disk cassette written: %v", err)
	}
	if strings.Contains(string(cassetteRaw), "sk-ark-secret-never-write") {
		t.Fatalf("API key leaked into disk cassette!")
	}
	if !strings.Contains(string(cassetteRaw), "S2-02b_thinking_disabled_stream") {
		t.Fatalf("disk cassette missing case_id")
	}

	// 2. Verify filtering by category, vendor_only, and provider aliases (legacy volcanoEngine / 中文 火山方舟 / keyword 方舟)
	for _, queryPath := range []string{
		"/api/v1/scenarios?category=s2_thinking&vendor_only=doubao",
		"/api/v1/scenarios?provider=volcengine-ark",
		"/api/v1/scenarios?provider=volcanoEngine",
		"/api/v1/scenarios?provider=%E7%81%AB%E5%B1%B1%E6%96%B9%E8%88%9F",
		"/api/v1/scenarios?q=%E6%96%B9%E8%88%9F",
	} {
		resp, body = doJSON(t, http.MethodGet, ts.URL+queryPath, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s: %d", queryPath, resp.StatusCode)
		}
		var pg studio.ScenarioPage
		_ = json.Unmarshal(body, &pg)
		if pg.Total != 1 || pg.Items[0].Provider != "volcengine-ark" || pg.Items[0].VendorOnly != "doubao" || pg.Items[0].Category != studio.CatThinking {
			t.Fatalf("unexpected filtered page for %s: %+v", queryPath, pg)
		}
	}
}

func TestParseCurlVolcengineArkEndpoints(t *testing.T) {
	ts, _, _ := setupStudioTestServer(t)

	cases := []struct {
		name         string
		curl         string
		wantBase     string
		wantPath     string
		wantProto    string
		wantProvider string
		wantKey      string
	}{
		{
			name:         "anthropic_compatible_messages",
			curl:         `curl -X POST 'https://ark.cn-beijing.volces.com/api/compatible/v1/messages' -H 'x-api-key: ark-secret-123' -H 'anthropic-version: 2023-06-01' -d '{"model":"doubao-seed-2-0-mini-260428","max_tokens":128,"stream":true,"messages":[{"role":"user","content":"hi"}]}'`,
			wantBase:     "https://ark.cn-beijing.volces.com",
			wantPath:     "/api/compatible/v1/messages",
			wantProto:    studio.ProtoMessage,
			wantProvider: "volcengine-ark",
			wantKey:      "ark-secret-123",
		},
		{
			name:         "responses_v3",
			curl:         `curl -X POST 'https://ark.cn-beijing.volces.com/api/v3/responses' -H 'Authorization: Bearer ark-resp-456' -d '{"model":"doubao-seed-2-0-mini-260428","stream":false,"input":"hi"}'`,
			wantBase:     "https://ark.cn-beijing.volces.com",
			wantPath:     "/api/v3/responses",
			wantProto:    studio.ProtoResponses,
			wantProvider: "volcengine-ark",
			wantKey:      "ark-resp-456",
		},
		{
			name:         "chat_v3",
			curl:         `curl -X POST 'https://ark.cn-beijing.volces.com/api/v3/chat/completions' -H 'Authorization: Bearer ark-chat-789' -d '{"model":"doubao-seed-2-0-mini-260428","stream":true,"messages":[{"role":"user","content":"hi"}]}'`,
			wantBase:     "https://ark.cn-beijing.volces.com",
			wantPath:     "/api/v3/chat/completions",
			wantProto:    studio.ProtoChat,
			wantProvider: "volcengine-ark",
			wantKey:      "ark-chat-789",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, body := doJSON(t, http.MethodPost, ts.URL+"/api/v1/record/parse-curl", map[string]string{
				"curl": tc.curl,
			})
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("parse-curl status=%d body=%s", resp.StatusCode, string(body))
			}
			var parsed studio.ParseCurlResponse
			if err := json.Unmarshal(body, &parsed); err != nil {
				t.Fatalf("decode parse-curl: %v", err)
			}
			if parsed.APIBaseURL != tc.wantBase {
				t.Errorf("api_base_url=%q want=%q", parsed.APIBaseURL, tc.wantBase)
			}
			if parsed.Path != tc.wantPath {
				t.Errorf("path=%q want=%q", parsed.Path, tc.wantPath)
			}
			if parsed.Protocol != tc.wantProto {
				t.Errorf("protocol=%q want=%q", parsed.Protocol, tc.wantProto)
			}
			if parsed.Provider != tc.wantProvider {
				t.Errorf("provider=%q want=%q", parsed.Provider, tc.wantProvider)
			}
			if parsed.APIKey != tc.wantKey {
				t.Errorf("api_key=%q want=%q", parsed.APIKey, tc.wantKey)
			}
		})
	}
}

func TestTransparentProxyRecordAutoSyncsToStudioAndSupportsEdgeCases(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	tmpCassettes := t.TempDir()

	// Fake Volcengine Ark upstream capturing real wire details.
	fakeUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawBody, _ := io.ReadAll(r.Body)
		_ = r.Body.Close()

		// Verify X-Mock-Record-Skip-Auth sends no auth header -> authentic 401
		if r.URL.Path == "/api/v3/responses" && r.Header.Get("Authorization") == "" && r.Header.Get("x-api-key") == "" {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Error-Code", "AuthenticationError")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"code":"AuthenticationError","message":"missing credentials"}}`))
			return
		}

		// Malformed JSON + text/plain Content-Type probe
		if r.URL.Path == "/api/v3/responses" && strings.HasPrefix(r.Header.Get("Content-Type"), "text/plain") {
			if string(rawBody) != `{"model":"doubao"` {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"error":"unexpected raw body forwarded"}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Error-Code", "InvalidContentType")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"code":"InvalidContentType","message":"expected application/json"}}`))
			return
		}

		// GET /api/v3/models
		if r.Method == http.MethodGet && r.URL.Path == "/api/v3/models" {
			if r.Header.Get("Authorization") != "Bearer ark-top-secret-key" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"missing bearer"}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"doubao-seed-2-0-mini-260428"}]}`))
			return
		}

		// Anthropic /api/compatible/v1/messages SSE stream
		if r.Method == http.MethodPost && r.URL.Path == "/api/compatible/v1/messages" {
			if r.Header.Get("x-api-key") != "ark-top-secret-key" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"missing x-api-key"}`))
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"model\":\"doubao-seed-2-0-mini-260428\",\"usage\":{\"input_tokens\":10}}}\n\n"))
			_, _ = w.Write([]byte("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"PONG_PROXY\"}}\n\n"))
			_, _ = w.Write([]byte("event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"))
			return
		}

		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"unhandled path"}`))
	}))
	t.Cleanup(fakeUpstream.Close)

	repo, err := studio.OpenRepository(ctx, studio.StorageConfig{
		Backend: "file",
		DataDir: dataDir,
	})
	if err != nil {
		t.Fatalf("OpenRepository: %v", err)
	}
	t.Cleanup(func() { _ = repo.Close() })

	mockSrv := server.NewWithOptions(50, true, nil, server.Options{
		CassettesDir: tmpCassettes,
	})
	svc := studio.NewService(repo, mockSrv, studio.ImportSources{
		CassettesDir: tmpCassettes,
	})
	mockSrv.SetStudioHandler(studio.NewHandler(svc))
	ts := httptest.NewServer(mockSrv)
	t.Cleanup(ts.Close)
	svc.SetSelfBaseURL(ts.URL)

	// 1. Configure upstream profile & verify redacted status
	resp, body := doJSON(t, http.MethodPut, ts.URL+"/__mock/record/config", map[string]any{
		"default_profile": "volcengine-ark-cn-beijing",
		"profiles": map[string]any{
			"volcengine-ark-cn-beijing": map[string]any{
				"protocol": "P1_OPENAI_CHAT",
				"base_url": fakeUpstream.URL,
				"api_key":  "ark-top-secret-key",
			},
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT /__mock/record/config status=%d body=%s", resp.StatusCode, string(body))
	}
	if strings.Contains(string(body), "ark-top-secret-key") {
		t.Fatalf("api_key leaked in /__mock/record/config response!")
	}
	resp, statusBody := doJSON(t, http.MethodGet, ts.URL+"/__mock/record/status", nil)
	if resp.StatusCode != http.StatusOK || strings.Contains(string(statusBody), "ark-top-secret-key") {
		t.Fatalf("status check failed or leaked key: status=%d body=%s", resp.StatusCode, string(statusBody))
	}

	// 2. Session-mode transparent proxy recording with X-Mock-Record-Case-Id (and repeat once to verify idempotent upsert!)
	resp, body = doJSON(t, http.MethodPost, ts.URL+"/__mock/record/start", map[string]any{
		"cassette": "volcengine-ark/anthropic_messages/s1_basic",
		"profile":  "volcengine-ark-cn-beijing",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /__mock/record/start failed: %d %s", resp.StatusCode, string(body))
	}

	for attempt := 1; attempt <= 2; attempt++ {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/__mock/record/proxy/api/compatible/v1/messages",
			strings.NewReader(`{"model":"doubao-seed-2-0-mini-260428","max_tokens":128,"stream":true,"system":"concise","messages":[{"role":"user","content":"hi"}]}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("anthropic-version", "2023-06-01")
		req.Header.Set("X-Mock-Record-Case-Id", "S1-05a_system_string_multiturn_stream")
		req.Header.Set("X-Mock-Record-Description", "String system multiturn stream")
		proxyResp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("proxy attempt %d failed: %v", attempt, err)
		}
		raw, _ := io.ReadAll(proxyResp.Body)
		_ = proxyResp.Body.Close()
		if proxyResp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "PONG_PROXY") {
			t.Fatalf("proxy attempt %d unexpected resp: status=%d body=%s", attempt, proxyResp.StatusCode, string(raw))
		}
		if proxyResp.Header.Get("X-Mock-Recorded-Case") != "S1-05a_system_string_multiturn_stream" {
			t.Fatalf("expected X-Mock-Recorded-Case header, got %q", proxyResp.Header.Get("X-Mock-Recorded-Case"))
		}
	}

	resp, stopBody := doJSON(t, http.MethodPost, ts.URL+"/__mock/record/stop", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /__mock/record/stop failed: %d %s", resp.StatusCode, string(stopBody))
	}
	var stopOut struct {
		Interactions int `json:"interactions"`
	}
	_ = json.Unmarshal(stopBody, &stopOut)
	if stopOut.Interactions != 1 {
		t.Fatalf("expected idempotent upsert to keep 1 interaction, got %d (%s)", stopOut.Interactions, string(stopBody))
	}

	// 3. One-shot transparent proxy: malformed JSON + text/plain Content-Type
	reqBad, _ := http.NewRequest(http.MethodPost, ts.URL+"/__mock/record/proxy/api/v3/responses",
		strings.NewReader(`{"model":"doubao"`))
	reqBad.Header.Set("Content-Type", "text/plain")
	reqBad.Header.Set("X-Mock-Record-Cassette", "volcengine-ark/responses/s7_errors_edge")
	reqBad.Header.Set("X-Mock-Record-Case-Id", "S7-05d_wrong_content_type")
	reqBad.Header.Set("X-Mock-Record-Description", "text/plain Content-Type with malformed body")
	respBad, err := http.DefaultClient.Do(reqBad)
	if err != nil {
		t.Fatalf("proxy malformed/text-plain failed: %v", err)
	}
	badBytes, _ := io.ReadAll(respBad.Body)
	_ = respBad.Body.Close()
	if respBad.StatusCode != http.StatusBadRequest || !strings.Contains(string(badBytes), "InvalidContentType") {
		t.Fatalf("expected upstream 400 InvalidContentType, got status=%d body=%s", respBad.StatusCode, string(badBytes))
	}

	// 4. One-shot transparent proxy: GET /api/v3/models + Skip-Auth 401 probe
	reqGet, _ := http.NewRequest(http.MethodGet, ts.URL+"/__mock/record/proxy/api/v3/models", nil)
	reqGet.Header.Set("X-Mock-Record-Cassette", "volcengine-ark/auxiliary/s8_auxiliary")
	reqGet.Header.Set("X-Mock-Record-Case-Id", "S8-01a_list_models")
	reqGet.Header.Set("X-Mock-Record-Description", "GET models list")
	respGet, err := http.DefaultClient.Do(reqGet)
	if err != nil {
		t.Fatalf("proxy GET failed: %v", err)
	}
	getBytes, _ := io.ReadAll(respGet.Body)
	_ = respGet.Body.Close()
	if respGet.StatusCode != http.StatusOK || !strings.Contains(string(getBytes), "doubao-seed-2-0-mini-260428") {
		t.Fatalf("expected upstream 200 models list, got status=%d body=%s", respGet.StatusCode, string(getBytes))
	}

	reqNoAuth, _ := http.NewRequest(http.MethodPost, ts.URL+"/__mock/record/proxy/api/v3/responses",
		strings.NewReader(`{"model":"doubao-seed-2-0-mini-260428","input":"hi"}`))
	reqNoAuth.Header.Set("Content-Type", "application/json")
	reqNoAuth.Header.Set("X-Mock-Record-Cassette", "volcengine-ark/responses/s7_errors_edge")
	reqNoAuth.Header.Set("X-Mock-Record-Case-Id", "S7-06a_no_auth_header")
	reqNoAuth.Header.Set("X-Mock-Record-Skip-Auth", "true")
	respNoAuth, err := http.DefaultClient.Do(reqNoAuth)
	if err != nil {
		t.Fatalf("proxy skip-auth failed: %v", err)
	}
	noAuthBytes, _ := io.ReadAll(respNoAuth.Body)
	_ = respNoAuth.Body.Close()
	if respNoAuth.StatusCode != http.StatusUnauthorized || !strings.Contains(string(noAuthBytes), "AuthenticationError") {
		t.Fatalf("expected upstream 401 AuthenticationError, got status=%d body=%s", respNoAuth.StatusCode, string(noAuthBytes))
	}

	// 5. Verify ALL 4 proxy-recorded scenarios were AUTOMATICALLY synced into Studio without calling /api/v1/import/legacy!
	resp, listBody := doJSON(t, http.MethodGet, ts.URL+"/api/v1/scenarios?suite=volcengine-ark&page_size=20", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/scenarios status=%d", resp.StatusCode)
	}
	var page studio.ScenarioPage
	if err := json.Unmarshal(listBody, &page); err != nil {
		t.Fatalf("decode page: %v", err)
	}
	if page.Total != 4 {
		t.Fatalf("expected 4 auto-synced Studio scenarios, got %d (%s)", page.Total, string(listBody))
	}

	gotCases := make(map[string]studio.ScenarioSummary)
	for _, it := range page.Items {
		gotCases[it.CaseID] = it
	}
	if sc, ok := gotCases["S1-05a_system_string_multiturn_stream"]; !ok || sc.Category != studio.CatBasic || sc.WireFormat != "SSE" || sc.Provider != "volcengine-ark" {
		t.Fatalf("unexpected auto-synced S1 scenario: %+v", sc)
	}
	if sc, ok := gotCases["S7-05d_wrong_content_type"]; !ok || sc.Category != studio.CatErrorsEdge || sc.Status != 400 {
		t.Fatalf("unexpected auto-synced S7 text/plain scenario: %+v", sc)
	}
	if sc, ok := gotCases["S7-06a_no_auth_header"]; !ok || sc.Category != studio.CatErrorsEdge || sc.Status != 401 {
		t.Fatalf("unexpected auto-synced S7 no-auth scenario: %+v", sc)
	}
	if sc, ok := gotCases["S8-01a_list_models"]; !ok || sc.Category != studio.CatAuxiliary || sc.RequestMethod != http.MethodGet {
		t.Fatalf("unexpected auto-synced S8 GET scenario: %+v", sc)
	}

	// 6. Verify ZERO secret key leakage on disk (both cassettes & Studio dataDir)
	for _, root := range []string{tmpCassettes, dataDir} {
		_ = filepath.Walk(root, func(p string, info os.FileInfo, walkErr error) error {
			if walkErr != nil || info == nil || info.IsDir() {
				return nil
			}
			b, _ := os.ReadFile(p)
			if strings.Contains(string(b), "ark-top-secret-key") {
				t.Errorf("SECURITY VIOLATION: ark-top-secret-key leaked into %s", p)
			}
			return nil
		})
	}

	// 7. Immediately run Studio headless batch replay over all 4 proxy-recorded scenarios -> must pass 4/4!
	resp, runBody := doJSON(t, http.MethodPost, ts.URL+"/api/v1/replay/runs", map[string]any{
		"suite":       "volcengine-ark",
		"interval_ms": 0,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/v1/replay/runs failed: %d %s", resp.StatusCode, string(runBody))
	}
	var run studio.ReplayRun
	if err := json.Unmarshal(runBody, &run); err != nil {
		t.Fatalf("decode replay run: %v", err)
	}
	if run.Total != 4 || run.Passed != 4 || run.Failed != 0 {
		t.Fatalf("expected 4/4 replay pass, got passed=%d failed=%d items=%+v", run.Passed, run.Failed, run.Items)
	}
}

func TestHeadlessAPISymmetryAndPageSizeCap(t *testing.T) {
	ts, svc, _ := setupStudioTestServer(t)

	// 1. parse-curl -> record/execute direct piping (passing stringified request_body straight through!)
	resp, body := doJSON(t, http.MethodPost, ts.URL+"/api/v1/record/parse-curl", map[string]string{
		"curl": `curl -X POST '` + ts.URL + `/v1/chat/completions' -H 'Authorization: Bearer sk-pipe-test' -d '{"model":"DeepSeek-V4-Flash-Vision-Exp","stream":true,"messages":[{"role":"user","content":"Reply PONG"}]}'`,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("parse-curl failed: %d %s", resp.StatusCode, string(body))
	}
	var parsedRaw map[string]any
	if err := json.Unmarshal(body, &parsedRaw); err != nil {
		t.Fatalf("decode parse-curl map: %v", err)
	}
	if _, ok := parsedRaw["request_body_json"]; !ok {
		t.Fatalf("expected parse-curl to expose structured request_body_json alongside string request_body: %s", string(body))
	}
	// Pipe the string request_body directly into POST /api/v1/record/execute without caller json.loads()!
	resp, recBody := doJSON(t, http.MethodPost, ts.URL+"/api/v1/record/execute", map[string]any{
		"suite":        "dx-pipe-suite",
		"protocol":     parsedRaw["protocol"],
		"api_base_url": parsedRaw["api_base_url"],
		"path":         parsedRaw["path"],
		"api_key":      parsedRaw["api_key"],
		"model":        parsedRaw["model"],
		"request_body": parsedRaw["request_body"], // intentionally a JSON string!
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("record/execute with stringified request_body failed: %d %s", resp.StatusCode, string(recBody))
	}
	var recOut struct {
		Scenario studio.Scenario `json:"scenario"`
	}
	if err := json.Unmarshal(recBody, &recOut); err != nil {
		t.Fatalf("decode record/execute: %v", err)
	}
	if recOut.Scenario.WireFormat != "SSE" || recOut.Scenario.Response.FrameCount == 0 {
		t.Fatalf("expected SSE stream decoded from stringified request_body, got wire=%s frames=%d reqBody=%s",
			recOut.Scenario.WireFormat, recOut.Scenario.Response.FrameCount, string(recOut.Scenario.Request.BodyJSON))
	}
	if len(recOut.Scenario.Request.BodyJSON) == 0 || recOut.Scenario.Request.BodyJSON[0] != '{' {
		t.Fatalf("expected unwrapped JSON object in Scenario.Request.BodyJSON, got %q", string(recOut.Scenario.Request.BodyJSON))
	}

	// 2. GET /api/v1/scenarios/{id} -> mutate wrapped {"scenario": ...} -> PUT back directly!
	resp, getBody := doJSON(t, http.MethodGet, ts.URL+"/api/v1/scenarios/"+recOut.Scenario.ID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET scenario failed: %d", resp.StatusCode)
	}
	var detailEnv map[string]any
	if err := json.Unmarshal(getBody, &detailEnv); err != nil {
		t.Fatalf("decode GET detail: %v", err)
	}
	scMap := detailEnv["scenario"].(map[string]any)
	scMap["description"] = "通过包裹体直接更新"
	scMap["note"] = "测试备注持久化"
	scMap["negative_spec"] = map[string]any{
		"action":    "invalid",
		"field":     "max_tokens",
		"value":     "300000",
		"violation": "超上限",
	}
	scMap["tags"] = []string{"wrapped-put-ok", "dx-verified"}

	resp, putBody := doJSON(t, http.MethodPut, ts.URL+"/api/v1/scenarios/"+recOut.Scenario.ID, detailEnv)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("wrapped PUT scenario failed: %d %s", resp.StatusCode, string(putBody))
	}
	var putOut struct {
		Scenario studio.Scenario `json:"scenario"`
	}
	if err := json.Unmarshal(putBody, &putOut); err != nil {
		t.Fatalf("decode PUT output: %v", err)
	}
	if putOut.Scenario.Description != "通过包裹体直接更新" ||
		putOut.Scenario.Note != "测试备注持久化" ||
		putOut.Scenario.NegativeSpec == nil ||
		putOut.Scenario.NegativeSpec.Field != "max_tokens" ||
		len(putOut.Scenario.Tags) != 2 || putOut.Scenario.Tags[0] != "wrapped-put-ok" {
		t.Fatalf("wrapped PUT did not apply nested scenario fields: desc=%q note=%q neg=%+v tags=%v",
			putOut.Scenario.Description, putOut.Scenario.Note, putOut.Scenario.NegativeSpec, putOut.Scenario.Tags)
	}

	// Clean up temp scenario so legacy import counts stay exact
	_, _ = doJSON(t, http.MethodDelete, ts.URL+"/api/v1/scenarios/"+recOut.Scenario.ID, nil)

	// 3. page_size up to 1000 returns full volcengine-ark suite (225) and full catalog (683) in 1 page
	if _, err := svc.ImportLegacy(context.Background()); err != nil {
		t.Fatalf("ImportLegacy: %v", err)
	}
	resp, arkPageBody := doJSON(t, http.MethodGet, ts.URL+"/api/v1/scenarios?suite=volcengine-ark&page_size=300", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET volcengine-ark page_size=300 failed: %d", resp.StatusCode)
	}
	var arkPage studio.ScenarioPage
	_ = json.Unmarshal(arkPageBody, &arkPage)
	if arkPage.Total < 225 || len(arkPage.Items) != arkPage.Total || arkPage.TotalPages != 1 {
		t.Fatalf("expected all %d volcengine-ark scenarios on 1 page with page_size=300, got len=%d totalPages=%d",
			arkPage.Total, len(arkPage.Items), arkPage.TotalPages)
	}

	resp, allPageBody := doJSON(t, http.MethodGet, ts.URL+"/api/v1/scenarios?page_size=1000", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET all page_size=1000 failed: %d", resp.StatusCode)
	}
	var allPage studio.ScenarioPage
	_ = json.Unmarshal(allPageBody, &allPage)
	if allPage.Total < 683 || len(allPage.Items) != 1000 || allPage.TotalPages != 2 {
		t.Fatalf("expected page_size=1000 cap on %d scenarios, got len=%d totalPages=%d",
			allPage.Total, len(allPage.Items), allPage.TotalPages)
	}
}

func TestEndpointsCRUDAndFullGatewayReplayViaMockServer(t *testing.T) {
	ts, svc, _ := setupStudioTestServer(t)
	if _, err := svc.ImportLegacy(context.Background()); err != nil {
		t.Fatalf("ImportLegacy: %v", err)
	}

	// 1. Endpoints catalog starts empty (mock-llm itself is NOT managed as an endpoint)
	resp, epListBody := doJSON(t, http.MethodGet, ts.URL+"/api/v1/endpoints", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/endpoints failed: %d %s", resp.StatusCode, string(epListBody))
	}
	var epList struct {
		Items []studio.StudioEndpoint `json:"items"`
		Total int                     `json:"total"`
	}
	if err := json.Unmarshal(epListBody, &epList); err != nil {
		t.Fatalf("decode endpoints: %v", err)
	}
	if epList.Total != 0 {
		t.Fatalf("expected 0 initial endpoints (mock-llm not managed), got %d (%+v)", epList.Total, epList.Items)
	}

	// 2. Role 1: Spin up a simulated Upstream LLM inference provider, register it as kind="upstream",
	//    ping it, and execute a live recording referencing ONLY upstream_endpoint_id!
	upstreamSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer upstream-real-secret-key" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"missing upstream key"}`))
			return
		}
		if r.Header.Get("X-Upstream-Region") != "cn-beijing" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"missing region header"}`))
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/api/v3/models" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"doubao-seed-2-0-mini-260428"}]}`))
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/api/v3/chat/completions" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"id":"chatcmpl-up-1","object":"chat.completion","model":"doubao-seed-2-0-mini-260428","choices":[{"index":0,"message":{"role":"assistant","content":"PONG_UPSTREAM"},"finish_reason":"stop"}]}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(upstreamSrv.Close)

	resp, upCreatedBody := doJSON(t, http.MethodPost, ts.URL+"/api/v1/endpoints", map[string]any{
		"name":          "火山方舟实录上游",
		"kind":          "upstream",
		"provider":      "volcengine-ark",
		"base_url":      upstreamSrv.URL,
		"api_key":       "upstream-real-secret-key",
		"default_model": "doubao-seed-2-0-mini-260428",
		"headers":       map[string]string{"X-Upstream-Region": "cn-beijing"},
		"is_default":    true,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST upstream endpoint failed: %d %s", resp.StatusCode, string(upCreatedBody))
	}
	var upEp studio.StudioEndpoint
	if err := json.Unmarshal(upCreatedBody, &upEp); err != nil {
		t.Fatalf("decode upstream endpoint: %v", err)
	}
	if upEp.Kind != studio.EndpointKindUpstream || upEp.Provider != "volcengine-ark" ||
		upEp.APIKey != "" || !upEp.HasAPIKey || strings.Contains(string(upCreatedBody), "upstream-real-secret-key") {
		t.Fatalf("unexpected upstream endpoint payload: %+v raw=%s", upEp, string(upCreatedBody))
	}

	// Ping upstream endpoint (uses /api/v3/models for volcengine-ark)
	resp, upPingBody := doJSON(t, http.MethodPost, ts.URL+"/api/v1/endpoints/"+upEp.ID+"/ping", map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ping upstream failed: %d %s", resp.StatusCode, string(upPingBody))
	}
	var upPinged studio.StudioEndpoint
	_ = json.Unmarshal(upPingBody, &upPinged)
	if upPinged.LastCheckStatus != "ok" {
		t.Fatalf("expected upstream ping ok, got %+v", upPinged)
	}

	// Record a scenario using ONLY upstream_endpoint_id (secret key & base_url resolved server-side)
	resp, recBody := doJSON(t, http.MethodPost, ts.URL+"/api/v1/record/execute", map[string]any{
		"name":                 "托管上游端点录制测试",
		"suite":                "recorded-upstream-test",
		"protocol":             "chat",
		"upstream_endpoint_id": upEp.ID,
		"path":                 "/api/v3/chat/completions",
		"request_body": map[string]any{
			"stream":   false,
			"messages": []map[string]string{{"role": "user", "content": "ping"}},
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("record via upstream_endpoint_id failed: %d %s", resp.StatusCode, string(recBody))
	}
	if strings.Contains(string(recBody), "upstream-real-secret-key") {
		t.Fatalf("upstream secret leaked into recorded scenario response: %s", string(recBody))
	}
	var recOut struct {
		Scenario studio.Scenario `json:"scenario"`
	}
	_ = json.Unmarshal(recBody, &recOut)
	if recOut.Scenario.Provider != "volcengine-ark" || recOut.Scenario.Model != "doubao-seed-2-0-mini-260428" || recOut.Scenario.Response.Status != 200 {
		t.Fatalf("unexpected recorded scenario from upstream endpoint: %+v", recOut.Scenario)
	}
	// Clean up temp scenario so legacy count assertions stay clean
	_, _ = doJSON(t, http.MethodDelete, ts.URL+"/api/v1/scenarios/"+recOut.Scenario.ID, nil)

	// 3. Role 2: Spin up a simulated LLM Gateway (System Under Test) that:
	//    - enforces gateway auth (Authorization / x-api-key / x-goog-api-key == "gw-secret-token")
	//    - verifies custom header X-Gateway-Tenant == "team-a"
	//    - STRIPS ALL X-Mock-* headers and rewrites model field on valid JSON bodies
	//    - reverse-proxies (including streaming SSE with FlushInterval=-1) to mock-llm
	mockOrigin, _ := url.Parse(ts.URL)
	proxy := httputil.NewSingleHostReverseProxy(mockOrigin)
	proxy.FlushInterval = -1
	var forwardedCount int
	var strippedMockHeaderSeen bool

	gwSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"status":"ok","service":"sim-gateway"}`))
			return
		}
		authOK := r.Header.Get("Authorization") == "Bearer gw-secret-token" ||
			r.Header.Get("x-api-key") == "gw-secret-token" ||
			r.Header.Get("x-goog-api-key") == "gw-secret-token"
		if !authOK || r.Header.Get("X-Gateway-Tenant") != "team-a" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"gateway auth failed"}`))
			return
		}
		for hk := range r.Header {
			if strings.HasPrefix(strings.ToLower(hk), "x-mock-") {
				strippedMockHeaderSeen = true
				r.Header.Del(hk)
			}
		}
		if r.Body != nil && r.Method == http.MethodPost {
			raw, _ := io.ReadAll(r.Body)
			_ = r.Body.Close()
			if len(raw) > 0 && json.Valid(raw) {
				var obj map[string]any
				if json.Unmarshal(raw, &obj) == nil {
					if _, hasModel := obj["model"]; hasModel {
						obj["model"] = "gateway-rewritten-model"
						if reenc, err := json.Marshal(obj); err == nil {
							raw = reenc
						}
					}
				}
			}
			r.Body = io.NopCloser(bytes.NewReader(raw))
			r.ContentLength = int64(len(raw))
		}
		forwardedCount++
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(gwSrv.Close)

	// Register simulated gateway as a Target Endpoint via POST /api/v1/endpoints
	resp, createdBody := doJSON(t, http.MethodPost, ts.URL+"/api/v1/endpoints", map[string]any{
		"name":       "模拟 LLM 网关",
		"kind":       "target",
		"base_url":   gwSrv.URL,
		"api_key":    "gw-secret-token",
		"path_mode":  "standard_v1",
		"headers":    map[string]string{"X-Gateway-Tenant": "team-a"},
		"is_default": true,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/v1/endpoints failed: %d %s", resp.StatusCode, string(createdBody))
	}
	var gwEp studio.StudioEndpoint
	if err := json.Unmarshal(createdBody, &gwEp); err != nil {
		t.Fatalf("decode created endpoint: %v", err)
	}
	if gwEp.APIKey != "" || !gwEp.HasAPIKey || gwEp.APIKeyMasked == "" || strings.Contains(string(createdBody), "gw-secret-token") {
		t.Fatalf("expected api_key redacted in response, got %+v raw=%s", gwEp, string(createdBody))
	}

	// Ping target gateway endpoint
	resp, pingBody := doJSON(t, http.MethodPost, ts.URL+"/api/v1/endpoints/"+gwEp.ID+"/ping", map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST ping %s failed: %d %s", gwEp.ID, resp.StatusCode, string(pingBody))
	}
	var pinged studio.StudioEndpoint
	_ = json.Unmarshal(pingBody, &pinged)
	if pinged.LastCheckStatus != "ok" {
		t.Fatalf("expected ping ok for %s, got %+v", gwEp.ID, pinged)
	}

	// PUT update without api_key must preserve stored secret
	resp, updBody := doJSON(t, http.MethodPut, ts.URL+"/api/v1/endpoints/"+gwEp.ID, map[string]any{
		"name": "模拟 LLM 网关 (已更新)",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT endpoint failed: %d %s", resp.StatusCode, string(updBody))
	}
	var updated studio.StudioEndpoint
	_ = json.Unmarshal(updBody, &updated)
	if updated.Name != "模拟 LLM 网关 (已更新)" || !updated.HasAPIKey {
		t.Fatalf("expected name updated and api_key preserved, got %+v", updated)
	}

	// Pre-mount a suite to verify coordinated replay restores prior mount state cleanly
	resp, _ = doJSON(t, http.MethodPost, ts.URL+"/api/v1/replay/mount", map[string]any{
		"suite": "volcengine-ark",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("pre-mount failed: %d", resp.StatusCode)
	}

	// 4. Execute FULL 686-scenario replay against the simulated Gateway coordinated with built-in Mock Server!
	useMock := true
	resp, runBody := doJSON(t, http.MethodPost, ts.URL+"/api/v1/replay/runs", map[string]any{
		"suite":              "all",
		"target_endpoint_id": gwEp.ID,
		"use_mock_server":    useMock,
		"interval_ms":        0,
		"limit":              0,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("full replay run failed: %d %s", resp.StatusCode, string(runBody))
	}
	var run studio.ReplayRun
	if err := json.Unmarshal(runBody, &run); err != nil {
		t.Fatalf("decode full replay run: %v", err)
	}
	if run.Total < 683 || run.Failed != 0 || run.Passed != run.Total {
		var failedSamples []studio.ReplayRunItem
		for _, it := range run.Items {
			if !it.Passed && len(failedSamples) < 10 {
				failedSamples = append(failedSamples, it)
			}
		}
		t.Fatalf("expected 100%% pass across all %d scenarios through gateway->mock, got passed=%d failed=%d samples=%+v",
			run.Total, run.Passed, run.Failed, failedSamples)
	}
	if strippedMockHeaderSeen {
		t.Fatalf("gateway received X-Mock-* header during Mock-coordinated run; expected 100%% clean client traffic")
	}
	if forwardedCount != run.Total {
		t.Fatalf("expected gateway to forward all %d requests, got %d", run.Total, forwardedCount)
	}
	if !run.UseMockServer || run.TargetEndpointID != gwEp.ID || run.MockBaseURL != ts.URL {
		t.Fatalf("run metadata missing endpoint linkage: %+v", run)
	}

	// 5. Verify prior mount state was restored after the run
	st := svc.CurrentMountStatus()
	if !st.Loaded || st.ActiveCassette != "studio/volcengine-ark" {
		t.Fatalf("expected previous mount studio/volcengine-ark restored, got %+v", st)
	}

	// 6. Both managed endpoints can be deleted cleanly
	for _, epID := range []string{upEp.ID, gwEp.ID} {
		resp, _ = doJSON(t, http.MethodDelete, ts.URL+"/api/v1/endpoints/"+epID, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected endpoint %s deletion to succeed, got %d", epID, resp.StatusCode)
		}
	}
}

func TestScenarioGroupsEndpointAndFiltering(t *testing.T) {
	ts, _, _ := setupStudioTestServer(t)
	resp, body := doJSON(t, http.MethodPost, ts.URL+"/api/v1/import/legacy", map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("import legacy failed: %d %s", resp.StatusCode, string(body))
	}

	// 1. Default GET /api/v1/scenario-groups paginates at group level
	resp, body = doJSON(t, http.MethodGet, ts.URL+"/api/v1/scenario-groups?page=1&page_size=15", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/scenario-groups failed: %d %s", resp.StatusCode, string(body))
	}
	var gp studio.ScenarioGroupPage
	if err := json.Unmarshal(body, &gp); err != nil {
		t.Fatalf("decode ScenarioGroupPage: %v", err)
	}
	if gp.TotalGroups != 137 || gp.TotalScenarios != 1006 || len(gp.Items) != 15 {
		t.Fatalf("unexpected grouped page: total_groups=%d total_scenarios=%d len=%d", gp.TotalGroups, gp.TotalScenarios, len(gp.Items))
	}
	if gp.Items[0].Category != studio.CatBasic || gp.Items[0].CountTotal != 12 || len(gp.Items[0].Children) != 12 {
		t.Fatalf("expected first group to be complete 12-case s1_basic scenario, got: %+v", gp.Items[0])
	}

	// 2. Category filter collapses s3_tools (117 cases) into 13 complete groups on 1 page
	resp, body = doJSON(t, http.MethodGet, ts.URL+"/api/v1/scenario-groups?category=s3_tools&page=1&page_size=15", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/scenario-groups?category=s3_tools failed: %d %s", resp.StatusCode, string(body))
	}
	var toolsGP studio.ScenarioGroupPage
	if err := json.Unmarshal(body, &toolsGP); err != nil {
		t.Fatalf("decode tools ScenarioGroupPage: %v", err)
	}
	if toolsGP.TotalGroups != 15 || toolsGP.TotalScenarios != 177 || toolsGP.TotalPages != 1 {
		t.Fatalf("expected 15 groups / 177 scenarios / 1 page for s3_tools, got: %+v", toolsGP)
	}

	// 3. Cross-vendor divergence group (远程 URL 图片理解（同步）) exposes 200 x3 + 400 x6 + boundary note
	resp, body = doJSON(t, http.MethodGet, ts.URL+"/api/v1/scenario-groups?category=s6_multimodal&q=远程+URL+图片理解（同步）", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET s6_multimodal group failed: %d %s", resp.StatusCode, string(body))
	}
	var imgGP studio.ScenarioGroupPage
	_ = json.Unmarshal(body, &imgGP)
	if imgGP.TotalGroups != 1 || imgGP.Items[0].CountTotal != 12 || !imgGP.Items[0].HasBoundaryNote || len(imgGP.Items[0].StatusBuckets) != 2 {
		t.Fatalf("expected 1 group with 12 cases, 2 status buckets (200 & 400), and boundary note; got: %+v", imgGP)
	}

	// 4. status_group=rst isolates the single TCP RST group cleanly
	resp, body = doJSON(t, http.MethodGet, ts.URL+"/api/v1/scenario-groups?status_group=rst", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET status_group=rst failed: %d %s", resp.StatusCode, string(body))
	}
	var rstGP studio.ScenarioGroupPage
	_ = json.Unmarshal(body, &rstGP)
	if rstGP.TotalGroups != 1 || rstGP.TotalScenarios != 1 || len(rstGP.Items[0].StatusBuckets) != 1 || !rstGP.Items[0].StatusBuckets[0].IsRST {
		t.Fatalf("expected 1 RST group, got: %+v", rstGP)
	}
}

func TestScenarioGroupsHaveStableGlobalIDsAcrossFilters(t *testing.T) {
	ts, _, _ := setupStudioTestServer(t)
	resp, body := doJSON(t, http.MethodPost, ts.URL+"/api/v1/import/legacy", map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("import legacy failed: %d %s", resp.StatusCode, string(body))
	}

	type rawGroup struct {
		GroupKey   string `json:"group_key"`
		GroupTitle string `json:"group_title"`
		GroupSeqNo int    `json:"group_seq_no"`
		GroupID    string `json:"group_id"`
		Category   string `json:"category"`
	}
	type rawGroupPage struct {
		Items []rawGroup `json:"items"`
	}

	fetchGroups := func(query string) rawGroupPage {
		t.Helper()
		r, b := doJSON(t, http.MethodGet, ts.URL+"/api/v1/scenario-groups"+query, nil)
		if r.StatusCode != http.StatusOK {
			t.Fatalf("GET /api/v1/scenario-groups%s failed: %d %s", query, r.StatusCode, string(b))
		}
		var page rawGroupPage
		if err := json.Unmarshal(b, &page); err != nil {
			t.Fatalf("unmarshal %s: %v", query, err)
		}
		return page
	}

	// 1. All 137 groups must have unique, stable global GroupSeqNo (1..137) and GroupID (G001..G137).
	allPage := fetchGroups("?page=1&page_size=200")
	if len(allPage.Items) != 137 {
		t.Fatalf("expected 137 total groups, got %d", len(allPage.Items))
	}
	globalIDByKey := make(map[string]string, len(allPage.Items))
	globalSeqByKey := make(map[string]int, len(allPage.Items))
	seenIDs := make(map[string]bool, len(allPage.Items))
	for i, g := range allPage.Items {
		wantSeq := i + 1
		wantID := fmt.Sprintf("G%03d", wantSeq)
		if g.GroupSeqNo != wantSeq || g.GroupID != wantID {
			t.Fatalf("group[%d] (%s) expected seq=%d id=%q, got seq=%d id=%q",
				i, g.GroupKey, wantSeq, wantID, g.GroupSeqNo, g.GroupID)
		}
		if seenIDs[g.GroupID] {
			t.Fatalf("duplicate global group_id %q", g.GroupID)
		}
		seenIDs[g.GroupID] = true
		globalIDByKey[g.GroupKey] = g.GroupID
		globalSeqByKey[g.GroupKey] = g.GroupSeqNo
	}

	// 2. Switching module filters must NEVER reset group IDs back to 1 / G001.
	for _, cat := range []string{studio.CatBasic, studio.CatThinking, studio.CatTools, studio.CatSSEFaults} {
		catPage := fetchGroups("?category=" + cat + "&page=1&page_size=100")
		if len(catPage.Items) == 0 {
			t.Fatalf("expected non-empty groups for category %s", cat)
		}
		for _, g := range catPage.Items {
			if g.GroupID != globalIDByKey[g.GroupKey] || g.GroupSeqNo != globalSeqByKey[g.GroupKey] {
				t.Fatalf("category=%s group %s changed ID: want (%d, %q), got (%d, %q)",
					cat, g.GroupKey, globalSeqByKey[g.GroupKey], globalIDByKey[g.GroupKey], g.GroupSeqNo, g.GroupID)
			}
		}
		if cat == studio.CatThinking && catPage.Items[0].GroupID == "G001" {
			t.Fatalf("s2_thinking first group must not reset to G001; got %+v", catPage.Items[0])
		}
	}

	// 3. Single filtered group (status_group=rst) preserves its exact global group ID.
	rstPage := fetchGroups("?status_group=rst")
	if len(rstPage.Items) != 1 {
		t.Fatalf("expected 1 RST group, got %d", len(rstPage.Items))
	}
	rstGroup := rstPage.Items[0]
	if rstGroup.GroupID != globalIDByKey[rstGroup.GroupKey] || rstGroup.GroupSeqNo <= 100 {
		t.Fatalf("expected RST group to keep global ID %q (seq>100), got (%d, %q)",
			globalIDByKey[rstGroup.GroupKey], rstGroup.GroupSeqNo, rstGroup.GroupID)
	}

	// 4. Searching by group_id (e.g. G006 or RST group's G119) locates that exact group.
	qPage := fetchGroups("?q=G006")
	if len(qPage.Items) != 1 || qPage.Items[0].GroupID != "G006" {
		t.Fatalf("expected ?q=G006 to return single group G006, got %+v", qPage.Items)
	}
	qRstPage := fetchGroups("?q=" + rstGroup.GroupID)
	if len(qRstPage.Items) != 1 || qRstPage.Items[0].GroupKey != rstGroup.GroupKey {
		t.Fatalf("expected ?q=%s to return RST group %s, got %+v", rstGroup.GroupID, rstGroup.GroupKey, qRstPage.Items)
	}
}

func TestResponsesReasoningTextExtractionAndThinkingDimensions(t *testing.T) {
	// 1. Regression test (Red -> Green): Responses sync JSON with output[].content[].reasoning_text
	// must extract ThinkingPreview and HasThinking=true (SGLang Responses format).
	sc := &studio.Scenario{
		ID:         "test-resp-reasoning-text",
		CaseID:     "S2-01a_default_thinking_sync",
		Name:       "默认思考状态同步对话",
		Suite:      "sglang-router",
		Provider:   "sglang",
		Protocol:   studio.ProtoResponses,
		Category:   studio.CatThinking,
		WireFormat: "JSON",
		Request: studio.ScenarioRequest{
			Method:   "POST",
			Path:     "/v1/responses",
			BodyJSON: json.RawMessage(`{"model":"DeepSeek-V4-Flash-Vision-Exp","stream":false,"input":"Hi"}`),
		},
		Response: studio.ScenarioResponse{
			Status: 200,
			JSONBody: json.RawMessage(`{
				"id":"resp_1","object":"response","status":"completed",
				"output":[
					{"id":"rs_1","type":"reasoning","summary":[],"content":[{"type":"reasoning_text","text":"We should greet politely."}]},
					{"id":"msg_1","type":"message","role":"assistant","content":[{"type":"output_text","text":"Hello!"}]}
				]
			}`),
		},
	}
	studio.DetectAndEnrichTraits(sc)
	if !sc.HasThinking || !strings.Contains(sc.Response.ThinkingPreview, "We should greet politely.") {
		t.Fatalf("expected Responses reasoning_text extracted into ThinkingPreview, got has_thinking=%v preview=%q",
			sc.HasThinking, sc.Response.ThinkingPreview)
	}

	// 2. Full catalog 4-dimension structured thinking filter & canonical group verification via HTTP API
	ts, _, _ := setupStudioTestServer(t)
	resp, body := doJSON(t, http.MethodPost, ts.URL+"/api/v1/import/legacy", map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("import legacy failed: %d %s", resp.StatusCode, string(body))
	}

	type rawThinkSpec struct {
		Intent    string `json:"intent"`
		Mechanism string `json:"mechanism"`
		Level     string `json:"level"`
		Effect    string `json:"effect"`
	}
	type rawEffectBucket struct {
		Effect string `json:"effect"`
		Label  string `json:"label"`
		Count  int    `json:"count"`
	}
	type rawChild struct {
		ID           string        `json:"id"`
		Suite        string        `json:"suite"`
		Protocol     string        `json:"protocol"`
		VendorOnly   string        `json:"vendor_only"`
		ThinkingSpec *rawThinkSpec `json:"thinking_spec"`
	}
	type rawGroup struct {
		GroupID         string            `json:"group_id"`
		GroupKey        string            `json:"group_key"`
		GroupTitle      string            `json:"group_title"`
		VendorOnly      string            `json:"vendor_only"`
		CountTotal      int               `json:"count_total"`
		ThinkingSpec    *rawThinkSpec     `json:"thinking_spec"`
		ThinkingEffects []rawEffectBucket `json:"thinking_effects"`
		Children        []rawChild        `json:"children"`
	}
	type rawGroupPage struct {
		TotalGroups    int        `json:"total_groups"`
		TotalScenarios int        `json:"total_scenarios"`
		Items          []rawGroup `json:"items"`
	}

	fetch := func(path string) rawGroupPage {
		t.Helper()
		r, b := doJSON(t, http.MethodGet, ts.URL+path, nil)
		if r.StatusCode != http.StatusOK {
			t.Fatalf("GET %s failed: %d %s", path, r.StatusCode, string(b))
		}
		var out rawGroupPage
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatalf("decode %s: %v", path, err)
		}
		return out
	}

	// 2a. Effort gradient intent returns 5 ordered 12/12 groups (4 suites x 3 protocols)
	effortPage := fetch("/api/v1/scenario-groups?category=s2_thinking&thinking_intent=effort&page_size=50")
	wantLevels := []string{"minimal", "low", "medium", "high", "xhigh"}
	if effortPage.TotalGroups != 5 || effortPage.TotalScenarios != 60 || len(effortPage.Items) != 5 {
		t.Fatalf("expected 5 effort groups / 60 cases, got groups=%d scenarios=%d", effortPage.TotalGroups, effortPage.TotalScenarios)
	}
	for i, wantLvl := range wantLevels {
		g := effortPage.Items[i]
		if g.CountTotal != 12 || g.ThinkingSpec == nil || g.ThinkingSpec.Level != wantLvl || g.ThinkingSpec.Mechanism != "effort_param" {
			t.Fatalf("effort[%d] want 12 cases level=%q effort_param, got count=%d spec=%+v (%s)", i, wantLvl, g.CountTotal, g.ThinkingSpec, g.GroupTitle)
		}
	}

	// 2b. Silent no-op effect filter isolates the exact 4 real silent-ignore thinking pitfalls
	noopPage := fetch("/api/v1/scenario-groups?category=s2_thinking&thinking_effect=silent_noop&page_size=50")
	if noopPage.TotalScenarios != 4 || noopPage.TotalGroups != 3 {
		t.Fatalf("expected 3 groups / 4 silent_noop scenarios (volcengine effort=none, worker message ctk, 2x qwen enable_thinking), got groups=%d scenarios=%d items=%+v",
			noopPage.TotalGroups, noopPage.TotalScenarios, noopPage.Items)
	}

	// 2c. Merged DeepSeek CTK thinking=false group covers all 3 protocols x 2 SGLang targets (6 cases)
	ctkPage := fetch("/api/v1/scenario-groups?category=s2_thinking&thinking_mechanism=ctk_deepseek&thinking_level=off&page_size=20")
	if ctkPage.TotalGroups != 1 || ctkPage.TotalScenarios != 6 || ctkPage.Items[0].VendorOnly != "sglang" {
		t.Fatalf("expected 1 merged 6-case DeepSeek CTK disable group (sglang), got groups=%d scenarios=%d items=%+v",
			ctkPage.TotalGroups, ctkPage.TotalScenarios, ctkPage.Items)
	}

	// 2d. Meta facets expose all 4 closed-enum thinking dimensions
	_, metaRaw := doJSON(t, http.MethodGet, ts.URL+"/api/v1/meta", nil)
	var metaDoc struct {
		Facets struct {
			ThinkingIntents    []studio.FacetCount `json:"thinking_intents"`
			ThinkingMechanisms []studio.FacetCount `json:"thinking_mechanisms"`
			ThinkingLevels     []studio.FacetCount `json:"thinking_levels"`
			ThinkingEffects    []studio.FacetCount `json:"thinking_effects"`
		} `json:"facets"`
	}
	_ = json.Unmarshal(metaRaw, &metaDoc)
	if len(metaDoc.Facets.ThinkingIntents) != 5 || len(metaDoc.Facets.ThinkingMechanisms) != 6 || len(metaDoc.Facets.ThinkingEffects) != 4 {
		t.Fatalf("expected structured thinking facets (5 intents, 6 mechanisms, 4 effects), got: %+v", metaDoc.Facets)
	}
}

func TestCoverageMatrixCartesianDrilldown(t *testing.T) {
	ts, _, _ := setupStudioTestServer(t)
	resp, body := doJSON(t, http.MethodPost, ts.URL+"/api/v1/import/legacy", map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("import legacy failed: %d %s", resp.StatusCode, string(body))
	}

	// 1. Default returns all 11 pure input dimensions (no status/category/suite) and covers all 714 scenarios.
	resp, body = doJSON(t, http.MethodGet, ts.URL+"/api/v1/coverage-matrix", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/coverage-matrix failed: %d %s", resp.StatusCode, string(body))
	}
	var full studio.CoverageMatrixResponse
	if err := json.Unmarshal(body, &full); err != nil {
		t.Fatalf("decode full coverage matrix: %v", err)
	}
	if full.TotalScenarios != 1006 || full.TotalDimensions != 11 || len(full.ActiveDimensions) != 11 {
		t.Fatalf("unexpected full matrix metadata: scenarios=%d dims=%d active=%d",
			full.TotalScenarios, full.TotalDimensions, len(full.ActiveDimensions))
	}
	for _, banned := range []string{"status", "category", "suite"} {
		for _, d := range full.ActiveDimensions {
			if d == banned {
				t.Fatalf("control-plane/outcome field %q must not be a matrix dimension: %v", banned, full.ActiveDimensions)
			}
		}
	}

	// 2. Drill-down subset ?dims=protocol,effort computes exact Cartesian product (|protocol| x |effort|).
	resp, body = doJSON(t, http.MethodGet, ts.URL+"/api/v1/coverage-matrix?dims=protocol,effort&page_size=50", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET drilldown failed: %d %s", resp.StatusCode, string(body))
	}
	var sub studio.CoverageMatrixResponse
	if err := json.Unmarshal(body, &sub); err != nil {
		t.Fatalf("decode drilldown: %v", err)
	}
	dimSize := make(map[string]int, len(sub.AvailableDimensions))
	for _, dm := range sub.AvailableDimensions {
		dimSize[dm.Key] = dm.DistinctCount
	}
	wantProd := fmt.Sprintf("%d", dimSize["protocol"]*dimSize["effort"])
	if len(sub.ActiveDimensions) != 2 || dimSize["protocol"] != 3 || dimSize["effort"] < 7 || sub.CartesianProduct != wantProd {
		t.Fatalf("expected 2 dims and cartesian_product=%s (3 protocols x %d effort values), got active=%v prod=%q overflow=%v",
			wantProd, dimSize["effort"], sub.ActiveDimensions, sub.CartesianProduct, sub.CartesianOverflow)
	}
	if sub.CoveredCombinations < 21 || sub.CoveredCombinations > dimSize["protocol"]*dimSize["effort"] || sub.CoverageRatio <= 0 || sub.CoverageRatio > 100 {
		t.Fatalf("unexpected coverage ratio for protocol x effort: %d/%s (%.2f%%)",
			sub.CoveredCombinations, sub.CartesianProduct, sub.CoverageRatio)
	}
	sumScenarios := 0
	for _, row := range sub.Rows {
		sumScenarios += row.ScenarioCount
		if len(row.GroupIDs) == 0 || len(row.SampleScenarios) == 0 {
			t.Fatalf("row %s missing jump metadata: %+v", row.TupleKey, row)
		}
	}
	if sumScenarios != 1006 {
		t.Fatalf("expected row counts to sum to 1006, got %d", sumScenarios)
	}
}
