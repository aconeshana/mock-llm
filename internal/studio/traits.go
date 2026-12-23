package studio

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"gateway/mock-llm/internal/cassette"
	"gateway/mock-llm/internal/sse"
)

// DetectAndEnrichTraits analyzes request payload, response JSON/SSE frames, and multi-turn interactions
// to populate HasTools, HasThinking, HasMultimodal, HasSSEFault, SSEFaultType, and readable response previews.
// Explicit user-supplied true flags are preserved (additive enrichment).
func DetectAndEnrichTraits(sc *Scenario) {
	if sc == nil {
		return
	}

	reqBodyMap := decodeJSONObject(sc.Request.BodyJSON)
	if len(reqBodyMap) > 0 {
		if sc.Model == "" {
			if m, _ := reqBodyMap["model"].(string); m != "" {
				sc.Model = m
			}
		}
		if tools := extractToolNamesFromBody(reqBodyMap); len(tools) > 0 {
			sc.HasTools = true
			sc.ToolNames = mergeUniqueStrings(sc.ToolNames, tools)
		}
		if thinkType := detectThinkingFromRequest(reqBodyMap); thinkType != "" {
			sc.HasThinking = true
			if sc.ThinkingType == "" {
				sc.ThinkingType = thinkType
			}
		}
		if detectMultimodalFromBytes(sc.Request.BodyJSON) {
			sc.HasMultimodal = true
		}
	}

	if strings.Contains(strings.ToLower(sc.CassetteID), "s6_multimodal") ||
		strings.Contains(strings.ToLower(sc.CaseID), "image") ||
		strings.Contains(strings.ToLower(sc.CaseID), "vision") ||
		strings.Contains(strings.ToLower(sc.CaseID), "multimodal") {
		sc.HasMultimodal = true
	}

	// Inspect response JSON or SSE frames to extract readable preview + traits.
	if len(sc.Response.SSEFrames) > 0 {
		for i := range sc.Response.SSEFrames {
			f := &sc.Response.SSEFrames[i]
			f.IsUsage = cassette.IsRealUsageFrame(f.Event, f.Data)
		}
		sc.Response.FrameCount = len(sc.Response.SSEFrames)
		text, thinking, toolCalls, hasStreamErr := summarizeSSEFrames(sc.Response.SSEFrames)
		if sc.Response.TextPreview == "" {
			sc.Response.TextPreview = truncatePreview(text, 280)
		}
		if sc.Response.ThinkingPreview == "" {
			sc.Response.ThinkingPreview = truncatePreview(thinking, 280)
		}
		if len(toolCalls) > 0 {
			sc.HasTools = true
			sc.ToolNames = mergeUniqueStrings(sc.ToolNames, toolCalls)
			sc.Response.ToolCallsPreview = mergeUniqueStrings(sc.Response.ToolCallsPreview, toolCalls)
		}
		if thinking != "" {
			sc.HasThinking = true
			if sc.ThinkingType == "" {
				sc.ThinkingType = "response_reasoning"
			}
		}
		if hasStreamErr {
			sc.HasSSEFault = true
			if sc.SSEFaultType == "" {
				sc.SSEFaultType = "stream_error"
			}
		}
	} else if len(sc.Response.JSONBody) > 0 {
		text, thinking, toolCalls := summarizeJSONResponse(sc.Response.JSONBody)
		if sc.Response.TextPreview == "" {
			sc.Response.TextPreview = truncatePreview(text, 280)
		}
		if sc.Response.ThinkingPreview == "" {
			sc.Response.ThinkingPreview = truncatePreview(thinking, 280)
		}
		if len(toolCalls) > 0 {
			sc.HasTools = true
			sc.ToolNames = mergeUniqueStrings(sc.ToolNames, toolCalls)
			sc.Response.ToolCallsPreview = mergeUniqueStrings(sc.Response.ToolCallsPreview, toolCalls)
		}
		if thinking != "" {
			sc.HasThinking = true
			if sc.ThinkingType == "" {
				sc.ThinkingType = "response_reasoning"
			}
		}
	}

	// Also inspect multi-turn interactions so tools/thinking/errors across any turn are surfaced.
	for ti := range sc.Turns {
		turn := &sc.Turns[ti]
		for fi := range turn.Response.SSEFrames {
			f := &turn.Response.SSEFrames[fi]
			f.IsUsage = cassette.IsRealUsageFrame(f.Event, f.Data)
		}
		if turn.Request.ToolsCount > 0 || len(turn.Request.ToolNames) > 0 {
			sc.HasTools = true
			sc.ToolNames = mergeUniqueStrings(sc.ToolNames, turn.Request.ToolNames)
		}
		if turn.Request.ThinkingType != "" && turn.Request.ThinkingType != "disabled" {
			sc.HasThinking = true
			if sc.ThinkingType == "" {
				sc.ThinkingType = turn.Request.ThinkingType
			}
		}
		if len(turn.Response.SSEFrames) > 0 {
			_, th, tc, hasErr := summarizeSSEFrames(turn.Response.SSEFrames)
			if th != "" {
				sc.HasThinking = true
			}
			if len(tc) > 0 {
				sc.HasTools = true
				sc.ToolNames = mergeUniqueStrings(sc.ToolNames, tc)
			}
			if hasErr {
				sc.HasSSEFault = true
				if sc.SSEFaultType == "" {
					sc.SSEFaultType = "stream_error"
				}
			}
		}
	}

	// Inspect synthetic mock scenario directives for SSE faults / slicing.
	if ms := strings.ToLower(strings.TrimSpace(sc.Request.MockScenario)); ms != "" {
		if strings.HasPrefix(ms, "sse_") {
			sc.HasSSEFault = true
			if sc.SSEFaultType == "" {
				sc.SSEFaultType = ms
			}
		} else if strings.HasPrefix(ms, "http_") || ms == "prompt_too_long" || ms == "corrupt_json" || ms == "timeout_headers" {
			sc.HasSSEFault = true
			if sc.SSEFaultType == "" {
				sc.SSEFaultType = ms
			}
		}
		if strings.Contains(ms, "tool") {
			sc.HasTools = true
		}
		if strings.Contains(ms, "thinking") {
			sc.HasThinking = true
		}
	}

	if sc.SourceType == SourceSynthetic && strings.EqualFold(strings.TrimSpace(sc.SSEFaultType), "sse_tcp_reset") {
		sc.Response.Status = 0
	}

	if sc.Response.Status >= 400 && sc.WireFormat == cassette.FormatSSE {
		sc.HasSSEFault = true
		if sc.SSEFaultType == "" {
			sc.SSEFaultType = fmt.Sprintf("http_%d", sc.Response.Status)
		}
	}

	if strings.TrimSpace(sc.Category) == "" {
		sc.Category = inferScenarioCategory(sc)
	}
	sc.GroupKey, sc.GroupTitle = ResolveScenarioGroup(sc)
	if strings.TrimSpace(sc.VendorOnly) == "" {
		sc.VendorOnly = inferScenarioVendorOnly(sc)
	}
	if strings.TrimSpace(sc.Note) == "" {
		sc.Note = inferKnownBoundaryNote(sc)
	}
	if sc.NegativeSpec == nil {
		sc.NegativeSpec = inferNegativeSpec(sc)
	} else {
		if norm := NormalizeNegativeAction(sc.NegativeSpec.Action); norm != "" {
			sc.NegativeSpec.Action = norm
		}
	}
	if sc.Category == CatThinking {
		sc.ThinkingSpec = inferThinkingSpec(sc)
	} else {
		sc.ThinkingSpec = nil
	}
}

