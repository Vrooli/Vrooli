package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	commitattemptflow "git-control-tower/internal/commitattempt/flow"
	commitattemptflowgen "git-control-tower/internal/commitattempt/flow/generated"
	"git-control-tower/internal/dbschema"
)

const (
	commitAttemptRunning   = string(commitattemptflowgen.CommitAttemptLifecycleRunning)
	commitAttemptCommitted = string(commitattemptflowgen.CommitAttemptLifecycleCommitted)
	commitAttemptFailed    = string(commitattemptflowgen.CommitAttemptLifecycleFailed)
	commitAttemptUnknown   = string(commitattemptflowgen.CommitAttemptLifecycleUnknown)
)

var (
	ErrCommitAttemptConflict    = errors.New("commit attempt identity conflict")
	ErrCommitAttemptPersistence = errors.New("commit attempt persistence failed")
)

type CommitAttempt struct {
	IntentID      string
	Repository    string
	BaseHead      string
	CandidateTree string
	MessageDigest string
	Amend         bool
	State         string
	CommitHash    string
	ErrorCode     string
	FailureStage  string
	SafeSummary   string
	MutationMS    int64
	CreatedAt     time.Time
	UpdatedAt     time.Time
	Queue         *CommitQueueSubject
}

type CommitQueueSubject struct {
	RepositoryID   string
	EntryID        string
	SnapshotDigest string
}

type CommitQueueCompletion struct {
	IntentID string
	CommitQueueSubject
}

type CommitAttemptRecorder interface {
	Begin(context.Context, CommitAttempt) error
	Settle(context.Context, string, string, string, ...CommitAttemptOutcome) error
}

// CommitAttemptOutcome contains bounded telemetry for a terminal transition.
// It excludes Git stderr and commit message text.
type CommitAttemptOutcome struct {
	ErrorCode    string
	FailureStage string
	SafeSummary  string
	MutationMS   int64
}

type CommitAttemptReader interface {
	Get(context.Context, string) (CommitAttempt, error)
}

type SQLiteCommitAttemptStore struct{ db dbschema.DB }

func NewSQLiteCommitAttemptStore(db dbschema.DB) (*SQLiteCommitAttemptStore, error) {
	if db == nil {
		return nil, errors.New("commit attempt database is required")
	}
	if err := ensureCommitAttemptColumns(context.Background(), db); err != nil {
		return nil, err
	}
	return &SQLiteCommitAttemptStore{db: db}, nil
}

func ensureCommitAttemptColumns(ctx context.Context, db dbschema.DB) error {
	rows, err := db.QueryContext(ctx, `PRAGMA table_info(git_commit_attempts)`)
	if err != nil {
		return fmt.Errorf("inspect commit attempt schema: %w", err)
	}
	columns := make(map[string]bool)
	for rows.Next() {
		var cid, notNull, primary int
		var name, kind string
		var defaultValue any
		if err := rows.Scan(&cid, &name, &kind, &notNull, &defaultValue, &primary); err != nil {
			_ = rows.Close()
			return fmt.Errorf("read commit attempt schema: %w", err)
		}
		columns[name] = true
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("read commit attempt schema: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close commit attempt schema: %w", err)
	}
	if len(columns) == 0 {
		return errors.New("commit attempt table is missing; initialize the canonical scenario schema first")
	}
	for name, declaration := range map[string]string{
		"error_code":    "TEXT NOT NULL DEFAULT ''",
		"failure_stage": "TEXT NOT NULL DEFAULT ''",
		"safe_summary":  "TEXT NOT NULL DEFAULT ''",
		"mutation_ms":   "INTEGER NOT NULL DEFAULT 0",
	} {
		if columns[name] {
			continue
		}
		if _, err := db.ExecContext(ctx, `ALTER TABLE git_commit_attempts ADD COLUMN `+name+` `+declaration); err != nil {
			return fmt.Errorf("add commit attempt %s column: %w", name, err)
		}
	}
	return nil
}

