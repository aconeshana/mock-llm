package studio

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gateway/mock-llm/internal/cassette"
	"gateway/mock-llm/internal/directive"
)

// MySQLSchemaSQL holds the embedded DDL for MySQL 8.0+ storage initialization.
//
//go:embed mysql_schema.sql
var MySQLSchemaSQL string

// MySQLRepository implements Repository backed by a standard database/sql *sql.DB MySQL connection.
// Keeping this on Go's standard library database/sql preserves mock-llm's zero-dependency build
// while enabling drop-in MySQL persistence when a MySQL driver (e.g. go-sql-driver/mysql) is registered.
type MySQLRepository struct {
	db      *sql.DB
	ownsDB  bool
	dialect string
}

// OpenMySQLRepository opens a database/sql connection using driverName (default "mysql") and dsn.
func OpenMySQLRepository(driverName, dsn string) (*MySQLRepository, error) {
	if strings.TrimSpace(dsn) == "" {
		return nil, fmt.Errorf("mysql storage requires non-empty DSN (set -mysql-dsn or MOCK_LLM_MYSQL_DSN)")
	}
	if strings.TrimSpace(driverName) == "" {
		driverName = "mysql"
	}
	db, err := sql.Open(driverName, dsn)
	if err != nil {
		return nil, fmt.Errorf("open mysql driver %q: %w", driverName, err)
	}
	return &MySQLRepository{
		db:      db,
		ownsDB:  true,
		dialect: driverName,
	}, nil
}

// NewMySQLRepositoryWithDB wraps an existing *sql.DB (useful for custom connection pools or sql mock tests).
func NewMySQLRepositoryWithDB(db *sql.DB) *MySQLRepository {
	return &MySQLRepository{
		db:      db,
		ownsDB:  false,
		dialect: "mysql",
	}
}

func (r *MySQLRepository) BackendName() string { return "mysql" }

func (r *MySQLRepository) Close() error {
	if r.ownsDB && r.db != nil {
		return r.db.Close()
	}
	return nil
}

func (r *MySQLRepository) Init(ctx context.Context) error {
	if r.db == nil {
		return errors.New("mysql repository has nil *sql.DB")
	}
	if err := r.db.PingContext(ctx); err != nil {
		return fmt.Errorf("mysql ping failed: %w", err)
	}
	for _, stmt := range splitSQLStatements(MySQLSchemaSQL) {
		if _, err := r.db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("init mysql schema: %w", err)
		}
	}
	return nil
}

func (r *MySQLRepository) CountScenarios(ctx context.Context) (int, error) {
	var total int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM studio_scenarios").Scan(&total); err != nil {
		return 0, err
	}
	return total, nil
}

