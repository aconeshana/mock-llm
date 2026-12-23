package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gateway/mock-llm/internal/cassette"
	"gateway/mock-llm/internal/server"
	"gateway/mock-llm/internal/spec"
	"gateway/mock-llm/internal/sse"
)

// ImportSources points the Studio bootstrapper at real recorded cassettes and built-in SSE transport faults.
type ImportSources struct {
	CassettesDir      string
	ReplayOpenAPIYAML []byte
}

// ImportLegacy inspects, adapts, and idempotently imports all real recorded cassettes under replay/cassettes/
// plus the 17 real-world SSE packet-splitting / TCP-reset synthetic fault scenarios into repo.
func ImportLegacy(ctx context.Context, repo Repository, src ImportSources) (*ImportReport, error) {
	t0 := time.Now()
	report := &ImportReport{
		BySuite:    make(map[string]int),
		ByProvider: make(map[string]int),
		ByProtocol: make(map[string]int),
	}

	builtinSuites := []TestSuite{
		{
			ID:          "sglang-router",
			Name:        "SGLang Router 真实实录",
			Description: "官方 Rust sgl-router 全协议实录场景 (DeepSeek-V4-Flash-Vision-Exp)",
			Provider:    "sglang",
			Builtin:     true,
		},
		{
			ID:          "sglang-worker",
			Name:        "SGLang Worker 真实实录",
			Description: "直连 Python SGLang Worker 全协议实录场景 (用于与 Router 行为对照)",
			Provider:    "sglang",
			Builtin:     true,
		},
		{
			ID:          "volcengine-ark",
			Name:        "火山方舟 Volcengine Ark 真实实录",
			Description: "火山方舟官方 API 全协议与 Bot/WebSearch 实录场景 (doubao-seed-2-0-mini-260428)",
			Provider:    "volcengine-ark",
			Builtin:     true,
		},
		{
			ID:          "synthetic-sse-faults",
			Name:        "SSE 拆包与断链合成故障集",
			Description: "真实上游难以稳定复现的传输层 SSE 切片、换行边界、畸形帧与 TCP RST 硬断链故障集",
			Provider:    "synthetic",
			Builtin:     true,
		},
	}
	for _, st := range builtinSuites {
		if _, err := repo.UpsertSuite(ctx, st); err != nil {
			return nil, fmt.Errorf("upsert builtin suite %q: %w", st.ID, err)
		}
		report.SuitesCreated++
	}

	var allScenarios []*Scenario
	seq := 1

	// 1. Import 100% direct/official upstream recorded cassettes (sglang-router, sglang-worker, volcengine-ark).
	var activeRecordedIDs map[string]bool
	if src.CassettesDir != "" {
		recorded, warnings, err := importCassetteSuites(src.CassettesDir, &seq)
		if err != nil {
			return nil, err
		}
		activeRecordedIDs = make(map[string]bool, len(recorded))
		for _, sc := range recorded {
			activeRecordedIDs[sc.ID] = true
		}
		allScenarios = append(allScenarios, recorded...)
		report.Warnings = append(report.Warnings, warnings...)
	}

	// 2. Import only the 17 real-world transport-level SSE packet-splitting / TCP-reset synthetic fault cases.
	var activeSyntheticIDs map[string]bool
	if len(src.ReplayOpenAPIYAML) > 0 {
		mockSrv := server.New(200, true, nil)
		ts := httptest.NewServer(mockSrv)
		defer ts.Close()

		synList, warnings, err := importSSETransportFaults(ts.URL, src.ReplayOpenAPIYAML, &seq)
		if err != nil {
			return nil, err
		}
		activeSyntheticIDs = make(map[string]bool, len(synList))
		for _, sc := range synList {
			activeSyntheticIDs[sc.ID] = true
		}
		allScenarios = append(allScenarios, synList...)
		report.Warnings = append(report.Warnings, warnings...)
	}

	if _, err := repo.BulkUpsertScenarios(ctx, allScenarios); err != nil {
		return nil, fmt.Errorf("bulk upsert imported scenarios: %w", err)
	}

	// Prune obsolete cassette-backed scenarios removed from replay/cassettes/ in builtin suites
	// so re-importing into an existing File or MySQL repository stays strictly in sync with cassettes.
	if activeRecordedIDs != nil {
		for _, suiteID := range []string{"sglang-router", "sglang-worker", "volcengine-ark"} {
			var staleIDs []string
			for page := 1; ; page++ {
				pg, err := repo.ListScenarios(ctx, ScenarioFilter{
					Suite:    suiteID,
					Page:     page,
					PageSize: 500,
				})
				if err != nil {
					return nil, fmt.Errorf("list %s for pruning: %w", suiteID, err)
				}
				for _, item := range pg.Items {
					if item.SourceType == SourceRecorded && strings.HasPrefix(item.SourceFile, "replay/cassettes/") && !activeRecordedIDs[item.ID] {
						staleIDs = append(staleIDs, item.ID)
					}
				}
				if page >= pg.TotalPages {
					break
				}
			}
			for _, id := range staleIDs {
				if err := repo.DeleteScenario(ctx, id); err != nil {
					return nil, fmt.Errorf("prune stale cassette scenario %q: %w", id, err)
				}
			}
		}
	}

	// Prune obsolete built-in synthetic SSE fault scenarios (e.g. retired Tier-3 cases)
	// so re-importing into an existing File or MySQL repository stays strictly in sync.
	if activeSyntheticIDs != nil {
		var staleIDs []string
		for page := 1; ; page++ {
			pg, err := repo.ListScenarios(ctx, ScenarioFilter{
				Suite:    "synthetic-sse-faults",
				Page:     page,
				PageSize: 200,
			})
			if err != nil {
				return nil, fmt.Errorf("list synthetic-sse-faults for pruning: %w", err)
			}
			for _, item := range pg.Items {
				if item.SourceType == SourceSynthetic && item.SourceFile == "builtin:sse-faults" && !activeSyntheticIDs[item.ID] {
					staleIDs = append(staleIDs, item.ID)
				}
			}
			if page >= pg.TotalPages {
				break
			}
		}
		for _, id := range staleIDs {
			if err := repo.DeleteScenario(ctx, id); err != nil {
				return nil, fmt.Errorf("prune stale synthetic scenario %q: %w", id, err)
			}
		}
	}

	for _, sc := range allScenarios {
		report.TotalImported++
		report.BySuite[sc.Suite]++
		report.ByProvider[sc.Provider]++
		report.ByProtocol[sc.Protocol]++
	}
	report.DurationMs = float64(time.Since(t0).Microseconds()) / 1000.0
	return report, nil
}

