package studio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateway/mock-llm/internal/cassette"
	"gateway/mock-llm/internal/sse"
)

func TestEvaluateAssertions_AllTypes_JSONPass(t *testing.T) {
	body := []byte(`{
		"id": "resp_123",
		"output": [
			{"type": "reasoning", "summary": [{"type": "summary_text", "text": "thinking..."}]},
			{"type": "message", "content": [{"type": "output_text", "text": "The answer is 42."}]}
		],
		"choices": [
			{"message": {"role": "assistant", "tool_calls": [{"id": "call_1", "function": {"name": "get_weather"}}]}}
		],
		"usage": {
			"output_tokens_details": {"reasoning_tokens": 128}
		}
	}`)

	sc := &Scenario{
		ID: "sc-json-pass",
		Assertions: []ScenarioAssertion{
			{ID: "a1", Type: "status_eq", Expected: "200", Label: "HTTP 200"},
			{ID: "a2", Type: "wire_format_eq", Expected: "JSON", Label: "Wire format JSON"},
			{ID: "a3", Type: "json_path_exists", Target: "choices[0].message.tool_calls", Label: "Tool calls exist"},
			{ID: "a4", Type: "json_path_eq", Target: "output[].type", Expected: "reasoning", Label: "Reasoning block present"},
			{ID: "a5", Type: "json_path_nonempty", Target: "usage.output_tokens_details.reasoning_tokens", Label: "Reasoning tokens > 0"},
			{ID: "a6", Type: "text_contains", Target: "output[].content[].text", Expected: "42", Label: "Answer contains 42"},
		},
	}

	passed, results, summary := EvaluateAssertions(sc, 200, cassette.FormatJSON, body, nil)
	if !passed {
		t.Fatalf("expected pass, got fail: summary=%s results=%+v", summary, results)
	}
	if len(results) != 6 {
		t.Fatalf("expected 6 results, got %d", len(results))
	}
	for _, r := range results {
		if !r.Passed {
			t.Errorf("assertion %s (%s) unexpectedly failed: %s", r.ID, r.Type, r.Message)
		}
	}
	if !strings.Contains(summary, "6/6 assertions passed") {
		t.Errorf("unexpected summary: %q", summary)
	}
}

func TestEvaluateAssertions_WildcardCatchesDroppedReasoning(t *testing.T) {
	droppedBody := []byte(`{
		"id": "resp_456",
		"output": [
			{"type": "message", "content": [{"type": "output_text", "text": "Only text, no reasoning."}]}
		],
		"usage": {
			"output_tokens_details": {"reasoning_tokens": 0}
		}
	}`)

	sc := &Scenario{
		ID: "sc-reasoning-dropped",
		Assertions: []ScenarioAssertion{
			{ID: "a1", Type: "status_eq", Expected: "200"},
			{ID: "a2", Type: "json_path_eq", Target: "output[].type", Expected: "reasoning", Label: "must keep reasoning"},
			{ID: "a3", Type: "json_path_nonempty", Target: "usage.output_tokens_details.reasoning_tokens", Label: "reasoning_tokens > 0"},
		},
	}

	passed, results, summary := EvaluateAssertions(sc, 200, cassette.FormatJSON, droppedBody, nil)
	if passed {
		t.Fatalf("expected failure when reasoning is dropped, got pass: %s", summary)
	}
	if !results[0].Passed {
		t.Errorf("status_eq should pass")
	}
	if results[1].Passed {
		t.Errorf("output[].type == reasoning should fail when dropped")
	}
	if results[2].Passed {
		t.Errorf("reasoning_tokens nonempty should fail when 0")
	}
	if !strings.Contains(summary, "must keep reasoning") {
		t.Errorf("summary should mention first failed assertion, got: %q", summary)
	}
}

