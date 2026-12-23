package studio

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"gateway/mock-llm/internal/sse"
)

const (
	AssertStatusEq         = "status_eq"
	AssertWireFormatEq     = "wire_format_eq"
	AssertJSONPathExists   = "json_path_exists"
	AssertJSONPathEq       = "json_path_eq"
	AssertJSONPathNonEmpty = "json_path_nonempty"
	AssertSSEEventExists   = "sse_event_exists"
	AssertSSEHasTerminator = "sse_has_terminator"
	AssertSSEHasUsage      = "sse_has_usage"
	AssertTextContains     = "text_contains"

	AssertionSeverityError = "error"
	AssertionSeverityWarn  = "warn"
)

// EvaluateAssertions evaluates every ScenarioAssertion attached to sc against the actual replay response.
// Any failed assertion with severity "error" (or empty) marks passed = false.
// Failed assertions with severity "warn" are recorded in results and summary without failing the run item.
func EvaluateAssertions(sc *Scenario, actualStatus int, actualFormat string, rawBody []byte, frames []sse.Frame) (passed bool, results []AssertionResult, summary string) {
	if sc == nil || len(sc.Assertions) == 0 {
		return true, nil, "no assertions configured"
	}

	var parsedJSON any
	hasJSON := false
	trimmedBody := bytes.TrimSpace(rawBody)
	if len(trimmedBody) > 0 && json.Valid(trimmedBody) {
		if err := json.Unmarshal(trimmedBody, &parsedJSON); err == nil {
			hasJSON = true
		}
	}

	// Lazily parsed JSON objects from SSE frame payloads (used when response body itself is SSE).
	var frameJSONs []any
	frameJSONsLoaded := false
	getFrameJSONs := func() []any {
		if frameJSONsLoaded {
			return frameJSONs
		}
		frameJSONsLoaded = true
		for _, f := range frames {
			data := strings.TrimSpace(f.Data)
			if data == "" || data == "[DONE]" {
				continue
			}
			var v any
			if json.Unmarshal([]byte(data), &v) == nil {
				frameJSONs = append(frameJSONs, v)
			}
		}
		return frameJSONs
	}

	lookupJSONValues := func(path string) []any {
		if hasJSON {
			return lookupJSONPath(parsedJSON, path)
		}
		if len(frames) > 0 {
			var all []any
			for _, fj := range getFrameJSONs() {
				all = append(all, lookupJSONPath(fj, path)...)
			}
			return all
		}
		return nil
	}

	results = make([]AssertionResult, 0, len(sc.Assertions))
	passed = true
	passedCount := 0
	errorFailed := 0
	warnFailed := 0
	firstErrorMsg := ""

	for _, a := range sc.Assertions {
		sev := strings.ToLower(strings.TrimSpace(a.Severity))
		if sev == "" {
			sev = AssertionSeverityError
		}
		res := AssertionResult{
			ID:       a.ID,
			Type:     a.Type,
			Target:   a.Target,
			Expected: a.Expected,
			Label:    a.Label,
			Severity: sev,
		}

		switch strings.ToLower(strings.TrimSpace(a.Type)) {
		case AssertStatusEq:
			res.Actual = strconv.Itoa(actualStatus)
			want, err := strconv.Atoi(strings.TrimSpace(a.Expected))
			if err != nil {
				res.Passed = false
				res.Message = fmt.Sprintf("invalid expected status %q", a.Expected)
			} else if actualStatus == want {
				res.Passed = true
				res.Message = fmt.Sprintf("status == %d", want)
			} else {
				res.Passed = false
				res.Message = fmt.Sprintf("expected status %d, got %d", want, actualStatus)
			}

		case AssertWireFormatEq:
			res.Actual = actualFormat
			want := strings.TrimSpace(a.Expected)
			if strings.EqualFold(actualFormat, want) {
				res.Passed = true
				res.Message = fmt.Sprintf("wire format == %s", actualFormat)
			} else {
				res.Passed = false
				res.Message = fmt.Sprintf("expected wire format %q, got %q", want, actualFormat)
			}

		case AssertJSONPathExists:
			if !hasJSON && len(frames) == 0 {
				res.Passed = false
				res.Message = fmt.Sprintf("response is not valid JSON for path %q", a.Target)
			} else {
				vals := lookupJSONValues(a.Target)
				if len(vals) > 0 {
					res.Passed = true
					res.Actual = summarizeJSONValues(vals)
					res.Message = fmt.Sprintf("path %q matched %d value(s)", a.Target, len(vals))
				} else {
					res.Passed = false
					res.Message = fmt.Sprintf("path %q not found", a.Target)
				}
			}

		case AssertJSONPathNonEmpty:
			if !hasJSON && len(frames) == 0 {
				res.Passed = false
				res.Message = fmt.Sprintf("response is not valid JSON for path %q", a.Target)
			} else {
				vals := lookupJSONValues(a.Target)
				nonEmpty := false
				for _, v := range vals {
					if isJSONValueNonEmpty(v) {
						nonEmpty = true
						break
					}
				}
				res.Actual = summarizeJSONValues(vals)
				if nonEmpty {
					res.Passed = true
					res.Message = fmt.Sprintf("path %q is non-empty", a.Target)
				} else {
					res.Passed = false
					if len(vals) == 0 {
						res.Message = fmt.Sprintf("path %q not found", a.Target)
					} else {
						res.Message = fmt.Sprintf("path %q is empty (%s)", a.Target, res.Actual)
					}
				}
			}

		case AssertJSONPathEq:
			if !hasJSON && len(frames) == 0 {
				res.Passed = false
				res.Message = fmt.Sprintf("response is not valid JSON for path %q", a.Target)
			} else {
				vals := lookupJSONValues(a.Target)
				want := a.Expected
				matched := false
				for _, v := range vals {
					if formatAssertionScalar(v) == want {
						matched = true
						res.Actual = formatAssertionScalar(v)
						break
					}
				}
				if matched {
					res.Passed = true
					res.Message = fmt.Sprintf("path %q == %q", a.Target, want)
				} else {
					res.Passed = false
					res.Actual = summarizeJSONValues(vals)
					if len(vals) == 0 {
						res.Message = fmt.Sprintf("path %q not found (expected %q)", a.Target, want)
					} else {
						res.Message = fmt.Sprintf("path %q expected %q, got %s", a.Target, want, res.Actual)
					}
				}
			}

		case AssertSSEEventExists:
			want := strings.TrimSpace(a.Target)
			if want == "" {
				want = strings.TrimSpace(a.Expected)
			}
			found := false
			for _, f := range frames {
				ev := strings.TrimSpace(f.Event)
				if strings.EqualFold(ev, want) {
					found = true
					res.Actual = ev
					break
				}
				if ev == "" {
					data := strings.TrimSpace(f.Data)
					if data != "" && data != "[DONE]" {
						var obj map[string]any
						if json.Unmarshal([]byte(data), &obj) == nil {
							if typ, ok := obj["type"].(string); ok && strings.EqualFold(typ, want) {
								found = true
								res.Actual = typ
								break
							}
							if o, ok := obj["object"].(string); ok && strings.EqualFold(o, want) {
								found = true
								res.Actual = o
								break
							}
						}
					}
				}
			}
			if found {
				res.Passed = true
				res.Message = fmt.Sprintf("SSE event %q observed", want)
			} else {
				res.Passed = false
				res.Message = fmt.Sprintf("SSE event %q not found in %d frame(s)", want, len(frames))
			}

		case AssertSSEHasTerminator:
			if term, ok := findSSETerminator(frames); ok {
				res.Passed = true
				res.Actual = term
				res.Message = fmt.Sprintf("SSE terminator %q observed", term)
			} else {
				res.Passed = false
				res.Message = fmt.Sprintf("no SSE terminator found in %d frame(s)", len(frames))
			}

		case AssertSSEHasUsage:
			if src, ok := findSSEUsage(frames); ok {
				res.Passed = true
				res.Actual = src
				res.Message = fmt.Sprintf("SSE usage observed (%s)", src)
			} else {
				res.Passed = false
				res.Message = fmt.Sprintf("no SSE usage payload found in %d frame(s)", len(frames))
			}

		case AssertTextContains:
			needle := a.Expected
			var haystack string
			if strings.TrimSpace(a.Target) != "" {
				vals := lookupJSONValues(a.Target)
				parts := make([]string, 0, len(vals))
				for _, v := range vals {
					parts = append(parts, formatAssertionScalar(v))
				}
				haystack = strings.Join(parts, "\n")
			} else {
				haystack = string(rawBody)
				if len(frames) > 0 && haystack == "" {
					var b strings.Builder
					for _, f := range frames {
						b.WriteString(f.Data)
						b.WriteByte('\n')
					}
					haystack = b.String()
				}
			}
			if strings.Contains(haystack, needle) {
				res.Passed = true
				res.Actual = "matched"
				res.Message = fmt.Sprintf("contains %q", needle)
			} else {
				res.Passed = false
				res.Actual = truncatePreview(strings.TrimSpace(haystack), 80)
				res.Message = fmt.Sprintf("does not contain %q", needle)
			}

		default:
			res.Passed = false
			res.Message = fmt.Sprintf("unknown assertion type %q", a.Type)
		}

		if res.Passed {
			passedCount++
		} else if sev == AssertionSeverityWarn {
			warnFailed++
		} else {
			errorFailed++
			passed = false
			if firstErrorMsg == "" {
				label := strings.TrimSpace(res.Label)
				if label == "" {
					label = res.Type
					if res.Target != "" {
						label += "(" + res.Target + ")"
					}
				}
				firstErrorMsg = fmt.Sprintf("%s: %s", label, res.Message)
			}
		}
		results = append(results, res)
	}

	total := len(results)
	switch {
	case errorFailed == 0 && warnFailed == 0:
		summary = fmt.Sprintf("%d/%d assertions passed", passedCount, total)
	case errorFailed == 0:
		summary = fmt.Sprintf("%d/%d assertions passed (%d warn)", passedCount, total, warnFailed)
	default:
		if warnFailed > 0 {
			summary = fmt.Sprintf("%d/%d assertions passed, %d failed, %d warn — %s", passedCount, total, errorFailed, warnFailed, firstErrorMsg)
		} else {
			summary = fmt.Sprintf("%d/%d assertions passed, %d failed — %s", passedCount, total, errorFailed, firstErrorMsg)
		}
	}
	return passed, results, summary
}