func importCassetteSuites(cassettesDir string, seq *int) ([]*Scenario, []string, error) {
	var out []*Scenario
	var warnings []string

	if _, err := os.Stat(cassettesDir); os.IsNotExist(err) {
		return nil, nil, nil
	}

	absRoot, err := filepath.Abs(cassettesDir)
	if err != nil {
		return nil, nil, err
	}
	var files []string
	err = filepath.WalkDir(absRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !d.IsDir() && strings.HasSuffix(d.Name(), ".json") {
			if strings.Contains(filepath.ToSlash(p), "/synthetic-sse-faults/") {
				return nil
			}
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		return nil, nil, fmt.Errorf("walk cassettes dir %s: %w", cassettesDir, err)
	}
	sort.Strings(files)

	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("read %s: %v", f, err))
			continue
		}
		var tape cassette.Cassette
		if err := json.Unmarshal(raw, &tape); err != nil {
			warnings = append(warnings, fmt.Sprintf("decode %s: %v", f, err))
			continue
		}
		if err := cassette.Validate(&tape); err != nil {
			warnings = append(warnings, fmt.Sprintf("validate %s: %v", f, err))
			continue
		}

		topSuite := strings.Split(tape.ID, "/")[0]
		sourceFile := "replay/cassettes/" + tape.ID + ".json"
		provider, variant := inferProviderForSuite(topSuite, tape.UpstreamProfile)

		hasNamedCases := false
		for _, it := range tape.Interactions {
			if it.CaseID != "" {
				hasNamedCases = true
				break
			}
		}

		if hasNamedCases {
			for _, it := range tape.Interactions {
				sc := ScenarioFromCassetteInteraction(tape.ID, tape.UpstreamProfile, tape.RecordedAt, it, *seq)
				out = append(out, sc)
				*seq++
			}
		} else {
			// Multi-turn session cassette (without per-case CaseIDs): 1 Scenario preserving all turns.
			first := tape.Interactions[0]
			baseID := path.Base(tape.ID)
			id := sanitizeSlug(strings.ReplaceAll(tape.ID, "/", "--"))
			reqBody := cloneRawMessage(first.Request.BodyJSON)
			if len(reqBody) == 0 {
				reqBody = synthesizeTriggerBody(tape.ID, first)
			}
			method := first.Request.Method
			if method == "" {
				method = http.MethodPost
			}
			reqPath := first.Request.Path
			if reqPath == "" {
				reqPath = "/v1/messages"
			}
			name := ChineseScenarioTitle(baseID, first.WireFormat, first.Response.Status)
			protoNorm := NormalizeProtocol(first.Protocol, reqPath)
			sc := &Scenario{
				ID:              id,
				SeqNo:           *seq,
				CaseID:          baseID,
				Name:            name,
				Description:     ChineseScenarioDescription(topSuite, protoNorm, baseID, method, reqPath, first.WireFormat, first.Response.Status, len(tape.Interactions)),
				SourceType:      SourceRecorded,
				SourceFile:      sourceFile,
				Suite:           topSuite,
				Provider:        provider,
				ProviderVariant: variant,
				Protocol:        protoNorm,
				WireFormat:      first.WireFormat,
				Model:           first.Request.Model,
				ToolNames:       append([]string(nil), first.Request.ToolNames...),
				HasTools:        first.Request.ToolsCount > 0,
				ThinkingType:    first.Request.ThinkingType,
				Tags:            []string{topSuite, "multi_turn", strings.ToLower(first.WireFormat)},
				Request: ScenarioRequest{
					Method:   method,
					Path:     reqPath,
					Query:    first.Request.Query,
					Headers:  cloneStringMap(first.Request.Headers),
					BodyJSON: reqBody,
				},
				Response: ScenarioResponse{
					Status:      first.Response.Status,
					ContentType: first.Response.ContentType,
					Headers:     cloneStringMap(first.Response.Headers),
					JSONBody:    cloneRawMessage(first.Response.JSONBody),
					SSEFrames:   append([]sse.Frame(nil), first.Response.SSEFrames...),
					FrameCount:  len(first.Response.SSEFrames),
					DurationMs:  first.RecordedDurationMs,
				},
				Turns:      append([]cassette.Interaction(nil), tape.Interactions...),
				TurnCount:  len(tape.Interactions),
				CassetteID: tape.ID,
				CreatedAt:  tape.RecordedAt,
			}
			DetectAndEnrichTraits(sc)
			out = append(out, sc)
			*seq++
		}
	}
	return out, warnings, nil
}