func (r *MySQLRepository) ListFacets(ctx context.Context) (FacetSummary, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, seq_no, case_id, name, provider, provider_variant, protocol, category, vendor_only, suite,
		       has_sse_fault, sse_fault_type, has_tools, has_thinking, has_multimodal,
		       thinking_spec_json,
		       COALESCE(CAST(JSON_EXTRACT(response_json, '$.status') AS SIGNED), 0)
		FROM studio_scenarios`)
	if err != nil {
		return FacetSummary{}, err
	}
	defer rows.Close()

	var all []*Scenario
	for rows.Next() {
		var sc Scenario
		var thinkSpecJSON sql.NullString
		if err := rows.Scan(
			&sc.ID, &sc.SeqNo, &sc.CaseID, &sc.Name, &sc.Provider, &sc.ProviderVariant, &sc.Protocol, &sc.Category, &sc.VendorOnly, &sc.Suite,
			&sc.HasSSEFault, &sc.SSEFaultType, &sc.HasTools, &sc.HasThinking, &sc.HasMultimodal,
			&thinkSpecJSON,
			&sc.Response.Status,
		); err != nil {
			return FacetSummary{}, err
		}
		if thinkSpecJSON.Valid && strings.TrimSpace(thinkSpecJSON.String) != "" && thinkSpecJSON.String != "null" {
			var ts ThinkingSpec
			if json.Unmarshal([]byte(thinkSpecJSON.String), &ts) == nil && ts.Intent != "" {
				sc.ThinkingSpec = &ts
			}
		}
		all = append(all, &sc)
	}
	suites, err := r.readSuitesRaw(ctx)
	if err != nil {
		return FacetSummary{}, err
	}
	return BuildFacets(all, suites), nil
}

// BuildScenarioWhereClause constructs a parameterized MySQL WHERE clause from ScenarioFilter.
func BuildScenarioWhereClause(f ScenarioFilter) (string, []any) {
	var clauses []string
	var args []any

	if len(f.Providers) > 0 {
		var provConds []string
		for _, p := range f.Providers {
			p = NormalizeProvider(p)
			if p == "" || strings.EqualFold(p, "all") {
				provConds = nil
				break
			}
			provConds = append(provConds, "(provider = ? OR provider_variant = ?)")
			args = append(args, p, p)
		}
		if len(provConds) > 0 {
			clauses = append(clauses, "("+strings.Join(provConds, " OR ")+")")
		}
	}

	if len(f.Protocols) > 0 {
		var protos []string
		for _, pr := range f.Protocols {
			pr = strings.TrimSpace(pr)
			if pr == "" || strings.EqualFold(pr, "all") {
				protos = nil
				break
			}
			protos = append(protos, "?")
			args = append(args, NormalizeProtocol(directive.Protocol(pr), ""))
		}
		if len(protos) > 0 {
			clauses = append(clauses, "protocol IN ("+strings.Join(protos, ",")+")")
		}
	}

	if cat := strings.TrimSpace(f.Category); cat != "" && !strings.EqualFold(cat, "all") {
		clauses = append(clauses, "category = ?")
		args = append(args, cat)
	}
	if vo := strings.ToLower(strings.TrimSpace(f.VendorOnly)); vo != "" && vo != "all" {
		switch vo {
		case "common", "none", "standard":
			clauses = append(clauses, "vendor_only = ''")
		case "any", "exclusive":
			clauses = append(clauses, "vendor_only <> ''")
		default:
			clauses = append(clauses, "vendor_only = ?")
			args = append(args, vo)
		}
	}
	if sseCond := strings.TrimSpace(f.SSEFault); sseCond != "" && !strings.EqualFold(sseCond, "all") {
		switch strings.ToLower(sseCond) {
		case "any", "true", "yes":
			clauses = append(clauses, "has_sse_fault = 1")
		case "none", "false", "no":
			clauses = append(clauses, "has_sse_fault = 0")
		default:
			clauses = append(clauses, "has_sse_fault = 1 AND sse_fault_type = ?")
			args = append(args, sseCond)
		}
	}

	if f.HasTools != nil {
		clauses = append(clauses, "has_tools = ?")
		args = append(args, boolToTinyInt(*f.HasTools))
	}
	if f.HasThinking != nil {
		clauses = append(clauses, "has_thinking = ?")
		args = append(args, boolToTinyInt(*f.HasThinking))
	}
	if f.HasMultimodal != nil {
		clauses = append(clauses, "has_multimodal = ?")
		args = append(args, boolToTinyInt(*f.HasMultimodal))
	}
	if suite := strings.TrimSpace(f.Suite); suite != "" && !strings.EqualFold(suite, "all") {
		clauses = append(clauses, "suite = ?")
		args = append(args, suite)
	}
	if wf := strings.TrimSpace(f.WireFormat); wf != "" && !strings.EqualFold(wf, "all") {
		clauses = append(clauses, "wire_format = ?")
		args = append(args, wf)
	}
	if st := strings.TrimSpace(f.SourceType); st != "" && !strings.EqualFold(st, "all") {
		clauses = append(clauses, "source_type = ?")
		args = append(args, st)
	}
	if sg := strings.ToLower(strings.TrimSpace(f.StatusGroup)); sg != "" && sg != "all" {
		switch sg {
		case "2xx", "ok", "success":
			clauses = append(clauses, "(sse_fault_type <> 'sse_tcp_reset' AND CAST(JSON_EXTRACT(response_json, '$.status') AS SIGNED) BETWEEN 200 AND 299)")
		case "4xx", "negative":
			clauses = append(clauses, "(sse_fault_type <> 'sse_tcp_reset' AND CAST(JSON_EXTRACT(response_json, '$.status') AS SIGNED) BETWEEN 400 AND 499)")
		case "5xx":
			clauses = append(clauses, "(sse_fault_type <> 'sse_tcp_reset' AND CAST(JSON_EXTRACT(response_json, '$.status') AS SIGNED) BETWEEN 500 AND 599)")
		case "rst", "reset", "tcp_rst":
			clauses = append(clauses, "(COALESCE(CAST(JSON_EXTRACT(response_json, '$.status') AS SIGNED), 0) = 0 OR sse_fault_type = 'sse_tcp_reset')")
		case "error":
			clauses = append(clauses, "(sse_fault_type = 'sse_tcp_reset' OR COALESCE(CAST(JSON_EXTRACT(response_json, '$.status') AS SIGNED), 0) < 200 OR CAST(JSON_EXTRACT(response_json, '$.status') AS SIGNED) >= 300)")
		}
	}
	if ti := strings.ToLower(strings.TrimSpace(f.ThinkingIntent)); ti != "" && ti != "all" {
		clauses = append(clauses, "JSON_UNQUOTE(JSON_EXTRACT(thinking_spec_json, '$.intent')) = ?")
		args = append(args, ti)
	}
	if tm := strings.ToLower(strings.TrimSpace(f.ThinkingMechanism)); tm != "" && tm != "all" {
		clauses = append(clauses, "JSON_UNQUOTE(JSON_EXTRACT(thinking_spec_json, '$.mechanism')) = ?")
		args = append(args, tm)
	}
	if tl := strings.ToLower(strings.TrimSpace(f.ThinkingLevel)); tl != "" && tl != "all" {
		clauses = append(clauses, "JSON_UNQUOTE(JSON_EXTRACT(thinking_spec_json, '$.level')) = ?")
		args = append(args, tl)
	}
	if te := strings.ToLower(strings.TrimSpace(f.ThinkingEffect)); te != "" && te != "all" {
		clauses = append(clauses, "JSON_UNQUOTE(JSON_EXTRACT(thinking_spec_json, '$.effect')) = ?")
		args = append(args, te)
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + q + "%"
		clauses = append(clauses, "(id LIKE ? OR case_id LIKE ? OR name LIKE ? OR description LIKE ? OR note LIKE ? OR CAST(negative_spec_json AS CHAR) LIKE ? OR model LIKE ? OR provider LIKE ? OR suite LIKE ? OR sse_fault_type LIKE ?)")
		for i := 0; i < 10; i++ {
			args = append(args, like)
		}
	}

	if len(clauses) == 0 {
		return "", nil
	}
	return "WHERE " + strings.Join(clauses, " AND "), args
}

func (r *MySQLRepository) ListScenarios(ctx context.Context, filter ScenarioFilter) (ScenarioPage, error) {
	filter = NormalizeFilter(filter)
	whereSQL, args := BuildScenarioWhereClause(filter)

	var total int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM studio_scenarios "+whereSQL, args...).Scan(&total); err != nil {
		return ScenarioPage{}, err
	}
	totalPages := (total + filter.PageSize - 1) / filter.PageSize
	if totalPages == 0 {
		totalPages = 1
	}
	page := filter.Page
	if page > totalPages {
		page = totalPages
	}
	offset := (page - 1) * filter.PageSize

	query := `
		SELECT id, seq_no, case_id, name, description, note, negative_spec_json, thinking_spec_json, assertions_json, source_type, source_file, suite,
		       provider, provider_variant, protocol, category, vendor_only, wire_format, model,
		       has_sse_fault, sse_fault_type, has_tools, tool_names_json,
		       has_thinking, thinking_type, has_multimodal, tags_json,
		       request_json, response_json, turns_json, turn_count,
		       cassette_id, cassette_case_id, created_at, updated_at
		FROM studio_scenarios ` + whereSQL + ` ORDER BY seq_no ASC, id ASC LIMIT ? OFFSET ?`
	pageArgs := append(append([]any(nil), args...), filter.PageSize, offset)

	rows, err := r.db.QueryContext(ctx, query, pageArgs...)
	if err != nil {
		return ScenarioPage{}, err
	}
	defer rows.Close()

	items := make([]ScenarioSummary, 0, filter.PageSize)
	for rows.Next() {
		sc, err := scanScenarioRow(rows)
		if err != nil {
			return ScenarioPage{}, err
		}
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

func (r *MySQLRepository) ListScenarioGroups(ctx context.Context, filter ScenarioFilter) (ScenarioGroupPage, error) {
	// Compute catalog-wide stable group IDs (G001..GNNN) before filtering.
	seqRows, err := r.db.QueryContext(ctx, `SELECT seq_no, case_id, name, category, protocol FROM studio_scenarios ORDER BY seq_no ASC, id ASC`)
	if err != nil {
		return ScenarioGroupPage{}, err
	}
	var lightAll []*Scenario
	for seqRows.Next() {
		var seqNo int
		var caseID, name, category, protocol string
		if scanErr := seqRows.Scan(&seqNo, &caseID, &name, &category, &protocol); scanErr != nil {
			seqRows.Close()
			return ScenarioGroupPage{}, scanErr
		}
		lightAll = append(lightAll, &Scenario{
			SeqNo:    seqNo,
			CaseID:   caseID,
			Name:     name,
			Category: category,
			Protocol: protocol,
		})
	}
	seqRows.Close()
	globalSeq := ComputeGlobalGroupSeq(lightAll)

	sqlFilter := filter
	sqlFilter.GroupKey = ""
	if ParseGroupIDQuery(filter.Query) > 0 {
		sqlFilter.Query = ""
	}
	whereSQL, args := BuildScenarioWhereClause(sqlFilter)
	query := `
		SELECT id, seq_no, case_id, name, description, note, negative_spec_json, thinking_spec_json, assertions_json, source_type, source_file, suite,
		       provider, provider_variant, protocol, category, vendor_only, wire_format, model,
		       has_sse_fault, sse_fault_type, has_tools, tool_names_json,
		       has_thinking, thinking_type, has_multimodal, tags_json,
		       request_json, response_json, turns_json, turn_count,
		       cassette_id, cassette_case_id, created_at, updated_at
		FROM studio_scenarios ` + whereSQL + ` ORDER BY seq_no ASC, id ASC`
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return ScenarioGroupPage{}, err
	}
	defer rows.Close()

	var candidates []*Scenario
	for rows.Next() {
		sc, err := scanScenarioRow(rows)
		if err != nil {
			return ScenarioGroupPage{}, err
		}
		candidates = append(candidates, sc)
	}
	matched := FilterScenariosForGrouping(candidates, filter, globalSeq)
	return BuildScenarioGroupPageWithSeq(matched, filter, globalSeq), nil
}

func (r *MySQLRepository) GetScenario(ctx context.Context, id string) (*Scenario, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT id, seq_no, case_id, name, description, note, negative_spec_json, thinking_spec_json, assertions_json, source_type, source_file, suite,
		       provider, provider_variant, protocol, category, vendor_only, wire_format, model,
		       has_sse_fault, sse_fault_type, has_tools, tool_names_json,
		       has_thinking, thinking_type, has_multimodal, tags_json,
		       request_json, response_json, turns_json, turn_count,
		       cassette_id, cassette_case_id, created_at, updated_at
		FROM studio_scenarios WHERE id = ?`, id)
	sc, err := scanScenarioRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("scenario %q: %w", id, ErrNotFound)
	}
	return sc, err
}

