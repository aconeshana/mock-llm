package cassette

import (
	"bytes"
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

	"gateway/mock-llm/internal/directive"
)

// StartRecordRequest begins an active session-scoped recording into replay/cassettes/<cassette>.json.
type StartRecordRequest struct {
	Cassette        string `json:"cassette"`
	Profile         string `json:"profile,omitempty"`
	Description     string `json:"description,omitempty"`
	RepeatTrackTail *bool  `json:"repeat_track_tail,omitempty"`
	Overwrite       bool   `json:"overwrite,omitempty"`
}

// RecordStatus reports live recording state and redacted upstream configuration.
type RecordStatus struct {
	Active            bool           `json:"active"`
	ActiveCassette    string         `json:"active_cassette,omitempty"`
	ActiveProfile     string         `json:"active_profile,omitempty"`
	RecordedCount     int            `json:"recorded_count"`
	TrackCounts       map[string]int `json:"track_counts,omitempty"`
	CassettesDir      string         `json:"cassettes_dir"`
	UpstreamConfig    UpstreamConfig `json:"upstream_config"`
	LastSavedCassette string         `json:"last_saved_cassette,omitempty"`
}

// Recorder proxies live LLM requests to a configured upstream, streams responses back transparently,
// and writes validated, replay-ready Cassette JSON files.
type Recorder struct {
	mu           sync.Mutex
	cassettesDir string
	upstream     UpstreamConfig
	httpClient   *http.Client

	active      bool
	activeTape  *Cassette
	activeProf  string
	lastSavedID string
	onSaved     func(cassetteID, upstreamProfile string, it Interaction)
}

// SetOnInteractionSaved registers an optional callback invoked after each recorded interaction
// is durably persisted to disk, allowing Studio repositories to sync live traffic immediately.
func (rec *Recorder) SetOnInteractionSaved(fn func(cassetteID, upstreamProfile string, it Interaction)) {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	rec.onSaved = fn
}

// NewRecorder constructs a Recorder writing cassettes into cassettesDir.
func NewRecorder(cassettesDir string, cfg UpstreamConfig) *Recorder {
	return &Recorder{
		cassettesDir: cassettesDir,
		upstream:     cfg,
		httpClient: &http.Client{
			Timeout: 180 * time.Second,
		},
	}
}

// SetUpstreamConfig replaces the active upstream profile configuration.
func (rec *Recorder) SetUpstreamConfig(cfg UpstreamConfig) {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if cfg.Profiles == nil {
		cfg.Profiles = make(map[string]UpstreamProfile)
	}
	rec.upstream = cfg
}

// Status returns a credential-scrubbed snapshot of the Recorder.
func (rec *Recorder) Status() RecordStatus {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	st := RecordStatus{
		Active:            rec.active,
		CassettesDir:      rec.cassettesDir,
		UpstreamConfig:    rec.upstream.Redacted(),
		LastSavedCassette: rec.lastSavedID,
	}
	if rec.active && rec.activeTape != nil {
		st.ActiveCassette = rec.activeTape.ID
		st.ActiveProfile = rec.activeProf
		st.RecordedCount = len(rec.activeTape.Interactions)
		st.TrackCounts = countTracks(rec.activeTape.Interactions)
	}
	return st
}

// IsActive reports whether session-wide recording mode is currently enabled.
func (rec *Recorder) IsActive() bool {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	return rec.active
}

