package server

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gateway/mock-llm/internal/cassette"
	"gateway/mock-llm/internal/directive"
	"gateway/mock-llm/internal/fault"
	"gateway/mock-llm/internal/protocol"
	"gateway/mock-llm/internal/sse"
)

const recordProxyPrefix = "/__mock/record/proxy"

// RouteDescriptor documents an HTTP route exposed by the Replay or Record suite for contract testing.
type RouteDescriptor struct {
	Suite  string // "replay" or "record"
	Method string
	Path   string
}

// ReplayRouteCatalog returns the canonical HTTP routes belonging to the Replay suite (replay/openapi.yaml).
func ReplayRouteCatalog() []RouteDescriptor {
	return []RouteDescriptor{
		{Suite: "replay", Method: http.MethodPost, Path: "/v1/chat/completions"},
		{Suite: "replay", Method: http.MethodPost, Path: "/v1/responses"},
		{Suite: "replay", Method: http.MethodPost, Path: "/v1/messages"},
		{Suite: "replay", Method: http.MethodPost, Path: "/v1/completions"},
		{Suite: "replay", Method: http.MethodPost, Path: "/v1/messages/count_tokens"},
		{Suite: "replay", Method: http.MethodPost, Path: "/v1beta/models/{model}:generateContent"},
		{Suite: "replay", Method: http.MethodPost, Path: "/v1beta/models/{model}:streamGenerateContent"},
		{Suite: "replay", Method: http.MethodPost, Path: "/model/{model}/invoke-with-response-stream"},
		{Suite: "replay", Method: http.MethodGet, Path: "/healthz"},
		{Suite: "replay", Method: http.MethodGet, Path: "/v1/models"},
		{Suite: "replay", Method: http.MethodGet, Path: "/v1/models/{model}"},
		{Suite: "replay", Method: http.MethodGet, Path: "/replay/openapi.yaml"},
		{Suite: "replay", Method: http.MethodGet, Path: "/__mock/requests"},
		{Suite: "replay", Method: http.MethodDelete, Path: "/__mock/requests"},
		{Suite: "replay", Method: http.MethodPost, Path: "/__mock/scenarios"},
		{Suite: "replay", Method: http.MethodGet, Path: "/__mock/replay/cassettes"},
		{Suite: "replay", Method: http.MethodPost, Path: "/__mock/replay/load"},
		{Suite: "replay", Method: http.MethodPost, Path: "/__mock/replay/reset"},
	}
}

// RecordRouteCatalog returns the canonical HTTP routes belonging to the Record suite (record/openapi.yaml).
func RecordRouteCatalog() []RouteDescriptor {
	return []RouteDescriptor{
		{Suite: "record", Method: http.MethodGet, Path: "/record/openapi.yaml"},
		{Suite: "record", Method: http.MethodGet, Path: "/__mock/record/status"},
		{Suite: "record", Method: http.MethodPut, Path: "/__mock/record/config"},
		{Suite: "record", Method: http.MethodPost, Path: "/__mock/record/start"},
		{Suite: "record", Method: http.MethodPost, Path: "/__mock/record/stop"},
		{Suite: "record", Method: http.MethodPost, Path: "/__mock/record/proxy/v1/chat/completions"},
		{Suite: "record", Method: http.MethodPost, Path: "/__mock/record/proxy/v1/responses"},
		{Suite: "record", Method: http.MethodPost, Path: "/__mock/record/proxy/v1/messages"},
		{Suite: "record", Method: http.MethodPost, Path: "/__mock/record/proxy/v1beta/models/{model}:generateContent"},
		{Suite: "record", Method: http.MethodPost, Path: "/__mock/record/proxy/v1beta/models/{model}:streamGenerateContent"},
	}
}

// Options configures optional recording and cassette storage locations for Server.
type Options struct {
	CassettesDir       string
	UpstreamConfigPath string
	InitialCassette    string
	InitialMatchMode   string
}

// Server implements an HTTP handler emulating OpenAI Chat, OpenAI Responses,
// Anthropic Messages, AWS Bedrock, GCP Vertex, Azure OpenAI, and Google Gemini APIs,
// with separated Record and Replay suites.
type Server struct {
	store             *store
	recorder          *cassette.Recorder
	replayer          *cassette.Replayer
	logger            *log.Logger
	quiet             bool
	replayOpenAPISpec []byte
	recordOpenAPISpec []byte
	studioHandler     http.Handler
	staticUIHandler   http.Handler
}

