package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"gateway/mock-llm/internal/cassette"
	"gateway/mock-llm/internal/server"
	"gateway/mock-llm/internal/sse"
)

// MountReplayRequest mounts a Studio suite, scenario ID, or inline scenario into the built-in Mock LLM Replayer.
type MountReplayRequest struct {
	Suite      string    `json:"suite,omitempty"`
	ScenarioID string    `json:"scenario_id,omitempty"`
	Scenario   *Scenario `json:"scenario,omitempty"`
	MatchMode  string    `json:"match_mode,omitempty"`
}

// MountReplayStatus reports the active mock-server replay suite state.
type MountReplayStatus struct {
	Loaded         bool   `json:"loaded"`
	ActiveCassette string `json:"active_cassette,omitempty"`
	MatchMode      string `json:"match_mode,omitempty"`
	Interactions   int    `json:"interactions,omitempty"`
	MockBaseURL    string `json:"mock_base_url,omitempty"`
}

// MountReplay loads a Studio suite or scenario directly into the local mockSrv.Replayer()
// so external gateways routed to mock-llm receive zero-inference responses.
func (s *Service) MountReplay(ctx context.Context, req MountReplayRequest) (*MountReplayStatus, error) {
	if s.mockSrv == nil {
		return nil, errors.New("mock server replayer is not attached")
	}

	var list []*Scenario
	var tapeID, desc string
	if req.Scenario != nil {
		list = []*Scenario{req.Scenario}
		scID := req.Scenario.ID
		if scID == "" {
			scID = req.Scenario.CaseID
		}
		if scID == "" {
			scID = "inline"
		}
		tapeID = "studio/" + scID
		desc = req.Scenario.Name
	} else if strings.TrimSpace(req.ScenarioID) != "" {
		sc, err := s.repo.GetScenario(ctx, req.ScenarioID)
		if err != nil {
			return nil, err
		}
		list = []*Scenario{sc}
		tapeID = "studio/" + sc.ID
		desc = sc.Name
	} else {
		suite := strings.TrimSpace(req.Suite)
		if suite == "" {
			return nil, errors.New("either suite or scenario_id is required to mount replay")
		}
		var err error
		list, err = s.repo.ResolveScenariosForReplay(ctx, ReplayRunRequest{Suite: suite})
		if err != nil {
			return nil, err
		}
		if strings.EqualFold(suite, "all") {
			filtered := make([]*Scenario, 0, len(list))
			for _, sc := range list {
				if sc.SourceType == SourceSynthetic && sc.Response.Status == 0 {
					continue
				}
				filtered = append(filtered, sc)
			}
			list = filtered
		}
		if len(list) == 0 {
			return nil, fmt.Errorf("suite %q contains zero mountable scenarios", suite)
		}
		tapeID = "studio/" + suite
		desc = fmt.Sprintf("Mounted Studio suite %s (%d scenarios)", suite, len(list))
	}

	tape, err := BuildCassetteFromScenarios(tapeID, desc, list)
	if err != nil {
		return nil, fmt.Errorf("build replay cassette: %w", err)
	}
	mode := strings.TrimSpace(req.MatchMode)
	if mode == "" {
		if len(list) == 1 && (len(list[0].Turns) > 1 || req.Scenario != nil) {
			mode = cassette.MatchModeTrack
		} else {
			mode = cassette.MatchModeRequest
		}
	}
	if err := s.mockSrv.Replayer().LoadDirect(tape, mode); err != nil {
		return nil, err
	}
	return &MountReplayStatus{
		Loaded:         true,
		ActiveCassette: tape.ID,
		MatchMode:      s.mockSrv.Replayer().MatchMode(),
		Interactions:   len(tape.Interactions),
		MockBaseURL:    s.SelfBaseURL(),
	}, nil
}

// UnmountReplay unloads any active replay cassette from mockSrv.Replayer().
func (s *Service) UnmountReplay() MountReplayStatus {
	if s.mockSrv != nil {
		s.mockSrv.Replayer().Reset(false)
	}
	return MountReplayStatus{
		Loaded:      false,
		MockBaseURL: s.SelfBaseURL(),
	}
}