func (r *MySQLRepository) ResolveScenariosForReplay(ctx context.Context, req ReplayRunRequest) ([]*Scenario, error) {
	var selected []*Scenario
	if len(req.ScenarioIDs) > 0 {
		for _, id := range req.ScenarioIDs {
			sc, err := r.GetScenario(ctx, id)
			if err == nil && sc != nil {
				selected = append(selected, sc)
			}
		}
	} else {
		f := ScenarioFilter{Page: 1, PageSize: 2000}
		if req.Filter != nil {
			f = *req.Filter
		}
		if strings.TrimSpace(req.Suite) != "" && !strings.EqualFold(req.Suite, "all") && !strings.EqualFold(req.Suite, "filtered") {
			f.Suite = req.Suite
		}
		if strings.TrimSpace(req.Protocol) != "" && !strings.EqualFold(req.Protocol, "all") {
			f.Protocols = []string{req.Protocol}
		}
		whereSQL, args := BuildScenarioWhereClause(f)
		q := `
			SELECT id, seq_no, case_id, name, description, note, negative_spec_json, thinking_spec_json, assertions_json, source_type, source_file, suite,
			       provider, provider_variant, protocol, category, vendor_only, wire_format, model,
			       has_sse_fault, sse_fault_type, has_tools, tool_names_json,
			       has_thinking, thinking_type, has_multimodal, tags_json,
			       request_json, response_json, turns_json, turn_count,
			       cassette_id, cassette_case_id, created_at, updated_at
			FROM studio_scenarios ` + whereSQL + ` ORDER BY seq_no ASC, id ASC`
		if req.Limit > 0 {
			q += " LIMIT ?"
			args = append(args, req.Limit)
		}
		rows, err := r.db.QueryContext(ctx, q, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			sc, err := scanScenarioRow(rows)
			if err != nil {
				return nil, err
			}
			if f.GroupKey != "" && !MatchesFilter(sc, f) {
				continue
			}
			selected = append(selected, sc)
		}
	}
	if req.Limit > 0 && len(selected) > req.Limit {
		selected = selected[:req.Limit]
	}
	return selected, nil
}

