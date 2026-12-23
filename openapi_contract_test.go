package mockllm_test

import (
	"bytes"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	mockllm "gateway/mock-llm"
	"gateway/mock-llm/internal/cassette"
	"gateway/mock-llm/internal/directive"
	"gateway/mock-llm/internal/server"
	"gateway/mock-llm/internal/spec"
)

// TestReplaySuiteThreeWayContract enforces modular multi-layer consistency across:
//  1. Go Replay endpoints & AST scenarios <-> replay/openapi.yaml <-> replay/cases.sh
//  2. replay/cassettes/** (SSOT for recorded upstream suites) validated on disk (legacy .http files retired)
func TestReplaySuiteThreeWayContract(t *testing.T) {
	doc, err := spec.Parse(mockllm.ReplayOpenAPIYAML)
	if err != nil {
		t.Fatalf("parse embedded replay/openapi.yaml: %v", err)
	}

	// 1. Route parity: ReplayRouteCatalog <-> replay/openapi.yaml paths (and zero Record route leakage).
	codeRoutes := routeSetFromCatalog(server.ReplayRouteCatalog())
	specRoutes := routeSetFromSpec(t, "replay/openapi.yaml", doc.Operations)
	assertSetsEqual(t, "server.ReplayRouteCatalog", codeRoutes, "replay/openapi.yaml paths", specRoutes)
	for opKey := range specRoutes {
		if strings.Contains(opKey, "/__mock/record") || strings.HasSuffix(opKey, " /record/openapi.yaml") {
			t.Errorf("suite separation violation: record route %q leaked into replay/openapi.yaml", opKey)
		}
	}

	// 2. Scenario, SliceMode, and EOLMode bidirectional parity against Go AST & live /healthz.
	astScenarios, sliceModes, eolModes := scanGoSourceAST(t, []string{"cmd", "internal"})
	if len(astScenarios) == 0 {
		t.Fatal("AST scan found zero .Has(...) scenario references")
	}
	healthzScenarios := fetchHealthzScenarios(t)
	specScenarios := toUniqueSet(t, "replay MockScenario.enum", doc.Scenarios)
	specSliceModes := toUniqueSet(t, "replay SliceMode.enum", doc.SliceModes)
	specEOLModes := toUniqueSet(t, "replay EOLMode.enum", doc.EOLModes)

	for _, sc := range sortedKeys(astScenarios) {
		if !specScenarios[sc] {
			t.Errorf("drift (Go AST -> replay/openapi.yaml): scenario %q at %s missing from MockScenario.enum", sc, astScenarios[sc])
		}
		if !healthzScenarios[sc] {
			t.Errorf("drift (Go AST -> /healthz): scenario %q at %s missing from /healthz", sc, astScenarios[sc])
		}
	}
	assertSetsEqual(t, "/healthz scenarios", healthzScenarios, "replay/openapi.yaml MockScenario.enum", specScenarios)
	assertSetsEqual(t, "internal/sse SliceMode consts", sliceModes, "replay/openapi.yaml SliceMode.enum", specSliceModes)
	assertSetsEqual(t, "internal/sse EOLMode consts", eolModes, "replay/openapi.yaml EOLMode.enum", specEOLModes)

	// 3. Synthetic example completeness in replay/openapi.yaml.
	seenExampleIDs := make(map[string]bool, len(doc.Examples))
	coveredScenarios := make(map[string]bool, len(doc.Examples))
	for _, ex := range doc.Examples {
		if seenExampleIDs[ex.ID] {
			t.Errorf("duplicate example id %q in replay/openapi.yaml", ex.ID)
		}
		seenExampleIDs[ex.ID] = true
		if ex.Summary == "" || ex.Description == "" || ex.Endpoint == "" || ex.Category == "" || ex.Expected == "" {
			t.Errorf("replay example %q missing required metadata (summary, description, x-mock-endpoint, x-mock-category, x-mock-expected)", ex.ID)
		}
		if (ex.Method == "POST" || ex.Method == "PUT") && strings.TrimSpace(ex.ValueJSON) == "" {
			t.Errorf("replay example %q (%s %s) missing JSON value", ex.ID, ex.Method, ex.Endpoint)
		}
		if ex.Scenario != "" {
			if !specScenarios[ex.Scenario] {
				t.Errorf("replay example %q references unknown x-mock-scenario %q", ex.ID, ex.Scenario)
			}
			coveredScenarios[ex.Scenario] = true
		}
	}
	for _, sc := range sortedKeys(specScenarios) {
		if strings.HasPrefix(sc, "sse_") && !coveredScenarios[sc] {
			t.Errorf("drift (sse_* -> replay/openapi.yaml examples): SSE scenario %q has no example case (add one and run `make gen`)", sc)
		}
	}

	// 4. Generated replay/cases.sh parity, and verify retired legacy .http artifacts do not exist.
	for _, retired := range []string{filepath.Join("replay", "cases.http"), filepath.Join("replay", "http")} {
		if _, err := os.Stat(retired); err == nil {
			t.Errorf("retired intermediate artifact %s should be removed (superseded by Mock LLM Studio WebUI); run `make gen`", retired)
		}
	}
	assertGeneratedShellInSync(
		t,
		filepath.Join("replay", "cases.sh"),
		spec.RenderReplayCurlScript(doc.Examples),
	)

	// 5. Validate all committed cassettes under replay/cassettes/ (SSOT for recorded upstream suites).
	diskCassettes, err := cassette.ListCassettes(filepath.Join("replay", "cassettes"))
	if err != nil {
		t.Fatalf("validate replay/cassettes inventory: %v", err)
	}
	if len(diskCassettes) == 0 {
		t.Fatal("expected at least one committed cassette under replay/cassettes/")
	}
}