func inferScenarioCategory(sc *Scenario) string {
	if sc.SourceType == SourceSynthetic || strings.EqualFold(sc.Suite, "synthetic-sse-faults") {
		return CatSSEFaults
	}
	if cid := strings.ToLower(strings.TrimSpace(sc.CassetteID)); cid != "" {
		parts := strings.Split(cid, "/")
		stem := parts[len(parts)-1]
		for _, cat := range CanonicalCategories {
			if stem == cat {
				return cat
			}
		}
	}
	upperCase := strings.ToUpper(strings.TrimSpace(sc.CaseID))
	switch {
	case strings.HasPrefix(upperCase, "S1-"):
		return CatBasic
	case strings.HasPrefix(upperCase, "S2-"):
		return CatThinking
	case strings.HasPrefix(upperCase, "S3-"):
		return CatTools
	case strings.HasPrefix(upperCase, "S4-"):
		return CatLimitsStructured
	case strings.HasPrefix(upperCase, "S5-"):
		return CatCache
	case strings.HasPrefix(upperCase, "S6-"):
		return CatMultimodal
	case strings.HasPrefix(upperCase, "S7-"):
		return CatErrorsEdge
	case strings.HasPrefix(upperCase, "S8-"):
		return CatAuxiliary
	}
	lowerPath := strings.ToLower(sc.Request.Path)
	if strings.Contains(lowerPath, "/models") ||
		strings.HasSuffix(lowerPath, "/completions") ||
		strings.Contains(lowerPath, "count_tokens") ||
		strings.Contains(lowerPath, "/tokenization") ||
		strings.Contains(lowerPath, "/bots/") ||
		strings.Contains(string(sc.Request.BodyJSON), `"web_search"`) {
		return CatAuxiliary
	}
	if sc.Response.Status >= 400 || sc.Response.Status == 0 {
		return CatErrorsEdge
	}
	if sc.HasMultimodal {
		return CatMultimodal
	}
	if sc.HasTools {
		return CatTools
	}
	if sc.HasThinking {
		return CatThinking
	}
	return CatBasic
}

func inferScenarioVendorOnly(sc *Scenario) string {
	lowerProv := strings.ToLower(strings.TrimSpace(sc.Provider))
	lowerSuite := strings.ToLower(strings.TrimSpace(sc.Suite))
	cid := strings.TrimSpace(sc.CaseID)

	if lowerProv == "volcanoengine" || lowerProv == "volcengine-ark" || lowerSuite == "volcengine-ark" {
		if sc.Protocol != ProtoMessage {
			switch cid {
			case "S2-02a_thinking_disabled_sync",
				"S2-02b_thinking_disabled_stream",
				"S2-02b_thinking_enabled_stream",
				"S2-02c_thinking_enabled_stream":
				return "doubao"
			}
		}
		switch cid {
		case "S4-05b_r3_get_response",
			"S7-06c_valid_x_api_key_auth",
			"S8-03_tokenization",
			"S8-05a_bot_sync",
			"S8-05b_bot_stream",
			"S8-06_responses_web_search_stream":
			return "doubao"
		}
		lowerPath := strings.ToLower(sc.Request.Path)
		if strings.Contains(lowerPath, "/bots/") || strings.Contains(lowerPath, "/tokenization") {
			return "doubao"
		}
	}

	if lowerProv == "sglang" || strings.HasPrefix(lowerSuite, "sglang") {
		lowerCID := strings.ToLower(cid)
		if strings.Contains(lowerCID, "ctk") ||
			strings.Contains(string(sc.Request.BodyJSON), `"chat_template_kwargs"`) ||
			cid == "S4-05b_multi_choice_n2" {
			return "sglang"
		}
	}
	return ""
}

