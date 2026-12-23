package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gateway/mock-llm/internal/cassette"
	"gateway/mock-llm/internal/directive"
	"gateway/mock-llm/internal/server"
	"gateway/mock-llm/internal/sse"
)

// Service orchestrates all headless Studio operations (scenarios, suites, legacy import,
// live recording, replay batch testing, and direct mock-server suite mounting).
type Service struct {
	repo       Repository
	mockSrv    *server.Server
	importSrc  ImportSources
	httpClient *http.Client

	mu          sync.RWMutex
	selfBaseURL string
}

// NewService creates a headless Studio Service backed by repo and wired to mockSrv.
func NewService(repo Repository, mockSrv *server.Server, importSrc ImportSources) *Service {
	s := &Service{
		repo:      repo,
		mockSrv:   mockSrv,
		importSrc: importSrc,
		httpClient: &http.Client{
			Timeout: 180 * time.Second,
		},
		selfBaseURL: "http://127.0.0.1:18080",
	}
	if mockSrv != nil && mockSrv.Recorder() != nil {
		mockSrv.Recorder().SetOnInteractionSaved(s.syncRecordedInteractionToRepo)
	}
	return s
}

func (s *Service) syncRecordedInteractionToRepo(cassetteID, upstreamProfile string, it cassette.Interaction) {
	if s.repo == nil || strings.TrimSpace(cassetteID) == "" {
		return
	}
	sc := ScenarioFromCassetteInteraction(cassetteID, upstreamProfile, time.Now().UTC().Format(time.RFC3339), it, 0)
	_, _ = s.repo.UpsertScenario(context.Background(), sc)
}

// SetSelfBaseURL records the actual bound local HTTP base URL (e.g. http://127.0.0.1:18080 or ephemeral test port).
func (s *Service) SetSelfBaseURL(u string) {
	s.mu.Lock()
	s.selfBaseURL = strings.TrimRight(strings.TrimSpace(u), "/")
	s.mu.Unlock()
}

// SelfBaseURL returns the configured local mock-llm HTTP base URL.
func (s *Service) SelfBaseURL() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.selfBaseURL
}

// Repository exposes the underlying File or MySQL Repository.
func (s *Service) Repository() Repository { return s.repo }

// ImportLegacy runs the idempotent legacy .http / cassette / openapi importer.
func (s *Service) ImportLegacy(ctx context.Context) (*ImportReport, error) {
	return ImportLegacy(ctx, s.repo, s.importSrc)
}

