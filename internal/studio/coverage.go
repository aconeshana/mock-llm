package studio

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
)

// CoverageDimensionMeta describes one extractable dimension column in the Cartesian coverage matrix.
type CoverageDimensionMeta struct {
	Key           string   `json:"key"`
	Label         string   `json:"label"`
	DistinctCount int      `json:"distinct_count"`
	SampleValues  []string `json:"sample_values,omitempty"`
}

// CoverageScenarioRef points to a concrete scenario inside a coverage matrix row for instant jump/inspection.
type CoverageScenarioRef struct {
	ID       string `json:"id"`
	SeqNo    int    `json:"seq_no"`
	GroupID  string `json:"group_id,omitempty"`
	Name     string `json:"name"`
	Suite    string `json:"suite"`
	Protocol string `json:"protocol"`
	Status   int    `json:"status"`
	Category string `json:"category,omitempty"`
}

// CoverageMatrixRow represents one unique combination tuple across the active dimension subset.
type CoverageMatrixRow struct {
	TupleKey        string                 `json:"tuple_key"`
	Values          map[string]string      `json:"values"`
	ScenarioCount   int                    `json:"scenario_count"`
	StatusBuckets   []ScenarioStatusBucket `json:"status_buckets,omitempty"`
	GroupIDs        []string               `json:"group_ids"`
	SampleScenarios []CoverageScenarioRef  `json:"sample_scenarios"`
}

// CoverageLayerSummary reports real, non-exploded coverage for one orthogonal L1/L2 sub-matrix
// aligned with the layered verification conclusion (no full Cartesian explosion).
type CoverageLayerSummary struct {
	Key                 string   `json:"key"`
	Label               string   `json:"label"`
	Layer               string   `json:"layer"` // "L1" | "L2"
	Dims                []string `json:"dims"`
	CoveredCombinations int      `json:"covered_combinations"`
	SpaceSize           int      `json:"space_size"`
	CoverageRatio       float64  `json:"coverage_ratio"` // 0..100
	ScenarioCount       int      `json:"scenario_count"`
}

// CoverageMatrixResponse is returned by GET /api/v1/coverage-matrix.
type CoverageMatrixResponse struct {
	TotalScenarios      int                     `json:"total_scenarios"`
	TotalDimensions     int                     `json:"total_dimensions"`
	ActiveDimensions    []string                `json:"active_dimensions"`
	AvailableDimensions []CoverageDimensionMeta `json:"available_dimensions"`
	LayeredSummaries    []CoverageLayerSummary  `json:"layered_summaries"`
	CoveredCombinations int                     `json:"covered_combinations"`
	CartesianProduct    string                  `json:"cartesian_product"`
	CartesianOverflow   bool                    `json:"cartesian_overflow,omitempty"`
	CoverageRatio       float64                 `json:"coverage_ratio"` // 0..100 percentage
	Page                int                     `json:"page"`
	PageSize            int                     `json:"page_size"`
	TotalPages          int                     `json:"total_pages"`
	Rows                []CoverageMatrixRow     `json:"rows"`
}

type coverageDimDef struct {
	key   string
	label string
}

// CanonicalCoverageDimensions defines the pure request/input dimension columns for the
// Cartesian-product coverage matrix (excluding control-plane metadata like category/suite
// and observed outcome like HTTP status, which belong in the right-hand scenario result column).
var CanonicalCoverageDimensions = []coverageDimDef{
	{key: "protocol", label: "协议"},
	{key: "provider", label: "Provider"},
	{key: "stream", label: "流式"},
	{key: "max_tokens", label: "max_tokens"},
	{key: "effort", label: "effort"},
	{key: "thinking", label: "thinking"},
	{key: "functions", label: "functions"},
	{key: "tool_choice", label: "tool_choice"},
	{key: "format", label: "format"},
	{key: "multimodal", label: "multimodal"},
	{key: "temperature", label: "temperature"},
}

var coverageDimLabelMap = func() map[string]string {
	m := make(map[string]string, len(CanonicalCoverageDimensions))
	for _, d := range CanonicalCoverageDimensions {
		m[d.key] = d.label
	}
	return m
}()

