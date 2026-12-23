package studio

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

var ErrNotFound = errors.New("not found")

// StorageConfig configures which Repository backend (file or mysql) Studio uses.
type StorageConfig struct {
	Backend      string // "file" (default) or "mysql"
	DataDir      string // root directory for runtime Studio metadata/runs (default "data/studio")
	CassettesDir string // SSOT directory for Scenario/Cassette JSON files (default "<DataDir>/cassettes" or "replay/cassettes")
	MySQLDriver  string // database/sql driver name (default "mysql")
	MySQLDSN     string // MySQL DSN when Backend == "mysql"
}

// Repository abstracts persistent storage for Scenarios, TestSuites, and ReplayRuns
// across both File-backed and MySQL-backed implementations.
type Repository interface {
	BackendName() string
	Init(ctx context.Context) error
	Close() error

	CountScenarios(ctx context.Context) (int, error)
	ListFacets(ctx context.Context) (FacetSummary, error)
	ListScenarios(ctx context.Context, filter ScenarioFilter) (ScenarioPage, error)
	ListScenarioGroups(ctx context.Context, filter ScenarioFilter) (ScenarioGroupPage, error)
	GetScenario(ctx context.Context, id string) (*Scenario, error)
	ResolveScenariosForReplay(ctx context.Context, req ReplayRunRequest) ([]*Scenario, error)
	UpsertScenario(ctx context.Context, sc *Scenario) (*Scenario, error)
	BulkUpsertScenarios(ctx context.Context, items []*Scenario) (int, error)
	DeleteScenario(ctx context.Context, id string) error

	ListSuites(ctx context.Context) ([]TestSuite, error)
	UpsertSuite(ctx context.Context, suite TestSuite) (*TestSuite, error)
	DeleteSuite(ctx context.Context, id string) error

	SaveReplayRun(ctx context.Context, run *ReplayRun) error
	GetReplayRun(ctx context.Context, id string) (*ReplayRun, error)
	ListReplayRuns(ctx context.Context, limit int) ([]ReplayRun, error)

	ListEndpoints(ctx context.Context, kind string) ([]StudioEndpoint, error)
	GetEndpoint(ctx context.Context, id string) (*StudioEndpoint, error)
	UpsertEndpoint(ctx context.Context, ep StudioEndpoint) (*StudioEndpoint, error)
	DeleteEndpoint(ctx context.Context, id string) error
}

// OpenRepository instantiates and initializes either FileRepository or MySQLRepository.
func OpenRepository(ctx context.Context, cfg StorageConfig) (Repository, error) {
	backend := strings.ToLower(strings.TrimSpace(cfg.Backend))
	if backend == "" {
		backend = "file"
	}
	var repo Repository
	var err error
	switch backend {
	case "file":
		dir := strings.TrimSpace(cfg.DataDir)
		if dir == "" {
			dir = "data/studio"
		}
		repo = NewFileRepositoryWithCassettes(dir, strings.TrimSpace(cfg.CassettesDir))
	case "mysql":
		driver := strings.TrimSpace(cfg.MySQLDriver)
		if driver == "" {
			driver = "mysql"
		}
		repo, err = OpenMySQLRepository(driver, cfg.MySQLDSN)
		if err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unsupported storage backend %q (want \"file\" or \"mysql\")", cfg.Backend)
	}
	if err := repo.Init(ctx); err != nil {
		_ = repo.Close()
		return nil, err
	}
	return repo, nil
}

// NormalizeFilter defaults pagination bounds safely and normalizes provider aliases.
func NormalizeFilter(f ScenarioFilter) ScenarioFilter {
	if len(f.Providers) > 0 {
		norm := make([]string, 0, len(f.Providers))
		for _, p := range f.Providers {
			p = strings.TrimSpace(p)
			if p == "" || strings.EqualFold(p, "all") {
				norm = append(norm, p)
				continue
			}
			norm = append(norm, NormalizeProvider(p))
		}
		f.Providers = norm
	}
	if f.Page < 1 {
		f.Page = 1
	}
	if f.PageSize <= 0 {
		f.PageSize = 15
	}
	if f.PageSize > 5000 {
		f.PageSize = 5000
	}
	return f
}