// TestRecordSuiteThreeWayContract enforces consistency across:
//  1. Go Record endpoints (server.RecordRouteCatalog)
//  2. record/openapi.yaml (AI-facing recording specification with target/protocol/format contract)
//  3. record/cases.sh (generated CLI runner; legacy record/cases.http retired)
func TestRecordSuiteThreeWayContract(t *testing.T) {
	doc, err := spec.Parse(mockllm.RecordOpenAPIYAML)
	if err != nil {
		t.Fatalf("parse embedded record/openapi.yaml: %v", err)
	}

	// 1. Route parity: RecordRouteCatalog <-> record/openapi.yaml paths (and zero Replay route leakage).
	codeRoutes := routeSetFromCatalog(server.RecordRouteCatalog())
	specRoutes := routeSetFromSpec(t, "record/openapi.yaml", doc.Operations)
	assertSetsEqual(t, "server.RecordRouteCatalog", codeRoutes, "record/openapi.yaml paths", specRoutes)
	for opKey := range specRoutes {
		if strings.Contains(opKey, "/__mock/replay") || strings.Contains(opKey, "/__mock/scenarios") {
			t.Errorf("suite separation violation: replay route %q leaked into record/openapi.yaml", opKey)
		}
	}

	// 2. Every recording example MUST declare what it records, which protocol API it calls, and JSON vs SSE format.
	validProtos := toUniqueSet(t, "RecordProtocol.enum", doc.RecordProtocols)
	validFormats := toUniqueSet(t, "RecordFormat.enum", doc.RecordFormats)
	if len(doc.Examples) == 0 {
		t.Fatal("record/openapi.yaml must declare concrete recording examples")
	}
	seenIDs := make(map[string]bool, len(doc.Examples))
	for _, ex := range doc.Examples {
		if seenIDs[ex.ID] {
			t.Errorf("duplicate example id %q in record/openapi.yaml", ex.ID)
		}
		seenIDs[ex.ID] = true
		if ex.Summary == "" || ex.Description == "" || ex.Endpoint == "" || ex.Expected == "" {
			t.Errorf("record example %q missing summary, description, endpoint, or expected", ex.ID)
		}
		if ex.RecordTarget == "" {
			t.Errorf("record example %q missing x-record-target (must state what functionality/behavior it records)", ex.ID)
		}
		if !validProtos[ex.RecordProtocol] {
			t.Errorf("record example %q has invalid x-record-protocol %q (must be in RecordProtocol.enum)", ex.ID, ex.RecordProtocol)
		}
		if !validFormats[ex.RecordFormat] {
			t.Errorf("record example %q has invalid x-record-format %q (must be JSON or SSE)", ex.ID, ex.RecordFormat)
		}
		if strings.HasPrefix(ex.Endpoint, "/__mock/record/proxy/") && ex.RecordCassette == "" {
			t.Errorf("record proxy example %q must specify x-record-cassette", ex.ID)
		}
	}

	// 3. Generated record/cases.sh byte-for-byte parity, and verify retired record/cases.http is absent.
	if _, err := os.Stat(filepath.Join("record", "cases.http")); err == nil {
		t.Errorf("retired intermediate artifact record/cases.http should be removed; run `make gen`")
	}
	assertGeneratedShellInSync(
		t,
		filepath.Join("record", "cases.sh"),
		spec.RenderRecordCurlScript(doc.Examples),
	)
}