func (r *MySQLRepository) UpsertScenario(ctx context.Context, sc *Scenario) (*Scenario, error) {
	if sc == nil {
		return nil, errors.New("nil scenario")
	}
	now := time.Now().UTC().Format(time.RFC3339)
	cp := *sc
	if cp.Suite == "" {
		cp.Suite = "custom"
	}
	if strings.TrimSpace(cp.Provider) == "" {
		cp.Provider = "custom"
	} else {
		cp.Provider = NormalizeProvider(cp.Provider)
	}
	cp.Protocol = NormalizeProtocol(directive.Protocol(cp.Protocol), cp.Request.Path)
	if cp.ID == "" {
		cp.ID = fmt.Sprintf("%s--%s-%d", sanitizeSlug(cp.Suite), sanitizeSlug(cp.Name), time.Now().UnixMilli())
	}
	if cp.SeqNo <= 0 {
		var maxSeq sql.NullInt64
		_ = r.db.QueryRowContext(ctx, "SELECT MAX(seq_no) FROM studio_scenarios").Scan(&maxSeq)
		cp.SeqNo = int(maxSeq.Int64) + 1
	}
	if cp.CreatedAt == "" {
		cp.CreatedAt = now
	}
	cp.UpdatedAt = now
	if cp.TurnCount <= 0 {
		cp.TurnCount = max(1, len(cp.Turns))
	}

	if err := execUpsertScenario(ctx, r.db, &cp); err != nil {
		return nil, err
	}
	return &cp, nil
}

