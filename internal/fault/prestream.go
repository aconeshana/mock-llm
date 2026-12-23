package fault

import (
	"net/http"
	"time"

	"gateway/mock-llm/internal/directive"
	"gateway/mock-llm/internal/protocol"
)

const jsonContentType = "application/json; charset=utf-8"

// Response describes an HTTP fault or validation failure evaluated prior to normal execution.
type Response struct {
	Status      int
	ContentType string
	Headers     map[string]string
	Body        []byte
	Note        string
	// Aborted indicates the client disconnected before any response should be written.
	Aborted bool
}

// EvaluatePreStream evaluates auth checks, parameter constraints, and HTTP-level error directives.
// When the returned bool is true, the caller should emit the response (unless Aborted is set) and skip normal handling.
func EvaluatePreStream(r *http.Request, d *directive.Directive) (*Response, bool) {
	// 1. Optional pre-response delay / header timeout simulation.
	if d.Has("timeout_headers") {
		delay := d.IntParam("delay_ms", 1500)
		select {
		case <-time.After(time.Duration(delay) * time.Millisecond):
		case <-r.Context().Done():
			return &Response{
				Status:  499,
				Note:    "client_canceled_during_timeout_headers",
				Aborted: true,
			}, true
		}
	} else if delay := d.IntParam("header_delay_ms", 0); delay > 0 {
		time.Sleep(time.Duration(delay) * time.Millisecond)
	}

	// 2. Explicit HTTP status fault injections.
	if d.Has("prompt_too_long") {
		return jsonErrorResponse(
			d.Protocol,
			400,
			"invalid_request_error",
			"prompt is too long: 270000 tokens > 262144 maximum",
			"prompt_too_long",
			nil,
		), true
	}
	if d.Has("http_400") {
		return jsonErrorResponse(d.Protocol, 400, "invalid_request_error", "Mock injected HTTP 400 bad request", "http_400", nil), true
	}
	if d.Has("http_401") {
		return jsonErrorResponse(d.Protocol, 401, "authentication_error", "Mock injected HTTP 401 invalid credentials", "http_401", nil), true
	}
	if d.Has("http_429") {
		retryAfter := d.Params["retry_after"]
		if retryAfter == "" {
			retryAfter = "2"
		}
		return jsonErrorResponse(
			d.Protocol,
			429,
			"rate_limit_error",
			"Mock injected HTTP 429 rate limit exceeded",
			"http_429",
			map[string]string{"Retry-After": retryAfter},
		), true
	}
	if d.Has("http_500") {
		return jsonErrorResponse(d.Protocol, 500, "api_error", "Mock injected HTTP 500 internal server error", "http_500", nil), true
	}
	if d.Has("http_502_html") {
		return &Response{
			Status:      502,
			ContentType: "text/html; charset=utf-8",
			Body:        []byte("<html><head><title>502 Bad Gateway</title></head><body><center><h1>502 Bad Gateway</h1></center><hr><center>nginx/mock-upstream</center></body></html>"),
			Note:        "http_502_html",
		}, true
	}
	if d.Has("http_503") {
		return jsonErrorResponse(d.Protocol, 503, "overloaded_error", "Mock injected HTTP 503 service unavailable", "http_503", nil), true
	}
	if d.Has("http_529") {
		return jsonErrorResponse(d.Protocol, 529, "overloaded_error", "Anthropic upstream overloaded (HTTP 529)", "http_529", nil), true
	}
	if d.Has("corrupt_json") {
		return &Response{
			Status:      200,
			ContentType: jsonContentType,
			Body:        []byte(`{"id":"corrupt_001","choices":[{"index":0,"message":{"content":"unterminated`),
			Note:        "corrupt_json",
		}, true
	}

	// 3. Strict wire authentication validation (`[mock:require_auth]`).
	if d.Has("require_auth") {
		if ok, reason := validateAuth(r, d); !ok {
			return jsonErrorResponse(d.Protocol, 401, "authentication_error", reason, "require_auth_failed:"+reason, nil), true
		}
	}

	// 4. Strict protocol & model parameter conflict validation (`[mock:strict_params]`).
	if d.Has("strict_params") || isImplicitStrictConflict(d) {
		if bad, reason := validateParams(d); bad {
			return jsonErrorResponse(d.Protocol, 400, "invalid_request_error", reason, "strict_params_400:"+reason, nil), true
		}
	}

	return nil, false
}

func jsonErrorResponse(proto directive.Protocol, status int, errType, message, note string, headers map[string]string) *Response {
	return &Response{
		Status:      status,
		ContentType: jsonContentType,
		Headers:     headers,
		Body:        protocol.BuildErrorJSON(proto, status, errType, message),
		Note:        note,
	}
}