// SetStudioHandler attaches the headless Studio REST API handler (/api/v1/* and /studio/openapi.json).
func (s *Server) SetStudioHandler(h http.Handler) {
	s.studioHandler = h
}

// SetStaticUIHandler attaches the Web Console SPA static handler served on browser UI routes.
func (s *Server) SetStaticUIHandler(h http.Handler) {
	s.staticUIHandler = h
}

// SetOpenAPISpec attaches the embedded replay/openapi.yaml bytes (served at /replay/openapi.yaml and /openapi.yaml).
func (s *Server) SetOpenAPISpec(specBytes []byte) {
	s.replayOpenAPISpec = append([]byte(nil), specBytes...)
}

// SetRecordOpenAPISpec attaches the embedded record/openapi.yaml bytes (served at /record/openapi.yaml).
func (s *Server) SetRecordOpenAPISpec(specBytes []byte) {
	s.recordOpenAPISpec = append([]byte(nil), specBytes...)
}

// Recorder exposes the underlying cassette Recorder for administrative / test wiring.
func (s *Server) Recorder() *cassette.Recorder {
	return s.recorder
}

// Replayer exposes the underlying cassette Replayer for administrative / test wiring.
func (s *Server) Replayer() *cassette.Replayer {
	return s.replayer
}

// ResetFaultQueue clears any pending queued fault scenarios without erasing captured request history.
func (s *Server) ResetFaultQueue() {
	if s.store != nil {
		s.store.clearQueue()
	}
}

// EnqueueFault schedules a synthetic scenario name for the next times incoming requests.
func (s *Server) EnqueueFault(scenario string, times int) {
	if s.store == nil || strings.TrimSpace(scenario) == "" {
		return
	}
	if times <= 0 {
		times = 1
	}
	s.store.enqueue(QueuedFault{
		Scenario:  strings.TrimSpace(scenario),
		Remaining: times,
	})
}

// New constructs a Server with default replay/cassettes and record/upstream.local.json paths.
func New(maxHistory int, quiet bool, logger *log.Logger) *Server {
	return NewWithOptions(maxHistory, quiet, logger, Options{})
}

