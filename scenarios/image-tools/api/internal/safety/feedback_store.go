package safety

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"image-tools/internal/access"
)

// FeedbackStore persists operator judgements about reviewer verdicts.
type FeedbackStore struct {
	db  SQLExecutor
	now func() time.Time
}

// NewFeedbackStore constructs the store over db.
func NewFeedbackStore(db SQLExecutor) *FeedbackStore {
	return &FeedbackStore{db: db, now: time.Now}
}

// Record stores or replaces the judgement for one job output.
func (s *FeedbackStore) Record(ctx context.Context, item FeedbackCase) (FeedbackCase, error) {
	if s == nil || s.db == nil {
		return FeedbackCase{}, errors.New("safety: feedback store is not configured")
	}
	item.Label = FeedbackLabel(strings.ToLower(strings.TrimSpace(string(item.Label))))
	if err := item.validate(); err != nil {
		return FeedbackCase{}, err
	}
	item.RecordedAt = s.now().UTC()
	_, err := s.db.ExecContext(ctx, `
INSERT INTO safety_feedback (owner_key, job_id, output_ref, label, action, reason_code, safety_review, score,
  operation, model_id, profile_name, reviewer_version, note, actor, evidence, finding, recorded_at)
VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(job_id, output_ref) DO UPDATE SET
  label=excluded.label, action=excluded.action, reason_code=excluded.reason_code,
  safety_review=excluded.safety_review, score=excluded.score, operation=excluded.operation,
  model_id=excluded.model_id, profile_name=excluded.profile_name,
  reviewer_version=excluded.reviewer_version, note=excluded.note, actor=excluded.actor,
  evidence=excluded.evidence, finding=excluded.finding, recorded_at=excluded.recorded_at WHERE owner_key = excluded.owner_key`,
		access.Owner(ctx), item.JobID, item.OutputRef, string(item.Label), item.Action, item.ReasonCode, item.SafetyReview,
		item.Score, item.Operation, item.ModelID, item.ProfileName, item.ReviewerVersion, item.Note,
		item.Actor, item.Evidence, item.Finding, item.RecordedAt.Format(time.RFC3339))
	if err != nil {
		return FeedbackCase{}, fmt.Errorf("safety: save feedback: %w", err)
	}
	// An upsert reports no useful last-insert id (it may have updated), so read
	// the row back; the response then always carries the stored id and timestamp.
	stored, found, err := s.Get(ctx, item.JobID, item.OutputRef)
	if err != nil {
		return FeedbackCase{}, err
	}
	if found {
		return stored, nil
	}
	return item, nil
}

// Clear removes one judgement. It reports whether a row existed.
func (s *FeedbackStore) Clear(ctx context.Context, jobID, outputRef string) (bool, error) {
	if s == nil || s.db == nil {
		return false, errors.New("safety: feedback store is not configured")
	}
	result, err := s.db.ExecContext(ctx,
		`DELETE FROM safety_feedback WHERE owner_key = ? AND job_id = ? AND output_ref = ?`,
		access.Owner(ctx), strings.TrimSpace(jobID), strings.TrimSpace(outputRef))
	if err != nil {
		return false, fmt.Errorf("safety: clear feedback: %w", err)
	}
	n, _ := result.RowsAffected()
	return n > 0, nil
}

const feedbackColumns = `id, job_id, output_ref, label, action, reason_code, safety_review, score,
  operation, model_id, profile_name, reviewer_version, note, actor, evidence, finding, recorded_at`

func scanFeedback(scan func(...any) error) (FeedbackCase, error) {
	var out FeedbackCase
	var label, at string
	if err := scan(&out.ID, &out.JobID, &out.OutputRef, &label, &out.Action, &out.ReasonCode,
		&out.SafetyReview, &out.Score, &out.Operation, &out.ModelID, &out.ProfileName,
		&out.ReviewerVersion, &out.Note, &out.Actor, &out.Evidence, &out.Finding, &at); err != nil {
		return FeedbackCase{}, err
	}
	out.Label = FeedbackLabel(label)
	out.RecordedAt, _ = time.Parse(time.RFC3339, at)
	return out, nil
}

// Get returns one job output's judgement.
func (s *FeedbackStore) Get(ctx context.Context, jobID, outputRef string) (FeedbackCase, bool, error) {
	if s == nil || s.db == nil {
		return FeedbackCase{}, false, nil
	}
	item, err := scanFeedback(s.db.QueryRowContext(ctx,
		`SELECT `+feedbackColumns+` FROM safety_feedback WHERE owner_key = ? AND job_id = ? AND output_ref = ?`,
		access.Owner(ctx), strings.TrimSpace(jobID), strings.TrimSpace(outputRef)).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return FeedbackCase{}, false, nil
	}
	return item, err == nil, err
}

// FeedbackFilters narrows a corpus query. An empty field does not filter.
type FeedbackFilters struct {
	Label      FeedbackLabel
	ReasonCode string
	ModelID    string
	Operation  string
	JobID      string
	Since      time.Time
}

func (f FeedbackFilters) where(ctx context.Context) (string, []any) {
	clauses := []string{"owner_key = ?"}
	args := []any{access.Owner(ctx)}
	for _, field := range []struct{ column, value string }{
		{"label", string(f.Label)},
		{"reason_code", f.ReasonCode},
		{"model_id", f.ModelID},
		{"operation", f.Operation},
		{"job_id", f.JobID},
	} {
		if field.value != "" {
			clauses = append(clauses, field.column+" = ?")
			args = append(args, field.value)
		}
	}
	if !f.Since.IsZero() {
		clauses = append(clauses, "recorded_at >= ?")
		args = append(args, f.Since.UTC().Format(time.RFC3339))
	}
	return " WHERE " + strings.Join(clauses, " AND "), args
}

// List returns cases newest first and the total number matching the filters.
func (s *FeedbackStore) List(ctx context.Context, filters FeedbackFilters, limit, offset int) ([]FeedbackCase, int, error) {
	if s == nil || s.db == nil {
		return nil, 0, nil
	}
	if limit <= 0 {
		limit = 100
	}
	limit, offset = min(limit, 1000), max(offset, 0)
	where, args := filters.where(ctx)
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM safety_feedback`+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("safety: count feedback: %w", err)
	}
	query := `SELECT ` + feedbackColumns + ` FROM safety_feedback` + where + ` ORDER BY recorded_at DESC, id DESC LIMIT ? OFFSET ?`
	rows, err := s.db.QueryContext(ctx, query, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("safety: list feedback: %w", err)
	}
	defer rows.Close()
	var out []FeedbackCase
	for rows.Next() {
		item, err := scanFeedback(rows.Scan)
		if err != nil {
			return nil, 0, fmt.Errorf("safety: scan feedback: %w", err)
		}
		out = append(out, item)
	}
	return out, total, rows.Err()
}
