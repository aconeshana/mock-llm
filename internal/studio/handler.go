package studio

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// Handler exposes every Studio capability as a headless REST JSON HTTP handler under /api/v1/*.
type Handler struct {
	svc *Service
}

// NewHandler creates an HTTP handler wrapping svc.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	switch {
	case (p == "/api/v1/openapi.json" || p == "/studio/openapi.json") && r.Method == http.MethodGet:
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(BuildOpenAPISpec(h.svc.SelfBaseURL()))
		return

	case p == "/api/v1/meta" && r.Method == http.MethodGet:
		h.handleMeta(w, r)
		return

	case p == "/api/v1/scenarios" && r.Method == http.MethodGet:
		h.handleListScenarios(w, r)
		return

	case p == "/api/v1/scenario-groups" && r.Method == http.MethodGet:
		h.handleListScenarioGroups(w, r)
		return

	case p == "/api/v1/coverage-matrix" && r.Method == http.MethodGet:
		h.handleCoverageMatrix(w, r)
		return

	case p == "/api/v1/scenarios" && r.Method == http.MethodPost:
		h.handleCreateScenario(w, r)
		return

	case strings.HasPrefix(p, "/api/v1/scenarios/"):
		rawID := strings.TrimPrefix(p, "/api/v1/scenarios/")
		id, err := url.PathUnescape(rawID)
		if err != nil || strings.TrimSpace(id) == "" {
			writeErr(w, http.StatusBadRequest, "invalid scenario id")
			return
		}
		switch r.Method {
		case http.MethodGet:
			h.handleGetScenario(w, r, id)
		case http.MethodPut:
			h.handleUpdateScenario(w, r, id)
		case http.MethodDelete:
			h.handleDeleteScenario(w, r, id)
		default:
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		}
		return

	case p == "/api/v1/suites" && r.Method == http.MethodGet:
		h.handleListSuites(w, r)
		return

	case p == "/api/v1/suites" && r.Method == http.MethodPost:
		h.handleUpsertSuite(w, r)
		return

	case strings.HasPrefix(p, "/api/v1/suites/") && r.Method == http.MethodDelete:
		rawID := strings.TrimPrefix(p, "/api/v1/suites/")
		id, _ := url.PathUnescape(rawID)
		h.handleDeleteSuite(w, r, id)
		return

	case p == "/api/v1/import/legacy" && r.Method == http.MethodPost:
		h.handleImportLegacy(w, r)
		return

	case p == "/api/v1/record/parse-curl" && r.Method == http.MethodPost:
		h.handleParseCurl(w, r)
		return

	case p == "/api/v1/record/execute" && r.Method == http.MethodPost:
		h.handleRecordExecute(w, r)
		return

	case p == "/api/v1/replay/runs" && r.Method == http.MethodPost:
		h.handleReplayRunExecute(w, r)
		return

	case p == "/api/v1/replay/runs" && r.Method == http.MethodGet:
		h.handleListReplayRuns(w, r)
		return

	case strings.HasPrefix(p, "/api/v1/replay/runs/") && r.Method == http.MethodGet:
		id := strings.TrimPrefix(p, "/api/v1/replay/runs/")
		h.handleGetReplayRun(w, r, id)
		return

	case p == "/api/v1/replay/mount" && r.Method == http.MethodPost:
		h.handleReplayMount(w, r)
		return

	case p == "/api/v1/replay/unmount" && r.Method == http.MethodPost:
		h.handleReplayUnmount(w, r)
		return

	case p == "/api/v1/endpoints" && r.Method == http.MethodGet:
		h.handleListEndpoints(w, r)
		return

	case p == "/api/v1/endpoints" && r.Method == http.MethodPost:
		h.handleUpsertEndpoint(w, r)
		return

	case strings.HasPrefix(p, "/api/v1/endpoints/"):
		rest := strings.TrimPrefix(p, "/api/v1/endpoints/")
		if strings.HasSuffix(rest, "/ping") && r.Method == http.MethodPost {
			rawID := strings.TrimSuffix(rest, "/ping")
			id, err := url.PathUnescape(rawID)
			if err != nil || strings.TrimSpace(id) == "" {
				writeErr(w, http.StatusBadRequest, "invalid endpoint id")
				return
			}
			h.handlePingEndpoint(w, r, id)
			return
		}
		id, err := url.PathUnescape(rest)
		if err != nil || strings.TrimSpace(id) == "" {
			writeErr(w, http.StatusBadRequest, "invalid endpoint id")
			return
		}
		switch r.Method {
		case http.MethodGet:
			h.handleGetEndpoint(w, r, id)
		case http.MethodPut:
			h.handleUpdateEndpoint(w, r, id)
		case http.MethodDelete:
			h.handleDeleteEndpoint(w, r, id)
		default:
			writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		}
		return
	}

	writeErr(w, http.StatusNotFound, "studio api endpoint not found: "+r.Method+" "+p)
}

