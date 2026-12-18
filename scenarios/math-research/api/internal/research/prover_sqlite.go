package research

import (
	"context"
	"encoding/json"
	"fmt"
)

func (s *SQLiteRepository) GetProverHandoff(ctx context.Context, problemID, attemptID string) (ProverHandoff, error) {
	var raw []byte
	err := s.db.QueryRowContext(ctx, `SELECT handoff_json FROM prover_handoffs WHERE problem_id = ? AND attempt_id = ?`, problemID, attemptID).Scan(&raw)
	if err != nil {
		return ProverHandoff{}, notFound(err)
	}
	var handoff ProverHandoff
	err = json.Unmarshal(raw, &handoff)
	return handoff, err
}

func (s *SQLiteRepository) RetainProverHandoff(ctx context.Context, problemID, attemptID string, handoff ProverHandoff) (ProverHandoff, error) {
	raw, err := json.Marshal(handoff)
	if err != nil {
		return ProverHandoff{}, err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO prover_handoffs (problem_id, attempt_id, execution_id, handoff_json)
		VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING`, problemID, attemptID, handoff.ExecutionID, raw)
	if err != nil {
		return ProverHandoff{}, err
	}
	saved, err := s.GetProverHandoff(ctx, problemID, attemptID)
	if err == ErrNotFound || (err == nil && saved.ExecutionID != handoff.ExecutionID) {
		return ProverHandoff{}, fmt.Errorf("%w: attempt and prover execution are already paired", ErrConflict)
	}
	return saved, err
}
