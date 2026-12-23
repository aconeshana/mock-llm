package studio

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gateway/mock-llm/internal/cassette"
	"gateway/mock-llm/internal/directive"
	"gateway/mock-llm/internal/sse"
)

const (
	ProtoChat      = "chat"
	ProtoResponses = "responses"
	ProtoMessage   = "message"
	ProtoGemini    = "gemini"

	SourceRecorded  = "recorded"
	SourceSynthetic = "synthetic"
	SourceTemplate  = "template"

	CatBasic            = "s1_basic"
	CatThinking         = "s2_thinking"
	CatTools            = "s3_tools"
	CatLimitsStructured = "s4_limits_structured"
	CatCache            = "s5_cache"
	CatMultimodal       = "s6_multimodal"
	CatErrorsEdge       = "s7_errors_edge"
	CatAuxiliary        = "s8_auxiliary"
	CatSSEFaults        = "s9_sse_faults"

	EndpointKindUpstream = "upstream"
	EndpointKindTarget   = "target"
	PathModeRecorded     = "recorded"
	PathModeStandardV1   = "standard_v1"

	NegActionExtra   = "extra"   // 多传
	NegActionMissing = "missing" // 漏传
	NegActionInvalid = "invalid" // 错传

	// 4 orthogonal closed-enum dimensions for Deep Thinking (s2_thinking)
	ThinkIntentDefault = "default" // 默认行为
	ThinkIntentDisable = "disable" // 关闭思考
	ThinkIntentEnable  = "enable"  // 开启 / 预算 / 自适应
	ThinkIntentEffort  = "effort"  // 推理强度梯度
	ThinkIntentHistory = "history" // 多轮历史回传

	ThinkMechNone        = "none"         // 无参数（默认）
	ThinkMechEffortParam = "effort_param" // 强度字段（effort）
	ThinkMechThinkingObj = "thinking_obj" // 思考对象（thinking）
	ThinkMechCTKDeepSeek = "ctk_deepseek" // 模板参数（DeepSeek）
	ThinkMechCTKQwenGLM  = "ctk_qwen_glm" // 模板参数（Qwen/GLM）
	ThinkMechHistoryTurn = "history_turn" // 多轮历史块 / 签名

	ThinkLevelDefault  = "default"
	ThinkLevelOff      = "off"
	ThinkLevelOn       = "on"
	ThinkLevelBudget   = "budget"
	ThinkLevelAdaptive = "adaptive"
	ThinkLevelMinimal  = "minimal"
	ThinkLevelLow      = "low"
	ThinkLevelMedium   = "medium"
	ThinkLevelHigh     = "high"
	ThinkLevelXHigh    = "xhigh"
	ThinkLevelWithSig  = "with_sig"
	ThinkLevelNoSig    = "no_sig"
	ThinkLevelOmitted  = "omitted"

	ThinkEffectThought    = "thought"     // 产出思考
	ThinkEffectSuppressed = "suppressed"  // 成功关闭
	ThinkEffectSilentNoop = "silent_noop" // 静默失效（要求关但仍思考）
	ThinkEffectRejected   = "rejected"    // 参数被拒（4xx）
)

// ThinkingSpec structures every Deep Thinking scenario along 4 closed orthogonal dimensions
// (intent, parameter mechanism, level/toggle, and objective observed response effect).
type ThinkingSpec struct {
	Intent    string `json:"intent"`
	Mechanism string `json:"mechanism"`
	Level     string `json:"level"`
	Effect    string `json:"effect"`
}

// ThinkingEffectBucket aggregates observed thinking outcomes inside a Level-1 scenario group.
type ThinkingEffectBucket struct {
	Effect string `json:"effect"`
	Label  string `json:"label"`
	Count  int    `json:"count"`
}

var (
	CanonicalThinkingIntents = []string{
		ThinkIntentDefault,
		ThinkIntentDisable,
		ThinkIntentEnable,
		ThinkIntentEffort,
		ThinkIntentHistory,
	}
	CanonicalThinkingMechanisms = []string{
		ThinkMechNone,
		ThinkMechEffortParam,
		ThinkMechThinkingObj,
		ThinkMechCTKDeepSeek,
		ThinkMechCTKQwenGLM,
		ThinkMechHistoryTurn,
	}
	CanonicalThinkingLevels = []string{
		ThinkLevelDefault,
		ThinkLevelOff,
		ThinkLevelOn,
		ThinkLevelBudget,
		ThinkLevelAdaptive,
		ThinkLevelMinimal,
		ThinkLevelLow,
		ThinkLevelMedium,
		ThinkLevelHigh,
		ThinkLevelXHigh,
		ThinkLevelWithSig,
		ThinkLevelNoSig,
		ThinkLevelOmitted,
	}
	CanonicalThinkingEffects = []string{
		ThinkEffectThought,
		ThinkEffectSuppressed,
		ThinkEffectSilentNoop,
		ThinkEffectRejected,
	}
)

func ThinkingIntentLabel(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case ThinkIntentDefault:
		return "默认行为"
	case ThinkIntentDisable:
		return "关闭思考"
	case ThinkIntentEnable:
		return "开启 / 预算"
	case ThinkIntentEffort:
		return "强度梯度"
	case ThinkIntentHistory:
		return "历史回传"
	default:
		return v
	}
}

