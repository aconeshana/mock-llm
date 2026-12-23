package protocol

import (
	"gateway/mock-llm/internal/directive"
	"gateway/mock-llm/internal/sse"
)

func buildOpenAIChatSync(d *directive.Directive, opts syncOptions) map[string]any {
	msg := map[string]any{"role": "assistant"}
	finishReason := "stop"
	if opts.wantThink {
		msg["reasoning_content"] = "Step 1: check protocol mapping. Step 2: emit verified response."
	}
	if opts.wantRefusal {
		finishReason = "content_filter"
		msg["content"] = nil
		msg["refusal"] = "Blocked by mock content filter."
	} else if opts.wantTool {
		finishReason = "tool_calls"
		msg["content"] = nil
		tcs := []any{
			map[string]any{
				"id":   "call_mock_01",
				"type": "function",
				"function": map[string]any{
					"name":      primaryToolName(d),
					"arguments": `{"city":"Shanghai","unit":"celsius"}`,
				},
			},
		}
		if opts.wantParallel {
			tcs = append(tcs, map[string]any{
				"id":   "call_mock_02",
				"type": "function",
				"function": map[string]any{
					"name":      secondaryToolName(d),
					"arguments": `{"timezone":"Asia/Shanghai"}`,
				},
			})
		}
		msg["tool_calls"] = tcs
	} else {
		if opts.wantMaxTokens {
			finishReason = "length"
		}
		msg["content"] = opts.echo
	}

	return map[string]any{
		"id":      "chatcmpl-mock-001",
		"object":  "chat.completion",
		"created": mockCreatedUnix,
		"model":   d.Model,
		"choices": []any{
			map[string]any{
				"index":         0,
				"message":       msg,
				"finish_reason": finishReason,
			},
		},
		"usage": map[string]any{
			"prompt_tokens":     24,
			"completion_tokens": 18,
			"total_tokens":      42,
			"prompt_tokens_details": map[string]any{
				"cached_tokens": ternaryInt(opts.wantCache, 16, 0),
			},
			"completion_tokens_details": map[string]any{
				"reasoning_tokens": ternaryInt(opts.wantThink, 10, 0),
			},
		},
	}
}

func buildOpenAIChatStream(d *directive.Directive, opts streamOptions) []sse.Frame {
	mkChunk := func(delta map[string]any, finish any, usage any) string {
		obj := map[string]any{
			"id":      "chatcmpl-mock-stream-01",
			"object":  "chat.completion.chunk",
			"created": mockCreatedUnix,
			"model":   d.Model,
			"choices": []any{
				map[string]any{
					"index":         0,
					"delta":         delta,
					"finish_reason": finish,
				},
			},
		}
		if usage != nil {
			obj["usage"] = usage
		}
		return mustJSON(obj)
	}

	frames := []sse.Frame{
		{Data: mkChunk(map[string]any{"role": "assistant", "content": ""}, nil, nil)},
	}
	if opts.wantThink {
		frames = append(frames, sse.Frame{
			Data: mkChunk(map[string]any{"reasoning_content": "Analyzing protocol conversion requirements..."}, nil, nil),
		})
	}
	finishReason := "stop"
	if opts.wantTool {
		finishReason = "tool_calls"
		frames = append(frames,
			sse.Frame{
				Data: mkChunk(map[string]any{
					"tool_calls": []any{
						map[string]any{"index": 0, "id": "call_mock_01", "type": "function", "function": map[string]any{"name": primaryToolName(d), "arguments": opts.argChunk1}},
					},
				}, nil, nil),
			},
			sse.Frame{
				Data: mkChunk(map[string]any{
					"tool_calls": []any{
						map[string]any{"index": 0, "function": map[string]any{"arguments": opts.argChunk2}},
					},
				}, nil, nil),
			},
		)
	} else {
		if opts.wantMaxTokens {
			finishReason = "length"
		}
		first, second := splitRunesHalf(opts.echo)
		frames = append(frames,
			sse.Frame{Data: mkChunk(map[string]any{"content": first}, nil, nil)},
			sse.Frame{Data: mkChunk(map[string]any{"content": second}, nil, nil)},
		)
	}

	frames = append(frames, sse.Frame{Data: mkChunk(map[string]any{}, finishReason, nil)})
	if d.IncludeUsage && !d.Has("sse_missing_usage") {
		usageChunk := map[string]any{
			"id":      "chatcmpl-mock-stream-01",
			"object":  "chat.completion.chunk",
			"created": mockCreatedUnix,
			"model":   d.Model,
			"choices": []any{},
			"usage": map[string]any{
				"prompt_tokens":     24,
				"completion_tokens": 18,
				"total_tokens":      42,
			},
		}
		frames = append(frames, sse.Frame{Data: mustJSON(usageChunk), IsUsage: true})
	}
	frames = append(frames, sse.Frame{Data: "[DONE]", IsDone: true})
	return frames
}

func buildOpenAIChatOversized(pad string) sse.Frame {
	return sse.Frame{
		Data: mustJSON(map[string]any{
			"id":      "chatcmpl-mock-oversized",
			"object":  "chat.completion.chunk",
			"created": mockCreatedUnix,
			"model":   "mock-oversized",
			"choices": []any{
				map[string]any{"index": 0, "delta": map[string]any{"content": pad}, "finish_reason": nil},
			},
		}),
	}
}

func buildOpenAIChatMidError() sse.Frame {
	return sse.Frame{
		Data: mustJSON(map[string]any{
			"error": map[string]any{"message": "Upstream stream interrupted by overloaded_error", "type": "server_error", "code": "overloaded"},
		}),
	}
}