func (r *MySQLRepository) BulkUpsertScenarios(ctx context.Context, items []*Scenario) (int, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now().UTC().Format(time.RFC3339)
	var maxSeq sql.NullInt64
	_ = tx.QueryRowContext(ctx, "SELECT MAX(seq_no) FROM studio_scenarios").Scan(&maxSeq)
	nextSeq := int(maxSeq.Int64) + 1

	for _, sc := range items {
		if sc == nil {
			continue
		}
		cp := *sc
		if cp.Suite == "" {
			cp.Suite = "custom"
		}
		if strings.TrimSpace(cp.Provider) == "" {
			cp.Provider = "custom"
		} else {
			cp.Provider = NormalizeProvider(cp.Provider)
		}
		cp.Protocol = NormalizeProtocol(directive.Protocol(cp.Protocol), cp.Request.Path)
		if cp.SeqNo <= 0 {
			cp.SeqNo = nextSeq
			nextSeq++
		}
		if cp.CreatedAt == "" {
			cp.CreatedAt = now
		}
		cp.UpdatedAt = now
		if cp.TurnCount <= 0 {
			cp.TurnCount = max(1, len(cp.Turns))
		}
		if err := execUpsertScenario(ctx, tx, &cp); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(items), nil
}

func (r *MySQLRepository) DeleteScenario(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, "DELETE FROM studio_scenarios WHERE id = ?", id)
	if err != nil {
		return err
	}
	aff, _ := res.RowsAffected()
	if aff == 0 {
		return fmt.Errorf("scenario %q: %w", id, ErrNotFound)
	}
	return nil
}

func (r *MySQLRepository) ListSuites(ctx context.Context) ([]TestSuite, error) {
	facets, err := r.ListFacets(ctx)
	if err != nil {
		return nil, err
	}
	return facets.Suites, nil
}

func (r *MySQLRepository) UpsertSuite(ctx context.Context, suite TestSuite) (*TestSuite, error) {
	id := sanitizeSlug(suite.ID)
	if strings.TrimSpace(suite.ID) == "" {
		id = sanitizeSlug(suite.Name)
	}
	if id == "" {
		return nil, errors.New("suite id or name is required")
	}
	now := time.Now().UTC().Format(time.RFC3339)
	suite.ID = id
	if suite.Name == "" {
		suite.Name = id
	}
	suite.Provider = NormalizeProvider(suite.Provider)
	if suite.CreatedAt == "" {
		suite.CreatedAt = now
	}
	suite.UpdatedAt = now

	_, err := r.db.ExecContext(ctx, `
		INSERT INTO studio_suites (id, name, description, provider, builtin, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			name = VALUES(name),
			description = VALUES(description),
			provider = VALUES(provider),
			builtin = GREATEST(builtin, VALUES(builtin)),
			updated_at = VALUES(updated_at)`,
		suite.ID, suite.Name, suite.Description, suite.Provider, boolToTinyInt(suite.Builtin), suite.CreatedAt, suite.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &suite, nil
}

func (r *MySQLRepository) DeleteSuite(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, "DELETE FROM studio_suites WHERE id = ?", id)
	if err != nil {
		return err
	}
	aff, _ := res.RowsAffected()
	if aff == 0 {
		return fmt.Errorf("suite %q: %w", id, ErrNotFound)
	}
	return nil
}

func (r *MySQLRepository) SaveReplayRun(ctx context.Context, run *ReplayRun) error {
	if run == nil || strings.TrimSpace(run.ID) == "" {
		return errors.New("replay run id is required")
	}
	raw, err := json.Marshal(run)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `
		INSERT INTO studio_replay_runs
			(id, suite, target_base_url, model_override, protocol_filter, interval_ms, status, total, passed, failed, duration_ms, started_at, finished_at, payload_json)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			status = VALUES(status),
			total = VALUES(total),
			passed = VALUES(passed),
			failed = VALUES(failed),
			duration_ms = VALUES(duration_ms),
			finished_at = VALUES(finished_at),
			payload_json = VALUES(payload_json)`,
		run.ID, run.Suite, run.TargetBaseURL, run.ModelOverride, run.ProtocolFilter,
		run.IntervalMs, run.Status, run.Total, run.Passed, run.Failed,
		run.DurationMs, run.StartedAt, run.FinishedAt, string(raw))
	return err
}

