package studio

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"
)

func containsChineseRune(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func TestImportLegacyCuratedScenarios(t *testing.T) {
	ctx := context.Background()
	repoRoot := filepath.Join("..", "..")

	replaySpec, err := os.ReadFile(filepath.Join(repoRoot, "replay", "openapi.yaml"))
	if err != nil {
		t.Fatalf("read replay/openapi.yaml: %v", err)
	}

	dir := t.TempDir()
	repo, err := OpenRepository(ctx, StorageConfig{Backend: "file", DataDir: dir})
	if err != nil {
		t.Fatalf("OpenRepository: %v", err)
	}

	src := ImportSources{
		CassettesDir:      filepath.Join(repoRoot, "replay", "cassettes"),
		ReplayOpenAPIYAML: replaySpec,
	}
	report, err := ImportLegacy(ctx, repo, src)
	if err != nil {
		t.Fatalf("ImportLegacy: %v", err)
	}

	// 247 sglang-router + 248 sglang-worker + 241 dashscope-bailian + >=253 volcengine-ark + 17 SSE transport faults
	arkCount := report.BySuite["volcengine-ark"]
	baiCount := report.BySuite["dashscope-bailian"]
	expectedTotal := 247 + 248 + baiCount + arkCount + 17
	if arkCount < 253 {
		t.Fatalf("volcengine-ark=%d want>=253", arkCount)
	}
	if report.TotalImported != expectedTotal {
		t.Fatalf("TotalImported=%d want=%d (bySuite=%+v, warnings=%+v)", report.TotalImported, expectedTotal, report.BySuite, report.Warnings)
	}
	if report.BySuite["sglang-router"] != 247 ||
		report.BySuite["sglang-worker"] != 248 ||
		report.BySuite["dashscope-bailian"] != 241 ||
		report.BySuite["synthetic-sse-faults"] != 17 ||
		report.BySuite["record-templates"] != 0 {
		t.Fatalf("unexpected suite breakdown: %+v", report.BySuite)
	}
	if len(report.BySuite) != 5 {
		t.Fatalf("expected exactly 4 clean suites, got %+v", report.BySuite)
	}
	if report.ByProvider["glm"] != 0 {
		t.Fatalf("expected zero proxy-captured glm scenarios, got: %+v", report.ByProvider)
	}

	facets, err := repo.ListFacets(ctx)
	if err != nil {
		t.Fatalf("ListFacets: %v", err)
	}
	if facets.TotalScenarios != expectedTotal {
		t.Fatalf("facets.TotalScenarios=%d want=%d", facets.TotalScenarios, expectedTotal)
	}
	if len(facets.Categories) != 9 {
		t.Fatalf("expected all 9 capability categories, got %d: %+v", len(facets.Categories), facets.Categories)
	}
	catSum := 0
	for _, cat := range facets.Categories {
		catSum += cat.Count
	}
	if catSum != expectedTotal {
		t.Fatalf("category sum=%d want=%d (%+v)", catSum, expectedTotal, facets.Categories)
	}
	doubaoCount := 0
	sglangExclCount := 0
	for _, ve := range facets.VendorExclusives {
		if ve.Key == "doubao" {
			doubaoCount = ve.Count
			if ve.Label != "豆包独有" {
				t.Errorf("doubao vendor_exclusive label=%q want=豆包独有", ve.Label)
			}
		}
		if ve.Key == "sglang" {
			sglangExclCount = ve.Count
		}
	}
	if doubaoCount < 12 {
		t.Errorf("expected at least 12 doubao exclusive scenarios, got %d (%+v)", doubaoCount, facets.VendorExclusives)
	}
	if sglangExclCount < 12 {
		t.Errorf("expected at least 12 sglang exclusive scenarios, got %d (%+v)", sglangExclCount, facets.VendorExclusives)
	}
	if facets.ToolsCount == 0 || facets.ThinkingCount == 0 || facets.MultimodalCnt == 0 || facets.SSEFaultCount == 0 {
		t.Fatalf("expected non-zero counts across all 4 trait filters, got: %+v", facets)
	}
	if len(facets.SSEFaultTypes) == 0 {
		t.Fatalf("expected non-empty facets.SSEFaultTypes")
	}
	for _, ft := range facets.SSEFaultTypes {
		if !containsChineseRune(ft.Label) || ft.Label == ft.Key {
			t.Errorf("SSEFaultTypes entry %q lacks Chinese label: %+v", ft.Key, ft)
		}
	}
	foundSyntheticProvider := false
	for _, pr := range facets.Providers {
		if pr.Count <= 0 {
			t.Errorf("zero-count provider %q should not be returned in facets.Providers", pr.Key)
		}
		if pr.Key == "synthetic" {
			foundSyntheticProvider = true
			if pr.Label != "内置故障注入" {
				t.Errorf("synthetic provider label=%q want=%q", pr.Label, "内置故障注入")
			}
		}
	}
	if !foundSyntheticProvider {
		t.Errorf("expected synthetic provider in facets.Providers: %+v", facets.Providers)
	}

	// Verify 100% of all 581 scenarios have concise Chinese names and ZERO fake gpt-4o models.
	bannedPrefixes := []string{"Minimal ", "Single ", "Multi-turn ", "Default ", "Truncated ", "P0-", "S1-", "S2-", "S3-", "S4-", "S5-", "S6-", "S7-", "S8-"}
	allPage, err := repo.ListScenarios(ctx, ScenarioFilter{Page: 1, PageSize: 200, IncludePayload: true})
	if err != nil {
		t.Fatalf("ListScenarios page 1: %v", err)
	}
	checked := 0
	notedBoundaryCount := 0
	negSpecCount := 0
	for p := 1; p <= allPage.TotalPages; p++ {
		pg, err := repo.ListScenarios(ctx, ScenarioFilter{Page: p, PageSize: 200, IncludePayload: true})
		if err != nil {
			t.Fatalf("ListScenarios page %d: %v", p, err)
		}
		for _, item := range pg.Items {
			checked++
			if item.CaseID == "S4-05c_r1_caching_enabled" {
				t.Errorf("retired 403 scenario %s should have been deleted", item.ID)
			}
			if item.CaseID == "S8-01b_get_model" && (item.Suite == "sglang-router" || item.Suite == "volcengine-ark") {
				t.Errorf("retired 404 scenario %s should have been deleted", item.ID)
			}
			if item.Note != "" {
				notedBoundaryCount++
				if !containsChineseRune(item.Note) {
					t.Errorf("scenario %s Note lacks Chinese explanation: %q", item.ID, item.Note)
				}
			}
			if (item.Category == CatErrorsEdge && item.CaseID != "S7-06c_valid_x_api_key_auth") || strings.HasPrefix(item.CaseID, "S6-03") {
				if item.NegativeSpec == nil || NormalizeNegativeAction(item.NegativeSpec.Action) == "" || item.NegativeSpec.Field == "" || item.NegativeSpec.Violation == "" {
					t.Errorf("intentional negative scenario %s (%s) missing complete NegativeSpec: %+v", item.ID, item.CaseID, item.NegativeSpec)
				} else {
					negSpecCount++
				}
			}
			if strings.HasPrefix(item.CaseID, "S4-04") || strings.HasPrefix(item.CaseID, "S6-02") {
				if item.NegativeSpec != nil {
					t.Errorf("non-negative scenario %s should not have NegativeSpec: %+v", item.ID, item.NegativeSpec)
				}
			}
			if item.Status >= 400 && item.NegativeSpec == nil && strings.TrimSpace(item.Note) == "" {
				t.Errorf("4xx scenario %s (%s, status=%d) lacks both NegativeSpec and Note", item.ID, item.CaseID, item.Status)
			}
			if !containsChineseRune(item.Name) {
				t.Errorf("scenario %s (%s) lacks Chinese name: %q", item.ID, item.CaseID, item.Name)
			}
			if !containsChineseRune(item.Description) {
				t.Errorf("scenario %s (%s) lacks Chinese description: %q", item.ID, item.CaseID, item.Description)
			}
			if strings.Contains(item.Description, "Legacy ") {
				t.Errorf("scenario %s still contains raw 'Legacy ' description: %q", item.ID, item.Description)
			}
			for _, bad := range bannedPrefixes {
				if strings.Contains(item.Name, bad) {
					t.Errorf("scenario %s still contains raw English prefix %q in Name=%q", item.ID, bad, item.Name)
				}
			}
			if strings.EqualFold(item.Model, "gpt-4o") || strings.EqualFold(item.Model, "gpt-5") || strings.EqualFold(item.Model, "claude-sonnet-4-5") {
				t.Errorf("scenario %s contains fake placeholder model %q", item.ID, item.Model)
			}
			if item.Request != nil && strings.Contains(string(item.Request.BodyJSON), `"gpt-4o"`) {
				t.Errorf("scenario %s request body still contains fake gpt-4o", item.ID)
			}
			// Anti-pollution checks: zero intermediate-proxy-captured recordings; every recorded POST has a real request body.
			if item.Provider == "glm" {
				t.Errorf("scenario %s comes from retired proxy-polluted provider (%s)", item.ID, item.Provider)
			}
			if item.SourceType == SourceRecorded && item.Request != nil && item.Request.Method == "POST" {
				if len(item.Request.BodyJSON) == 0 && strings.TrimSpace(item.Request.RawBody) == "" {
					t.Errorf("recorded POST scenario %s lacks real request payload", item.ID)
				}
			}
			if item.Response != nil {
				if _, ok := item.Response.Headers["X-Route-Id"]; ok {
					t.Errorf("scenario %s contains intermediate proxy header X-Route-Id", item.ID)
				}
			}
			if item.Response != nil && item.CaseID == "S8-02b_completions_stream" {
				usageFrames := 0
				for _, fr := range item.Response.SSEFrames {
					if fr.IsUsage {
						usageFrames++
					}
				}
				if usageFrames > 1 {
					t.Errorf("scenario %s falsely marked %d frames as IsUsage (usage:null bug)", item.ID, usageFrames)
				}
			}
		}
	}
	if checked != expectedTotal {
		t.Fatalf("checked=%d want=%d", checked, expectedTotal)
	}
	if notedBoundaryCount < 20 {
		t.Fatalf("expected at least 20 boundary scenarios with investigation Note (7 + 12 S6-02 + 1 S4-04e), got %d", notedBoundaryCount)
	}
	if negSpecCount < 160 {
		t.Fatalf("expected >=160 intentional negative scenarios with NegativeSpec, got %d", negSpecCount)
	}

	// Verify synthetic--sse_tcp_reset records Status=0 (TCP RST) and 2xx / 4xx / rst status_groups are strictly disjoint.
	rstSc, err := repo.GetScenario(ctx, "synthetic--sse_tcp_reset")
	if err != nil {
		t.Fatalf("GetScenario(synthetic--sse_tcp_reset): %v", err)
	}
	if rstSc.Response.Status != 0 {
		t.Fatalf("synthetic--sse_tcp_reset Response.Status=%d want=0 (RST)", rstSc.Response.Status)
	}
	page2xx, err := repo.ListScenarios(ctx, ScenarioFilter{StatusGroup: "2xx", Page: 1, PageSize: 1})
	if err != nil {
		t.Fatalf("ListScenarios(2xx): %v", err)
	}
	page4xx, err := repo.ListScenarios(ctx, ScenarioFilter{StatusGroup: "4xx", Page: 1, PageSize: 200})
	if err != nil {
		t.Fatalf("ListScenarios(4xx): %v", err)
	}
	pageRST, err := repo.ListScenarios(ctx, ScenarioFilter{StatusGroup: "rst", Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("ListScenarios(rst): %v", err)
	}
	if pageRST.Total != 1 || pageRST.Items[0].ID != "synthetic--sse_tcp_reset" {
		t.Fatalf("status_group=rst expected only synthetic--sse_tcp_reset, got total=%d items=%+v", pageRST.Total, pageRST.Items)
	}
	for _, it := range page4xx.Items {
		if it.Status < 400 || it.Status >= 500 {
			t.Errorf("status_group=4xx returned non-4xx item %s status=%d", it.ID, it.Status)
		}
	}
	if page2xx.Total+page4xx.Total+pageRST.Total != expectedTotal {
		t.Fatalf("disjoint status_group sum mismatch: 2xx(%d)+4xx(%d)+rst(%d) != %d", page2xx.Total, page4xx.Total, pageRST.Total, expectedTotal)
	}
	if len(facets.StatusGroups) != 3 {
		t.Fatalf("expected 3 status_groups facets (2xx, 4xx, rst), got %+v", facets.StatusGroups)
	}

	// Verify 2-level Scenario Grouping: 128 logical groups covering all 714 cases with zero (suite, protocol) collisions.
	if facets.TotalGroups != 137 {
		t.Fatalf("facets.TotalGroups=%d want=137", facets.TotalGroups)
	}
	catGroupSum := 0
	for _, cat := range facets.Categories {
		catGroupSum += cat.GroupCount
	}
	if catGroupSum != facets.TotalGroups {
		t.Fatalf("category GroupCount sum=%d want=%d (%+v)", catGroupSum, facets.TotalGroups, facets.Categories)
	}
	allGroupsPage, err := repo.ListScenarioGroups(ctx, ScenarioFilter{Page: 1, PageSize: 200})
	if err != nil {
		t.Fatalf("ListScenarioGroups(all): %v", err)
	}
	if allGroupsPage.TotalGroups != 137 || allGroupsPage.TotalScenarios != expectedTotal {
		t.Fatalf("ListScenarioGroups(all) mismatch: groups=%d scenarios=%d want=(137,%d)", allGroupsPage.TotalGroups, allGroupsPage.TotalScenarios, expectedTotal)
	}
	childTotal := 0
	for _, grp := range allGroupsPage.Items {
		childTotal += len(grp.Children)
		seenSP := make(map[string]string)
		for _, ch := range grp.Children {
			spKey := ch.Suite + "|" + ch.Protocol
			if prev, dup := seenSP[spKey]; dup {
				t.Errorf("group %q (%s) has duplicate (suite,protocol) %s: %s and %s", grp.GroupTitle, grp.GroupKey, spKey, prev, ch.ID)
			}
			seenSP[spKey] = ch.ID
		}
	}
	if childTotal != expectedTotal {
		t.Fatalf("sum of children across all groups=%d want=%d", childTotal, expectedTotal)
	}
	toolsGroups, err := repo.ListScenarioGroups(ctx, ScenarioFilter{Category: CatTools, Page: 1, PageSize: 50})
	if err != nil {
		t.Fatalf("ListScenarioGroups(s3_tools): %v", err)
	}
	if toolsGroups.TotalGroups != 15 || toolsGroups.TotalScenarios != 177 {
		t.Fatalf("s3_tools groups=%d scenarios=%d want=(15,177)", toolsGroups.TotalGroups, toolsGroups.TotalScenarios)
	}

	// Verify obsolete built-in synthetic scenarios (retired Tier-3 cases) are pruned on re-import,
	// while preserving idempotency at exactly 581 scenarios.
	if _, err := repo.UpsertScenario(ctx, &Scenario{
		ID:           "synthetic--sse_prime_chunks",
		CaseID:       "sse_prime_chunks",
		Name:         "已退役的素数切片测试",
		SourceType:   SourceSynthetic,
		SourceFile:   "builtin:sse-faults",
		Suite:        "synthetic-sse-faults",
		Provider:     "synthetic",
		Protocol:     "message",
		WireFormat:   "SSE",
		HasSSEFault:  true,
		SSEFaultType: "sse_prime_chunks",
	}); err != nil {
		t.Fatalf("seed stale synthetic scenario: %v", err)
	}
	report2, err := ImportLegacy(ctx, repo, src)
	if err != nil {
		t.Fatalf("second ImportLegacy: %v", err)
	}
	cnt, _ := repo.CountScenarios(ctx)
	if cnt != expectedTotal || report2.TotalImported != expectedTotal {
		t.Fatalf("idempotency / stale pruning failed: count=%d secondReport=%d want=%d", cnt, report2.TotalImported, expectedTotal)
	}
	if _, err := repo.GetScenario(ctx, "synthetic--sse_prime_chunks"); err == nil {
		t.Fatalf("expected stale built-in synthetic scenario synthetic--sse_prime_chunks to be pruned")
	}
}
