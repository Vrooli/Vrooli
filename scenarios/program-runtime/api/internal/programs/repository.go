package programs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"program-runtime/internal/sessions"

	programsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/programs"
)

// SQLExecutor is shared with the sessions domain so repositories stay behind
// the same narrow, context-aware database seam.
type SQLExecutor = sessions.SQLExecutor

type Repository interface {
	InterruptUnfinished(context.Context, string) (int64, error)
	Create(context.Context, *programsv1.Program) (bool, error)
	Save(context.Context, *programsv1.Program) error
	Get(context.Context, string) (*programsv1.Program, error)
	List(context.Context, string, bool) ([]*programsv1.Program, error)
	ListFiltered(context.Context, ListFilter) ([]*programsv1.Program, error)
	MineFailures(context.Context, bool, time.Time) ([]*programsv1.FailureShape, error)
	MineRefusals(context.Context, bool) ([]*programsv1.RefusalShape, error)
	MineUnresolvedBindings(context.Context, bool) ([]*programsv1.UnresolvedBindingShape, error)
	GovernanceShare(context.Context, time.Time, bool) (int64, int64, []*programsv1.ObservedCommand, error)
	PortfolioStats(context.Context, PortfolioFilter) (*PortfolioAggregate, error)
	// UsageByName answers only "how many runs per named program since a
	// cutoff". It is the narrow read the library search corpus needs and must
	// stay answerable from idx_programs_name_created alone: the full portfolio
	// CTE reads every row (including source/stdout pages) and costs seconds on
	// a production-sized table, which is too slow for a per-search hook.
	UsageByName(context.Context, time.Time) (map[string]int64, error)
}

type ListFilter struct {
	SessionID       string
	ProgramName     string
	ProgramDigest   string
	IncludeOperator bool
	Provenance      []programsv1.Provenance
	Since           time.Time
	Until           time.Time
	Limit           int32
}

type PortfolioFilter struct {
	Since                 time.Time
	Until                 time.Time
	Scenario, ProgramName string
	Provenance            string
	IncludeAdHoc          bool
}

type PortfolioGroup struct {
	Row          *programsv1.ProgramPortfolioRow
	LatestDigest string
}

type PortfolioAggregate struct {
	Groups                             []PortfolioGroup
	ProgramsExecuted                   int64
	RowsWithoutIdentity                int64
	UnattributedAgentRuns              int64
	PortfolioRunCount                  int64
	EligibleRunDenominator             int64
	VerifiedAgentRuns                  int64
	AgentIdentityAbsentRuns            int64
	AgentIdentityPresentUnverifiedRuns int64
	AgentIdentityVerifiedRuns          int64
	AgentIdentityInconsistentRuns      int64
	EligibilityExclusions              map[string]int64
}

type sqliteRepository struct {
	db       SQLExecutor
	receipts receiptSealer
}

const interruptedDetail = "runtime restarted before execution recorded a terminal result; downstream effects may have occurred; inspect retained evidence and owner state before retrying"

// InterruptUnfinished is called once before this process accepts work. Execution
// belongs to one API process; kernels and goroutines cannot be resumed after it dies.
func (r *sqliteRepository) InterruptUnfinished(ctx context.Context, at string) (int64, error) {
	result, err := r.db.ExecContext(ctx, `UPDATE programs SET status='failed', completed_at=?, failure_shape='runtime_interrupted', failure_cause=?, failure_detail=?, failure_detail_receipt_format=0 WHERE status IN ('accepted', 'running')`,
		at, programsv1.FailureCause_FAILURE_CAUSE_RUNTIME_INTERRUPTED.String(), interruptedDetail)
	if err != nil {
		return 0, fmt.Errorf("reconcile interrupted programs: %w", err)
	}
	return result.RowsAffected()
}

func (r *memoryRepository) InterruptUnfinished(_ context.Context, at string) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var count int64
	for _, p := range r.programs {
		if p.Status != programsv1.ProgramStatus_PROGRAM_STATUS_ACCEPTED && p.Status != programsv1.ProgramStatus_PROGRAM_STATUS_RUNNING {
			continue
		}
		p.Status = programsv1.ProgramStatus_PROGRAM_STATUS_FAILED
		p.CompletedAt, p.FailureShape, p.FailureDetail = at, "runtime_interrupted", interruptedDetail
		p.FailureCause = programsv1.FailureCause_FAILURE_CAUSE_RUNTIME_INTERRUPTED
		count++
	}
	return count, nil
}

func NewRepository(db SQLExecutor) Repository {
	return &sqliteRepository{db: db, receipts: newReceiptSealer()}
}

func (r *sqliteRepository) Save(ctx context.Context, p *programsv1.Program) error {
	_, err := r.store(ctx, p, false)
	return err
}

// Create reserves execution identity without changing an existing receipt.
func (r *sqliteRepository) Create(ctx context.Context, p *programsv1.Program) (bool, error) {
	return createServiceAdmission(ctx, p, func(ctx context.Context) (bool, error) { return r.store(ctx, p, true) })
}

