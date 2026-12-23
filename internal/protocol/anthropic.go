package protocol

import (
	"gateway/mock-llm/internal/directive"
	"gateway/mock-llm/internal/sse"
)

func buildAnthropicSync(d *directive.Directive, opts syncOptions) map[string]any {
	content := make([]any, 0, 3)
	stopReason := "end_turn"
	if opts.wantThink {
		content = append(content, map[string]any{
			"type":      "thinking",
			"thinking":  "Checking parameter translation and block ordering.",
			"signature": "sig_mock_anthropic_v1_valid",
		})
	}
	if opts.wantRefusal {
		stopReason = "refusal"
		content = append(content, map[string]any{
			"type": "text",
			"text": "Unable to comply with this request under mock refusal policy.",
		})
	} else if opts.wantTool {
		stopReason = "tool_use"
		content = append(content, map[string]any{
			"type":  "tool_use",
			"id":    "toolu_mock_01",
			"name":  primaryToolName(d),
			"input": map[string]any{"city": "Shanghai", "unit": "celsius"},
		})
		if opts.wantParallel {
			content = append(content, map[string]any{
				"type":  "tool_use",
				"id":    "toolu_mock_02",
				"name":  secondaryToolName(d),
				"input": map[string]any{"timezone": "Asia/Shanghai"},
			})
		}
	} else {
		if opts.wantMaxTokens {
			stopReason = "max_tokens"
		}
		content = append(content, map[string]any{
			"type": "text",
			"text": opts.echo,
		})
	}
	usage := map[string]any{
		"input_tokens":                24,
		"output_tokens":               18,
		"cache_read_input_tokens":     ternaryInt(opts.wantCache, 16, 0),
		"cache_creation_input_tokens": ternaryInt(opts.wantCache, 4, 0),
	}
	return map[string]any{
		"id":            "msg_mock_001",
		"type":          "message",
		"role":          "assistant",
		"model":         d.Model,
		"content":       content,
		"stop_reason":   stopReason,
		"stop_sequence": nil,
		"usage":         usage,
	}
}

func buildAnthropicStream(d *directive.Directive, opts streamOptions) []sse.Frame {
	frames := []sse.Frame{
		{
			Event: "message_start",
			Data: mustJSON(map[string]any{
				"type": "message_start",
				"message": map[string]any{
					"id": "msg_mock_stream_01", "type": "message", "role": "assistant", "model": d.Model,
					"content": []any{}, "stop_reason": nil,
					"usage": map[string]any{"input_tokens": 24, "output_tokens": 1},
				},
			}),
		},
	}
	idx := 0
	if opts.wantThink {
		frames = append(frames,
			sse.Frame{
				Event: "content_block_start",
				Data:  mustJSON(map[string]any{"type": "content_block_start", "index": idx, "content_block": map[string]any{"type": "thinking", "thinking": ""}}),
			},
			sse.Frame{
				Event: "content_block_delta",
				Data:  mustJSON(map[string]any{"type": "content_block_delta", "index": idx, "delta": map[string]any{"type": "thinking_delta", "thinking": "Checking schema & tool blocks."}}),
			},
			sse.Frame{
				Event: "content_block_delta",
				Data:  mustJSON(map[string]any{"type": "content_block_delta", "index": idx, "delta": map[string]any{"type": "signature_delta", "signature": "sig_mock_v1"}}),
			},
			sse.Frame{
				Event: "content_block_stop",
				Data:  mustJSON(map[string]any{"type": "content_block_stop", "index": idx}),
			},
		)
		idx++
	}
	stopReason := "end_turn"
	if opts.wantTool {
		stopReason = "tool_use"
		frames = append(frames,
			sse.Frame{
				Event: "content_block_start",
				Data:  mustJSON(map[string]any{"type": "content_block_start", "index": idx, "content_block": map[string]any{"type": "tool_use", "id": "toolu_mock_01", "name": primaryToolName(d), "input": map[string]any{}}}),
			},
			sse.Frame{
				Event: "content_block_delta",
				Data:  mustJSON(map[string]any{"type": "content_block_delta", "index": idx, "delta": map[string]any{"type": "input_json_delta", "partial_json": opts.argChunk1}}),
			},
			sse.Frame{
				Event: "content_block_delta",
				Data:  mustJSON(map[string]any{"type": "content_block_delta", "index": idx, "delta": map[string]any{"type": "input_json_delta", "partial_json": opts.argChunk2}}),
			},
			sse.Frame{
				Event: "content_block_stop",
				Data:  mustJSON(map[string]any{"type": "content_block_stop", "index": idx}),
			},
		)
	} else {
		if opts.wantMaxTokens {
			stopReason = "max_tokens"
		}
		first, second := splitRunesHalf(opts.echo)
		frames = append(frames,
			sse.Frame{
				Event: "content_block_start",
				Data:  mustJSON(map[string]any{"type": "content_block_start", "index": idx, "content_block": map[string]any{"type": "text", "text": ""}}),
			},
			sse.Frame{
				Event: "content_block_delta",
				Data:  mustJSON(map[string]any{"type": "content_block_delta", "index": idx, "delta": map[string]any{"type": "text_delta", "text": first}}),
			},
			sse.Frame{
				Event: "content_block_delta",
				Data:  mustJSON(map[string]any{"type": "content_block_delta", "index": idx, "delta": map[string]any{"type": "text_delta", "text": second}}),
			},
			sse.Frame{
				Event: "content_block_stop",
				Data:  mustJSON(map[string]any{"type": "content_block_stop", "index": idx}),
			},
		)
	}
	if !d.Has("sse_missing_usage") {
		frames = append(frames, sse.Frame{
			Event:   "message_delta",
			Data:    mustJSON(map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": stopReason, "stop_sequence": nil}, "usage": map[string]any{"output_tokens": 18}}),
			IsUsage: true,
		})
	}
	frames = append(frames, sse.Frame{
		Event:  "message_stop",
		Data:   `{"type":"message_stop"}`,
		IsDone: true,
	})
	return frames
}

func buildAnthropicOversized(pad string) sse.Frame {
	return sse.Frame{
		Event: "content_block_delta",
		Data: mustJSON(map[string]any{
			"type":  "content_block_delta",
			"index": 0,
			"delta": map[string]any{"type": "text_delta", "text": pad},
		}),
	}
}

func buildAnthropicMidError() sse.Frame {
	return sse.Frame{
		Event: "error",
		Data: mustJSON(map[string]any{
			"type":  "error",
			"error": map[string]any{"type": "overloaded_error", "message": "Overloaded mid-stream"},
		}),
	}
}

func buildAnthropicError(errType, message string) []byte {
	return []byte(mustJSON(map[string]any{
		"type": "error",
		"error": map[string]any{
			"type":    errType,
			"message": message,
		},
	}))
}