// ExecuteRecord performs a headless live recording against req.UpstreamEndpointID or req.APIBaseURL,
// scrubs all credentials, enriches feature traits, persists the Scenario into the active Repository, and returns it.
func (s *Service) ExecuteRecord(ctx context.Context, req RecordExecuteRequest) (*Scenario, error) {
	var upstreamEp *StudioEndpoint
	if uid := strings.TrimSpace(req.UpstreamEndpointID); uid != "" {
		ep, err := s.repo.GetEndpoint(ctx, uid)
		if err != nil {
			return nil, fmt.Errorf("upstream endpoint %q: %w", uid, err)
		}
		if ep.Kind != EndpointKindUpstream {
			return nil, fmt.Errorf("endpoint %q has kind %q, expected %q", uid, ep.Kind, EndpointKindUpstream)
		}
		upstreamEp = ep
	}

	baseURL := strings.TrimRight(strings.TrimSpace(req.APIBaseURL), "/")
	if baseURL == "" && upstreamEp != nil {
		baseURL = strings.TrimRight(strings.TrimSpace(upstreamEp.BaseURL), "/")
	}
	if baseURL == "" {
		return nil, errors.New("api_base_url or upstream_endpoint_id is required")
	}
	if !strings.HasPrefix(baseURL, "http://") && !strings.HasPrefix(baseURL, "https://") {
		return nil, fmt.Errorf("api_base_url %q must start with http:// or https://", baseURL)
	}

	effectiveAPIKey := strings.TrimSpace(req.APIKey)
	if effectiveAPIKey == "" && upstreamEp != nil {
		effectiveAPIKey = strings.TrimSpace(upstreamEp.APIKey)
	}
	if strings.TrimSpace(req.Provider) == "" && upstreamEp != nil && upstreamEp.Provider != "" {
		req.Provider = upstreamEp.Provider
	}

	uiProto := NormalizeProtocol(directive.Protocol(req.Protocol), req.Path)
	dirProto := ToDirectiveProtocol(uiProto)

	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = http.MethodPost
	}

	rawBody := bytes.TrimSpace(req.RequestBody)
	rawStringBody := req.RawRequestBody
	useRawBody := rawStringBody != ""
	// Allow callers piping POST /api/v1/record/parse-curl output directly into record/execute:
	// unwrap a JSON-encoded string request_body transparently into JSON object or raw text.
	if !useRawBody && len(rawBody) >= 2 && rawBody[0] == '"' {
		var unwrapped string
		if err := json.Unmarshal(rawBody, &unwrapped); err == nil {
			trimmed := strings.TrimSpace(unwrapped)
			switch {
			case trimmed == "":
				rawBody = nil
			case json.Valid([]byte(trimmed)):
				rawBody = []byte(trimmed)
			default:
				rawStringBody = unwrapped
				useRawBody = true
			}
		}
	}
	var wireReqBytes []byte
	if useRawBody {
		wireReqBytes = []byte(rawStringBody)
	} else {
		if len(rawBody) == 0 && method == http.MethodPost {
			rawBody = defaultRequestBodyForProtocol(uiProto, req.Model)
		}
		if len(rawBody) > 0 && !json.Valid(rawBody) {
			return nil, errors.New("request_body must be valid JSON (or pass raw_request_body for intentionally malformed payloads)")
		}
		wireReqBytes = rawBody
	}

	// Determine stream flag & apply Model override to body when applicable.
	var bodyMap map[string]any
	if !useRawBody && len(rawBody) > 0 {
		_ = json.Unmarshal(rawBody, &bodyMap)
	}
	stream := false
	reqModel := strings.TrimSpace(req.Model)
	if bodyMap != nil {
		if st, ok := bodyMap["stream"].(bool); ok {
			stream = st
		}
		if reqModel == "" && upstreamEp != nil && strings.TrimSpace(upstreamEp.DefaultModel) != "" {
			bodyModel, _ := bodyMap["model"].(string)
			if strings.TrimSpace(bodyModel) == "" {
				reqModel = strings.TrimSpace(upstreamEp.DefaultModel)
			}
		}
		if reqModel != "" && uiProto != ProtoGemini {
			bodyMap["model"] = reqModel
			if reEncoded, err := json.Marshal(bodyMap); err == nil {
				rawBody = reEncoded
				wireReqBytes = reEncoded
			}
		}
	}

	model := reqModel
	if model == "" && bodyMap != nil {
		model, _ = bodyMap["model"].(string)
	}
	if model == "" && upstreamEp != nil {
		model = strings.TrimSpace(upstreamEp.DefaultModel)
	}

	reqPath := strings.TrimSpace(req.Path)
	reqQuery := strings.TrimSpace(req.Query)
	if reqPath == "" {
		reqPath, reqQuery = DefaultEndpointPath(uiProto, model, stream)
	} else if uiProto == ProtoGemini && model != "" && strings.Contains(reqPath, "/models/") {
		reqPath = rewriteGeminiModelInPath(reqPath, model)
	}

	targetURL := joinBaseAndPath(baseURL, reqPath, reqQuery)
	var bodyReader io.Reader
	if len(wireReqBytes) > 0 {
		bodyReader = bytes.NewReader(wireReqBytes)
	}
	httpReq, err := http.NewRequestWithContext(ctx, method, targetURL, bodyReader)
	if err != nil {
		return nil, fmt.Errorf("build record request: %w", err)
	}

	safeReqHeaders := make(map[string]string)
	mergedHeaders := make(map[string]string)
	if upstreamEp != nil {
		for hk, hv := range upstreamEp.Headers {
			mergedHeaders[hk] = hv
		}
	}
	for hk, hv := range req.Headers {
		mergedHeaders[hk] = hv
	}
	for hk, hv := range mergedHeaders {
		lower := strings.ToLower(strings.TrimSpace(hk))
		if lower == "" || isSensitiveHeaderName(lower) || strings.HasPrefix(lower, "x-mock-record-") {
			continue
		}
		httpReq.Header.Set(hk, hv)
		safeReqHeaders[hk] = hv
	}
	if !req.SkipDefaultHeaders {
		if method == http.MethodPost || method == http.MethodPut {
			if httpReq.Header.Get("Content-Type") == "" {
				httpReq.Header.Set("Content-Type", "application/json")
				safeReqHeaders["Content-Type"] = "application/json"
			}
		}
		if uiProto == ProtoMessage && httpReq.Header.Get("anthropic-version") == "" {
			httpReq.Header.Set("anthropic-version", "2023-06-01")
			safeReqHeaders["anthropic-version"] = "2023-06-01"
		}
	}

	// Inject API key ONLY on the transient outbound HTTP request — NEVER saved into Scenario.
	applyProtocolAuthHeader(httpReq, dirProto, effectiveAPIKey)

	t0 := time.Now()
	resp, err := s.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("upstream %s request failed: %w", targetURL, err)
	}
	rawResp, readErr := io.ReadAll(io.LimitReader(resp.Body, 16*1024*1024))
	_ = resp.Body.Close()
	durMs := float64(time.Since(t0).Microseconds()) / 1000.0

	ct := resp.Header.Get("Content-Type")
	isSSE := strings.Contains(strings.ToLower(ct), "text/event-stream") || (stream && bytes.Contains(rawResp, []byte("data:")))
	safeRespHeaders := extractSafeRespHeaders(resp.Header)

	scResp := ScenarioResponse{
		Status:      resp.StatusCode,
		ContentType: ct,
		Headers:     safeRespHeaders,
		DurationMs:  durMs,
	}

	wireFmt := cassette.FormatJSON
	if isSSE {
		wireFmt = cassette.FormatSSE
		frames := cassette.ParseSSEStream(rawResp)
		scResp.SSEFrames = frames
		scResp.FrameCount = len(frames)
		if readErr != nil {
			scResp.RawBody = fmt.Sprintf("stream read interrupted: %v", readErr)
		}
	} else {
		trimmed := bytes.TrimSpace(rawResp)
		if len(trimmed) == 0 {
			wireFmt = cassette.FormatEmpty
		} else if json.Valid(trimmed) {
			scResp.JSONBody = append(json.RawMessage(nil), trimmed...)
		} else {
			scResp.RawBody = string(rawResp)
		}
	}

	provider := NormalizeProvider(req.Provider)
	if provider == "" {
		provider = "sglang"
	}
	writeCassette := strings.Trim(strings.TrimSpace(req.WriteCassette), "/")
	suite := strings.TrimSpace(req.Suite)
	if suite == "" {
		if writeCassette != "" {
			suite = strings.Split(writeCassette, "/")[0]
		} else {
			suite = "recorded-" + sanitizeSlug(provider)
		}
	}
	caseID := strings.TrimSpace(req.CaseID)
	if caseID == "" {
		caseID = fmt.Sprintf("REC-%d", time.Now().Unix()%100000)
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		if strings.TrimSpace(req.CaseID) != "" {
			name = ChineseScenarioTitle(caseID, wireFmt, scResp.Status)
		} else {
			modeLabel := "单轮 JSON"
			if wireFmt == cassette.FormatSSE {
				modeLabel = "单轮 SSE"
			}
			if model != "" {
				name = fmt.Sprintf("%s · %s (%s)", modeLabel, model, uiProto)
			} else {
				name = fmt.Sprintf("%s (%s)", modeLabel, uiProto)
			}
		}
	}
	desc := strings.TrimSpace(req.Description)
	if desc == "" && strings.TrimSpace(req.CaseID) != "" {
		desc = ChineseScenarioDescription(suite, uiProto, caseID, method, reqPath, wireFmt, scResp.Status, 1)
	}

	scenarioID := strings.TrimSpace(req.ID)
	if scenarioID == "" {
		if writeCassette != "" && strings.TrimSpace(req.CaseID) != "" {
			scenarioID = sanitizeSlug(strings.ReplaceAll(writeCassette, "/", "--") + "--" + caseID)
		} else {
			scenarioID = fmt.Sprintf("%s--%s-%d", sanitizeSlug(suite), sanitizeSlug(name), time.Now().UnixMilli())
		}
	}
	sourceFile := ""
	cassetteCaseID := ""
	if writeCassette != "" {
		sourceFile = "replay/cassettes/" + writeCassette + ".json"
		cassetteCaseID = caseID
	}

	scReq := ScenarioRequest{
		Method:  method,
		Path:    reqPath,
		Query:   reqQuery,
		Headers: safeReqHeaders,
	}
	if useRawBody {
		scReq.RawBody = rawStringBody
	} else {
		scReq.BodyJSON = cloneRawMessage(rawBody)
	}

	sc := &Scenario{
		ID:             scenarioID,
		CaseID:         caseID,
		GroupKey:       strings.TrimSpace(req.GroupKey),
		GroupTitle:     strings.TrimSpace(req.GroupTitle),
		Name:           name,
		Description:    desc,
		Note:           strings.TrimSpace(req.Note),
		NegativeSpec:   cloneNegativeSpec(req.NegativeSpec),
		SourceType:     SourceRecorded,
		SourceFile:     sourceFile,
		Suite:          suite,
		Provider:       provider,
		Protocol:       uiProto,
		Category:       strings.TrimSpace(req.Category),
		VendorOnly:     strings.TrimSpace(req.VendorOnly),
		WireFormat:     wireFmt,
		Model:          model,
		HasSSEFault:    req.HasSSEFault || readErr != nil,
		SSEFaultType:   strings.TrimSpace(req.SSEFaultType),
		HasTools:       req.HasTools,
		HasThinking:    req.HasThinking,
		HasMultimodal:  req.HasMultimodal,
		Tags:           append([]string{"recorded", strings.ToLower(wireFmt)}, req.Tags...),
		Request:        scReq,
		Response:       scResp,
		TurnCount:      1,
		CassetteID:     writeCassette,
		CassetteCaseID: cassetteCaseID,
	}
	if readErr != nil && sc.SSEFaultType == "" {
		sc.SSEFaultType = "stream_interrupted"
	}
	DetectAndEnrichTraits(sc)

	// When using the SSOT FileRepository pointing at the same cassettesDir, UpsertScenario already writes the canonical file.
	// Write the disk cassette explicitly when backed by MySQL or when importSrc.CassettesDir differs from FileRepository.cassettesDir.
	needSeparateCassetteWrite := s.repo.BackendName() != "file"
	if fr, ok := s.repo.(*FileRepository); ok && writeCassette != "" && s.importSrc.CassettesDir != "" {
		absA, errA := filepath.Abs(fr.cassettesDir)
		absB, errB := filepath.Abs(s.importSrc.CassettesDir)
		if errA != nil || errB != nil || absA != absB {
			needSeparateCassetteWrite = true
		}
	}
	if writeCassette != "" && s.importSrc.CassettesDir != "" && needSeparateCassetteWrite {
		if err := upsertDiskCassetteInteraction(s.importSrc.CassettesDir, writeCassette, sc, req.Description); err != nil {
			return nil, fmt.Errorf("persist cassette %q: %w", writeCassette, err)
		}
	}

	saved, err := s.repo.UpsertScenario(ctx, sc)
	if err != nil {
		return nil, fmt.Errorf("persist recorded scenario: %w", err)
	}
	return saved, nil
}

