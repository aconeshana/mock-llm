package cassette

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateway/mock-llm/internal/directive"
)

func TestRecorderPersistsSanitizedRequestBodyAndHeaders(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"msg_1","type":"message","role":"assistant","content":[{"type":"text","text":"pong"}]}`))
	}))
	defer upstream.Close()

	dir := t.TempDir()
	rec := NewRecorder(dir, UpstreamConfig{
		DefaultProfile: "test-anthropic",
		Profiles: map[string]UpstreamProfile{
			"test-anthropic": {
				Protocol: directive.ProtoAnthropic,
				BaseURL:  upstream.URL,
				APIKey:   "sk-super-secret-upstream-key",
			},
		},
	})

	reqBody := []byte(`{"model":"claude-sonnet-4-5","max_tokens":128,"stream":false,"messages":[{"role":"user","content":"hello verbatim"}]}`)
	httpReq := httptest.NewRequest(http.MethodPost, "/v1/messages", bytes.NewReader(reqBody))
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("anthropic-version", "2023-06-01")
	httpReq.Header.Set("anthropic-beta", "interleaved-thinking-2025-05-14")
	httpReq.Header.Set("Authorization", "Bearer sk-client-secret-token")
	httpReq.Header.Set("x-api-key", "sk-client-x-api-key")
	httpReq.Header.Set("x-goog-api-key", "goog-secret")
	httpReq.Header.Set("api-key", "azure-secret")
	httpReq.Header.Set("Cookie", "session=secret-cookie")
	httpReq.Header.Set("X-Mock-Record-Cassette", "tdd/verbatim_req")
	httpReq.Header.Set("X-Mock-Record-Overwrite", "true")

	d, err := directive.Parse(httpReq, reqBody, "")
	if err != nil {
		t.Fatalf("parse directive: %v", err)
	}

	rr := httptest.NewRecorder()
	status, _, err := rec.ProxyAndRecord(rr, httpReq, "/v1/messages", reqBody, d, "tdd/verbatim_req", "test-anthropic", true, "tdd test")
	if err != nil {
		t.Fatalf("ProxyAndRecord failed: %v", err)
	}
	if status != http.StatusOK {
		t.Fatalf("status=%d want=200", status)
	}

	rep := NewReplayer(dir)
	tape, err := rep.ReadCassette("tdd/verbatim_req")
	if err != nil {
		t.Fatalf("ReadCassette: %v", err)
	}
	if len(tape.Interactions) != 1 {
		t.Fatalf("interactions=%d want=1", len(tape.Interactions))
	}

	gotReq := tape.Interactions[0].Request
	if len(gotReq.BodyJSON) == 0 {
		t.Fatalf("expected recorded Request.BodyJSON to be populated, got empty")
	}
	var gotCompact, wantCompact bytes.Buffer
	if err := json.Compact(&gotCompact, gotReq.BodyJSON); err != nil {
		t.Fatalf("compact got BodyJSON: %v", err)
	}
	if err := json.Compact(&wantCompact, reqBody); err != nil {
		t.Fatalf("compact want BodyJSON: %v", err)
	}
	if !bytes.Equal(gotCompact.Bytes(), wantCompact.Bytes()) {
		t.Fatalf("BodyJSON mismatch:\ngot:  %s\nwant: %s", gotCompact.String(), wantCompact.String())
	}

	if gotReq.Headers == nil {
		t.Fatalf("expected sanitized Request.Headers to be populated, got nil")
	}
	if gotReq.Headers["Content-Type"] != "application/json" {
		t.Errorf("expected Content-Type header preserved, got %q", gotReq.Headers["Content-Type"])
	}
	if gotReq.Headers["Anthropic-Version"] != "2023-06-01" && gotReq.Headers["anthropic-version"] != "2023-06-01" {
		t.Errorf("expected anthropic-version header preserved, got %+v", gotReq.Headers)
	}
	for hk, hv := range gotReq.Headers {
		lower := strings.ToLower(hk)
		if strings.Contains(lower, "auth") || strings.Contains(lower, "key") || strings.Contains(lower, "cookie") || strings.HasPrefix(lower, "x-mock-record-") {
			t.Errorf("sensitive or control header leaked into recorded Request.Headers: %s=%s", hk, hv)
		}
		if strings.Contains(hv, "secret") {
			t.Errorf("secret value leaked in header %s=%s", hk, hv)
		}
	}

	// Verify exact-request replay matching works on the newly recorded cassette.
	if _, err := rep.Load(LoadReplayRequest{Cassette: "tdd/verbatim_req", MatchMode: MatchModeRequest}); err != nil {
		t.Fatalf("Load MatchModeRequest: %v", err)
	}
	exact := findExactRequestMatch(tape.Interactions, nil, MatchQuery{
		Method:  http.MethodPost,
		Path:    "/v1/messages",
		Headers: httpReq.Header,
		RawBody: reqBody,
	}, nil, true)
	if exact == nil {
		t.Fatalf("expected findExactRequestMatch to match newly recorded cassette")
	}
}

func TestReplayerLoadDirect(t *testing.T) {
	rep := NewReplayer(t.TempDir())
	tape := &Cassette{
		SchemaVersion:   SchemaVersion,
		ID:              "studio/in-memory-suite",
		Description:     "direct mounted cassette",
		RecordedAt:      "2026-12-21T00:00:00Z",
		RepeatTrackTail: true,
		Interactions: []Interaction{
			{
				Seq:        1,
				CaseID:     "DIRECT-01",
				Track:      TrackMainTurn,
				Protocol:   directive.ProtoOpenAIChat,
				WireFormat: FormatJSON,
				Request: RecordedRequest{
					Method:   http.MethodPost,
					Path:     "/v1/chat/completions",
					Model:    "gpt-4o",
					BodyJSON: json.RawMessage(`{"model":"gpt-4o","messages":[{"role":"user","content":"ping"}]}`),
				},
				Response: RecordedResponse{
					Status:      http.StatusOK,
					ContentType: "application/json",
					JSONBody:    json.RawMessage(`{"id":"chatcmpl_1","choices":[{"message":{"role":"assistant","content":"pong"}}]}`),
				},
			},
		},
	}
	if err := rep.LoadDirect(tape, MatchModeRequest); err != nil {
		t.Fatalf("LoadDirect: %v", err)
	}
	if rep.ActiveID() != "studio/in-memory-suite" || rep.MatchMode() != MatchModeRequest {
		t.Fatalf("unexpected active state: id=%q mode=%q", rep.ActiveID(), rep.MatchMode())
	}
	it, _, err := rep.Match(MatchQuery{
		Method:  http.MethodPost,
		Path:    "/v1/chat/completions",
		RawBody: []byte(`{"messages":[{"content":"ping","role":"user"}],"model":"gpt-4o"}`),
	})
	if err != nil || it == nil || it.CaseID != "DIRECT-01" {
		t.Fatalf("Match after LoadDirect failed: it=%+v err=%v", it, err)
	}
}

func TestParseSSEStreamIgnoresNullUsage(t *testing.T) {
	rawSSE := strings.Join([]string{
		`data: {"id":"chunk-1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"content":"Hi"}}],"usage":null}`,
		"",
		`data: {"id":"chunk-2","object":"chat.completion.chunk","choices":[],"usage":{"prompt_tokens":12,"completion_tokens":4,"total_tokens":16}}`,
		"",
		`data: [DONE]`,
		"",
	}, "\n")

	frames := ParseSSEStream([]byte(rawSSE))
	if len(frames) != 3 {
		t.Fatalf("expected 3 frames, got %d", len(frames))
	}
	if frames[0].IsUsage {
		t.Fatalf("chunk with \"usage\":null must NOT be marked IsUsage=true")
	}
	if !frames[1].IsUsage {
		t.Fatalf("chunk with real usage object must be marked IsUsage=true")
	}
	if frames[2].IsUsage || !frames[2].IsDone {
		t.Fatalf("[DONE] frame flags wrong: IsUsage=%v IsDone=%v", frames[2].IsUsage, frames[2].IsDone)
	}
}