// CurrentMountStatus returns the live active status of mockSrv.Replayer().
func (s *Service) CurrentMountStatus() MountReplayStatus {
	if s.mockSrv == nil {
		return MountReplayStatus{Loaded: false}
	}
	rep := s.mockSrv.Replayer()
	return MountReplayStatus{
		Loaded:         rep.IsActive(),
		ActiveCassette: rep.ActiveID(),
		MatchMode:      rep.MatchMode(),
		Interactions:   rep.ActiveInteractionCount(),
		MockBaseURL:    s.SelfBaseURL(),
	}
}

// ExecuteReplayRun executes a headless replay test run over a test suite ("all" for full catalog),
// filtered query, or explicit scenario IDs against a managed target gateway endpoint or raw APIBaseURL,
// optionally coordinating the built-in Mock LLM server before every scenario.
func (s *Service) ExecuteReplayRun(ctx context.Context, req ReplayRunRequest) (*ReplayRun, error) {
	scenarios, err := s.repo.ResolveScenariosForReplay(ctx, req)
	if err != nil {
		return nil, err
	}
	if len(scenarios) == 0 {
		return nil, errors.New("no matching scenarios found for replay test")
	}

	var targetEp *StudioEndpoint
	if tid := strings.TrimSpace(req.TargetEndpointID); tid != "" {
		ep, epErr := s.repo.GetEndpoint(ctx, tid)
		if epErr != nil {
			return nil, fmt.Errorf("target endpoint %q: %w", tid, epErr)
		}
		if ep.Kind != EndpointKindTarget {
			return nil, fmt.Errorf("endpoint %q has kind %q, expected %q", tid, ep.Kind, EndpointKindTarget)
		}
		targetEp = ep
	}

	targetBase := strings.TrimRight(strings.TrimSpace(req.APIBaseURL), "/")
	if targetBase == "" && targetEp != nil {
		targetBase = strings.TrimRight(strings.TrimSpace(targetEp.BaseURL), "/")
	}
	if targetBase == "" {
		targetBase = s.SelfBaseURL()
	}
	if !strings.HasPrefix(targetBase, "http://") && !strings.HasPrefix(targetBase, "https://") {
		return nil, fmt.Errorf("api_base_url %q must start with http:// or https://", targetBase)
	}

	effectiveAPIKey := strings.TrimSpace(req.APIKey)
	if effectiveAPIKey == "" && targetEp != nil {
		effectiveAPIKey = strings.TrimSpace(targetEp.APIKey)
	}
	effectiveModel := strings.TrimSpace(req.Model)
	if effectiveModel == "" && targetEp != nil {
		effectiveModel = strings.TrimSpace(targetEp.DefaultModel)
	}
	effectivePathMode := strings.TrimSpace(req.PathMode)
	if effectivePathMode == "" && targetEp != nil {
		effectivePathMode = targetEp.PathMode
	}
	effectivePathMode = NormalizePathMode(effectivePathMode)

	var targetExtraHeaders map[string]string
	if targetEp != nil && len(targetEp.Headers) > 0 {
		targetExtraHeaders = targetEp.Headers
	}

	useMock := false
	if req.UseMockServer != nil {
		useMock = *req.UseMockServer
	} else if targetEp != nil && !req.Passthrough {
		useMock = true
	}

	if useMock {
		if s.mockSrv == nil {
			return nil, errors.New("mock server replayer is not attached")
		}
		prevTape := s.mockSrv.Replayer().ActiveCassetteClone()
		prevMode := s.mockSrv.Replayer().MatchMode()
		defer func() {
			s.mockSrv.ResetFaultQueue()
			if prevTape != nil {
				_ = s.mockSrv.Replayer().LoadDirect(prevTape, prevMode)
			} else {
				s.mockSrv.Replayer().Reset(false)
			}
		}()
	}

	intervalMs := req.IntervalMs
	if intervalMs < 0 {
		intervalMs = 0
	}
	timeout := 30 * time.Second
	if req.TimeoutSeconds > 0 {
		timeout = time.Duration(req.TimeoutSeconds) * time.Second
	}
	client := &http.Client{Timeout: timeout}

	// When Mock coordination is enabled, traffic sent to the Target Endpoint is 100% clean (zero X-Mock-* headers),
	// mirroring real production client traffic through an LLM Gateway.
	useLocalMockHeaders := !useMock && !req.Passthrough && isSameHostBaseURL(targetBase, s.SelfBaseURL())

	startedAt := time.Now().UTC()
	run := &ReplayRun{
		ID:             fmt.Sprintf("run-%d", startedAt.UnixMilli()),
		Suite:          req.Suite,
		ScenarioIDs:    append([]string(nil), req.ScenarioIDs...),
		TargetBaseURL:  targetBase,
		UseMockServer:  useMock,
		ModelOverride:  effectiveModel,
		ProtocolFilter: strings.TrimSpace(req.Protocol),
		IntervalMs:     intervalMs,
		Status:         "running",
		Total:          len(scenarios),
		StartedAt:      startedAt.Format(time.RFC3339),
		Items:          make([]ReplayRunItem, 0, len(scenarios)),
	}
	if targetEp != nil {
		run.TargetEndpointID = targetEp.ID
		run.TargetEndpointName = targetEp.Name
	}
	if useMock {
		run.MockBaseURL = s.SelfBaseURL()
	}

	execOpts := singleReplayOpts{
		targetBase:          targetBase,
		apiKey:              effectiveAPIKey,
		modelOverride:       effectiveModel,
		pathMode:            effectivePathMode,
		extraHeaders:        targetExtraHeaders,
		useLocalMockHeaders: useLocalMockHeaders,
		cassettesDir:        s.importSrc.CassettesDir,
	}

	for idx, sc := range scenarios {
		if idx > 0 && intervalMs > 0 {
			timer := time.NewTimer(time.Duration(intervalMs) * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				run.Status = "failed"
				run.FinishedAt = time.Now().UTC().Format(time.RFC3339)
				run.DurationMs = float64(time.Since(startedAt).Microseconds()) / 1000.0
				_ = s.repo.SaveReplayRun(context.Background(), run)
				return run, ctx.Err()
			case <-timer.C:
			}
		}

		if useMock {
			if armErr := armLocalMockForScenario(s.mockSrv, sc); armErr != nil {
				run.Items = append(run.Items, ReplayRunItem{
					ScenarioID:       sc.ID,
					SeqNo:            sc.SeqNo,
					Name:             sc.Name,
					Provider:         sc.Provider,
					Protocol:         sc.Protocol,
					Method:           sc.Request.Method,
					Endpoint:         sc.Request.Path,
					ExpectedStatus:   sc.Response.Status,
					ExpectedFormat:   sc.WireFormat,
					ExpectedFrames:   sc.Response.FrameCount,
					Passed:           false,
					Error:            "arm mock server: " + armErr.Error(),
					AssertionSummary: "mock arm error",
				})
				run.Failed++
				continue
			}
		}

		item := executeSingleReplayScenario(ctx, client, sc, execOpts)
		run.Items = append(run.Items, item)
		if item.Passed {
			run.Passed++
		} else {
			run.Failed++
		}
	}

	run.Status = "completed"
	run.FinishedAt = time.Now().UTC().Format(time.RFC3339)
	run.DurationMs = float64(time.Since(startedAt).Microseconds()) / 1000.0

	if err := s.repo.SaveReplayRun(ctx, run); err != nil {
		return nil, fmt.Errorf("save replay run: %w", err)
	}
	return run, nil
}