// NewWithOptions constructs a Server with custom cassette storage and upstream configuration paths.
func NewWithOptions(maxHistory int, quiet bool, logger *log.Logger, opts Options) *Server {
	if logger == nil {
		logger = log.Default()
	}
	cassettesDir := opts.CassettesDir
	if cassettesDir == "" {
		cassettesDir = filepath.Join("replay", "cassettes")
	}
	upCfgPath := opts.UpstreamConfigPath
	if upCfgPath == "" {
		upCfgPath = filepath.Join("record", "upstream.local.json")
	}
	upCfg := cassette.LoadUpstreamConfig(upCfgPath)
	rep := cassette.NewReplayer(cassettesDir)
	if opts.InitialCassette != "" {
		_, _ = rep.Load(cassette.LoadReplayRequest{
			Cassette:  opts.InitialCassette,
			MatchMode: opts.InitialMatchMode,
		})
	}
	return &Server{
		store:    newStore(maxHistory),
		recorder: cassette.NewRecorder(cassettesDir, upCfg),
		replayer: rep,
		logger:   logger,
		quiet:    quiet,
	}
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// CORS preflight support for Studio / Browser harnesses.
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, x-api-key, api-key, anthropic-version, anthropic-beta, x-goog-api-key, X-Mock-Scenario, X-Mock-Fault, X-Mock-Replay-Cassette, X-Mock-Replay-Case, X-Mock-Replay-Seq, X-Mock-Record-Cassette, X-Mock-Record-Case-Id, X-Mock-Record-Profile, X-Mock-Record-Overwrite, X-Mock-Record-Description, X-Mock-Record-Skip-Auth")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	switch {
	case r.URL.Path == "/healthz" && r.Method == http.MethodGet:
		s.handleHealthz(w)
		return
	case r.URL.Path == "/__mock/requests" && r.Method == http.MethodGet:
		s.handleListRequests(w, r)
		return
	case r.URL.Path == "/__mock/requests" && r.Method == http.MethodDelete:
		s.handleClearRequests(w)
		return
	case r.URL.Path == "/__mock/scenarios" && r.Method == http.MethodPost:
		s.handleQueueScenario(w, r)
		return
	case (r.URL.Path == "/openapi.yaml" || r.URL.Path == "/replay/openapi.yaml") && r.Method == http.MethodGet:
		s.handleReplayOpenAPI(w)
		return
	case r.URL.Path == "/record/openapi.yaml" && r.Method == http.MethodGet:
		s.handleRecordOpenAPI(w)
		return
	case r.URL.Path == "/__mock/replay/cassettes" && r.Method == http.MethodGet:
		s.handleReplayCassettesStatus(w)
		return
	case r.URL.Path == "/__mock/replay/load" && r.Method == http.MethodPost:
		s.handleReplayLoad(w, r)
		return
	case r.URL.Path == "/__mock/replay/reset" && r.Method == http.MethodPost:
		s.handleReplayReset(w, r)
		return
	case r.URL.Path == "/__mock/record/status" && r.Method == http.MethodGet:
		s.handleRecordStatus(w)
		return
	case r.URL.Path == "/__mock/record/config" && r.Method == http.MethodPut:
		s.handleRecordConfig(w, r)
		return
	case r.URL.Path == "/__mock/record/start" && r.Method == http.MethodPost:
		s.handleRecordStart(w, r)
		return
	case r.URL.Path == "/__mock/record/stop" && r.Method == http.MethodPost:
		s.handleRecordStop(w)
		return
	}

	isLLMAPIPath := r.URL.Path == "/api/v1/responses" || r.URL.Path == "/api/v1/chat/completions" || r.URL.Path == "/api/v1/messages"
	if s.studioHandler != nil && !isLLMAPIPath && r.Header.Get("X-Mock-Replay-Cassette") == "" && (strings.HasPrefix(r.URL.Path, "/api/v1/") || r.URL.Path == "/studio/openapi.json") {
		s.studioHandler.ServeHTTP(w, r)
		return
	}

	if s.staticUIHandler != nil && (r.Method == http.MethodGet || r.Method == http.MethodHead) && isStaticUIPath(r.URL.Path) {
		s.staticUIHandler.ServeHTTP(w, r)
		return
	}

	if strings.HasPrefix(r.URL.Path, recordProxyPrefix+"/") {
		forwardPath := strings.TrimPrefix(r.URL.Path, recordProxyPrefix)
		s.handleRecordProxyRequest(w, r, forwardPath)
		return
	}

	if r.Method != http.MethodPost {
		explicitReplay := r.Header.Get("X-Mock-Replay-Cassette")
		explicitCase := r.Header.Get("X-Mock-Replay-Case")
		if explicitReplay != "" || s.replayer.CanMatchNonPost(r.Method, r.URL.Path, explicitCase) {
			if s.handleNonPostReplay(w, r, explicitReplay, explicitCase) {
				return
			}
		}
		if r.URL.Path == "/v1/models" && r.Method == http.MethodGet {
			s.handleModelsList(w)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/v1/models/") && r.Method == http.MethodGet {
			s.handleModelGet(w, r)
			return
		}
		writeJSONBytes(w, http.StatusMethodNotAllowed, []byte(`{"error":{"message":"Only POST is supported on LLM endpoints","type":"invalid_request_error"}}`))
		return
	}

	s.handleLLMRequest(w, r)
}

func (s *Server) handleRecordProxyRequest(w http.ResponseWriter, r *http.Request, forwardPath string) {
	t0 := time.Now()
	rawBytes, err := io.ReadAll(io.LimitReader(r.Body, 8*1024*1024))
	_ = r.Body.Close()
	if err != nil {
		writeJSONBytes(w, http.StatusBadRequest, []byte(`{"error":{"message":"failed to read request body","type":"invalid_request_error"}}`))
		return
	}

	clonedReq := r.Clone(r.Context())
	clonedReq.URL.Path = forwardPath
	// Forward even malformed JSON or non-JSON bodies transparently to upstream so authentic 4xx
	// protocol negative responses are captured verbatim (directive.Parse still populates Protocol).
	d, _ := directive.Parse(clonedReq, rawBytes, "")

	cassetteID := r.Header.Get("X-Mock-Record-Cassette")
	profile := r.Header.Get("X-Mock-Record-Profile")
	overwrite := r.Header.Get("X-Mock-Record-Overwrite") == "true"
	desc := r.Header.Get("X-Mock-Record-Description")

	status, note, recErr := s.recorder.ProxyAndRecord(w, r, forwardPath, rawBytes, d, cassetteID, profile, overwrite, desc)
	if recErr != nil && status >= 400 && note != "record_upstream_stream_error" && note != "record_persist_error" {
		body := protocol.BuildErrorJSON(d.Protocol, status, "record_error", recErr.Error())
		writeJSONBytes(w, status, body)
	}
	s.record(r, d, "", status, note, nil, t0)
}

