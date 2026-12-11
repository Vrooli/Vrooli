package research

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"time"

	"github.com/vrooli/api-core/database"
)

//go:embed schema.sql
var schema string

func Schema() string { return schema }

type SQLiteRepository struct {
	db *database.RoutedDB
}

func NewSQLiteRepository(db *database.RoutedDB) *SQLiteRepository {
	return &SQLiteRepository{db: db}
}

func (s *SQLiteRepository) RegisterProblem(ctx context.Context, p Problem) (Problem, error) {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO problems (id, source_url, statement, target, target_sha256, registered_at)
		VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (id) DO NOTHING`,
		p.ID, p.SourceURL, p.Statement, p.Target, p.TargetSHA256, p.RegisteredAt.UnixNano())
	if err != nil {
		return Problem{}, err
	}
	return s.GetProblem(ctx, p.ID)
}

func (s *SQLiteRepository) GetProblem(ctx context.Context, id string) (Problem, error) {
	var p Problem
	var review StatementReview
	var registeredAt int64
	var reviewedAt sql.NullInt64
	err := s.db.QueryRowContext(ctx, `
		SELECT p.id, p.source_url, p.statement, p.target, p.target_sha256, p.registered_at,
			COALESCE(r.source_snapshot_id, ''), COALESCE(r.source_sha256, ''),
			COALESCE(r.statement_sha256, ''), COALESCE(r.target_sha256, ''),
			COALESCE(r.reviewer, ''), COALESCE(r.notes, ''), r.reviewed_at
		FROM problems AS p
		LEFT JOIN statement_reviews AS r ON p.id = r.problem_id
		WHERE p.id = ?`, id).
		Scan(&p.ID, &p.SourceURL, &p.Statement, &p.Target, &p.TargetSHA256, &registeredAt,
			&review.SourceSnapshotID, &review.SourceSHA256, &review.StatementSHA256, &review.TargetSHA256,
			&review.Reviewer, &review.Notes, &reviewedAt)
	if err != nil {
		return Problem{}, notFound(err)
	}
	p.RegisteredAt = time.Unix(0, registeredAt).UTC()
	p.StatementSHA256 = digest(p.Statement)
	if reviewedAt.Valid {
		review.ProblemID = p.ID
		review.ReviewedAt = time.Unix(0, reviewedAt.Int64).UTC()
		p.Review = &review
	}
	return p, nil
}

func (s *SQLiteRepository) InsertReceipt(ctx context.Context, r ProofReceipt) error {
	return insertReceipt(ctx, s.db, r)
}

func insertReceipt(ctx context.Context, db database.SchemaExecer, r ProofReceipt) error {
	axioms, err := json.Marshal(r.Axioms)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO proof_receipts (
			problem_id, receipt_id, candidate, verdict, target_sha256, candidate_sha256,
			lean_toolchain, mathlib_commit, checker_sha256, axioms, diagnostics, checked_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ProblemID, r.ID, r.Candidate, r.Verdict, r.TargetSHA256, r.CandidateSHA256,
		r.LeanToolchain, r.MathlibCommit, r.CheckerSHA256, string(axioms), r.Diagnostics, r.CheckedAt.UnixNano())
	return err
}

func (s *SQLiteRepository) GetReceipt(ctx context.Context, problemID, receiptID string) (ProofReceipt, error) {
	var r ProofReceipt
	var axioms string
	var checkedAt int64
	err := s.db.QueryRowContext(ctx, `
		SELECT problem_id, receipt_id, candidate, verdict, target_sha256, candidate_sha256,
			lean_toolchain, mathlib_commit, checker_sha256, axioms, diagnostics, checked_at
		FROM proof_receipts WHERE problem_id = ? AND receipt_id = ?`, problemID, receiptID).
		Scan(&r.ProblemID, &r.ID, &r.Candidate, &r.Verdict, &r.TargetSHA256, &r.CandidateSHA256,
			&r.LeanToolchain, &r.MathlibCommit, &r.CheckerSHA256, &axioms, &r.Diagnostics, &checkedAt)
	if err != nil {
		return ProofReceipt{}, notFound(err)
	}
	if err := json.Unmarshal([]byte(axioms), &r.Axioms); err != nil {
		return ProofReceipt{}, err
	}
	r.CheckedAt = time.Unix(0, checkedAt).UTC()
	return r, nil
}

func (s *SQLiteRepository) PrepareAttempt(ctx context.Context, a Attempt) (Attempt, error) {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO attempts (problem_id, attempt_id, resume_from, started_at)
		VALUES (?, ?, ?, ?) ON CONFLICT (problem_id, attempt_id) DO NOTHING`,
		a.ProblemID, a.ID, a.ResumeFrom, a.StartedAt.UnixNano())
	if err != nil {
		return Attempt{}, err
	}
	return s.GetAttempt(ctx, a.ProblemID, a.ID)
}

func (s *SQLiteRepository) GetAttempt(ctx context.Context, problemID, attemptID string) (Attempt, error) {
	var a Attempt
	var startedAt int64
	var finishedAt sql.NullInt64
	err := s.db.QueryRowContext(ctx, `
		SELECT a.problem_id, a.attempt_id, a.resume_from, a.started_at, r.finished_at,
			COALESCE(r.execution_id, ''), COALESCE(r.checkpoint, ''), COALESCE(r.proof_receipt_id, ''),
			COALESCE(p.verdict, ''), COALESCE(p.candidate_sha256, '')
		FROM attempts AS a
		LEFT JOIN attempt_results AS r USING (problem_id, attempt_id)
		LEFT JOIN proof_receipts AS p ON p.problem_id = r.problem_id AND p.receipt_id = r.proof_receipt_id
		WHERE a.problem_id = ? AND a.attempt_id = ?`, problemID, attemptID).
		Scan(&a.ProblemID, &a.ID, &a.ResumeFrom, &startedAt, &finishedAt,
			&a.ExecutionID, &a.Checkpoint, &a.ProofReceiptID, &a.Verdict, &a.CandidateHash)
	if err != nil {
		return Attempt{}, notFound(err)
	}
	a.StartedAt = time.Unix(0, startedAt).UTC()
	if finishedAt.Valid {
		a.FinishedAt = time.Unix(0, finishedAt.Int64).UTC()
		if a.Verdict == "" {
			a.Verdict = "unsubmitted"
		}
	}
	return a, nil
}

func (s *SQLiteRepository) FinishAttempt(ctx context.Context, a Attempt, receipt *ProofReceipt) (Attempt, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Attempt{}, err
	}
	defer tx.Rollback()

	result, err := tx.ExecContext(ctx, `
		INSERT INTO attempt_results (problem_id, attempt_id, execution_id, checkpoint, proof_receipt_id, finished_at)
		VALUES (?, ?, ?, ?, NULLIF(?, ''), ?) ON CONFLICT (problem_id, attempt_id) DO NOTHING`,
		a.ProblemID, a.ID, a.ExecutionID, a.Checkpoint, a.ProofReceiptID, a.FinishedAt.UnixNano())
	if err != nil {
		return Attempt{}, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return Attempt{}, err
	}
	if affected == 1 && receipt != nil {
		if err := insertReceipt(ctx, tx, *receipt); err != nil {
			return Attempt{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Attempt{}, err
	}
	return s.GetAttempt(ctx, a.ProblemID, a.ID)
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}