func ThinkingMechanismLabel(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case ThinkMechNone:
		return "无参数 (默认)"
	case ThinkMechEffortParam:
		return "effort 字段"
	case ThinkMechThinkingObj:
		return "thinking 对象"
	case ThinkMechCTKDeepSeek:
		return "模板参数 (DeepSeek)"
	case ThinkMechCTKQwenGLM:
		return "模板参数 (Qwen/GLM)"
	case ThinkMechHistoryTurn:
		return "多轮历史块"
	default:
		return v
	}
}

func ThinkingLevelLabel(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case ThinkLevelDefault:
		return "默认"
	case ThinkLevelOff:
		return "关闭 (off)"
	case ThinkLevelOn:
		return "开启 (on)"
	case ThinkLevelBudget:
		return "预算 (budget)"
	case ThinkLevelAdaptive:
		return "自适应 (adaptive)"
	case ThinkLevelMinimal:
		return "极简 (minimal)"
	case ThinkLevelLow:
		return "低 (low)"
	case ThinkLevelMedium:
		return "中 (medium)"
	case ThinkLevelHigh:
		return "高 (high)"
	case ThinkLevelXHigh:
		return "超高 (xhigh)"
	case ThinkLevelWithSig:
		return "含签名/推理"
	case ThinkLevelNoSig:
		return "无签名容错"
	case ThinkLevelOmitted:
		return "省略思考"
	default:
		return v
	}
}

func ThinkingEffectLabel(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case ThinkEffectThought:
		return "产出思考"
	case ThinkEffectSuppressed:
		return "成功关闭"
	case ThinkEffectSilentNoop:
		return "静默失效"
	case ThinkEffectRejected:
		return "参数被拒"
	default:
		return v
	}
}

func cloneThinkingSpec(ts *ThinkingSpec) *ThinkingSpec {
	if ts == nil {
		return nil
	}
	cp := *ts
	return &cp
}

// NegativeSpec describes the intentional parameter/protocol mutation of a negative test scenario
// so users and AI agents can see at a glance whether a field was extra (多传), omitted (漏传),
// or invalid (错传), together with its concrete value and violation reason.
type NegativeSpec struct {
	Action    string `json:"action"`              // "extra" | "missing" | "invalid"
	Field     string `json:"field"`               // e.g. "max_tokens", "thinking.type", "Header: Content-Type"
	Value     string `json:"value,omitempty"`     // e.g. "300000", "\"invalid_type\"", "[]"
	Violation string `json:"violation,omitempty"` // e.g. "超上限 (>272000)", "非法枚举", "必填字段缺失"
}

// NormalizeNegativeAction normalizes negative mutation action aliases to "extra", "missing", or "invalid".
func NormalizeNegativeAction(a string) string {
	switch strings.ToLower(strings.TrimSpace(a)) {
	case "extra", "多传":
		return NegActionExtra
	case "missing", "omit", "漏传":
		return NegActionMissing
	case "invalid", "wrong", "错传":
		return NegActionInvalid
	default:
		return ""
	}
}

// NegativeActionLabel returns the concise Chinese label for a NegativeSpec action.
func NegativeActionLabel(a string) string {
	switch NormalizeNegativeAction(a) {
	case NegActionExtra:
		return "多传"
	case NegActionMissing:
		return "漏传"
	case NegActionInvalid:
		return "错传"
	default:
		return ""
	}
}

func cloneNegativeSpec(ns *NegativeSpec) *NegativeSpec {
	if ns == nil {
		return nil
	}
	cp := *ns
	return &cp
}

// CanonicalCategories defines the ordered 9 functional capability modules shown in Scenario Management.
var CanonicalCategories = []string{
	CatBasic,
	CatThinking,
	CatTools,
	CatLimitsStructured,
	CatCache,
	CatMultimodal,
	CatErrorsEdge,
	CatAuxiliary,
	CatSSEFaults,
}

// FeaturedProviders defines the primary provider checkboxes shown in the left sidebar
// (matching the hand-drawn prototype); additional providers appear under "更多".
var FeaturedProviders = []string{
	"sglang",
	"vllm",
	"tensor-RT",
	"volcengine-ark",
}

// NormalizeProvider maps historical or shorthand provider spellings to canonical slugs
// (e.g. "volcanoEngine", "volcengine", "ark", "火山方舟", "方舟" -> "volcengine-ark").
func NormalizeProvider(p string) string {
	trimmed := strings.TrimSpace(p)
	switch strings.ToLower(trimmed) {
	case "volcengine-ark", "volcengine_ark", "volcengine", "volcanoengine", "ark", "火山方舟", "方舟":
		return "volcengine-ark"
	default:
		return trimmed
	}
}

// CanonicalProtocols defines the ordered protocol taxonomy matching the left sidebar.
var CanonicalProtocols = []string{
	ProtoChat,
	ProtoResponses,
	ProtoMessage,
	ProtoGemini,
}

// NormalizeProtocol maps wire protocol constants or request paths to the canonical 4 UI/API protocol IDs.
func NormalizeProtocol(p directive.Protocol, reqPath string) string {
	switch p {
	case directive.ProtoOpenAIChat:
		return ProtoChat
	case directive.ProtoOpenAIResponses:
		return ProtoResponses
	case directive.ProtoAnthropic:
		return ProtoMessage
	case directive.ProtoGemini:
		return ProtoGemini
	}
	lower := strings.ToLower(strings.TrimSpace(string(p)))
	switch lower {
	case "chat", "openai", "openai_chat", "chat_completions", "p1", "p1_openai_chat":
		return ProtoChat
	case "responses", "openai_responses", "p2", "p2_openai_responses":
		return ProtoResponses
	case "message", "messages", "anthropic", "anthropic_messages", "claude", "bedrock", "p3", "p3_anthropic_messages":
		return ProtoMessage
	case "gemini", "google", "google_gemini", "p4", "p4_gemini_content":
		return ProtoGemini
	}
	if reqPath != "" {
		detected, _, _, _ := directive.DetectProtocol(reqPath, "")
		return NormalizeProtocol(detected, "")
	}
	return ProtoChat
}

