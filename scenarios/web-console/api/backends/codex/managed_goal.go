package codex

import (
	"context"
	"errors"
	"strings"
)

// WithActiveTurnAction keeps turn completion serialized behind the owner
// action. The callback runs with the exact provider objective while this
// generation, thread and turn remain active under the owner lock.
func (o *ManagedOwner) WithActiveTurnAction(ctx context.Context, expectedGeneration string, call DynamicToolCall, action func(string) error) error {
	if o == nil || o.client == nil || action == nil || o.closing.Load() {
		return ErrClosed
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.closing.Load() {
		return ErrClosed
	}
	if expectedGeneration == "" || expectedGeneration != o.ownerID || call.ThreadID == "" || call.ThreadID != o.threadID {
		return ErrGenerationChanged
	}
	if call.TurnID == "" || call.TurnID != o.activeTurnID {
		return ErrTurnChanged
	}
	goal, err := o.client.ReadGoal(ctx, call.ThreadID)
	if err != nil {
		return err
	}
	if goal == nil || goal.ThreadID != call.ThreadID || strings.TrimSpace(goal.Objective) == "" {
		return errors.New("Codex provider did not confirm the exact native goal objective")
	}
	return action(goal.Objective)
}

// ReadGoalObjective captures the native objective at the registration
// boundary. A later settlement must retain this exact objective.
func (o *ManagedOwner) ReadGoalObjective(ctx context.Context, expectedGeneration, expectedThreadID string) (string, error) {
	if o == nil || o.client == nil || o.closing.Load() {
		return "", ErrClosed
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.closing.Load() {
		return "", ErrClosed
	}
	if expectedGeneration == "" {
		return "", ErrMissingOwnerGeneration
	}
	if expectedThreadID == "" {
		return "", ErrMissingThread
	}
	if expectedGeneration != o.ownerID || expectedThreadID != o.threadID {
		return "", ErrGenerationChanged
	}
	goal, err := o.client.ReadGoal(ctx, expectedThreadID)
	if err != nil {
		return "", err
	}
	if goal == nil || goal.ThreadID != expectedThreadID || strings.TrimSpace(goal.Objective) == "" {
		return "", errors.New("Codex provider did not confirm the exact native goal objective")
	}
	return goal.Objective, nil
}