// Start opens a recording session targeting cassettesDir/<cassette>.json.
func (rec *Recorder) Start(req StartRecordRequest) (RecordStatus, error) {
	rec.mu.Lock()
	defer rec.mu.Unlock()

	cleanID, targetPath, err := ResolveCassettePath(rec.cassettesDir, req.Cassette)
	if err != nil {
		return RecordStatus{}, err
	}
	profName := strings.TrimSpace(req.Profile)
	if profName == "" {
		profName = rec.upstream.DefaultProfile
	}
	if _, ok := rec.upstream.Profiles[profName]; !ok {
		return RecordStatus{}, fmt.Errorf("unknown upstream profile %q (configure record/upstream.local.json or PUT /__mock/record/config)", profName)
	}

	repeatTail := true
	if req.RepeatTrackTail != nil {
		repeatTail = *req.RepeatTrackTail
	}

	var existing []Interaction
	if !req.Overwrite {
		if raw, err := os.ReadFile(targetPath); err == nil {
			var prev Cassette
			if json.Unmarshal(raw, &prev) == nil {
				existing = prev.Interactions
			}
		}
	}

	rec.active = true
	rec.activeProf = profName
	rec.activeTape = &Cassette{
		SchemaVersion:   SchemaVersion,
		ID:              cleanID,
		Description:     strings.TrimSpace(req.Description),
		RecordedAt:      time.Now().UTC().Format(time.RFC3339),
		UpstreamProfile: profName,
		RepeatTrackTail: repeatTail,
		Interactions:    existing,
	}
	return rec.statusLocked(), nil
}

// Stop finalizes the active recording session, validates replayability, and persists the cassette JSON.
func (rec *Recorder) Stop() (string, *Cassette, error) {
	rec.mu.Lock()
	if !rec.active || rec.activeTape == nil {
		rec.mu.Unlock()
		return "", nil, errors.New("no active recording session")
	}
	tape := cloneCassette(rec.activeTape)
	rec.active = false
	rec.activeTape = nil
	rec.activeProf = ""
	rec.mu.Unlock()

	if len(tape.Interactions) == 0 {
		return "", tape, errors.New("recording stopped with zero interactions; nothing written")
	}
	path, err := rec.saveCassette(tape)
	if err != nil {
		return "", nil, err
	}
	rec.mu.Lock()
	rec.lastSavedID = tape.ID
	rec.mu.Unlock()
	return path, tape, nil
}

