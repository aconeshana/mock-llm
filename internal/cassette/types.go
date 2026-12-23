package cassette

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gateway/mock-llm/internal/directive"
	"gateway/mock-llm/internal/sse"
)

const (
	SchemaVersion = "mock-llm.cassette.v1"

	FormatJSON  = "JSON"
	FormatSSE   = "SSE"
	FormatEmpty = "EMPTY"

	MatchModeTrack   = "track"
	MatchModeRequest = "request"

	TrackMainTurn      = "main_turn"
	TrackStopEvaluator = "stop_evaluator"
	TrackPromptHook    = "prompt_hook"
	TrackAgentHook     = "agent_hook"
	TrackAuxiliary     = "auxiliary"
)

// UpstreamProfile configures one real LLM provider endpoint for recording.
type UpstreamProfile struct {
	Protocol      directive.Protocol `json:"protocol"`
	BaseURL       string             `json:"base_url"`
	APIKey        string             `json:"api_key,omitempty"`
	DefaultModel  string             `json:"default_model,omitempty"`
	ForceModel    bool               `json:"force_model,omitempty"`
	Headers       map[string]string  `json:"headers,omitempty"`
	DefaultFields map[string]any     `json:"default_fields,omitempty"`
}

// UpstreamConfig holds named local upstream profiles loaded from record/upstream.local.json or env.
type UpstreamConfig struct {
	DefaultProfile string                     `json:"default_profile"`
	Profiles       map[string]UpstreamProfile `json:"profiles"`
}

// Redacted returns a copy of UpstreamConfig with all API keys and auth headers masked.
func (cfg UpstreamConfig) Redacted() UpstreamConfig {
	out := UpstreamConfig{
		DefaultProfile: cfg.DefaultProfile,
		Profiles:       make(map[string]UpstreamProfile, len(cfg.Profiles)),
	}
	for name, p := range cfg.Profiles {
		cp := p
		if cp.APIKey != "" {
			cp.APIKey = redactSecret(cp.APIKey)
		}
		if len(p.Headers) > 0 {
			cp.Headers = make(map[string]string, len(p.Headers))
			for hk, hv := range p.Headers {
				if isSensitiveHeader(hk) {
					cp.Headers[hk] = redactSecret(hv)
				} else {
					cp.Headers[hk] = hv
				}
			}
		}
		out.Profiles[name] = cp
	}
	return out
}

// LoadUpstreamConfig loads local upstream credentials from path (if present) and applies env overrides.
func LoadUpstreamConfig(path string) UpstreamConfig {
	cfg := UpstreamConfig{
		Profiles: make(map[string]UpstreamProfile),
	}
	if envPath := strings.TrimSpace(os.Getenv("MOCK_LLM_UPSTREAM_CONFIG")); envPath != "" {
		path = envPath
	}
	if path != "" {
		if raw, err := os.ReadFile(path); err == nil {
			_ = json.Unmarshal(raw, &cfg)
			if cfg.Profiles == nil {
				cfg.Profiles = make(map[string]UpstreamProfile)
			}
		}
	}
	if envURL := strings.TrimSpace(os.Getenv("MOCK_LLM_UPSTREAM_BASE_URL")); envURL != "" {
		profName := strings.TrimSpace(os.Getenv("MOCK_LLM_UPSTREAM_PROFILE"))
		if profName == "" {
			profName = "env"
		}
		proto := directive.Protocol(strings.TrimSpace(os.Getenv("MOCK_LLM_UPSTREAM_PROTOCOL")))
		if proto == "" {
			proto = directive.ProtoAnthropic
		}
		cfg.Profiles[profName] = UpstreamProfile{
			Protocol:     proto,
			BaseURL:      envURL,
			APIKey:       strings.TrimSpace(os.Getenv("MOCK_LLM_UPSTREAM_API_KEY")),
			DefaultModel: strings.TrimSpace(os.Getenv("MOCK_LLM_UPSTREAM_MODEL")),
		}
		if cfg.DefaultProfile == "" {
			cfg.DefaultProfile = profName
		}
	}
	if cfg.DefaultProfile == "" && len(cfg.Profiles) > 0 {
		names := make([]string, 0, len(cfg.Profiles))
		for k := range cfg.Profiles {
			names = append(names, k)
		}
		sort.Strings(names)
		cfg.DefaultProfile = names[0]
	}
	return cfg
}

