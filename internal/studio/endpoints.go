package studio

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ListEndpointsSanitized returns endpoints filtered by kind ("", "upstream", or "target") with secrets redacted.
func (s *Service) ListEndpointsSanitized(ctx context.Context, kind string) ([]StudioEndpoint, error) {
	items, err := s.repo.ListEndpoints(ctx, kind)
	if err != nil {
		return nil, err
	}
	out := make([]StudioEndpoint, 0, len(items))
	for _, ep := range items {
		out = append(out, ep.Sanitize())
	}
	return out, nil
}

// DefaultEndpoint returns the default endpoint for kind ("upstream" or "target"), falling back to the first one.
func (s *Service) DefaultEndpoint(ctx context.Context, kind string) (*StudioEndpoint, error) {
	items, err := s.repo.ListEndpoints(ctx, kind)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("no %s endpoint configured", kind)
	}
	for i := range items {
		if items[i].IsDefault {
			cp := items[i]
			return &cp, nil
		}
	}
	cp := items[0]
	return &cp, nil
}

// PingEndpoint probes connectivity and latency of a managed Upstream LLM or Target Gateway endpoint and persists telemetry.
func (s *Service) PingEndpoint(ctx context.Context, id string) (*StudioEndpoint, error) {
	ep, err := s.repo.GetEndpoint(ctx, id)
	if err != nil {
		return nil, err
	}

	client := &http.Client{Timeout: 6 * time.Second}
	base := strings.TrimRight(strings.TrimSpace(ep.BaseURL), "/")
	lowerBase := strings.ToLower(base)
	key := strings.TrimSpace(ep.APIKey)

	probe := func(path string) (int, float64, error) {
		t0 := time.Now()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
		if err != nil {
			return 0, 0, err
		}
		for hk, hv := range ep.Headers {
			req.Header.Set(hk, hv)
		}
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
			if strings.EqualFold(ep.Provider, "anthropic") || strings.Contains(lowerBase, "anthropic.com") {
				req.Header.Set("x-api-key", key)
				if req.Header.Get("anthropic-version") == "" {
					req.Header.Set("anthropic-version", "2023-06-01")
				}
			}
		}
		resp, err := client.Do(req)
		durMs := float64(time.Since(t0).Microseconds()) / 1000.0
		if err != nil {
			return 0, durMs, err
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		return resp.StatusCode, durMs, nil
	}

	var status int
	var durMs float64
	var probeErr error

	if ep.Kind == EndpointKindUpstream {
		if ep.Provider == "volcengine-ark" || strings.Contains(lowerBase, "volces.com") {
			status, durMs, probeErr = probe("/api/v3/models")
		} else {
			status, durMs, probeErr = probe("/v1/models")
			if probeErr == nil && (status == http.StatusNotFound || status == http.StatusMethodNotAllowed) {
				if st2, dur2, err2 := probe("/healthz"); err2 == nil {
					status, durMs = st2, dur2
				}
			}
		}
	} else {
		status, durMs, probeErr = probe("/healthz")
		if probeErr == nil && (status == http.StatusNotFound || status == http.StatusMethodNotAllowed) {
			if st2, dur2, err2 := probe("/v1/models"); err2 == nil {
				status, durMs = st2, dur2
			}
		}
	}

	ep.LastCheckedAt = time.Now().UTC().Format(time.RFC3339)
	ep.LastCheckLatency = durMs

	if probeErr != nil {
		ep.LastCheckStatus = "error"
		ep.LastCheckDetail = truncatePreview(probeErr.Error(), 120)
	} else if status >= 500 {
		ep.LastCheckStatus = "error"
		ep.LastCheckDetail = fmt.Sprintf("HTTP %d", status)
	} else {
		ep.LastCheckStatus = "ok"
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			if key != "" {
				ep.LastCheckDetail = fmt.Sprintf("在线 · 鉴权未通过 (HTTP %d)", status)
			} else {
				ep.LastCheckDetail = fmt.Sprintf("在线 · 需鉴权 (HTTP %d)", status)
			}
		} else {
			ep.LastCheckDetail = fmt.Sprintf("HTTP %d", status)
		}
	}

	saved, err := s.repo.UpsertEndpoint(ctx, *ep)
	if err != nil {
		return nil, err
	}
	san := saved.Sanitize()
	return &san, nil
}

// RewriteStandardV1Path normalizes vendor-prefixed paths (such as Volcengine Ark /api/v3/* and /api/compatible/v1/*)
// into standard OpenAI/Anthropic /v1/* paths when testing gateways that only expose canonical /v1 routes.
func RewriteStandardV1Path(p string) string {
	switch {
	case p == "/api/v3/chat/completions" || p == "/api/v3/bots/chat/completions":
		return "/v1/chat/completions"
	case p == "/api/v3/responses":
		return "/v1/responses"
	case strings.HasPrefix(p, "/api/v3/responses/"):
		return "/v1/responses/" + strings.TrimPrefix(p, "/api/v3/responses/")
	case p == "/api/compatible/v1/messages":
		return "/v1/messages"
	case p == "/api/v3/models":
		return "/v1/models"
	case strings.HasPrefix(p, "/api/v3/models/"):
		return "/v1/models/" + strings.TrimPrefix(p, "/api/v3/models/")
	case p == "/api/v3/completions":
		return "/v1/completions"
	default:
		return p
	}
}