// inferKnownBoundaryNote populates concise investigation notes for known upstream capability-boundary scenarios
// where a syntactically valid request triggers an expected engine-specific divergence (e.g. 400 on one vendor vs 200 on another).
func inferKnownBoundaryNote(sc *Scenario) string {
	if sc == nil {
		return ""
	}
	cid := strings.TrimSpace(sc.CaseID)
	suite := strings.ToLower(strings.TrimSpace(sc.Suite))
	status := sc.Response.Status

	switch cid {
	case "S2-02e_output_config_effort_none":
		if strings.HasPrefix(suite, "sglang") && status == 400 {
			return `Anthropic 官方规范中 output_config.effort 枚举不含 "none"（关闭思考应传 thinking.type="disabled"）；SGLang 严格按枚举校验返回 400，火山方舟兼容返回 200 但静默失效仍输出思考。`
		}
		if suite == "volcengine-ark" && status == 200 {
			return `Anthropic 官方规范中 output_config.effort 枚举不含 "none"；火山方舟虽放行返回 200 SSE，但实测静默忽略 "none" 仍产出完整思考内容（SGLang 严格校验返回 400）。`
		}
	case "S2-03_ctk_probe":
		if suite == "sglang-worker" && sc.Protocol == ProtoMessage {
			return `直连 sgl-worker 的 Anthropic /v1/messages 接口忽略 chat_template_kwargs.thinking=false，实测静默失效仍输出思考块（sgl-router 三协议及 Worker Chat/Responses 均生效关闭）。`
		}
	case "S2-03c_ctk_enable_thinking_false":
		if strings.HasPrefix(suite, "sglang") {
			return `DeepSeek-V4 的 Jinja 模板仅识别 thinking 键而不识别 Qwen/GLM 风格的 enable_thinking，因此 SGLang 返回 200 但静默失效仍产出思考内容。`
		}
	case "S2-02_effort_xhigh_stream":
		if suite == "volcengine-ark" && sc.Protocol == ProtoResponses {
			return `超高强度推理（xhigh）触发深度思考（1,551 字），在思考阶段触及 max_output_tokens=512 上限，尾帧以 response.incomplete (length) 正常截断收尾。`
		}
	case "S7-03b_invalid_temperature_stream":
		if strings.HasPrefix(suite, "sglang") && sc.Protocol == ProtoMessage && status == 200 {
			return `SGLang 的 Anthropic /v1/messages 流式接口未拦截越界 temperature=99.0，直接进行高熵采样并在思考阶段触达 max_tokens=32（火山方舟严格校验返回 400）。`
		}
	case "S4-05b_r2_previous_response_id":
		if strings.HasPrefix(suite, "sglang") && status == 400 {
			return "请求传入 previous_response_id 引用上一轮响应，但 SGLang 默认无状态（PD 分离模式不支持服务端会话存储）因此返回 400；火山方舟支持服务端会话存储返回 200。"
		}
	case "S6-04b_tool_output_image":
		if suite == "sglang-router" && status == 400 {
			return "Responses 协议在 function_call_output 工具输出中内嵌 input_image 图片块，sgl-router 路由层 Schema 校验拒绝并返回 400（直连 sgl-worker 与火山方舟均支持并返回 200）。"
		}
	case "S4-05_sampling_logprobs":
		if suite == "volcengine-ark" && status == 400 {
			return "请求开启 logprobs=true 与 top_logprobs=2，豆包 Seed 推理模型不支持对数概率参数（logprobs / top_logprobs / logit_bias / n>1）返回 400（SGLang DeepSeek 支持并返回 200）。"
		}
	case "S8-01b_get_model":
		if suite == "sglang-worker" && status == 200 {
			return "单模型详情接口 GET /v1/models/{id} 在直连 sgl-worker 上已实现并返回 200（sgl-router 与火山方舟未实现该接口）。"
		}
	case "S6-02a_image_url_sync", "S6-02b_image_url_stream":
		if strings.HasPrefix(suite, "sglang") {
			if status == 400 {
				return "私有 GPU 集群无公网出网权限且 SGLang 内置 SSRF 防护拦截内网图片 URL 返回 400（同图 Base64 S6-01 与火山方舟公网拉图均返回 200）。"
			}
			return "私有 GPU 集群无公网出网且 SSRF 防护拦截内网图片 URL：直连 sgl-worker 先返回 200 SSE 再在流中途吐出错误帧（sgl-router 为流前 400，火山方舟为正常 200）。"
		}
	case "S4-04e_json_schema_default_think_stream":
		if suite == "sglang-worker" && sc.Protocol == ProtoResponses {
			return `默认开启思考且 max_output_tokens=384 时推理消耗 380 tokens，受语法约束吐出 {"ok":true 后以 response.incomplete (max_output_tokens) 正常截断收尾。`
		}
	}
	return ""
}