// Cassette is the self-contained, permanently replayable recording artifact persisted under replay/cassettes/.
type Cassette struct {
	SchemaVersion   string        `json:"schema_version"`
	ID              string        `json:"id"`
	Description     string        `json:"description,omitempty"`
	RecordedAt      string        `json:"recorded_at"`
	UpstreamProfile string        `json:"upstream_profile,omitempty"`
	RepeatTrackTail bool          `json:"repeat_track_tail"`
	Interactions    []Interaction `json:"interactions"`
}

// Interaction stores one sanitized request fingerprint (and optional verbatim raw pair)
// paired with its exact recorded upstream response.
type Interaction struct {
	Seq                int                `json:"seq"`
	CaseID             string             `json:"case_id,omitempty"`
	Description        string             `json:"description,omitempty"`
	Note               string             `json:"note,omitempty"`
	Track              string             `json:"track"`
	Protocol           directive.Protocol `json:"protocol"`
	WireFormat         string             `json:"wire_format"` // "JSON", "SSE", or "EMPTY"
	Request            RecordedRequest    `json:"request"`
	Response           RecordedResponse   `json:"response"`
	RecordedDurationMs float64            `json:"recorded_duration_ms"`
	Studio             json.RawMessage    `json:"studio,omitempty"`
}

// RecordedRequest captures protocol-relevant request traits and optional verbatim raw payload
// without storing real credentials.
type RecordedRequest struct {
	Method          string            `json:"method"`
	Path            string            `json:"path"`
	Query           string            `json:"query,omitempty"`
	Headers         map[string]string `json:"headers,omitempty"`
	Model           string            `json:"model"`
	Stream          bool              `json:"stream"`
	ToolsCount      int               `json:"tools_count"`
	ToolNames       []string          `json:"tool_names,omitempty"`
	HasJSONSchema   bool              `json:"has_json_schema"`
	Temperature     *float64          `json:"temperature,omitempty"`
	ThinkingType    string            `json:"thinking_type,omitempty"`
	SystemSnippet   string            `json:"system_snippet,omitempty"`
	LastUserSnippet string            `json:"last_user_snippet,omitempty"`
	BodyJSON        json.RawMessage   `json:"body_json,omitempty"`
	RawBody         string            `json:"raw_body,omitempty"`
}