func (h *Handler) handleMeta(w http.ResponseWriter, r *http.Request) {
	facets, err := h.svc.repo.ListFacets(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	endpoints, _ := h.svc.ListEndpointsSanitized(r.Context(), "")
	writeJSON(w, http.StatusOK, map[string]any{
		"storage_backend":    h.svc.repo.BackendName(),
		"supported_backends": []string{"file", "mysql"},
		"self_base_url":      h.svc.SelfBaseURL(),
		"mount_status":       h.svc.CurrentMountStatus(),
		"facets":             facets,
		"endpoints":          endpoints,
		"openapi_url":        "/api/v1/openapi.json",
	})
}

func parseScenarioFilterFromQuery(q url.Values) ScenarioFilter {
	filter := ScenarioFilter{
		Providers:      parseCSVQuery(q["provider"]),
		Protocols:      parseCSVQuery(q["protocol"]),
		Category:       strings.TrimSpace(q.Get("category")),
		VendorOnly:     strings.TrimSpace(q.Get("vendor_only")),
		SSEFault:       strings.TrimSpace(q.Get("sse_fault")),
		HasTools:       parseOptionalBool(q.Get("has_tools")),
		HasThinking:    parseOptionalBool(q.Get("has_thinking")),
		HasMultimodal:  parseOptionalBool(q.Get("has_multimodal")),
		Suite:          strings.TrimSpace(q.Get("suite")),
		WireFormat:     strings.TrimSpace(q.Get("wire_format")),
		SourceType:     strings.TrimSpace(q.Get("source_type")),
		StatusGroup:       strings.TrimSpace(q.Get("status_group")),
		ThinkingIntent:    strings.TrimSpace(q.Get("thinking_intent")),
		ThinkingMechanism: strings.TrimSpace(q.Get("thinking_mechanism")),
		ThinkingLevel:     strings.TrimSpace(q.Get("thinking_level")),
		ThinkingEffect:    strings.TrimSpace(q.Get("thinking_effect")),
		GroupKey:          strings.TrimSpace(q.Get("group_key")),
		Query:          strings.TrimSpace(q.Get("q")),
		IncludePayload: q.Get("include_payload") == "true" || q.Get("include_payload") == "1",
	}
	if p, err := strconv.Atoi(q.Get("page")); err == nil {
		filter.Page = p
	}
	if ps, err := strconv.Atoi(q.Get("page_size")); err == nil {
		filter.PageSize = ps
	}
	return filter
}

func (h *Handler) handleListScenarios(w http.ResponseWriter, r *http.Request) {
	filter := parseScenarioFilterFromQuery(r.URL.Query())
	page, err := h.svc.repo.ListScenarios(r.Context(), filter)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (h *Handler) handleListScenarioGroups(w http.ResponseWriter, r *http.Request) {
	filter := parseScenarioFilterFromQuery(r.URL.Query())
	page, err := h.svc.repo.ListScenarioGroups(r.Context(), filter)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (h *Handler) handleGetScenario(w http.ResponseWriter, r *http.Request, id string) {
	sc, err := h.svc.repo.GetScenario(r.Context(), id)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, ErrNotFound) {
			status = http.StatusNotFound
		}
		writeErr(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"scenario": sc,
		"curl":     BuildCurlCommand(sc, h.svc.SelfBaseURL()),
	})
}

func (h *Handler) handleCreateScenario(w http.ResponseWriter, r *http.Request) {
	var sc Scenario
	if err := decodeBodyJSON(r, &sc, 8*1024*1024); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(sc.Name) == "" {
		writeErr(w, http.StatusBadRequest, "name is required")
		return
	}
	if sc.SourceType == "" {
		sc.SourceType = SourceRecorded
	}
	DetectAndEnrichTraits(&sc)
	saved, err := h.svc.repo.UpsertScenario(r.Context(), &sc)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"scenario": saved,
		"curl":     BuildCurlCommand(saved, h.svc.SelfBaseURL()),
	})
}