func (s *SQLiteCommitAttemptStore) Begin(ctx context.Context, attempt CommitAttempt) error {
	if s == nil || s.db == nil {
		return errors.New("commit attempt store is not configured")
	}
	attempt.IntentID = strings.TrimSpace(attempt.IntentID)
	attempt.Repository = strings.TrimSpace(attempt.Repository)
	attempt.CandidateTree = strings.TrimSpace(attempt.CandidateTree)
	attempt.MessageDigest = strings.TrimSpace(attempt.MessageDigest)
	if attempt.IntentID == "" || attempt.Repository == "" || attempt.CandidateTree == "" || attempt.MessageDigest == "" {
		return errors.New("complete commit attempt identity is required")
	}
	now := time.Now().UTC()
	var executor interface {
		ExecContext(context.Context, string, ...any) (sql.Result, error)
	} = s.db
	var tx *sql.Tx
	if attempt.Queue != nil {
		if attempt.Queue.RepositoryID == "" || attempt.Queue.EntryID == "" || attempt.Queue.SnapshotDigest == "" {
			return errors.New("complete queue subject is required")
		}
		var err error
		tx, err = s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		executor = tx
	}
	_, err := executor.ExecContext(ctx, `INSERT INTO git_commit_attempts (intent_id,repository,base_head,candidate_tree,message_digest,amend,state,created_at,updated_at)
		VALUES (?,?,?,?,?,?,?,?,?)`, attempt.IntentID, attempt.Repository, attempt.BaseHead, attempt.CandidateTree, attempt.MessageDigest, attempt.Amend, commitAttemptRunning, now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano))
	if err != nil {
		if tx != nil {
			_ = tx.Rollback()
		}
		var existing CommitAttempt
		if readErr := s.read(ctx, attempt.IntentID, &existing); readErr == nil {
			return ErrCommitAttemptConflict
		}
		return fmt.Errorf("persist commit attempt before Git mutation: %w", err)
	}
	if tx != nil {
		q := attempt.Queue
		if _, err := tx.ExecContext(ctx, `INSERT INTO git_commit_queue_completions (intent_id,repository_id,entry_id,snapshot_digest) VALUES (?,?,?,?)`,
			attempt.IntentID, q.RepositoryID, q.EntryID, q.SnapshotDigest); err != nil {
			return fmt.Errorf("persist commit queue subject: %w", err)
		}
		return tx.Commit()
	}
	return nil
}

func (s *SQLiteCommitAttemptStore) PendingQueueCompletions(ctx context.Context, after string, limit int) ([]CommitQueueCompletion, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT q.intent_id,q.repository_id,q.entry_id,q.snapshot_digest
		FROM git_commit_queue_completions q JOIN git_commit_attempts a USING(intent_id)
		WHERE a.state=? AND q.intent_id>? ORDER BY q.intent_id LIMIT ?`, commitAttemptCommitted, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var pending []CommitQueueCompletion
	for rows.Next() {
		var item CommitQueueCompletion
		if err := rows.Scan(&item.IntentID, &item.RepositoryID, &item.EntryID, &item.SnapshotDigest); err != nil {
			return nil, err
		}
		pending = append(pending, item)
	}
	return pending, rows.Err()
}

func (s *SQLiteCommitAttemptStore) AcknowledgeQueueCompletion(ctx context.Context, intentID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM git_commit_queue_completions WHERE intent_id=?`, intentID)
	return err
}

