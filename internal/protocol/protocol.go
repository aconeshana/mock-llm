package protocol

import (
	"bytes"
	"encoding/json"
	"fmt"

	"gateway/mock-llm/internal/directive"
	"gateway/mock-llm/internal/sse"
)

const (
	jsonContentType = "application/json; charset=utf-8"
	utf8StressText  = "你好，网关流式半包与 UTF-8 边界验证通过😀🚀。"
	structuredEcho  = `{"status":"ok","verified":true,"answer":42}`
	mockCreatedUnix = 1765000000
)

type syncOptions struct {
	echo          string
	wantThink     bool
	wantTool      bool
	wantParallel  bool
	wantRefusal   bool
	wantCache     bool
	wantMaxTokens bool
}

type streamOptions struct {
	echo          string
	wantThink     bool
	wantTool      bool
	wantMaxTokens bool
	argChunk1     string
	argChunk2     string
}

// BuildSyncPayload constructs a valid synchronous JSON response for P1..P4.
func BuildSyncPayload(d *directive.Directive) (status int, contentType string, payload []byte) {
	opts := syncOptions{
		echo:          directive.CleanEchoText(d.PromptText),
		wantThink:     d.Has("thinking") || d.Has("thinking_then_tool"),
		wantTool:      d.Has("tool_call") || d.Has("parallel_tools") || d.Has("thinking_then_tool"),
		wantParallel:  d.Has("parallel_tools"),
		wantRefusal:   d.Has("refusal"),
		wantCache:     d.Has("cache_usage"),
		wantMaxTokens: d.Has("max_tokens_stop"),
	}
	if d.Has("structured_json") {
		opts.echo = structuredEcho
	}

	var resp map[string]any
	switch d.Protocol {
	case directive.ProtoOpenAIResponses:
		resp = buildOpenAIResponsesSync(d, opts)
	case directive.ProtoAnthropic:
		resp = buildAnthropicSync(d, opts)
	case directive.ProtoGemini:
		resp = buildGeminiSync(d, opts)
	default:
		resp = buildOpenAIChatSync(d, opts)
	}
	return 200, jsonContentType, []byte(mustJSON(resp))
}

// BuildStreamFrames constructs the baseline sequence of SSE frames for P1..P4 before fault mutations.
func BuildStreamFrames(d *directive.Directive, useUTF8Stress bool) []sse.Frame {
	opts := streamOptions{
		echo:          directive.CleanEchoText(d.PromptText),
		wantThink:     d.Has("thinking") || d.Has("thinking_then_tool"),
		wantTool:      d.Has("tool_call") || d.Has("parallel_tools") || d.Has("thinking_then_tool") || d.Has("sse_malformed_tool_json"),
		wantMaxTokens: d.Has("max_tokens_stop"),
		argChunk1:     `{"city":`,
		argChunk2:     `"Shanghai","unit":"celsius"}`,
	}
	if useUTF8Stress {
		opts.echo = utf8StressText
	}
	if d.Has("sse_malformed_tool_json") {
		// Intentionally truncated invalid JSON before finish_reason=tool_calls.
		opts.argChunk2 = `"Shang`
	}

	switch d.Protocol {
	case directive.ProtoOpenAIResponses:
		return buildOpenAIResponsesStream(d, opts)
	case directive.ProtoAnthropic:
		return buildAnthropicStream(d, opts)
	case directive.ProtoGemini:
		return buildGeminiStream(d, opts)
	default:
		return buildOpenAIChatStream(d, opts)
	}
}

// BuildOversizedFrame builds a valid protocol-shaped SSE frame whose payload exceeds typical
// bounded framer caps (used to test RESYNC drop-and-recover behavior without poisoning later events).
func BuildOversizedFrame(proto directive.Protocol, payloadBytes int) sse.Frame {
	if payloadBytes < 256 {
		payloadBytes = 256
	}
	pad := string(bytes.Repeat([]byte("x"), payloadBytes))
	switch proto {
	case directive.ProtoOpenAIResponses:
		return buildOpenAIResponsesOversized(pad)
	case directive.ProtoAnthropic:
		return buildAnthropicOversized(pad)
	case directive.ProtoGemini:
		return buildGeminiOversized(pad)
	default:
		return buildOpenAIChatOversized(pad)
	}
}

// BuildMidStreamErrorFrame generates an authentic protocol-specific mid-stream error frame.
func BuildMidStreamErrorFrame(proto directive.Protocol) sse.Frame {
	switch proto {
	case directive.ProtoOpenAIResponses:
		return buildOpenAIResponsesMidError()
	case directive.ProtoAnthropic:
		return buildAnthropicMidError()
	case directive.ProtoGemini:
		return buildGeminiMidError()
	default:
		return buildOpenAIChatMidError()
	}
}

// BuildErrorJSON returns an authentic non-200 JSON error body for the target wire protocol.
func BuildErrorJSON(proto directive.Protocol, status int, errType string, message string) []byte {
	switch proto {
	case directive.ProtoAnthropic:
		return buildAnthropicError(errType, message)
	case directive.ProtoGemini:
		return buildGeminiError(status, message)
	default:
		return []byte(mustJSON(map[string]any{
			"error": map[string]any{
				"message": message,
				"type":    errType,
				"param":   nil,
				"code":    fmt.Sprintf("http_%d", status),
			},
		}))
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func primaryToolName(d *directive.Directive) string {
	if len(d.Tools) > 0 && d.Tools[0].Name != "" {
		return d.Tools[0].Name
	}
	return "get_weather"
}

func secondaryToolName(d *directive.Directive) string {
	if len(d.Tools) > 1 && d.Tools[1].Name != "" {
		return d.Tools[1].Name
	}
	return "get_time"
}

func splitRunesHalf(s string) (string, string) {
	runes := []rune(s)
	mid := len(runes) / 2
	return string(runes[:mid]), string(runes[mid:])
}

func ternaryInt(cond bool, a, b int) int {
	if cond {
		return a
	}
	return b
}