// RecordedResponse stores the exact JSON body, parsed SSE event stream, or empty body returned by the upstream LLM.
type RecordedResponse struct {
	Status      int               `json:"status"`
	ContentType string            `json:"content_type"`
	EOL         string            `json:"eol,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
	SSEFrames   []sse.Frame       `json:"sse_frames,omitempty"`
	JSONBody    json.RawMessage   `json:"json_body,omitempty"`
	RawBody     string            `json:"raw_body,omitempty"`
}

// Validate guarantees that a Cassette is well-formed and permanently replayable by the Replay suite.
func Validate(c *Cassette) error {
	if c == nil {
		return errors.New("nil cassette")
	}
	if c.SchemaVersion != SchemaVersion {
		return fmt.Errorf("unsupported schema_version %q (want %q)", c.SchemaVersion, SchemaVersion)
	}
	if strings.TrimSpace(c.ID) == "" {
		return errors.New("cassette id must not be empty")
	}
	if len(c.Interactions) == 0 {
		return fmt.Errorf("cassette %q has zero interactions", c.ID)
	}
	for i, it := range c.Interactions {
		if it.Track == "" {
			return fmt.Errorf("cassette %q interaction[%d] missing track", c.ID, i)
		}
		if it.Protocol == "" {
			return fmt.Errorf("cassette %q interaction[%d] missing protocol", c.ID, i)
		}
		if it.WireFormat != FormatJSON && it.WireFormat != FormatSSE && it.WireFormat != FormatEmpty {
			return fmt.Errorf("cassette %q interaction[%d] invalid wire_format %q (want JSON, SSE, or EMPTY)", c.ID, i, it.WireFormat)
		}
		if it.Response.Status < 100 || it.Response.Status > 599 {
			return fmt.Errorf("cassette %q interaction[%d] invalid status %d", c.ID, i, it.Response.Status)
		}
		switch it.WireFormat {
		case FormatSSE:
			if len(it.Response.SSEFrames) == 0 {
				return fmt.Errorf("cassette %q interaction[%d] wire_format=SSE but sse_frames is empty", c.ID, i)
			}
		case FormatJSON:
			if len(bytes.TrimSpace(it.Response.JSONBody)) == 0 && strings.TrimSpace(it.Response.RawBody) == "" {
				return fmt.Errorf("cassette %q interaction[%d] wire_format=JSON but json_body is empty", c.ID, i)
			}
		case FormatEmpty:
			// Empty body allowed (e.g. 405 Method Not Allowed or 404 Not Found with 0-byte body).
		}
	}
	return nil
}

// ResolveCassettePath safely maps a logical cassette ID (e.g. "suite-a/case_1") to "<root>/<id>.json".
func ResolveCassettePath(rootDir, cassetteID string) (string, string, error) {
	cleanedID := strings.TrimSpace(strings.TrimSuffix(cassetteID, ".json"))
	cleanedID = strings.TrimPrefix(filepath.ToSlash(filepath.Clean(cleanedID)), "/")
	if cleanedID == "" || cleanedID == "." || strings.HasPrefix(cleanedID, "..") || strings.Contains(cleanedID, "/../") {
		return "", "", fmt.Errorf("invalid cassette id %q", cassetteID)
	}
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return "", "", err
	}
	target := filepath.Join(absRoot, filepath.FromSlash(cleanedID)+".json")
	rel, err := filepath.Rel(absRoot, target)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", "", fmt.Errorf("cassette id %q escapes root", cassetteID)
	}
	return cleanedID, target, nil
}

// ClassifyTrack assigns an incoming LLM request to an independent replay/record track so
// asynchronous helper calls (e.g. title generation) never collide with main turns or hook evaluators.
func ClassifyTrack(d *directive.Directive) string {
	sys := strings.ToLower(extractTextField(d.RawBody, "system", "instructions", "systemInstruction"))
	prompt := strings.ToLower(d.PromptText)

	switch {
	case strings.Contains(sys, "evaluating a stop-condition hook") ||
		strings.Contains(prompt, "has the following stopping condition been satisfied?"):
		return TrackStopEvaluator
	case strings.Contains(sys, "evaluating a hook in claude code"):
		return TrackPromptHook
	case strings.Contains(sys, "verifying a stop condition") ||
		strings.Contains(prompt, "you are verifying a stop condition"):
		return TrackAgentHook
	case len(d.Tools) == 0 && isAuxiliarySystemPrompt(sys):
		return TrackAuxiliary
	default:
		return TrackMainTurn
	}
}

func isAuxiliarySystemPrompt(sys string) bool {
	if sys == "" {
		return false
	}
	auxMarkers := []string{
		"generate a concise",
		"title for this conversation",
		"write a short title",
		"prompt suggestion",
		"suggest the user's next",
		"summarize this session",
		"extract memories",
		"classify whether",
	}
	for _, m := range auxMarkers {
		if strings.Contains(sys, m) {
			return true
		}
	}
	return false
}

// BuildRecordedRequest summarizes a parsed Directive into a credential-free RecordedRequest.
func BuildRecordedRequest(method, path, query string, d *directive.Directive) RecordedRequest {
	return BuildRecordedRequestWithPayload(method, path, query, nil, nil, d)
}

// BuildRecordedRequestWithPayload summarizes a parsed Directive together with sanitized
// non-sensitive request headers and verbatim request body (JSON or raw) so recorded cassettes
// support both exact request matching and full request inspection without leaking credentials.
func BuildRecordedRequestWithPayload(method, path, query string, headers http.Header, rawBody []byte, d *directive.Directive) RecordedRequest {
	var toolNames []string
	if len(d.Tools) > 0 {
		limit := len(d.Tools)
		if limit > 8 {
			limit = 8
		}
		toolNames = make([]string, 0, limit)
		for i := 0; i < limit; i++ {
			toolNames = append(toolNames, d.Tools[i].Name)
		}
	}
	sys := truncateRunes(extractTextField(d.RawBody, "system", "instructions", "systemInstruction"), 160)
	lastUser := truncateRunes(extractLastUserText(d.RawBody), 200)
	req := RecordedRequest{
		Method:          method,
		Path:            path,
		Query:           query,
		Headers:         SanitizeRequestHeaders(headers),
		Model:           d.Model,
		Stream:          d.Stream,
		ToolsCount:      len(d.Tools),
		ToolNames:       toolNames,
		HasJSONSchema:   detectJSONSchema(d.RawBody),
		Temperature:     d.Temperature,
		ThinkingType:    detectThinkingType(d.RawBody),
		SystemSnippet:   sys,
		LastUserSnippet: lastUser,
	}
	trimmed := bytes.TrimSpace(rawBody)
	if len(trimmed) > 0 {
		if json.Valid(trimmed) {
			req.BodyJSON = append(json.RawMessage(nil), trimmed...)
		} else {
			req.RawBody = string(rawBody)
		}
	}
	return req
}

// SanitizeRequestHeaders retains safe wire/protocol headers while scrubbing credentials and recorder control headers.
func SanitizeRequestHeaders(h http.Header) map[string]string {
	if len(h) == 0 {
		return nil
	}
	out := make(map[string]string)
	for k, vals := range h {
		if len(vals) == 0 {
			continue
		}
		lower := strings.ToLower(strings.TrimSpace(k))
		if isSensitiveHeader(lower) || strings.HasPrefix(lower, "x-mock-record-") {
			continue
		}
		switch lower {
		case "content-type", "accept", "anthropic-version", "anthropic-beta", "openai-beta", "x-stainless-lang", "x-stainless-package-version", "x-request-id", "x-mock-scenario", "x-mock-fault":
			out[k] = strings.TrimSpace(vals[0])
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// ParseSSEStream parses raw WHATWG SSE wire bytes (\n, \r\n, or \r line endings) into sse.Frame slices.
func ParseSSEStream(raw []byte) []sse.Frame {
	var frames []sse.Frame
	lines := splitSSELines(raw)

	var eventName string
	var dataLines []string
	var commentLines []string

	flush := func() {
		if eventName == "" && len(dataLines) == 0 && len(commentLines) == 0 {
			return
		}
		f := sse.Frame{
			Event:   eventName,
			Data:    strings.Join(dataLines, "\n"),
			Comment: strings.Join(commentLines, "\n"),
		}
		if f.Data == "[DONE]" || f.Event == "message_stop" || f.Event == "response.completed" || f.Event == "response.incomplete" {
			f.IsDone = true
		}
		if IsRealUsageFrame(f.Event, f.Data) {
			f.IsUsage = true
		}
		frames = append(frames, f)
		eventName = ""
		dataLines = dataLines[:0]
		commentLines = commentLines[:0]
	}

	for _, line := range lines {
		if line == "" {
			flush()
			continue
		}
		if strings.HasPrefix(line, ":") {
			commentLines = append(commentLines, strings.TrimPrefix(strings.TrimPrefix(line, ":"), " "))
			continue
		}
		field, val, hasColon := strings.Cut(line, ":")
		if hasColon && strings.HasPrefix(val, " ") {
			val = val[1:]
		}
		switch field {
		case "event":
			eventName = val
		case "data":
			dataLines = append(dataLines, val)
		}
	}
	flush()
	return frames
}

// IsRealUsageFrame reports whether an SSE frame actually carries a non-null token billing usage object
// (ignoring intermediate streaming chunks that serialize `"usage": null` or Anthropic `message_start`).
func IsRealUsageFrame(eventName, data string) bool {
	trimmed := strings.TrimSpace(data)
	if trimmed == "" || trimmed == "[DONE]" {
		return false
	}
	if eventName != "message_delta" && !strings.Contains(trimmed, "usage") {
		return false
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
		return false
	}
	if typ, _ := obj["type"].(string); typ == "message_start" {
		return false
	}
	for _, key := range []string{"usage", "usageMetadata", "bot_usage"} {
		if isNonEmptyMap(obj[key]) {
			return true
		}
	}
	if respObj, ok := obj["response"].(map[string]any); ok {
		if isNonEmptyMap(respObj["usage"]) {
			return true
		}
	}
	return false
}

func isNonEmptyMap(v any) bool {
	m, ok := v.(map[string]any)
	return ok && len(m) > 0
}

func splitSSELines(raw []byte) []string {
	var out []string
	start := 0
	for i := 0; i < len(raw); i++ {
		switch raw[i] {
		case '\r':
			out = append(out, string(raw[start:i]))
			if i+1 < len(raw) && raw[i+1] == '\n' {
				i++
			}
			start = i + 1
		case '\n':
			out = append(out, string(raw[start:i]))
			start = i + 1
		}
	}
	if start < len(raw) {
		out = append(out, string(raw[start:]))
	}
	return out
}

func detectJSONSchema(body map[string]any) bool {
	if oc, ok := body["output_config"].(map[string]any); ok {
		if fm, ok := oc["format"].(map[string]any); ok {
			if t, _ := fm["type"].(string); strings.Contains(t, "json") {
				return true
			}
		}
	}
	if rf, ok := body["response_format"].(map[string]any); ok {
		if t, _ := rf["type"].(string); strings.Contains(t, "json") {
			return true
		}
	}
	if tx, ok := body["text"].(map[string]any); ok {
		if fm, ok := tx["format"].(map[string]any); ok {
			if t, _ := fm["type"].(string); strings.Contains(t, "json") {
				return true
			}
		}
	}
	return false
}

func detectThinkingType(body map[string]any) string {
	if th, ok := body["thinking"].(map[string]any); ok {
		if t, _ := th["type"].(string); t != "" {
			return t
		}
	}
	if re, ok := body["reasoning_effort"].(string); ok && re != "" {
		return "reasoning_effort:" + re
	}
	if rs, ok := body["reasoning"].(map[string]any); ok {
		if ef, _ := rs["effort"].(string); ef != "" {
			return "reasoning:" + ef
		}
	}
	return ""
}

func extractTextField(body map[string]any, keys ...string) string {
	var parts []string
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case string:
			parts = append(parts, x)
		case []any:
			for _, item := range x {
				walk(item)
			}
		case map[string]any:
			if t, ok := x["text"]; ok {
				walk(t)
			} else if c, ok := x["content"]; ok {
				walk(c)
			}
		}
	}
	for _, k := range keys {
		if v, ok := body[k]; ok {
			walk(v)
		}
	}
	return strings.TrimSpace(strings.Join(parts, " "))
}

func extractLastUserText(body map[string]any) string {
	if msgs, ok := body["messages"].([]any); ok {
		for i := len(msgs) - 1; i >= 0; i-- {
			mm, _ := msgs[i].(map[string]any)
			if role, _ := mm["role"].(string); role == "user" {
				return extractTextField(mm, "content")
			}
		}
	}
	if inp, ok := body["input"]; ok {
		switch x := inp.(type) {
		case string:
			return x
		default:
			return extractTextField(body, "input")
		}
	}
	return extractTextField(body, "contents", "prompt")
}

func truncateRunes(s string, maxRunes int) string {
	s = strings.TrimSpace(strings.Join(strings.Fields(s), " "))
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "..."
}

func isSensitiveHeader(k string) bool {
	l := strings.ToLower(k)
	return strings.Contains(l, "key") || strings.Contains(l, "auth") || strings.Contains(l, "token") || strings.Contains(l, "secret") || strings.Contains(l, "cookie")
}

func redactSecret(s string) string {
	if len(s) <= 6 {
		return "[REDACTED]"
	}
	return s[:4] + "...[REDACTED]"
}
