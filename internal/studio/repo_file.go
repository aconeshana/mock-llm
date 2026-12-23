package studio

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"gateway/mock-llm/internal/cassette"
	"gateway/mock-llm/internal/directive"
	"gateway/mock-llm/internal/sse"
)

// scenarioStudioMeta holds Studio-only governance fields stored inside cassette.Interaction.Studio
// so every scenario and its wire payload share a single canonical JSON object on disk (SSOT).
type scenarioStudioMeta struct {
	ID              string        `json:"id,omitempty"`
	SeqNo           int           `json:"seq_no,omitempty"`
	GroupKey        string        `json:"group_key,omitempty"`
	GroupTitle      string        `json:"group_title,omitempty"`
	Name            string        `json:"name,omitempty"`
	NegativeSpec    *NegativeSpec       `json:"negative_spec,omitempty"`
	ThinkingSpec    *ThinkingSpec       `json:"thinking_spec,omitempty"`
	Assertions      []ScenarioAssertion `json:"assertions,omitempty"`
	SourceType      string        `json:"source_type,omitempty"`
	Provider        string        `json:"provider,omitempty"`
	ProviderVariant string        `json:"provider_variant,omitempty"`
	Category        string        `json:"category,omitempty"`
	VendorOnly      string        `json:"vendor_only,omitempty"`
	HasSSEFault     bool          `json:"has_sse_fault,omitempty"`
	SSEFaultType    string        `json:"sse_fault_type,omitempty"`
	MockScenario    string        `json:"mock_scenario,omitempty"`
	Tags            []string      `json:"tags,omitempty"`
	CreatedAt       string        `json:"created_at,omitempty"`
	UpdatedAt       string        `json:"updated_at,omitempty"`
}

// FileRepository implements Repository using a Single Source of Truth (SSOT) layout:
//   - <cassettesDir>/<suite>/<proto>/<category>.json  (ALL scenarios & interactions, zero duplication)
//   - <dataDir>/suites.json                            (runtime suite directory)
//   - <dataDir>/endpoints.json                         (runtime managed endpoints)
//   - <dataDir>/runs/<run_id>.json                     (replay execution reports)
type FileRepository struct {
	mu           sync.RWMutex
	dataDir      string
	cassettesDir string
	scenarios    map[string]*Scenario
	suites       map[string]TestSuite
	runs         map[string]*ReplayRun
	endpoints    map[string]StudioEndpoint
	nextSeq      int
}

// NewFileRepository constructs a File-backed Studio repository rooted at dataDir,
// storing canonical cassettes under <dataDir>/cassettes.
func NewFileRepository(dataDir string) *FileRepository {
	return NewFileRepositoryWithCassettes(dataDir, "")
}

// NewFileRepositoryWithCassettes constructs a File-backed Studio repository that uses
// cassettesDir as the single canonical store for all scenarios (no duplicate scenarios/ mirror).
func NewFileRepositoryWithCassettes(dataDir, cassettesDir string) *FileRepository {
	cDir := strings.TrimSpace(cassettesDir)
	if cDir == "" {
		cDir = filepath.Join(dataDir, "cassettes")
	}
	return &FileRepository{
		dataDir:      dataDir,
		cassettesDir: cDir,
		scenarios:    make(map[string]*Scenario),
		suites:       make(map[string]TestSuite),
		runs:         make(map[string]*ReplayRun),
		endpoints:    make(map[string]StudioEndpoint),
		nextSeq:      1,
	}
}

func (r *FileRepository) BackendName() string { return "file" }

func (r *FileRepository) Close() error { return nil }