func TestEvaluateAssertions_SSE(t *testing.T) {
	frames := []sse.Frame{
		{Event: "response.created", Data: `{"type":"response.created","response":{"id":"r1"}}`},
		{Event: "response.output_text.delta", Data: `{"type":"response.output_text.delta","delta":"hello world"}`},
		{Event: "response.completed", Data: `{"type":"response.completed","response":{"output":[{"type":"reasoning"}],"usage":{"total_tokens":55}}}`, IsDone: true, IsUsage: true},
	}

	sc := &Scenario{
		ID: "sc-sse",
		Assertions: []ScenarioAssertion{
			{ID: "s1", Type: "wire_format_eq", Expected: "SSE"},
			{ID: "s2", Type: "sse_event_exists", Target: "response.output_text.delta"},
			{ID: "s3", Type: "sse_has_terminator"},
			{ID: "s4", Type: "sse_has_usage"},
			{ID: "s5", Type: "text_contains", Expected: "hello world"},
			{ID: "s6", Type: "json_path_eq", Target: "response.output[].type", Expected: "reasoning"},
		},
	}

	passed, results, summary := EvaluateAssertions(sc, 200, cassette.FormatSSE, nil, frames)
	if !passed {
		t.Fatalf("expected SSE assertions pass, got fail: %s %+v", summary, results)
	}

	// Missing terminator & usage should fail.
	incomplete := []sse.Frame{
		{Event: "message_start", Data: `{"type":"message_start"}`},
	}
	scFail := &Scenario{
		Assertions: []ScenarioAssertion{
			{ID: "f1", Type: "sse_event_exists", Target: "content_block_delta"},
			{ID: "f2", Type: "sse_has_terminator"},
			{ID: "f3", Type: "sse_has_usage"},
		},
	}
	passed2, res2, _ := EvaluateAssertions(scFail, 200, cassette.FormatSSE, nil, incomplete)
	if passed2 {
		t.Fatalf("expected incomplete SSE to fail")
	}
	for _, r := range res2 {
		if r.Passed {
			t.Errorf("expected %s to fail on incomplete SSE", r.ID)
		}
	}
}

func TestEvaluateAssertions_WarnVsErrorSeverity(t *testing.T) {
	body := []byte(`{"id":"1","text":"ok"}`)

	scWarnOnly := &Scenario{
		Assertions: []ScenarioAssertion{
			{ID: "e1", Type: "status_eq", Expected: "200", Severity: "error"},
			{ID: "w1", Type: "json_path_exists", Target: "missing_optional", Severity: "warn", Label: "optional field"},
		},
	}
	passed, results, summary := EvaluateAssertions(scWarnOnly, 200, cassette.FormatJSON, body, nil)
	if !passed {
		t.Fatalf("warn-only failure should NOT fail overall, got: %s", summary)
	}
	if results[1].Passed || results[1].Severity != "warn" {
		t.Fatalf("expected warn result to be recorded as failed warn, got %+v", results[1])
	}
	if !strings.Contains(summary, "1 warn") {
		t.Errorf("expected warn count in summary, got %q", summary)
	}

	scDefaultError := &Scenario{
		Assertions: []ScenarioAssertion{
			{ID: "e1", Type: "status_eq", Expected: "200"},
			{ID: "e2", Type: "json_path_exists", Target: "missing_required"}, // empty severity defaults to error
		},
	}
	passed2, results2, _ := EvaluateAssertions(scDefaultError, 200, cassette.FormatJSON, body, nil)
	if passed2 {
		t.Fatalf("default severity (error) failure must fail overall")
	}
	if results2[1].Severity != "error" {
		t.Errorf("expected default severity 'error', got %q", results2[1].Severity)
	}
}