func (r *sqliteRepository) store(ctx context.Context, p *programsv1.Program, createOnly bool) (bool, error) {
	p = clone(p)
	p.LearningJson = persistedLearningJSON(p.GetLearningJson())
	safeDetail, err := r.receipts.seal(p.GetFailureDetail())
	if err != nil {
		return false, fmt.Errorf("seal runtime resume receipt: %w", err)
	}
	location := failureLocation(safeDetail)
	for _, field := range []*string{&p.Source, &p.Stdout, &p.FailureDetail} {
		sealed, err := r.receipts.encode(*field)
		if err != nil {
			return false, fmt.Errorf("seal runtime resume receipt: %w", err)
		}
		*field = sealed
	}
	conflict := ` ON CONFLICT(id) DO UPDATE SET status=excluded.status, completed_at=excluded.completed_at, stdout=excluded.stdout, context_bytes=excluded.context_bytes, agent_bytes=excluded.agent_bytes, output_limit_bytes=excluded.output_limit_bytes, failure_detail=excluded.failure_detail, failure_shape=excluded.failure_shape, failure_location=excluded.failure_location, wall_time_millis=excluded.wall_time_millis, cpu_time_millis=excluded.cpu_time_millis, library_version=excluded.library_version, failure_cause=excluded.failure_cause, program_name=excluded.program_name, program_digest=excluded.program_digest, caller_run_id=excluded.caller_run_id, caller_agent_profile=excluded.caller_agent_profile, caller_skill_id=excluded.caller_skill_id, caller_harness=excluded.caller_harness, learning_json=excluded.learning_json, usage_tokens=excluded.usage_tokens, usage_charge_micros=excluded.usage_charge_micros, usage_accounting_complete=excluded.usage_accounting_complete, usage_charge_measured=excluded.usage_charge_measured, usage_basis=excluded.usage_basis, caller_identity_verified=excluded.caller_identity_verified, stdout_receipt_format=excluded.stdout_receipt_format, failure_detail_receipt_format=excluded.failure_detail_receipt_format`
	if createOnly {
		conflict = ` ON CONFLICT(id) DO NOTHING`
	}
	result, err := r.db.ExecContext(ctx, `INSERT INTO programs
	 (id, session_id, source, provenance, status, created_at, completed_at, stdout, context_bytes, agent_bytes, output_limit_bytes, failure_detail, failure_shape, failure_location, wall_time_millis, cpu_time_millis, library_version, failure_cause, program_name, program_digest, caller_run_id, caller_agent_profile, caller_skill_id, caller_harness, learning_json, request_digest, service_owner_json, usage_tokens, usage_charge_micros, usage_accounting_complete, usage_charge_measured, usage_basis, caller_identity_verified, source_receipt_format, stdout_receipt_format, failure_detail_receipt_format)
	 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, 1, 1)`+conflict,
		p.GetId(), p.GetSessionId(), p.GetSource(), strconv.Itoa(int(p.GetProvenance())), statusName(p.GetStatus()), p.GetCreatedAt(), p.GetCompletedAt(), p.GetStdout(), p.GetContextBytes(), p.GetAgentBytes(), p.GetOutputLimitBytes(), p.GetFailureDetail(), p.GetFailureShape(), location, p.GetWallTimeMillis(), p.GetCpuTimeMillis(), p.GetLibraryVersion(), p.GetFailureCause().String(), p.GetProgramName(), p.GetProgramDigest(), p.GetCallerRunId(), p.GetCallerAgentProfile(), p.GetCallerSkillId(), p.GetCallerHarness(), p.GetLearningJson(), p.GetRequestDigest(), serviceOwnerJSON(ctx, createOnly), p.GetUsageTokens(), p.GetUsageChargeMicros(), boolToInt(p.GetUsageAccountingComplete()), boolToInt(p.GetUsageChargeMeasured()), p.GetUsageBasis(), boolToInt(p.GetCallerIdentityVerified()))
	if err != nil {
		return false, fmt.Errorf("save program %q: %w", p.GetId(), err)
	}
	rows, err := result.RowsAffected()
	return rows == 1, err
}

func (r *sqliteRepository) Get(ctx context.Context, id string) (*programsv1.Program, error) {
	if serviceAdmissionFrom(ctx) != nil {
		p, _, err := r.GetServiceAdmission(ctx, id)
		return p, err
	}
	return r.get(ctx, id)
}