// inferNegativeSpec derives structured parameter-mutation metadata (多传/漏传/错传 + 字段 + 实际值 + 错误性质)
// for intentionally designed negative & tolerance probe scenarios (s7_errors_edge & S6-03_image_url_404).
func inferNegativeSpec(sc *Scenario) *NegativeSpec {
	if sc == nil {
		return nil
	}
	cid := strings.TrimSpace(sc.CaseID)
	lowerCID := strings.ToLower(cid)
	body := decodeJSONObject(sc.Request.BodyJSON)

	// S6-03_image_url_404 lives in s6_multimodal as an explicit negative image-download test.
	if strings.HasPrefix(cid, "S6-03") {
		field, imgURL := extractFirstImageURL(body, sc.Protocol)
		if field == "" {
			field = "image_url"
		}
		return &NegativeSpec{
			Action:    NegActionInvalid,
			Field:     field,
			Value:     imgURL,
			Violation: "不可达 404 图片链接",
		}
	}

	if sc.Category != CatErrorsEdge {
		return nil
	}
	// S7-06c_valid_x_api_key_auth is a positive auth compatibility check, not a negative mutation.
	if cid == "S7-06c_valid_x_api_key_auth" {
		return nil
	}

	switch {
	case strings.Contains(lowerCID, "context_overflow"):
		field, val := "max_tokens", ""
		for _, k := range []string{"max_output_tokens", "max_completion_tokens", "max_tokens"} {
			if raw, ok := body[k]; ok {
				field = k
				val = formatJSONScalar(raw)
				break
			}
		}
		viol := "超上限"
		if strings.EqualFold(sc.Suite, "volcengine-ark") {
			viol = "超上限 (>131072)"
		} else if strings.HasPrefix(strings.ToLower(sc.Suite), "sglang") {
			viol = "超上限 (>272000)"
		}
		return &NegativeSpec{
			Action:    NegActionInvalid,
			Field:     field,
			Value:     val,
			Violation: viol,
		}

	case strings.Contains(lowerCID, "nonexistent_model"):
		val := ""
		if m, ok := body["model"].(string); ok && m != "" {
			val = fmt.Sprintf("%q", m)
		} else if sc.Model != "" {
			val = fmt.Sprintf("%q", sc.Model)
		}
		return &NegativeSpec{
			Action:    NegActionInvalid,
			Field:     "model",
			Value:     val,
			Violation: "不存在模型名",
		}

	case strings.Contains(lowerCID, "invalid_temperature"):
		val := formatJSONScalar(body["temperature"])
		return &NegativeSpec{
			Action:    NegActionInvalid,
			Field:     "temperature",
			Value:     val,
			Violation: "越界超上限 (>2)",
		}

	case strings.Contains(lowerCID, "invalid_thinking_type"):
		val := ""
		if th, ok := body["thinking"].(map[string]any); ok {
			if typ, _ := th["type"].(string); typ != "" {
				val = fmt.Sprintf("%q", typ)
			}
		}
		return &NegativeSpec{
			Action:    NegActionInvalid,
			Field:     "thinking.type",
			Value:     val,
			Violation: "非法枚举",
		}

	case strings.Contains(lowerCID, "invalid_reasoning_effort"):
		field := "reasoning_effort"
		val := ""
		if rs, ok := body["reasoning"].(map[string]any); ok {
			if ef, _ := rs["effort"].(string); ef != "" {
				field = "reasoning.effort"
				val = fmt.Sprintf("%q", ef)
			}
		}
		if val == "" {
			if ef, _ := body["reasoning_effort"].(string); ef != "" {
				val = fmt.Sprintf("%q", ef)
			}
		}
		return &NegativeSpec{
			Action:    NegActionInvalid,
			Field:     field,
			Value:     val,
			Violation: "非法枚举",
		}

	case strings.Contains(lowerCID, "missing_max_tokens"):
		return &NegativeSpec{
			Action:    NegActionMissing,
			Field:     "max_tokens",
			Violation: "必填字段缺失",
		}

	case strings.Contains(lowerCID, "missing_required_input"):
		return &NegativeSpec{
			Action:    NegActionMissing,
			Field:     "input",
			Violation: "必填字段缺失",
		}

	case strings.Contains(lowerCID, "missing_required_messages"):
		return &NegativeSpec{
			Action:    NegActionMissing,
			Field:     "messages",
			Violation: "必填字段缺失",
		}

	case strings.Contains(lowerCID, "empty_input"):
		return &NegativeSpec{
			Action:    NegActionInvalid,
			Field:     "input",
			Value:     "[]",
			Violation: "空数组",
		}

	case strings.Contains(lowerCID, "empty_messages"):
		return &NegativeSpec{
			Action:    NegActionInvalid,
			Field:     "messages",
			Value:     "[]",
			Violation: "空数组",
		}

	case strings.Contains(lowerCID, "orphan_function_call_output"):
		return &NegativeSpec{
			Action:    NegActionInvalid,
			Field:     "input[0].type",
			Value:     `"function_call_output"`,
			Violation: "孤立工具输出（无前置 function_call）",
		}

	case strings.Contains(lowerCID, "orphan_tool_result"):
		return &NegativeSpec{
			Action:    NegActionInvalid,
			Field:     "messages[0].content[0].type",
			Value:     `"tool_result"`,
			Violation: "孤立工具结果（无前置 tool_use）",
		}

	case strings.Contains(lowerCID, "orphan_tool_message"):
		return &NegativeSpec{
			Action:    NegActionInvalid,
			Field:     "messages[0].role",
			Value:     `"tool"`,
			Violation: "孤立工具结果（无前置 tool_calls）",
		}

	case strings.Contains(lowerCID, "malformed_json"):
		val := truncatePreview(sc.Request.RawBody, 48)
		if val == "" {
			val = "{... (截断)"
		}
		return &NegativeSpec{
			Action:    NegActionInvalid,
			Field:     "Request Body",
			Value:     val,
			Violation: "截断畸形 JSON",
		}

	case strings.Contains(lowerCID, "wrong_method_get"):
		m := sc.Request.Method
		if m == "" {
			m = "GET"
		}
		return &NegativeSpec{
			Action:    NegActionInvalid,
			Field:     "HTTP Method",
			Value:     m,
			Violation: "非法请求方法（接口仅支持 POST）",
		}

	case strings.Contains(lowerCID, "wrong_content_type"):
		ct := lookupHeaderCI(sc.Request.Headers, "Content-Type")
		if ct == "" {
			ct = "text/plain"
		}
		return &NegativeSpec{
			Action:    NegActionInvalid,
			Field:     "Header: Content-Type",
			Value:     fmt.Sprintf("%q", ct),
			Violation: "错误媒体类型（非 application/json）",
		}

	case strings.Contains(lowerCID, "no_auth_header"):
		field := "Header: Authorization"
		if sc.Protocol == ProtoMessage {
			field = "Header: x-api-key / Authorization"
		}
		return &NegativeSpec{
			Action:    NegActionMissing,
			Field:     field,
			Violation: "缺失鉴权请求头",
		}

	case strings.Contains(lowerCID, "missing_anthropic_version"):
		return &NegativeSpec{
			Action:    NegActionMissing,
			Field:     "Header: anthropic-version",
			Violation: "缺失协议版本头",
		}

	case strings.Contains(lowerCID, "invalid_x_api_key") || strings.Contains(lowerCID, "dummy_x_api_key"):
		val := lookupHeaderCI(sc.Request.Headers, "x-api-key")
		if val == "" {
			val = "sk-ant-invalid-probe-token"
		}
		return &NegativeSpec{
			Action:    NegActionInvalid,
			Field:     "Header: x-api-key",
			Value:     fmt.Sprintf("%q", val),
			Violation: "伪造/无效鉴权令牌",
		}

	case strings.Contains(lowerCID, "invalid_auth_header") || strings.Contains(lowerCID, "dummy_bearer_auth"):
		val := lookupHeaderCI(sc.Request.Headers, "Authorization")
		if val == "" {
			val = "Bearer sk-invalid-probe-token"
		}
		return &NegativeSpec{
			Action:    NegActionInvalid,
			Field:     "Header: Authorization",
			Value:     fmt.Sprintf("%q", val),
			Violation: "伪造/无效鉴权令牌",
		}

	case strings.Contains(lowerCID, "unknown_top_field"):
		field, val := findUnknownTopField(body)
		if field == "" {
			field = "unknown_probe_field"
		}
		return &NegativeSpec{
			Action:    NegActionExtra,
			Field:     field,
			Value:     val,
			Violation: "未知顶层扩展字段",
		}

	case strings.Contains(lowerCID, "cross_proto_thinking_field"):
		val := formatJSONScalar(body["thinking"])
		if val == "" {
			val = `{"type":"disabled"}`
		}
		return &NegativeSpec{
			Action:    NegActionExtra,
			Field:     "thinking",
			Value:     val,
			Violation: "跨协议非标字段（Anthropic 字段）",
		}

	case strings.Contains(lowerCID, "cross_proto_ctk"):
		val := formatJSONScalar(body["chat_template_kwargs"])
		if val == "" {
			val = `{"thinking":false}`
		}
		return &NegativeSpec{
			Action:    NegActionExtra,
			Field:     "chat_template_kwargs",
			Value:     val,
			Violation: "跨协议非标字段（SGLang 模板字段）",
		}
	}

	// Generic fallback for future user-recorded scenarios placed in s7_errors_edge.
	if sc.Request.Method != "" && sc.Request.Method != "POST" {
		return &NegativeSpec{
			Action:    NegActionInvalid,
			Field:     "HTTP Method",
			Value:     sc.Request.Method,
			Violation: "非法请求方法",
		}
	}
	if sc.Request.RawBody != "" && len(sc.Request.BodyJSON) == 0 {
		return &NegativeSpec{
			Action:    NegActionInvalid,
			Field:     "Request Body",
			Value:     truncatePreview(sc.Request.RawBody, 48),
			Violation: "畸形请求体",
		}
	}
	if ct := lookupHeaderCI(sc.Request.Headers, "Content-Type"); ct != "" && !strings.Contains(strings.ToLower(ct), "json") {
		return &NegativeSpec{
			Action:    NegActionInvalid,
			Field:     "Header: Content-Type",
			Value:     fmt.Sprintf("%q", ct),
			Violation: "错误媒体类型",
		}
	}
	return nil
}

