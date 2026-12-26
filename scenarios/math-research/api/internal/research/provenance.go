package research

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	proofSubmitted = "submitted"
	proofAccepted  = "upstream-accepted"
)

// ProofProvenanceEvent records local evidence of an action at one external destination.
// The local kernel verdict lives in the separate, immutable proof receipt.
type ProofProvenanceEvent struct {
	ProblemID   string    `json:"problem_id"`
	ReceiptID   string    `json:"receipt_id"`
	Destination string    `json:"destination"`
	State       string    `json:"state"`
	Evidence    string    `json:"evidence"`
	RecordedAt  time.Time `json:"recorded_at"`
}

type ProofStatus struct {
	Receipt  ProofReceipt
	Review   *StatementReview
	External []ProofProvenanceEvent
}

type ProofProvenanceRepository interface {
	AppendProofProvenance(context.Context, ProofProvenanceEvent) (ProofProvenanceEvent, error)
	ListProofProvenance(context.Context, string, string) ([]ProofProvenanceEvent, error)
}

func (s *Service) GetProofStatus(ctx context.Context, problemID, receiptID string) (ProofStatus, error) {
	if err := requireID("receipt ID", receiptID); err != nil {
		return ProofStatus{}, err
	}
	problem, err := s.GetProblem(ctx, problemID)
	if err != nil {
		return ProofStatus{}, err
	}
	receipt, err := s.repo.GetReceipt(ctx, problemID, receiptID)
	if err != nil {
		return ProofStatus{}, err
	}
	events, err := s.repo.ListProofProvenance(ctx, problemID, receiptID)
	if err != nil {
		return ProofStatus{}, err
	}
	return ProofStatus{Receipt: receipt, Review: problem.Review, External: events}, nil
}

func (s *Service) RecordProofProvenance(ctx context.Context, problemID, receiptID, destination, state, evidence string) (ProofProvenanceEvent, error) {
	event := ProofProvenanceEvent{
		ProblemID: problemID, ReceiptID: receiptID, Destination: strings.TrimSpace(destination),
		State: state, Evidence: strings.TrimSpace(evidence), RecordedAt: s.clock.Now().UTC(),
	}
	if err := validateProofProvenance(event); err != nil {
		return ProofProvenanceEvent{}, err
	}
	receipt, err := s.repo.GetReceipt(ctx, problemID, receiptID)
	if err != nil {
		return ProofProvenanceEvent{}, err
	}
	if receipt.Verdict != "verified" {
		return ProofProvenanceEvent{}, fmt.Errorf("%w: proof provenance requires a verified receipt", ErrPrecondition)
	}
	saved, err := s.repo.AppendProofProvenance(ctx, event)
	if err != nil {
		return ProofProvenanceEvent{}, err
	}
	if saved.Evidence != event.Evidence {
		return ProofProvenanceEvent{}, fmt.Errorf("%w: %s already has recorded evidence for %q", ErrConflict, state, destination)
	}
	return saved, nil
}

func validateProofProvenance(event ProofProvenanceEvent) error {
	if err := requireID("problem ID", event.ProblemID); err != nil {
		return err
	}
	if err := requireID("receipt ID", event.ReceiptID); err != nil {
		return err
	}
	if event.State != proofSubmitted && event.State != proofAccepted {
		return fmt.Errorf("%w: provenance state must be submitted or upstream-accepted", ErrInvalid)
	}
	if err := requireProofReference("destination", event.Destination); err != nil {
		return err
	}
	return requireProofReference("external evidence ID or URL", event.Evidence)
}

func requireProofReference(label, value string) error {
	const limit = 4096
	if value == "" || strings.TrimSpace(value) != value || len(value) > limit || !utf8.ValidString(value) || strings.ContainsFunc(value, unicode.IsControl) {
		return fmt.Errorf("%w: %s must be non-empty UTF-8 of at most %d bytes", ErrInvalid, label, limit)
	}
	return nil
}

func (s *SQLiteRepository) AppendProofProvenance(ctx context.Context, event ProofProvenanceEvent) (ProofProvenanceEvent, error) {
	// Keep the predecessor check in the insert so concurrent requests cannot
	// record an acceptance before a submission for the same destination.
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO proof_provenance_events (problem_id, receipt_id, destination, state, evidence, recorded_at)
		SELECT ?, ?, ?, ?, ?, ?
		WHERE ? = 'submitted' OR EXISTS (
			SELECT 1 FROM proof_provenance_events
			WHERE problem_id = ? AND receipt_id = ? AND destination = ? AND state = 'submitted'
		)
		ON CONFLICT (problem_id, receipt_id, destination, state) DO NOTHING`,
		event.ProblemID, event.ReceiptID, event.Destination, event.State, event.Evidence, event.RecordedAt.UnixNano(),
		event.State, event.ProblemID, event.ReceiptID, event.Destination)
	if err != nil {
		return ProofProvenanceEvent{}, err
	}
	var recordedAt int64
	err = s.db.QueryRowContext(ctx, `
		SELECT evidence, recorded_at FROM proof_provenance_events
		WHERE problem_id = ? AND receipt_id = ? AND destination = ? AND state = ?`,
		event.ProblemID, event.ReceiptID, event.Destination, event.State).
		Scan(&event.Evidence, &recordedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ProofProvenanceEvent{}, fmt.Errorf("%w: record submission before acceptance for %q", ErrPrecondition, event.Destination)
	}
	if err != nil {
		return ProofProvenanceEvent{}, err
	}
	event.RecordedAt = time.Unix(0, recordedAt).UTC()
	return event, nil
}

func (s *SQLiteRepository) ListProofProvenance(ctx context.Context, problemID, receiptID string) ([]ProofProvenanceEvent, error) {
	events := []ProofProvenanceEvent{}
	rows, err := s.db.QueryContext(ctx, `
		SELECT destination, state, evidence, recorded_at FROM proof_provenance_events
		WHERE problem_id = ? AND receipt_id = ?
		ORDER BY destination, CASE state WHEN 'submitted' THEN 0 ELSE 1 END`, problemID, receiptID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		event := ProofProvenanceEvent{ProblemID: problemID, ReceiptID: receiptID}
		var recordedAt int64
		if err := rows.Scan(&event.Destination, &event.State, &event.Evidence, &recordedAt); err != nil {
			return nil, err
		}
		event.RecordedAt = time.Unix(0, recordedAt).UTC()
		events = append(events, event)
	}
	return events, rows.Err()
}