func (h *Handler) handleUpdateScenario(w http.ResponseWriter, r *http.Request, id string) {
	existing, err := h.svc.repo.GetScenario(r.Context(), id)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, ErrNotFound) {
			status = http.StatusNotFound
		}
		writeErr(w, status, err.Error())
		return
	}
	type scenarioPatch struct {
		Name              *string           `json:"name"`
		GroupKey          *string           `json:"group_key"`
		GroupTitle        *string           `json:"group_title"`
		Description       *string           `json:"description"`
		Note              *string           `json:"note"`
		NegativeSpec      *NegativeSpec     `json:"negative_spec"`
		ClearNegativeSpec bool              `json:"clear_negative_spec"`
		Suite             *string           `json:"suite"`
		Provider      *string           `json:"provider"`
		Protocol      *string           `json:"protocol"`
		Category      *string           `json:"category"`
		VendorOnly    *string           `json:"vendor_only"`
		Model         *string           `json:"model"`
		HasSSEFault   *bool             `json:"has_sse_fault"`
		SSEFaultType  *string           `json:"sse_fault_type"`
		HasTools      *bool             `json:"has_tools"`
		HasThinking   *bool             `json:"has_thinking"`
		HasMultimodal *bool             `json:"has_multimodal"`
		Tags          []string             `json:"tags"`
		Assertions    *[]ScenarioAssertion `json:"assertions"`
		Request       *ScenarioRequest     `json:"request"`
		Response      *ScenarioResponse `json:"response"`
	}
	rawBytes, readErr := io.ReadAll(io.LimitReader(r.Body, 8*1024*1024))
	_ = r.Body.Close()
	if readErr != nil {
		writeErr(w, http.StatusBadRequest, "read request body: "+readErr.Error())
		return
	}
	var rawMap map[string]json.RawMessage
	if err := json.Unmarshal(rawBytes, &rawMap); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	var patch scenarioPatch
	// Support symmetric GET -> PUT workflows where callers send the wrapped {"scenario": {...}} object,
	// as well as flat partial patch objects (flat top-level fields overlay wrapped ones if both exist).
	if nested, ok := rawMap["scenario"]; ok {
		trimmed := bytes.TrimSpace(nested)
		if len(trimmed) > 0 && trimmed[0] == '{' {
			if err := json.Unmarshal(trimmed, &patch); err != nil {
				writeErr(w, http.StatusBadRequest, "invalid scenario object: "+err.Error())
				return
			}
		}
	}
	if err := json.Unmarshal(rawBytes, &patch); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	if patch.Name != nil && strings.TrimSpace(*patch.Name) != "" {
		existing.Name = strings.TrimSpace(*patch.Name)
	}
	if patch.GroupKey != nil {
		existing.GroupKey = strings.TrimSpace(*patch.GroupKey)
	}
	if patch.GroupTitle != nil {
		existing.GroupTitle = strings.TrimSpace(*patch.GroupTitle)
	}
	if patch.Description != nil {
		existing.Description = strings.TrimSpace(*patch.Description)
	}
	if patch.Note != nil {
		existing.Note = strings.TrimSpace(*patch.Note)
	}
	if patch.ClearNegativeSpec {
		existing.NegativeSpec = nil
	} else if patch.NegativeSpec != nil {
		act := NormalizeNegativeAction(patch.NegativeSpec.Action)
		field := strings.TrimSpace(patch.NegativeSpec.Field)
		if act == "" && field == "" {
			existing.NegativeSpec = nil
		} else {
			if act == "" {
				act = NegActionInvalid
			}
			existing.NegativeSpec = &NegativeSpec{
				Action:    act,
				Field:     field,
				Value:     strings.TrimSpace(patch.NegativeSpec.Value),
				Violation: strings.TrimSpace(patch.NegativeSpec.Violation),
			}
		}
	}
	if patch.Suite != nil && strings.TrimSpace(*patch.Suite) != "" {
		existing.Suite = strings.TrimSpace(*patch.Suite)
	}
	if patch.Provider != nil && strings.TrimSpace(*patch.Provider) != "" {
		existing.Provider = NormalizeProvider(*patch.Provider)
	}
	if patch.Protocol != nil && strings.TrimSpace(*patch.Protocol) != "" {
		existing.Protocol = NormalizeProtocol("", *patch.Protocol)
	}
	if patch.Category != nil && strings.TrimSpace(*patch.Category) != "" {
		existing.Category = strings.TrimSpace(*patch.Category)
	}
	if patch.VendorOnly != nil {
		existing.VendorOnly = strings.TrimSpace(*patch.VendorOnly)
	}
	if patch.Model != nil {
		existing.Model = strings.TrimSpace(*patch.Model)
	}
	if patch.HasSSEFault != nil {
		existing.HasSSEFault = *patch.HasSSEFault
	}
	if patch.SSEFaultType != nil {
		existing.SSEFaultType = strings.TrimSpace(*patch.SSEFaultType)
	}
	if patch.HasTools != nil {
		existing.HasTools = *patch.HasTools
	}
	if patch.HasThinking != nil {
		existing.HasThinking = *patch.HasThinking
	}
	if patch.HasMultimodal != nil {
		existing.HasMultimodal = *patch.HasMultimodal
	}
	if patch.Tags != nil {
		existing.Tags = patch.Tags
	}
	if patch.Assertions != nil {
		existing.Assertions = append([]ScenarioAssertion(nil), (*patch.Assertions)...)
	}
	if patch.Request != nil {
		existing.Request = *patch.Request
	}
	if patch.Response != nil {
		existing.Response = *patch.Response
	}
	saved, err := h.svc.repo.UpsertScenario(r.Context(), existing)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"scenario": saved,
		"curl":     BuildCurlCommand(saved, h.svc.SelfBaseURL()),
	})
}