// ToDirectiveProtocol maps canonical UI/API protocol IDs to internal directive.Protocol constants.
func ToDirectiveProtocol(uiProto string) directive.Protocol {
	switch NormalizeProtocol(directive.Protocol(uiProto), "") {
	case ProtoResponses:
		return directive.ProtoOpenAIResponses
	case ProtoMessage:
		return directive.ProtoAnthropic
	case ProtoGemini:
		return directive.ProtoGemini
	default:
		return directive.ProtoOpenAIChat
	}
}

// DefaultEndpointPath returns the canonical HTTP path & query for a protocol, model, and streaming flag.
func DefaultEndpointPath(uiProto, model string, stream bool) (path string, query string) {
	switch NormalizeProtocol(directive.Protocol(uiProto), "") {
	case ProtoResponses:
		return "/v1/responses", ""
	case ProtoMessage:
		return "/v1/messages", ""
	case ProtoGemini:
		m := strings.TrimSpace(model)
		if m == "" {
			m = "gemini-2.5-pro"
		}
		if stream {
			return fmt.Sprintf("/v1beta/models/%s:streamGenerateContent", m), "alt=sse"
		}
		return fmt.Sprintf("/v1beta/models/%s:generateContent", m), ""
	default:
		return "/v1/chat/completions", ""
	}
}

// ScenarioRequest captures the sanitized HTTP request for inspection, cURL export, and replay.
type ScenarioRequest struct {
	Method       string            `json:"method"`
	Path         string            `json:"path"`
	Query        string            `json:"query,omitempty"`
	Headers      map[string]string `json:"headers,omitempty"`
	BodyJSON     json.RawMessage   `json:"body_json,omitempty"`
	RawBody      string            `json:"raw_body,omitempty"`
	MockScenario string            `json:"mock_scenario,omitempty"`
}

// ScenarioResponse captures the recorded or baseline response payload and parsed previews.
type ScenarioResponse struct {
	Status           int               `json:"status"`
	ContentType      string            `json:"content_type,omitempty"`
	Headers          map[string]string `json:"headers,omitempty"`
	JSONBody         json.RawMessage   `json:"json_body,omitempty"`
	SSEFrames        []sse.Frame       `json:"sse_frames,omitempty"`
	RawBody          string            `json:"raw_body,omitempty"`
	FrameCount       int               `json:"frame_count"`
	TextPreview      string            `json:"text_preview,omitempty"`
	ThinkingPreview  string            `json:"thinking_preview,omitempty"`
	ToolCallsPreview []string          `json:"tool_calls_preview,omitempty"`
	StreamTrace      *sse.StreamTrace  `json:"stream_trace,omitempty"`
	DurationMs       float64           `json:"duration_ms,omitempty"`
}

// ScenarioAssertion defines a declarative assertion evaluated against a replay response.
type ScenarioAssertion struct {
	ID       string `json:"id"`
	Type     string `json:"type"`               // "status_eq" | "wire_format_eq" | "json_path_exists" | "json_path_eq" | "json_path_nonempty" | "sse_event_exists" | "sse_has_terminator" | "sse_has_usage" | "text_contains"
	Target   string `json:"target,omitempty"`
	Expected string `json:"expected,omitempty"`
	Label    string `json:"label,omitempty"`
	Severity string `json:"severity,omitempty"` // "error" (default) | "warn"
}

// AssertionResult records the evaluation outcome of a single ScenarioAssertion.
type AssertionResult struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Target   string `json:"target,omitempty"`
	Expected string `json:"expected,omitempty"`
	Actual   string `json:"actual,omitempty"`
	Label    string `json:"label,omitempty"`
	Severity string `json:"severity,omitempty"`
	Passed   bool   `json:"passed"`
	Message  string `json:"message,omitempty"`
}