// ProxyAndRecord forwards one incoming LLM HTTP request to the upstream LLM, streams the response
// back to w, and records the sanitized interaction either into the explicit cassetteID (when non-empty)
// or into the active session cassette.
func (rec *Recorder) ProxyAndRecord(
	w http.ResponseWriter,
	r *http.Request,
	forwardPath string,
	rawBody []byte,
	d *directive.Directive,
	explicitCassetteID string,
	explicitProfile string,
	overwrite bool,
	description string,
) (status int, note string, err error) {
	t0 := time.Now()

	profName, prof, targetID, err := rec.resolveTarget(explicitCassetteID, explicitProfile)
	if err != nil {
		return http.StatusBadRequest, "record_config_error", err
	}

	outBody := rawBody
	if prof.DefaultModel != "" && (prof.ForceModel || r.Header.Get("X-Mock-Record-Rewrite-Model") == "true") {
		outBody = rewriteModelField(outBody, prof.DefaultModel)
	}
	if len(prof.DefaultFields) > 0 {
		outBody = applyDefaultBodyFields(outBody, prof.DefaultFields)
	}

	upstreamURL := joinUpstreamURL(prof.BaseURL, forwardPath, r.URL.RawQuery)
	var upBody io.Reader
	if len(outBody) > 0 {
		upBody = bytes.NewReader(outBody)
	}
	upReq, err := http.NewRequestWithContext(r.Context(), r.Method, upstreamURL, upBody)
	if err != nil {
		return http.StatusInternalServerError, "record_upstream_req_error", err
	}
	if ctIn := strings.TrimSpace(r.Header.Get("Content-Type")); ctIn != "" {
		upReq.Header.Set("Content-Type", ctIn)
	} else if len(outBody) > 0 {
		upReq.Header.Set("Content-Type", "application/json")
	}
	if accept := r.Header.Get("Accept"); accept != "" {
		upReq.Header.Set("Accept", accept)
	}
	applyUpstreamAuth(upReq, d.Protocol, prof, r.Header)

	upResp, err := rec.httpClient.Do(upReq)
	if err != nil {
		return http.StatusBadGateway, "record_upstream_unreachable", fmt.Errorf("upstream %s failed: %w", upstreamURL, err)
	}
	defer upResp.Body.Close()

	ct := upResp.Header.Get("Content-Type")
	isSSE := strings.Contains(strings.ToLower(ct), "text/event-stream")
	safeHeaders := extractSafeResponseHeaders(upResp.Header)
	caseID := strings.TrimSpace(r.Header.Get("X-Mock-Record-Case-Id"))

	for hk, hv := range safeHeaders {
		w.Header().Set(hk, hv)
	}
	if ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("X-Mock-Recorded-Cassette", targetID)
	w.Header().Set("X-Mock-Recorded-Profile", profName)
	w.Header().Set("X-Mock-Protocol", string(d.Protocol))
	if caseID != "" {
		w.Header().Set("X-Mock-Recorded-Case", caseID)
	}
	w.WriteHeader(upResp.StatusCode)

	flusher, _ := w.(http.Flusher)
	var captured bytes.Buffer
	buf := make([]byte, 4096)
	for {
		n, readErr := upResp.Body.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			captured.Write(chunk)
			_, _ = w.Write(chunk)
			if isSSE && flusher != nil {
				flusher.Flush()
			}
		}
		if readErr != nil {
			if readErr == io.EOF {
				break
			}
			return upResp.StatusCode, "record_upstream_stream_error", readErr
		}
	}

	durMs := float64(time.Since(t0).Microseconds()) / 1000.0
	interaction := Interaction{
		CaseID:             caseID,
		Description:        strings.TrimSpace(description),
		Track:              ClassifyTrack(d),
		Protocol:           d.Protocol,
		Request:            BuildRecordedRequestWithPayload(r.Method, forwardPath, r.URL.RawQuery, r.Header, outBody, d),
		RecordedDurationMs: durMs,
		Response: RecordedResponse{
			Status:      upResp.StatusCode,
			ContentType: ct,
			Headers:     safeHeaders,
		},
	}
	rawResp := captured.Bytes()
	if isSSE {
		interaction.WireFormat = FormatSSE
		interaction.Response.SSEFrames = ParseSSEStream(rawResp)
	} else {
		trimmed := bytes.TrimSpace(rawResp)
		if len(trimmed) == 0 {
			interaction.WireFormat = FormatEmpty
		} else {
			interaction.WireFormat = FormatJSON
			if json.Valid(trimmed) {
				interaction.Response.JSONBody = append(json.RawMessage(nil), trimmed...)
			} else {
				wrapped, _ := json.Marshal(map[string]string{"raw_text": string(rawResp)})
				interaction.Response.JSONBody = wrapped
			}
		}
	}

	if upResp.StatusCode >= 500 && r.Header.Get("X-Mock-Record-Include-5xx") != "true" {
		// Pass transient upstream 5xx through to the client (so its retry loop triggers naturally),
		// without polluting the persisted replay cassette with transient upstream blips.
		return upResp.StatusCode, "transient_upstream_5xx_skipped", nil
	}
	if err := rec.commitInteraction(targetID, profName, description, overwrite, explicitCassetteID != "", interaction); err != nil {
		return upResp.StatusCode, "record_persist_error", err
	}
	return upResp.StatusCode, "recorded:" + targetID + ":" + interaction.Track, nil
}

