package studio

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"gateway/mock-llm/internal/directive"
)

// ParseCurlCommand parses a shell cURL command into structured recording form fields
// (protocol, API_BASE_URL, API_KEY, Model, Headers, formatted JSON body, and inferred traits).
func ParseCurlCommand(raw string) (*ParseCurlResponse, error) {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		return nil, errors.New("curl command is empty")
	}
	tokens, err := splitShellTokens(cleaned)
	if err != nil {
		return nil, fmt.Errorf("tokenize curl: %w", err)
	}
	if len(tokens) == 0 {
		return nil, errors.New("curl command has no tokens")
	}

	// Skip leading "curl" or env prefixes like FOO=bar.
	idx := 0
	for idx < len(tokens) {
		tok := tokens[idx]
		if tok == "curl" {
			idx++
			break
		}
		if strings.Contains(tok, "=") && !strings.HasPrefix(tok, "-") && !strings.HasPrefix(tok, "http") {
			idx++
			continue
		}
		break
	}

	method := ""
	targetURL := ""
	headers := make(map[string]string)
	var dataParts []string

	for idx < len(tokens) {
		tok := tokens[idx]
		idx++
		switch tok {
		case "-X", "--request":
			if idx < len(tokens) {
				method = strings.ToUpper(strings.TrimSpace(tokens[idx]))
				idx++
			}
		case "-H", "--header":
			if idx < len(tokens) {
				hk, hv, ok := strings.Cut(tokens[idx], ":")
				if ok {
					headers[strings.TrimSpace(hk)] = strings.TrimSpace(hv)
				}
				idx++
			}
		case "-d", "--data", "--data-raw", "--data-binary", "--data-ascii", "--json":
			if idx < len(tokens) {
				dataParts = append(dataParts, tokens[idx])
				if tok == "--json" {
					headers["Content-Type"] = "application/json"
				}
				idx++
			}
		case "--url":
			if idx < len(tokens) {
				targetURL = tokens[idx]
				idx++
			}
		case "-u", "--user", "-A", "--user-agent", "-e", "--referer", "-o", "--output", "-m", "--max-time", "--connect-timeout":
			// Skip flag value.
			if idx < len(tokens) {
				idx++
			}
		default:
			if strings.HasPrefix(tok, "--url=") {
				targetURL = strings.TrimPrefix(tok, "--url=")
				continue
			}
			if strings.HasPrefix(tok, "-X") && len(tok) > 2 {
				method = strings.ToUpper(strings.TrimSpace(tok[2:]))
				continue
			}
			if strings.HasPrefix(tok, "-H") && len(tok) > 2 {
				if hk, hv, ok := strings.Cut(tok[2:], ":"); ok {
					headers[strings.TrimSpace(hk)] = strings.TrimSpace(hv)
				}
				continue
			}
			if strings.HasPrefix(tok, "-d") && len(tok) > 2 {
				dataParts = append(dataParts, tok[2:])
				continue
			}
			if strings.HasPrefix(tok, "http://") || strings.HasPrefix(tok, "https://") {
				targetURL = tok
			}
		}
	}

	if targetURL == "" {
		return nil, errors.New("no http(s) URL found in curl command")
	}

	parsedURL, err := url.Parse(targetURL)
	if err != nil || parsedURL.Scheme == "" || parsedURL.Host == "" {
		return nil, fmt.Errorf("invalid URL %q", targetURL)
	}

	bodyStr := strings.Join(dataParts, "&")
	if method == "" {
		if bodyStr != "" {
			method = "POST"
		} else {
			method = "GET"
		}
	}

	// Extract API key from headers or Gemini ?key= query param, stripping sensitive headers from safeHeaders.
	apiKey := ""
	safeHeaders := make(map[string]string)
	for hk, hv := range headers {
		lower := strings.ToLower(hk)
		switch lower {
		case "authorization":
			v := strings.TrimSpace(hv)
			if strings.HasPrefix(strings.ToLower(v), "bearer ") {
				apiKey = strings.TrimSpace(v[7:])
			} else if apiKey == "" {
				apiKey = v
			}
		case "x-api-key", "api-key", "x-goog-api-key":
			if apiKey == "" {
				apiKey = strings.TrimSpace(hv)
			}
		default:
			if !strings.Contains(lower, "secret") && !strings.Contains(lower, "cookie") && !strings.HasPrefix(lower, "x-mock-record-") {
				safeHeaders[hk] = hv
			}
		}
	}

	qValues := parsedURL.Query()
	if qKey := qValues.Get("key"); qKey != "" {
		if apiKey == "" {
			apiKey = qKey
		}
		qValues.Del("key")
	}
	cleanQuery := qValues.Encode()

	// Split base URL vs canonical protocol path.
	rawPath := parsedURL.Path
	baseURL, endpointPath := splitBaseAndEndpointPath(parsedURL.Scheme+"://"+parsedURL.Host, rawPath)

	detProto, pathStream, _, pathModel := directive.DetectProtocol(endpointPath, cleanQuery)
	uiProto := NormalizeProtocol(detProto, endpointPath)

	prettyBody := strings.TrimSpace(bodyStr)
	var bodyMap map[string]any
	var bodyJSON json.RawMessage
	if prettyBody != "" && json.Valid([]byte(prettyBody)) {
		var indented bytes.Buffer
		if err := json.Indent(&indented, []byte(prettyBody), "", "  "); err == nil {
			prettyBody = indented.String()
		}
		bodyJSON = json.RawMessage(prettyBody)
		_ = json.Unmarshal([]byte(prettyBody), &bodyMap)
	}

	model := pathModel
	stream := pathStream
	if bodyMap != nil {
		if m, _ := bodyMap["model"].(string); m != "" {
			model = m
		}
		if st, ok := bodyMap["stream"].(bool); ok {
			stream = stream || st
		}
	}

	tmpScenario := &Scenario{
		Protocol: uiProto,
		Model:    model,
		Request: ScenarioRequest{
			Method:   method,
			Path:     endpointPath,
			Query:    cleanQuery,
			Headers:  safeHeaders,
			BodyJSON: json.RawMessage(bodyStr),
		},
	}
	if scHdr := safeHeaders["X-Mock-Scenario"]; scHdr != "" {
		tmpScenario.Request.MockScenario = scHdr
	}
	DetectAndEnrichTraits(tmpScenario)

	provider := inferProviderFromURLAndModel(parsedURL.Host, model)

	return &ParseCurlResponse{
		Method:          method,
		Protocol:        uiProto,
		APIBaseURL:      baseURL,
		Path:            endpointPath,
		Query:           cleanQuery,
		APIKey:          apiKey,
		Model:           model,
		Headers:         safeHeaders,
		RequestBody:     prettyBody,
		RequestBodyJSON: bodyJSON,
		Provider:        provider,
		HasSSEFault:     tmpScenario.HasSSEFault,
		SSEFaultType:    tmpScenario.SSEFaultType,
		HasTools:        tmpScenario.HasTools,
		HasThinking:     tmpScenario.HasThinking,
		HasMultimodal:   tmpScenario.HasMultimodal,
		Stream:          stream,
	}, nil
}