// ScenarioFromCassetteInteraction converts a single recorded cassette Interaction into a fully
// enriched Studio Scenario with deterministic ID, Chinese title/description, module category,
// and vendor-exclusive traits. Shared by both ImportLegacy and live proxy auto-sync.
func ScenarioFromCassetteInteraction(cassetteID, upstreamProfile, recordedAt string, it cassette.Interaction, seqNo int) *Scenario {
	topSuite := strings.Split(cassetteID, "/")[0]
	sourceFile := "replay/cassettes/" + cassetteID + ".json"
	provider, variant := inferProviderForSuite(topSuite, upstreamProfile)

	caseID := strings.TrimSpace(it.CaseID)
	if caseID == "" {
		caseID = fmt.Sprintf("seq_%d", it.Seq)
	}
	id := sanitizeSlug(strings.ReplaceAll(cassetteID, "/", "--") + "--" + caseID)
	name := ChineseScenarioTitle(caseID, it.WireFormat, it.Response.Status)
	reqPath := it.Request.Path
	if reqPath == "" {
		reqPath = "/v1/chat/completions"
	}
	method := it.Request.Method
	if method == "" {
		method = http.MethodPost
	}
	protoNorm := NormalizeProtocol(it.Protocol, reqPath)
	sc := &Scenario{
		ID:              id,
		SeqNo:           seqNo,
		CaseID:          caseID,
		Name:            name,
		Description:     ChineseScenarioDescription(topSuite, protoNorm, caseID, method, reqPath, it.WireFormat, it.Response.Status, 1),
		Note:            strings.TrimSpace(it.Note),
		SourceType:      SourceRecorded,
		SourceFile:      sourceFile,
		Suite:           topSuite,
		Provider:        provider,
		ProviderVariant: variant,
		Protocol:        protoNorm,
		WireFormat:      it.WireFormat,
		Model:           it.Request.Model,
		ToolNames:       append([]string(nil), it.Request.ToolNames...),
		HasTools:        it.Request.ToolsCount > 0,
		ThinkingType:    it.Request.ThinkingType,
		HasThinking:     it.Request.ThinkingType != "" && it.Request.ThinkingType != "disabled",
		Tags:            buildCassetteTags(topSuite, path.Base(cassetteID), it.WireFormat, it.Response.Status),
		Request: ScenarioRequest{
			Method:   method,
			Path:     reqPath,
			Query:    it.Request.Query,
			Headers:  cloneStringMap(it.Request.Headers),
			BodyJSON: cloneRawMessage(it.Request.BodyJSON),
			RawBody:  it.Request.RawBody,
		},
		Response: ScenarioResponse{
			Status:      it.Response.Status,
			ContentType: it.Response.ContentType,
			Headers:     cloneStringMap(it.Response.Headers),
			JSONBody:    cloneRawMessage(it.Response.JSONBody),
			RawBody:     it.Response.RawBody,
			SSEFrames:   append([]sse.Frame(nil), it.Response.SSEFrames...),
			FrameCount:  len(it.Response.SSEFrames),
			DurationMs:  it.RecordedDurationMs,
		},
		TurnCount:      1,
		CassetteID:     cassetteID,
		CassetteCaseID: caseID,
		CreatedAt:      recordedAt,
	}
	DetectAndEnrichTraits(sc)
	return sc
}