func (rec *Recorder) resolveTarget(explicitCassette, explicitProfile string) (string, UpstreamProfile, string, error) {
	rec.mu.Lock()
	defer rec.mu.Unlock()

	cassetteID := strings.TrimSpace(explicitCassette)
	profName := strings.TrimSpace(explicitProfile)

	if cassetteID == "" {
		if !rec.active || rec.activeTape == nil {
			return "", UpstreamProfile{}, "", errors.New("no active recording session and X-Mock-Record-Cassette not set")
		}
		cassetteID = rec.activeTape.ID
		if profName == "" {
			profName = rec.activeProf
		}
	}
	cleanID, _, err := ResolveCassettePath(rec.cassettesDir, cassetteID)
	if err != nil {
		return "", UpstreamProfile{}, "", err
	}
	if profName == "" {
		profName = rec.upstream.DefaultProfile
	}
	prof, ok := rec.upstream.Profiles[profName]
	if !ok {
		return "", UpstreamProfile{}, "", fmt.Errorf("upstream profile %q is not configured", profName)
	}
	if strings.TrimSpace(prof.BaseURL) == "" {
		return "", UpstreamProfile{}, "", fmt.Errorf("upstream profile %q has empty base_url", profName)
	}
	return profName, prof, cleanID, nil
}

func (rec *Recorder) commitInteraction(cassetteID, profName, description string, overwrite, persistImmediately bool, it Interaction) error {
	rec.mu.Lock()
	if !persistImmediately && rec.active && rec.activeTape != nil && rec.activeTape.ID == cassetteID {
		savedIt := upsertInteractionByCaseID(rec.activeTape, it, false)
		tapeCopy := cloneCassette(rec.activeTape)
		cb := rec.onSaved
		rec.mu.Unlock()
		// Incremental checkpoint to disk so crash/Ctrl+C during long loops never loses recorded turns.
		if _, err := rec.saveCassette(tapeCopy); err != nil {
			return err
		}
		if cb != nil {
			cb(tapeCopy.ID, profName, savedIt)
		}
		return nil
	}
	rec.mu.Unlock()

	// Explicit one-shot / header-scoped cassette recording.
	rec.mu.Lock()
	cleanID, targetPath, err := ResolveCassettePath(rec.cassettesDir, cassetteID)
	if err != nil {
		rec.mu.Unlock()
		return err
	}
	var tape Cassette
	if !overwrite {
		if raw, readErr := os.ReadFile(targetPath); readErr == nil {
			_ = json.Unmarshal(raw, &tape)
		}
	}
	if tape.SchemaVersion == "" {
		tape = Cassette{
			SchemaVersion:   SchemaVersion,
			ID:              cleanID,
			Description:     description,
			RecordedAt:      time.Now().UTC().Format(time.RFC3339),
			UpstreamProfile: profName,
			RepeatTrackTail: true,
		}
	} else if tape.Description == "" && description != "" {
		tape.Description = description
	}
	savedIt := upsertInteractionByCaseID(&tape, it, overwrite)
	if _, err := rec.saveCassette(&tape); err != nil {
		rec.mu.Unlock()
		return err
	}
	rec.lastSavedID = cleanID
	cb := rec.onSaved
	rec.mu.Unlock()
	if cb != nil {
		cb(cleanID, profName, savedIt)
	}
	return nil
}

func upsertInteractionByCaseID(tape *Cassette, it Interaction, overwrite bool) Interaction {
	if !overwrite && it.CaseID != "" {
		for i := range tape.Interactions {
			if tape.Interactions[i].CaseID != "" && tape.Interactions[i].CaseID == it.CaseID {
				it.Seq = tape.Interactions[i].Seq
				tape.Interactions[i] = it
				return it
			}
		}
	}
	it.Seq = len(tape.Interactions) + 1
	tape.Interactions = append(tape.Interactions, it)
	return it
}

func (rec *Recorder) saveCassette(tape *Cassette) (string, error) {
	if err := Validate(tape); err != nil {
		return "", fmt.Errorf("validate recorded cassette: %w", err)
	}
	_, targetPath, err := ResolveCassettePath(rec.cassettesDir, tape.ID)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
		return "", err
	}
	encoded, err := json.MarshalIndent(tape, "", "  ")
	if err != nil {
		return "", err
	}
	encoded = append(encoded, '\n')
	tmpPath := targetPath + ".tmp"
	if err := os.WriteFile(tmpPath, encoded, 0o644); err != nil {
		return "", err
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		return "", err
	}
	return targetPath, nil
}