// TestReplayExamplesExecuteLive replays every synthetic example in replay/openapi.yaml
// AND live-verifies every committed cassette discovered under replay/cassettes/.
func TestReplayExamplesExecuteLive(t *testing.T) {
	doc, err := spec.Parse(mockllm.ReplayOpenAPIYAML)
	if err != nil {
		t.Fatalf("parse replay/openapi.yaml: %v", err)
	}
	srv := server.New(200, true, nil)
	srv.SetOpenAPISpec(mockllm.ReplayOpenAPIYAML)
	srv.SetRecordOpenAPISpec(mockllm.RecordOpenAPIYAML)
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)

	for _, check := range []struct {
		path string
		want []byte
	}{
		{"/replay/openapi.yaml", mockllm.ReplayOpenAPIYAML},
		{"/openapi.yaml", mockllm.ReplayOpenAPIYAML},
		{"/record/openapi.yaml", mockllm.RecordOpenAPIYAML},
	} {
		resp, err := http.Get(ts.URL + check.path)
		if err != nil {
			t.Fatalf("GET %s: %v", check.path, err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !bytes.Equal(body, check.want) {
			t.Fatalf("GET %s status=%d len=%d want=%d", check.path, resp.StatusCode, len(body), len(check.want))
		}
	}

	for _, ex := range doc.Examples {
		ex := ex
		t.Run(ex.ID, func(t *testing.T) {
			var bodyReader io.Reader
			if strings.TrimSpace(ex.ValueJSON) != "" {
				bodyReader = strings.NewReader(ex.ValueJSON)
			}
			req, err := http.NewRequest(ex.Method, ts.URL+ex.Endpoint, bodyReader)
			if err != nil {
				t.Fatalf("new request: %v", err)
			}
			if ex.Method == http.MethodPost || ex.Method == http.MethodPut {
				req.Header.Set("Content-Type", "application/json")
			}
			for hk, hv := range ex.Headers {
				req.Header.Set(hk, hv)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("do request: %v", err)
			}
			body, readErr := io.ReadAll(resp.Body)
			_ = resp.Body.Close()

			if ex.ExpectedStatus == 0 {
				if readErr == nil && strings.Contains(string(body), "[DONE]") {
					t.Fatalf("expected abrupt stream reset without [DONE], got full %d bytes", len(body))
				}
				return
			}
			if readErr != nil {
				t.Fatalf("read response body: %v", readErr)
			}
			if resp.StatusCode != ex.ExpectedStatus {
				t.Fatalf("status=%d want=%d body=%s", resp.StatusCode, ex.ExpectedStatus, string(body))
			}
			if ex.AssertHeader != "" {
				k, wantV, ok := strings.Cut(ex.AssertHeader, "=")
				if !ok {
					t.Fatalf("invalid x-mock-assert-header %q", ex.AssertHeader)
				}
				if gotV := resp.Header.Get(strings.TrimSpace(k)); gotV != strings.TrimSpace(wantV) {
					t.Fatalf("header %s=%q want=%q", k, gotV, wantV)
				}
			}
			if ex.AssertContains != "" && !strings.Contains(string(body), ex.AssertContains) {
				preview := string(body)
				if len(preview) > 300 {
					preview = preview[:300] + "...(truncated)"
				}
				t.Fatalf("body missing %q; preview=%q", ex.AssertContains, preview)
			}
		})
	}

	// Also live-verify every committed cassette under replay/cassettes/ directly from disk SSOT.
	diskCassettes, err := cassette.ListCassettes(filepath.Join("replay", "cassettes"))
	if err != nil {
		t.Fatalf("list disk cassettes: %v", err)
	}
	for _, sum := range diskCassettes {
		sum := sum
		t.Run("cassette/"+sum.ID, func(t *testing.T) {
			tape, err := srv.Replayer().ReadCassette(sum.ID)
			if err != nil {
				t.Fatalf("read cassette %s: %v", sum.ID, err)
			}
			first := tape.Interactions[0]
			method := first.Request.Method
			if method == "" {
				method = http.MethodPost
			}
			ep := first.Request.Path
			if ep == "" {
				ep = "/v1/messages"
			}
			var bodyReader io.Reader
			if method == http.MethodPost {
				if len(first.Request.BodyJSON) > 0 {
					bodyReader = bytes.NewReader(first.Request.BodyJSON)
				} else if first.Request.RawBody != "" {
					bodyReader = strings.NewReader(first.Request.RawBody)
				} else {
					bodyReader = strings.NewReader(`{"model":"` + first.Request.Model + `","stream":true,"messages":[{"role":"user","content":"smoke replay"}]}`)
				}
			}
			req, err := http.NewRequest(method, ts.URL+ep, bodyReader)
			if err != nil {
				t.Fatalf("new request: %v", err)
			}
			for hk, hv := range first.Request.Headers {
				req.Header.Set(hk, hv)
			}
			if method == http.MethodPost && req.Header.Get("Content-Type") == "" {
				req.Header.Set("Content-Type", "application/json")
			}
			req.Header.Set("X-Mock-Replay-Cassette", tape.ID)
			if first.CaseID != "" {
				req.Header.Set("X-Mock-Replay-Case", first.CaseID)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("do request: %v", err)
			}
			body, err := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if err != nil {
				t.Fatalf("read body: %v", err)
			}
			if resp.StatusCode != first.Response.Status {
				t.Fatalf("status=%d want=%d body=%s", resp.StatusCode, first.Response.Status, string(body))
			}
			if resp.Header.Get("X-Mock-Replay-Cassette") != tape.ID {
				t.Fatalf("X-Mock-Replay-Cassette=%q want=%q", resp.Header.Get("X-Mock-Replay-Cassette"), tape.ID)
			}
		})
	}
}

// TestRecordExamplesRoundTripToReplay executes every recording case declared in record/openapi.yaml
// (and record/cases.http) through the Record proxy into a scratch cassette directory, validates the
// recorded cassette schema, and immediately replays it through the Replay engine — guaranteeing that
// every recorded structure is permanently replayable across all 4 protocols (JSON & SSE).
func TestRecordExamplesRoundTripToReplay(t *testing.T) {
	doc, err := spec.Parse(mockllm.RecordOpenAPIYAML)
	if err != nil {
		t.Fatalf("parse record/openapi.yaml: %v", err)
	}

	// Stand up a realistic upstream server speaking P1..P4 (both JSON & SSE).
	upstreamSrv := httptest.NewServer(server.New(100, true, nil))
	t.Cleanup(upstreamSrv.Close)

	tmpCassettes := t.TempDir()
	recorderAndReplayer := server.NewWithOptions(200, true, nil, server.Options{
		CassettesDir: tmpCassettes,
	})
	recorderAndReplayer.Recorder().SetUpstreamConfig(cassette.UpstreamConfig{
		DefaultProfile: "local-test-upstream",
		Profiles: map[string]cassette.UpstreamProfile{
			"local-test-upstream": {
				Protocol: directive.ProtoAnthropic,
				BaseURL:  upstreamSrv.URL,
				APIKey:   "sk-secret-must-never-appear-in-cassette",
			},
		},
	})
	ts := httptest.NewServer(recorderAndReplayer)
	t.Cleanup(ts.Close)

	for _, ex := range doc.Examples {
		ex := ex
		t.Run(ex.ID, func(t *testing.T) {
			var bodyReader io.Reader
			if strings.TrimSpace(ex.ValueJSON) != "" {
				bodyReader = strings.NewReader(ex.ValueJSON)
			}
			req, err := http.NewRequest(ex.Method, ts.URL+ex.Endpoint, bodyReader)
			if err != nil {
				t.Fatalf("new record request: %v", err)
			}
			if ex.Method == http.MethodPost || ex.Method == http.MethodPut {
				req.Header.Set("Content-Type", "application/json")
			}
			for hk, hv := range ex.Headers {
				req.Header.Set(hk, hv)
			}
			recResp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("execute record example: %v", err)
			}
			recBytes, err := io.ReadAll(recResp.Body)
			_ = recResp.Body.Close()
			if err != nil {
				t.Fatalf("read recorded response: %v", err)
			}
			if recResp.StatusCode != ex.ExpectedStatus {
				t.Fatalf("record status=%d want=%d body=%s", recResp.StatusCode, ex.ExpectedStatus, string(recBytes))
			}

			// Verify secret scrubbing in status / cassette outputs.
			if strings.Contains(string(recBytes), "sk-secret-must-never-appear-in-cassette") {
				t.Fatalf("secret API key leaked in response body!")
			}

			if ex.RecordCassette == "" {
				return
			}

			// 1. Validate persisted cassette file on disk and ensure zero credential leakage.
			_, casPath, err := cassette.ResolveCassettePath(tmpCassettes, ex.RecordCassette)
			if err != nil {
				t.Fatalf("resolve cassette path: %v", err)
			}
			rawCassette, err := os.ReadFile(casPath)
			if err != nil {
				t.Fatalf("cassette file not written at %s: %v", casPath, err)
			}
			if strings.Contains(string(rawCassette), "sk-secret-must-never-appear-in-cassette") {
				t.Fatalf("secret API key leaked into persisted cassette %s!", casPath)
			}
			tape, err := recorderAndReplayer.Replayer().ReadCassette(ex.RecordCassette)
			if err != nil {
				t.Fatalf("persisted cassette failed validation: %v", err)
			}
			if gotFmt := tape.Interactions[0].WireFormat; gotFmt != ex.RecordFormat {
				t.Fatalf("recorded wire_format=%q want=%q", gotFmt, ex.RecordFormat)
			}
			if gotProto := string(tape.Interactions[0].Protocol); gotProto != ex.RecordProtocol {
				t.Fatalf("recorded protocol=%q want=%q", gotProto, ex.RecordProtocol)
			}

			// 2. Immediately replay the freshly recorded cassette via the Replay endpoint (upstream untouched!).
			replayPath := strings.TrimPrefix(ex.Endpoint, "/__mock/record/proxy")
			repReq, err := http.NewRequest(http.MethodPost, ts.URL+replayPath, strings.NewReader(ex.ValueJSON))
			if err != nil {
				t.Fatalf("new replay request: %v", err)
			}
			repReq.Header.Set("Content-Type", "application/json")
			repReq.Header.Set("X-Mock-Replay-Cassette", ex.RecordCassette)
			repResp, err := http.DefaultClient.Do(repReq)
			if err != nil {
				t.Fatalf("replay recorded cassette: %v", err)
			}
			repBytes, err := io.ReadAll(repResp.Body)
			_ = repResp.Body.Close()
			if err != nil {
				t.Fatalf("read replayed response: %v", err)
			}
			if repResp.StatusCode != recResp.StatusCode {
				t.Fatalf("replay status=%d want=%d", repResp.StatusCode, recResp.StatusCode)
			}
			if repResp.Header.Get("X-Mock-Replayed-Track") == "" {
				t.Fatalf("expected X-Mock-Replayed-Track header on cassette replay")
			}
			if ex.RecordFormat == cassette.FormatJSON {
				var gotCompact, wantCompact bytes.Buffer
				if err := json.Compact(&gotCompact, repBytes); err != nil {
					t.Fatalf("compact replayed JSON: %v", err)
				}
				if err := json.Compact(&wantCompact, recBytes); err != nil {
					t.Fatalf("compact recorded JSON: %v", err)
				}
				if !bytes.Equal(gotCompact.Bytes(), wantCompact.Bytes()) {
					t.Fatalf("replayed JSON body drifted from recorded JSON:\ngot:  %s\nwant: %s", gotCompact.String(), wantCompact.String())
				}
			}
			if ex.RecordFormat == cassette.FormatSSE {
				recFrames := cassette.ParseSSEStream(recBytes)
				repFrames := cassette.ParseSSEStream(repBytes)
				if len(repFrames) != len(recFrames) {
					t.Fatalf("replayed SSE frame count=%d want=%d", len(repFrames), len(recFrames))
				}
			}
		})
	}
}