func (s *Server) handleLLMRequest(w http.ResponseWriter, r *http.Request) {
	t0 := time.Now()
	rawBytes, err := io.ReadAll(io.LimitReader(r.Body, 8*1024*1024))
	_ = r.Body.Close()
	if err != nil {
		writeJSONBytes(w, http.StatusBadRequest, []byte(`{"error":{"message":"failed to read request body","type":"invalid_request_error"}}`))
		return
	}

	queued := s.store.popScenario()
	d, parseErr := directive.Parse(r, rawBytes, queued)
	explicitReplay := r.Header.Get("X-Mock-Replay-Cassette")
	explicitCase := r.Header.Get("X-Mock-Replay-Case")
	explicitSeq, _ := strconv.Atoi(r.Header.Get("X-Mock-Replay-Seq"))

	if parseErr != nil {
		// Allow recorded malformed-JSON error interactions (e.g. S7-05a) to replay verbatim.
		if explicitReplay != "" || s.replayer.IsActive() {
			if it, _, repErr := s.replayer.Match(cassette.MatchQuery{
				Method:             r.Method,
				Path:               r.URL.Path,
				Query:              r.URL.RawQuery,
				Headers:            r.Header,
				RawBody:            rawBytes,
				Directive:          d,
				ExplicitCassetteID: explicitReplay,
				ExplicitCaseID:     explicitCase,
				ExplicitSeq:        explicitSeq,
			}); repErr == nil && it != nil {
				casID := strings.TrimSpace(explicitReplay)
				if casID == "" {
					casID = s.replayer.ActiveID()
				}
				status, note, trace := s.serveReplayedInteraction(w, r, d, casID, it)
				s.record(r, d, string(rawBytes), status, note, trace, t0)
				return
			}
		}
		body := protocol.BuildErrorJSON(d.Protocol, http.StatusBadRequest, "invalid_request_error", "Malformed JSON request body: "+parseErr.Error())
		writeJSONBytes(w, http.StatusBadRequest, body)
		s.record(r, d, string(rawBytes), http.StatusBadRequest, "malformed_json_body", nil, t0)
		return
	}

	// 1. Live recording interception (either session-active recording or header-triggered recording).
	if explicitRec := r.Header.Get("X-Mock-Record-Cassette"); explicitRec != "" || s.recorder.IsActive() {
		profile := r.Header.Get("X-Mock-Record-Profile")
		overwrite := r.Header.Get("X-Mock-Record-Overwrite") == "true"
		desc := r.Header.Get("X-Mock-Record-Description")
		status, note, recErr := s.recorder.ProxyAndRecord(w, r, r.URL.Path, rawBytes, d, explicitRec, profile, overwrite, desc)
		if recErr != nil && status >= 400 && note != "record_upstream_stream_error" && note != "record_persist_error" {
			body := protocol.BuildErrorJSON(d.Protocol, status, "record_error", recErr.Error())
			writeJSONBytes(w, status, body)
		}
		s.record(r, d, "", status, note, nil, t0)
		return
	}

	// 2. Pre-stream validation & HTTP error faults (allows injecting e.g. prompt_too_long on top of replay).
	if res, handled := fault.EvaluatePreStream(r, d); handled {
		writeFaultResponse(w, res)
		s.record(r, d, "", res.Status, res.Note, nil, t0)
		return
	}

	// 3. Recorded cassette replay (loaded cassette/suite via /__mock/replay/load or stateless X-Mock-Replay-Cassette header).
	if it, _, repErr := s.replayer.Match(cassette.MatchQuery{
		Method:             r.Method,
		Path:               r.URL.Path,
		Query:              r.URL.RawQuery,
		Headers:            r.Header,
		RawBody:            rawBytes,
		Directive:          d,
		ExplicitCassetteID: explicitReplay,
		ExplicitCaseID:     explicitCase,
		ExplicitSeq:        explicitSeq,
	}); repErr != nil {
		body := protocol.BuildErrorJSON(d.Protocol, http.StatusNotFound, "replay_error", repErr.Error())
		writeJSONBytes(w, http.StatusNotFound, body)
		s.record(r, d, "", http.StatusNotFound, "replay_error:"+repErr.Error(), nil, t0)
		return
	} else if it != nil {
		casID := strings.TrimSpace(explicitReplay)
		if casID == "" {
			casID = s.replayer.ActiveID()
		}
		status, note, trace := s.serveReplayedInteraction(w, r, d, casID, it)
		s.record(r, d, "", status, note, trace, t0)
		return
	}

	// 4. Stateless synthetic mock execution (auxiliary endpoints, streaming, or synchronous).
	if r.URL.Path == "/v1/messages/count_tokens" {
		tokens := len(strings.Fields(d.PromptText))
		if tokens < 1 {
			tokens = 1
		}
		payload := mustJSON(map[string]any{"input_tokens": tokens})
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Mock-Protocol", string(d.Protocol))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
		s.record(r, d, "", http.StatusOK, "count_tokens", nil, t0)
		return
	}
	if d.Stream {
		status, note, trace := streamResponse(w, r, d)
		s.record(r, d, "", status, note, trace, t0)
		return
	}

	status, ct, payload := protocol.BuildSyncPayload(d)
	w.Header().Set("Content-Type", ct)
	w.Header().Set("X-Mock-Protocol", string(d.Protocol))
	w.Header().Set("X-Mock-Scenario", d.PrimaryScenario())
	w.WriteHeader(status)
	_, _ = w.Write(payload)
	s.record(r, d, "", status, d.PrimaryScenario(), nil, t0)
}