func (rec *Recorder) statusLocked() RecordStatus {
	st := RecordStatus{
		Active:            rec.active,
		CassettesDir:      rec.cassettesDir,
		UpstreamConfig:    rec.upstream.Redacted(),
		LastSavedCassette: rec.lastSavedID,
	}
	if rec.active && rec.activeTape != nil {
		st.ActiveCassette = rec.activeTape.ID
		st.ActiveProfile = rec.activeProf
		st.RecordedCount = len(rec.activeTape.Interactions)
		st.TrackCounts = countTracks(rec.activeTape.Interactions)
	}
	return st
}

func joinUpstreamURL(baseURL, reqPath, rawQuery string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	path := "/" + strings.TrimLeft(reqPath, "/")
	if strings.HasSuffix(base, "/v1") && strings.HasPrefix(path, "/v1/") {
		path = strings.TrimPrefix(path, "/v1")
	}
	if strings.HasSuffix(base, "/v1beta") && strings.HasPrefix(path, "/v1beta/") {
		path = strings.TrimPrefix(path, "/v1beta")
	}
	full := base + path
	if rawQuery != "" {
		full += "?" + rawQuery
	}
	return full
}

func applyUpstreamAuth(upReq *http.Request, proto directive.Protocol, prof UpstreamProfile, incoming http.Header) {
	if ver := incoming.Get("anthropic-version"); ver != "" {
		upReq.Header.Set("anthropic-version", ver)
	} else if proto == directive.ProtoAnthropic {
		upReq.Header.Set("anthropic-version", "2023-06-01")
	}
	if beta := incoming.Get("anthropic-beta"); beta != "" {
		upReq.Header.Set("anthropic-beta", beta)
	}
	for hk, hv := range prof.Headers {
		upReq.Header.Set(hk, hv)
	}
	if strings.EqualFold(strings.TrimSpace(incoming.Get("X-Mock-Record-Skip-Auth")), "true") {
		return
	}
	key := strings.TrimSpace(prof.APIKey)
	if key == "" {
		// Pass through client-supplied credentials when profile has no static API key
		// (SanitizeRequestHeaders still strips all credentials before persisting cassettes).
		for _, hdr := range []string{"Authorization", "x-api-key", "api-key", "x-goog-api-key"} {
			if v := incoming.Get(hdr); v != "" {
				upReq.Header.Set(hdr, v)
			}
		}
		return
	}
	switch proto {
	case directive.ProtoAnthropic:
		upReq.Header.Set("x-api-key", key)
		upReq.Header.Set("Authorization", "Bearer "+key)
	case directive.ProtoGemini:
		upReq.Header.Set("x-goog-api-key", key)
	default:
		upReq.Header.Set("Authorization", "Bearer "+key)
	}
}

func extractSafeResponseHeaders(h http.Header) map[string]string {
	allow := []string{"X-Route-Id", "Retry-After", "Anthropic-Organization-Id", "Server", "Allow", "X-Error-Code", "X-Router-Error-Code"}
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

func applyDefaultBodyFields(raw []byte, defaults map[string]any) []byte {
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return raw
	}
	changed := false
	for k, v := range defaults {
		if _, exists := body[k]; !exists {
			body[k] = v
			changed = true
		}
	}
	if !changed {
		return raw
	}
	if out, err := json.Marshal(body); err == nil {
		return out
	}
	return raw
}

func rewriteModelField(raw []byte, newModel string) []byte {
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return raw
	}
	if _, ok := body["model"]; ok {
		body["model"] = newModel
		if out, err := json.Marshal(body); err == nil {
			return out
		}
	}
	return raw
}

func countTracks(list []Interaction) map[string]int {
	m := make(map[string]int)
	for _, it := range list {
		m[it.Track]++
	}
	return m
}

func cloneCassette(c *Cassette) *Cassette {
	if c == nil {
		return nil
	}
	cp := *c
	cp.Interactions = append([]Interaction(nil), c.Interactions...)
	return &cp
}