func (s *SQLiteCommitAttemptStore) Settle(ctx context.Context, intentID, state, commitHash string, outcome ...CommitAttemptOutcome) error {
	if s == nil || s.db == nil {
		return errors.New("commit attempt store is not configured")
	}
	var event commitattemptflow.Event
	switch state {
	case commitAttemptCommitted:
		event = commitattemptflowgen.CommitAttemptLifecycleSettleCommitted
	case commitAttemptFailed:
		event = commitattemptflowgen.CommitAttemptLifecycleSettleFailed
	case commitAttemptUnknown:
		event = commitattemptflowgen.CommitAttemptLifecycleSettleUnknown
	default:
		return fmt.Errorf("invalid terminal commit attempt state %q", state)
	}
	if _, err := commitattemptflow.TransitionCommitAttemptLifecycle(commitattemptflowgen.CommitAttemptLifecycleRunning, event); err != nil {
		return fmt.Errorf("commit attempt transition rejected: %w", err)
	}
	if state == commitAttemptCommitted && strings.TrimSpace(commitHash) == "" {
		return errors.New("committed attempt requires a commit hash")
	}
	var detail CommitAttemptOutcome
	if len(outcome) > 0 {
		detail = outcome[0]
	}
	if len(outcome) > 1 {
		return errors.New("only one commit attempt outcome may be settled")
	}
	detail.ErrorCode = strings.TrimSpace(detail.ErrorCode)
	detail.FailureStage = strings.TrimSpace(detail.FailureStage)
	detail.SafeSummary = strings.Join(strings.Fields(detail.SafeSummary), " ")
	if len(detail.ErrorCode) > 64 || len(detail.FailureStage) > 64 || len(detail.SafeSummary) > 256 {
		return errors.New("commit attempt diagnostics exceed their storage bounds")
	}
	if detail.MutationMS < 0 {
		detail.MutationMS = 0
	}
	result, err := s.db.ExecContext(ctx, `UPDATE git_commit_attempts SET state=?,commit_hash=?,error_code=?,failure_stage=?,safe_summary=?,mutation_ms=?,updated_at=? WHERE intent_id=? AND state=?`, state, strings.TrimSpace(commitHash), detail.ErrorCode, detail.FailureStage, detail.SafeSummary, detail.MutationMS, time.Now().UTC().Format(time.RFC3339Nano), strings.TrimSpace(intentID), commitAttemptRunning)
	if err != nil {
		return fmt.Errorf("settle commit attempt: %w", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed == 1 {
		return nil
	}
	var existing CommitAttempt
	if err := s.read(ctx, intentID, &existing); err != nil {
		return err
	}
	if existing.State == state && existing.CommitHash == strings.TrimSpace(commitHash) {
		return nil
	}
	return ErrCommitAttemptConflict
}

func (s *SQLiteCommitAttemptStore) Get(ctx context.Context, intentID string) (CommitAttempt, error) {
	var attempt CommitAttempt
	if s == nil || s.db == nil {
		return attempt, errors.New("commit attempt store is not configured")
	}
	err := s.read(ctx, strings.TrimSpace(intentID), &attempt)
	return attempt, err
}

func (s *SQLiteCommitAttemptStore) read(ctx context.Context, intentID string, attempt *CommitAttempt) error {
	var amend int
	var created, updated string
	err := s.db.QueryRowContext(ctx, `SELECT intent_id,repository,base_head,candidate_tree,message_digest,amend,state,commit_hash,error_code,failure_stage,safe_summary,mutation_ms,created_at,updated_at FROM git_commit_attempts WHERE intent_id=?`, intentID).Scan(
		&attempt.IntentID, &attempt.Repository, &attempt.BaseHead, &attempt.CandidateTree, &attempt.MessageDigest, &amend, &attempt.State, &attempt.CommitHash, &attempt.ErrorCode, &attempt.FailureStage, &attempt.SafeSummary, &attempt.MutationMS, &created, &updated)
	if err != nil {
		return err
	}
	attempt.Amend = amend != 0
	attempt.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
	if err != nil {
		return err
	}
	attempt.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated)
	return err
}

var _ CommitAttemptRecorder = (*SQLiteCommitAttemptStore)(nil)
var _ CommitAttemptReader = (*SQLiteCommitAttemptStore)(nil)