func (r *FileRepository) Init(ctx context.Context) error {
	_ = ctx
	r.mu.Lock()
	defer r.mu.Unlock()

	for _, dir := range []string{r.dataDir, filepath.Join(r.dataDir, "runs"), r.cassettesDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("mkdir %s: %w", dir, err)
		}
	}

	r.scenarios = make(map[string]*Scenario)
	r.suites = make(map[string]TestSuite)
	r.runs = make(map[string]*ReplayRun)
	r.endpoints = make(map[string]StudioEndpoint)
	r.nextSeq = 1

	// Load endpoints.json if present (skip any obsolete or unknown endpoint kinds).
	endpointsPath := filepath.Join(r.dataDir, "endpoints.json")
	if raw, err := os.ReadFile(endpointsPath); err == nil {
		var list []StudioEndpoint
		if err := json.Unmarshal(raw, &list); err != nil {
			return fmt.Errorf("decode %s: %w", endpointsPath, err)
		}
		droppedInvalid := false
		for _, ep := range list {
			if ep.ID == "" {
				droppedInvalid = true
				continue
			}
			nk := NormalizeEndpointKind(ep.Kind)
			if nk == "" {
				droppedInvalid = true
				continue
			}
			ep.Kind = nk
			ep.Provider = NormalizeProvider(ep.Provider)
			ep.PathMode = NormalizePathMode(ep.PathMode)
			r.endpoints[ep.ID] = ep
		}
		if droppedInvalid {
			_ = r.flushEndpointsLocked()
		}
	}

	// Load suites.json if present.
	suitesPath := filepath.Join(r.dataDir, "suites.json")
	if raw, err := os.ReadFile(suitesPath); err == nil {
		var list []TestSuite
		if err := json.Unmarshal(raw, &list); err != nil {
			return fmt.Errorf("decode %s: %w", suitesPath, err)
		}
		for _, st := range list {
			st.Provider = NormalizeProvider(st.Provider)
			r.suites[st.ID] = st
		}
	}

	// Load all canonical scenarios directly from cassettesDir (SSOT: no scenarios/ mirror).
	if err := r.loadAllCassettesLocked(); err != nil {
		return fmt.Errorf("load cassettes from %s: %w", r.cassettesDir, err)
	}

	// Load replay runs under runs/*.json.
	runsDir := filepath.Join(r.dataDir, "runs")
	entries, err := os.ReadDir(runsDir)
	if err == nil {
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
				continue
			}
			raw, readErr := os.ReadFile(filepath.Join(runsDir, e.Name()))
			if readErr != nil {
				continue
			}
			var run ReplayRun
			if json.Unmarshal(raw, &run) == nil && run.ID != "" {
				cp := run
				r.runs[run.ID] = &cp
			}
		}
	}

	return nil
}

func (r *FileRepository) CountScenarios(ctx context.Context) (int, error) {
	_ = ctx
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.scenarios), nil
}

func (r *FileRepository) ListFacets(ctx context.Context) (FacetSummary, error) {
	_ = ctx
	r.mu.RLock()
	defer r.mu.RUnlock()

	all := make([]*Scenario, 0, len(r.scenarios))
	for _, sc := range r.scenarios {
		all = append(all, sc)
	}
	suites := make([]TestSuite, 0, len(r.suites))
	for _, st := range r.suites {
		suites = append(suites, st)
	}
	return BuildFacets(all, suites), nil
}

func (r *FileRepository) ListScenarios(ctx context.Context, filter ScenarioFilter) (ScenarioPage, error) {
	_ = ctx
	filter = NormalizeFilter(filter)

	r.mu.RLock()
	defer r.mu.RUnlock()

	matched := make([]*Scenario, 0, len(r.scenarios))
	for _, sc := range r.scenarios {
		if MatchesFilter(sc, filter) {
			matched = append(matched, sc)
		}
	}
	sort.Slice(matched, func(i, j int) bool {
		if matched[i].SeqNo != matched[j].SeqNo {
			return matched[i].SeqNo < matched[j].SeqNo
		}
		return matched[i].ID < matched[j].ID
	})

	total := len(matched)
	totalPages := (total + filter.PageSize - 1) / filter.PageSize
	if totalPages == 0 {
		totalPages = 1
	}
	page := filter.Page
	if page > totalPages {
		page = totalPages
	}
	start := (page - 1) * filter.PageSize
	end := start + filter.PageSize
	if start > total {
		start = total
	}
	if end > total {
		end = total
	}

	items := make([]ScenarioSummary, 0, end-start)
	for _, sc := range matched[start:end] {
		items = append(items, sc.ToSummary(filter.IncludePayload))
	}

	return ScenarioPage{
		Items:      items,
		Total:      total,
		Page:       page,
		PageSize:   filter.PageSize,
		TotalPages: totalPages,
	}, nil
}

func (r *FileRepository) ListScenarioGroups(ctx context.Context, filter ScenarioFilter) (ScenarioGroupPage, error) {
	_ = ctx
	r.mu.RLock()
	defer r.mu.RUnlock()

	all := make([]*Scenario, 0, len(r.scenarios))
	for _, sc := range r.scenarios {
		all = append(all, sc)
	}
	globalSeq := ComputeGlobalGroupSeq(all)
	matched := FilterScenariosForGrouping(all, filter, globalSeq)
	return BuildScenarioGroupPageWithSeq(matched, filter, globalSeq), nil
}

func (r *FileRepository) GetScenario(ctx context.Context, id string) (*Scenario, error) {
	_ = ctx
	r.mu.RLock()
	defer r.mu.RUnlock()
	sc, ok := r.scenarios[id]
	if !ok {
		return nil, fmt.Errorf("scenario %q: %w", id, ErrNotFound)
	}
	cp := *sc
	return &cp, nil
}