func armLocalMockForScenario(localSrv *server.Server, sc *Scenario) error {
	needsQueuedFault := sc.SourceType == SourceSynthetic &&
		strings.TrimSpace(sc.Request.MockScenario) != "" &&
		!strings.Contains(string(sc.Request.BodyJSON), "[mock:")

	localSrv.ResetFaultQueue()
	if sc.SourceType == SourceSynthetic {
		localSrv.Replayer().Reset(false)
		if needsQueuedFault {
			localSrv.EnqueueFault(sc.Request.MockScenario, 1)
		}
		return nil
	}
	tape, err := BuildCassetteFromScenarios("arm/"+sc.ID, sc.Name, []*Scenario{sc})
	if err != nil {
		return err
	}
	return localSrv.Replayer().LoadDirect(tape, cassette.MatchModeTrack)
}

type singleReplayOpts struct {
	targetBase          string
	apiKey              string
	modelOverride       string
	pathMode            string
	extraHeaders        map[string]string
	useLocalMockHeaders bool
	cassettesDir        string
}

func executeSingleReplayScenario(
	ctx context.Context,
	client *http.Client,
	sc *Scenario,
	opts singleReplayOpts,
) ReplayRunItem {
	t0 := time.Now()
	method := sc.Request.Method
	if method == "" {
		method = http.MethodPost
	}
	reqPath := sc.Request.Path
	reqQuery := sc.Request.Query
	if reqPath == "" {
		reqPath, reqQuery = DefaultEndpointPath(sc.Protocol, sc.Model, sc.WireFormat == cassette.FormatSSE)
	}
	if opts.pathMode == PathModeStandardV1 {
		reqPath = RewriteStandardV1Path(reqPath)
	}

	var bodyBytes []byte
	if len(sc.Request.BodyJSON) > 0 {
		bodyBytes = cloneRawMessage(sc.Request.BodyJSON)
	} else if sc.Request.RawBody != "" {
		bodyBytes = []byte(sc.Request.RawBody)
	}

	// Apply optional Model override if requested.
	if opts.modelOverride != "" {
		if sc.Protocol == ProtoGemini {
			reqPath = rewriteGeminiModelInPath(reqPath, opts.modelOverride)
		} else if len(bodyBytes) > 0 && json.Valid(bodyBytes) {
			var bm map[string]any
			if json.Unmarshal(bodyBytes, &bm) == nil {
				bm["model"] = opts.modelOverride
				if enc, err := json.Marshal(bm); err == nil {
					bodyBytes = enc
				}
			}
		}
	}

	fullURL := joinBaseAndPath(opts.targetBase, reqPath, reqQuery)
	item := ReplayRunItem{
		ScenarioID:     sc.ID,
		SeqNo:          sc.SeqNo,
		Name:           sc.Name,
		Provider:       sc.Provider,
		Protocol:       sc.Protocol,
		Method:         method,
		Endpoint:       reqPath,
		ExpectedStatus: sc.Response.Status,
		ExpectedFormat: sc.WireFormat,
		ExpectedFrames: sc.Response.FrameCount,
	}

	var bodyReader io.Reader
	if len(bodyBytes) > 0 {
		bodyReader = bytes.NewReader(bodyBytes)
	}
	httpReq, err := http.NewRequestWithContext(ctx, method, fullURL, bodyReader)
	if err != nil {
		item.Error = err.Error()
		item.DurationMs = float64(time.Since(t0).Microseconds()) / 1000.0
		return item
	}
	for hk, hv := range sc.Request.Headers {
		httpReq.Header.Set(hk, hv)
	}
	for hk, hv := range opts.extraHeaders {
		httpReq.Header.Set(hk, hv)
	}
	if (method == http.MethodPost || method == http.MethodPut) && httpReq.Header.Get("Content-Type") == "" && len(bodyBytes) > 0 {
		httpReq.Header.Set("Content-Type", "application/json")
	}
	if opts.useLocalMockHeaders && sc.CassetteID != "" && sc.SourceType != SourceSynthetic && sc.Suite != "synthetic-sse-faults" {
		sendHeader := opts.cassettesDir == ""
		if !sendHeader {
			if _, p, err := cassette.ResolveCassettePath(opts.cassettesDir, sc.CassetteID); err == nil {
				if _, statErr := os.Stat(p); statErr == nil {
					sendHeader = true
				}
			}
		}
		if sendHeader {
			httpReq.Header.Set("X-Mock-Replay-Cassette", sc.CassetteID)
			if sc.CassetteCaseID != "" {
				httpReq.Header.Set("X-Mock-Replay-Case", sc.CassetteCaseID)
			}
		}
	}
	if opts.apiKey != "" {
		applyProtocolAuthHeader(httpReq, ToDirectiveProtocol(sc.Protocol), opts.apiKey)
	}

	resp, err := client.Do(httpReq)
	if err != nil {
		item.DurationMs = float64(time.Since(t0).Microseconds()) / 1000.0
		if sc.SSEFaultType == "sse_tcp_reset" || sc.Response.Status == 0 {
			item.ActualStatus = 0
			item.Passed = true
			item.ActualFormat = cassette.FormatSSE
			item.AssertionSummary = "expected abrupt TCP reset observed"
			return item
		}
		item.Error = err.Error()
		item.AssertionSummary = "transport error"
		return item
	}
	rawResp, readErr := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
	_ = resp.Body.Close()

	item.DurationMs = float64(time.Since(t0).Microseconds()) / 1000.0
	item.ActualStatus = resp.StatusCode

	// Abrupt TCP reset mid-stream (expected for sse_tcp_reset scenarios).
	if readErr != nil {
		if sc.SSEFaultType == "sse_tcp_reset" || sc.Response.Status == 0 {
			item.ActualStatus = 0
			item.Passed = true
			item.ActualFormat = cassette.FormatSSE
			item.AssertionSummary = "expected mid-stream TCP reset observed"
			return item
		}
		item.Error = fmt.Sprintf("read body: %v", readErr)
		item.AssertionSummary = "stream read error"
		return item
	}

	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	var frames []sse.Frame
	switch {
	case strings.Contains(ct, "text/event-stream"):
		item.ActualFormat = cassette.FormatSSE
		frames = cassette.ParseSSEStream(rawResp)
		item.ActualFrames = len(frames)
		txt, _, _, _ := summarizeSSEFrames(frames)
		if txt != "" {
			item.ResponsePreview = truncatePreview(txt, 140)
		} else {
			item.ResponsePreview = fmt.Sprintf("%d SSE frames (%d bytes)", len(frames), len(rawResp))
		}
	case strings.Contains(ct, "eventstream"):
		item.ActualFormat = cassette.FormatSSE
		item.ResponsePreview = fmt.Sprintf("Bedrock binary EventStream (%d bytes)", len(rawResp))
	case len(bytes.TrimSpace(rawResp)) == 0:
		item.ActualFormat = cassette.FormatEmpty
		item.ResponsePreview = "(empty body)"
	default:
		item.ActualFormat = cassette.FormatJSON
		txt, _, _ := summarizeJSONResponse(rawResp)
		if txt != "" {
			item.ResponsePreview = truncatePreview(txt, 140)
		} else {
			item.ResponsePreview = truncatePreview(string(bytes.TrimSpace(rawResp)), 140)
		}
	}

	// Evaluate declarative scenario assertions when configured; otherwise keep status + wire format check.
	if len(sc.Assertions) > 0 {
		passed, results, summary := EvaluateAssertions(sc, resp.StatusCode, item.ActualFormat, rawResp, frames)
		item.Passed = passed
		item.AssertionResults = results
		item.AssertionSummary = summary
		return item
	}

	expectedStatus := sc.Response.Status
	if expectedStatus == 0 {
		// Expected abrupt reset but got complete stream with [DONE] -> fail.
		if bytes.Contains(rawResp, []byte("[DONE]")) {
			item.Passed = false
			item.AssertionSummary = "expected TCP reset but stream finished with [DONE]"
			return item
		}
		item.Passed = true
		item.AssertionSummary = "stream terminated without [DONE] as expected"
		return item
	}

	statusOK := resp.StatusCode == expectedStatus
	formatOK := sc.WireFormat == "" || item.ActualFormat == sc.WireFormat
	if statusOK && formatOK {
		item.Passed = true
		item.AssertionSummary = fmt.Sprintf("HTTP %d %s matched baseline", resp.StatusCode, item.ActualFormat)
	} else {
		item.Passed = false
		item.AssertionSummary = fmt.Sprintf("got HTTP %d (%s), expected HTTP %d (%s)", resp.StatusCode, item.ActualFormat, expectedStatus, sc.WireFormat)
	}
	return item
}

func isSameHostBaseURL(a, b string) bool {
	ua, errA := url.Parse(strings.TrimSpace(a))
	ub, errB := url.Parse(strings.TrimSpace(b))
	if errA != nil || errB != nil {
		return false
	}
	return strings.EqualFold(ua.Host, ub.Host)
}