func (r *MySQLRepository) GetReplayRun(ctx context.Context, id string) (*ReplayRun, error) {
	var raw string
	err := r.db.QueryRowContext(ctx, "SELECT payload_json FROM studio_replay_runs WHERE id = ?", id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("replay run %q: %w", id, ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	var run ReplayRun
	if err := json.Unmarshal([]byte(raw), &run); err != nil {
		return nil, err
	}
	return &run, nil
}

func (r *MySQLRepository) ListReplayRuns(ctx context.Context, limit int) ([]ReplayRun, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := r.db.QueryContext(ctx, "SELECT payload_json FROM studio_replay_runs ORDER BY started_at DESC LIMIT ?", limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ReplayRun
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var run ReplayRun
		if json.Unmarshal([]byte(raw), &run) == nil {
			out = append(out, run)
		}
	}
	return out, nil
}

func (r *MySQLRepository) ListEndpoints(ctx context.Context, kind string) ([]StudioEndpoint, error) {
	wantKind := NormalizeEndpointKind(kind)
	q := `SELECT id, name, kind, provider, base_url, api_key, default_model, path_mode, headers_json,
	             is_default, last_check_status, last_check_latency_ms, last_check_detail,
	             last_checked_at, created_at, updated_at
	      FROM studio_endpoints`
	var args []any
	if wantKind != "" {
		q += " WHERE kind = ?"
		args = append(args, wantKind)
	}
	q += " ORDER BY kind ASC, is_default DESC, created_at ASC, id ASC"
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []StudioEndpoint
	for rows.Next() {
		ep, err := scanEndpointRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *ep)
	}
	return out, nil
}

func (r *MySQLRepository) GetEndpoint(ctx context.Context, id string) (*StudioEndpoint, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT id, name, kind, provider, base_url, api_key, default_model, path_mode, headers_json,
		       is_default, last_check_status, last_check_latency_ms, last_check_detail,
		       last_checked_at, created_at, updated_at
		FROM studio_endpoints WHERE id = ?`, id)
	ep, err := scanEndpointRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("endpoint %q: %w", id, ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	return ep, nil
}

func (r *MySQLRepository) UpsertEndpoint(ctx context.Context, ep StudioEndpoint) (*StudioEndpoint, error) {
	kind := NormalizeEndpointKind(ep.Kind)
	if kind == "" {
		return nil, fmt.Errorf("invalid endpoint kind %q (want %q or %q)", ep.Kind, EndpointKindUpstream, EndpointKindTarget)
	}
	ep.Kind = kind
	ep.Provider = NormalizeProvider(ep.Provider)
	ep.Name = strings.TrimSpace(ep.Name)
	ep.BaseURL = strings.TrimRight(strings.TrimSpace(ep.BaseURL), "/")
	if ep.Name == "" {
		return nil, errors.New("endpoint name is required")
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
	}
	ep.ID = id
	now := time.Now().UTC().Format(time.RFC3339)
	if ep.CreatedAt == "" {
		ep.CreatedAt = now
	}
	ep.UpdatedAt = now
	hdrJSON, _ := json.Marshal(ep.Headers)

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if ep.IsDefault {
		if _, err := tx.ExecContext(ctx, "UPDATE studio_endpoints SET is_default = 0 WHERE kind = ? AND id <> ?", ep.Kind, ep.ID); err != nil {
			return nil, err
		}
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO studio_endpoints
			(id, name, kind, provider, base_url, api_key, default_model, path_mode, headers_json,
			 is_default, last_check_status, last_check_latency_ms, last_check_detail,
			 last_checked_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			name = VALUES(name),
			kind = VALUES(kind),
			provider = VALUES(provider),
			base_url = VALUES(base_url),
			api_key = VALUES(api_key),
			default_model = VALUES(default_model),
			path_mode = VALUES(path_mode),
			headers_json = VALUES(headers_json),
			is_default = VALUES(is_default),
			last_check_status = VALUES(last_check_status),
			last_check_latency_ms = VALUES(last_check_latency_ms),
			last_check_detail = VALUES(last_check_detail),
			last_checked_at = VALUES(last_checked_at),
			updated_at = VALUES(updated_at)`,
		ep.ID, ep.Name, ep.Kind, ep.Provider, ep.BaseURL, ep.APIKey, ep.DefaultModel, ep.PathMode, string(hdrJSON),
		boolToTinyInt(ep.IsDefault), ep.LastCheckStatus, ep.LastCheckLatency,
		ep.LastCheckDetail, ep.LastCheckedAt, ep.CreatedAt, ep.UpdatedAt)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	cp := cloneStudioEndpoint(ep)
	return &cp, nil
}