func (r *FileRepository) ResolveScenariosForReplay(ctx context.Context, req ReplayRunRequest) ([]*Scenario, error) {
	_ = ctx
	r.mu.RLock()
	defer r.mu.RUnlock()

	var selected []*Scenario
	if len(req.ScenarioIDs) > 0 {
		for _, id := range req.ScenarioIDs {
			if sc, ok := r.scenarios[id]; ok {
				cp := *sc
				selected = append(selected, &cp)
			}
		}
	} else {
		f := ScenarioFilter{}
		if req.Filter != nil {
			f = *req.Filter
		}
		if strings.TrimSpace(req.Suite) != "" && !strings.EqualFold(req.Suite, "all") && !strings.EqualFold(req.Suite, "filtered") {
			f.Suite = req.Suite
		}
		if strings.TrimSpace(req.Protocol) != "" && !strings.EqualFold(req.Protocol, "all") {
			f.Protocols = []string{req.Protocol}
		}
		for _, sc := range r.scenarios {
			if MatchesFilter(sc, f) {
				cp := *sc
				selected = append(selected, &cp)
			}
		}
		sort.Slice(selected, func(i, j int) bool {
			if selected[i].SeqNo != selected[j].SeqNo {
				return selected[i].SeqNo < selected[j].SeqNo
			}
			return selected[i].ID < selected[j].ID
		})
	}

	if req.Limit > 0 && len(selected) > req.Limit {
		selected = selected[:req.Limit]
	}
	return selected, nil
}

