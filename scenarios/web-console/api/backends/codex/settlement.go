package codex

import (
	"context"
	"errors"
	"strings"
	"time"
)

// TurnSettlementReceipt is positive provider evidence for one completed turn
// observed through one exact managed owner. A zero receipt is never evidence
// of settlement; callers must require both a nil error and these exact fields.
type TurnSettlementReceipt struct {
	OwnerGeneration string    `json:"owner_generation"`
	ThreadID        string    `json:"thread_id"`
	TurnID          string    `json:"turn_id"`
	TurnStatus      string    `json:"turn_status"`
	ThreadStatus    string    `json:"thread_status"`
	GoalObjective   string    `json:"goal_objective"`
	GoalStatus      string    `json:"goal_status"`
	ObservedAt      time.Time `json:"observed_at"`
}

// ReadTurnSettlement returns a receipt only when this live owner has the
// requested generation and thread, the provider reports the exact turn as
// completed, and a fresh native read reports the thread idle with its goal
// paused. It does not use cached turn notifications as proof.
func (o *ManagedOwner) ReadTurnSettlement(ctx context.Context, expectedGeneration, expectedThreadID, expectedTurnID string) (TurnSettlementReceipt, error) {
	if o == nil || o.client == nil || o.closing.Load() {
		return TurnSettlementReceipt{}, ErrClosed
	}
	if strings.TrimSpace(expectedGeneration) == "" {
		return TurnSettlementReceipt{}, ErrMissingOwnerGeneration
	}
	if strings.TrimSpace(expectedThreadID) == "" {
		return TurnSettlementReceipt{}, ErrMissingThread
	}
	if strings.TrimSpace(expectedTurnID) == "" {
		return TurnSettlementReceipt{}, ErrMissingTurn
	}

	// Serialize the evidence reads against this owner's prompt and goal
	// mutations. The provider remains authoritative for turn status and idle.
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.closing.Load() {
		return TurnSettlementReceipt{}, ErrClosed
	}
	if expectedGeneration != o.ownerID || expectedThreadID != o.threadID {
		return TurnSettlementReceipt{}, ErrGenerationChanged
	}
	if err := ctx.Err(); err != nil {
		return TurnSettlementReceipt{}, err
	}

	thread, err := o.client.ReadThread(ctx, expectedThreadID)
	if err != nil {
		return TurnSettlementReceipt{}, err
	}
	if thread.Thread.ID != expectedThreadID {
		return TurnSettlementReceipt{}, ErrGenerationChanged
	}
	completed := false
	for _, turn := range thread.Thread.Turns {
		if turn.ID == expectedTurnID {
			completed = turn.Status == "completed"
			break
		}
	}
	if !completed {
		return TurnSettlementReceipt{}, errors.New("Codex provider did not confirm the exact turn completed")
	}

	state := ReadNativeThreadState(ctx, o.client, expectedThreadID)
	if o.closing.Load() {
		return TurnSettlementReceipt{}, ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return TurnSettlementReceipt{}, err
	}
	if state.ThreadID != expectedThreadID || state.Status != "idle" {
		return TurnSettlementReceipt{}, errors.New("Codex provider did not confirm the exact thread is idle")
	}
	if !state.GoalAvailable || state.Goal == nil || state.Goal.ThreadID != expectedThreadID ||
		strings.TrimSpace(state.Goal.Objective) == "" || state.Goal.Status != "paused" {
		return TurnSettlementReceipt{}, errors.New("Codex provider did not confirm the exact thread goal is paused")
	}

	return TurnSettlementReceipt{
		OwnerGeneration: expectedGeneration,
		ThreadID:        expectedThreadID,
		TurnID:          expectedTurnID,
		TurnStatus:      "completed",
		ThreadStatus:    "idle",
		GoalObjective:   state.Goal.Objective,
		GoalStatus:      "paused",
		ObservedAt:      time.Now().UTC(),
	}, nil
}