// ParseCoverageDims validates and deduplicates a comma-separated dims query parameter.
// Empty input returns all canonical dimensions.
func ParseCoverageDims(raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.EqualFold(trimmed, "all") {
		out := make([]string, len(CanonicalCoverageDimensions))
		for i, d := range CanonicalCoverageDimensions {
			out[i] = d.key
		}
		return out
	}
	seen := make(map[string]bool)
	var out []string
	for _, part := range strings.Split(trimmed, ",") {
		k := strings.ToLower(strings.TrimSpace(part))
		if k == "max_token" {
			k = "max_tokens"
		}
		if _, ok := coverageDimLabelMap[k]; ok && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	if len(out) == 0 {
		out = make([]string, len(CanonicalCoverageDimensions))
		for i, d := range CanonicalCoverageDimensions {
			out[i] = d.key
		}
	}
	return out
}

func extractScenarioCoverageValues(sc *Scenario) map[string]string {
	vals := make(map[string]string, len(CanonicalCoverageDimensions))
	body := decodeJSONObject(sc.Request.BodyJSON)

	vals["protocol"] = dashIfEmpty(sc.Protocol)
	vals["provider"] = dashIfEmpty(NormalizeProvider(sc.Provider))
	if sc.WireFormat == "SSE" {
		vals["stream"] = "stream"
	} else if st, ok := body["stream"].(bool); ok && st {
		vals["stream"] = "stream"
	} else {
		vals["stream"] = "sync"
	}

	// max_tokens / max_output_tokens / max_completion_tokens
	maxTok := ""
	for _, k := range []string{"max_tokens", "max_output_tokens", "max_completion_tokens"} {
		if v, ok := body[k]; ok && v != nil {
			maxTok = formatJSONScalar(v)
			break
		}
	}
	vals["max_tokens"] = dashIfEmpty(maxTok)

	// effort
	vals["effort"] = dashIfEmpty(strings.ToLower(strings.TrimSpace(extractEffortValue(body))))

	// thinking (object or chat_template_kwargs)
	thinkVal := ""
	if hasCTKKey(body, "enable_thinking") {
		if v, ok := ctkBool(body, "enable_thinking"); ok {
			thinkVal = "ctk:enable_thinking=" + strconv.FormatBool(v)
		}
	} else if hasCTKKey(body, "thinking") {
		if v, ok := ctkBool(body, "thinking"); ok {
			thinkVal = "ctk:thinking=" + strconv.FormatBool(v)
		}
	} else if th, ok := body["thinking"].(map[string]any); ok {
		typ := strings.ToLower(strings.TrimSpace(asString(th["type"])))
		if bt, ok := th["budget_tokens"].(float64); ok && bt > 0 {
			thinkVal = "budget:" + strconv.FormatFloat(bt, 'f', -1, 64)
		} else {
			thinkVal = typ
		}
	}
	vals["thinking"] = dashIfEmpty(thinkVal)

	// functions (tool names sorted for deterministic tuples)
	fnVal := ""
	if len(sc.ToolNames) > 0 {
		names := append([]string(nil), sc.ToolNames...)
		sort.Strings(names)
		fnVal = strings.Join(names, ",")
	} else if tools := extractToolNamesFromBody(body); len(tools) > 0 {
		sort.Strings(tools)
		fnVal = strings.Join(tools, ",")
	}
	vals["functions"] = dashIfEmpty(fnVal)

	// tool_choice
	tcVal := ""
	if tc, ok := body["tool_choice"]; ok && tc != nil {
		switch x := tc.(type) {
		case string:
			tcVal = strings.ToLower(strings.TrimSpace(x))
		case map[string]any:
			t := strings.ToLower(strings.TrimSpace(asString(x["type"])))
			if t == "function" || t == "tool" {
				tcVal = "named"
			} else if t != "" {
				tcVal = t
			}
		}
	}
	vals["tool_choice"] = dashIfEmpty(tcVal)

	// response format (json_object / json_schema)
	fmtVal := ""
	if rf, ok := body["response_format"].(map[string]any); ok {
		fmtVal = strings.ToLower(strings.TrimSpace(asString(rf["type"])))
	} else if txt, ok := body["text"].(map[string]any); ok {
		if tf, ok := txt["format"].(map[string]any); ok {
			fmtVal = strings.ToLower(strings.TrimSpace(asString(tf["type"])))
		}
	} else if oc, ok := body["output_config"].(map[string]any); ok {
		if ocf, ok := oc["format"].(map[string]any); ok {
			fmtVal = strings.ToLower(strings.TrimSpace(asString(ocf["type"])))
		}
	}
	vals["format"] = dashIfEmpty(fmtVal)

	// multimodal kind
	mmVal := ""
	lowerCID := strings.ToLower(sc.CaseID)
	rawReq := string(sc.Request.BodyJSON)
	switch {
	case strings.Contains(lowerCID, "tool_output_image") || strings.Contains(lowerCID, "tool_result_image"):
		mmVal = "tool_image"
	case strings.Contains(lowerCID, "multi_image"):
		mmVal = "multi_image"
	case strings.Contains(lowerCID, "image_url") || strings.Contains(rawReq, `"url":"http`) || strings.Contains(rawReq, `"image_url":"http`):
		mmVal = "url"
	case sc.HasMultimodal || strings.Contains(rawReq, "data:image/"):
		mmVal = "base64"
	}
	vals["multimodal"] = dashIfEmpty(mmVal)

	// temperature
	tempVal := ""
	if t, ok := body["temperature"]; ok && t != nil {
		tempVal = formatJSONScalar(t)
	}
	vals["temperature"] = dashIfEmpty(tempVal)
	return vals
}

func dashIfEmpty(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "-"
	}
	return s
}

