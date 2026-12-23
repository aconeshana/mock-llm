package studio

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func boolPtr(v bool) *bool { return &v }

func TestFileRepositoryCRUDFilterPaginationAndReload(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	repo, err := OpenRepository(ctx, StorageConfig{
		Backend: "file",
		DataDir: dir,
	})
	if err != nil {
		t.Fatalf("OpenRepository(file): %v", err)
	}
	if repo.BackendName() != "file" {
		t.Fatalf("BackendName=%q want=file", repo.BackendName())
	}

	if _, err := repo.UpsertSuite(ctx, TestSuite{
		ID:          "sglang-router",
		Name:        "SGLang Router",
		Description: "Real sgl-router wire suite",
		Provider:    "sglang",
		Builtin:     true,
	}); err != nil {
		t.Fatalf("UpsertSuite: %v", err)
	}

	seed := []*Scenario{
		{
			ID:         "s1",
			CaseID:     "S1-01",
			Name:       "单轮 JSON",
			SourceType: SourceRecorded,
			Suite:      "sglang-router",
			Provider:   "sglang",
			Protocol:   ProtoChat,
			WireFormat: "JSON",
			Model:      "DeepSeek-V4",
			Request: ScenarioRequest{
				Method:   "POST",
				Path:     "/v1/chat/completions",
				BodyJSON: json.RawMessage(`{"model":"DeepSeek-V4","stream":false}`),
			},
			Response: ScenarioResponse{
				Status:      400,
				JSONBody:    json.RawMessage(`{"error":{"message":"invalid param"}}`),
				TextPreview: "invalid param",
			},
		},
		{
			ID:           "s2",
			CaseID:       "S2-01",
			Name:         "单轮 SSE 思考 + 工具",
			SourceType:   SourceRecorded,
			Suite:        "sglang-router",
			Provider:     "sglang",
			Protocol:     ProtoMessage,
			WireFormat:   "SSE",
			Model:        "DeepSeek-V4",
			HasTools:     true,
			ToolNames:    []string{"Bash"},
			HasThinking:  true,
			ThinkingType: "enabled",
			Request: ScenarioRequest{
				Method: "POST",
				Path:   "/v1/messages",
			},
			Response: ScenarioResponse{
				Status:     200,
				FrameCount: 12,
			},
		},
		{
			ID:            "s3",
			CaseID:        "S6-01",
			Name:          "多模态视觉异常",
			SourceType:    SourceSynthetic,
			Suite:         "synthetic-sse-faults",
			Provider:      "vllm",
			Protocol:      ProtoResponses,
			WireFormat:    "SSE",
			HasSSEFault:   true,
			SSEFaultType:  "sse_tcp_reset",
			HasMultimodal: true,
			Request: ScenarioRequest{
				Method: "POST",
				Path:   "/v1/responses",
			},
			Response: ScenarioResponse{Status: 0},
		},
	}

	n, err := repo.BulkUpsertScenarios(ctx, seed)
	if err != nil || n != 3 {
		t.Fatalf("BulkUpsertScenarios: n=%d err=%v", n, err)
	}

	// Verify filtering by provider + tools + thinking
	page, err := repo.ListScenarios(ctx, ScenarioFilter{
		Providers:   []string{"sglang"},
		HasTools:    boolPtr(true),
		HasThinking: boolPtr(true),
		Page:        1,
		PageSize:    10,
	})
	if err != nil {
		t.Fatalf("ListScenarios: %v", err)
	}
	if page.Total != 1 || page.Items[0].ID != "s2" {
		t.Fatalf("unexpected filter result: %+v", page)
	}

	// Verify SSE fault + multimodal filter + search
	page2, err := repo.ListScenarios(ctx, ScenarioFilter{
		SSEFault:      "sse_tcp_reset",
		HasMultimodal: boolPtr(true),
		Query:         "视觉",
	})
	if err != nil {
		t.Fatalf("ListScenarios(sse_fault): %v", err)
	}
	if page2.Total != 1 || page2.Items[0].ID != "s3" {
		t.Fatalf("unexpected sse fault filter result: %+v", page2)
	}

	// Verify disjoint status_group filtering: 2xx, 4xx, and rst never overlap
	p2xx, err := repo.ListScenarios(ctx, ScenarioFilter{StatusGroup: "2xx"})
	if err != nil || p2xx.Total != 1 || p2xx.Items[0].ID != "s2" {
		t.Fatalf("status_group=2xx mismatch: total=%d items=%+v err=%v", p2xx.Total, p2xx.Items, err)
	}
	p4xx, err := repo.ListScenarios(ctx, ScenarioFilter{StatusGroup: "4xx"})
	if err != nil || p4xx.Total != 1 || p4xx.Items[0].ID != "s1" {
		t.Fatalf("status_group=4xx mismatch: total=%d items=%+v err=%v", p4xx.Total, p4xx.Items, err)
	}
	pRST, err := repo.ListScenarios(ctx, ScenarioFilter{StatusGroup: "rst"})
	if err != nil || pRST.Total != 1 || pRST.Items[0].ID != "s3" {
		t.Fatalf("status_group=rst mismatch: total=%d items=%+v err=%v", pRST.Total, pRST.Items, err)
	}
	// Even a legacy sse_tcp_reset scenario with status=200 must classify as rst, not 2xx or 4xx.
	legacyRST := &Scenario{SSEFaultType: "sse_tcp_reset", Response: ScenarioResponse{Status: 200}}
	if !MatchesFilter(legacyRST, ScenarioFilter{StatusGroup: "rst"}) ||
		MatchesFilter(legacyRST, ScenarioFilter{StatusGroup: "2xx"}) ||
		MatchesFilter(legacyRST, ScenarioFilter{StatusGroup: "4xx"}) {
		t.Fatalf("sse_tcp_reset scenario must classify strictly as rst, never 2xx or 4xx")
	}

	// Verify pagination
	p1, _ := repo.ListScenarios(ctx, ScenarioFilter{Page: 1, PageSize: 2})
	p2, _ := repo.ListScenarios(ctx, ScenarioFilter{Page: 2, PageSize: 2})
	if p1.Total != 3 || p1.TotalPages != 2 || len(p1.Items) != 2 || len(p2.Items) != 1 {
		t.Fatalf("pagination mismatch: p1=%+v p2=%+v", p1, p2)
	}

	// Verify facets order matches featured prototype providers
	facets, err := repo.ListFacets(ctx)
	if err != nil {
		t.Fatalf("ListFacets: %v", err)
	}
	if facets.TotalScenarios != 3 || facets.ToolsCount != 1 || facets.ThinkingCount != 1 || facets.MultimodalCnt != 1 || facets.SSEFaultCount != 1 {
		t.Fatalf("unexpected facet counts: %+v", facets)
	}
	// Verify facets only include non-zero providers in featured order (0-count tensor-RT & volcengine-ark omitted)
	if len(facets.Providers) != 2 || facets.Providers[0].Key != "sglang" || facets.Providers[1].Key != "vllm" {
		t.Fatalf("non-zero provider facets drifted: %+v", facets.Providers)
	}
	// Verify facets.StatusGroups splits 2xx, 4xx, and rst cleanly
	if len(facets.StatusGroups) != 3 {
		t.Fatalf("expected 3 status_groups (2xx, 4xx, rst), got: %+v", facets.StatusGroups)
	}
	wantSG := map[string]int{"2xx": 1, "4xx": 1, "rst": 1}
	for _, sg := range facets.StatusGroups {
		if wantSG[sg.Key] != sg.Count {
			t.Fatalf("status_group %q count=%d want=%d (all=%+v)", sg.Key, sg.Count, wantSG[sg.Key], facets.StatusGroups)
		}
	}

	// Save replay run and verify durability across repository reload from disk
	if err := repo.SaveReplayRun(ctx, &ReplayRun{
		ID:            "run-001",
		Suite:         "sglang-router",
		TargetBaseURL: "http://127.0.0.1:18080",
		Status:        "completed",
		Total:         2,
		Passed:        2,
		StartedAt:     "2026-12-21T01:00:00Z",
	}); err != nil {
		t.Fatalf("SaveReplayRun: %v", err)
	}

	// Reload fresh FileRepository from same dir
	reloaded, err := OpenRepository(ctx, StorageConfig{Backend: "file", DataDir: dir})
	if err != nil {
		t.Fatalf("reload FileRepository: %v", err)
	}
	cnt, _ := reloaded.CountScenarios(ctx)
	if cnt != 3 {
		t.Fatalf("reloaded count=%d want=3", cnt)
	}
	run, err := reloaded.GetReplayRun(ctx, "run-001")
	if err != nil || run.Passed != 2 {
		t.Fatalf("reloaded replay run mismatch: run=%+v err=%v", run, err)
	}

	// Verify delete
	if err := reloaded.DeleteScenario(ctx, "s3"); err != nil {
		t.Fatalf("DeleteScenario: %v", err)
	}
	cntAfter, _ := reloaded.CountScenarios(ctx)
	if cntAfter != 2 {
		t.Fatalf("count after delete=%d want=2", cntAfter)
	}
}