type pathSegment struct {
	key      string
	hasIndex bool
	index    int
	wildcard bool
}

func parseJSONPath(path string) []pathSegment {
	p := strings.TrimSpace(path)
	p = strings.TrimPrefix(p, "$")
	p = strings.TrimPrefix(p, ".")
	if p == "" {
		return nil
	}

	var segs []pathSegment
	i := 0
	for i < len(p) {
		if p[i] == '.' {
			i++
			continue
		}
		if p[i] == '[' {
			end := strings.IndexByte(p[i:], ']')
			if end < 0 {
				break
			}
			inner := strings.TrimSpace(p[i+1 : i+end])
			if inner == "" || inner == "*" {
				segs = append(segs, pathSegment{wildcard: true})
			} else if idx, err := strconv.Atoi(inner); err == nil && idx >= 0 {
				segs = append(segs, pathSegment{hasIndex: true, index: idx})
			} else {
				segs = append(segs, pathSegment{key: strings.Trim(inner, `"'`)})
			}
			i += end + 1
			continue
		}
		start := i
		for i < len(p) && p[i] != '.' && p[i] != '[' {
			i++
		}
		key := strings.TrimSpace(p[start:i])
		if key != "" {
			segs = append(segs, pathSegment{key: key})
		}
	}
	return segs
}

