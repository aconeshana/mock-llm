package fault

import (
	"fmt"
	"net/http"
	"strings"

	"gateway/mock-llm/internal/directive"
)

func validateAuth(r *http.Request, d *directive.Directive) (bool, string) {
	p := strings.ToLower(r.URL.Path)
	auth := r.Header.Get("Authorization")
	xApiKey := r.Header.Get("x-api-key")
	azureKey := r.Header.Get("api-key")
	googKey := r.Header.Get("x-goog-api-key")

	switch {
	case strings.Contains(p, "/deployments/"):
		// Azure Classic requires api-key or Entra Bearer + api-version query.
		if r.URL.Query().Get("api-version") == "" {
			return false, "Azure OpenAI deployment endpoint requires api-version query parameter"
		}
		if azureKey == "" && !strings.HasPrefix(auth, "Bearer ") {
			return false, "Azure OpenAI requires api-key or Authorization: Bearer header"
		}
		return true, ""
	case strings.Contains(p, "/model/") && strings.Contains(p, "/invoke"):
		// AWS Bedrock SigV4 Authorization header check.
		if !strings.HasPrefix(auth, "AWS4-HMAC-SHA256") && !strings.HasPrefix(auth, "Bearer ") {
			return false, "AWS Bedrock requires AWS4-HMAC-SHA256 SigV4 or Bearer token"
		}
		return true, ""
	case d.Protocol == directive.ProtoAnthropic:
		if xApiKey == "" && !strings.HasPrefix(auth, "Bearer ") {
			return false, "Anthropic Messages requires x-api-key (or Vertex/Foundry Bearer) header"
		}
		if xApiKey != "" && r.Header.Get("anthropic-version") == "" {
			return false, "Anthropic Official API requires anthropic-version header"
		}
		return true, ""
	case d.Protocol == directive.ProtoGemini:
		if googKey == "" && r.URL.Query().Get("key") == "" && !strings.HasPrefix(auth, "Bearer ") {
			return false, "Gemini API requires x-goog-api-key header, ?key= query, or Vertex Bearer token"
		}
		return true, ""
	default:
		if !strings.HasPrefix(auth, "Bearer ") && azureKey == "" {
			return false, "OpenAI-compatible endpoint requires Authorization: Bearer <token>"
		}
		return true, ""
	}
}

func isImplicitStrictConflict(d *directive.Directive) bool {
	// Always catch explicit protocol violations when requested by L1/L3 400 test cases.
	return !d.Stream && d.HasStreamOption && d.Protocol == directive.ProtoOpenAIChat
}

func validateParams(d *directive.Directive) (invalid bool, reason string) {
	// 1. OpenAI Chat stream_options sent on non-streaming request.
	if !d.Stream && d.HasStreamOption && d.Protocol == directive.ProtoOpenAIChat {
		return true, "stream_options can only be set when stream=true"
	}
	// 2. Anthropic Claude 4.x forbids specifying both temperature and top_p simultaneously,
	// and forbids temperature != 1 when extended thinking is enabled.
	if d.Protocol == directive.ProtoAnthropic {
		if d.Temperature != nil && d.TopP != nil {
			return true, "Anthropic Messages: temperature and top_p cannot both be specified"
		}
		if d.HasThinkingReq && d.Temperature != nil && *d.Temperature != 1.0 {
			return true, "Anthropic thinking requires temperature=1.0 (or omitted)"
		}
	}
	// 3. OpenAI o-series / gpt-5 reasoning models reject temperature != 1 when reasoning is active.
	m := strings.ToLower(d.Model)
	isOpenAIReasoning := strings.HasPrefix(m, "o1") || strings.HasPrefix(m, "o3") || strings.HasPrefix(m, "o4") || m == "gpt-5"
	if isOpenAIReasoning && d.Temperature != nil && *d.Temperature != 1.0 {
		return true, fmt.Sprintf("Model %s does not support temperature=%.2f; only default (1) is supported", d.Model, *d.Temperature)
	}
	// 4. Reject unstripped cross-protocol foreign fields when strict_params is active.
	if d.Protocol == directive.ProtoOpenAIChat || d.Protocol == directive.ProtoOpenAIResponses {
		if _, hasTopK := d.RawBody["top_k"]; hasTopK {
			return true, "Unrecognized request argument supplied: top_k"
		}
		if _, hasAnthropicThinking := d.RawBody["thinking"]; hasAnthropicThinking {
			return true, "Unrecognized request argument supplied: thinking"
		}
	}
	if d.Protocol == directive.ProtoOpenAIResponses {
		if _, hasStop := d.RawBody["stop"]; hasStop {
			return true, "Unrecognized request argument supplied: stop (unsupported in Responses API)"
		}
	}
	return false, ""
}
