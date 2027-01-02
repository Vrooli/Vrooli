package ai

import (
	"context"
	"fmt"
)

// HoldReview provides the same governed acquisition and read leases to
// edits outside the model runner. Use only IDs from the installed profile.
func (e *Engine) HoldReview(ctx context.Context, request string, escalation bool) (func(), error) {
	ids := e.deps.ReviewModels
	if escalation {
		ids = e.deps.ReviewEscalationModels
	}
	release, err := e.holdReviewModels(ctx, request, ids, func(int, string) {})
	if err != nil {
		return nil, fmt.Errorf("prepare picture checks in This computer: %w", err)
	}
	return release, nil
}