func (h *Handler) handleDeleteScenario(w http.ResponseWriter, r *http.Request, id string) {
	if err := h.svc.repo.DeleteScenario(r.Context(), id); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, ErrNotFound) {
			status = http.StatusNotFound
		}
		writeErr(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "deleted": id})
}

func (h *Handler) handleListSuites(w http.ResponseWriter, r *http.Request) {
	suites, err := h.svc.repo.ListSuites(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": suites,
		"total": len(suites),
	})
}

func (h *Handler) handleUpsertSuite(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		TestSuite
		AssignScenarioIDs []string `json:"assign_scenario_ids,omitempty"`
	}
	if err := decodeBodyJSON(r, &payload, 512*1024); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	saved, err := h.svc.repo.UpsertSuite(r.Context(), payload.TestSuite)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	assigned := 0
	for _, scID := range payload.AssignScenarioIDs {
		sc, getErr := h.svc.repo.GetScenario(r.Context(), scID)
		if getErr != nil {
			continue
		}
		sc.Suite = saved.ID
		if _, upErr := h.svc.repo.UpsertScenario(r.Context(), sc); upErr == nil {
			assigned++
		}
	}
	if assigned > 0 {
		saved.ScenarioCount += assigned
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"suite":    saved,
		"assigned": assigned,
	})
}

