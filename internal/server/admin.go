package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"gateway/mock-llm/internal/cassette"
	"gateway/mock-llm/internal/directive"
)

func (s *Server) handleHealthz(w http.ResponseWriter) {
	resp := map[string]any{
		"status":  "ok",
		"service": "mock-llm",
		"protocols": []directive.Protocol{
			directive.ProtoOpenAIChat,
			directive.ProtoOpenAIResponses,
			directive.ProtoAnthropic,
			directive.ProtoGemini,
		},
		"scenarios": map[string][]string{
			"normal": {
				"text", "thinking", "tool_call", "parallel_tools",
				"thinking_then_tool", "structured_json", "refusal",
				"cache_usage", "max_tokens_stop", "bedrock_eventstream",
				"require_auth", "strict_params",
			},
			"http_faults": {
				"http_400", "http_401", "http_429", "http_500",
				"http_502_html", "http_503", "http_529",
				"prompt_too_long", "corrupt_json", "timeout_headers",
			},
			"sse_anomalies": {
				"sse_mid_error", "sse_tcp_reset", "sse_half_packet",
				"sse_corrupt_chunk", "sse_missing_done", "sse_missing_usage",
				"sse_keepalive_flood", "sse_stall", "sse_malformed_tool_json", "sse_out_of_order",
				"sse_oversized_event",
			},
			"sse_slicing": {
				"sse_lines", "sse_coalesced", "sse_utf8_split",
				"sse_crlf", "sse_mixed_eol", "sse_eof_unterminated",
			},
		},
	}
	writeJSONBytes(w, http.StatusOK, mustJSON(resp))
}

func (s *Server) handleReplayOpenAPI(w http.ResponseWriter) {
	if len(s.replayOpenAPISpec) == 0 {
		writeJSONBytes(w, http.StatusNotFound, []byte(`{"error":"replay/openapi.yaml not attached"}`))
		return
	}
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(s.replayOpenAPISpec)
}

func (s *Server) handleRecordOpenAPI(w http.ResponseWriter) {
	if len(s.recordOpenAPISpec) == 0 {
		writeJSONBytes(w, http.StatusNotFound, []byte(`{"error":"record/openapi.yaml not attached"}`))
		return
	}
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(s.recordOpenAPISpec)
}

func builtInModels() []map[string]any {
	return []map[string]any{
		{"id": "gpt-4o", "object": "model", "owned_by": "mock-openai"},
		{"id": "gpt-5", "object": "model", "owned_by": "mock-openai"},
		{"id": "claude-sonnet-4-5", "object": "model", "owned_by": "mock-anthropic"},
		{"id": "glm-5.3", "object": "model", "owned_by": "mock-glm"},
		{"id": "gemini-2.5-pro", "object": "model", "owned_by": "mock-google"},
		{"id": "deepseek-reasoner", "object": "model", "owned_by": "mock-deepseek"},
		{"id": "DeepSeek-V4-Flash-Vision-Exp", "object": "model", "owned_by": "sglang"},
		{"id": "qwen-plus", "object": "model", "owned_by": "mock-dashscope"},
	}
}

func (s *Server) handleModelsList(w http.ResponseWriter) {
	resp := map[string]any{
		"object": "list",
		"data":   builtInModels(),
	}
	writeJSONBytes(w, http.StatusOK, mustJSON(resp))
}

func (s *Server) handleModelGet(w http.ResponseWriter, r *http.Request) {
	modelID := strings.TrimPrefix(r.URL.Path, "/v1/models/")
	for _, m := range builtInModels() {
		if id, _ := m["id"].(string); id == modelID {
			writeJSONBytes(w, http.StatusOK, mustJSON(m))
			return
		}
	}
	writeJSONBytes(w, http.StatusNotFound, mustJSON(map[string]any{
		"error": map[string]any{
			"message": "The model '" + modelID + "' does not exist",
			"type":    "invalid_request_error",
		},
	}))
}

func (s *Server) handleListRequests(w http.ResponseWriter, r *http.Request) {
	items := s.store.snapshot()
	if r.URL.Query().Get("last") == "1" && len(items) > 0 {
		items = items[len(items)-1:]
	} else if limStr := r.URL.Query().Get("limit"); limStr != "" {
		if lim, err := strconv.Atoi(limStr); err == nil && lim > 0 && lim < len(items) {
			items = items[len(items)-lim:]
		}
	}
	writeJSONBytes(w, http.StatusOK, mustJSON(map[string]any{
		"count": len(items),
		"items": items,
	}))
}