// inferThinkingSpec classifies a Deep Thinking (s2_thinking) scenario across 4 orthogonal
// closed-enum dimensions derived deterministically from its actual request & response payloads.
func inferThinkingSpec(sc *Scenario) *ThinkingSpec {
	if sc == nil {
		return nil
	}
	body := decodeJSONObject(sc.Request.BodyJSON)
	lowerCID := strings.ToLower(strings.TrimSpace(sc.CaseID))

	intent := ThinkIntentDefault
	mech := ThinkMechNone
	level := ThinkLevelDefault

	switch {
	case hasCTKKey(body, "enable_thinking"):
		mech = ThinkMechCTKQwenGLM
		if v, _ := ctkBool(body, "enable_thinking"); v {
			intent = ThinkIntentEnable
			level = ThinkLevelOn
		} else {
			intent = ThinkIntentDisable
			level = ThinkLevelOff
		}
	case hasCTKKey(body, "thinking"):
		mech = ThinkMechCTKDeepSeek
		if v, _ := ctkBool(body, "thinking"); v {
			intent = ThinkIntentEnable
			level = ThinkLevelOn
		} else {
			intent = ThinkIntentDisable
			level = ThinkLevelOff
		}
	case hasMapKey(body, "thinking"):
		mech = ThinkMechThinkingObj
		th, _ := body["thinking"].(map[string]any)
		typ := strings.ToLower(strings.TrimSpace(asString(th["type"])))
		switch typ {
		case "disabled":
			intent = ThinkIntentDisable
			level = ThinkLevelOff
		case "adaptive":
			intent = ThinkIntentEnable
			level = ThinkLevelAdaptive
		default:
			intent = ThinkIntentEnable
			if bt, ok := th["budget_tokens"].(float64); ok && bt > 0 {
				level = ThinkLevelBudget
			} else {
				level = ThinkLevelOn
			}
		}
	case extractEffortValue(body) != "":
		mech = ThinkMechEffortParam
		ef := strings.ToLower(strings.TrimSpace(extractEffortValue(body)))
		switch ef {
		case "none":
			intent = ThinkIntentDisable
			level = ThinkLevelOff
		case "minimal":
			intent = ThinkIntentEffort
			level = ThinkLevelMinimal
		case "low":
			intent = ThinkIntentEffort
			level = ThinkLevelLow
		case "medium":
			intent = ThinkIntentEffort
			level = ThinkLevelMedium
		case "high":
			intent = ThinkIntentEffort
			level = ThinkLevelHigh
		case "xhigh", "max":
			intent = ThinkIntentEffort
			level = ThinkLevelXHigh
		default:
			intent = ThinkIntentEffort
			level = ef
		}
	case strings.Contains(lowerCID, "history") || hasMultiTurnAssistant(body):
		intent = ThinkIntentHistory
		mech = ThinkMechHistoryTurn
		switch {
		case strings.Contains(lowerCID, "no_sig") || strings.Contains(lowerCID, "missing_signature"):
			level = ThinkLevelNoSig
		case strings.Contains(lowerCID, "without_"):
			level = ThinkLevelOmitted
		default:
			level = ThinkLevelWithSig
		}
	}

	// Objective observed effect from the actual recorded upstream response.
	hasThinkOut := strings.TrimSpace(sc.Response.ThinkingPreview) != ""
	var effect string
	switch {
	case sc.Response.Status >= 400 || sc.Response.Status == 0:
		effect = ThinkEffectRejected
	case intent == ThinkIntentDisable && hasThinkOut:
		effect = ThinkEffectSilentNoop
	case hasThinkOut:
		effect = ThinkEffectThought
	default:
		effect = ThinkEffectSuppressed
	}

	return &ThinkingSpec{
		Intent:    intent,
		Mechanism: mech,
		Level:     level,
		Effect:    effect,
	}
}

func hasMapKey(body map[string]any, key string) bool {
	if body == nil {
		return false
	}
	_, ok := body[key].(map[string]any)
	return ok
}

