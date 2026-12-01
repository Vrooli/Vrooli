package componenttests

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"react-component-library/internal/sqliterows"
)

type Repository interface {
	Save(context.Context, Report) error
	Get(context.Context, string) (Report, error)
	List(context.Context, string, string, int) ([]Report, error)
}

type SQLiteRepository struct {
	db interface {
		BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
		QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	}
}

func NewSQLiteRepository(db interface {
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
},
) *SQLiteRepository {
	return &SQLiteRepository{db: db}
}

// ApplyRetention brings an existing database to the current storage shape and
// retention rule (see retention.go): legacy rows get their accessibility
// snapshots moved into the compressed column, then the rule runs once. Startup
// calls it so a database written under an older policy converges.
func (r *SQLiteRepository) ApplyRetention(ctx context.Context) error {
	if err := compactLegacyReports(ctx, r.db); err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := applyRetention(ctx, tx, reportEvictableBudget, ""); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *SQLiteRepository) Save(ctx context.Context, report Report) error {
	return r.saveWithBudget(ctx, report, reportEvictableBudget)
}

func (r *SQLiteRepository) saveWithBudget(ctx context.Context, report Report, evictableBudget int64) error {
	results, accessibility, err := encodePayload(persistedEnvelope{Results: report.Results, Artifacts: report.Artifacts, ExecutorKey: report.ExecutorKey})
	if err != nil {
		return fmt.Errorf("encode report results: %w", err)
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	created := report.CreatedAt.UTC().Format("2006-01-02T15:04:05.999999999Z07:00")
	var alreadySaved bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM component_test_reports WHERE id = ?)`, report.ID).Scan(&alreadySaved); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO component_test_reports (id, component_id, root_library_id, root_version, include_closure, source_revision, created_at, verdict, results_json, accessibility_gz) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET component_id=excluded.component_id, root_library_id=excluded.root_library_id,
root_version=excluded.root_version, include_closure=excluded.include_closure, created_at=excluded.created_at,
source_revision=excluded.source_revision, verdict=excluded.verdict, results_json=excluded.results_json, accessibility_gz=excluded.accessibility_gz`, report.ID, report.RootComponentID, report.RootLibraryID, report.RootVersion, report.IncludeClosure, report.SourceRevision, created, report.Verdict, string(results), accessibility); err != nil {
		return err
	}
	if !alreadySaved {
		if err = updateRollup(ctx, tx, report); err != nil {
			return err
		}
	}
	if err = applyRetention(ctx, tx, evictableBudget, report.ID); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *SQLiteRepository) Get(ctx context.Context, id string) (Report, error) {
	rows, err := r.query(ctx, `WHERE id = ?`, id, 1)
	if err != nil {
		return Report{}, err
	}
	if len(rows) == 0 {
		return Report{}, sql.ErrNoRows
	}
	return rows[0], nil
}

func (r *SQLiteRepository) List(ctx context.Context, componentID, version string, limit int) ([]Report, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	where := []string{}
	args := []any{}
	if componentID != "" {
		where = append(where, "component_id = ?")
		args = append(args, componentID)
	}
	if version != "" {
		where = append(where, "root_version = ?")
		args = append(args, version)
	}
	if len(where) == 0 {
		return r.query(ctx, "", nil, limit)
	}
	return r.query(ctx, "WHERE "+strings.Join(where, " AND "), args, limit)
}