// Scenario is the unified persisted record representing one LLM request/response scenario.
type Scenario struct {
	ID              string                 `json:"id"`
	SeqNo           int                    `json:"seq_no"`
	CaseID          string                 `json:"case_id,omitempty"`
	GroupKey        string                 `json:"group_key,omitempty"`
	GroupTitle      string                 `json:"group_title,omitempty"`
	Name            string                 `json:"name"`
	Description     string                 `json:"description,omitempty"`
	Note            string                 `json:"note,omitempty"`
	NegativeSpec    *NegativeSpec          `json:"negative_spec,omitempty"`
	ThinkingSpec    *ThinkingSpec          `json:"thinking_spec,omitempty"`
	Assertions      []ScenarioAssertion    `json:"assertions,omitempty"`
	SourceType      string                 `json:"source_type"` // "recorded" | "synthetic" | "template"
	SourceFile      string                 `json:"source_file,omitempty"`
	Suite           string                 `json:"suite"`
	Provider        string                 `json:"provider"`
	ProviderVariant string                 `json:"provider_variant,omitempty"`
	Protocol        string                 `json:"protocol"` // "chat" | "responses" | "message" | "gemini"
	Category        string                 `json:"category,omitempty"`
	VendorOnly      string                 `json:"vendor_only,omitempty"` // "" | "doubao" | "sglang"
	WireFormat      string                 `json:"wire_format"`
	Model           string                 `json:"model,omitempty"`
	HasSSEFault     bool                   `json:"has_sse_fault"`
	SSEFaultType    string                 `json:"sse_fault_type,omitempty"`
	HasTools        bool                   `json:"has_tools"`
	ToolNames       []string               `json:"tool_names,omitempty"`
	HasThinking     bool                   `json:"has_thinking"`
	ThinkingType    string                 `json:"thinking_type,omitempty"`
	HasMultimodal   bool                   `json:"has_multimodal"`
	Tags            []string               `json:"tags,omitempty"`
	Request         ScenarioRequest        `json:"request"`
	Response        ScenarioResponse       `json:"response"`
	Turns           []cassette.Interaction `json:"turns,omitempty"`
	TurnCount       int                    `json:"turn_count"`
	CassetteID      string                 `json:"cassette_id,omitempty"`
	CassetteCaseID  string                 `json:"cassette_case_id,omitempty"`
	CreatedAt       string                 `json:"created_at"`
	UpdatedAt       string                 `json:"updated_at"`
}

// ScenarioSummary is a lightweight projection returned in paginated table queries unless include_payload=true.
type ScenarioSummary struct {
	ID              string   `json:"id"`
	SeqNo           int      `json:"seq_no"`
	CaseID          string   `json:"case_id,omitempty"`
	GroupKey        string   `json:"group_key,omitempty"`
	GroupTitle      string   `json:"group_title,omitempty"`
	Name            string        `json:"name"`
	Description     string        `json:"description,omitempty"`
	Note            string        `json:"note,omitempty"`
	NegativeSpec    *NegativeSpec `json:"negative_spec,omitempty"`
	ThinkingSpec    *ThinkingSpec `json:"thinking_spec,omitempty"`
	AssertionCount  int           `json:"assertion_count,omitempty"`
	SourceType      string        `json:"source_type"`
	SourceFile      string   `json:"source_file,omitempty"`
	Suite           string   `json:"suite"`
	Provider        string   `json:"provider"`
	ProviderVariant string   `json:"provider_variant,omitempty"`
	Protocol        string   `json:"protocol"`
	Category        string   `json:"category,omitempty"`
	VendorOnly      string   `json:"vendor_only,omitempty"`
	WireFormat      string   `json:"wire_format"`
	Model           string   `json:"model,omitempty"`
	Status          int      `json:"status"`
	FrameCount      int      `json:"frame_count"`
	TurnCount       int      `json:"turn_count"`
	DurationMs      float64  `json:"duration_ms,omitempty"`
	HasSSEFault     bool     `json:"has_sse_fault"`
	SSEFaultType    string   `json:"sse_fault_type,omitempty"`
	HasTools        bool     `json:"has_tools"`
	ToolNames       []string `json:"tool_names,omitempty"`
	HasThinking     bool     `json:"has_thinking"`
	ThinkingType    string   `json:"thinking_type,omitempty"`
	HasMultimodal   bool     `json:"has_multimodal"`
	Tags            []string `json:"tags,omitempty"`
	RequestMethod   string   `json:"request_method"`
	RequestPath     string   `json:"request_path"`
	TextPreview     string   `json:"text_preview,omitempty"`
	CassetteID      string   `json:"cassette_id,omitempty"`
	CassetteCaseID  string   `json:"cassette_case_id,omitempty"`
	CreatedAt       string   `json:"created_at"`
	UpdatedAt       string   `json:"updated_at"`

	// Optional full payloads populated when include_payload=true.
	Request  *ScenarioRequest  `json:"request,omitempty"`
	Response *ScenarioResponse `json:"response,omitempty"`
}

// ToSummary builds a table-friendly projection of s.
func (s *Scenario) ToSummary(includePayload bool) ScenarioSummary {
	turns := s.TurnCount
	if turns <= 0 {
		if len(s.Turns) > 0 {
			turns = len(s.Turns)
		} else {
			turns = 1
		}
	}
	frames := s.Response.FrameCount
	if frames == 0 && len(s.Response.SSEFrames) > 0 {
		frames = len(s.Response.SSEFrames)
	}
	groupKey, groupTitle := ResolveScenarioGroup(s)
	sum := ScenarioSummary{
		ID:              s.ID,
		SeqNo:           s.SeqNo,
		CaseID:          s.CaseID,
		GroupKey:        groupKey,
		GroupTitle:      groupTitle,
		Name:            s.Name,
		Description:     s.Description,
		Note:            s.Note,
		NegativeSpec:    cloneNegativeSpec(s.NegativeSpec),
		ThinkingSpec:    cloneThinkingSpec(s.ThinkingSpec),
		AssertionCount:  len(s.Assertions),
		SourceType:      s.SourceType,
		SourceFile:      s.SourceFile,
		Suite:           s.Suite,
		Provider:        s.Provider,
		ProviderVariant: s.ProviderVariant,
		Protocol:        s.Protocol,
		Category:        s.Category,
		VendorOnly:      s.VendorOnly,
		WireFormat:      s.WireFormat,
		Model:           s.Model,
		Status:          s.Response.Status,
		FrameCount:      frames,
		TurnCount:       turns,
		DurationMs:      s.Response.DurationMs,
		HasSSEFault:     s.HasSSEFault,
		SSEFaultType:    s.SSEFaultType,
		HasTools:        s.HasTools,
		ToolNames:       append([]string(nil), s.ToolNames...),
		HasThinking:     s.HasThinking,
		ThinkingType:    s.ThinkingType,
		HasMultimodal:   s.HasMultimodal,
		Tags:            append([]string(nil), s.Tags...),
		RequestMethod:   s.Request.Method,
		RequestPath:     s.Request.Path,
		TextPreview:     s.Response.TextPreview,
		CassetteID:      s.CassetteID,
		CassetteCaseID:  s.CassetteCaseID,
		CreatedAt:       s.CreatedAt,
		UpdatedAt:       s.UpdatedAt,
	}
	if includePayload {
		reqCopy := s.Request
		respCopy := s.Response
		sum.Request = &reqCopy
		sum.Response = &respCopy
	}
	return sum
}