func lookupJSONPath(root any, path string) []any {
	segs := parseJSONPath(path)
	if len(segs) == 0 {
		return nil
	}
	cur := []any{root}
	for _, seg := range segs {
		var next []any
		for _, node := range cur {
			switch {
			case seg.wildcard:
				if arr, ok := node.([]any); ok {
					next = append(next, arr...)
				}
			case seg.hasIndex:
				if arr, ok := node.([]any); ok && seg.index >= 0 && seg.index < len(arr) {
					next = append(next, arr[seg.index])
				}
			default:
				if obj, ok := node.(map[string]any); ok {
					if v, exists := obj[seg.key]; exists {
						next = append(next, v)
					}
				}
			}
		}
		if len(next) == 0 {
			return nil
		}
		cur = next
	}
	return cur
}

func isJSONValueNonEmpty(v any) bool {
	if v == nil {
		return false
	}
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x) != ""
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	case float64:
		return x != 0
	case bool:
		return x
	default:
		return true
	}
}

func formatAssertionScalar(v any) string {
	if v == nil {
		return "null"
	}
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	default:
		b, err := json.Marshal(x)
		if err != nil {
			return fmt.Sprint(x)
		}
		return string(b)
	}
}

func summarizeJSONValues(vals []any) string {
	if len(vals) == 0 {
		return ""
	}
	if len(vals) == 1 {
		return truncatePreview(formatAssertionScalar(vals[0]), 80)
	}
	parts := make([]string, 0, len(vals))
	for _, v := range vals {
		parts = append(parts, formatAssertionScalar(v))
	}
	return truncatePreview("["+strings.Join(parts, ", ")+"]", 100)
}