func hasCTKKey(body map[string]any, key string) bool {
	if body == nil {
		return false
	}
	ctk, ok := body["chat_template_kwargs"].(map[string]any)
	if !ok {
		return false
	}
	_, exists := ctk[key]
	return exists
}

func ctkBool(body map[string]any, key string) (bool, bool) {
	if body == nil {
		return false, false
	}
	ctk, ok := body["chat_template_kwargs"].(map[string]any)
	if !ok {
		return false, false
	}
	v, ok := ctk[key].(bool)
	return v, ok
}

func extractEffortValue(body map[string]any) string {
	if body == nil {
		return ""
	}
	if re, _ := body["reasoning_effort"].(string); strings.TrimSpace(re) != "" {
		return re
	}
	if rs, ok := body["reasoning"].(map[string]any); ok {
		if ef, _ := rs["effort"].(string); strings.TrimSpace(ef) != "" {
			return ef
		}
	}
	if oc, ok := body["output_config"].(map[string]any); ok {
		if ef, _ := oc["effort"].(string); strings.TrimSpace(ef) != "" {
			return ef
		}
	}
	return ""
}

func hasMultiTurnAssistant(body map[string]any) bool {
	if body == nil {
		return false
	}
	if msgs, ok := body["messages"].([]any); ok && len(msgs) > 1 {
		for _, m := range msgs {
			if mm, ok := m.(map[string]any); ok && asString(mm["role"]) == "assistant" {
				return true
			}
		}
	}
	if inp, ok := body["input"].([]any); ok && len(inp) > 1 {
		for _, it := range inp {
			if im, ok := it.(map[string]any); ok {
				if asString(im["role"]) == "assistant" || asString(im["type"]) == "reasoning" {
					return true
				}
			}
		}
	}
	return false
}

func asString(v any) string {
	s, _ := v.(string)
	return s
}

func extractFirstImageURL(body map[string]any, proto string) (string, string) {
	if body == nil {
		return "", ""
	}
	if msgs, ok := body["messages"].([]any); ok {
		for _, m := range msgs {
			mm, _ := m.(map[string]any)
			parts, _ := mm["content"].([]any)
			for _, p := range parts {
				pm, _ := p.(map[string]any)
				if iu, ok := pm["image_url"].(map[string]any); ok {
					if u, _ := iu["url"].(string); u != "" {
						return "image_url.url", u
					}
				}
				if src, ok := pm["source"].(map[string]any); ok {
					if u, _ := src["url"].(string); u != "" {
						return "image.source.url", u
					}
				}
			}
		}
	}
	if inp, ok := body["input"].([]any); ok {
		for _, item := range inp {
			im, _ := item.(map[string]any)
			parts, _ := im["content"].([]any)
			for _, p := range parts {
				pm, _ := p.(map[string]any)
				if u, _ := pm["image_url"].(string); u != "" {
					return "input_image.image_url", u
				}
			}
		}
	}
	if proto == ProtoMessage {
		return "image.source.url", ""
	}
	if proto == ProtoResponses {
		return "input_image.image_url", ""
	}
	return "image_url.url", ""
}

func findUnknownTopField(body map[string]any) (string, string) {
	if len(body) == 0 {
		return "", ""
	}
	known := map[string]bool{
		"model": true, "stream": true, "max_tokens": true, "max_output_tokens": true,
		"max_completion_tokens": true, "messages": true, "input": true, "system": true,
		"instructions": true, "temperature": true, "top_p": true, "tools": true,
		"tool_choice": true, "thinking": true, "reasoning": true, "reasoning_effort": true,
	}
	var extras []string
	for k := range body {
		if !known[k] {
			extras = append(extras, k)
		}
	}
	sort.Strings(extras)
	if len(extras) == 0 {
		return "", ""
	}
	k := extras[0]
	return k, formatJSONScalar(body[k])
}

func formatJSONScalar(v any) string {
	if v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return fmt.Sprintf("%q", x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	default:
		raw, err := json.Marshal(x)
		if err != nil {
			return fmt.Sprint(x)
		}
		return truncatePreview(string(raw), 56)
	}
}

