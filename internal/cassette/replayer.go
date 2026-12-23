package cassette

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"gateway/mock-llm/internal/directive"
)

// CassetteSummary describes one cassette file available under replay/cassettes/.
type CassetteSummary struct {
	ID              string         `json:"id"`
	Description     string         `json:"description,omitempty"`
	RecordedAt      string         `json:"recorded_at"`
	UpstreamProfile string         `json:"upstream_profile,omitempty"`
	Total           int            `json:"total_interactions"`
	TrackCounts     map[string]int `json:"track_counts"`
	Protocols       []string       `json:"protocols"`
	WireFormats     []string       `json:"wire_formats"`
}

// ReplayStatus describes the currently loaded cassette, per-track cursors, and disk inventory.
type ReplayStatus struct {
	Loaded          bool              `json:"loaded"`
	ActiveCassette  string            `json:"active_cassette,omitempty"`
	MatchMode       string            `json:"match_mode,omitempty"`
	RepeatTrackTail bool              `json:"repeat_track_tail"`
	TrackCursors    map[string]int    `json:"track_cursors,omitempty"`
	TrackTotals     map[string]int    `json:"track_totals,omitempty"`
	CassettesDir    string            `json:"cassettes_dir"`
	Available       []CassetteSummary `json:"available"`
}

// LoadReplayRequest loads a single cassette file or directory suite from replay/cassettes/<cassette>
// into active replay state.
type LoadReplayRequest struct {
	Cassette        string `json:"cassette"`
	RepeatTrackTail *bool  `json:"repeat_track_tail,omitempty"`
	MatchMode       string `json:"match_mode,omitempty"` // "track" (default for single file) or "request" (default for directory suite)
}

// MatchQuery carries incoming HTTP request attributes for cassette interaction lookup.
type MatchQuery struct {
	Method             string
	Path               string
	Query              string
	Headers            http.Header
	RawBody            []byte
	Directive          *directive.Directive
	ExplicitCassetteID string
	ExplicitCaseID     string
	ExplicitSeq        int
}

// Replayer serves deterministic zero-inference responses from recorded Cassette files.
type Replayer struct {
	mu             sync.Mutex
	cassettesDir   string
	active         *Cassette
	activeCanon    []string
	matchMode      string
	byTrack        map[string][]Interaction
	cursors        map[string]int
	requestCursors map[string]int
}

// NewReplayer constructs a Replayer reading cassettes from cassettesDir.
func NewReplayer(cassettesDir string) *Replayer {
	return &Replayer{
		cassettesDir: cassettesDir,
	}
}

// Load reads, validates, and activates a single cassette file or directory suite under replay/cassettes/.
func (rep *Replayer) Load(req LoadReplayRequest) (*Cassette, error) {
	tape, isSuite, err := rep.ReadCassetteOrSuite(req.Cassette)
	if err != nil {
		return nil, err
	}
	if req.RepeatTrackTail != nil {
		tape.RepeatTrackTail = *req.RepeatTrackTail
	}
	mode := strings.ToLower(strings.TrimSpace(req.MatchMode))
	if mode == "" {
		if isSuite {
			mode = MatchModeRequest
		} else {
			mode = MatchModeTrack
		}
	}
	if mode != MatchModeTrack && mode != MatchModeRequest {
		return nil, fmt.Errorf("invalid match_mode %q (want %q or %q)", req.MatchMode, MatchModeTrack, MatchModeRequest)
	}
	rep.mu.Lock()
	defer rep.mu.Unlock()
	rep.activateLocked(tape, mode)
	return tape, nil
}

// LoadDirect validates and activates an in-memory Cassette constructed from any storage backend
// (such as Studio's File or MySQL repository) without requiring a file under replay/cassettes/.
func (rep *Replayer) LoadDirect(tape *Cassette, matchMode string) error {
	if err := Validate(tape); err != nil {
		return err
	}
	mode := strings.ToLower(strings.TrimSpace(matchMode))
	if mode == "" {
		mode = MatchModeRequest
	}
	if mode != MatchModeTrack && mode != MatchModeRequest {
		return fmt.Errorf("invalid match_mode %q (want %q or %q)", matchMode, MatchModeTrack, MatchModeRequest)
	}
	cp := cloneCassette(tape)
	rep.mu.Lock()
	defer rep.mu.Unlock()
	rep.activateLocked(cp, mode)
	return nil
}