func (s *Server) handleNonPostReplay(w http.ResponseWriter, r *http.Request, explicitReplay, explicitCase string) bool {
	t0 := time.Now()
	explicitSeq, _ := strconv.Atoi(r.Header.Get("X-Mock-Replay-Seq"))
	proto, _, _, _ := directive.DetectProtocol(r.URL.Path, r.URL.RawQuery)
	d := &directive.Directive{
		Protocol: proto,
		Params:   make(map[string]string),
	}
	it, _, repErr := s.replayer.Match(cassette.MatchQuery{
		Method:             r.Method,
		Path:               r.URL.Path,
		Query:              r.URL.RawQuery,
		Headers:            r.Header,
		Directive:          d,
		ExplicitCassetteID: explicitReplay,
		ExplicitCaseID:     explicitCase,
		ExplicitSeq:        explicitSeq,
	})
	if repErr != nil {
		if explicitReplay != "" || explicitCase != "" {
			body := protocol.BuildErrorJSON(proto, http.StatusNotFound, "replay_error", repErr.Error())
			writeJSONBytes(w, http.StatusNotFound, body)
			s.record(r, d, "", http.StatusNotFound, "replay_error:"+repErr.Error(), nil, t0)
			return true
		}
		return false
	}
	if it == nil {
		return false
	}
	casID := strings.TrimSpace(explicitReplay)
	if casID == "" {
		casID = s.replayer.ActiveID()
	}
	d.Protocol = it.Protocol
	status, note, trace := s.serveReplayedInteraction(w, r, d, casID, it)
	s.record(r, d, "", status, note, trace, t0)
	return true
}