func findSSETerminator(frames []sse.Frame) (string, bool) {
	for _, f := range frames {
		if f.IsDone {
			if ev := strings.TrimSpace(f.Event); ev != "" {
				return ev, true
			}
			return "is_done", true
		}
		data := strings.TrimSpace(f.Data)
		if data == "[DONE]" {
			return "[DONE]", true
		}
		ev := strings.TrimSpace(f.Event)
		switch strings.ToLower(ev) {
		case "message_stop", "response.completed", "response.incomplete", "response.failed":
			return ev, true
		}
		if data == "" {
			continue
		}
		var obj map[string]any
		if json.Unmarshal([]byte(data), &obj) != nil {
			continue
		}
		if typ, ok := obj["type"].(string); ok {
			switch strings.ToLower(typ) {
			case "message_stop", "response.completed", "response.incomplete", "response.failed":
				return typ, true
			}
		}
		if frs := lookupJSONPath(obj, "choices[].finish_reason"); len(frs) > 0 {
			for _, fr := range frs {
				if s, ok := fr.(string); ok && strings.TrimSpace(s) != "" {
					return "finish_reason:" + s, true
				}
			}
		}
		if frs := lookupJSONPath(obj, "candidates[].finishReason"); len(frs) > 0 {
			for _, fr := range frs {
				if s, ok := fr.(string); ok && strings.TrimSpace(s) != "" {
					return "finishReason:" + s, true
				}
			}
		}
		if sr, ok := obj["stop_reason"].(string); ok && strings.TrimSpace(sr) != "" {
			return "stop_reason:" + sr, true
		}
		if d, ok := obj["delta"].(map[string]any); ok {
			if sr, ok := d["stop_reason"].(string); ok && strings.TrimSpace(sr) != "" {
				return "delta.stop_reason:" + sr, true
			}
		}
	}
	return "", false
}

func findSSEUsage(frames []sse.Frame) (string, bool) {
	for _, f := range frames {
		if f.IsUsage {
			return "is_usage", true
		}
		data := strings.TrimSpace(f.Data)
		if data == "" || data == "[DONE]" {
			continue
		}
		var obj map[string]any
		if json.Unmarshal([]byte(data), &obj) != nil {
			continue
		}
		for _, path := range []string{"usage", "usageMetadata", "response.usage", "message.usage"} {
			if vals := lookupJSONPath(obj, path); len(vals) > 0 && vals[0] != nil {
				return path, true
			}
		}
	}
	return "", false
}