func (r *sqliteRepository) get(ctx context.Context, id string) (*programsv1.Program, error) {
	p, err := r.scan(r.db.QueryRowContext(ctx, `SELECT id, session_id, source, provenance, status, created_at, completed_at, stdout, context_bytes, agent_bytes, output_limit_bytes, failure_detail, failure_shape, wall_time_millis, cpu_time_millis, library_version, failure_cause, program_name, program_digest, caller_run_id, caller_agent_profile, caller_skill_id, caller_harness, learning_json, request_digest, usage_tokens, usage_charge_micros, usage_accounting_complete, usage_charge_measured, usage_basis, caller_identity_verified, source_receipt_format, stdout_receipt_format, failure_detail_receipt_format FROM programs WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrProgramNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get program %q: %w", id, err)
	}
	return p, nil
}

func (r *sqliteRepository) List(ctx context.Context, sessionID string, includeOperator bool) ([]*programsv1.Program, error) {
	return r.ListFiltered(ctx, ListFilter{SessionID: sessionID, IncludeOperator: includeOperator})
}

func (r *sqliteRepository) ListFiltered(ctx context.Context, filter ListFilter) ([]*programsv1.Program, error) {
	query := `SELECT id, session_id, source, provenance, status, created_at, completed_at, stdout, context_bytes, agent_bytes, output_limit_bytes, failure_detail, failure_shape, wall_time_millis, cpu_time_millis, library_version, failure_cause, program_name, program_digest, caller_run_id, caller_agent_profile, caller_skill_id, caller_harness, learning_json, request_digest, usage_tokens, usage_charge_micros, usage_accounting_complete, usage_charge_measured, usage_basis, caller_identity_verified, source_receipt_format, stdout_receipt_format, failure_detail_receipt_format FROM programs WHERE 1=1`
	args := make([]any, 0, 8)
	if filter.SessionID != "" {
		query += ` AND session_id = ?`
		args = append(args, filter.SessionID)
	}
	if filter.ProgramName != "" {
		query += ` AND program_name = ?`
		args = append(args, filter.ProgramName)
	}
	if filter.ProgramDigest != "" {
		query += ` AND program_digest = ?`
		args = append(args, filter.ProgramDigest)
	}
	if len(filter.Provenance) > 0 {
		values := make([]string, 0, len(filter.Provenance))
		for _, value := range filter.Provenance {
			values = append(values, strconv.Itoa(int(value)))
		}
		query += ` AND provenance IN (` + strings.TrimRight(strings.Repeat("?,", len(values)), ",") + `)`
		for _, value := range values {
			args = append(args, value)
		}
	} else if !filter.IncludeOperator {
		query += ` AND provenance != ?`
		args = append(args, strconv.Itoa(int(programsv1.Provenance_PROVENANCE_OPERATOR)))
	}
	if !filter.Since.IsZero() {
		query += ` AND created_at >= ?`
		args = append(args, filter.Since.UTC().Format(time.RFC3339Nano))
	}
	if !filter.Until.IsZero() {
		query += ` AND created_at <= ?`
		args = append(args, filter.Until.UTC().Format(time.RFC3339Nano))
	}
	query += ` ORDER BY created_at, id`
	if filter.Limit <= 0 {
		filter.Limit = 200
	}
	query += ` LIMIT ?`
	args = append(args, filter.Limit)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list programs: %w", err)
	}
	defer rows.Close()
	var out []*programsv1.Program
	for rows.Next() {
		p, err := r.scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate programs: %w", err)
	}
	return out, nil
}

func (r *sqliteRepository) PortfolioStats(ctx context.Context, filter PortfolioFilter) (*PortfolioAggregate, error) {
	where := []string{"1=1"}
	args := make([]any, 0, 4)
	if !filter.Since.IsZero() {
		where = append(where, "created_at >= ?")
		args = append(args, filter.Since.UTC().Format(time.RFC3339Nano))
	}
	if !filter.Until.IsZero() {
		where = append(where, "created_at <= ?")
		args = append(args, filter.Until.UTC().Format(time.RFC3339Nano))
	}
	if filter.Provenance != "" {
		where = append(where, "provenance = ?")
		args = append(args, filter.Provenance)
	}
	if filter.Scenario != "" || filter.ProgramName != "" {
		where = append(where, "(? = '' OR CASE WHEN instr(program_name, '.') > 0 THEN substr(program_name, 1, instr(program_name, '.') - 1) ELSE program_name END = ?) AND (? = '' OR program_name = ?)")
		args = append(args, filter.Scenario, filter.Scenario, filter.ProgramName, filter.ProgramName)
	}
	whereSQL := strings.Join(where, " AND ")
	identityClause := "program_name != ''"
	if filter.IncludeAdHoc {
		identityClause = "1=1"
	}
	query := `WITH filtered AS (
		SELECT id, CASE WHEN program_name = '' THEN '<ad-hoc>' ELSE program_name END AS name,
			CASE WHEN instr(program_name, '.') > 0 THEN substr(program_name, 1, instr(program_name, '.') - 1) ELSE program_name END AS scenario,
			status, wall_time_millis, provenance, caller_run_id, caller_harness, created_at,
			failure_cause, program_digest
		FROM programs WHERE ` + whereSQL + ` AND ` + identityClause + `
	), ranked AS (
		SELECT *, ROW_NUMBER() OVER (PARTITION BY name ORDER BY wall_time_millis, id) AS ordinal,
			COUNT(*) OVER (PARTITION BY name) AS group_count
		FROM filtered
	), failure_counts AS (
		SELECT name, failure_cause, COUNT(*) AS count
		FROM filtered WHERE status = 'failed'
		GROUP BY name, failure_cause
	), top_failures AS (
		SELECT name, failure_cause, ROW_NUMBER() OVER (PARTITION BY name ORDER BY count DESC, failure_cause) AS ordinal
		FROM failure_counts
	)
	SELECT name, scenario, COUNT(*),
		SUM(CASE WHEN status = 'succeeded' THEN 1 ELSE 0 END),
		SUM(CASE WHEN status = 'failed' THEN 1 ELSE 0 END),
		MAX(CASE WHEN ordinal = CAST((group_count + 1) / 2 AS INTEGER) THEN wall_time_millis ELSE 0 END),
		MAX(CASE WHEN ordinal = CAST((group_count * 95 + 99) / 100 AS INTEGER) THEN wall_time_millis ELSE 0 END),
		SUM(CASE WHEN provenance = '1' THEN 1 ELSE 0 END),
		SUM(CASE WHEN provenance = '2' THEN 1 ELSE 0 END),
		SUM(CASE WHEN provenance = '3' THEN 1 ELSE 0 END),
		COUNT(DISTINCT NULLIF(caller_run_id, '')),
		COUNT(DISTINCT substr(created_at, 1, 10)), MIN(created_at), MAX(created_at),
		COALESCE((SELECT failure_cause FROM top_failures tf WHERE tf.name = ranked.name AND tf.ordinal = 1), ''),
		SUM(CASE WHEN caller_harness = 'program' THEN 1 ELSE 0 END),
		(SELECT program_digest FROM ranked latest WHERE latest.name = ranked.name ORDER BY latest.created_at DESC, latest.id DESC LIMIT 1)
	FROM ranked
	GROUP BY name, scenario
	ORDER BY COUNT(*) DESC, name`
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("portfolio stats: %w", err)
	}
	defer rows.Close()
	aggregate := &PortfolioAggregate{}
	for rows.Next() {
		row := &programsv1.ProgramPortfolioRow{}
		var latestDigest string
		if err := rows.Scan(&row.Name, &row.Scenario, &row.Runs, &row.Succeeded, &row.Failed, &row.P50Millis, &row.P95Millis, &row.AgentRuns, &row.OperatorRuns, &row.TestRuns, &row.DistinctCallers, &row.DistinctDays, &row.FirstSeen, &row.LastSeen, &row.TopFailureCause, &row.CalledByPrograms, &latestDigest); err != nil {
			return nil, fmt.Errorf("scan portfolio stats: %w", err)
		}
		if row.Runs > 0 {
			row.SuccessRate = float64(row.Succeeded) / float64(row.Runs)
		}
		aggregate.Groups = append(aggregate.Groups, PortfolioGroup{Row: row, LatestDigest: latestDigest})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate portfolio stats: %w", err)
	}
	countQuery := `SELECT COUNT(*), SUM(CASE WHEN program_name = '' THEN 1 ELSE 0 END), SUM(CASE WHEN provenance = '1' AND caller_run_id = '' THEN 1 ELSE 0 END) FROM programs WHERE ` + whereSQL
	var missing, unattributed sql.NullInt64
	if err := r.db.QueryRowContext(ctx, countQuery, args...).Scan(&aggregate.ProgramsExecuted, &missing, &unattributed); err != nil {
		return nil, fmt.Errorf("count portfolio stats: %w", err)
	}
	aggregate.RowsWithoutIdentity = missing.Int64
	aggregate.UnattributedAgentRuns = unattributed.Int64
	eligibilityWhere := []string{"1=1"}
	eligibilityArgs := make([]any, 0, 3)
	if !filter.Since.IsZero() {
		eligibilityWhere = append(eligibilityWhere, "created_at >= ?")
		eligibilityArgs = append(eligibilityArgs, filter.Since.UTC().Format(time.RFC3339Nano))
	}
	if !filter.Until.IsZero() {
		eligibilityWhere = append(eligibilityWhere, "created_at <= ?")
		eligibilityArgs = append(eligibilityArgs, filter.Until.UTC().Format(time.RFC3339Nano))
	}
	if filter.Scenario != "" || filter.ProgramName != "" {
		eligibilityWhere = append(eligibilityWhere, "(? = '' OR CASE WHEN instr(program_name, '.') > 0 THEN substr(program_name, 1, instr(program_name, '.') - 1) ELSE program_name END = ?) AND (? = '' OR program_name = ?)")
		eligibilityArgs = append(eligibilityArgs, filter.Scenario, filter.Scenario, filter.ProgramName, filter.ProgramName)
	}
	eligibilityQuery := `SELECT COUNT(*),
		SUM(CASE WHEN program_name != '' AND provenance IN ('1', '2') THEN 1 ELSE 0 END),
		SUM(CASE WHEN program_name != '' AND provenance = '1' AND caller_identity_verified = 1 AND caller_run_id != '' THEN 1 ELSE 0 END),
		SUM(CASE WHEN program_name != '' AND provenance = '1' AND caller_identity_verified = 0 AND caller_run_id = '' AND caller_agent_profile = '' AND caller_skill_id = '' AND caller_harness = '' THEN 1 ELSE 0 END),
		SUM(CASE WHEN program_name != '' AND provenance = '1' AND caller_identity_verified = 0 AND (caller_run_id != '' OR caller_agent_profile != '' OR caller_skill_id != '' OR caller_harness != '') THEN 1 ELSE 0 END),
		SUM(CASE WHEN program_name != '' AND provenance = '1' AND caller_identity_verified = 1 AND caller_run_id != '' THEN 1 ELSE 0 END),
		SUM(CASE WHEN program_name != '' AND provenance = '1' AND caller_identity_verified = 1 AND caller_run_id = '' THEN 1 ELSE 0 END),
		SUM(CASE WHEN program_name = '' THEN 1 ELSE 0 END),
		SUM(CASE WHEN program_name != '' AND provenance = '3' THEN 1 ELSE 0 END),
		SUM(CASE WHEN program_name != '' AND provenance = '4' THEN 1 ELSE 0 END),
		SUM(CASE WHEN program_name != '' AND provenance NOT IN ('1', '2', '3', '4') THEN 1 ELSE 0 END)
		FROM programs WHERE ` + strings.Join(eligibilityWhere, " AND ")
	var absent, presentUnverified, verified, inconsistent, adHoc, test, replay, other sql.NullInt64
	if err := r.db.QueryRowContext(ctx, eligibilityQuery, eligibilityArgs...).Scan(
		&aggregate.PortfolioRunCount, &aggregate.EligibleRunDenominator, &aggregate.VerifiedAgentRuns,
		&absent, &presentUnverified, &verified, &inconsistent, &adHoc, &test, &replay, &other,
	); err != nil {
		return nil, fmt.Errorf("count portfolio eligibility: %w", err)
	}
	aggregate.AgentIdentityAbsentRuns = absent.Int64
	aggregate.AgentIdentityPresentUnverifiedRuns = presentUnverified.Int64
	aggregate.AgentIdentityVerifiedRuns = verified.Int64
	aggregate.AgentIdentityInconsistentRuns = inconsistent.Int64
	aggregate.EligibilityExclusions = map[string]int64{
		"ad_hoc": adHoc.Int64, "test": test.Int64, "replay": replay.Int64, "unknown_provenance": other.Int64,
	}
	return aggregate, nil
}

func (r *sqliteRepository) UsageByName(ctx context.Context, since time.Time) (map[string]int64, error) {
	// Both predicates and the grouping key are index columns, so SQLite answers
	// this with a covering scan of idx_programs_name_created and never touches
	// the table pages that hold source and stdout (verified by
	// TestSQLiteRepositoryUsageByNameUsesCoveringIndex).
	query := `SELECT program_name, COUNT(*) FROM programs WHERE program_name != ''`
	args := make([]any, 0, 1)
	if !since.IsZero() {
		query += ` AND created_at >= ?`
		args = append(args, since.UTC().Format(time.RFC3339Nano))
	}
	query += ` GROUP BY program_name`
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("usage by name: %w", err)
	}
	defer rows.Close()
	usage := map[string]int64{}
	for rows.Next() {
		var name string
		var runs int64
		if err := rows.Scan(&name, &runs); err != nil {
			return nil, fmt.Errorf("scan usage by name: %w", err)
		}
		usage[name] = runs
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate usage by name: %w", err)
	}
	return usage, nil
}

func (r *sqliteRepository) MineFailures(ctx context.Context, includeOperator bool, since time.Time) ([]*programsv1.FailureShape, error) {
	query := `SELECT failure_shape, COUNT(*), MIN(created_at), MAX(created_at), (SELECT p2.id FROM programs p2 WHERE p2.failure_shape = p.failure_shape AND p2.status = 'failed' ORDER BY p2.created_at DESC, p2.id DESC LIMIT 1) FROM programs p WHERE p.status = 'failed' AND p.failure_shape != ''`
	args := make([]any, 0, 2)
	if !includeOperator {
		query += ` AND provenance != ?`
		args = append(args, strconv.Itoa(int(programsv1.Provenance_PROVENANCE_OPERATOR)))
	}
	if !since.IsZero() {
		query += ` AND created_at >= ?`
		args = append(args, since.UTC().Format(time.RFC3339Nano))
	}
	query += ` GROUP BY failure_shape ORDER BY failure_shape`
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("mine program failures: %w", err)
	}
	defer rows.Close()
	var out []*programsv1.FailureShape
	for rows.Next() {
		var shape, firstSeen, lastSeen, sampleID string
		var count int64
		if err := rows.Scan(&shape, &count, &firstSeen, &lastSeen, &sampleID); err != nil {
			return nil, fmt.Errorf("scan failure shape: %w", err)
		}
		out = append(out, &programsv1.FailureShape{Shape: shape, Count: count, FirstSeen: firstSeen, LastSeen: lastSeen, SampleProgramId: sampleID})
	}
	return out, rows.Err()
}

func (r *sqliteRepository) MineRefusals(ctx context.Context, includeOperator bool) ([]*programsv1.RefusalShape, error) {
	query := `SELECT binding_id, reason, COUNT(*), MAX(occurred_at) FROM refusals`
	args := make([]any, 0, 1)
	if !includeOperator {
		query += ` WHERE provenance != ?`
		args = append(args, programsv1.Provenance_PROVENANCE_OPERATOR.String())
	}
	query += ` GROUP BY binding_id, reason ORDER BY COUNT(*) DESC, binding_id, reason`
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("mine binding refusals: %w", err)
	}
	defer rows.Close()
	var out []*programsv1.RefusalShape
	for rows.Next() {
		shape := &programsv1.RefusalShape{}
		if err := rows.Scan(&shape.BindingId, &shape.Reason, &shape.Count, &shape.LastSeen); err != nil {
			return nil, fmt.Errorf("scan refusal shape: %w", err)
		}
		out = append(out, shape)
	}
	return out, rows.Err()
}

func (r *sqliteRepository) MineUnresolvedBindings(ctx context.Context, includeOperator bool) ([]*programsv1.UnresolvedBindingShape, error) {
	query := `SELECT attempted_name, COUNT(*), MAX(occurred_at) FROM unresolved_binding_attempts`
	args := make([]any, 0, 1)
	if !includeOperator {
		query += ` WHERE provenance != ?`
		args = append(args, programsv1.Provenance_PROVENANCE_OPERATOR.String())
	}
	query += ` GROUP BY attempted_name ORDER BY COUNT(*) DESC, attempted_name`
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("mine unresolved binding attempts: %w", err)
	}
	defer rows.Close()
	var out []*programsv1.UnresolvedBindingShape
	for rows.Next() {
		shape := &programsv1.UnresolvedBindingShape{}
		if err := rows.Scan(&shape.AttemptedName, &shape.Count, &shape.LastSeen); err != nil {
			return nil, fmt.Errorf("scan unresolved binding shape: %w", err)
		}
		out = append(out, shape)
	}
	return out, rows.Err()
}

func (r *sqliteRepository) GovernanceShare(ctx context.Context, since time.Time, includeOperator bool) (int64, int64, []*programsv1.ObservedCommand, error) {
	start := since.UTC().Format(time.RFC3339Nano)
	governedQuery := `SELECT COUNT(*) FROM binding_invocations WHERE occurred_at >= ?`
	observedQuery := `SELECT COUNT(*) FROM unresolved_binding_attempts WHERE occurred_at >= ?`
	args := []any{start}
	if !includeOperator {
		governedQuery += ` AND provenance != ?`
		observedQuery += ` AND provenance != ?`
		args = append(args, programsv1.Provenance_PROVENANCE_OPERATOR.String())
	}
	var governed, observed int64
	if err := r.db.QueryRowContext(ctx, governedQuery, args...).Scan(&governed); err != nil {
		return 0, 0, nil, err
	}
	if err := r.db.QueryRowContext(ctx, observedQuery, args...).Scan(&observed); err != nil {
		return 0, 0, nil, err
	}
	query := `SELECT attempted_name, COUNT(*), MAX(occurred_at) FROM unresolved_binding_attempts WHERE occurred_at >= ?`
	if !includeOperator {
		query += ` AND provenance != ?`
	}
	query += ` GROUP BY attempted_name ORDER BY COUNT(*) DESC, attempted_name`
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return 0, 0, nil, err
	}
	defer rows.Close()
	var commands []*programsv1.ObservedCommand
	for rows.Next() {
		command := &programsv1.ObservedCommand{}
		if err := rows.Scan(&command.AttemptedName, &command.Count, &command.LastSeen); err != nil {
			return 0, 0, nil, err
		}
		commands = append(commands, command)
	}
	return governed, observed, commands, rows.Err()
}

type rowScanner interface{ Scan(...any) error }

func (r *sqliteRepository) scan(row rowScanner) (*programsv1.Program, error) {
	var p programsv1.Program
	var provenance string
	var status, completedAt string
	var failureCause string
	var accountingComplete, chargeMeasured, callerIdentityVerified int
	var sourceFormat, stdoutFormat, detailFormat int
	if err := row.Scan(&p.Id, &p.SessionId, &p.Source, &provenance, &status, &p.CreatedAt, &completedAt, &p.Stdout, &p.ContextBytes, &p.AgentBytes, &p.OutputLimitBytes, &p.FailureDetail, &p.FailureShape, &p.WallTimeMillis, &p.CpuTimeMillis, &p.LibraryVersion, &failureCause, &p.ProgramName, &p.ProgramDigest, &p.CallerRunId, &p.CallerAgentProfile, &p.CallerSkillId, &p.CallerHarness, &p.LearningJson, &p.RequestDigest, &p.UsageTokens, &p.UsageChargeMicros, &accountingComplete, &chargeMeasured, &p.UsageBasis, &callerIdentityVerified, &sourceFormat, &stdoutFormat, &detailFormat); err != nil {
		return nil, err
	}
	p.UsageAccountingComplete = accountingComplete != 0
	p.UsageChargeMeasured = chargeMeasured != 0
	p.CallerIdentityVerified = callerIdentityVerified != 0
	p.Status = parseStatus(status)
	p.CompletedAt = completedAt
	p.FailureCause = parseFailureCause(failureCause)
	value, err := strconv.Atoi(provenance)
	if err != nil {
		return nil, fmt.Errorf("parse program provenance: %w", err)
	}
	p.Provenance = programsv1.Provenance(value)
	for _, field := range []struct {
		value  *string
		format int
	}{{&p.Source, sourceFormat}, {&p.Stdout, stdoutFormat}, {&p.FailureDetail, detailFormat}} {
		value, err := r.receipts.decode(*field.value, field.format)
		if err != nil {
			return nil, fmt.Errorf("decode program receipt: %w", err)
		}
		*field.value = value
	}
	return &p, nil
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

// persistedLearningJSON strips the resume_token from a learning receipt before
// it reaches the corpus. The token is bearer authority for the task store,
// which retains only its hash; the live Submit/Wait response may still carry
// it, but no historical row may. The document is re-emitted compact so a
// round trip is byte-stable.
func persistedLearningJSON(receipt string) string {
	if strings.TrimSpace(receipt) == "" {
		return ""
	}
	var document map[string]any
	if err := json.Unmarshal([]byte(receipt), &document); err != nil {
		// Not an object: keep nothing rather than persist an unparsed blob that
		// could carry a token the sealer does not know how to find.
		return ""
	}
	delete(document, "resume_token")
	encoded, err := json.Marshal(document)
	if err != nil {
		return ""
	}
	return string(encoded)
}

func statusName(status programsv1.ProgramStatus) string {
	switch status {
	case programsv1.ProgramStatus_PROGRAM_STATUS_ACCEPTED:
		return "accepted"
	case programsv1.ProgramStatus_PROGRAM_STATUS_RUNNING:
		return "running"
	case programsv1.ProgramStatus_PROGRAM_STATUS_SUCCEEDED:
		return "succeeded"
	case programsv1.ProgramStatus_PROGRAM_STATUS_FAILED:
		return "failed"
	case programsv1.ProgramStatus_PROGRAM_STATUS_CANCELLED:
		return "cancelled"
	default:
		return "unspecified"
	}
}

func parseStatus(value string) programsv1.ProgramStatus {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "accepted":
		return programsv1.ProgramStatus_PROGRAM_STATUS_ACCEPTED
	case "running":
		return programsv1.ProgramStatus_PROGRAM_STATUS_RUNNING
	case "succeeded":
		return programsv1.ProgramStatus_PROGRAM_STATUS_SUCCEEDED
	case "failed":
		return programsv1.ProgramStatus_PROGRAM_STATUS_FAILED
	case "cancelled", "canceled":
		return programsv1.ProgramStatus_PROGRAM_STATUS_CANCELLED
	default:
		return programsv1.ProgramStatus_PROGRAM_STATUS_UNSPECIFIED
	}
}

func parseFailureCause(value string) programsv1.FailureCause {
	if number, ok := programsv1.FailureCause_value[strings.ToUpper(strings.TrimSpace(value))]; ok {
		return programsv1.FailureCause(number)
	}
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "failure_cause_unresolved_name", "unresolved_name":
		return programsv1.FailureCause_FAILURE_CAUSE_UNRESOLVED_NAME
	case "failure_cause_unknown_field", "unknown_field":
		return programsv1.FailureCause_FAILURE_CAUSE_UNKNOWN_FIELD
	case "failure_cause_ambiguous_response", "ambiguous_response":
		return programsv1.FailureCause_FAILURE_CAUSE_AMBIGUOUS_RESPONSE
	case "failure_cause_unreachable_scenario", "unreachable_scenario":
		return programsv1.FailureCause_FAILURE_CAUSE_UNREACHABLE_SCENARIO
	case "failure_cause_refused_no_grant", "refused_no_grant":
		return programsv1.FailureCause_FAILURE_CAUSE_REFUSED_NO_GRANT
	case "failure_cause_refused_not_run_eligible", "refused_not_run_eligible":
		return programsv1.FailureCause_FAILURE_CAUSE_REFUSED_NOT_RUN_ELIGIBLE
	case "failure_cause_inference_spend_exceeded", "inference_spend_exceeded":
		return programsv1.FailureCause_FAILURE_CAUSE_INFERENCE_SPEND_EXCEEDED
	case "failure_cause_delegated_run_spend_exceeded", "delegated_run_spend_exceeded":
		return programsv1.FailureCause_FAILURE_CAUSE_DELEGATED_RUN_SPEND_EXCEEDED
	case "failure_cause_deadline_exceeded", "deadline_exceeded":
		return programsv1.FailureCause_FAILURE_CAUSE_DEADLINE_EXCEEDED
	case "failure_cause_kernel_syntax", "kernel_syntax":
		return programsv1.FailureCause_FAILURE_CAUSE_KERNEL_SYNTAX
	case "failure_cause_kernel_runtime", "kernel_runtime":
		return programsv1.FailureCause_FAILURE_CAUSE_KERNEL_RUNTIME
	case "failure_cause_bridge_transport", "bridge_transport":
		return programsv1.FailureCause_FAILURE_CAUSE_BRIDGE_TRANSPORT
	case "failure_cause_effect_uncertain", "effect_uncertain":
		return programsv1.FailureCause_FAILURE_CAUSE_EFFECT_UNCERTAIN
	case "failure_cause_authority_unavailable", "authority_unavailable":
		return programsv1.FailureCause_FAILURE_CAUSE_AUTHORITY_UNAVAILABLE
	case "failure_cause_output_schema_mismatch", "output_schema_mismatch":
		return programsv1.FailureCause_FAILURE_CAUSE_OUTPUT_SCHEMA_MISMATCH
	case "failure_cause_output_truncated", "output_truncated":
		return programsv1.FailureCause_FAILURE_CAUSE_OUTPUT_TRUNCATED
	case "failure_cause_unclassified", "unclassified":
		return programsv1.FailureCause_FAILURE_CAUSE_UNCLASSIFIED
	case "failure_cause_protected_name_misuse", "protected_name_misuse":
		return programsv1.FailureCause_FAILURE_CAUSE_PROTECTED_NAME_MISUSE
	default:
		return programsv1.FailureCause_FAILURE_CAUSE_UNSPECIFIED
	}
}

type memoryRepository struct {
	mu       sync.RWMutex
	programs map[string]*programsv1.Program
}

func newMemoryRepository() *memoryRepository {
	return &memoryRepository{programs: make(map[string]*programsv1.Program)}
}

func (r *memoryRepository) Create(ctx context.Context, p *programsv1.Program) (bool, error) {
	if serviceAdmissionFrom(ctx) != nil {
		return false, ErrCallerIdentityMismatch
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.programs[p.GetId()]; exists {
		return false, nil
	}
	stored := clone(p)
	stored.LearningJson = persistedLearningJSON(stored.GetLearningJson())
	r.programs[p.GetId()] = stored
	return true, nil
}

func (r *memoryRepository) Save(_ context.Context, p *programsv1.Program) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	stored := clone(p)
	stored.LearningJson = persistedLearningJSON(stored.GetLearningJson())
	r.programs[p.GetId()] = stored
	return nil
}

func (r *memoryRepository) Get(ctx context.Context, id string) (*programsv1.Program, error) {
	if serviceAdmissionFrom(ctx) != nil {
		return nil, ErrCallerIdentityMismatch
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.programs[id]
	if !ok {
		return nil, ErrProgramNotFound
	}
	return clone(p), nil
}

func (r *memoryRepository) List(_ context.Context, sessionID string, includeOperator bool) ([]*programsv1.Program, error) {
	return r.ListFiltered(context.Background(), ListFilter{SessionID: sessionID, IncludeOperator: includeOperator})
}

func (r *memoryRepository) ListFiltered(_ context.Context, filter ListFilter) ([]*programsv1.Program, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []*programsv1.Program
	for _, p := range r.programs {
		if filter.SessionID != "" && p.GetSessionId() != filter.SessionID {
			continue
		}
		if len(filter.Provenance) > 0 && !slices.Contains(filter.Provenance, p.GetProvenance()) {
			continue
		}
		if len(filter.Provenance) == 0 && !filter.IncludeOperator && p.GetProvenance() == programsv1.Provenance_PROVENANCE_OPERATOR {
			continue
		}
		created, err := time.Parse(time.RFC3339Nano, p.GetCreatedAt())
		if !filter.Since.IsZero() && (err != nil || created.Before(filter.Since)) {
			continue
		}
		if !filter.Until.IsZero() && (err != nil || created.After(filter.Until)) {
			continue
		}
		out = append(out, clone(p))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].GetCreatedAt() < out[j].GetCreatedAt() })
	if filter.Limit <= 0 {
		filter.Limit = 200
	}
	if int32(len(out)) > filter.Limit {
		out = out[:filter.Limit]
	}
	return out, nil
}

func (r *memoryRepository) PortfolioStats(_ context.Context, filter PortfolioFilter) (*PortfolioAggregate, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	items := make([]*programsv1.Program, 0, len(r.programs))
	eligibilityItems := make([]*programsv1.Program, 0, len(r.programs))
	for _, p := range r.programs {
		created, err := time.Parse(time.RFC3339Nano, p.GetCreatedAt())
		if !filter.Since.IsZero() && (err != nil || created.Before(filter.Since)) || !filter.Until.IsZero() && (err != nil || created.After(filter.Until)) {
			continue
		}
		name := p.GetProgramName()
		scenario := name
		if dot := strings.IndexByte(name, '.'); dot >= 0 {
			scenario = name[:dot]
		}
		if filter.Scenario != "" && scenario != filter.Scenario || filter.ProgramName != "" && name != filter.ProgramName {
			continue
		}
		eligibilityItems = append(eligibilityItems, clone(p))
		if filter.Provenance != "" && strconv.Itoa(int(p.GetProvenance())) != filter.Provenance {
			continue
		}
		if name == "" && !filter.IncludeAdHoc {
			continue
		}
		items = append(items, clone(p))
	}
	aggregate := &PortfolioAggregate{}
	aggregate.EligibilityExclusions = map[string]int64{}
	for _, p := range eligibilityItems {
		accumulatePortfolioEligibility(aggregate, p)
	}
	for _, p := range items {
		aggregate.ProgramsExecuted++
		if p.GetProgramName() == "" {
			aggregate.RowsWithoutIdentity++
		}
		if p.GetProvenance() == programsv1.Provenance_PROVENANCE_AGENT && p.GetCallerRunId() == "" {
			aggregate.UnattributedAgentRuns++
		}
	}
	groups := map[string][]*programsv1.Program{}
	for _, p := range items {
		name := p.GetProgramName()
		if name == "" {
			name = "<ad-hoc>"
		}
		groups[name] = append(groups[name], p)
	}
	for name, group := range groups {
		sort.Slice(group, func(i, j int) bool { return group[i].GetWallTimeMillis() < group[j].GetWallTimeMillis() })
		row := &programsv1.ProgramPortfolioRow{Name: name, Runs: int64(len(group))}
		row.Scenario = name
		if dot := strings.IndexByte(name, '.'); dot >= 0 {
			row.Scenario = name[:dot]
		}
		for _, p := range group {
			switch p.GetStatus() {
			case programsv1.ProgramStatus_PROGRAM_STATUS_SUCCEEDED:
				row.Succeeded++
			case programsv1.ProgramStatus_PROGRAM_STATUS_FAILED:
				row.Failed++
			}
			switch p.GetProvenance() {
			case programsv1.Provenance_PROVENANCE_AGENT:
				row.AgentRuns++
			case programsv1.Provenance_PROVENANCE_OPERATOR:
				row.OperatorRuns++
			case programsv1.Provenance_PROVENANCE_TEST:
				row.TestRuns++
			}
			if p.GetCallerRunId() != "" {
				row.DistinctCallers++
			}
			if p.GetCallerHarness() == "program" {
				row.CalledByPrograms++
			}
		}
		if row.Runs > 0 {
			row.SuccessRate = float64(row.Succeeded) / float64(row.Runs)
		}
		aggregate.Groups = append(aggregate.Groups, PortfolioGroup{Row: row, LatestDigest: group[len(group)-1].GetProgramDigest()})
	}
	sort.Slice(aggregate.Groups, func(i, j int) bool { return aggregate.Groups[i].Row.GetRuns() > aggregate.Groups[j].Row.GetRuns() })
	return aggregate, nil
}

func accumulatePortfolioEligibility(aggregate *PortfolioAggregate, p *programsv1.Program) {
	aggregate.PortfolioRunCount++
	if p.GetProgramName() == "" {
		aggregate.EligibilityExclusions["ad_hoc"]++
		return
	}
	switch p.GetProvenance() {
	case programsv1.Provenance_PROVENANCE_AGENT, programsv1.Provenance_PROVENANCE_OPERATOR:
		aggregate.EligibleRunDenominator++
	case programsv1.Provenance_PROVENANCE_TEST:
		aggregate.EligibilityExclusions["test"]++
	case programsv1.Provenance_PROVENANCE_REPLAY:
		aggregate.EligibilityExclusions["replay"]++
	default:
		aggregate.EligibilityExclusions["unknown_provenance"]++
	}
	if p.GetProvenance() != programsv1.Provenance_PROVENANCE_AGENT {
		return
	}
	if p.GetCallerIdentityVerified() {
		if p.GetCallerRunId() == "" {
			aggregate.AgentIdentityInconsistentRuns++
			return
		}
		aggregate.AgentIdentityVerifiedRuns++
		aggregate.VerifiedAgentRuns++
		return
	}
	if p.GetCallerRunId() == "" && p.GetCallerAgentProfile() == "" && p.GetCallerSkillId() == "" && p.GetCallerHarness() == "" {
		aggregate.AgentIdentityAbsentRuns++
		return
	}
	aggregate.AgentIdentityPresentUnverifiedRuns++
}

func (r *memoryRepository) UsageByName(_ context.Context, since time.Time) (map[string]int64, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	cutoff := ""
	if !since.IsZero() {
		cutoff = since.UTC().Format(time.RFC3339Nano)
	}
	usage := map[string]int64{}
	for _, p := range r.programs {
		if p.GetProgramName() == "" || p.GetCreatedAt() < cutoff {
			continue
		}
		usage[p.GetProgramName()]++
	}
	return usage, nil
}

func (r *memoryRepository) MineFailures(ctx context.Context, includeOperator bool, since time.Time) ([]*programsv1.FailureShape, error) {
	list, err := r.List(ctx, "", includeOperator)
	if err != nil {
		return nil, err
	}
	type aggregate struct {
		count       int64
		first, last string
		sample      string
	}
	counts := map[string]*aggregate{}
	for _, p := range list {
		if p.GetStatus() == programsv1.ProgramStatus_PROGRAM_STATUS_FAILED && p.GetFailureShape() != "" && (since.IsZero() || p.GetCreatedAt() >= since.UTC().Format(time.RFC3339Nano)) {
			item := counts[p.GetFailureShape()]
			if item == nil {
				item = &aggregate{first: p.GetCreatedAt(), last: p.GetCreatedAt(), sample: p.GetId()}
				counts[p.GetFailureShape()] = item
			}
			item.count++
			if p.GetCreatedAt() < item.first {
				item.first = p.GetCreatedAt()
			}
			if p.GetCreatedAt() >= item.last {
				item.last, item.sample = p.GetCreatedAt(), p.GetId()
			}
		}
	}
	out := make([]*programsv1.FailureShape, 0, len(counts))
	for shape, item := range counts {
		out = append(out, &programsv1.FailureShape{Shape: shape, Count: item.count, FirstSeen: item.first, LastSeen: item.last, SampleProgramId: item.sample})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].GetShape() < out[j].GetShape() })
	return out, nil
}

func (r *memoryRepository) MineRefusals(context.Context, bool) ([]*programsv1.RefusalShape, error) {
	return nil, nil
}

func (r *memoryRepository) MineUnresolvedBindings(context.Context, bool) ([]*programsv1.UnresolvedBindingShape, error) {
	return nil, nil
}

func (r *memoryRepository) GovernanceShare(context.Context, time.Time, bool) (int64, int64, []*programsv1.ObservedCommand, error) {
	return 0, 0, nil, nil
}