func updateRollup(ctx context.Context, tx *sql.Tx, report Report) error {
	passed, failed, blocked := 0, 0, 0
	switch report.Verdict {
	case VerdictPassed:
		passed = 1
	case VerdictFailed:
		failed = 1
	case VerdictBlocked:
		blocked = 1
	}
	_, err := tx.ExecContext(ctx, `
INSERT INTO component_version_test_rollup
  (library_id, version, runs_total, runs_passed, runs_failed, runs_blocked, first_pass_report_id, first_fail_report_id, last_run_at)
VALUES (?, ?, 1, ?, ?, ?, CASE WHEN ? = 1 THEN ? ELSE '' END, CASE WHEN ? = 1 THEN ? ELSE '' END, ?)
ON CONFLICT(library_id, version) DO UPDATE SET
  runs_total = runs_total + 1,
  runs_passed = runs_passed + excluded.runs_passed,
  runs_failed = runs_failed + excluded.runs_failed,
  runs_blocked = runs_blocked + excluded.runs_blocked,
  first_pass_report_id = CASE WHEN component_version_test_rollup.first_pass_report_id = '' AND excluded.first_pass_report_id <> '' THEN excluded.first_pass_report_id ELSE component_version_test_rollup.first_pass_report_id END,
  first_fail_report_id = CASE WHEN component_version_test_rollup.first_fail_report_id = '' AND excluded.first_fail_report_id <> '' THEN excluded.first_fail_report_id ELSE component_version_test_rollup.first_fail_report_id END,
  last_run_at = CASE WHEN excluded.last_run_at > component_version_test_rollup.last_run_at THEN excluded.last_run_at ELSE component_version_test_rollup.last_run_at END`,
		report.RootLibraryID, report.RootVersion, passed, failed, blocked, passed, report.ID, failed, report.ID, report.CreatedAt.UTC().Format("2006-01-02T15:04:05.999999999Z07:00"))
	return err
}

func (r *SQLiteRepository) query(ctx context.Context, where string, arg any, limit int) ([]Report, error) {
	query := `SELECT id, component_id, root_library_id, root_version, include_closure, source_revision, created_at, verdict, results_json, accessibility_gz FROM component_test_reports ` + where + ` ORDER BY created_at DESC LIMIT ?`
	args := []any{}
	if arg != nil {
		if many, ok := arg.([]any); ok {
			args = append(args, many...)
		} else {
			args = append(args, arg)
		}
	}
	args = append(args, limit)
	out, err := sqliterows.Collect(ctx, r.db, query, args, false, func(row sqliterows.Scanner) (Report, error) {
		var report Report
		var created, sourceRevision, results string
		var accessibility []byte
		if err := row.Scan(&report.ID, &report.RootComponentID, &report.RootLibraryID, &report.RootVersion, &report.IncludeClosure, &sourceRevision, &created, &report.Verdict, &results, &accessibility); err != nil {
			return Report{}, err
		}
		report.SourceRevision = sourceRevision
		if err := report.CreatedAt.UnmarshalText([]byte(created)); err != nil {
			return Report{}, err
		}
		persisted, err := decodePayload(results, accessibility)
		if err != nil {
			return Report{}, err
		}
		report.Results, report.Artifacts, report.ExecutorKey = persisted.Results, persisted.Artifacts, persisted.ExecutorKey
		return report, nil
	})
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = []Report{}
	}
	return out, nil
}

// persistedEnvelope is what a report row's results_json holds: everything
// about the report that is not a column of its own.
type persistedEnvelope struct {
	Results     []Result   `json:"results"`
	Artifacts   []Artifact `json:"artifacts"`
	ExecutorKey string     `json:"executorKey,omitempty"`
}

// decodePersistedResults preserves execution evidence created before artifacts
// were added to the report envelope. Those reports are durable user history,
// not invalid records, so they are normalized on read with an empty artifact
// collection instead of making the entire history unavailable.
func decodePersistedResults(raw string) (persistedEnvelope, error) {
	var persisted persistedEnvelope
	if err := json.Unmarshal([]byte(raw), &persisted); err == nil {
		return persisted, nil
	}
	if !strings.HasPrefix(strings.TrimSpace(raw), "[") {
		return persisted, fmt.Errorf("decode report results: %w", json.Unmarshal([]byte(raw), &persisted))
	}
	if err := json.Unmarshal([]byte(raw), &persisted.Results); err != nil {
		return persisted, fmt.Errorf("decode legacy report results: %w", err)
	}
	return persisted, nil
}