// importSSETransportFaults keeps ONLY the 17 genuine real-world transport/wire-level SSE slicing, EOL,
// mid-stream fault, and TCP RST cases (excluding normal baselines & cases already covered by real recordings),
// and replaces placeholder model names (gpt-4o / gpt-5 / claude-sonnet-4-5) with "mock-sse-fault".
func importSSETransportFaults(baseURL string, rawSpec []byte, seq *int) ([]*Scenario, []string, error) {
	doc, err := spec.Parse(rawSpec)
	if err != nil {
		return nil, nil, fmt.Errorf("parse replay/openapi.yaml: %w", err)
	}
	var out []*Scenario
	var warnings []string

	for _, ex := range doc.Examples {
		// Retain strictly irreducible SSE transport/framing fault cases; skip baselines & duplicates.
		if !strings.HasPrefix(ex.ID, "sse_") || ex.ID == "sse_normal_text" {
			continue
		}
		if ex.Category == "replay_control" || strings.HasPrefix(ex.Endpoint, "/__mock/") {
			continue
		}

		// Scrub placeholder external model names so no fake gpt-4o / gpt-5 entries appear in Studio.
		cleanEx := ex
		cleanModel := "mock-sse-fault"
		cleanEx.ValueJSON = rewriteExampleModel(ex.ValueJSON, cleanModel)

		epPath, epQuery := splitEndpoint(cleanEx.Endpoint)
		proto := NormalizeProtocol("", epPath)
		wireFmt := cassette.FormatSSE

		reqHeaders := cloneStringMap(cleanEx.Headers)
		if reqHeaders == nil {
			reqHeaders = make(map[string]string)
		}
		if cleanEx.Method == http.MethodPost || cleanEx.Method == http.MethodPut {
			reqHeaders["Content-Type"] = "application/json"
		}

		resp, trace, wireDetected, warn := captureSyntheticBaseline(baseURL, cleanEx)
		if warn != "" {
			warnings = append(warnings, warn)
		}
		if wireDetected != "" {
			wireFmt = wireDetected
		}
		resp.StreamTrace = trace

		faultType := cleanEx.Scenario
		if faultType == "" {
			faultType = cleanEx.ID
		}

		sc := &Scenario{
			ID:           sanitizeSlug("synthetic--" + cleanEx.ID),
			SeqNo:        *seq,
			CaseID:       cleanEx.ID,
			Name:         ChineseScenarioTitle(cleanEx.ID, wireFmt, resp.Status),
			Description:  cleanEx.Description,
			SourceType:   SourceSynthetic,
			SourceFile:   "builtin:sse-faults",
			Suite:        "synthetic-sse-faults",
			Provider:     "synthetic",
			Protocol:     proto,
			WireFormat:   wireFmt,
			Model:        cleanModel,
			HasSSEFault:  true,
			SSEFaultType: faultType,
			Tags:         []string{"synthetic", cleanEx.Category, faultType},
			Request: ScenarioRequest{
				Method:       cleanEx.Method,
				Path:         epPath,
				Query:        epQuery,
				Headers:      reqHeaders,
				BodyJSON:     json.RawMessage(strings.TrimSpace(cleanEx.ValueJSON)),
				MockScenario: cleanEx.Scenario,
			},
			Response:  resp,
			TurnCount: 1,
		}
		DetectAndEnrichTraits(sc)
		out = append(out, sc)
		*seq++
	}
	return out, warnings, nil
}