func (s *Server) handleClearRequests(w http.ResponseWriter) {
	s.store.clear()
	writeJSONBytes(w, http.StatusOK, []byte(`{"ok":true,"cleared":true}`))
}

func (s *Server) handleQueueScenario(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 64*1024))
	var req QueuedFault
	if err := json.Unmarshal(raw, &req); err != nil || strings.TrimSpace(req.Scenario) == "" {
		writeJSONBytes(w, http.StatusBadRequest, []byte(`{"error":"invalid scenario payload"}`))
		return
	}
	if req.Remaining <= 0 {
		req.Remaining = 1
	}
	qLen := s.store.enqueue(req)
	writeJSONBytes(w, http.StatusOK, mustJSON(map[string]any{
		"ok":          true,
		"queued":      req.Scenario,
		"times":       req.Remaining,
		"queue_depth": qLen,
	}))
}

// ── Replay Suite Control Endpoints ───────────────────────────────────────────

func (s *Server) handleReplayCassettesStatus(w http.ResponseWriter) {
	st, err := s.replayer.Status()
	if err != nil {
		writeJSONBytes(w, http.StatusInternalServerError, mustJSON(map[string]any{"error": err.Error()}))
		return
	}
	writeJSONBytes(w, http.StatusOK, mustJSON(st))
}

func (s *Server) handleReplayLoad(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 64*1024))
	var req cassette.LoadReplayRequest
	if err := json.Unmarshal(raw, &req); err != nil || strings.TrimSpace(req.Cassette) == "" {
		writeJSONBytes(w, http.StatusBadRequest, []byte(`{"error":"cassette field is required"}`))
		return
	}
	tape, err := s.replayer.Load(req)
	if err != nil {
		writeJSONBytes(w, http.StatusNotFound, mustJSON(map[string]any{"error": err.Error()}))
		return
	}
	writeJSONBytes(w, http.StatusOK, mustJSON(map[string]any{
		"ok":                true,
		"loaded_cassette":   tape.ID,
		"match_mode":        s.replayer.MatchMode(),
		"interactions":      len(tape.Interactions),
		"repeat_track_tail": tape.RepeatTrackTail,
	}))
}

func (s *Server) handleReplayReset(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 16*1024))
	var req struct {
		RewindOnly bool `json:"rewind_only"`
	}
	if len(bytes.TrimSpace(raw)) > 0 {
		_ = json.Unmarshal(raw, &req)
	}
	s.replayer.Reset(req.RewindOnly)
	st, _ := s.replayer.Status()
	writeJSONBytes(w, http.StatusOK, mustJSON(map[string]any{
		"ok":            true,
		"rewind_only":   req.RewindOnly,
		"replay_loaded": st.Loaded,
	}))
}

// ── Record Suite Control Endpoints ───────────────────────────────────────────

func (s *Server) handleRecordStatus(w http.ResponseWriter) {
	writeJSONBytes(w, http.StatusOK, mustJSON(s.recorder.Status()))
}

func (s *Server) handleRecordConfig(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 256*1024))
	var cfg cassette.UpstreamConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		writeJSONBytes(w, http.StatusBadRequest, mustJSON(map[string]any{"error": "invalid upstream config JSON: " + err.Error()}))
		return
	}
	s.recorder.SetUpstreamConfig(cfg)
	writeJSONBytes(w, http.StatusOK, mustJSON(map[string]any{
		"ok":              true,
		"upstream_config": s.recorder.Status().UpstreamConfig,
	}))
}

func (s *Server) handleRecordStart(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 64*1024))
	var req cassette.StartRecordRequest
	if err := json.Unmarshal(raw, &req); err != nil || strings.TrimSpace(req.Cassette) == "" {
		writeJSONBytes(w, http.StatusBadRequest, []byte(`{"error":"cassette field is required"}`))
		return
	}
	st, err := s.recorder.Start(req)
	if err != nil {
		writeJSONBytes(w, http.StatusBadRequest, mustJSON(map[string]any{"error": err.Error()}))
		return
	}
	writeJSONBytes(w, http.StatusOK, mustJSON(map[string]any{
		"ok":     true,
		"status": st,
	}))
}

func (s *Server) handleRecordStop(w http.ResponseWriter) {
	path, tape, err := s.recorder.Stop()
	if err != nil {
		writeJSONBytes(w, http.StatusBadRequest, mustJSON(map[string]any{"error": err.Error()}))
		return
	}
	writeJSONBytes(w, http.StatusOK, mustJSON(map[string]any{
		"ok":           true,
		"cassette":     tape.ID,
		"saved_path":   path,
		"interactions": len(tape.Interactions),
	}))
}