// ReadCassette loads and validates a single cassette file without changing active state.
func (rep *Replayer) ReadCassette(cassetteID string) (*Cassette, error) {
	_, targetPath, err := ResolveCassettePath(rep.cassettesDir, cassetteID)
	if err != nil {
		return nil, err
	}
	return readAndValidateCassetteFile(cassetteID, targetPath)
}

// ReadCassetteOrSuite loads either a single cassette JSON file (<root>/<id>.json) or merges all
// validated cassettes under directory <root>/<id>/ into a single replayable suite cassette.
func (rep *Replayer) ReadCassetteOrSuite(cassetteID string) (*Cassette, bool, error) {
	cleanedID, filePath, err := ResolveCassettePath(rep.cassettesDir, cassetteID)
	if err != nil {
		return nil, false, err
	}
	if info, statErr := os.Stat(filePath); statErr == nil && !info.IsDir() {
		tape, err := readAndValidateCassetteFile(cleanedID, filePath)
		return tape, false, err
	}

	absRoot, err := filepath.Abs(rep.cassettesDir)
	if err != nil {
		return nil, false, err
	}
	dirPath := filepath.Join(absRoot, filepath.FromSlash(cleanedID))
	rel, err := filepath.Rel(absRoot, dirPath)
	if err != nil || strings.HasPrefix(rel, "..") {
		return nil, false, fmt.Errorf("cassette suite %q escapes root", cassetteID)
	}
	info, statErr := os.Stat(dirPath)
	if statErr != nil || !info.IsDir() {
		return nil, false, fmt.Errorf("read cassette %q: not found as file or directory under %s", cassetteID, rep.cassettesDir)
	}

	var files []string
	err = filepath.WalkDir(dirPath, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !d.IsDir() && strings.HasSuffix(d.Name(), ".json") {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return nil, false, fmt.Errorf("scan cassette suite %q: %w", cleanedID, err)
	}
	sort.Strings(files)
	if len(files) == 0 {
		return nil, false, fmt.Errorf("cassette suite %q contains no .json cassettes", cleanedID)
	}

	merged := &Cassette{
		SchemaVersion:   SchemaVersion,
		ID:              cleanedID,
		Description:     fmt.Sprintf("Merged suite (%d cassettes) under %s", len(files), cleanedID),
		RepeatTrackTail: true,
	}
	seq := 1
	for _, f := range files {
		sub, err := readAndValidateCassetteFile(f, f)
		if err != nil {
			return nil, false, err
		}
		if merged.RecordedAt == "" {
			merged.RecordedAt = sub.RecordedAt
		}
		if merged.UpstreamProfile == "" {
			merged.UpstreamProfile = sub.UpstreamProfile
		}
		for _, it := range sub.Interactions {
			cp := it
			cp.Seq = seq
			seq++
			merged.Interactions = append(merged.Interactions, cp)
		}
	}
	if err := Validate(merged); err != nil {
		return nil, false, err
	}
	return merged, true, nil
}

func readAndValidateCassetteFile(label, targetPath string) (*Cassette, error) {
	raw, err := os.ReadFile(targetPath)
	if err != nil {
		return nil, fmt.Errorf("read cassette %q: %w", label, err)
	}
	var tape Cassette
	if err := json.Unmarshal(raw, &tape); err != nil {
		return nil, fmt.Errorf("parse cassette %q: %w", label, err)
	}
	if err := Validate(&tape); err != nil {
		return nil, err
	}
	return &tape, nil
}

// ActiveID returns the logical ID of the currently loaded cassette, or empty string if none.
func (rep *Replayer) ActiveID() string {
	rep.mu.Lock()
	defer rep.mu.Unlock()
	if rep.active == nil {
		return ""
	}
	return rep.active.ID
}

// ActiveCassetteClone returns a deep clone of the currently loaded cassette (or nil if unloaded).
func (rep *Replayer) ActiveCassetteClone() *Cassette {
	rep.mu.Lock()
	defer rep.mu.Unlock()
	if rep.active == nil {
		return nil
	}
	return cloneCassette(rep.active)
}

// ActiveInteractionCount returns the number of interactions in the currently loaded cassette.
func (rep *Replayer) ActiveInteractionCount() int {
	rep.mu.Lock()
	defer rep.mu.Unlock()
	if rep.active == nil {
		return 0
	}
	return len(rep.active.Interactions)
}

// IsActive reports whether a cassette or suite is currently loaded.
func (rep *Replayer) IsActive() bool {
	rep.mu.Lock()
	defer rep.mu.Unlock()
	return rep.active != nil
}

// MatchMode returns the active matching mode ("track" or "request"), or empty if unloaded.
func (rep *Replayer) MatchMode() string {
	rep.mu.Lock()
	defer rep.mu.Unlock()
	if rep.active == nil {
		return ""
	}
	return rep.matchMode
}

// CanMatchNonPost reports whether the currently loaded cassette should intercept a non-POST request
// (such as GET /v1/models, GET /v1/models/{id}, or negative GET /v1/chat/completions 405 tests).
func (rep *Replayer) CanMatchNonPost(method, path, explicitCaseID string) bool {
	rep.mu.Lock()
	defer rep.mu.Unlock()
	if rep.active == nil {
		return false
	}
	if strings.TrimSpace(explicitCaseID) != "" {
		return true
	}
	if rep.matchMode == MatchModeTrack && len(rep.active.Interactions) == 1 {
		return strings.EqualFold(rep.active.Interactions[0].Request.Method, method)
	}
	for i := range rep.active.Interactions {
		req := rep.active.Interactions[i].Request
		if strings.EqualFold(req.Method, method) && req.Path == path {
			return true
		}
	}
	return false
}

// Reset either rewinds cursors of the loaded cassette (rewindOnly=true) or unloads active replay mode.
func (rep *Replayer) Reset(rewindOnly bool) {
	rep.mu.Lock()
	defer rep.mu.Unlock()
	if rewindOnly && rep.active != nil {
		for k := range rep.cursors {
			rep.cursors[k] = 0
		}
		rep.requestCursors = make(map[string]int)
		return
	}
	rep.active = nil
	rep.activeCanon = nil
	rep.matchMode = ""
	rep.byTrack = nil
	rep.cursors = nil
	rep.requestCursors = nil
}

// MatchNext preserves backwards compatibility for callers matching only by Directive + explicit cassette/seq.
func (rep *Replayer) MatchNext(d *directive.Directive, explicitCassetteID string, explicitSeq int) (*Interaction, bool, error) {
	return rep.Match(MatchQuery{
		Directive:          d,
		ExplicitCassetteID: explicitCassetteID,
		ExplicitSeq:        explicitSeq,
	})
}

// Match selects the recorded Interaction for q from either an explicit header-addressed cassette/suite
// or the currently loaded active cassette/suite.
func (rep *Replayer) Match(q MatchQuery) (it *Interaction, autoAuxFallback bool, err error) {
	explicitCase := strings.TrimSpace(q.ExplicitCaseID)

	if strings.TrimSpace(q.ExplicitCassetteID) != "" {
		tape, isSuite, err := rep.ReadCassetteOrSuite(q.ExplicitCassetteID)
		if err != nil {
			return nil, false, err
		}
		if explicitCase != "" {
			if found := findByCaseID(tape.Interactions, explicitCase); found != nil {
				return found, false, nil
			}
			return nil, false, fmt.Errorf("case %q not found in cassette %q", explicitCase, tape.ID)
		}
		if q.ExplicitSeq > 0 {
			if found := findBySeq(tape.Interactions, q.ExplicitSeq); found != nil {
				return found, false, nil
			}
		}
		if isSuite {
			matched, matchErr := selectByRequest(tape.Interactions, nil, q, nil, true)
			if matchErr != nil {
				return nil, false, fmt.Errorf("suite %q: %w", tape.ID, matchErr)
			}
			return matched, false, nil
		}
		// For a single cassette addressed without CaseID/Seq:
		// if request carries method/path/body and exactly matches a stored raw request, prefer that exact match.
		if q.Method != "" && q.Path != "" {
			if exact := findExactRequestMatch(tape.Interactions, nil, q, nil, true); exact != nil {
				return exact, false, nil
			}
		}
		if q.Directive != nil {
			track := ClassifyTrack(q.Directive)
			for i := range tape.Interactions {
				if tape.Interactions[i].Track == track {
					cp := tape.Interactions[i]
					return &cp, false, nil
				}
			}
		}
		cp := tape.Interactions[0]
		return &cp, false, nil
	}

	rep.mu.Lock()
	defer rep.mu.Unlock()
	if rep.active == nil {
		return nil, false, nil
	}
	if explicitCase != "" {
		if found := findByCaseID(rep.active.Interactions, explicitCase); found != nil {
			return found, false, nil
		}
		return nil, false, fmt.Errorf("case %q not found in active cassette %q", explicitCase, rep.active.ID)
	}
	if q.ExplicitSeq > 0 {
		if found := findBySeq(rep.active.Interactions, q.ExplicitSeq); found != nil {
			return found, false, nil
		}
	}
	if rep.matchMode == MatchModeRequest {
		matched, matchErr := selectByRequest(rep.active.Interactions, rep.activeCanon, q, rep.requestCursors, rep.active.RepeatTrackTail)
		if matchErr != nil {
			return nil, false, fmt.Errorf("cassette %q: %w", rep.active.ID, matchErr)
		}
		return matched, false, nil
	}

	if len(rep.active.Interactions) == 1 {
		cp := rep.active.Interactions[0]
		return &cp, false, nil
	}

	track := TrackMainTurn
	if q.Directive != nil {
		track = ClassifyTrack(q.Directive)
	}
	items := rep.byTrack[track]
	if len(items) == 0 {
		if track == TrackAuxiliary {
			return nil, true, nil
		}
		// Fallback to main_turn if only one track was recorded.
		items = rep.byTrack[TrackMainTurn]
		track = TrackMainTurn
		if len(items) == 0 {
			items = rep.active.Interactions
		}
	}
	idx := rep.cursors[track]
	if idx >= len(items) {
		if !rep.active.RepeatTrackTail {
			return nil, false, fmt.Errorf("cassette %q track %q exhausted (%d interactions)", rep.active.ID, track, len(items))
		}
		idx = len(items) - 1
	} else {
		rep.cursors[track] = idx + 1
	}
	cp := items[idx]
	return &cp, false, nil
}

// Status lists disk cassettes and current replay cursor state.
func (rep *Replayer) Status() (ReplayStatus, error) {
	avail, err := ListCassettes(rep.cassettesDir)
	if err != nil {
		return ReplayStatus{}, err
	}
	rep.mu.Lock()
	defer rep.mu.Unlock()
	st := ReplayStatus{
		Loaded:       rep.active != nil,
		CassettesDir: rep.cassettesDir,
		Available:    avail,
	}
	if rep.active != nil {
		st.ActiveCassette = rep.active.ID
		st.MatchMode = rep.matchMode
		st.RepeatTrackTail = rep.active.RepeatTrackTail
		st.TrackCursors = make(map[string]int, len(rep.cursors))
		st.TrackTotals = make(map[string]int, len(rep.byTrack))
		for k, v := range rep.cursors {
			st.TrackCursors[k] = v
		}
		for k, list := range rep.byTrack {
			st.TrackTotals[k] = len(list)
		}
	}
	return st, nil
}

// ListCassettes scans rootDir for *.json cassettes and returns sorted summaries.
func ListCassettes(rootDir string) ([]CassetteSummary, error) {
	var out []CassetteSummary
	if _, err := os.Stat(rootDir); os.IsNotExist(err) {
		return out, nil
	}
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return nil, err
	}
	err = filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".json") {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var tape Cassette
		if err := json.Unmarshal(raw, &tape); err != nil {
			return fmt.Errorf("decode %s: %w", path, err)
		}
		if err := Validate(&tape); err != nil {
			return fmt.Errorf("invalid cassette %s: %w", path, err)
		}
		protos := make(map[string]bool)
		formats := make(map[string]bool)
		for _, it := range tape.Interactions {
			protos[string(it.Protocol)] = true
			formats[it.WireFormat] = true
		}
		out = append(out, CassetteSummary{
			ID:              tape.ID,
			Description:     tape.Description,
			RecordedAt:      tape.RecordedAt,
			UpstreamProfile: tape.UpstreamProfile,
			Total:           len(tape.Interactions),
			TrackCounts:     countTracks(tape.Interactions),
			Protocols:       sortedMapKeys(protos),
			WireFormats:     sortedMapKeys(formats),
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (rep *Replayer) activateLocked(tape *Cassette, matchMode string) {
	rep.active = tape
	rep.activeCanon = make([]string, len(tape.Interactions))
	rep.matchMode = matchMode
	rep.byTrack = make(map[string][]Interaction)
	rep.cursors = make(map[string]int)
	rep.requestCursors = make(map[string]int)
	for i, it := range tape.Interactions {
		rep.activeCanon[i] = candidateCanonicalBody(it.Request)
		rep.byTrack[it.Track] = append(rep.byTrack[it.Track], it)
		if _, exists := rep.cursors[it.Track]; !exists {
			rep.cursors[it.Track] = 0
		}
	}
}

func findByCaseID(items []Interaction, caseID string) *Interaction {
	for i := range items {
		if items[i].CaseID == caseID {
			cp := items[i]
			return &cp
		}
	}
	return nil
}

func findBySeq(items []Interaction, seq int) *Interaction {
	for i := range items {
		if items[i].Seq == seq {
			cp := items[i]
			return &cp
		}
	}
	if seq >= 1 && seq <= len(items) {
		cp := items[seq-1]
		return &cp
	}
	return nil
}

func findExactRequestMatch(items []Interaction, precomputedCanon []string, q MatchQuery, cursors map[string]int, repeatTail bool) *Interaction {
	reqMethod := strings.ToUpper(strings.TrimSpace(q.Method))
	inCanon := canonicalizeBody(q.RawBody)

	var exact []Interaction
	for i := range items {
		it := items[i]
		if !strings.EqualFold(it.Request.Method, reqMethod) || it.Request.Path != q.Path {
			continue
		}
		if len(it.Request.BodyJSON) == 0 && it.Request.RawBody == "" && len(bytes.TrimSpace(q.RawBody)) > 0 {
			// Legacy cassette without raw request body stored; never false-match as exact.
			continue
		}
		candCanon := ""
		if len(precomputedCanon) == len(items) {
			candCanon = precomputedCanon[i]
		} else {
			candCanon = candidateCanonicalBody(it.Request)
		}
		if candCanon == inCanon {
			exact = append(exact, it)
		}
	}
	if len(exact) == 0 {
		return nil
	}
	bestScore := -1 << 30
	var winners []Interaction
	for _, cand := range exact {
		sc := scoreRequestHeaders(cand.Request.Headers, q.Headers)
		if sc > bestScore {
			bestScore = sc
			winners = []Interaction{cand}
		} else if sc == bestScore {
			winners = append(winners, cand)
		}
	}
	if len(winners) == 1 || cursors == nil {
		cp := winners[0]
		return &cp
	}
	sigKey := fmt.Sprintf("%s|%s|%d|%s", reqMethod, q.Path, bestScore, inCanon)
	idx := cursors[sigKey]
	if idx >= len(winners) {
		if !repeatTail {
			return nil
		}
		idx = len(winners) - 1
	} else {
		cursors[sigKey] = idx + 1
	}
	cp := winners[idx]
	return &cp
}

func selectByRequest(items []Interaction, precomputedCanon []string, q MatchQuery, cursors map[string]int, repeatTail bool) (*Interaction, error) {
	if exact := findExactRequestMatch(items, precomputedCanon, q, cursors, repeatTail); exact != nil {
		return exact, nil
	}

	reqMethod := strings.ToUpper(strings.TrimSpace(q.Method))
	var pathCandidates []Interaction
	for i := range items {
		if strings.EqualFold(items[i].Request.Method, reqMethod) && items[i].Request.Path == q.Path {
			pathCandidates = append(pathCandidates, items[i])
		}
	}
	if len(pathCandidates) == 0 {
		return nil, fmt.Errorf("no interaction matching %s %s", reqMethod, q.Path)
	}
	if len(pathCandidates) == 1 {
		cp := pathCandidates[0]
		return &cp, nil
	}

	var inReq RecordedRequest
	if q.Directive != nil {
		inReq = BuildRecordedRequest(reqMethod, q.Path, q.Query, q.Directive)
	}

	bestIdx := 0
	bestScore := -1 << 30
	for i, cand := range pathCandidates {
		sc := scoreRequestHeaders(cand.Request.Headers, q.Headers)
		if q.Directive != nil {
			if cand.Request.Stream == inReq.Stream {
				sc += 25
			} else {
				sc -= 25
			}
			if inReq.LastUserSnippet != "" && cand.Request.LastUserSnippet != "" {
				if cand.Request.LastUserSnippet == inReq.LastUserSnippet {
					sc += 35
				} else if strings.Contains(cand.Request.LastUserSnippet, inReq.LastUserSnippet) ||
					strings.Contains(inReq.LastUserSnippet, cand.Request.LastUserSnippet) {
					sc += 18
				}
			}
			if inReq.SystemSnippet != "" && cand.Request.SystemSnippet == inReq.SystemSnippet {
				sc += 12
			}
			if inReq.Model != "" && cand.Request.Model == inReq.Model {
				sc += 10
			}
			if cand.Request.ToolsCount == inReq.ToolsCount {
				sc += 8
			}
			if cand.Request.HasJSONSchema == inReq.HasJSONSchema {
				sc += 8
			}
			if inReq.ThinkingType != "" && cand.Request.ThinkingType == inReq.ThinkingType {
				sc += 8
			}
		}
		if sc > bestScore {
			bestScore = sc
			bestIdx = i
		}
	}
	cp := pathCandidates[bestIdx]
	return &cp, nil
}

func candidateCanonicalBody(req RecordedRequest) string {
	if len(req.BodyJSON) > 0 {
		return canonicalizeBody(req.BodyJSON)
	}
	if req.RawBody != "" {
		return canonicalizeBody([]byte(req.RawBody))
	}
	return ""
}

func canonicalizeBody(raw []byte) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return ""
	}
	var parsed any
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	if err := dec.Decode(&parsed); err != nil {
		return string(trimmed)
	}
	// Ensure no trailing non-whitespace bytes after the first JSON value.
	var extra any
	if err := dec.Decode(&extra); err == nil {
		return string(trimmed)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(parsed); err != nil {
		return string(trimmed)
	}
	return strings.TrimSuffix(buf.String(), "\n")
}

func scoreRequestHeaders(recorded map[string]string, incoming http.Header) int {
	score := 0
	recCT := normalizeMediaType(headerLookupCI(recorded, "Content-Type"))
	inCT := normalizeMediaType(incoming.Get("Content-Type"))
	if recCT != "" && inCT != "" {
		if recCT == inCT {
			score += 10
		} else {
			score -= 10
		}
	} else if recCT != "" && recCT != "application/json" && inCT == "" {
		score -= 10
	}

	for _, hk := range []string{"anthropic-version", "Authorization", "x-api-key"} {
		recHas := headerLookupCI(recorded, hk) != ""
		inHas := strings.TrimSpace(incoming.Get(hk)) != ""
		if recHas == inHas {
			score += 4
		} else {
			score -= 4
		}
	}
	return score
}

func headerLookupCI(m map[string]string, name string) string {
	for k, v := range m {
		if strings.EqualFold(k, name) {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func normalizeMediaType(ct string) string {
	ct = strings.ToLower(strings.TrimSpace(ct))
	if semi := strings.IndexByte(ct, ';'); semi != -1 {
		ct = strings.TrimSpace(ct[:semi])
	}
	return ct
}

func sortedMapKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