func TestMySQLRepositorySQLBuilderAndSchema(t *testing.T) {
	if !strings.Contains(MySQLSchemaSQL, "CREATE TABLE IF NOT EXISTS studio_scenarios") ||
		!strings.Contains(MySQLSchemaSQL, "CREATE TABLE IF NOT EXISTS studio_suites") ||
		!strings.Contains(MySQLSchemaSQL, "CREATE TABLE IF NOT EXISTS studio_replay_runs") ||
		!strings.Contains(MySQLSchemaSQL, "CREATE TABLE IF NOT EXISTS studio_endpoints") {
		t.Fatalf("embedded mysql_schema.sql missing core DDL tables")
	}

	stmts := splitSQLStatements(MySQLSchemaSQL)
	if len(stmts) != 4 {
		t.Fatalf("expected 4 DDL statements in mysql_schema.sql, got %d", len(stmts))
	}

	whereSQL, args := BuildScenarioWhereClause(ScenarioFilter{
		Providers:     []string{"sglang", "vllm"},
		Protocols:     []string{"chat", "message"},
		SSEFault:      "sse_mid_error",
		HasTools:      boolPtr(true),
		HasThinking:   boolPtr(false),
		HasMultimodal: boolPtr(true),
		Suite:         "sglang-router",
		Query:         "DeepSeek",
	})
	for _, wantFrag := range []string{
		"WHERE ",
		"(provider = ? OR provider_variant = ?)",
		"protocol IN (?,?)",
		"has_sse_fault = 1 AND sse_fault_type = ?",
		"has_tools = ?",
		"has_thinking = ?",
		"has_multimodal = ?",
		"suite = ?",
		"id LIKE ?",
	} {
		if !strings.Contains(whereSQL, wantFrag) {
			t.Errorf("MySQL WHERE missing %q in:\n%s", wantFrag, whereSQL)
		}
	}
	// 4 provider args + 2 protocol args + 1 fault type + 3 bools + 1 suite + 10 LIKE args = 21 args
	if len(args) != 21 {
		t.Fatalf("expected 21 SQL args, got %d: %+v", len(args), args)
	}

	// Verify MySQL WHERE splits 2xx, 4xx, and rst into separate predicates
	where4xx, _ := BuildScenarioWhereClause(ScenarioFilter{StatusGroup: "4xx"})
	if !strings.Contains(where4xx, "BETWEEN 400 AND 499") || strings.Contains(where4xx, "< 200") {
		t.Errorf("MySQL status_group=4xx should isolate 4xx without mixing RST, got: %s", where4xx)
	}
	whereRST, _ := BuildScenarioWhereClause(ScenarioFilter{StatusGroup: "rst"})
	if !strings.Contains(whereRST, "sse_tcp_reset") || !strings.Contains(whereRST, "= 0") {
		t.Errorf("MySQL status_group=rst should match status=0 or sse_tcp_reset, got: %s", whereRST)
	}
	where2xx, _ := BuildScenarioWhereClause(ScenarioFilter{StatusGroup: "2xx"})
	if !strings.Contains(where2xx, "BETWEEN 200 AND 299") || !strings.Contains(where2xx, "sse_tcp_reset") {
		t.Errorf("MySQL status_group=2xx should match 200..299 excluding sse_tcp_reset, got: %s", where2xx)
	}

	// Verify MySQL WHERE supports all 4 structured thinking_spec JSON dimensions
	whereThink, thinkArgs := BuildScenarioWhereClause(ScenarioFilter{
		ThinkingIntent:    ThinkIntentDisable,
		ThinkingMechanism: ThinkMechCTKDeepSeek,
		ThinkingLevel:     ThinkLevelOff,
		ThinkingEffect:    ThinkEffectSilentNoop,
	})
	for _, wantFrag := range []string{
		"JSON_EXTRACT(thinking_spec_json, '$.intent')",
		"JSON_EXTRACT(thinking_spec_json, '$.mechanism')",
		"JSON_EXTRACT(thinking_spec_json, '$.level')",
		"JSON_EXTRACT(thinking_spec_json, '$.effect')",
	} {
		if !strings.Contains(whereThink, wantFrag) {
			t.Errorf("MySQL thinking WHERE missing %q in: %s", wantFrag, whereThink)
		}
	}
	if len(thinkArgs) != 4 {
		t.Errorf("expected 4 thinking SQL args, got %d: %+v", len(thinkArgs), thinkArgs)
	}

	// Verify empty DSN is rejected cleanly
	if _, err := OpenMySQLRepository("mysql", ""); err == nil {
		t.Fatalf("expected error for empty MySQL DSN")
	}
}