func lookupHeaderCI(hdrs map[string]string, name string) string {
	for k, v := range hdrs {
		if strings.EqualFold(strings.TrimSpace(k), name) {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func decodeJSONObject(raw json.RawMessage) map[string]any {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(trimmed, &m); err != nil {
		return nil
	}
	return m
}

func extractToolNamesFromBody(body map[string]any) []string {
	var out []string
	rawTools, ok := body["tools"].([]any)
	if !ok {
		return nil
	}
	for _, item := range rawTools {
		tm, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if fn, ok := tm["function"].(map[string]any); ok {
			if name, _ := fn["name"].(string); name != "" {
				out = append(out, name)
				continue
			}
		}
		if name, _ := tm["name"].(string); name != "" {
			out = append(out, name)
			continue
		}
		if decls, ok := tm["functionDeclarations"].([]any); ok {
			for _, d := range decls {
				if dm, ok := d.(map[string]any); ok {
					if name, _ := dm["name"].(string); name != "" {
						out = append(out, name)
					}
				}
			}
		}
	}
	return out
}

func detectThinkingFromRequest(body map[string]any) string {
	if th, ok := body["thinking"].(map[string]any); ok {
		if typ, _ := th["type"].(string); typ != "" && typ != "disabled" {
			return typ
		}
	}
	if re, ok := body["reasoning_effort"].(string); ok && re != "" && re != "none" {
		return "reasoning_effort:" + re
	}
	if rs, ok := body["reasoning"].(map[string]any); ok {
		if ef, _ := rs["effort"].(string); ef != "" && ef != "none" {
			return "reasoning:" + ef
		}
		return "reasoning"
	}
	if oc, ok := body["output_config"].(map[string]any); ok {
		if ef, _ := oc["effort"].(string); ef != "" && ef != "none" {
			return "output_config:" + ef
		}
	}
	if eb, ok := body["enable_thinking"].(bool); ok && eb {
		return "enable_thinking"
	}
	if ctk, ok := body["chat_template_kwargs"].(map[string]any); ok {
		if eb, ok := ctk["enable_thinking"].(bool); ok && eb {
			return "chat_template_thinking"
		}
		if eb, ok := ctk["thinking"].(bool); ok && eb {
			return "chat_template_thinking"
		}
	}
	if gc, ok := body["generationConfig"].(map[string]any); ok {
		if _, ok := gc["thinkingConfig"]; ok {
			return "thinkingConfig"
		}
	}
	return ""
}

func detectMultimodalFromBytes(raw []byte) bool {
	if len(raw) == 0 {
		return false
	}
	s := string(raw)
	markers := []string{
		`"image_url"`,
		`"input_image"`,
		`"type":"image"`,
		`"type": "image"`,
		`"inlineData"`,
		`"inline_data"`,
		`"fileData"`,
		`"input_audio"`,
		`"video_url"`,
		`data:image/`,
	}
	for _, m := range markers {
		if strings.Contains(s, m) {
			return true
		}
	}
	return false
}

func summarizeSSEFrames(frames []sse.Frame) (text string, thinking string, toolCalls []string, hasErr bool) {
	var textBuf strings.Builder
	var thinkBuf strings.Builder
	seenTools := make(map[string]bool)

	for _, f := range frames {
		if f.Event == "error" || f.Event == "response.failed" {
			hasErr = true
		}
		if f.RawLine != "" && strings.Contains(f.RawLine, "BROKEN_JSON") {
			hasErr = true
		}
		data := strings.TrimSpace(f.Data)
		if data == "" || data == "[DONE]" {
			continue
		}
		if strings.Contains(data, "BROKEN_JSON") || strings.Contains(data, "overloaded_error") {
			hasErr = true
		}
		var obj map[string]any
		if err := json.Unmarshal([]byte(data), &obj); err != nil {
			continue
		}
		if typ, _ := obj["type"].(string); typ == "error" || typ == "response.failed" {
			hasErr = true
		}
		if _, ok := obj["error"]; ok {
			hasErr = true
		}

		// P1 OpenAI Chat Completions chunk
		if choices, ok := obj["choices"].([]any); ok {
			for _, ch := range choices {
				cm, _ := ch.(map[string]any)
				delta, _ := cm["delta"].(map[string]any)
				if delta == nil {
					continue
				}
				if c, _ := delta["content"].(string); c != "" {
					textBuf.WriteString(c)
				}
				if rc, _ := delta["reasoning_content"].(string); rc != "" {
					thinkBuf.WriteString(rc)
				}
				if tcs, ok := delta["tool_calls"].([]any); ok {
					for _, tc := range tcs {
						tcm, _ := tc.(map[string]any)
						if fn, ok := tcm["function"].(map[string]any); ok {
							if name, _ := fn["name"].(string); name != "" && !seenTools[name] {
								seenTools[name] = true
								toolCalls = append(toolCalls, name)
							}
						}
					}
				}
			}
		}

		// P2 OpenAI Responses stream events
		typ, _ := obj["type"].(string)
		switch typ {
		case "response.output_text.delta":
			if d, _ := obj["delta"].(string); d != "" {
				textBuf.WriteString(d)
			}
		case "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
			if d, _ := obj["delta"].(string); d != "" {
				thinkBuf.WriteString(d)
			}
		case "response.output_item.added", "response.output_item.done":
			if item, ok := obj["item"].(map[string]any); ok {
				if itType, _ := item["type"].(string); itType == "function_call" {
					if name, _ := item["name"].(string); name != "" && !seenTools[name] {
						seenTools[name] = true
						toolCalls = append(toolCalls, name)
					}
				}
			}
		// P3 Anthropic Messages stream events
		case "content_block_start":
			if cb, ok := obj["content_block"].(map[string]any); ok {
				if cbType, _ := cb["type"].(string); cbType == "tool_use" {
					if name, _ := cb["name"].(string); name != "" && !seenTools[name] {
						seenTools[name] = true
						toolCalls = append(toolCalls, name)
					}
				}
			}
		case "content_block_delta":
			if delta, ok := obj["delta"].(map[string]any); ok {
				dt, _ := delta["type"].(string)
				switch dt {
				case "text_delta":
					if t, _ := delta["text"].(string); t != "" {
						textBuf.WriteString(t)
					}
				case "thinking_delta":
					if t, _ := delta["thinking"].(string); t != "" {
						thinkBuf.WriteString(t)
					}
				}
			}
		}

		// P4 Gemini chunk
		if cands, ok := obj["candidates"].([]any); ok {
			t, th, tcs := extractGeminiCandidates(cands)
			textBuf.WriteString(t)
			thinkBuf.WriteString(th)
			for _, name := range tcs {
				if !seenTools[name] {
					seenTools[name] = true
					toolCalls = append(toolCalls, name)
				}
			}
		}
	}

	return strings.TrimSpace(textBuf.String()), strings.TrimSpace(thinkBuf.String()), toolCalls, hasErr
}

func summarizeJSONResponse(raw json.RawMessage) (text string, thinking string, toolCalls []string) {
	obj := decodeJSONObject(raw)
	if obj == nil {
		return "", "", nil
	}
	var textParts []string
	var thinkParts []string
	seenTools := make(map[string]bool)

	// P1 OpenAI Chat
	if choices, ok := obj["choices"].([]any); ok {
		for _, ch := range choices {
			cm, _ := ch.(map[string]any)
			if msg, ok := cm["message"].(map[string]any); ok {
				if c, _ := msg["content"].(string); c != "" {
					textParts = append(textParts, c)
				}
				if rc, _ := msg["reasoning_content"].(string); rc != "" {
					thinkParts = append(thinkParts, rc)
				}
				if tcs, ok := msg["tool_calls"].([]any); ok {
					for _, tc := range tcs {
						tcm, _ := tc.(map[string]any)
						if fn, ok := tcm["function"].(map[string]any); ok {
							if name, _ := fn["name"].(string); name != "" && !seenTools[name] {
								seenTools[name] = true
								toolCalls = append(toolCalls, name)
							}
						}
					}
				}
			}
			if t, _ := cm["text"].(string); t != "" {
				textParts = append(textParts, t)
			}
		}
	}

	// P2 OpenAI Responses
	if outArr, ok := obj["output"].([]any); ok {
		for _, item := range outArr {
			im, _ := item.(map[string]any)
			itType, _ := im["type"].(string)
			switch itType {
			case "function_call":
				if name, _ := im["name"].(string); name != "" && !seenTools[name] {
					seenTools[name] = true
					toolCalls = append(toolCalls, name)
				}
			case "reasoning":
				if sums, ok := im["summary"].([]any); ok {
					for _, s := range sums {
						if sm, ok := s.(map[string]any); ok {
							if t, _ := sm["text"].(string); t != "" {
								thinkParts = append(thinkParts, t)
							}
						}
					}
				}
				if content, ok := im["content"].([]any); ok {
					for _, blk := range content {
						if bm, ok := blk.(map[string]any); ok {
							if t, _ := bm["text"].(string); t != "" {
								thinkParts = append(thinkParts, t)
							}
						}
					}
				}
			case "message":
				if content, ok := im["content"].([]any); ok {
					for _, blk := range content {
						if bm, ok := blk.(map[string]any); ok {
							if t, _ := bm["text"].(string); t != "" {
								textParts = append(textParts, t)
							}
						}
					}
				}
			}
		}
	}

	// P3 Anthropic Messages
	if contentArr, ok := obj["content"].([]any); ok {
		for _, blk := range contentArr {
			bm, _ := blk.(map[string]any)
			bt, _ := bm["type"].(string)
			switch bt {
			case "text":
				if t, _ := bm["text"].(string); t != "" {
					textParts = append(textParts, t)
				}
			case "thinking":
				if t, _ := bm["thinking"].(string); t != "" {
					thinkParts = append(thinkParts, t)
				}
			case "tool_use":
				if name, _ := bm["name"].(string); name != "" && !seenTools[name] {
					seenTools[name] = true
					toolCalls = append(toolCalls, name)
				}
			}
		}
	}

	// P4 Gemini
	if cands, ok := obj["candidates"].([]any); ok {
		t, th, tcs := extractGeminiCandidates(cands)
		if t != "" {
			textParts = append(textParts, t)
		}
		if th != "" {
			thinkParts = append(thinkParts, th)
		}
		for _, name := range tcs {
			if !seenTools[name] {
				seenTools[name] = true
				toolCalls = append(toolCalls, name)
			}
		}
	}

	// Error object fallback preview
	if errObj, ok := obj["error"].(map[string]any); ok {
		if msg, _ := errObj["message"].(string); msg != "" && len(textParts) == 0 {
			textParts = append(textParts, "ERROR: "+msg)
		}
	}

	return strings.TrimSpace(strings.Join(textParts, "\n")), strings.TrimSpace(strings.Join(thinkParts, "\n")), toolCalls
}

func extractGeminiCandidates(cands []any) (text string, thinking string, toolCalls []string) {
	var tBuf, thBuf strings.Builder
	for _, c := range cands {
		cm, _ := c.(map[string]any)
		content, _ := cm["content"].(map[string]any)
		parts, _ := content["parts"].([]any)
		for _, p := range parts {
			pm, _ := p.(map[string]any)
			if fc, ok := pm["functionCall"].(map[string]any); ok {
				if name, _ := fc["name"].(string); name != "" {
					toolCalls = append(toolCalls, name)
				}
			}
			t, _ := pm["text"].(string)
			if t == "" {
				continue
			}
			if isThought, _ := pm["thought"].(bool); isThought {
				thBuf.WriteString(t)
			} else {
				tBuf.WriteString(t)
			}
		}
	}
	return tBuf.String(), thBuf.String(), toolCalls
}

func mergeUniqueStrings(base, extra []string) []string {
	if len(extra) == 0 {
		return base
	}
	seen := make(map[string]bool, len(base)+len(extra))
	out := make([]string, 0, len(base)+len(extra))
	for _, s := range base {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, s := range extra {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func truncatePreview(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "..."
}

// BuildCurlCommand renders a clean copyable cURL command for any Scenario.
func BuildCurlCommand(sc *Scenario, baseURL string) string {
	if sc == nil {
		return ""
	}
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = "http://127.0.0.1:18080"
	}
	method := sc.Request.Method
	if method == "" {
		method = "POST"
	}
	reqPath := sc.Request.Path
	if reqPath == "" {
		reqPath, _ = DefaultEndpointPath(sc.Protocol, sc.Model, sc.WireFormat == cassette.FormatSSE)
	}
	fullURL := base + reqPath
	if sc.Request.Query != "" {
		fullURL += "?" + sc.Request.Query
	}

	var b strings.Builder
	fmt.Fprintf(&b, "curl -sS -i -N -X %s '%s'", method, fullURL)

	hdrs := make(map[string]string)
	for k, v := range sc.Request.Headers {
		hdrs[k] = v
	}
	if (method == "POST" || method == "PUT") && len(sc.Request.BodyJSON) > 0 {
		hasCT := false
		for k := range hdrs {
			if strings.EqualFold(k, "Content-Type") {
				hasCT = true
				break
			}
		}
		if !hasCT {
			hdrs["Content-Type"] = "application/json"
		}
	}
	if sc.CassetteID != "" {
		hdrs["X-Mock-Replay-Cassette"] = sc.CassetteID
		if sc.CassetteCaseID != "" {
			hdrs["X-Mock-Replay-Case"] = sc.CassetteCaseID
		}
	}
	keys := make([]string, 0, len(hdrs))
	for k := range hdrs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(&b, " \\\n  -H '%s: %s'", k, strings.ReplaceAll(hdrs[k], "'", `'\''`))
	}

	bodyStr := ""
	if len(sc.Request.BodyJSON) > 0 {
		var compact bytes.Buffer
		if err := json.Compact(&compact, sc.Request.BodyJSON); err == nil {
			bodyStr = compact.String()
		} else {
			bodyStr = string(sc.Request.BodyJSON)
		}
	} else if sc.Request.RawBody != "" {
		bodyStr = sc.Request.RawBody
	}
	if bodyStr != "" {
		fmt.Fprintf(&b, " \\\n  -d '%s'", strings.ReplaceAll(bodyStr, "'", `'\''`))
	}
	return b.String()
}