func rewriteExampleModel(rawJSON, replacement string) string {
	trimmed := strings.TrimSpace(rawJSON)
	if trimmed == "" || !json.Valid([]byte(trimmed)) {
		return trimmed
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
		return trimmed
	}
	if _, exists := obj["model"]; exists {
		obj["model"] = replacement
		if encoded, err := json.Marshal(obj); err == nil {
			return string(encoded)
		}
	}
	return trimmed
}

func captureSyntheticBaseline(baseURL string, ex spec.CaseExample) (ScenarioResponse, *sse.StreamTrace, string, string) {
	t0 := time.Now()
	var bodyReader io.Reader
	if strings.TrimSpace(ex.ValueJSON) != "" {
		bodyReader = strings.NewReader(ex.ValueJSON)
	}
	req, err := http.NewRequest(ex.Method, baseURL+ex.Endpoint, bodyReader)
	if err != nil {
		return ScenarioResponse{Status: ex.ExpectedStatus}, nil, "", fmt.Sprintf("build baseline req %s: %v", ex.ID, err)
	}
	if ex.Method == http.MethodPost || ex.Method == http.MethodPut {
		req.Header.Set("Content-Type", "application/json")
	}
	for hk, hv := range ex.Headers {
		if strings.HasPrefix(strings.ToLower(hk), "x-mock-record-") {
			continue
		}
		req.Header.Set(hk, hv)
	}

	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return ScenarioResponse{
			Status:      ex.ExpectedStatus,
			RawBody:     fmt.Sprintf("[按预期触发 TCP RST 硬断链: %v]", err),
			TextPreview: ex.Expected,
			DurationMs:  float64(time.Since(t0).Microseconds()) / 1000.0,
		}, nil, cassette.FormatSSE, ""
	}
	rawBody, readErr := io.ReadAll(resp.Body)
	_ = resp.Body.Close()

	durMs := float64(time.Since(t0).Microseconds()) / 1000.0
	ct := resp.Header.Get("Content-Type")
	hdrs := make(map[string]string)
	for _, k := range []string{"Content-Type", "X-Mock-Protocol", "X-Mock-Scenario", "X-Mock-Slice-Mode", "X-Mock-EOL-Mode", "X-Mock-Wire-Bytes", "X-Mock-Chunk-Count"} {
		if v := resp.Header.Get(k); v != "" {
			hdrs[k] = v
		}
	}

	out := ScenarioResponse{
		Status:      resp.StatusCode,
		ContentType: ct,
		Headers:     hdrs,
		DurationMs:  durMs,
	}

	wireFmt := cassette.FormatJSON
	if strings.Contains(strings.ToLower(ct), "text/event-stream") || ex.ExpectedStatus == 0 {
		wireFmt = cassette.FormatSSE
		frames := cassette.ParseSSEStream(rawBody)
		if readErr != nil && ex.ExpectedStatus == 0 {
			out.Status = 0
			frames = append(frames, sse.Frame{
				Event: "transport_reset",
				Data:  fmt.Sprintf(`{"error":"abrupt_tcp_rst","detail":%q}`, readErr.Error()),
			})
			out.TextPreview = ex.Expected
		}
		out.SSEFrames = frames
		out.FrameCount = len(frames)
	} else if strings.Contains(strings.ToLower(ct), "eventstream") {
		wireFmt = cassette.FormatSSE
		out.RawBody = fmt.Sprintf("[Binary AWS Bedrock EventStream: %d bytes]", len(rawBody))
		out.TextPreview = ex.Expected
	} else {
		trimmed := bytes.TrimSpace(rawBody)
		if len(trimmed) == 0 {
			wireFmt = cassette.FormatEmpty
		} else if json.Valid(trimmed) {
			out.JSONBody = append(json.RawMessage(nil), trimmed...)
		} else {
			out.RawBody = string(rawBody)
		}
	}

	trace := fetchLastStreamTrace(client, baseURL)
	return out, trace, wireFmt, ""
}