func (s *Server) serveReplayedInteraction(w http.ResponseWriter, r *http.Request, d *directive.Directive, cassetteID string, it *cassette.Interaction) (int, string, *sse.StreamTrace) {
	if d == nil {
		d = &directive.Directive{Protocol: it.Protocol, Params: make(map[string]string)}
	}
	extraHeaders := make(map[string]string, len(it.Response.Headers)+4)
	for hk, hv := range it.Response.Headers {
		extraHeaders[hk] = hv
	}
	if cassetteID != "" {
		extraHeaders["X-Mock-Replay-Cassette"] = cassetteID
	}
	if it.CaseID != "" {
		extraHeaders["X-Mock-Replayed-Case"] = it.CaseID
	}
	extraHeaders["X-Mock-Replayed-Track"] = it.Track
	extraHeaders["X-Mock-Replayed-Seq"] = strconv.Itoa(it.Seq)
	note := "replayed:" + it.Track + "#" + strconv.Itoa(it.Seq)
	if it.CaseID != "" {
		note = "replayed:" + it.CaseID
	}

	if it.WireFormat == cassette.FormatSSE && it.Response.Status == http.StatusOK {
		if it.Response.EOL != "" && !d.Has("sse_crlf") && !d.Has("sse_mixed_eol") && strings.TrimSpace(d.Params["eol"]) == "" {
			if d.Params == nil {
				d.Params = make(map[string]string)
			}
			d.Params["eol"] = strings.ToLower(strings.TrimSpace(it.Response.EOL))
		}
		return streamCustomFrames(w, r, d, it.Response.SSEFrames, extraHeaders, note)
	}

	for hk, hv := range extraHeaders {
		w.Header().Set(hk, hv)
	}
	w.Header().Set("X-Mock-Protocol", string(it.Protocol))
	if it.WireFormat == cassette.FormatEmpty {
		if it.Response.ContentType != "" {
			w.Header().Set("Content-Type", it.Response.ContentType)
		}
		w.WriteHeader(it.Response.Status)
		return it.Response.Status, note, nil
	}
	ct := it.Response.ContentType
	if ct == "" {
		ct = "application/json; charset=utf-8"
	}
	w.Header().Set("Content-Type", ct)
	w.WriteHeader(it.Response.Status)
	_, _ = w.Write(it.Response.JSONBody)
	return it.Response.Status, note, nil
}

func (s *Server) record(r *http.Request, d *directive.Directive, rawFallback string, status int, note string, trace *sse.StreamTrace, t0 time.Time) {
	durMs := float64(time.Since(t0).Microseconds()) / 1000.0
	hdrCopy := make(map[string][]string, len(r.Header))
	for k, vals := range r.Header {
		cp := make([]string, len(vals))
		copy(cp, vals)
		hdrCopy[k] = cp
	}

	seq := s.store.appendRecord(CapturedRequest{
		Timestamp:    time.Now().UTC().Format(time.RFC3339Nano),
		Method:       r.Method,
		Path:         r.URL.Path,
		Query:        r.URL.RawQuery,
		Headers:      hdrCopy,
		Protocol:     d.Protocol,
		Model:        d.Model,
		Stream:       d.Stream,
		Scenarios:    append([]string(nil), d.Scenarios...),
		Body:         d.RawBody,
		RawBody:      rawFallback,
		ResultStatus: status,
		ResultNote:   note,
		StreamTrace:  trace,
		DurationMs:   durMs,
	})

	if !s.quiet {
		extra := ""
		if trace != nil {
			extra = " " + sse.FormatSummary(trace)
		}
		s.logger.Printf(
			"[mock-llm] seq=#%d proto=%s path=%s model=%s stream=%v scenario=%s status=%d note=%s%s dur=%.2fms",
			seq, d.Protocol, r.URL.Path, d.Model, d.Stream, d.PrimaryScenario(), status, note, extra, durMs,
		)
	}
}

func writeFaultResponse(w http.ResponseWriter, res *fault.Response) {
	if res.Aborted {
		return
	}
	for k, v := range res.Headers {
		w.Header().Set(k, v)
	}
	if res.ContentType != "" {
		w.Header().Set("Content-Type", res.ContentType)
	}
	w.WriteHeader(res.Status)
	_, _ = w.Write(res.Body)
}

func writeJSONBytes(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func mustJSON(v any) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
}

func isStaticUIPath(p string) bool {
	if p == "/" || p == "/index.html" || strings.HasPrefix(p, "/assets/") || p == "/favicon.ico" || p == "/favicon.svg" {
		return true
	}
	// Never hijack LLM, mock, or API paths so negative GET 405 tests remain authentic.
	for _, prefix := range []string{"/v1/", "/v1beta/", "/model/", "/openai/", "/compatible-mode/", "/apps/", "/__mock/", "/api/", "/replay/", "/record/"} {
		if strings.HasPrefix(p, prefix) {
			return false
		}
	}
	if p == "/healthz" || p == "/openapi.yaml" || p == "/studio/openapi.json" {
		return false
	}
	return true
}