// BuildCassetteFromScenarios converts one or more Studio scenarios into a replayable mock-llm Cassette.
func BuildCassetteFromScenarios(id, description string, list []*Scenario) (*cassette.Cassette, error) {
	if len(list) == 0 {
		return nil, fmt.Errorf("cannot build cassette %q from zero scenarios", id)
	}
	tape := &cassette.Cassette{
		SchemaVersion:   cassette.SchemaVersion,
		ID:              id,
		Description:     description,
		RecordedAt:      time.Now().UTC().Format(time.RFC3339),
		RepeatTrackTail: true,
	}
	seq := 1
	for _, sc := range list {
		if len(sc.Turns) > 0 {
			for _, it := range sc.Turns {
				cp := it
				cp.Seq = seq
				seq++
				tape.Interactions = append(tape.Interactions, cp)
			}
			continue
		}
		wireFmt := sc.WireFormat
		if wireFmt != cassette.FormatSSE && wireFmt != cassette.FormatJSON && wireFmt != cassette.FormatEmpty {
			if len(sc.Response.SSEFrames) > 0 {
				wireFmt = cassette.FormatSSE
			} else if len(sc.Response.JSONBody) > 0 {
				wireFmt = cassette.FormatJSON
			} else {
				wireFmt = cassette.FormatEmpty
			}
		}
		status := sc.Response.Status
		if status < 100 || status > 599 {
			status = 200
		}
		if wireFmt == cassette.FormatSSE && len(sc.Response.SSEFrames) == 0 {
			wireFmt = cassette.FormatEmpty
		}
		if wireFmt == cassette.FormatJSON && len(sc.Response.JSONBody) == 0 {
			wireFmt = cassette.FormatEmpty
		}
		method := sc.Request.Method
		if method == "" {
			method = "POST"
		}
		path := sc.Request.Path
		if path == "" {
			path, _ = DefaultEndpointPath(sc.Protocol, sc.Model, wireFmt == cassette.FormatSSE)
		}
		caseID := sc.CaseID
		if caseID == "" {
			caseID = sc.ID
		}
		tape.Interactions = append(tape.Interactions, cassette.Interaction{
			Seq:         seq,
			CaseID:      caseID,
			Description: sc.Name,
			Track:       cassette.TrackMainTurn,
			Protocol:    ToDirectiveProtocol(sc.Protocol),
			WireFormat:  wireFmt,
			Request: cassette.RecordedRequest{
				Method:       method,
				Path:         path,
				Query:        sc.Request.Query,
				Headers:      sc.Request.Headers,
				Model:        sc.Model,
				Stream:       wireFmt == cassette.FormatSSE,
				ToolsCount:   len(sc.ToolNames),
				ToolNames:    sc.ToolNames,
				ThinkingType: sc.ThinkingType,
				BodyJSON:     sc.Request.BodyJSON,
				RawBody:      sc.Request.RawBody,
			},
			Response: cassette.RecordedResponse{
				Status:      status,
				ContentType: sc.Response.ContentType,
				Headers:     sc.Response.Headers,
				SSEFrames:   sc.Response.SSEFrames,
				JSONBody:    sc.Response.JSONBody,
			},
			RecordedDurationMs: sc.Response.DurationMs,
		})
		seq++
	}
	if err := cassette.Validate(tape); err != nil {
		return nil, err
	}
	return tape, nil
}

// ScenarioFilter specifies multi-dimensional filtering, keyword search, and pagination.
type ScenarioFilter struct {
	Providers      []string `json:"providers,omitempty"`
	Protocols      []string `json:"protocols,omitempty"`
	Category       string   `json:"category,omitempty"`
	VendorOnly     string   `json:"vendor_only,omitempty"` // "", "all", "common", "any", "doubao", "sglang"
	SSEFault       string   `json:"sse_fault,omitempty"`   // "", "all", "any", "none", or specific fault type
	HasTools       *bool    `json:"has_tools,omitempty"`
	HasThinking    *bool    `json:"has_thinking,omitempty"`
	HasMultimodal  *bool    `json:"has_multimodal,omitempty"`
	Suite          string   `json:"suite,omitempty"`
	WireFormat     string   `json:"wire_format,omitempty"`
	SourceType     string   `json:"source_type,omitempty"`
	StatusGroup       string   `json:"status_group,omitempty"` // "", "all", "2xx", "4xx", "rst", "5xx" (legacy alias: "error")
	ThinkingIntent    string   `json:"thinking_intent,omitempty"`
	ThinkingMechanism string   `json:"thinking_mechanism,omitempty"`
	ThinkingLevel     string   `json:"thinking_level,omitempty"`
	ThinkingEffect    string   `json:"thinking_effect,omitempty"`
	GroupKey          string   `json:"group_key,omitempty"`
	Query          string   `json:"q,omitempty"`
	Page           int      `json:"page"`
	PageSize       int      `json:"page_size"`
	IncludePayload bool     `json:"include_payload,omitempty"`
}

