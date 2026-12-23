package protocol

import (
	"gateway/mock-llm/internal/directive"
	"gateway/mock-llm/internal/sse"
)

func buildOpenAIResponsesSync(d *directive.Directive, opts syncOptions) map[string]any {
	output := make([]any, 0, 3)
	if opts.wantThink {
		output = append(output, map[string]any{
			"id":   "rs_mock_01",
			"type": "reasoning",
			"summary": []any{
				map[string]any{"type": "summary_text", "text": "Analyzing protocol request constraints step by step."},
			},
		})
	}
	if opts.wantRefusal {
		output = append(output, map[string]any{
			"id":     "msg_mock_01",
			"type":   "message",
			"role":   "assistant",
			"status": "completed",
			"content": []any{
				map[string]any{"type": "refusal", "refusal": "Request declined by mock safety policy."},
			},
		})
	} else if opts.wantTool {
		output = append(output, map[string]any{
			"id":        "fc_mock_01",
			"type":      "function_call",
			"call_id":   "call_mock_01",
			"name":      primaryToolName(d),
			"arguments": `{"city":"Shanghai","unit":"celsius"}`,
			"status":    "completed",
		})
		if opts.wantParallel {
			output = append(output, map[string]any{
				"id":        "fc_mock_02",
				"type":      "function_call",
				"call_id":   "call_mock_02",
				"name":      secondaryToolName(d),
				"arguments": `{"timezone":"Asia/Shanghai"}`,
				"status":    "completed",
			})
		}
	} else {
		output = append(output, map[string]any{
			"id":     "msg_mock_01",
			"type":   "message",
			"role":   "assistant",
			"status": "completed",
			"content": []any{
				map[string]any{"type": "output_text", "text": opts.echo, "annotations": []any{}},
			},
		})
	}
	usage := map[string]any{
		"input_tokens":  24,
		"output_tokens": 18,
		"total_tokens":  42,
		"input_tokens_details": map[string]any{
			"cached_tokens": ternaryInt(opts.wantCache, 16, 0),
		},
		"output_tokens_details": map[string]any{
			"reasoning_tokens": ternaryInt(opts.wantThink, 10, 0),
		},
	}
	status := "completed"
	resp := map[string]any{
		"id":         "resp_mock_001",
		"object":     "response",
		"created_at": mockCreatedUnix,
		"status":     status,
		"model":      d.Model,
		"output":     output,
		"usage":      usage,
	}
	if opts.wantMaxTokens && !opts.wantTool && !opts.wantRefusal {
		resp["status"] = "incomplete"
		resp["incomplete_details"] = map[string]any{"reason": "max_output_tokens"}
	}
	return resp
}

func buildOpenAIResponsesStream(d *directive.Directive, opts streamOptions) []sse.Frame {
	frames := []sse.Frame{
		{
			Event: "response.created",
			Data: mustJSON(map[string]any{
				"type": "response.created",
				"response": map[string]any{
					"id": "resp_mock_stream_01", "object": "response", "status": "in_progress", "model": d.Model,
				},
			}),
		},
	}
	if opts.wantThink {
		frames = append(frames, sse.Frame{
			Event: "response.reasoning_summary_text.delta",
			Data: mustJSON(map[string]any{
				"type": "response.reasoning_summary_text.delta", "item_id": "rs_01", "output_index": 0, "delta": "Thinking through protocol constraints...",
			}),
		})
	}
	if opts.wantTool {
		outIdx := ternaryInt(opts.wantThink, 1, 0)
		frames = append(frames,
			sse.Frame{
				Event: "response.output_item.added",
				Data: mustJSON(map[string]any{
					"type": "response.output_item.added", "output_index": outIdx,
					"item": map[string]any{"id": "fc_01", "type": "function_call", "call_id": "call_mock_01", "name": primaryToolName(d), "arguments": ""},
				}),
			},
			sse.Frame{
				Event: "response.function_call_arguments.delta",
				Data:  mustJSON(map[string]any{"type": "response.function_call_arguments.delta", "item_id": "fc_01", "output_index": outIdx, "delta": opts.argChunk1}),
			},
			sse.Frame{
				Event: "response.function_call_arguments.delta",
				Data:  mustJSON(map[string]any{"type": "response.function_call_arguments.delta", "item_id": "fc_01", "output_index": outIdx, "delta": opts.argChunk2}),
			},
		)
	} else {
		first, second := splitRunesHalf(opts.echo)
		frames = append(frames,
			sse.Frame{
				Event: "response.output_text.delta",
				Data:  mustJSON(map[string]any{"type": "response.output_text.delta", "item_id": "msg_01", "output_index": 0, "content_index": 0, "delta": first}),
			},
			sse.Frame{
				Event: "response.output_text.delta",
				Data:  mustJSON(map[string]any{"type": "response.output_text.delta", "item_id": "msg_01", "output_index": 0, "content_index": 0, "delta": second}),
			},
		)
	}
	endEvent := "response.completed"
	endStatus := "completed"
	if opts.wantMaxTokens && !opts.wantTool {
		endEvent = "response.incomplete"
		endStatus = "incomplete"
	}
	completedResp := map[string]any{
		"id": "resp_mock_stream_01", "object": "response", "status": endStatus, "model": d.Model,
	}
	if endStatus == "incomplete" {
		completedResp["incomplete_details"] = map[string]any{"reason": "max_output_tokens"}
	}
	if !d.Has("sse_missing_usage") {
		completedResp["usage"] = map[string]any{"input_tokens": 24, "output_tokens": 18, "total_tokens": 42}
	}
	frames = append(frames, sse.Frame{
		Event:   endEvent,
		Data:    mustJSON(map[string]any{"type": endEvent, "response": completedResp}),
		IsUsage: !d.Has("sse_missing_usage"),
		IsDone:  true,
	})
	return frames
}

func buildOpenAIResponsesOversized(pad string) sse.Frame {
	return sse.Frame{
		Event: "response.output_text.delta",
		Data: mustJSON(map[string]any{
			"type":          "response.output_text.delta",
			"item_id":       "msg_oversized",
			"output_index":  0,
			"content_index": 0,
			"delta":         pad,
		}),
	}
}

func buildOpenAIResponsesMidError() sse.Frame {
	return sse.Frame{
		Event: "response.failed",
		Data: mustJSON(map[string]any{
			"type": "response.failed",
			"response": map[string]any{
				"id":     "resp_mock_stream_01",
				"status": "failed",
				"error":  map[string]any{"code": "server_error", "message": "Mock upstream overloaded mid-stream"},
			},
		}),
	}
}
