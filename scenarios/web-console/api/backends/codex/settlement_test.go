package codex

import (
	"strings"
	"testing"
	"time"
)

func TestManagedOwnerReadTurnSettlementRequiresAllExactProviderEvidence(t *testing.T) {
	owner, wire := scriptedGoalOwner(t,
		`{"thread":{"id":"thread-1","turns":[{"id":"turn-7","status":"completed"}]}}`,
		`{"thread":{"id":"thread-1","status":{"type":"idle"}}}`,
		`{"goal":{"threadId":"thread-1","objective":"finish research","status":"paused"}}`,
	)
	owner.ownerID = "generation-1"

	receipt, err := owner.ReadTurnSettlement(t.Context(), "generation-1", "thread-1", "turn-7")
	if err != nil {
		t.Fatalf("read settlement: %v", err)
	}
	if receipt.OwnerGeneration != "generation-1" || receipt.ThreadID != "thread-1" || receipt.TurnID != "turn-7" ||
		receipt.TurnStatus != "completed" || receipt.ThreadStatus != "idle" || receipt.GoalObjective != "finish research" ||
		receipt.GoalStatus != "paused" || receipt.ObservedAt.IsZero() {
		t.Fatalf("settlement receipt = %+v", receipt)
	}
	for _, fragment := range []string{
		`"method":"thread/read"`, `"threadId":"thread-1"`, `"includeTurns":true`,
		`"includeTurns":false`, `"method":"thread/goal/get"`,
	} {
		if !strings.Contains(wire.String(), fragment) {
			t.Fatalf("settlement reads missing %s: %s", fragment, wire.String())
		}
	}
}

func TestManagedOwnerReadTurnSettlementRejectsChangedCoordinatesBeforeProviderRead(t *testing.T) {
	for _, tc := range []struct {
		name, generation, thread, turn string
		wantError                      error
	}{
		{"missing generation", "", "thread-1", "turn-7", ErrMissingOwnerGeneration},
		{"replacement generation", "generation-2", "thread-1", "turn-7", ErrGenerationChanged},
		{"foreign thread", "generation-1", "thread-2", "turn-7", ErrGenerationChanged},
		{"missing turn", "generation-1", "thread-1", "", ErrMissingTurn},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner, wire := scriptedGoalOwner(t)
			owner.ownerID = "generation-1"
			receipt, err := owner.ReadTurnSettlement(t.Context(), tc.generation, tc.thread, tc.turn)
			if err != tc.wantError || receipt != (TurnSettlementReceipt{}) {
				t.Fatalf("changed coordinates returned receipt %+v, err %v", receipt, err)
			}
			if wire.String() != "" {
				t.Fatalf("invalid coordinates reached provider: %s", wire.String())
			}
		})
	}
}

func TestManagedOwnerReadTurnSettlementRejectsMissingOrNonterminalTurn(t *testing.T) {
	for _, tc := range []struct {
		name, turns string
	}{
		{"turn absent", `[]`},
		{"different turn", `[{"id":"turn-8","status":"completed"}]`},
		{"still active", `[{"id":"turn-7","status":"inProgress"}]`},
		{"status omitted", `[{"id":"turn-7"}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner, wire := scriptedGoalOwner(t,
				`{"thread":{"id":"thread-1","turns":`+tc.turns+`}}`,
			)
			owner.ownerID = "generation-1"
			receipt, err := owner.ReadTurnSettlement(t.Context(), "generation-1", "thread-1", "turn-7")
			if err == nil || receipt != (TurnSettlementReceipt{}) {
				t.Fatalf("unproven turn returned receipt %+v, err %v", receipt, err)
			}
			if strings.Count(wire.String(), `"method":"thread/read"`) != 1 || strings.Contains(wire.String(), `"method":"thread/goal/get"`) {
				t.Fatalf("partial turn proof advanced to later reads: %s", wire.String())
			}
		})
	}
}

func TestManagedOwnerReadTurnSettlementRejectsForeignProviderThread(t *testing.T) {
	owner, _ := scriptedGoalOwner(t,
		`{"thread":{"id":"thread-2","turns":[{"id":"turn-7","status":"completed"}]}}`,
	)
	owner.ownerID = "generation-1"
	receipt, err := owner.ReadTurnSettlement(t.Context(), "generation-1", "thread-1", "turn-7")
	if err != ErrGenerationChanged || receipt != (TurnSettlementReceipt{}) {
		t.Fatalf("foreign provider thread returned receipt %+v, err %v", receipt, err)
	}
}

func TestManagedOwnerReadTurnSettlementRejectsNonIdleThreadOrUnpausedGoal(t *testing.T) {
	tests := []struct {
		name, status, goal string
	}{
		{"active thread", "active", `{"goal":{"threadId":"thread-1","objective":"finish","status":"paused"}}`},
		{"unavailable thread", "unavailable", `{"goal":{"threadId":"thread-1","objective":"finish","status":"paused"}}`},
		{"goal absent", "idle", `{"goal":null}`},
		{"goal missing", "idle", `{}`},
		{"goal objective missing", "idle", `{"goal":{"threadId":"thread-1","status":"paused"}}`},
		{"goal foreign thread", "idle", `{"goal":{"threadId":"thread-2","objective":"finish","status":"paused"}}`},
		{"goal active", "idle", `{"goal":{"threadId":"thread-1","objective":"finish","status":"active"}}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			owner, _ := scriptedGoalOwner(t,
				`{"thread":{"id":"thread-1","turns":[{"id":"turn-7","status":"completed"}]}}`,
				`{"thread":{"id":"thread-1","status":{"type":"`+tc.status+`"}}}`,
				tc.goal,
			)
			owner.ownerID = "generation-1"
			receipt, err := owner.ReadTurnSettlement(t.Context(), "generation-1", "thread-1", "turn-7")
			if err == nil || receipt != (TurnSettlementReceipt{}) {
				t.Fatalf("partial settlement returned receipt %+v, err %v", receipt, err)
			}
		})
	}
}

func TestManagedOwnerReadTurnSettlementRejectsRetiringOwner(t *testing.T) {
	owner, _ := scriptedGoalOwner(t)
	owner.ownerID = "generation-1"
	owner.BeginRetirement()
	receipt, err := owner.ReadTurnSettlement(t.Context(), "generation-1", "thread-1", "turn-7")
	if err == nil || receipt != (TurnSettlementReceipt{}) {
		t.Fatalf("retiring owner returned receipt %+v, err %v", receipt, err)
	}
	if err != ErrClosed {
		t.Fatalf("retiring owner error = %v, want %v", err, ErrClosed)
	}
	select {
	case <-owner.closeDone:
	case <-time.After(time.Second):
		t.Fatal("owner close did not finish")
	}
}