func splitBaseAndEndpointPath(origin, fullPath string) (baseURL string, endpointPath string) {
	if fullPath == "" {
		return origin, "/v1/chat/completions"
	}
	markers := []string{
		"/__mock/record/proxy/",
		"/api/compatible/v1/messages/count_tokens",
		"/api/compatible/v1/messages",
		"/api/v3/bots/chat/completions",
		"/api/v3/chat/completions",
		"/api/v3/responses",
		"/api/v3/tokenization",
		"/api/v3/models",
		"/v1/messages/count_tokens",
		"/v1/chat/completions",
		"/v1/responses",
		"/v1/messages",
		"/v1/completions",
		"/v1/models",
		"/v1beta/models/",
		"/model/",
	}
	for _, marker := range markers {
		if idx := strings.Index(fullPath, marker); idx >= 0 {
			if marker == "/__mock/record/proxy/" {
				return origin + fullPath[:idx], fullPath[idx+len("/__mock/record/proxy"):]
			}
			prefix := strings.TrimRight(fullPath[:idx], "/")
			return origin + prefix, fullPath[idx:]
		}
	}
	return origin, fullPath
}

func inferProviderFromURLAndModel(host, model string) string {
	lower := strings.ToLower(host + " " + model)
	switch {
	case strings.Contains(lower, "volces.com") || strings.Contains(lower, "ark.cn") || strings.Contains(lower, "doubao"):
		return "volcengine-ark"
	case strings.Contains(lower, "vllm"):
		return "vllm"
	case strings.Contains(lower, "trt") || strings.Contains(lower, "tensorrt"):
		return "tensor-RT"
	case strings.Contains(lower, "sglang") || strings.Contains(lower, "deepseek-v4"):
		return "sglang"
	case strings.Contains(lower, "anthropic"):
		return "anthropic"
	case strings.Contains(lower, "openai"):
		return "openai"
	case strings.Contains(lower, "googleapis") || strings.Contains(lower, "gemini"):
		return "google"
	default:
		return "sglang"
	}
}

// splitShellTokens tokenizes a shell cURL command respecting single/double quotes, $'...' strings, and line continuations.
func splitShellTokens(input string) ([]string, error) {
	// Normalize backslash-newline continuations.
	s := strings.ReplaceAll(input, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\\\n", " ")

	var tokens []string
	var cur strings.Builder
	inToken := false
	quote := byte(0) // 0, '\'', '"'

	flush := func() {
		if inToken {
			tokens = append(tokens, cur.String())
			cur.Reset()
			inToken = false
		}
	}

	for i := 0; i < len(s); i++ {
		ch := s[i]
		if quote != 0 {
			if quote == '\'' {
				if ch == '\'' {
					quote = 0
					continue
				}
				cur.WriteByte(ch)
				continue
			}
			// double quote
			if ch == '\\' && i+1 < len(s) {
				next := s[i+1]
				if next == '"' || next == '\\' || next == '$' || next == '`' {
					cur.WriteByte(next)
					i++
					continue
				}
			}
			if ch == '"' {
				quote = 0
				continue
			}
			cur.WriteByte(ch)
			continue
		}

		switch ch {
		case ' ', '\t', '\n':
			flush()
		case '$':
			// Support ANSI-C quoting $'...'
			if i+1 < len(s) && s[i+1] == '\'' {
				inToken = true
				i += 2
				for i < len(s) && s[i] != '\'' {
					if s[i] == '\\' && i+1 < len(s) {
						i++
						switch s[i] {
						case 'n':
							cur.WriteByte('\n')
						case 'r':
							cur.WriteByte('\r')
						case 't':
							cur.WriteByte('\t')
						default:
							cur.WriteByte(s[i])
						}
					} else {
						cur.WriteByte(s[i])
					}
					i++
				}
				continue
			}
			inToken = true
			cur.WriteByte(ch)
		case '\'', '"':
			quote = ch
			inToken = true
		case '\\':
			inToken = true
			if i+1 < len(s) {
				i++
				cur.WriteByte(s[i])
			}
		default:
			inToken = true
			cur.WriteByte(ch)
		}
	}
	if quote != 0 {
		return nil, errors.New("unterminated quote in curl command")
	}
	flush()
	return tokens, nil
}