func assertGeneratedShellInSync(t *testing.T, shPath, wantSh string) {
	t.Helper()
	gotBytes, err := os.ReadFile(shPath)
	if err != nil {
		t.Fatalf("missing generated artifact %s (%v); run `make gen`", shPath, err)
	}
	if string(gotBytes) != wantSh {
		t.Errorf("artifact %s is out of sync with its openapi.yaml; run `make gen`", shPath)
	}
}

func routeSetFromCatalog(list []server.RouteDescriptor) map[string]bool {
	out := make(map[string]bool, len(list))
	for _, r := range list {
		out[r.Method+" "+r.Path] = true
	}
	return out
}

func routeSetFromSpec(t *testing.T, label string, ops []spec.PathOperation) map[string]bool {
	t.Helper()
	out := make(map[string]bool, len(ops))
	for _, op := range ops {
		key := op.Method + " " + op.Path
		if out[key] {
			t.Errorf("duplicate operation %q in %s", key, label)
		}
		out[key] = true
	}
	return out
}

func scanGoSourceAST(t *testing.T, roots []string) (scenarios map[string]string, sliceModes map[string]bool, eolModes map[string]bool) {
	t.Helper()
	scenarios = make(map[string]string)
	sliceModes = make(map[string]bool)
	eolModes = make(map[string]bool)
	fset := token.NewFileSet()

	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			file, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				t.Fatalf("parse %s: %v", path, err)
			}
			ast.Inspect(file, func(n ast.Node) bool {
				switch node := n.(type) {
				case *ast.CallExpr:
					sel, ok := node.Fun.(*ast.SelectorExpr)
					if !ok || sel.Sel.Name != "Has" || len(node.Args) != 1 {
						return true
					}
					lit, ok := node.Args[0].(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						return true
					}
					val, err := strconv.Unquote(lit.Value)
					if err == nil && val != "" {
						pos := fset.Position(lit.Pos())
						if _, exists := scenarios[val]; !exists {
							scenarios[val] = pos.String()
						}
					}
				case *ast.ValueSpec:
					ident, ok := node.Type.(*ast.Ident)
					if !ok || (ident.Name != "SliceMode" && ident.Name != "EOLMode") {
						return true
					}
					for _, v := range node.Values {
						lit, ok := v.(*ast.BasicLit)
						if !ok || lit.Kind != token.STRING {
							continue
						}
						val, err := strconv.Unquote(lit.Value)
						if err != nil {
							continue
						}
						if ident.Name == "SliceMode" {
							sliceModes[val] = true
						} else {
							eolModes[val] = true
						}
					}
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", root, err)
		}
	}
	return scenarios, sliceModes, eolModes
}

