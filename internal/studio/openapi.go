package studio

import (
	"encoding/json"
	"net/http"

	"gateway/mock-llm/internal/server"
)

// StudioRouteCatalog returns all headless Studio management, recording, and replay runner routes.
func StudioRouteCatalog() []server.RouteDescriptor {
	return []server.RouteDescriptor{
		{Suite: "studio", Method: http.MethodGet, Path: "/api/v1/openapi.json"},
		{Suite: "studio", Method: http.MethodGet, Path: "/api/v1/meta"},
		{Suite: "studio", Method: http.MethodGet, Path: "/api/v1/scenarios"},
		{Suite: "studio", Method: http.MethodGet, Path: "/api/v1/scenario-groups"},
		{Suite: "studio", Method: http.MethodGet, Path: "/api/v1/coverage-matrix"},
		{Suite: "studio", Method: http.MethodPost, Path: "/api/v1/scenarios"},
		{Suite: "studio", Method: http.MethodGet, Path: "/api/v1/scenarios/{id}"},
		{Suite: "studio", Method: http.MethodPut, Path: "/api/v1/scenarios/{id}"},
		{Suite: "studio", Method: http.MethodDelete, Path: "/api/v1/scenarios/{id}"},
		{Suite: "studio", Method: http.MethodGet, Path: "/api/v1/suites"},
		{Suite: "studio", Method: http.MethodPost, Path: "/api/v1/suites"},
		{Suite: "studio", Method: http.MethodDelete, Path: "/api/v1/suites/{id}"},
		{Suite: "studio", Method: http.MethodPost, Path: "/api/v1/import/legacy"},
		{Suite: "studio", Method: http.MethodPost, Path: "/api/v1/record/parse-curl"},
		{Suite: "studio", Method: http.MethodPost, Path: "/api/v1/record/execute"},
		{Suite: "studio", Method: http.MethodPost, Path: "/api/v1/replay/runs"},
		{Suite: "studio", Method: http.MethodGet, Path: "/api/v1/replay/runs"},
		{Suite: "studio", Method: http.MethodGet, Path: "/api/v1/replay/runs/{id}"},
		{Suite: "studio", Method: http.MethodPost, Path: "/api/v1/replay/mount"},
		{Suite: "studio", Method: http.MethodPost, Path: "/api/v1/replay/unmount"},
		{Suite: "studio", Method: http.MethodGet, Path: "/api/v1/endpoints"},
		{Suite: "studio", Method: http.MethodPost, Path: "/api/v1/endpoints"},
		{Suite: "studio", Method: http.MethodGet, Path: "/api/v1/endpoints/{id}"},
		{Suite: "studio", Method: http.MethodPut, Path: "/api/v1/endpoints/{id}"},
		{Suite: "studio", Method: http.MethodDelete, Path: "/api/v1/endpoints/{id}"},
		{Suite: "studio", Method: http.MethodPost, Path: "/api/v1/endpoints/{id}/ping"},
	}
}