func TestFileRepository_PersistsAssertionsSSOT(t *testing.T) {
	dir := t.TempDir()
	cDir := t.TempDir()
	repo := NewFileRepositoryWithCassettes(dir, cDir)
	ctx := context.Background()
	if err := repo.Init(ctx); err != nil {
		t.Fatalf("init: %v", err)
	}

	want := []ScenarioAssertion{
		{ID: "a1", Type: "status_eq", Expected: "200", Label: "status 200", Severity: "error"},
		{ID: "a2", Type: "json_path_eq", Target: "output[].type", Expected: "reasoning", Severity: "warn"},
	}
	sc := &Scenario{
		ID:         "assert-ssot-1",
		Name:       "Assertion SSOT Test",
		Suite:      "test-suite",
		Provider:   "sglang",
		Protocol:   ProtoResponses,
		WireFormat: cassette.FormatJSON,
		Assertions: want,
		Request:    ScenarioRequest{Method: "POST", Path: "/v1/responses"},
		Response:   ScenarioResponse{Status: 200, JSONBody: json.RawMessage(`{"output":[{"type":"reasoning"}]}`)},
	}
	if _, err := repo.UpsertScenario(ctx, sc); err != nil {
		t.Fatalf("upsert: %v", err)
	}

	sum := sc.ToSummary(false)
	if sum.AssertionCount != 2 {
		t.Fatalf("expected summary AssertionCount=2, got %d", sum.AssertionCount)
	}

	// Reload from disk to verify SSOT round-trip.
	repo2 := NewFileRepositoryWithCassettes(dir, cDir)
	if err := repo2.Init(ctx); err != nil {
		t.Fatalf("reload init: %v", err)
	}
	got, err := repo2.GetScenario(ctx, "assert-ssot-1")
	if err != nil {
		t.Fatalf("get after reload: %v", err)
	}
	if len(got.Assertions) != 2 {
		t.Fatalf("expected 2 persisted assertions, got %d", len(got.Assertions))
	}
	if got.Assertions[1].Target != "output[].type" || got.Assertions[1].Severity != "warn" {
		t.Fatalf("unexpected reloaded assertion: %+v", got.Assertions[1])
	}
}

func TestReplayRunner_UsesDeclarativeAssertions(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"output":[{"type":"message"}]}`))
	}))
	defer srv.Close()

	sc := &Scenario{
		ID:         "replay-assert-1",
		Name:       "Replay checks reasoning",
		Protocol:   ProtoResponses,
		WireFormat: cassette.FormatJSON,
		Request:    ScenarioRequest{Method: "POST", Path: "/v1/responses", BodyJSON: json.RawMessage(`{"model":"x"}`)},
		Response:   ScenarioResponse{Status: 200},
		Assertions: []ScenarioAssertion{
			{ID: "a1", Type: "status_eq", Expected: "200"},
			{ID: "a2", Type: "json_path_eq", Target: "output[].type", Expected: "reasoning", Label: "has reasoning"},
		},
	}

	item := executeSingleReplayScenario(context.Background(), srv.Client(), sc, singleReplayOpts{
		targetBase: srv.URL,
	})
	if item.Passed {
		t.Fatalf("expected replay item to FAIL when declarative assertion fails, got summary=%s", item.AssertionSummary)
	}
	if len(item.AssertionResults) != 2 {
		t.Fatalf("expected 2 assertion results, got %d", len(item.AssertionResults))
	}
	if !item.AssertionResults[0].Passed || item.AssertionResults[1].Passed {
		t.Fatalf("unexpected assertion results: %+v", item.AssertionResults)
	}

	// Backwards compatibility: without Assertions, status + wire format match passes.
	scNoAssert := *sc
	scNoAssert.Assertions = nil
	itemLegacy := executeSingleReplayScenario(context.Background(), srv.Client(), &scNoAssert, singleReplayOpts{
		targetBase: srv.URL,
	})
	if !itemLegacy.Passed {
		t.Fatalf("expected legacy replay item without assertions to PASS, got %s", itemLegacy.AssertionSummary)
	}
	if len(itemLegacy.AssertionResults) != 0 {
		t.Fatalf("expected empty assertion_results when no assertions configured")
	}
}
