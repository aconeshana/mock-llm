package directive

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
)

// Parse extracts protocol metadata, tools, and scenario triggers from headers & JSON body.
// Later sources override conflicting parameter keys while accumulating unique scenarios:
// model#suffix -> [mock:...] prompt tags -> JSON `_mock` -> queued scenario -> X-Mock-Scenario / X-Mock-Fault headers.
func Parse(r *http.Request, rawBytes []byte, queuedScenario string) (*Directive, error) {
	proto, pathStream, bedrockBin, pathModel := DetectProtocol(r.URL.Path, r.URL.RawQuery)
	d := &Directive{
		Protocol:      proto,
		BedrockBinary: bedrockBin,
		Model:         pathModel,
		Stream:        pathStream,
		IncludeUsage:  true,
		Params:        make(map[string]string),
	}

	var body map[string]any
	if len(strings.TrimSpace(string(rawBytes))) > 0 {
		if err := json.Unmarshal(rawBytes, &body); err != nil {
			// Return directive alongside JSON parse error so server can return authentic 400.
			return d, err
		}
	} else {
		body = make(map[string]any)
	}
	d.RawBody = body

	if m, ok := body["model"].(string); ok && m != "" {
		if hash := strings.IndexByte(m, '#'); hash != -1 {
			d.Model = m[:hash]
			parseSpecString(m[hash+1:], d)
		} else {
			d.Model = m
		}
	}
	if d.Model == "" {
		d.Model = defaultModelForProto(proto)
	}

	if st, ok := body["stream"].(bool); ok {
		d.Stream = d.Stream || st
	}

	if so, ok := body["stream_options"].(map[string]any); ok {
		d.HasStreamOption = true
		if inc, ok := so["include_usage"].(bool); ok {
			d.IncludeUsage = inc
		}
	}

	// Extract sampling & thinking flags across all 4 protocols.
	if t, ok := asFloat(body["temperature"]); ok {
		d.Temperature = &t
	}
	if tp, ok := asFloat(body["top_p"]); ok {
		d.TopP = &tp
	}
	if gc, ok := body["generationConfig"].(map[string]any); ok {
		if t, ok := asFloat(gc["temperature"]); ok {
			d.Temperature = &t
		}
		if tp, ok := asFloat(gc["topP"]); ok {
			d.TopP = &tp
		}
		if _, ok := gc["thinkingConfig"]; ok {
			d.HasThinkingReq = true
		}
	}
	if _, ok := body["reasoning_effort"]; ok {
		d.HasThinkingReq = true
	}
	if _, ok := body["reasoning"]; ok {
		d.HasThinkingReq = true
	}
	if eb, ok := body["enable_thinking"].(bool); ok && eb {
		d.HasThinkingReq = true
	}
	if th, ok := body["thinking"].(map[string]any); ok {
		if typ, _ := th["type"].(string); typ == "enabled" || typ == "adaptive" {
			d.HasThinkingReq = true
		}
	}

	// Extract prompt text & declared tools.
	d.PromptText = extractPromptText(body)
	d.Tools = extractTools(body)

	// 1. Parse [mock:...] directives embedded inside prompt text (survives any gateway translation).
	for _, m := range mockTagRe.FindAllStringSubmatch(d.PromptText, -1) {
		if len(m) > 1 {
			parseSpecString(m[1], d)
		}
	}

	// 2. Parse `_mock` JSON object if present.
	if mockObj, ok := body["_mock"].(map[string]any); ok {
		if sc, ok := mockObj["scenario"].(string); ok {
			parseSpecString(sc, d)
		}
		for k, v := range mockObj {
			if k == "scenario" {
				continue
			}
			switch tv := v.(type) {
			case string:
				d.Params[k] = tv
			case float64:
				d.Params[k] = strconv.Itoa(int(tv))
			case bool:
				d.Params[k] = strconv.FormatBool(tv)
			}
		}
	}

	// 3. Parse queued scenario or X-Mock-Scenario / X-Mock-Fault headers.
	if queuedScenario != "" {
		parseSpecString(queuedScenario, d)
	}
	if hdr := r.Header.Get("X-Mock-Scenario"); hdr != "" {
		parseSpecString(hdr, d)
	}
	if hdr := r.Header.Get("X-Mock-Fault"); hdr != "" {
		parseSpecString(hdr, d)
	}

	// Auto-infer thinking if request explicitly enabled reasoning and no conflicting fault was set.
	if d.HasThinkingReq && !d.Has("thinking") && !d.Has("thinking_then_tool") && len(d.Scenarios) == 0 {
		d.Scenarios = append(d.Scenarios, "thinking")
	}

	return d, nil
}

// parseSpecString parses "sse_half_packet,delay_ms=20,chunks=3+thinking" into Scenarios and Params.
func parseSpecString(spec string, d *Directive) {
	for _, part := range strings.FieldsFunc(spec, func(r rune) bool {
		return r == ',' || r == ';' || r == '+'
	}) {
		token := strings.TrimSpace(part)
		if token == "" {
			continue
		}
		if eq := strings.IndexByte(token, '='); eq != -1 {
			k := strings.TrimSpace(token[:eq])
			v := strings.TrimSpace(token[eq+1:])
			d.Params[k] = v
			continue
		}
		name := strings.ToLower(token)
		if !d.Has(name) {
			d.Scenarios = append(d.Scenarios, name)
		}
	}
}

func extractPromptText(body map[string]any) string {
	var parts []string
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case string:
			parts = append(parts, x)
		case []any:
			for _, item := range x {
				walk(item)
			}
		case map[string]any:
			for _, key := range []string{"text", "content", "input", "instructions", "system", "parts", "systemInstruction"} {
				if sub, ok := x[key]; ok {
					walk(sub)
				}
			}
		}
	}
	for _, topKey := range []string{"system", "instructions", "systemInstruction", "messages", "input", "contents", "prompt"} {
		if v, ok := body[topKey]; ok {
			walk(v)
		}
	}
	return strings.TrimSpace(strings.Join(parts, " "))
}

func extractTools(body map[string]any) []ToolSpec {
	var out []ToolSpec
	rawTools, ok := body["tools"].([]any)
	if !ok {
		return out
	}
	for _, item := range rawTools {
		tm, ok := item.(map[string]any)
		if !ok {
			continue
		}
		// OpenAI Chat: {"type":"function","function":{"name":"..."}}
		if fn, ok := tm["function"].(map[string]any); ok {
			if name, _ := fn["name"].(string); name != "" {
				out = append(out, ToolSpec{Name: name})
				continue
			}
		}
		// OpenAI Responses & Anthropic: {"name":"..."}
		if name, _ := tm["name"].(string); name != "" {
			out = append(out, ToolSpec{Name: name})
			continue
		}
		// Gemini: {"functionDeclarations":[{"name":"..."}]}
		if decls, ok := tm["functionDeclarations"].([]any); ok {
			for _, d := range decls {
				if dm, ok := d.(map[string]any); ok {
					if name, _ := dm["name"].(string); name != "" {
						out = append(out, ToolSpec{Name: name})
					}
				}
			}
		}
	}
	return out
}

func defaultModelForProto(p Protocol) string {
	switch p {
	case ProtoOpenAIResponses:
		return "gpt-5"
	case ProtoAnthropic:
		return "claude-sonnet-4-5"
	case ProtoGemini:
		return "gemini-2.5-pro"
	default:
		return "gpt-4o"
	}
}

func asFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	default:
		return 0, false
	}
}