// ScenarioPage holds a paginated slice of scenarios.
type ScenarioPage struct {
	Items      []ScenarioSummary `json:"items"`
	Total      int               `json:"total"`
	Page       int               `json:"page"`
	PageSize   int               `json:"page_size"`
	TotalPages int               `json:"total_pages"`
}

// ScenarioStatusBucket aggregates HTTP status / TCP RST counts inside a logical scenario group.
type ScenarioStatusBucket struct {
	Status int  `json:"status"`
	IsRST  bool `json:"is_rst,omitempty"`
	Count  int  `json:"count"`
}

// ScenarioGroup represents a Level-1 logical scenario grouping multiple protocol x provider/suite Cases.
type ScenarioGroup struct {
	GroupSeqNo      int                    `json:"group_seq_no"`
	GroupID         string                 `json:"group_id"`
	GroupKey        string                 `json:"group_key"`
	GroupTitle      string                 `json:"group_title"`
	Category        string                 `json:"category"`
	WireFormats     []string               `json:"wire_formats"`
	Providers       []string               `json:"providers"`
	Suites          []string               `json:"suites"`
	Protocols       []string               `json:"protocols"`
	VendorOnly      string                 `json:"vendor_only,omitempty"`
	CountTotal      int                    `json:"count_total"`
	StatusBuckets   []ScenarioStatusBucket `json:"status_buckets"`
	HasSSEFault     bool                   `json:"has_sse_fault"`
	NegativeSpec    *NegativeSpec          `json:"negative_spec,omitempty"`
	ThinkingSpec    *ThinkingSpec          `json:"thinking_spec,omitempty"`
	ThinkingEffects []ThinkingEffectBucket `json:"thinking_effects,omitempty"`
	HasBoundaryNote bool                   `json:"has_boundary_note,omitempty"`
	SummaryNote     string                 `json:"summary_note,omitempty"`
	MinSeqNo        int                    `json:"min_seq_no"`
	Children        []ScenarioSummary      `json:"children"`
}

// FormatGroupID formats a global logical scenario group sequence number as a stable ID (e.g. G001).
func FormatGroupID(seqNo int) string {
	if seqNo <= 0 {
		return ""
	}
	return fmt.Sprintf("G%03d", seqNo)
}

// ScenarioGroupPage holds a paginated slice of Level-1 logical scenario groups.
type ScenarioGroupPage struct {
	Items          []ScenarioGroup `json:"items"`
	TotalGroups    int             `json:"total_groups"`
	TotalScenarios int             `json:"total_scenarios"`
	Page           int             `json:"page"`
	PageSize       int             `json:"page_size"`
	TotalPages     int             `json:"total_pages"`
}

// ResolveScenarioGroup returns a scenario's effective (group_key, group_title), falling back to CanonicalScenarioGroup.
func ResolveScenarioGroup(sc *Scenario) (string, string) {
	if sc == nil {
		return "", ""
	}
	gk := strings.TrimSpace(sc.GroupKey)
	gt := strings.TrimSpace(sc.GroupTitle)
	if gk != "" && gt != "" {
		return gk, gt
	}
	defKey, defTitle := CanonicalScenarioGroup(sc.Category, sc.Protocol, sc.CaseID, sc.Name)
	if gt == "" {
		gt = defTitle
	}
	if gk == "" {
		if gt != defTitle {
			cat := strings.TrimSpace(sc.Category)
			if cat == "" {
				cat = "uncategorized"
			}
			gk = cat + "--" + gt
		} else {
			gk = defKey
		}
	}
	return gk, gt
}

// FacetCount pairs a taxonomy value with its matching scenario count.
type FacetCount struct {
	Key        string `json:"key"`
	Label      string `json:"label"`
	Count      int    `json:"count"`
	GroupCount int    `json:"group_count,omitempty"`
	Featured   bool   `json:"featured,omitempty"`
}

// FacetSummary aggregates left-sidebar & filter-bar option counts.
type FacetSummary struct {
	TotalScenarios   int          `json:"total_scenarios"`
	TotalGroups      int          `json:"total_groups"`
	Providers        []FacetCount `json:"providers"`
	Protocols        []FacetCount `json:"protocols"`
	Categories       []FacetCount `json:"categories"`
	VendorExclusives []FacetCount `json:"vendor_exclusives"`
	SSEFaultTypes      []FacetCount `json:"sse_fault_types"`
	StatusGroups       []FacetCount `json:"status_groups"`
	ThinkingIntents    []FacetCount `json:"thinking_intents,omitempty"`
	ThinkingMechanisms []FacetCount `json:"thinking_mechanisms,omitempty"`
	ThinkingLevels     []FacetCount `json:"thinking_levels,omitempty"`
	ThinkingEffects    []FacetCount `json:"thinking_effects,omitempty"`
	Suites             []TestSuite  `json:"suites"`
	ToolsCount     int          `json:"tools_count"`
	ThinkingCount  int          `json:"thinking_count"`
	MultimodalCnt  int          `json:"multimodal_count"`
	SSEFaultCount  int          `json:"sse_fault_count"`
}