func (h *Handler) handleDeleteSuite(w http.ResponseWriter, r *http.Request, id string) {
	if err := h.svc.repo.DeleteSuite(r.Context(), id); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, ErrNotFound) {
			status = http.StatusNotFound
		}
		writeErr(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "deleted": id})
}

func (h *Handler) handleImportLegacy(w http.ResponseWriter, r *http.Request) {
	report, err := h.svc.ImportLegacy(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (h *Handler) handleParseCurl(w http.ResponseWriter, r *http.Request) {
	var req ParseCurlRequest
	if err := decodeBodyJSON(r, &req, 2*1024*1024); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	parsed, err := ParseCurlCommand(req.Curl)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, parsed)
}

func (h *Handler) handleRecordExecute(w http.ResponseWriter, r *http.Request) {
	var req RecordExecuteRequest
	if err := decodeBodyJSON(r, &req, 8*1024*1024); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	saved, err := h.svc.ExecuteRecord(r.Context(), req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"scenario": saved,
		"curl":     BuildCurlCommand(saved, h.svc.SelfBaseURL()),
	})
}

func (h *Handler) handleReplayRunExecute(w http.ResponseWriter, r *http.Request) {
	var req ReplayRunRequest
	if err := decodeBodyJSON(r, &req, 1*1024*1024); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	run, err := h.svc.ExecuteReplayRun(r.Context(), req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (h *Handler) handleListReplayRuns(w http.ResponseWriter, r *http.Request) {
	limit := 20
	if limStr := r.URL.Query().Get("limit"); limStr != "" {
		if n, err := strconv.Atoi(limStr); err == nil && n > 0 {
			limit = n
		}
	}
	runs, err := h.svc.repo.ListReplayRuns(r.Context(), limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": runs,
		"total": len(runs),
	})
}

func (h *Handler) handleGetReplayRun(w http.ResponseWriter, r *http.Request, id string) {
	run, err := h.svc.repo.GetReplayRun(r.Context(), id)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, ErrNotFound) {
			status = http.StatusNotFound
		}
		writeErr(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (h *Handler) handleReplayMount(w http.ResponseWriter, r *http.Request) {
	var req MountReplayRequest
	if err := decodeBodyJSON(r, &req, 4*1024*1024); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	st, err := h.svc.MountReplay(r.Context(), req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (h *Handler) handleReplayUnmount(w http.ResponseWriter, r *http.Request) {
	_ = r
	writeJSON(w, http.StatusOK, h.svc.UnmountReplay())
}

func (h *Handler) handleListEndpoints(w http.ResponseWriter, r *http.Request) {
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	items, err := h.svc.ListEndpointsSanitized(r.Context(), kind)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"total": len(items),
	})
}

func (h *Handler) handleGetEndpoint(w http.ResponseWriter, r *http.Request, id string) {
	ep, err := h.svc.repo.GetEndpoint(r.Context(), id)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, ErrNotFound) {
			status = http.StatusNotFound
		}
		writeErr(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ep.Sanitize())
}

func (h *Handler) handleUpsertEndpoint(w http.ResponseWriter, r *http.Request) {
	var ep StudioEndpoint
	if err := decodeBodyJSON(r, &ep, 256*1024); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(ep.ID) != "" {
		if prev, err := h.svc.repo.GetEndpoint(r.Context(), ep.ID); err == nil && prev != nil {
			if strings.TrimSpace(ep.APIKey) == "" {
				ep.APIKey = prev.APIKey
			}
		}
	}
	saved, err := h.svc.repo.UpsertEndpoint(r.Context(), ep)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saved.Sanitize())
}