// MatchesFilter evaluates all 6 prototype filter dimensions + suite/wire_format/keyword search.
func MatchesFilter(sc *Scenario, f ScenarioFilter) bool {
	if sc == nil {
		return false
	}
	if len(f.Providers) > 0 {
		matched := false
		for _, p := range f.Providers {
			p = strings.TrimSpace(p)
			if p == "" || strings.EqualFold(p, "all") {
				matched = true
				break
			}
			np := NormalizeProvider(p)
			if strings.EqualFold(NormalizeProvider(sc.Provider), np) || strings.EqualFold(sc.ProviderVariant, np) || strings.EqualFold(sc.ProviderVariant, p) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	if len(f.Protocols) > 0 {
		matched := false
		for _, pr := range f.Protocols {
			pr = strings.TrimSpace(pr)
			if pr == "" || strings.EqualFold(pr, "all") {
				matched = true
				break
			}
			if strings.EqualFold(sc.Protocol, pr) || strings.EqualFold(sc.Protocol, NormalizeProtocol("", pr)) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	if cat := strings.TrimSpace(f.Category); cat != "" && !strings.EqualFold(cat, "all") {
		if !strings.EqualFold(sc.Category, cat) {
			return false
		}
	}
	if vo := strings.ToLower(strings.TrimSpace(f.VendorOnly)); vo != "" && vo != "all" {
		switch vo {
		case "common", "none", "standard":
			if sc.VendorOnly != "" {
				return false
			}
		case "any", "exclusive":
			if sc.VendorOnly == "" {
				return false
			}
		default:
			if !strings.EqualFold(sc.VendorOnly, vo) {
				return false
			}
		}
	}
	if sseCond := strings.TrimSpace(f.SSEFault); sseCond != "" && !strings.EqualFold(sseCond, "all") {
		switch strings.ToLower(sseCond) {
		case "any", "true", "yes":
			if !sc.HasSSEFault {
				return false
			}
		case "none", "false", "no":
			if sc.HasSSEFault {
				return false
			}
		default:
			if !sc.HasSSEFault || !strings.EqualFold(sc.SSEFaultType, sseCond) {
				return false
			}
		}
	}
	if f.HasTools != nil && sc.HasTools != *f.HasTools {
		return false
	}
	if f.HasThinking != nil && sc.HasThinking != *f.HasThinking {
		return false
	}
	if f.HasMultimodal != nil && sc.HasMultimodal != *f.HasMultimodal {
		return false
	}
	if suite := strings.TrimSpace(f.Suite); suite != "" && !strings.EqualFold(suite, "all") {
		if !strings.EqualFold(sc.Suite, suite) {
			return false
		}
	}
	if wf := strings.TrimSpace(f.WireFormat); wf != "" && !strings.EqualFold(wf, "all") {
		if !strings.EqualFold(sc.WireFormat, wf) {
			return false
		}
	}
	if st := strings.TrimSpace(f.SourceType); st != "" && !strings.EqualFold(st, "all") {
		if !strings.EqualFold(sc.SourceType, st) {
			return false
		}
	}
	if sg := strings.ToLower(strings.TrimSpace(f.StatusGroup)); sg != "" && sg != "all" {
		isRST := IsRSTScenario(sc)
		st := sc.Response.Status
		switch sg {
		case "2xx", "ok", "success":
			if isRST || st < 200 || st >= 300 {
				return false
			}
		case "4xx", "negative":
			if isRST || st < 400 || st >= 500 {
				return false
			}
		case "5xx":
			if isRST || st < 500 || st >= 600 {
				return false
			}
		case "rst", "reset", "tcp_rst":
			if !isRST {
				return false
			}
		case "error":
			if !isRST && st >= 200 && st < 300 {
				return false
			}
		}
	}
	if ti := strings.ToLower(strings.TrimSpace(f.ThinkingIntent)); ti != "" && ti != "all" {
		if sc.ThinkingSpec == nil || !strings.EqualFold(sc.ThinkingSpec.Intent, ti) {
			return false
		}
	}
	if tm := strings.ToLower(strings.TrimSpace(f.ThinkingMechanism)); tm != "" && tm != "all" {
		if sc.ThinkingSpec == nil || !strings.EqualFold(sc.ThinkingSpec.Mechanism, tm) {
			return false
		}
	}
	if tl := strings.ToLower(strings.TrimSpace(f.ThinkingLevel)); tl != "" && tl != "all" {
		if sc.ThinkingSpec == nil || !strings.EqualFold(sc.ThinkingSpec.Level, tl) {
			return false
		}
	}
	if te := strings.ToLower(strings.TrimSpace(f.ThinkingEffect)); te != "" && te != "all" {
		if sc.ThinkingSpec == nil || !strings.EqualFold(sc.ThinkingSpec.Effect, te) {
			return false
		}
	}
	if gk := strings.TrimSpace(f.GroupKey); gk != "" {
		scGK, _ := ResolveScenarioGroup(sc)
		if !strings.EqualFold(scGK, gk) {
			return false
		}
	}
	if q := strings.ToLower(strings.TrimSpace(f.Query)); q != "" {
		scGK, scGT := ResolveScenarioGroup(sc)
		var negParts string
		if sc.NegativeSpec != nil {
			negParts = strings.Join([]string{
				sc.NegativeSpec.Action,
				NegativeActionLabel(sc.NegativeSpec.Action),
				sc.NegativeSpec.Field,
				sc.NegativeSpec.Value,
				sc.NegativeSpec.Violation,
			}, " ")
		}
		var thinkParts string
		if sc.ThinkingSpec != nil {
			thinkParts = strings.Join([]string{
				sc.ThinkingSpec.Intent,
				ThinkingIntentLabel(sc.ThinkingSpec.Intent),
				sc.ThinkingSpec.Mechanism,
				ThinkingMechanismLabel(sc.ThinkingSpec.Mechanism),
				sc.ThinkingSpec.Level,
				ThinkingLevelLabel(sc.ThinkingSpec.Level),
				sc.ThinkingSpec.Effect,
				ThinkingEffectLabel(sc.ThinkingSpec.Effect),
			}, " ")
		}
		haystack := strings.ToLower(strings.Join([]string{
			fmt.Sprintf("%d", sc.SeqNo),
			sc.ID,
			sc.CaseID,
			scGK,
			scGT,
			sc.Name,
			sc.Description,
			sc.Note,
			negParts,
			thinkParts,
			sc.Provider,
			ProviderDisplayLabel(sc.Provider),
			sc.ProviderVariant,
			sc.Protocol,
			sc.Category,
			ChineseCategoryLabel(sc.Category),
			sc.VendorOnly,
			VendorOnlyDisplayLabel(sc.VendorOnly),
			sc.Suite,
			sc.Model,
			sc.SSEFaultType,
			ChineseSSEFaultLabel(sc.SSEFaultType),
			sc.Request.Path,
			sc.Response.TextPreview,
			strings.Join(sc.Tags, " "),
			strings.Join(sc.ToolNames, " "),
		}, " "))
		if !strings.Contains(haystack, q) {
			return false
		}
	}
	return true
}

// BuildFacets computes ordered provider, protocol, SSE fault, and suite facet counts.
func BuildFacets(all []*Scenario, suites []TestSuite) FacetSummary {
	providerCounts := make(map[string]int)
	protocolCounts := make(map[string]int)
	categoryCounts := make(map[string]int)
	categoryGroups := make(map[string]map[string]bool)
	allGroups := make(map[string]bool)
	vendorOnlyCounts := make(map[string]int)
	faultCounts := make(map[string]int)
	suiteCounts := make(map[string]int)
	thinkIntentCounts := make(map[string]int)
	thinkMechCounts := make(map[string]int)
	thinkLevelCounts := make(map[string]int)
	thinkEffectCounts := make(map[string]int)
	var count2xx, count4xx, count5xx, countRST int

	summary := FacetSummary{
		TotalScenarios: len(all),
	}

	for _, sc := range all {
		gk, _ := ResolveScenarioGroup(sc)
		if gk != "" {
			allGroups[gk] = true
			if sc.Category != "" {
				if categoryGroups[sc.Category] == nil {
					categoryGroups[sc.Category] = make(map[string]bool)
				}
				categoryGroups[sc.Category][gk] = true
			}
		}
		switch {
		case IsRSTScenario(sc):
			countRST++
		case sc.Response.Status >= 200 && sc.Response.Status < 300:
			count2xx++
		case sc.Response.Status >= 400 && sc.Response.Status < 500:
			count4xx++
		case sc.Response.Status >= 500 && sc.Response.Status < 600:
			count5xx++
		}
		providerCounts[NormalizeProvider(sc.Provider)]++
		protocolCounts[sc.Protocol]++
		if sc.Category != "" {
			categoryCounts[sc.Category]++
		}
		if sc.VendorOnly != "" {
			vendorOnlyCounts[sc.VendorOnly]++
		}
		suiteCounts[sc.Suite]++
		if sc.HasSSEFault {
			summary.SSEFaultCount++
			ft := sc.SSEFaultType
			if ft == "" {
				ft = "sse_anomaly"
			}
			faultCounts[ft]++
		}
		if sc.HasTools {
			summary.ToolsCount++
		}
		if sc.HasThinking {
			summary.ThinkingCount++
		}
		if sc.ThinkingSpec != nil {
			if sc.ThinkingSpec.Intent != "" {
				thinkIntentCounts[sc.ThinkingSpec.Intent]++
			}
			if sc.ThinkingSpec.Mechanism != "" {
				thinkMechCounts[sc.ThinkingSpec.Mechanism]++
			}
			if sc.ThinkingSpec.Level != "" {
				thinkLevelCounts[sc.ThinkingSpec.Level]++
			}
			if sc.ThinkingSpec.Effect != "" {
				thinkEffectCounts[sc.ThinkingSpec.Effect]++
			}
		}
		if sc.HasMultimodal {
			summary.MultimodalCnt++
		}
	}

	seenProvider := make(map[string]bool)
	for _, fp := range FeaturedProviders {
		seenProvider[fp] = true
		if providerCounts[fp] <= 0 {
			continue
		}
		summary.Providers = append(summary.Providers, FacetCount{
			Key:      fp,
			Label:    ProviderDisplayLabel(fp),
			Count:    providerCounts[fp],
			Featured: true,
		})
	}
	extraProviders := make([]string, 0)
	for k, cnt := range providerCounts {
		if k != "" && cnt > 0 && !seenProvider[k] {
			extraProviders = append(extraProviders, k)
		}
	}
	sort.Strings(extraProviders)
	for _, ep := range extraProviders {
		summary.Providers = append(summary.Providers, FacetCount{
			Key:      ep,
			Label:    ProviderDisplayLabel(ep),
			Count:    providerCounts[ep],
			Featured: false,
		})
	}

	protoLabels := map[string]string{
		ProtoChat:      "chat",
		ProtoResponses: "Responses",
		ProtoMessage:   "message",
		ProtoGemini:    "gemini",
	}
	for _, pr := range CanonicalProtocols {
		summary.Protocols = append(summary.Protocols, FacetCount{
			Key:      pr,
			Label:    protoLabels[pr],
			Count:    protocolCounts[pr],
			Featured: true,
		})
	}

	summary.TotalGroups = len(allGroups)

	for _, cat := range CanonicalCategories {
		if categoryCounts[cat] <= 0 {
			continue
		}
		summary.Categories = append(summary.Categories, FacetCount{
			Key:        cat,
			Label:      ChineseCategoryLabel(cat),
			Count:      categoryCounts[cat],
			GroupCount: len(categoryGroups[cat]),
			Featured:   true,
		})
	}

	vendorKeys := make([]string, 0, len(vendorOnlyCounts))
	for vk := range vendorOnlyCounts {
		vendorKeys = append(vendorKeys, vk)
	}
	sort.Strings(vendorKeys)
	for _, vk := range vendorKeys {
		summary.VendorExclusives = append(summary.VendorExclusives, FacetCount{
			Key:   vk,
			Label: VendorOnlyDisplayLabel(vk),
			Count: vendorOnlyCounts[vk],
		})
	}

	faultKeys := make([]string, 0, len(faultCounts))
	for k := range faultCounts {
		faultKeys = append(faultKeys, k)
	}
	sort.Strings(faultKeys)
	for _, fk := range faultKeys {
		summary.SSEFaultTypes = append(summary.SSEFaultTypes, FacetCount{
			Key:   fk,
			Label: ChineseSSEFaultLabel(fk),
			Count: faultCounts[fk],
		})
	}

	summary.StatusGroups = []FacetCount{
		{Key: "2xx", Label: "正常响应 (2xx)", Count: count2xx, Featured: true},
		{Key: "4xx", Label: "协议异常 (4xx)", Count: count4xx, Featured: true},
		{Key: "rst", Label: "连接断链 (RST)", Count: countRST, Featured: true},
	}
	if count5xx > 0 {
		summary.StatusGroups = append(summary.StatusGroups, FacetCount{
			Key:   "5xx",
			Label: "服务端错误 (5xx)",
			Count: count5xx,
		})
	}

	for _, k := range CanonicalThinkingIntents {
		if c := thinkIntentCounts[k]; c > 0 {
			summary.ThinkingIntents = append(summary.ThinkingIntents, FacetCount{
				Key:      k,
				Label:    ThinkingIntentLabel(k),
				Count:    c,
				Featured: true,
			})
		}
	}
	for _, k := range CanonicalThinkingMechanisms {
		if c := thinkMechCounts[k]; c > 0 {
			summary.ThinkingMechanisms = append(summary.ThinkingMechanisms, FacetCount{
				Key:      k,
				Label:    ThinkingMechanismLabel(k),
				Count:    c,
				Featured: true,
			})
		}
	}
	for _, k := range CanonicalThinkingLevels {
		if c := thinkLevelCounts[k]; c > 0 {
			summary.ThinkingLevels = append(summary.ThinkingLevels, FacetCount{
				Key:      k,
				Label:    ThinkingLevelLabel(k),
				Count:    c,
				Featured: true,
			})
		}
	}
	for _, k := range CanonicalThinkingEffects {
		if c := thinkEffectCounts[k]; c > 0 {
			summary.ThinkingEffects = append(summary.ThinkingEffects, FacetCount{
				Key:      k,
				Label:    ThinkingEffectLabel(k),
				Count:    c,
				Featured: true,
			})
		}
	}

	suiteMap := make(map[string]TestSuite, len(suites))
	for _, st := range suites {
		st.ScenarioCount = suiteCounts[st.ID]
		suiteMap[st.ID] = st
	}
	for sid, cnt := range suiteCounts {
		if sid == "" {
			continue
		}
		if _, exists := suiteMap[sid]; !exists {
			suiteMap[sid] = TestSuite{
				ID:            sid,
				Name:          sid,
				ScenarioCount: cnt,
			}
		}
	}
	suiteList := make([]TestSuite, 0, len(suiteMap))
	for _, st := range suiteMap {
		suiteList = append(suiteList, st)
	}
	sort.Slice(suiteList, func(i, j int) bool {
		if suiteList[i].Builtin != suiteList[j].Builtin {
			return suiteList[i].Builtin
		}
		return suiteList[i].ID < suiteList[j].ID
	})
	summary.Suites = suiteList

	return summary
}

func categoryOrderRank(cat string) int {
	for i, c := range CanonicalCategories {
		if strings.EqualFold(c, cat) {
			return i
		}
	}
	return len(CanonicalCategories)
}

func protocolOrderRank(proto string) int {
	for i, p := range CanonicalProtocols {
		if strings.EqualFold(p, proto) {
			return i
		}
	}
	return len(CanonicalProtocols)
}

func suiteOrderRank(suite string) int {
	switch strings.ToLower(strings.TrimSpace(suite)) {
	case "sglang-router":
		return 0
	case "sglang-worker":
		return 1
	case "volcengine-ark":
		return 2
	case "synthetic-sse-faults":
		return 3
	default:
		return 4
	}
}

func providerOrderRank(prov string) int {
	norm := NormalizeProvider(prov)
	for i, p := range FeaturedProviders {
		if strings.EqualFold(p, norm) {
			return i
		}
	}
	return len(FeaturedProviders)
}

// ComputeGlobalGroupSeq assigns a deterministic, catalog-wide sequence number (1..N) to every
// logical scenario group before any UI/API filters are applied, so group IDs (G001..G127) never
// reset or duplicate when switching categories, providers, protocols, or search filters.
func ComputeGlobalGroupSeq(all []*Scenario) map[string]int {
	type meta struct {
		key      string
		category string
		minSeq   int
	}
	byKey := make(map[string]*meta)
	for _, sc := range all {
		if sc == nil {
			continue
		}
		gk, _ := ResolveScenarioGroup(sc)
		if gk == "" {
			continue
		}
		m, ok := byKey[gk]
		if !ok {
			byKey[gk] = &meta{
				key:      gk,
				category: sc.Category,
				minSeq:   sc.SeqNo,
			}
			continue
		}
		if sc.SeqNo > 0 && (m.minSeq <= 0 || sc.SeqNo < m.minSeq) {
			m.minSeq = sc.SeqNo
		}
		if m.category == "" && sc.Category != "" {
			m.category = sc.Category
		}
	}
	ordered := make([]*meta, 0, len(byKey))
	for _, m := range byKey {
		ordered = append(ordered, m)
	}
	sort.Slice(ordered, func(i, j int) bool {
		ci, cj := categoryOrderRank(ordered[i].category), categoryOrderRank(ordered[j].category)
		if ci != cj {
			return ci < cj
		}
		if ordered[i].category == CatThinking && ordered[i].key != ordered[j].key {
			return ordered[i].key < ordered[j].key
		}
		if ordered[i].minSeq != ordered[j].minSeq {
			return ordered[i].minSeq < ordered[j].minSeq
		}
		return ordered[i].key < ordered[j].key
	})
	seqByKey := make(map[string]int, len(ordered))
	for idx, m := range ordered {
		seqByKey[m.key] = idx + 1
	}
	return seqByKey
}

// ParseGroupIDQuery parses an explicit group ID search token such as "G006", "g6", or "G-006"
// into its positive group sequence number (returns 0 if q is not a group ID query).
func ParseGroupIDQuery(q string) int {
	trimmed := strings.TrimSpace(strings.ToLower(q))
	if trimmed == "" {
		return 0
	}
	trimmed = strings.TrimPrefix(trimmed, "#")
	if !strings.HasPrefix(trimmed, "g") {
		return 0
	}
	rest := strings.TrimPrefix(trimmed[1:], "-")
	if rest == "" {
		return 0
	}
	for _, r := range rest {
		if r < '0' || r > '9' {
			return 0
		}
	}
	n, err := strconv.Atoi(rest)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

// FilterScenariosForGrouping applies filter to all scenarios, additionally matching scenarios whose
// global group ID matches an explicit group ID search token (e.g. ?q=G006).
func FilterScenariosForGrouping(all []*Scenario, filter ScenarioFilter, globalGroupSeq map[string]int) []*Scenario {
	targetGroupSeq := ParseGroupIDQuery(filter.Query)
	noQueryFilter := filter
	noQueryFilter.Query = ""

	matched := make([]*Scenario, 0, len(all))
	for _, sc := range all {
		if sc == nil {
			continue
		}
		if MatchesFilter(sc, filter) {
			matched = append(matched, sc)
			continue
		}
		if targetGroupSeq > 0 && len(globalGroupSeq) > 0 {
			gk, _ := ResolveScenarioGroup(sc)
			if globalGroupSeq[gk] == targetGroupSeq && MatchesFilter(sc, noQueryFilter) {
				matched = append(matched, sc)
			}
		}
	}
	return matched
}

// BuildScenarioGroupPage groups matched scenarios into deterministic Level-1 logical ScenarioGroups
// and paginates at the group level so a multi-protocol/multi-provider group is never split across pages.
func BuildScenarioGroupPage(matched []*Scenario, filter ScenarioFilter) ScenarioGroupPage {
	return BuildScenarioGroupPageWithSeq(matched, filter, nil)
}

// BuildScenarioGroupPageWithSeq builds a paginated ScenarioGroupPage while preserving catalog-wide
// stable GroupSeqNo and GroupID assignments from globalGroupSeq across arbitrary filters.
func BuildScenarioGroupPageWithSeq(matched []*Scenario, filter ScenarioFilter, globalGroupSeq map[string]int) ScenarioGroupPage {
	filter = NormalizeFilter(filter)

	type groupAcc struct {
		key      string
		title    string
		category string
		items    []*Scenario
		minSeq   int
	}
	byKey := make(map[string]*groupAcc)
	orderKeys := make([]string, 0)

	for _, sc := range matched {
		if sc == nil {
			continue
		}
		gk, gt := ResolveScenarioGroup(sc)
		acc, ok := byKey[gk]
		if !ok {
			acc = &groupAcc{
				key:      gk,
				title:    gt,
				category: sc.Category,
				minSeq:   sc.SeqNo,
			}
			byKey[gk] = acc
			orderKeys = append(orderKeys, gk)
		}
		acc.items = append(acc.items, sc)
		if sc.SeqNo > 0 && (acc.minSeq <= 0 || sc.SeqNo < acc.minSeq) {
			acc.minSeq = sc.SeqNo
		}
		if acc.category == "" && sc.Category != "" {
			acc.category = sc.Category
		}
	}

	allGroups := make([]ScenarioGroup, 0, len(orderKeys))
	for _, gk := range orderKeys {
		acc := byKey[gk]
		sort.Slice(acc.items, func(i, j int) bool {
			pi, pj := protocolOrderRank(acc.items[i].Protocol), protocolOrderRank(acc.items[j].Protocol)
			if pi != pj {
				return pi < pj
			}
			si, sj := suiteOrderRank(acc.items[i].Suite), suiteOrderRank(acc.items[j].Suite)
			if si != sj {
				return si < sj
			}
			if acc.items[i].Suite != acc.items[j].Suite {
				return acc.items[i].Suite < acc.items[j].Suite
			}
			if acc.items[i].SeqNo != acc.items[j].SeqNo {
				return acc.items[i].SeqNo < acc.items[j].SeqNo
			}
			return acc.items[i].ID < acc.items[j].ID
		})

		wireSeen := make(map[string]bool)
		provSeen := make(map[string]bool)
		suiteSeen := make(map[string]bool)
		protoSeen := make(map[string]bool)
		statusCounts := make(map[int]int)
		rstCount := 0

		var children []ScenarioSummary
		var hasSSEFault bool
		var hasBoundaryNote bool
		var boundaryNote string
		var anyNote string

		commonVendor := ""
		vendorUniform := true

		var negAction, negViolation string
		var negFields []string
		negFieldSeen := make(map[string]bool)
		negValues := make(map[string]bool)

		var grpThinkIntent, grpThinkMech, grpThinkLevel string
		thinkEffectCounts := make(map[string]int)

		for idx, sc := range acc.items {
			sum := sc.ToSummary(filter.IncludePayload)
			children = append(children, sum)

			if sum.WireFormat != "" {
				wireSeen[sum.WireFormat] = true
			}
			normProv := NormalizeProvider(sum.Provider)
			if normProv != "" {
				provSeen[normProv] = true
			}
			if sum.Suite != "" {
				suiteSeen[sum.Suite] = true
			}
			if sum.Protocol != "" {
				protoSeen[sum.Protocol] = true
			}
			if IsRSTScenario(sc) {
				rstCount++
			} else {
				statusCounts[sum.Status]++
			}
			if sum.HasSSEFault {
				hasSSEFault = true
			}
			if idx == 0 {
				commonVendor = strings.TrimSpace(sum.VendorOnly)
			} else if strings.TrimSpace(sum.VendorOnly) != commonVendor {
				vendorUniform = false
			}
			if sum.Note != "" {
				if anyNote == "" {
					anyNote = sum.Note
				}
				if sum.Status >= 400 && sum.NegativeSpec == nil {
					hasBoundaryNote = true
					if boundaryNote == "" {
						boundaryNote = sum.Note
					}
				}
			}
			if sum.NegativeSpec != nil {
				if negAction == "" {
					negAction = sum.NegativeSpec.Action
				}
				if negViolation == "" {
					negViolation = sum.NegativeSpec.Violation
				}
				if f := strings.TrimSpace(sum.NegativeSpec.Field); f != "" && !negFieldSeen[f] {
					negFieldSeen[f] = true
					negFields = append(negFields, f)
				}
				if v := strings.TrimSpace(sum.NegativeSpec.Value); v != "" {
					negValues[v] = true
				}
			}
			if sum.ThinkingSpec != nil {
				if grpThinkIntent == "" {
					grpThinkIntent = sum.ThinkingSpec.Intent
				}
				if grpThinkMech == "" {
					grpThinkMech = sum.ThinkingSpec.Mechanism
				}
				if grpThinkLevel == "" {
					grpThinkLevel = sum.ThinkingSpec.Level
				}
				if sum.ThinkingSpec.Effect != "" {
					thinkEffectCounts[sum.ThinkingSpec.Effect]++
				}
			}
		}

		wireFormats := make([]string, 0, len(wireSeen))
		for _, wf := range []string{"JSON", "SSE", "EMPTY"} {
			if wireSeen[wf] {
				wireFormats = append(wireFormats, wf)
				delete(wireSeen, wf)
			}
		}
		for wf := range wireSeen {
			wireFormats = append(wireFormats, wf)
		}

		providers := make([]string, 0, len(provSeen))
		for p := range provSeen {
			providers = append(providers, p)
		}
		sort.Slice(providers, func(i, j int) bool {
			ri, rj := providerOrderRank(providers[i]), providerOrderRank(providers[j])
			if ri != rj {
				return ri < rj
			}
			return providers[i] < providers[j]
		})

		suites := make([]string, 0, len(suiteSeen))
		for s := range suiteSeen {
			suites = append(suites, s)
		}
		sort.Slice(suites, func(i, j int) bool {
			ri, rj := suiteOrderRank(suites[i]), suiteOrderRank(suites[j])
			if ri != rj {
				return ri < rj
			}
			return suites[i] < suites[j]
		})

		protocols := make([]string, 0, len(protoSeen))
		for pr := range protoSeen {
			protocols = append(protocols, pr)
		}
		sort.Slice(protocols, func(i, j int) bool {
			ri, rj := protocolOrderRank(protocols[i]), protocolOrderRank(protocols[j])
			if ri != rj {
				return ri < rj
			}
			return protocols[i] < protocols[j]
		})

		statusKeys := make([]int, 0, len(statusCounts))
		for st := range statusCounts {
			statusKeys = append(statusKeys, st)
		}
		sort.Ints(statusKeys)
		statusBuckets := make([]ScenarioStatusBucket, 0, len(statusKeys)+1)
		for _, st := range statusKeys {
			statusBuckets = append(statusBuckets, ScenarioStatusBucket{
				Status: st,
				Count:  statusCounts[st],
			})
		}
		if rstCount > 0 {
			statusBuckets = append(statusBuckets, ScenarioStatusBucket{
				Status: 0,
				IsRST:  true,
				Count:  rstCount,
			})
		}

		var aggNeg *NegativeSpec
		if len(negFields) > 0 || negAction != "" {
			val := ""
			if len(negValues) == 1 {
				for v := range negValues {
					val = v
				}
			}
			aggNeg = &NegativeSpec{
				Action:    negAction,
				Field:     strings.Join(negFields, " / "),
				Value:     val,
				Violation: negViolation,
			}
		}

		var aggThink *ThinkingSpec
		var thinkEffects []ThinkingEffectBucket
		if grpThinkIntent != "" || grpThinkMech != "" || grpThinkLevel != "" {
			for _, eff := range CanonicalThinkingEffects {
				if cnt := thinkEffectCounts[eff]; cnt > 0 {
					thinkEffects = append(thinkEffects, ThinkingEffectBucket{
						Effect: eff,
						Label:  ThinkingEffectLabel(eff),
						Count:  cnt,
					})
				}
			}
			singleEffect := ""
			if len(thinkEffects) == 1 {
				singleEffect = thinkEffects[0].Effect
			}
			aggThink = &ThinkingSpec{
				Intent:    grpThinkIntent,
				Mechanism: grpThinkMech,
				Level:     grpThinkLevel,
				Effect:    singleEffect,
			}
		}

		groupVendor := ""
		if vendorUniform && commonVendor != "" {
			groupVendor = commonVendor
		}
		summaryNote := boundaryNote
		if summaryNote == "" {
			summaryNote = anyNote
		}

		groupSeq := 0
		if globalGroupSeq != nil {
			groupSeq = globalGroupSeq[acc.key]
		}
		allGroups = append(allGroups, ScenarioGroup{
			GroupSeqNo:      groupSeq,
			GroupID:         FormatGroupID(groupSeq),
			GroupKey:        acc.key,
			GroupTitle:      acc.title,
			Category:        acc.category,
			WireFormats:     wireFormats,
			Providers:       providers,
			Suites:          suites,
			Protocols:       protocols,
			VendorOnly:      groupVendor,
			CountTotal:      len(children),
			StatusBuckets:   statusBuckets,
			HasSSEFault:     hasSSEFault,
			NegativeSpec:    aggNeg,
			ThinkingSpec:    aggThink,
			ThinkingEffects: thinkEffects,
			HasBoundaryNote: hasBoundaryNote,
			SummaryNote:     summaryNote,
			MinSeqNo:        acc.minSeq,
			Children:        children,
		})
	}

	sort.Slice(allGroups, func(i, j int) bool {
		if allGroups[i].GroupSeqNo > 0 && allGroups[j].GroupSeqNo > 0 && allGroups[i].GroupSeqNo != allGroups[j].GroupSeqNo {
			return allGroups[i].GroupSeqNo < allGroups[j].GroupSeqNo
		}
		ci, cj := categoryOrderRank(allGroups[i].Category), categoryOrderRank(allGroups[j].Category)
		if ci != cj {
			return ci < cj
		}
		if allGroups[i].Category == CatThinking && allGroups[i].GroupKey != allGroups[j].GroupKey {
			return allGroups[i].GroupKey < allGroups[j].GroupKey
		}
		if allGroups[i].MinSeqNo != allGroups[j].MinSeqNo {
			return allGroups[i].MinSeqNo < allGroups[j].MinSeqNo
		}
		return allGroups[i].GroupKey < allGroups[j].GroupKey
	})
	for i := range allGroups {
		if allGroups[i].GroupSeqNo <= 0 {
			allGroups[i].GroupSeqNo = i + 1
			allGroups[i].GroupID = FormatGroupID(allGroups[i].GroupSeqNo)
		}
	}

	totalGroups := len(allGroups)
	totalPages := (totalGroups + filter.PageSize - 1) / filter.PageSize
	if totalPages == 0 {
		totalPages = 1
	}
	page := filter.Page
	if page > totalPages {
		page = totalPages
	}
	start := (page - 1) * filter.PageSize
	end := start + filter.PageSize
	if start > totalGroups {
		start = totalGroups
	}
	if end > totalGroups {
		end = totalGroups
	}

	return ScenarioGroupPage{
		Items:          allGroups[start:end],
		TotalGroups:    totalGroups,
		TotalScenarios: len(matched),
		Page:           page,
		PageSize:       filter.PageSize,
		TotalPages:     totalPages,
	}
}

func sanitizeSlug(s string) string {
	s = strings.TrimSpace(s)
	var b strings.Builder
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.':
			b.WriteRune(r)
		case r == '/' || r == ' ' || r == ':':
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-.")
	if out == "" {
		return "item"
	}
	return out
}