// IsRSTScenario reports whether a scenario represents an abrupt TCP RST / transport disconnect
// (status == 0 or synthetic sse_tcp_reset).
func IsRSTScenario(sc *Scenario) bool {
	if sc == nil {
		return false
	}
	return sc.Response.Status == 0 || strings.EqualFold(strings.TrimSpace(sc.SSEFaultType), "sse_tcp_reset")
}

// TestSuite groups scenarios into a named collection (测试集) for organization & replay testing.
type TestSuite struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Description   string `json:"description,omitempty"`
	Provider      string `json:"provider,omitempty"`
	ScenarioCount int    `json:"scenario_count"`
	Builtin       bool   `json:"builtin"`
	CreatedAt     string `json:"created_at"`
	UpdatedAt     string `json:"updated_at"`
}

// ParseCurlRequest is the headless input to POST /api/v1/record/parse-curl.
type ParseCurlRequest struct {
	Curl string `json:"curl"`
}

// ParseCurlResponse is the structured form representation returned by POST /api/v1/record/parse-curl.
type ParseCurlResponse struct {
	Method        string            `json:"method"`
	Protocol      string            `json:"protocol"`
	APIBaseURL    string            `json:"api_base_url"`
	Path          string            `json:"path"`
	Query         string            `json:"query,omitempty"`
	APIKey        string            `json:"api_key,omitempty"`
	Model         string            `json:"model,omitempty"`
	Headers         map[string]string `json:"headers,omitempty"`
	RequestBody     string            `json:"request_body"`
	RequestBodyJSON json.RawMessage   `json:"request_body_json,omitempty"`
	Provider        string            `json:"provider,omitempty"`
	HasSSEFault   bool              `json:"has_sse_fault"`
	SSEFaultType  string            `json:"sse_fault_type,omitempty"`
	HasTools      bool              `json:"has_tools"`
	HasThinking   bool              `json:"has_thinking"`
	HasMultimodal bool              `json:"has_multimodal"`
	Stream        bool              `json:"stream"`
}

// RecordExecuteRequest is the headless input to POST /api/v1/record/execute.
type RecordExecuteRequest struct {
	ID                 string            `json:"id,omitempty"`
	CaseID             string            `json:"case_id,omitempty"`
	GroupKey           string            `json:"group_key,omitempty"`
	GroupTitle         string            `json:"group_title,omitempty"`
	Name               string            `json:"name,omitempty"`
	Description        string            `json:"description,omitempty"`
	Note               string            `json:"note,omitempty"`
	NegativeSpec       *NegativeSpec     `json:"negative_spec,omitempty"`
	Suite              string            `json:"suite,omitempty"`
	Category           string            `json:"category,omitempty"`
	VendorOnly         string            `json:"vendor_only,omitempty"`
	Protocol           string            `json:"protocol"`
	UpstreamEndpointID string            `json:"upstream_endpoint_id,omitempty"`
	APIBaseURL         string            `json:"api_base_url,omitempty"`
	APIKey             string            `json:"api_key,omitempty"`
	Model              string            `json:"model,omitempty"`
	Method             string            `json:"method,omitempty"`
	Path               string            `json:"path,omitempty"`
	Query              string            `json:"query,omitempty"`
	Headers            map[string]string `json:"headers,omitempty"`
	RequestBody        json.RawMessage   `json:"request_body"`
	RawRequestBody     string            `json:"raw_request_body,omitempty"`
	SkipDefaultHeaders bool              `json:"skip_default_headers,omitempty"`
	WriteCassette      string            `json:"write_cassette,omitempty"`
	Provider           string            `json:"provider,omitempty"`
	HasSSEFault        bool              `json:"has_sse_fault"`
	SSEFaultType       string            `json:"sse_fault_type,omitempty"`
	HasTools           bool              `json:"has_tools"`
	HasThinking        bool              `json:"has_thinking"`
	HasMultimodal      bool              `json:"has_multimodal"`
	Tags               []string          `json:"tags,omitempty"`
}

// ReplayRunRequest is the headless input to POST /api/v1/replay/runs.
type ReplayRunRequest struct {
	Suite            string          `json:"suite,omitempty"`
	ScenarioIDs      []string        `json:"scenario_ids,omitempty"`
	Filter           *ScenarioFilter `json:"filter,omitempty"`
	TargetEndpointID string          `json:"target_endpoint_id,omitempty"`
	UseMockServer    *bool           `json:"use_mock_server,omitempty"`
	PathMode         string          `json:"path_mode,omitempty"`
	APIBaseURL       string          `json:"api_base_url,omitempty"`
	APIKey           string          `json:"api_key,omitempty"`
	Model            string          `json:"model,omitempty"`
	Protocol         string          `json:"protocol,omitempty"`
	IntervalMs       int             `json:"interval_ms,omitempty"`
	Limit            int             `json:"limit,omitempty"`
	Passthrough      bool            `json:"passthrough,omitempty"`
	TimeoutSeconds   int             `json:"timeout_seconds,omitempty"`
}

