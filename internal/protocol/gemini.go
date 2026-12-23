package protocol

import (
	"gateway/mock-llm/internal/directive"
	"gateway/mock-llm/internal/sse"
)

func buildGeminiSync(d *directive.Directive, opts syncOptions) map[string]any {
	parts := make([]any, 0, 3)
	finishReason := "STOP"
	if opts.wantThink {
		parts = append(parts, map[string]any{
			"thought":          true,
			"text":             "Evaluating Gemini generationConfig and tool declarations.",
			"thoughtSignature": "Z2VtaW5pX3Rob3VnaHRfc2lnX21vY2s=",
		})
	}
	if opts.wantRefusal {
		finishReason = "SAFETY"
	} else if opts.wantTool {
		parts = append(parts, map[string]any{
			"functionCall": map[string]any{
				"name": primaryToolName(d),
				"args": map[string]any{"city": "Shanghai", "unit": "celsius"},
			},
		})
		if opts.wantParallel {
			parts = append(parts, map[string]any{
				"functionCall": map[string]any{
					"name": secondaryToolName(d),
					"args": map[string]any{"timezone": "Asia/Shanghai"},
				},
			})
		}
	} else {
		if opts.wantMaxTokens {
			finishReason = "MAX_TOKENS"
		}
		parts = append(parts, map[string]any{"text": opts.echo})
	}
	usage := map[string]any{
		"promptTokenCount":        24,
		"candidatesTokenCount":    18,
		"totalTokenCount":         42 + ternaryInt(opts.wantThink, 10, 0),
		"thoughtsTokenCount":      ternaryInt(opts.wantThink, 10, 0),
		"cachedContentTokenCount": ternaryInt(opts.wantCache, 16, 0),
	}
	candidate := map[string]any{
		"index":        0,
		"finishReason": finishReason,
	}
	if len(parts) > 0 {
		candidate["content"] = map[string]any{"role": "model", "parts": parts}
	}
	return map[string]any{
		"candidates":    []any{candidate},
		"usageMetadata": usage,
		"modelVersion":  d.Model,
	}
}

func buildGeminiStream(d *directive.Directive, opts streamOptions) []sse.Frame {
	frames := make([]sse.Frame, 0, 4)
	if opts.wantThink {
		frames = append(frames, sse.Frame{
			Data: mustJSON(map[string]any{
				"candidates": []any{
					map[string]any{"index": 0, "content": map[string]any{"role": "model", "parts": []any{map[string]any{"thought": true, "text": "Thinking in Gemini stream..."}}}},
				},
			}),
		})
	}
	if opts.wantTool {
		frames = append(frames, sse.Frame{
			Data: mustJSON(map[string]any{
				"candidates": []any{
					map[string]any{
						"index":        0,
						"finishReason": "STOP",
						"content": map[string]any{
							"role": "model",
							"parts": []any{
								map[string]any{"functionCall": map[string]any{"name": primaryToolName(d), "args": map[string]any{"city": "Shanghai"}}},
							},
						},
					},
				},
				"usageMetadata": map[string]any{"promptTokenCount": 24, "candidatesTokenCount": 18, "totalTokenCount": 42},
			}),
			IsUsage: true,
			IsDone:  true,
		})
		return frames
	}

	first, second := splitRunesHalf(opts.echo)
	frames = append(frames, sse.Frame{
		Data: mustJSON(map[string]any{
			"candidates": []any{
				map[string]any{"index": 0, "content": map[string]any{"role": "model", "parts": []any{map[string]any{"text": first}}}},
			},
		}),
	})
	endReason := "STOP"
	if opts.wantMaxTokens {
		endReason = "MAX_TOKENS"
	}
	finalChunk := map[string]any{
		"candidates": []any{
			map[string]any{
				"index":        0,
				"finishReason": endReason,
				"content":      map[string]any{"role": "model", "parts": []any{map[string]any{"text": second}}},
			},
		},
	}
	if !d.Has("sse_missing_usage") {
		finalChunk["usageMetadata"] = map[string]any{"promptTokenCount": 24, "candidatesTokenCount": 18, "totalTokenCount": 42}
	}
	frames = append(frames, sse.Frame{
		Data:    mustJSON(finalChunk),
		IsUsage: !d.Has("sse_missing_usage"),
		IsDone:  true,
	})
	return frames
}

func buildGeminiOversized(pad string) sse.Frame {
	return sse.Frame{
		Data: mustJSON(map[string]any{
			"candidates": []any{
				map[string]any{"index": 0, "content": map[string]any{"role": "model", "parts": []any{map[string]any{"text": pad}}}},
			},
		}),
	}
}

func buildGeminiMidError() sse.Frame {
	return sse.Frame{
		Data: mustJSON(map[string]any{
			"error": map[string]any{"code": 503, "message": "The model is overloaded mid-stream.", "status": "UNAVAILABLE"},
		}),
	}
}

func buildGeminiError(status int, message string) []byte {
	gStatus := "INVALID_ARGUMENT"
	switch status {
	case 401, 403:
		gStatus = "UNAUTHENTICATED"
	case 429:
		gStatus = "RESOURCE_EXHAUSTED"
	case 500, 502, 503, 529:
		gStatus = "UNAVAILABLE"
	}
	return []byte(mustJSON(map[string]any{
		"error": map[string]any{
			"code":    status,
			"message": message,
			"status":  gStatus,
		},
	}))
}