// BuildOpenAPISpec generates a machine-readable OpenAPI 3.1.0 JSON document for AI agents and automated callers.
func BuildOpenAPISpec(baseURL string) []byte {
	if baseURL == "" {
		baseURL = "http://127.0.0.1:18080"
	}
	doc := map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":       "Mock LLM Studio — Headless Record & Replay Management API",
			"version":     "1.0.0",
			"description": "100% headless REST API powering the Mock LLM Studio UI. Every UI filter, search, scenario/suite CRUD, cURL import, live recording, and batch replay test action is directly callable by AI agents, CLI tools, and CI pipelines.",
		},
		"servers": []map[string]string{
			{"url": baseURL, "description": "Local Mock LLM Studio server"},
		},
		"paths": map[string]any{
			"/api/v1/openapi.json": map[string]any{
				"get": map[string]any{"operationId": "getStudioOpenAPI", "summary": "Download this Studio OpenAPI 3.1.0 JSON specification"},
			},
			"/api/v1/meta": map[string]any{
				"get": map[string]any{"operationId": "getStudioMeta", "summary": "Get storage backend info (file/mysql), mounted replay state, and all facet counts (providers, protocols, SSE faults, suites)"},
			},
			"/api/v1/scenarios": map[string]any{
				"get": map[string]any{
					"operationId": "listScenarios",
					"summary":     "Search, multi-facet filter, and paginate scenarios",
					"parameters": []map[string]any{
						{"name": "provider", "in": "query", "schema": map[string]any{"type": "string"}, "description": "Comma-separated providers (e.g. sglang,volcengine-ark,synthetic; aliases like volcanoEngine/ark/火山方舟 are normalized automatically)"},
						{"name": "protocol", "in": "query", "schema": map[string]any{"type": "string"}, "description": "Comma-separated protocols (chat,responses,message,gemini)"},
						{"name": "category", "in": "query", "schema": map[string]any{"type": "string"}, "description": "Capability module (s1_basic, s2_thinking, s3_tools, s4_limits_structured, s5_cache, s6_multimodal, s7_errors_edge, s8_auxiliary, s9_sse_faults)"},
						{"name": "wire_format", "in": "query", "schema": map[string]any{"type": "string"}, "description": "SSE | JSON | EMPTY"},
						{"name": "vendor_only", "in": "query", "schema": map[string]any{"type": "string"}, "description": "all | common | any | doubao | sglang"},
						{"name": "sse_fault", "in": "query", "schema": map[string]any{"type": "string"}, "description": "all | any | none | specific fault type"},
						{"name": "has_tools", "in": "query", "schema": map[string]any{"type": "boolean"}},
						{"name": "has_thinking", "in": "query", "schema": map[string]any{"type": "boolean"}},
						{"name": "has_multimodal", "in": "query", "schema": map[string]any{"type": "boolean"}},
						{"name": "suite", "in": "query", "schema": map[string]any{"type": "string"}},
						{"name": "status_group", "in": "query", "schema": map[string]any{"type": "string"}, "description": "all | 2xx | 4xx | rst | 5xx"},
						{"name": "thinking_intent", "in": "query", "schema": map[string]any{"type": "string"}, "description": "Closed enum for s2_thinking: default | disable | enable | effort | history"},
						{"name": "thinking_mechanism", "in": "query", "schema": map[string]any{"type": "string"}, "description": "Closed enum for s2_thinking: none | effort_param | thinking_obj | ctk_deepseek | ctk_qwen_glm | history_turn"},
						{"name": "thinking_level", "in": "query", "schema": map[string]any{"type": "string"}, "description": "Closed enum for s2_thinking: default | off | on | budget | adaptive | minimal | low | medium | high | xhigh | with_sig | no_sig | omitted"},
						{"name": "thinking_effect", "in": "query", "schema": map[string]any{"type": "string"}, "description": "Closed enum for s2_thinking observed upstream outcome: thought | suppressed | silent_noop | rejected"},
						{"name": "group_key", "in": "query", "schema": map[string]any{"type": "string"}, "description": "Exact logical scenario group key (e.g. s1_basic--单轮同步基础对话)"},
						{"name": "q", "in": "query", "schema": map[string]any{"type": "string"}},
						{"name": "page", "in": "query", "schema": map[string]any{"type": "integer", "default": 1}},
						{"name": "page_size", "in": "query", "schema": map[string]any{"type": "integer", "default": 15, "maximum": 1000}},
						{"name": "include_payload", "in": "query", "schema": map[string]any{"type": "boolean", "default": false}},
					},
				},
				"post": map[string]any{"operationId": "createScenario", "summary": "Create or upsert a scenario programmatically"},
			},
			"/api/v1/scenario-groups": map[string]any{
				"get": map[string]any{
					"operationId": "listScenarioGroups",
					"summary":     "List scenarios grouped into a 2-level hierarchy (Level-1 logical scenario groups -> Level-2 protocol x provider/suite cases) with server-side group pagination and full filter parity",
					"parameters": []map[string]any{
						{"name": "provider", "in": "query", "schema": map[string]any{"type": "string"}},
						{"name": "protocol", "in": "query", "schema": map[string]any{"type": "string"}},
						{"name": "category", "in": "query", "schema": map[string]any{"type": "string"}},
						{"name": "wire_format", "in": "query", "schema": map[string]any{"type": "string"}},
						{"name": "vendor_only", "in": "query", "schema": map[string]any{"type": "string"}},
						{"name": "sse_fault", "in": "query", "schema": map[string]any{"type": "string"}},
						{"name": "suite", "in": "query", "schema": map[string]any{"type": "string"}},
						{"name": "status_group", "in": "query", "schema": map[string]any{"type": "string"}, "description": "all | 2xx | 4xx | rst | 5xx"},
						{"name": "thinking_intent", "in": "query", "schema": map[string]any{"type": "string"}, "description": "default | disable | enable | effort | history"},
						{"name": "thinking_mechanism", "in": "query", "schema": map[string]any{"type": "string"}, "description": "none | effort_param | thinking_obj | ctk_deepseek | ctk_qwen_glm | history_turn"},
						{"name": "thinking_level", "in": "query", "schema": map[string]any{"type": "string"}, "description": "default | off | on | budget | adaptive | minimal | low | medium | high | xhigh | with_sig | no_sig | omitted"},
						{"name": "thinking_effect", "in": "query", "schema": map[string]any{"type": "string"}, "description": "thought | suppressed | silent_noop | rejected"},
						{"name": "group_key", "in": "query", "schema": map[string]any{"type": "string"}},
						{"name": "q", "in": "query", "schema": map[string]any{"type": "string"}, "description": "Full-text search across group ID (e.g. G001/G006), group title, scenario seq_no, case_id, model, tags, or negative_spec fields"},
						{"name": "page", "in": "query", "schema": map[string]any{"type": "integer", "default": 1}},
						{"name": "page_size", "in": "query", "schema": map[string]any{"type": "integer", "default": 15, "maximum": 1000}},
					},
				},
			},
			"/api/v1/coverage-matrix": map[string]any{
				"get": map[string]any{
					"operationId": "getCoverageMatrix",
					"summary":     "Compute a dynamic Cartesian-product coverage matrix over any subset of pure input dimensions (protocol, provider, stream, max_tokens, effort, thinking, functions, tool_choice, format, multimodal, temperature); observed status counts are aggregated in each row's status_buckets",
					"parameters": []map[string]any{
						{"name": "dims", "in": "query", "schema": map[string]any{"type": "string"}, "description": "Comma-separated dimension keys (defaults to all 11 input dimensions)"},
						{"name": "provider", "in": "query", "schema": map[string]any{"type": "string"}},
						{"name": "protocol", "in": "query", "schema": map[string]any{"type": "string"}},
						{"name": "category", "in": "query", "schema": map[string]any{"type": "string"}},
						{"name": "q", "in": "query", "schema": map[string]any{"type": "string"}},
						{"name": "page", "in": "query", "schema": map[string]any{"type": "integer", "default": 1}},
						{"name": "page_size", "in": "query", "schema": map[string]any{"type": "integer", "default": 50, "maximum": 500}},
					},
				},
			},
			"/api/v1/scenarios/{id}": map[string]any{
				"get":    map[string]any{"operationId": "getScenario", "summary": "Get full scenario details including verbatim request, full response/SSE frames, multi-turn interactions, and copyable cURL"},
				"put":    map[string]any{"operationId": "updateScenario", "summary": "Update scenario metadata, note, structured negative_spec (extra/missing/invalid field+value+violation), classification tags, request, or response (accepts either flat partial fields or a wrapped {\"scenario\": {...}} envelope from GET)"},
				"delete": map[string]any{"operationId": "deleteScenario", "summary": "Delete a scenario by ID"},
			},
			"/api/v1/suites": map[string]any{
				"get":  map[string]any{"operationId": "listSuites", "summary": "List all test suites (测试集) with scenario counts"},
				"post": map[string]any{"operationId": "upsertSuite", "summary": "Create or update a test suite, optionally assigning scenario_ids into it"},
			},
			"/api/v1/suites/{id}": map[string]any{
				"delete": map[string]any{"operationId": "deleteSuite", "summary": "Delete a test suite descriptor"},
			},
			"/api/v1/import/legacy": map[string]any{
				"post": map[string]any{"operationId": "importLegacyScenarios", "summary": "Idempotently bootstrap Studio storage from recorded cassettes under replay/cassettes/ and built-in SSE transport faults"},
			},
			"/api/v1/record/parse-curl": map[string]any{
				"post": map[string]any{"operationId": "parseCurlCommand", "summary": "Parse a cURL command into structured protocol, API_BASE_URL, API_KEY, Model, request_body (string) + request_body_json (object), and trait flags"},
			},
			"/api/v1/record/execute": map[string]any{
				"post": map[string]any{"operationId": "executeRecord", "summary": "Send a live LLM request against upstream_endpoint_id or api_base_url, scrub credentials, enrich category/vendor_only/traits/note/negative_spec, persist to Studio repo, and optionally upsert directly into replay/cassettes/<write_cassette>.json (request_body accepts a JSON object or stringified JSON directly from parse-curl; also supports case_id, category, vendor_only, note, negative_spec, raw_request_body, skip_default_headers, write_cassette)"},
			},
			"/api/v1/replay/runs": map[string]any{
				"post": map[string]any{"operationId": "executeReplayRun", "summary": "Run a headless replay test across a test suite (or 'all' for full catalog) against target_endpoint_id or api_base_url, coordinating the built-in Mock LLM server per scenario when use_mock_server=true"},
				"get":  map[string]any{"operationId": "listReplayRuns", "summary": "List recent replay test runs"},
			},
			"/api/v1/replay/runs/{id}": map[string]any{
				"get": map[string]any{"operationId": "getReplayRun", "summary": "Get detailed per-case pass/fail results of a replay run"},
			},
			"/api/v1/replay/mount": map[string]any{
				"post": map[string]any{"operationId": "mountReplaySuite", "summary": "Mount a Studio test suite (or 'all'), scenario_id, or inline scenario into the built-in Mock LLM Replayer"},
			},
			"/api/v1/replay/unmount": map[string]any{
				"post": map[string]any{"operationId": "unmountReplaySuite", "summary": "Unload active replay suite from the built-in Mock LLM Replayer"},
			},
			"/api/v1/endpoints": map[string]any{
				"get": map[string]any{
					"operationId": "listEndpoints",
					"summary":     "List managed upstream LLM inference endpoints (upstream) and system-under-test gateway endpoints (target) with redacted credentials",
					"parameters": []map[string]any{
						{"name": "kind", "in": "query", "schema": map[string]any{"type": "string", "enum": []string{"upstream", "target"}}},
					},
				},
				"post": map[string]any{"operationId": "upsertEndpoint", "summary": "Create or upsert a managed upstream LLM inference endpoint (upstream) or system-under-test gateway endpoint (target)"},
			},
			"/api/v1/endpoints/{id}": map[string]any{
				"get":    map[string]any{"operationId": "getEndpoint", "summary": "Get a managed endpoint by ID (credentials redacted)"},
				"put":    map[string]any{"operationId": "updateEndpoint", "summary": "Update a managed endpoint (omitting api_key preserves existing secret; set clear_api_key=true to clear)"},
				"delete": map[string]any{"operationId": "deleteEndpoint", "summary": "Delete a managed endpoint"},
			},
			"/api/v1/endpoints/{id}/ping": map[string]any{
				"post": map[string]any{"operationId": "pingEndpoint", "summary": "Probe connectivity and latency of a managed upstream or target endpoint"},
			},
		},
	}
	raw, _ := json.MarshalIndent(doc, "", "  ")
	return append(raw, '\n')
}
