package learningruns

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

func Schema() string {
	b, err := schemaFS.ReadFile("schema.sql")
	if err != nil {
		panic(err)
	}
	return string(b)
}

type SQLExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
}
type Repository struct{ db SQLExecutor }

func NewSQLiteRepository(db SQLExecutor) *Repository { return &Repository{db: db} }

func (r *Repository) Create(ctx context.Context, rec Record) (Record, bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Record{}, false, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `INSERT INTO portal_learning_runs
		(id,actor,request_id,intent_digest,intent_json,status,created_at,updated_at)
		VALUES(?,?,?,?,?,'admitting',?,?) ON CONFLICT(actor,request_id) DO NOTHING`,
		rec.ID, rec.Actor, rec.RequestID, rec.IntentDigest, rec.IntentJSON, rec.CreatedAt, rec.UpdatedAt)
	if err != nil {
		return Record{}, false, err
	}
	created, err := result.RowsAffected()
	if err != nil {
		return Record{}, false, err
	}
	if created == 0 {
		existing, err := getByRequest(ctx, tx, rec.Actor, rec.RequestID)
		if err != nil {
			return Record{}, false, err
		}
		if existing.IntentDigest != rec.IntentDigest {
			return Record{}, false, ErrConflict
		}
		return existing, false, nil
	}
	if err := tx.Commit(); err != nil {
		return Record{}, false, err
	}
	return rec, true, nil
}

func (r *Repository) ByRequest(ctx context.Context, actor, requestID string) (Record, error) {
	return scanRecord(r.db.QueryRowContext(ctx, `SELECT id,actor,request_id,intent_digest,intent_json,status,program_id,program_digest,comparison_digest,report_json,created_at,updated_at FROM portal_learning_runs WHERE actor=? AND request_id=?`, actor, requestID))
}

func (r *Repository) ByID(ctx context.Context, actor, id string) (Record, error) {
	return scanRecord(r.db.QueryRowContext(ctx, `SELECT id,actor,request_id,intent_digest,intent_json,status,program_id,program_digest,comparison_digest,report_json,created_at,updated_at FROM portal_learning_runs WHERE actor=? AND id=?`, actor, id))
}

func (r *Repository) PinDigest(ctx context.Context, id, actor, digest string, comparison bool) (string, error) {
	column := "program_digest"
	if comparison {
		column = "comparison_digest"
	}
	_, err := r.db.ExecContext(ctx, `UPDATE portal_learning_runs SET `+column+`=CASE WHEN `+column+`='' THEN ? ELSE `+column+` END WHERE id=? AND actor=?`, digest, id, actor)
	if err != nil {
		return "", err
	}
	rec, err := r.ByID(ctx, actor, id)
	if err != nil {
		return "", err
	}
	if comparison {
		return rec.ComparisonDigest, nil
	}
	return rec.ProgramDigest, nil
}

func (r *Repository) Update(ctx context.Context, rec Record) error {
	_, err := r.db.ExecContext(ctx, `UPDATE portal_learning_runs SET status=?,program_id=?,program_digest=?,comparison_digest=?,report_json=?,updated_at=? WHERE id=? AND actor=?`, rec.Status, rec.ProgramID, rec.ProgramDigest, rec.ComparisonDigest, rec.ReportJSON, time.Now().UTC().Format(time.RFC3339Nano), rec.ID, rec.Actor)
	return err
}

func (r *Repository) PersistStage(ctx context.Context, rec Record) (Record, bool, error) {
	result, err := r.db.ExecContext(ctx, `UPDATE portal_learning_runs SET status='processing',program_id=?,program_digest=?,comparison_digest=?,report_json=?,updated_at=? WHERE id=? AND actor=? AND (report_json='' OR status IN ('admitting','running','unknown'))`, rec.ProgramID, rec.ProgramDigest, rec.ComparisonDigest, rec.ReportJSON, time.Now().UTC().Format(time.RFC3339Nano), rec.ID, rec.Actor)
	if err != nil {
		return Record{}, false, err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return Record{}, false, err
	}
	stored, err := r.ByID(ctx, rec.Actor, rec.ID)
	return stored, changed > 0, err
}

type rowScanner interface{ Scan(...any) error }

func scanRecord(row rowScanner) (Record, error) {
	var r Record
	err := row.Scan(&r.ID, &r.Actor, &r.RequestID, &r.IntentDigest, &r.IntentJSON, &r.Status, &r.ProgramID, &r.ProgramDigest, &r.ComparisonDigest, &r.ReportJSON, &r.CreatedAt, &r.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Record{}, ErrNotFound
	}
	return r, err
}

func getByRequest(ctx context.Context, tx *sql.Tx, actor, requestID string) (Record, error) {
	return scanRecord(tx.QueryRowContext(ctx, `SELECT id,actor,request_id,intent_digest,intent_json,status,program_id,program_digest,comparison_digest,report_json,created_at,updated_at FROM portal_learning_runs WHERE actor=? AND request_id=?`, actor, requestID))
}