func (h *Handler) handleCoverageMatrix(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	activeDims := ParseCoverageDims(q.Get("dims"))
	filter := parseScenarioFilterFromQuery(q)
	filter.Page = 1
	filter.PageSize = 5000
	filter.IncludePayload = true

	page, err := h.svc.repo.ListScenarios(r.Context(), filter)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Build stable global group IDs across the matched items.
	allScenarios, err := h.loadAllScenariosLight(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	globalSeq := ComputeGlobalGroupSeq(allScenarios)

	// Track distinct values per dimension across all filtered scenarios.
	distinctByDim := make(map[string]map[string]bool, len(CanonicalCoverageDimensions))
	for _, d := range CanonicalCoverageDimensions {
		distinctByDim[d.key] = make(map[string]bool)
	}

	type tupleAcc struct {
		key          string
		values       map[string]string
		count        int
		statusCounts map[int]int
		rstCount     int
		groupSet     map[string]bool
		groups       []string
		samples      []CoverageScenarioRef
	}
	byTuple := make(map[string]*tupleAcc)
	tupleOrder := make([]string, 0)
	allExtracted := make([]map[string]string, 0, len(page.Items))

	for _, item := range page.Items {
		sc := scenarioFromSummary(item)
		vals := extractScenarioCoverageValues(sc)
		allExtracted = append(allExtracted, vals)
		for _, d := range CanonicalCoverageDimensions {
			distinctByDim[d.key][vals[d.key]] = true
		}

		// Build deterministic tuple key over activeDims.
		parts := make([]string, len(activeDims))
		rowVals := make(map[string]string, len(activeDims))
		for i, dk := range activeDims {
			v := vals[dk]
			parts[i] = dk + "=" + v
			rowVals[dk] = v
		}
		tk := strings.Join(parts, "|")
		acc, ok := byTuple[tk]
		if !ok {
			acc = &tupleAcc{
				key:          tk,
				values:       rowVals,
				statusCounts: make(map[int]int),
				groupSet:     make(map[string]bool),
			}
			byTuple[tk] = acc
			tupleOrder = append(tupleOrder, tk)
		}
		acc.count++
		if IsRSTScenario(sc) {
			acc.rstCount++
		} else {
			acc.statusCounts[sc.Response.Status]++
		}
		gk, _ := ResolveScenarioGroup(sc)
		gid := FormatGroupID(globalSeq[gk])
		if gid != "" && !acc.groupSet[gid] {
			acc.groupSet[gid] = true
			acc.groups = append(acc.groups, gid)
		}
		if len(acc.samples) < 5 {
			acc.samples = append(acc.samples, CoverageScenarioRef{
				ID:       item.ID,
				SeqNo:    item.SeqNo,
				GroupID:  gid,
				Name:     item.Name,
				Suite:    item.Suite,
				Protocol: item.Protocol,
				Status:   item.Status,
				Category: item.Category,
			})
		}
	}

	// Build available dimensions catalog.
	avail := make([]CoverageDimensionMeta, 0, len(CanonicalCoverageDimensions))
	for _, d := range CanonicalCoverageDimensions {
		set := distinctByDim[d.key]
		keys := make([]string, 0, len(set))
		for k := range set {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		sample := keys
		if len(sample) > 8 {
			sample = sample[:8]
		}
		avail = append(avail, CoverageDimensionMeta{
			Key:           d.key,
			Label:         d.label,
			DistinctCount: len(keys),
			SampleValues:  sample,
		})
	}

	// Compute Cartesian product safely across active dimensions.
	const maxExact = uint64(1_000_000_000_000)
	prod := uint64(1)
	overflow := false
	for _, dk := range activeDims {
		sz := uint64(len(distinctByDim[dk]))
		if sz == 0 {
			prod = 0
			break
		}
		if prod > maxExact/sz {
			overflow = true
			break
		}
		prod *= sz
	}

	rows := make([]CoverageMatrixRow, 0, len(tupleOrder))
	for _, tk := range tupleOrder {
		acc := byTuple[tk]
		sort.Strings(acc.groups)
		stKeys := make([]int, 0, len(acc.statusCounts))
		for st := range acc.statusCounts {
			stKeys = append(stKeys, st)
		}
		sort.Ints(stKeys)
		buckets := make([]ScenarioStatusBucket, 0, len(stKeys)+1)
		for _, st := range stKeys {
			buckets = append(buckets, ScenarioStatusBucket{
				Status: st,
				Count:  acc.statusCounts[st],
			})
		}
		if acc.rstCount > 0 {
			buckets = append(buckets, ScenarioStatusBucket{
				Status: 0,
				IsRST:  true,
				Count:  acc.rstCount,
			})
		}
		rows = append(rows, CoverageMatrixRow{
			TupleKey:        acc.key,
			Values:          acc.values,
			ScenarioCount:   acc.count,
			StatusBuckets:   buckets,
			GroupIDs:        acc.groups,
			SampleScenarios: acc.samples,
		})
	}

	// Deterministic ordering: protocol -> provider -> scenario count desc -> tuple key
	sort.Slice(rows, func(i, j int) bool {
		if pi, ok := rows[i].Values["protocol"]; ok {
			if pj, ok2 := rows[j].Values["protocol"]; ok2 && pi != pj {
				return protocolOrderRank(pi) < protocolOrderRank(pj)
			}
		}
		if pi, ok := rows[i].Values["provider"]; ok {
			if pj, ok2 := rows[j].Values["provider"]; ok2 && pi != pj {
				return providerOrderRank(pi) < providerOrderRank(pj)
			}
		}
		if rows[i].ScenarioCount != rows[j].ScenarioCount {
			return rows[i].ScenarioCount > rows[j].ScenarioCount
		}
		return rows[i].TupleKey < rows[j].TupleKey
	})

	reqPage := 1
	if p, err := strconv.Atoi(q.Get("page")); err == nil && p > 0 {
		reqPage = p
	}
	reqPageSize := 50
	if ps, err := strconv.Atoi(q.Get("page_size")); err == nil && ps > 0 {
		if ps > 500 {
			ps = 500
		}
		reqPageSize = ps
	}
	totalRows := len(rows)
	totalPages := (totalRows + reqPageSize - 1) / reqPageSize
	if totalPages == 0 {
		totalPages = 1
	}
	if reqPage > totalPages {
		reqPage = totalPages
	}
	start := (reqPage - 1) * reqPageSize
	end := start + reqPageSize
	if start > totalRows {
		start = totalRows
	}
	if end > totalRows {
		end = totalRows
	}

	cartesianStr := strconv.FormatUint(prod, 10)
	ratio := 0.0
	if overflow {
		cartesianStr = ">10¹²"
		ratio = 0.0
	} else if prod > 0 {
		ratio = math.Round((float64(totalRows)/float64(prod))*10000) / 100
	}

	layeredSummaries := buildLayeredCoverageSummaries(allExtracted, distinctByDim)

	writeJSON(w, http.StatusOK, CoverageMatrixResponse{
		TotalScenarios:      page.Total,
		TotalDimensions:     len(CanonicalCoverageDimensions),
		ActiveDimensions:    activeDims,
		AvailableDimensions: avail,
		LayeredSummaries:    layeredSummaries,
		CoveredCombinations: totalRows,
		CartesianProduct:    cartesianStr,
		CartesianOverflow:   overflow,
		CoverageRatio:       ratio,
		Page:                reqPage,
		PageSize:            reqPageSize,
		TotalPages:          totalPages,
		Rows:                rows[start:end],
	})
}

func canonicalLayerValue(dim, raw string) (string, bool) {
	v := strings.TrimSpace(strings.ToLower(raw))
	switch dim {
	case "effort":
		if strings.Contains(v, "invalid") {
			return "", false
		}
		switch v {
		case "minimal", "low", "medium", "high", "xhigh", "max":
			return "on", true
		default:
			return v, true
		}
	case "thinking":
		if strings.Contains(v, "invalid") {
			return "", false
		}
		switch v {
		case "disabled", "ctk:thinking=false", "ctk:enable_thinking=false":
			return "disabled", true
		case "enabled", "adaptive", "ctk:thinking=true":
			return "enabled", true
		default:
			if strings.HasPrefix(v, "budget:") {
				return "enabled", true
			}
			return v, true
		}
	case "tool_choice":
		if v == "any" {
			return "required", true
		}
		return v, true
	case "provider":
		if v == "synthetic" {
			return "", false
		}
		return v, true
	default:
		return v, true
	}
}

func buildLayeredCoverageSummaries(allVals []map[string]string, distinctByDim map[string]map[string]bool) []CoverageLayerSummary {
	specs := []struct {
		key   string
		label string
		layer string
		dims  []string
	}{
		{key: "coupling_thinking_tool", label: "思考 × 工具策略", layer: "L1", dims: []string{"thinking", "tool_choice"}},
		{key: "coupling_thinking_format", label: "思考 × 结构化", layer: "L1", dims: []string{"thinking", "format"}},
		{key: "coupling_multimodal_effort", label: "多模态 × 强度", layer: "L1", dims: []string{"multimodal", "effort"}},
		{key: "coupling_multimodal_stream", label: "多模态 × 流式", layer: "L1", dims: []string{"multimodal", "stream"}},
		{key: "dialect_provider_stream", label: "渠道 × 流式", layer: "L2", dims: []string{"provider", "stream"}},
		{key: "constraint_stream_format", label: "流式 × 结构化", layer: "L3", dims: []string{"stream", "format"}},
	}

	// Build semantic distinct value sets (excluding negative probes, synthetic faults, and equivalent aliases).
	semDistinct := make(map[string]map[string]bool, len(distinctByDim))
	for dk, set := range distinctByDim {
		dst := make(map[string]bool, len(set))
		for raw := range set {
			if cv, ok := canonicalLayerValue(dk, raw); ok {
				dst[cv] = true
			}
		}
		semDistinct[dk] = dst
	}

	out := make([]CoverageLayerSummary, 0, len(specs))
	for _, sp := range specs {
		seen := make(map[string]bool)
		space := 1
		for _, dk := range sp.dims {
			space *= len(semDistinct[dk])
		}
		matchedCount := 0
		for _, vals := range allVals {
			parts := make([]string, len(sp.dims))
			skip := false
			for i, dk := range sp.dims {
				cv, ok := canonicalLayerValue(dk, vals[dk])
				if !ok {
					skip = true
					break
				}
				parts[i] = cv
			}
			if skip {
				continue
			}
			matchedCount++
			seen[strings.Join(parts, "|")] = true
		}
		covered := len(seen)
		ratio := 0.0
		if space > 0 {
			ratio = math.Round((float64(covered)/float64(space))*1000) / 10
		}
		out = append(out, CoverageLayerSummary{
			Key:                 sp.key,
			Label:               sp.label,
			Layer:               sp.layer,
			Dims:                sp.dims,
			CoveredCombinations: covered,
			SpaceSize:           space,
			CoverageRatio:       ratio,
			ScenarioCount:       matchedCount,
		})
	}
	return out
}

func (h *Handler) loadAllScenariosLight(ctx context.Context) ([]*Scenario, error) {
	pg, err := h.svc.repo.ListScenarios(ctx, ScenarioFilter{Page: 1, PageSize: 5000})
	if err != nil {
		return nil, err
	}
	out := make([]*Scenario, 0, len(pg.Items))
	for _, it := range pg.Items {
		out = append(out, &Scenario{
			ID:       it.ID,
			SeqNo:    it.SeqNo,
			CaseID:   it.CaseID,
			Name:     it.Name,
			Category: it.Category,
			Protocol: it.Protocol,
		})
	}
	return out, nil
}

func scenarioFromSummary(it ScenarioSummary) *Scenario {
	sc := &Scenario{
		ID:            it.ID,
		SeqNo:         it.SeqNo,
		CaseID:        it.CaseID,
		GroupKey:      it.GroupKey,
		GroupTitle:    it.GroupTitle,
		Name:          it.Name,
		Suite:         it.Suite,
		Provider:      it.Provider,
		Protocol:      it.Protocol,
		Category:      it.Category,
		WireFormat:    it.WireFormat,
		HasSSEFault:   it.HasSSEFault,
		SSEFaultType:  it.SSEFaultType,
		HasTools:      it.HasTools,
		ToolNames:     it.ToolNames,
		HasThinking:   it.HasThinking,
		HasMultimodal: it.HasMultimodal,
		Response: ScenarioResponse{
			Status: it.Status,
		},
	}
	if it.Request != nil {
		sc.Request = *it.Request
	} else {
		sc.Request.BodyJSON = json.RawMessage(nil)
	}
	return sc
}