// ReplayRunItem records the execution result of one scenario during a replay run.
type ReplayRunItem struct {
	ScenarioID       string  `json:"scenario_id"`
	SeqNo            int     `json:"seq_no"`
	Name             string  `json:"name"`
	Provider         string  `json:"provider"`
	Protocol         string  `json:"protocol"`
	Method           string  `json:"method"`
	Endpoint         string  `json:"endpoint"`
	ExpectedStatus   int     `json:"expected_status"`
	ActualStatus     int     `json:"actual_status"`
	ExpectedFormat   string  `json:"expected_format"`
	ActualFormat     string  `json:"actual_format"`
	ExpectedFrames   int     `json:"expected_frames,omitempty"`
	ActualFrames     int     `json:"actual_frames,omitempty"`
	Passed           bool    `json:"passed"`
	DurationMs       float64 `json:"duration_ms"`
	Error            string  `json:"error,omitempty"`
	ResponsePreview  string            `json:"response_preview,omitempty"`
	AssertionSummary string            `json:"assertion_summary,omitempty"`
	AssertionResults []AssertionResult `json:"assertion_results,omitempty"`
}

// ReplayRun persists a complete headless replay test execution report.
type ReplayRun struct {
	ID                 string          `json:"id"`
	Suite              string          `json:"suite"`
	ScenarioIDs        []string        `json:"scenario_ids,omitempty"`
	TargetEndpointID   string          `json:"target_endpoint_id,omitempty"`
	TargetEndpointName string          `json:"target_endpoint_name,omitempty"`
	TargetBaseURL      string          `json:"target_base_url"`
	MockBaseURL        string          `json:"mock_base_url,omitempty"`
	UseMockServer      bool            `json:"use_mock_server,omitempty"`
	ModelOverride      string          `json:"model_override,omitempty"`
	ProtocolFilter     string          `json:"protocol_filter,omitempty"`
	IntervalMs         int             `json:"interval_ms"`
	Status             string          `json:"status"` // "running" | "completed" | "failed"
	Total              int             `json:"total"`
	Passed             int             `json:"passed"`
	Failed             int             `json:"failed"`
	DurationMs         float64         `json:"duration_ms"`
	StartedAt          string          `json:"started_at"`
	FinishedAt         string          `json:"finished_at,omitempty"`
	Items              []ReplayRunItem `json:"items"`
}

// StudioEndpoint represents a managed upstream LLM inference endpoint (for recording)
// or system-under-test gateway endpoint (for regression replay).
type StudioEndpoint struct {
	ID               string            `json:"id"`
	Name             string            `json:"name"`
	Kind             string            `json:"kind"` // "upstream" | "target"
	Provider         string            `json:"provider,omitempty"`
	BaseURL          string            `json:"base_url"`
	APIKey           string            `json:"api_key,omitempty"`
	HasAPIKey        bool              `json:"has_api_key"`
	APIKeyMasked     string            `json:"api_key_masked,omitempty"`
	DefaultModel     string            `json:"default_model,omitempty"`
	PathMode         string            `json:"path_mode,omitempty"` // "recorded" | "standard_v1"
	Headers          map[string]string `json:"headers,omitempty"`
	IsDefault        bool              `json:"is_default"`
	LastCheckStatus  string            `json:"last_check_status,omitempty"` // "ok" | "error" | ""
	LastCheckLatency float64           `json:"last_check_latency_ms,omitempty"`
	LastCheckDetail  string            `json:"last_check_detail,omitempty"`
	LastCheckedAt    string            `json:"last_checked_at,omitempty"`
	CreatedAt        string            `json:"created_at"`
	UpdatedAt        string            `json:"updated_at"`
}

// NormalizeEndpointKind maps endpoint kind aliases to canonical "upstream" or "target".
func NormalizeEndpointKind(k string) string {
	switch strings.ToLower(strings.TrimSpace(k)) {
	case "upstream", "record", "provider", "llm", "inference":
		return EndpointKindUpstream
	case "target", "sut", "gateway", "test", "under_test":
		return EndpointKindTarget
	default:
		return ""
	}
}

// NormalizePathMode maps path rewrite mode values to "recorded" or "standard_v1".
func NormalizePathMode(m string) string {
	switch strings.ToLower(strings.TrimSpace(m)) {
	case "standard_v1", "standard", "v1":
		return PathModeStandardV1
	default:
		return PathModeRecorded
	}
}

// MaskSecret redacts a secret token for safe API/UI display without leaking full credentials.
func MaskSecret(secret string) string {
	s := strings.TrimSpace(secret)
	if s == "" {
		return ""
	}
	if len(s) <= 8 {
		return "****"
	}
	return s[:4] + "..." + s[len(s)-4:]
}

// Sanitize returns a copy of ep safe for JSON responses (raw APIKey stripped, masked preview populated).
func (ep StudioEndpoint) Sanitize() StudioEndpoint {
	out := ep
	rawKey := strings.TrimSpace(ep.APIKey)
	out.HasAPIKey = rawKey != ""
	out.APIKeyMasked = MaskSecret(rawKey)
	out.APIKey = ""
	if len(ep.Headers) > 0 {
		out.Headers = make(map[string]string, len(ep.Headers))
		for k, v := range ep.Headers {
			out.Headers[k] = v
		}
	}
	return out
}

// ImportReport summarizes an execution of legacy .http / cassette / openapi ingestion.
type ImportReport struct {
	TotalImported int            `json:"total_imported"`
	SuitesCreated int            `json:"suites_created"`
	BySuite       map[string]int `json:"by_suite"`
	ByProvider    map[string]int `json:"by_provider"`
	ByProtocol    map[string]int `json:"by_protocol"`
	Warnings      []string       `json:"warnings,omitempty"`
	DurationMs    float64        `json:"duration_ms"`
}