func fetchLastStreamTrace(client *http.Client, baseURL string) *sse.StreamTrace {
	resp, err := client.Get(baseURL + "/__mock/requests?last=1")
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	var payload struct {
		Items []struct {
			StreamTrace *sse.StreamTrace `json:"stream_trace"`
		} `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil || len(payload.Items) == 0 {
		return nil
	}
	return payload.Items[0].StreamTrace
}

func inferProviderForSuite(topSuite, upstreamProfile string) (provider string, variant string) {
	lowerSuite := strings.ToLower(topSuite)
	switch {
	case strings.HasPrefix(lowerSuite, "sglang"):
		return "sglang", topSuite
	case strings.Contains(lowerSuite, "vllm"):
		return "vllm", topSuite
	case strings.Contains(lowerSuite, "tensor"):
		return "tensor-RT", topSuite
	case strings.Contains(lowerSuite, "volc"):
		return "volcengine-ark", topSuite
	default:
		if upstreamProfile != "" {
			return sanitizeSlug(upstreamProfile), topSuite
		}
		return sanitizeSlug(topSuite), ""
	}
}

func buildCassetteTags(suite, stem, wireFmt string, status int) []string {
	tags := []string{suite, stem, strings.ToLower(wireFmt)}
	if status >= 400 {
		tags = append(tags, fmt.Sprintf("http_%d", status))
	}
	return tags
}

func synthesizeTriggerBody(label string, it cassette.Interaction) json.RawMessage {
	model := it.Request.Model
	if model == "" {
		model = "DeepSeek-V4-Flash-Vision-Exp"
	}
	payload := map[string]any{
		"model":      model,
		"max_tokens": 512,
		"stream":     it.Request.Stream,
		"messages": []map[string]any{
			{"role": "user", "content": "Replay " + label},
		},
	}
	raw, _ := json.Marshal(payload)
	return raw
}

func splitEndpoint(ep string) (string, string) {
	if idx := strings.IndexByte(ep, '?'); idx != -1 {
		return ep[:idx], ep[idx+1:]
	}
	return ep, ""
}

func cloneStringMap(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	cp := make(map[string]string, len(m))
	for k, v := range m {
		cp[k] = v
	}
	return cp
}

func cloneRawMessage(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	cp := make(json.RawMessage, len(raw))
	copy(cp, raw)
	return cp
}