func (r *FileRepository) UpsertScenario(ctx context.Context, sc *Scenario) (*Scenario, error) {
	_ = ctx
	if sc == nil {
		return nil, fmt.Errorf("nil scenario")
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	affectedCassettes := make(map[string]bool)
	now := time.Now().UTC().Format(time.RFC3339)
	cp := *sc
	if strings.TrimSpace(cp.Suite) == "" {
		cp.Suite = "custom"
	}
	if strings.TrimSpace(cp.Provider) == "" {
		cp.Provider = "custom"
	} else {
		cp.Provider = NormalizeProvider(cp.Provider)
	}
	cp.Protocol = NormalizeProtocol(directive.Protocol(cp.Protocol), cp.Request.Path)
	if strings.TrimSpace(cp.ID) == "" {
		cp.ID = fmt.Sprintf("%s--%s-%d", sanitizeSlug(cp.Suite), sanitizeSlug(cp.Name), time.Now().UnixMilli())
	}
	if prev, exists := r.scenarios[cp.ID]; exists {
		if prev.CassetteID != "" {
			affectedCassettes[prev.CassetteID] = true
		}
		if cp.SeqNo <= 0 {
			cp.SeqNo = prev.SeqNo
		}
		if cp.CreatedAt == "" {
			cp.CreatedAt = prev.CreatedAt
		}
		if strings.TrimSpace(cp.CassetteID) == "" && prev.CassetteID != "" {
			cp.CassetteID = prev.CassetteID
		}
		if strings.TrimSpace(cp.CassetteCaseID) == "" && prev.CassetteCaseID != "" {
			cp.CassetteCaseID = prev.CassetteCaseID
		}
	} else {
		if cp.SeqNo <= 0 {
			cp.SeqNo = r.nextSeq
			r.nextSeq++
		} else if cp.SeqNo >= r.nextSeq {
			r.nextSeq = cp.SeqNo + 1
		}
		if cp.CreatedAt == "" {
			cp.CreatedAt = now
		}
	}
	cp.UpdatedAt = now
	if cp.TurnCount <= 0 {
		if len(cp.Turns) > 0 {
			cp.TurnCount = len(cp.Turns)
		} else {
			cp.TurnCount = 1
		}
	}
	if cp.Response.FrameCount == 0 && len(cp.Response.SSEFrames) > 0 {
		cp.Response.FrameCount = len(cp.Response.SSEFrames)
	}
	if strings.TrimSpace(cp.CassetteID) == "" {
		cp.CassetteID = defaultCassetteIDForScenario(&cp)
	}
	if strings.TrimSpace(cp.CassetteCaseID) == "" {
		if strings.TrimSpace(cp.CaseID) != "" {
			cp.CassetteCaseID = strings.TrimSpace(cp.CaseID)
		} else {
			cp.CassetteCaseID = cp.ID
		}
	}
	if strings.TrimSpace(cp.SourceFile) == "" {
		cp.SourceFile = "replay/cassettes/" + cp.CassetteID + ".json"
	}

	r.scenarios[cp.ID] = &cp
	affectedCassettes[cp.CassetteID] = true

	// Ensure suite entry exists.
	if _, exists := r.suites[cp.Suite]; !exists {
		r.suites[cp.Suite] = TestSuite{
			ID:        cp.Suite,
			Name:      cp.Suite,
			Provider:  cp.Provider,
			CreatedAt: now,
			UpdatedAt: now,
		}
		if err := r.flushSuitesLocked(); err != nil {
			return nil, err
		}
	}

	for cid := range affectedCassettes {
		if err := r.flushCassetteFileLocked(cid); err != nil {
			return nil, err
		}
	}

	out := cp
	return &out, nil
}

func (r *FileRepository) BulkUpsertScenarios(ctx context.Context, items []*Scenario) (int, error) {
	_ = ctx
	r.mu.Lock()
	defer r.mu.Unlock()

	now := time.Now().UTC().Format(time.RFC3339)
	affectedCassettes := make(map[string]bool)
	suitesDirty := false

	for _, sc := range items {
		if sc == nil {
			continue
		}
		cp := *sc
		if strings.TrimSpace(cp.Suite) == "" {
			cp.Suite = "custom"
		}
		if strings.TrimSpace(cp.Provider) == "" {
			cp.Provider = "custom"
		} else {
			cp.Provider = NormalizeProvider(cp.Provider)
		}
		cp.Protocol = NormalizeProtocol(directive.Protocol(cp.Protocol), cp.Request.Path)
		if strings.TrimSpace(cp.ID) == "" {
			cp.ID = fmt.Sprintf("%s--%d", sanitizeSlug(cp.Suite), r.nextSeq)
		}
		if prev, exists := r.scenarios[cp.ID]; exists {
			if prev.CassetteID != "" {
				affectedCassettes[prev.CassetteID] = true
			}
			if cp.SeqNo <= 0 {
				cp.SeqNo = prev.SeqNo
			}
			if cp.CreatedAt == "" {
				cp.CreatedAt = prev.CreatedAt
			}
			if strings.TrimSpace(cp.CassetteID) == "" && prev.CassetteID != "" {
				cp.CassetteID = prev.CassetteID
			}
			if strings.TrimSpace(cp.CassetteCaseID) == "" && prev.CassetteCaseID != "" {
				cp.CassetteCaseID = prev.CassetteCaseID
			}
		} else {
			if cp.SeqNo <= 0 {
				cp.SeqNo = r.nextSeq
				r.nextSeq++
			} else if cp.SeqNo >= r.nextSeq {
				r.nextSeq = cp.SeqNo + 1
			}
			if cp.CreatedAt == "" {
				cp.CreatedAt = now
			}
		}
		cp.UpdatedAt = now
		if cp.TurnCount <= 0 {
			if len(cp.Turns) > 0 {
				cp.TurnCount = len(cp.Turns)
			} else {
				cp.TurnCount = 1
			}
		}
		if cp.Response.FrameCount == 0 && len(cp.Response.SSEFrames) > 0 {
			cp.Response.FrameCount = len(cp.Response.SSEFrames)
		}
		if strings.TrimSpace(cp.CassetteID) == "" {
			cp.CassetteID = defaultCassetteIDForScenario(&cp)
		}
		if strings.TrimSpace(cp.CassetteCaseID) == "" {
			if strings.TrimSpace(cp.CaseID) != "" {
				cp.CassetteCaseID = strings.TrimSpace(cp.CaseID)
			} else {
				cp.CassetteCaseID = cp.ID
			}
		}
		if strings.TrimSpace(cp.SourceFile) == "" {
			cp.SourceFile = "replay/cassettes/" + cp.CassetteID + ".json"
		}
		r.scenarios[cp.ID] = &cp
		affectedCassettes[cp.CassetteID] = true
		if _, exists := r.suites[cp.Suite]; !exists {
			r.suites[cp.Suite] = TestSuite{
				ID:        cp.Suite,
				Name:      cp.Suite,
				Provider:  cp.Provider,
				CreatedAt: now,
				UpdatedAt: now,
			}
			suitesDirty = true
		}
	}

	if suitesDirty {
		if err := r.flushSuitesLocked(); err != nil {
			return 0, err
		}
	}
	for cid := range affectedCassettes {
		if err := r.flushCassetteFileLocked(cid); err != nil {
			return 0, err
		}
	}
	return len(items), nil
}

func (r *FileRepository) DeleteScenario(ctx context.Context, id string) error {
	_ = ctx
	r.mu.Lock()
	defer r.mu.Unlock()
	prev, ok := r.scenarios[id]
	if !ok {
		return fmt.Errorf("scenario %q: %w", id, ErrNotFound)
	}
	cid := prev.CassetteID
	delete(r.scenarios, id)
	if cid == "" {
		return nil
	}
	return r.flushCassetteFileLocked(cid)
}

func (r *FileRepository) ListSuites(ctx context.Context) ([]TestSuite, error) {
	facets, err := r.ListFacets(ctx)
	if err != nil {
		return nil, err
	}
	return facets.Suites, nil
}

func (r *FileRepository) UpsertSuite(ctx context.Context, suite TestSuite) (*TestSuite, error) {
	_ = ctx
	r.mu.Lock()
	defer r.mu.Unlock()

	id := sanitizeSlug(suite.ID)
	if strings.TrimSpace(suite.ID) == "" {
		id = sanitizeSlug(suite.Name)
	}
	if id == "" {
		return nil, fmt.Errorf("suite id or name is required")
	}
	now := time.Now().UTC().Format(time.RFC3339)
	suite.ID = id
	if strings.TrimSpace(suite.Name) == "" {
		suite.Name = id
	}
	suite.Provider = NormalizeProvider(suite.Provider)
	if prev, ok := r.suites[id]; ok {
		if suite.CreatedAt == "" {
			suite.CreatedAt = prev.CreatedAt
		}
		if prev.Builtin {
			suite.Builtin = true
		}
	} else if suite.CreatedAt == "" {
		suite.CreatedAt = now
	}
	suite.UpdatedAt = now
	r.suites[id] = suite
	if err := r.flushSuitesLocked(); err != nil {
		return nil, err
	}
	cnt := 0
	for _, sc := range r.scenarios {
		if sc.Suite == id {
			cnt++
		}
	}
	suite.ScenarioCount = cnt
	return &suite, nil
}

func (r *FileRepository) DeleteSuite(ctx context.Context, id string) error {
	_ = ctx
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.suites[id]; !ok {
		return fmt.Errorf("suite %q: %w", id, ErrNotFound)
	}
	delete(r.suites, id)
	return r.flushSuitesLocked()
}

func (r *FileRepository) SaveReplayRun(ctx context.Context, run *ReplayRun) error {
	_ = ctx
	if run == nil || strings.TrimSpace(run.ID) == "" {
		return fmt.Errorf("replay run id is required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *run
	cp.Items = append([]ReplayRunItem(nil), run.Items...)
	r.runs[run.ID] = &cp
	dst := filepath.Join(r.dataDir, "runs", sanitizeSlug(run.ID)+".json")
	return writeJSONFileAtomic(dst, &cp)
}

func (r *FileRepository) GetReplayRun(ctx context.Context, id string) (*ReplayRun, error) {
	_ = ctx
	r.mu.RLock()
	defer r.mu.RUnlock()
	run, ok := r.runs[id]
	if !ok {
		return nil, fmt.Errorf("replay run %q: %w", id, ErrNotFound)
	}
	cp := *run
	cp.Items = append([]ReplayRunItem(nil), run.Items...)
	return &cp, nil
}

func (r *FileRepository) ListReplayRuns(ctx context.Context, limit int) ([]ReplayRun, error) {
	_ = ctx
	r.mu.RLock()
	defer r.mu.RUnlock()
	if limit <= 0 {
		limit = 20
	}
	all := make([]ReplayRun, 0, len(r.runs))
	for _, run := range r.runs {
		cp := *run
		cp.Items = append([]ReplayRunItem(nil), run.Items...)
		all = append(all, cp)
	}
	sort.Slice(all, func(i, j int) bool {
		return all[i].StartedAt > all[j].StartedAt
	})
	if len(all) > limit {
		all = all[:limit]
	}
	return all, nil
}

func (r *FileRepository) ListEndpoints(ctx context.Context, kind string) ([]StudioEndpoint, error) {
	_ = ctx
	r.mu.RLock()
	defer r.mu.RUnlock()

	wantKind := NormalizeEndpointKind(kind)
	out := make([]StudioEndpoint, 0, len(r.endpoints))
	for _, ep := range r.endpoints {
		if wantKind != "" && ep.Kind != wantKind {
			continue
		}
		out = append(out, cloneStudioEndpoint(ep))
	}
	sortEndpoints(out)
	return out, nil
}

func (r *FileRepository) GetEndpoint(ctx context.Context, id string) (*StudioEndpoint, error) {
	_ = ctx
	r.mu.RLock()
	defer r.mu.RUnlock()
	ep, ok := r.endpoints[id]
	if !ok {
		return nil, fmt.Errorf("endpoint %q: %w", id, ErrNotFound)
	}
	cp := cloneStudioEndpoint(ep)
	return &cp, nil
}

func (r *FileRepository) UpsertEndpoint(ctx context.Context, ep StudioEndpoint) (*StudioEndpoint, error) {
	_ = ctx
	r.mu.Lock()
	defer r.mu.Unlock()

	kind := NormalizeEndpointKind(ep.Kind)
	if kind == "" {
		return nil, fmt.Errorf("invalid endpoint kind %q (want %q or %q)", ep.Kind, EndpointKindUpstream, EndpointKindTarget)
	}
	ep.Kind = kind
	ep.Provider = NormalizeProvider(ep.Provider)
	ep.Name = strings.TrimSpace(ep.Name)
	ep.BaseURL = strings.TrimRight(strings.TrimSpace(ep.BaseURL), "/")
	if ep.Name == "" {
		return nil, fmt.Errorf("endpoint name is required")
	}
	if !strings.HasPrefix(ep.BaseURL, "http://") && !strings.HasPrefix(ep.BaseURL, "https://") {
		return nil, fmt.Errorf("endpoint base_url %q must start with http:// or https://", ep.BaseURL)
	}
	ep.PathMode = NormalizePathMode(ep.PathMode)

	id := sanitizeSlug(ep.ID)
	if strings.TrimSpace(ep.ID) == "" {
		id = sanitizeSlug(ep.Kind + "-" + ep.Name)
		if id == "" || id == "item" {
			id = fmt.Sprintf("%s-%d", ep.Kind, time.Now().UnixMilli())
		}
		if _, exists := r.endpoints[id]; exists {
			id = fmt.Sprintf("%s-%d", id, time.Now().UnixMilli()%100000)
		}
	}
	ep.ID = id

	now := time.Now().UTC().Format(time.RFC3339)
	if prev, ok := r.endpoints[id]; ok {
		if ep.CreatedAt == "" {
			ep.CreatedAt = prev.CreatedAt
		}
	} else if ep.CreatedAt == "" {
		ep.CreatedAt = now
	}
	ep.UpdatedAt = now

	if ep.IsDefault {
		for k, other := range r.endpoints {
			if k != id && other.Kind == ep.Kind && other.IsDefault {
				other.IsDefault = false
				r.endpoints[k] = other
			}
		}
	} else {
		// Ensure at least one endpoint of this kind is marked default.
		hasDefault := false
		for k, other := range r.endpoints {
			if k != id && other.Kind == ep.Kind && other.IsDefault {
				hasDefault = true
				break
			}
		}
		if !hasDefault {
			ep.IsDefault = true
		}
	}

	r.endpoints[id] = cloneStudioEndpoint(ep)
	if err := r.flushEndpointsLocked(); err != nil {
		return nil, err
	}
	out := cloneStudioEndpoint(r.endpoints[id])
	return &out, nil
}

func (r *FileRepository) DeleteEndpoint(ctx context.Context, id string) error {
	_ = ctx
	r.mu.Lock()
	defer r.mu.Unlock()
	prev, ok := r.endpoints[id]
	if !ok {
		return fmt.Errorf("endpoint %q: %w", id, ErrNotFound)
	}
	delete(r.endpoints, id)
	if prev.IsDefault {
		var candidates []StudioEndpoint
		for _, ep := range r.endpoints {
			if ep.Kind == prev.Kind {
				candidates = append(candidates, ep)
			}
		}
		sortEndpoints(candidates)
		if len(candidates) > 0 {
			winner := candidates[0]
			winner.IsDefault = true
			r.endpoints[winner.ID] = winner
		}
	}
	return r.flushEndpointsLocked()
}

func (r *FileRepository) flushEndpointsLocked() error {
	list := make([]StudioEndpoint, 0, len(r.endpoints))
	for _, ep := range r.endpoints {
		list = append(list, ep)
	}
	sortEndpoints(list)
	return writeJSONFileAtomic(filepath.Join(r.dataDir, "endpoints.json"), list)
}

func cloneStudioEndpoint(ep StudioEndpoint) StudioEndpoint {
	cp := ep
	if len(ep.Headers) > 0 {
		cp.Headers = make(map[string]string, len(ep.Headers))
		for k, v := range ep.Headers {
			cp.Headers[k] = v
		}
	}
	return cp
}

func sortEndpoints(list []StudioEndpoint) {
	sort.Slice(list, func(i, j int) bool {
		if list[i].Kind != list[j].Kind {
			return list[i].Kind < list[j].Kind
		}
		if list[i].IsDefault != list[j].IsDefault {
			return list[i].IsDefault
		}
		if list[i].CreatedAt != list[j].CreatedAt {
			return list[i].CreatedAt < list[j].CreatedAt
		}
		return list[i].ID < list[j].ID
	})
}

func (r *FileRepository) flushSuitesLocked() error {
	list := make([]TestSuite, 0, len(r.suites))
	for _, st := range r.suites {
		list = append(list, st)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	return writeJSONFileAtomic(filepath.Join(r.dataDir, "suites.json"), list)
}

func defaultCassetteIDForScenario(sc *Scenario) string {
	suite := sanitizeSlug(sc.Suite)
	if suite == "" {
		suite = "custom"
	}
	protoDir := "chat_completions"
	switch sc.Protocol {
	case ProtoResponses:
		protoDir = "responses"
	case ProtoMessage:
		protoDir = "anthropic_messages"
	case ProtoGemini:
		protoDir = "gemini"
	}
	if sc.SourceType == SourceSynthetic || sc.Category == CatSSEFaults {
		protoDir = "sse_faults"
	}
	cat := sanitizeSlug(sc.Category)
	if cat == "" {
		cat = "default"
	}
	return suite + "/" + protoDir + "/" + cat
}

func (r *FileRepository) loadAllCassettesLocked() error {
	var files []string
	err := filepath.WalkDir(r.cassettesDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(strings.ToLower(d.Name()), ".json") {
			return nil
		}
		files = append(files, p)
		return nil
	})
	if err != nil {
		return err
	}
	sort.Strings(files)

	for _, fullPath := range files {
		raw, readErr := os.ReadFile(fullPath)
		if readErr != nil {
			return readErr
		}
		var tape cassette.Cassette
		if unErr := json.Unmarshal(raw, &tape); unErr != nil {
			return fmt.Errorf("decode cassette %s: %w", fullPath, unErr)
		}
		if tape.SchemaVersion != "" && !strings.HasPrefix(tape.SchemaVersion, "mock-llm.cassette") {
			continue
		}
		rel, relErr := filepath.Rel(r.cassettesDir, fullPath)
		if relErr != nil {
			continue
		}
		cassetteID := strings.TrimSuffix(filepath.ToSlash(rel), ".json")
		if tape.ID != "" {
			cassetteID = strings.Trim(filepath.ToSlash(tape.ID), "/")
		}
		for _, it := range tape.Interactions {
			sc := ScenarioFromCassetteInteraction(cassetteID, tape.UpstreamProfile, tape.RecordedAt, it, 0)
			if len(it.Studio) > 0 {
				var meta scenarioStudioMeta
				if json.Unmarshal(it.Studio, &meta) == nil {
					if meta.ID != "" {
						sc.ID = meta.ID
					}
					if meta.SeqNo > 0 {
						sc.SeqNo = meta.SeqNo
					}
					if meta.GroupKey != "" {
						sc.GroupKey = meta.GroupKey
					}
					if meta.GroupTitle != "" {
						sc.GroupTitle = meta.GroupTitle
					}
					if meta.Name != "" {
						sc.Name = meta.Name
					}
					if meta.NegativeSpec != nil {
						sc.NegativeSpec = meta.NegativeSpec
					}
					if meta.ThinkingSpec != nil {
						sc.ThinkingSpec = meta.ThinkingSpec
					}
					if len(meta.Assertions) > 0 {
						sc.Assertions = append([]ScenarioAssertion(nil), meta.Assertions...)
					}
					if meta.SourceType != "" {
						sc.SourceType = meta.SourceType
					}
					if meta.Provider != "" {
						sc.Provider = NormalizeProvider(meta.Provider)
					}
					if meta.ProviderVariant != "" {
						sc.ProviderVariant = meta.ProviderVariant
					}
					if meta.Category != "" {
						sc.Category = meta.Category
					}
					if meta.VendorOnly != "" {
						sc.VendorOnly = meta.VendorOnly
					}
					if meta.HasSSEFault {
						sc.HasSSEFault = true
					}
					if meta.SSEFaultType != "" {
						sc.SSEFaultType = meta.SSEFaultType
					}
					if meta.MockScenario != "" {
						sc.Request.MockScenario = meta.MockScenario
					}
					if len(meta.Tags) > 0 {
						sc.Tags = append([]string(nil), meta.Tags...)
					}
					if meta.CreatedAt != "" {
						sc.CreatedAt = meta.CreatedAt
					}
					if meta.UpdatedAt != "" {
						sc.UpdatedAt = meta.UpdatedAt
					}
				}
			}
			sc.Provider = NormalizeProvider(sc.Provider)
			sc.CassetteID = cassetteID
			if sc.CassetteCaseID == "" {
				sc.CassetteCaseID = sc.CaseID
			}
			sc.SourceFile = "replay/cassettes/" + cassetteID + ".json"
			DetectAndEnrichTraits(sc)
			if sc.SeqNo >= r.nextSeq {
				r.nextSeq = sc.SeqNo + 1
			}
			r.scenarios[sc.ID] = sc
		}
	}

	// Ensure deterministic SeqNo for any newly loaded interaction lacking a persisted seq_no.
	var missing []*Scenario
	for _, sc := range r.scenarios {
		if sc.SeqNo <= 0 {
			missing = append(missing, sc)
		}
	}
	sort.Slice(missing, func(i, j int) bool {
		if missing[i].Suite != missing[j].Suite {
			return missing[i].Suite < missing[j].Suite
		}
		return missing[i].ID < missing[j].ID
	})
	for _, sc := range missing {
		sc.SeqNo = r.nextSeq
		r.nextSeq++
	}
	return nil
}

func (r *FileRepository) flushCassetteFileLocked(cassetteID string) error {
	cleanedID, targetPath, err := cassette.ResolveCassettePath(r.cassettesDir, cassetteID)
	if err != nil {
		return err
	}
	var batch []*Scenario
	for _, sc := range r.scenarios {
		if sc.CassetteID == cleanedID || sc.CassetteID == cassetteID {
			batch = append(batch, sc)
		}
	}
	if len(batch) == 0 {
		if err := os.Remove(targetPath); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	sort.Slice(batch, func(i, j int) bool {
		if batch[i].SeqNo != batch[j].SeqNo {
			return batch[i].SeqNo < batch[j].SeqNo
		}
		return batch[i].ID < batch[j].ID
	})

	tape := cassette.Cassette{
		SchemaVersion:   cassette.SchemaVersion,
		ID:              cleanedID,
		Description:     batch[0].Suite + " cassette",
		RecordedAt:      time.Now().UTC().Format(time.RFC3339),
		UpstreamProfile: batch[0].Provider,
		RepeatTrackTail: true,
	}
	if raw, readErr := os.ReadFile(targetPath); readErr == nil {
		var prev cassette.Cassette
		if json.Unmarshal(raw, &prev) == nil {
			if prev.Description != "" {
				tape.Description = prev.Description
			}
			if prev.RecordedAt != "" {
				tape.RecordedAt = prev.RecordedAt
			}
			if prev.UpstreamProfile != "" {
				tape.UpstreamProfile = prev.UpstreamProfile
			}
			tape.RepeatTrackTail = prev.RepeatTrackTail
		}
	}

	interactions := make([]cassette.Interaction, 0, len(batch))
	for i, sc := range batch {
		meta := scenarioStudioMeta{
			ID:              sc.ID,
			SeqNo:           sc.SeqNo,
			GroupKey:        sc.GroupKey,
			GroupTitle:      sc.GroupTitle,
			Name:            sc.Name,
			NegativeSpec:    sc.NegativeSpec,
			ThinkingSpec:    sc.ThinkingSpec,
			Assertions:      append([]ScenarioAssertion(nil), sc.Assertions...),
			SourceType:      sc.SourceType,
			Provider:        sc.Provider,
			ProviderVariant: sc.ProviderVariant,
			Category:        sc.Category,
			VendorOnly:      sc.VendorOnly,
			HasSSEFault:     sc.HasSSEFault,
			SSEFaultType:    sc.SSEFaultType,
			MockScenario:    sc.Request.MockScenario,
			Tags:            sc.Tags,
			CreatedAt:       sc.CreatedAt,
			UpdatedAt:       sc.UpdatedAt,
		}
		metaBytes, _ := json.Marshal(meta)

		desc := strings.TrimSpace(sc.Description)
		if desc == "" {
			desc = sc.Name
		}
		caseID := strings.TrimSpace(sc.CaseID)
		if caseID == "" {
			caseID = strings.TrimSpace(sc.CassetteCaseID)
		}
		interactions = append(interactions, cassette.Interaction{
			Seq:         i + 1,
			CaseID:      caseID,
			Description: desc,
			Note:        strings.TrimSpace(sc.Note),
			Track:       cassette.TrackMainTurn,
			Protocol:    ToDirectiveProtocol(sc.Protocol),
			WireFormat:  sc.WireFormat,
			Request: cassette.RecordedRequest{
				Method:       sc.Request.Method,
				Path:         sc.Request.Path,
				Query:        sc.Request.Query,
				Headers:      cloneStringMap(sc.Request.Headers),
				Model:        sc.Model,
				Stream:       sc.WireFormat == cassette.FormatSSE,
				ToolsCount:   len(sc.ToolNames),
				ToolNames:    append([]string(nil), sc.ToolNames...),
				ThinkingType: sc.ThinkingType,
				BodyJSON:     cloneRawMessage(sc.Request.BodyJSON),
				RawBody:      sc.Request.RawBody,
			},
			Response: cassette.RecordedResponse{
				Status:      sc.Response.Status,
				ContentType: sc.Response.ContentType,
				Headers:     cloneStringMap(sc.Response.Headers),
				JSONBody:    cloneRawMessage(sc.Response.JSONBody),
				RawBody:     sc.Response.RawBody,
				SSEFrames:   append([]sse.Frame(nil), sc.Response.SSEFrames...),
			},
			RecordedDurationMs: sc.Response.DurationMs,
			Studio:             metaBytes,
		})
	}
	tape.Interactions = interactions
	return writeJSONFileAtomic(targetPath, tape)
}

func writeJSONFileAtomic(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	encoded, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, encoded, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