func upsertDiskCassetteInteraction(cassettesDir, cassetteID string, sc *Scenario, rawDesc string) error {
	cleanedID, targetPath, err := cassette.ResolveCassettePath(cassettesDir, cassetteID)
	if err != nil {
		return err
	}
	cassetteID = cleanedID
	var tape cassette.Cassette
	if raw, readErr := os.ReadFile(targetPath); readErr == nil {
		if err := json.Unmarshal(raw, &tape); err != nil {
			return fmt.Errorf("decode existing cassette: %w", err)
		}
	} else if os.IsNotExist(readErr) {
		tape = cassette.Cassette{
			SchemaVersion:   cassette.SchemaVersion,
			ID:              cassetteID,
			Description:     sc.Suite + " recorded cassette",
			RecordedAt:      time.Now().UTC().Format(time.RFC3339),
			UpstreamProfile: sc.Provider,
			RepeatTrackTail: true,
		}
	} else {
		return readErr
	}

	desc := strings.TrimSpace(rawDesc)
	if desc == "" {
		desc = sc.Name
	}
	inter := cassette.Interaction{
		CaseID:      sc.CaseID,
		Description: desc,
		Note:        strings.TrimSpace(sc.Note),
		Track:       cassette.TrackMainTurn,
		Protocol:    ToDirectiveProtocol(sc.Protocol),
		WireFormat:  sc.WireFormat,
		Request: cassette.RecordedRequest{
			Method:       sc.Request.Method,
			Path:         sc.Request.Path,
			Query:        sc.Request.Query,
			Headers:      cloneStringMap(sc.Request.Headers),
			Model:        sc.Model,
			Stream:       sc.WireFormat == cassette.FormatSSE,
			ToolsCount:   len(sc.ToolNames),
			ToolNames:    append([]string(nil), sc.ToolNames...),
			ThinkingType: sc.ThinkingType,
			BodyJSON:     cloneRawMessage(sc.Request.BodyJSON),
			RawBody:      sc.Request.RawBody,
		},
		Response: cassette.RecordedResponse{
			Status:      sc.Response.Status,
			ContentType: sc.Response.ContentType,
			Headers:     cloneStringMap(sc.Response.Headers),
			SSEFrames:   append([]sse.Frame(nil), sc.Response.SSEFrames...),
			JSONBody:    cloneRawMessage(sc.Response.JSONBody),
		},
		RecordedDurationMs: sc.Response.DurationMs,
	}

	replaced := false
	for i := range tape.Interactions {
		if tape.Interactions[i].CaseID != "" && tape.Interactions[i].CaseID == inter.CaseID {
			inter.Seq = tape.Interactions[i].Seq
			tape.Interactions[i] = inter
			replaced = true
			break
		}
	}
	if !replaced {
		inter.Seq = len(tape.Interactions) + 1
		tape.Interactions = append(tape.Interactions, inter)
	}
	if err := cassette.Validate(&tape); err != nil {
		return fmt.Errorf("validate updated cassette: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
		return err
	}
	encoded, err := json.MarshalIndent(&tape, "", "  ")
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')
	tmp := targetPath + ".tmp"
	if err := os.WriteFile(tmp, encoded, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, targetPath)
}

func defaultRequestBodyForProtocol(uiProto, model string) []byte {
	switch uiProto {
	case ProtoResponses:
		if model == "" {
			model = "DeepSeek-V4-Flash-Vision-Exp"
		}
		raw, _ := json.Marshal(map[string]any{
			"model":  model,
			"stream": false,
			"input":  "Hello from Mock LLM Studio",
		})
		return raw
	case ProtoMessage:
		if model == "" {
			model = "DeepSeek-V4-Flash-Vision-Exp"
		}
		raw, _ := json.Marshal(map[string]any{
			"model":      model,
			"max_tokens": 256,
			"stream":     false,
			"messages":   []map[string]any{{"role": "user", "content": "Hello from Mock LLM Studio"}},
		})
		return raw
	case ProtoGemini:
		raw, _ := json.Marshal(map[string]any{
			"contents": []map[string]any{
				{"role": "user", "parts": []map[string]any{{"text": "Hello from Mock LLM Studio"}}},
			},
		})
		return raw
	default:
		if model == "" {
			model = "DeepSeek-V4-Flash-Vision-Exp"
		}
		raw, _ := json.Marshal(map[string]any{
			"model":    model,
			"stream":   false,
			"messages": []map[string]any{{"role": "user", "content": "Hello from Mock LLM Studio"}},
		})
		return raw
	}
}

func joinBaseAndPath(baseURL, reqPath, rawQuery string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	p := "/" + strings.TrimLeft(reqPath, "/")
	if strings.HasSuffix(base, "/v1") && strings.HasPrefix(p, "/v1/") {
		p = strings.TrimPrefix(p, "/v1")
	}
	if strings.HasSuffix(base, "/v1beta") && strings.HasPrefix(p, "/v1beta/") {
		p = strings.TrimPrefix(p, "/v1beta")
	}
	full := base + p
	if rawQuery != "" {
		full += "?" + rawQuery
	}
	return full
}

func rewriteGeminiModelInPath(reqPath, model string) string {
	idx := strings.Index(reqPath, "/models/")
	if idx == -1 {
		return reqPath
	}
	rest := reqPath[idx+len("/models/"):]
	colon := strings.IndexByte(rest, ':')
	if colon == -1 {
		return reqPath[:idx+len("/models/")] + model
	}
	return reqPath[:idx+len("/models/")] + model + rest[colon:]
}

func applyProtocolAuthHeader(req *http.Request, proto directive.Protocol, apiKey string) {
	if apiKey == "" {
		return
	}
	switch proto {
	case directive.ProtoAnthropic:
		req.Header.Set("x-api-key", apiKey)
		req.Header.Set("Authorization", "Bearer "+apiKey)
	case directive.ProtoGemini:
		req.Header.Set("x-goog-api-key", apiKey)
	default:
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
}

func isSensitiveHeaderName(lower string) bool {
	return strings.Contains(lower, "key") ||
		strings.Contains(lower, "auth") ||
		strings.Contains(lower, "token") ||
		strings.Contains(lower, "secret") ||
		strings.Contains(lower, "cookie")
}

func extractSafeRespHeaders(h http.Header) map[string]string {
	allow := []string{
		"Server", "Allow", "Retry-After", "X-Error-Code",
		"X-Route-Id", "X-Router-Error-Code", "X-Mock-Protocol",
		"X-Mock-Scenario", "X-Mock-Slice-Mode", "X-Mock-EOL-Mode",
		"X-Mock-Wire-Bytes", "X-Mock-Chunk-Count",
	}
	out := make(map[string]string)
	for _, k := range allow {
		if v := h.Get(k); v != "" {
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