func fetchHealthzScenarios(t *testing.T) map[string]bool {
	t.Helper()
	srv := server.New(10, true, nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("/healthz status=%d", rec.Code)
	}
	var payload struct {
		Scenarios map[string][]string `json:"scenarios"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode /healthz: %v", err)
	}
	out := make(map[string]bool)
	for _, list := range payload.Scenarios {
		for _, item := range list {
			out[item] = true
		}
	}
	return out
}

func toUniqueSet(t *testing.T, label string, items []string) map[string]bool {
	t.Helper()
	out := make(map[string]bool, len(items))
	for _, item := range items {
		if out[item] {
			t.Errorf("duplicate entry %q in %s", item, label)
		}
		out[item] = true
	}
	return out
}

func assertSetsEqual(t *testing.T, nameA string, a map[string]bool, nameB string, b map[string]bool) {
	t.Helper()
	for _, k := range sortedKeys(a) {
		if !b[k] {
			t.Errorf("drift (%s -> %s): %q exists in %s but is missing from %s", nameA, nameB, k, nameA, nameB)
		}
	}
	for _, k := range sortedKeys(b) {
		if !a[k] {
			t.Errorf("drift (%s -> %s): %q exists in %s but is missing from %s", nameB, nameA, k, nameB, nameA)
		}
	}
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