func (h *Handler) handleUpdateEndpoint(w http.ResponseWriter, r *http.Request, id string) {
	existing, err := h.svc.repo.GetEndpoint(r.Context(), id)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, ErrNotFound) {
			status = http.StatusNotFound
		}
		writeErr(w, status, err.Error())
		return
	}
	var patch struct {
		Name         *string           `json:"name"`
		Kind         *string           `json:"kind"`
		Provider     *string           `json:"provider"`
		BaseURL      *string           `json:"base_url"`
		APIKey       *string           `json:"api_key"`
		ClearAPIKey  bool              `json:"clear_api_key"`
		DefaultModel *string           `json:"default_model"`
		PathMode     *string           `json:"path_mode"`
		Headers      map[string]string `json:"headers"`
		IsDefault    *bool             `json:"is_default"`
	}
	if err := decodeBodyJSON(r, &patch, 256*1024); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if patch.Name != nil && strings.TrimSpace(*patch.Name) != "" {
		existing.Name = strings.TrimSpace(*patch.Name)
	}
	if patch.Kind != nil {
		if nk := NormalizeEndpointKind(*patch.Kind); nk != "" {
			existing.Kind = nk
		}
	}
	if patch.Provider != nil {
		existing.Provider = NormalizeProvider(*patch.Provider)
	}
	if patch.BaseURL != nil && strings.TrimSpace(*patch.BaseURL) != "" {
		existing.BaseURL = strings.TrimRight(strings.TrimSpace(*patch.BaseURL), "/")
	}
	if patch.ClearAPIKey {
		existing.APIKey = ""
	} else if patch.APIKey != nil && strings.TrimSpace(*patch.APIKey) != "" {
		existing.APIKey = strings.TrimSpace(*patch.APIKey)
	}
	if patch.DefaultModel != nil {
		existing.DefaultModel = strings.TrimSpace(*patch.DefaultModel)
	}
	if patch.PathMode != nil {
		existing.PathMode = NormalizePathMode(*patch.PathMode)
	}
	if patch.Headers != nil {
		existing.Headers = patch.Headers
	}
	if patch.IsDefault != nil {
		existing.IsDefault = *patch.IsDefault
	}
	saved, err := h.svc.repo.UpsertEndpoint(r.Context(), *existing)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saved.Sanitize())
}

func (h *Handler) handleDeleteEndpoint(w http.ResponseWriter, r *http.Request, id string) {
	if err := h.svc.repo.DeleteEndpoint(r.Context(), id); err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, ErrNotFound) {
			status = http.StatusNotFound
		}
		writeErr(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "deleted": id})
}

func (h *Handler) handlePingEndpoint(w http.ResponseWriter, r *http.Request, id string) {
	ep, err := h.svc.PingEndpoint(r.Context(), id)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, ErrNotFound) {
			status = http.StatusNotFound
		}
		writeErr(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ep)
}

func decodeBodyJSON(r *http.Request, dst any, maxBytes int64) error {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxBytes))
	_ = r.Body.Close()
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return errors.New("empty request body")
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return err
	}
	return nil
}

func parseCSVQuery(vals []string) []string {
	var out []string
	for _, v := range vals {
		for _, part := range strings.Split(v, ",") {
			p := strings.TrimSpace(part)
			if p != "" {
				out = append(out, p)
			}
		}
	}
	return out
}

func parseOptionalBool(v string) *bool {
	s := strings.ToLower(strings.TrimSpace(v))
	switch s {
	case "true", "1", "yes":
		b := true
		return &b
	case "false", "0", "no":
		b := false
		return &b
	default:
		return nil
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(bytes.TrimSuffix(buf.Bytes(), []byte("\n")))
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{
		"error": msg,
	})
}