func (r *MySQLRepository) DeleteEndpoint(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, "DELETE FROM studio_endpoints WHERE id = ?", id)
	if err != nil {
		return err
	}
	aff, _ := res.RowsAffected()
	if aff == 0 {
		return fmt.Errorf("endpoint %q: %w", id, ErrNotFound)
	}
	return nil
}

func scanEndpointRow(scanner interface{ Scan(dest ...any) error }) (*StudioEndpoint, error) {
	var ep StudioEndpoint
	var hdrRaw sql.NullString
	var isDef int
	if err := scanner.Scan(
		&ep.ID, &ep.Name, &ep.Kind, &ep.Provider, &ep.BaseURL, &ep.APIKey, &ep.DefaultModel, &ep.PathMode, &hdrRaw,
		&isDef, &ep.LastCheckStatus, &ep.LastCheckLatency, &ep.LastCheckDetail,
		&ep.LastCheckedAt, &ep.CreatedAt, &ep.UpdatedAt,
	); err != nil {
		return nil, err
	}
	ep.IsDefault = isDef != 0
	if hdrRaw.Valid && strings.TrimSpace(hdrRaw.String) != "" && hdrRaw.String != "null" {
		_ = json.Unmarshal([]byte(hdrRaw.String), &ep.Headers)
	}
	return &ep, nil
}

func (r *MySQLRepository) readSuitesRaw(ctx context.Context) ([]TestSuite, error) {
	rows, err := r.db.QueryContext(ctx, "SELECT id, name, description, provider, builtin, created_at, updated_at FROM studio_suites")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var suites []TestSuite
	for rows.Next() {
		var st TestSuite
		if err := rows.Scan(&st.ID, &st.Name, &st.Description, &st.Provider, &st.Builtin, &st.CreatedAt, &st.UpdatedAt); err != nil {
			return nil, err
		}
		suites = append(suites, st)
	}
	return suites, nil
}

type sqlExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func execUpsertScenario(ctx context.Context, ex sqlExecer, sc *Scenario) error {
	toolJSON, _ := json.Marshal(sc.ToolNames)
	tagsJSON, _ := json.Marshal(sc.Tags)
	reqJSON, err := json.Marshal(sc.Request)
	if err != nil {
		return err
	}
	respJSON, err := json.Marshal(sc.Response)
	if err != nil {
		return err
	}
	var negSpecJSON []byte
	if sc.NegativeSpec != nil {
		negSpecJSON, _ = json.Marshal(sc.NegativeSpec)
	}
	var thinkSpecJSON []byte
	if sc.ThinkingSpec != nil {
		thinkSpecJSON, _ = json.Marshal(sc.ThinkingSpec)
	}
	var assertionsJSON []byte
	if len(sc.Assertions) > 0 {
		assertionsJSON, _ = json.Marshal(sc.Assertions)
	}
	var turnsJSON []byte
	if len(sc.Turns) > 0 {
		turnsJSON, _ = json.Marshal(sc.Turns)
	}

	_, err = ex.ExecContext(ctx, `
		INSERT INTO studio_scenarios (
			id, seq_no, case_id, name, description, note, negative_spec_json, thinking_spec_json, assertions_json, source_type, source_file, suite,
			provider, provider_variant, protocol, category, vendor_only, wire_format, model,
			has_sse_fault, sse_fault_type, has_tools, tool_names_json,
			has_thinking, thinking_type, has_multimodal, tags_json,
			request_json, response_json, turns_json, turn_count,
			cassette_id, cassette_case_id, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			case_id = VALUES(case_id),
			name = VALUES(name),
			description = VALUES(description),
			note = VALUES(note),
			negative_spec_json = VALUES(negative_spec_json),
			thinking_spec_json = VALUES(thinking_spec_json),
			assertions_json = VALUES(assertions_json),
			source_type = VALUES(source_type),
			source_file = VALUES(source_file),
			suite = VALUES(suite),
			provider = VALUES(provider),
			provider_variant = VALUES(provider_variant),
			protocol = VALUES(protocol),
			category = VALUES(category),
			vendor_only = VALUES(vendor_only),
			wire_format = VALUES(wire_format),
			model = VALUES(model),
			has_sse_fault = VALUES(has_sse_fault),
			sse_fault_type = VALUES(sse_fault_type),
			has_tools = VALUES(has_tools),
			tool_names_json = VALUES(tool_names_json),
			has_thinking = VALUES(has_thinking),
			thinking_type = VALUES(thinking_type),
			has_multimodal = VALUES(has_multimodal),
			tags_json = VALUES(tags_json),
			request_json = VALUES(request_json),
			response_json = VALUES(response_json),
			turns_json = VALUES(turns_json),
			turn_count = VALUES(turn_count),
			cassette_id = VALUES(cassette_id),
			cassette_case_id = VALUES(cassette_case_id),
			updated_at = VALUES(updated_at)`,
		sc.ID, sc.SeqNo, sc.CaseID, sc.Name, sc.Description, sc.Note, nullableString(string(negSpecJSON)), nullableString(string(thinkSpecJSON)), nullableString(string(assertionsJSON)), sc.SourceType, sc.SourceFile, sc.Suite,
		sc.Provider, sc.ProviderVariant, sc.Protocol, sc.Category, sc.VendorOnly, sc.WireFormat, sc.Model,
		boolToTinyInt(sc.HasSSEFault), sc.SSEFaultType, boolToTinyInt(sc.HasTools), string(toolJSON),
		boolToTinyInt(sc.HasThinking), sc.ThinkingType, boolToTinyInt(sc.HasMultimodal), string(tagsJSON),
		string(reqJSON), string(respJSON), nullableString(string(turnsJSON)), sc.TurnCount,
		sc.CassetteID, sc.CassetteCaseID, sc.CreatedAt, sc.UpdatedAt)
	return err
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanScenarioRow(s rowScanner) (*Scenario, error) {
	var sc Scenario
	var negSpecJSON, thinkSpecJSON, assertionsJSON, toolJSON, tagsJSON, turnsJSON sql.NullString
	var reqJSON, respJSON string
	err := s.Scan(
		&sc.ID, &sc.SeqNo, &sc.CaseID, &sc.Name, &sc.Description, &sc.Note, &negSpecJSON, &thinkSpecJSON, &assertionsJSON, &sc.SourceType, &sc.SourceFile, &sc.Suite,
		&sc.Provider, &sc.ProviderVariant, &sc.Protocol, &sc.Category, &sc.VendorOnly, &sc.WireFormat, &sc.Model,
		&sc.HasSSEFault, &sc.SSEFaultType, &sc.HasTools, &toolJSON,
		&sc.HasThinking, &sc.ThinkingType, &sc.HasMultimodal, &tagsJSON,
		&reqJSON, &respJSON, &turnsJSON, &sc.TurnCount,
		&sc.CassetteID, &sc.CassetteCaseID, &sc.CreatedAt, &sc.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	if negSpecJSON.Valid && strings.TrimSpace(negSpecJSON.String) != "" && negSpecJSON.String != "null" {
		var ns NegativeSpec
		if json.Unmarshal([]byte(negSpecJSON.String), &ns) == nil && ns.Field != "" {
			sc.NegativeSpec = &ns
		}
	}
	if thinkSpecJSON.Valid && strings.TrimSpace(thinkSpecJSON.String) != "" && thinkSpecJSON.String != "null" {
		var ts ThinkingSpec
		if json.Unmarshal([]byte(thinkSpecJSON.String), &ts) == nil && ts.Intent != "" {
			sc.ThinkingSpec = &ts
		}
	}
	if assertionsJSON.Valid && strings.TrimSpace(assertionsJSON.String) != "" && assertionsJSON.String != "null" {
		var asserts []ScenarioAssertion
		if json.Unmarshal([]byte(assertionsJSON.String), &asserts) == nil && len(asserts) > 0 {
			sc.Assertions = asserts
		}
	}
	if toolJSON.Valid && toolJSON.String != "" {
		_ = json.Unmarshal([]byte(toolJSON.String), &sc.ToolNames)
	}
	if tagsJSON.Valid && tagsJSON.String != "" {
		_ = json.Unmarshal([]byte(tagsJSON.String), &sc.Tags)
	}
	_ = json.Unmarshal([]byte(reqJSON), &sc.Request)
	_ = json.Unmarshal([]byte(respJSON), &sc.Response)
	if turnsJSON.Valid && turnsJSON.String != "" {
		var turns []cassette.Interaction
		if json.Unmarshal([]byte(turnsJSON.String), &turns) == nil {
			sc.Turns = turns
		}
	}
	sc.GroupKey, sc.GroupTitle = ResolveScenarioGroup(&sc)
	return &sc, nil
}

func splitSQLStatements(sqlText string) []string {
	parts := strings.Split(sqlText, ";")
	var out []string
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func boolToTinyInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func nullableString(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}
