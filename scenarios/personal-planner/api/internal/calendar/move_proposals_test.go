package calendar

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestAllocationMoveProposalPreviewApplyUndoAndIdempotentRetry(t *testing.T) {
	_, service, _ := setupScheduleTest(t)
	ctx := context.Background()
	accepted, err := service.Create(ctx, CreateInput{WorkItemID: "work-1", LocalDate: tuesday, StartMinutes: 540, DurationMinutes: 30})
	if err != nil {
		t.Fatal(err)
	}
	proposal, err := service.PreviewMove(ctx, PreviewMoveInput{AllocationID: accepted.ID, ExpectedRevision: accepted.Revision, LocalDate: wednesday, StartMinutes: 600})
	if err != nil {
		t.Fatal(err)
	}
	if proposal.State != "feasible" || proposal.Before.LocalDate != tuesday || proposal.After.LocalDate != wednesday {
		t.Fatalf("preview = %+v", proposal)
	}
	day, err := service.ListToday(ctx, tuesday)
	if err != nil || len(day.Allocations) != 1 || day.Allocations[0].LocalDate != tuesday {
		t.Fatalf("preview changed accepted placement: %+v %v", day, err)
	}

	apply := ApplyMoveInput{ProposalID: proposal.ID, ExpectedScheduleRevision: proposal.BaseRevision, IdempotencyKey: "apply-move-1"}
	moved, err := service.ApplyMove(ctx, apply)
	if err != nil || moved.LocalDate != wednesday || moved.StartMinutes != 600 || moved.Revision != accepted.Revision+1 {
		t.Fatalf("apply = %+v, %v", moved, err)
	}
	retry, err := service.ApplyMove(ctx, apply)
	if err != nil || retry != moved {
		t.Fatalf("apply retry = %+v, %v", retry, err)
	}

	undo := UndoMoveInput{ProposalID: proposal.ID, IdempotencyKey: "undo-move-1"}
	restored, err := service.UndoMove(ctx, undo)
	if err != nil || !restored.Restored || restored.Allocation == nil || restored.Allocation.LocalDate != tuesday || restored.Allocation.StartMinutes != 540 {
		t.Fatalf("undo = %+v, %v", restored, err)
	}
	undoRetry, err := service.UndoMove(ctx, undo)
	if err != nil || !reflect.DeepEqual(undoRetry, restored) {
		t.Fatalf("undo retry = %+v, %v", undoRetry, err)
	}
}

func TestAllocationMoveApplyRejectsAChangedScheduleAndUndoReturnsReversePreview(t *testing.T) {
	_, service, _ := setupScheduleTest(t)
	ctx := context.Background()
	lockedAccepted, err := service.Create(ctx, CreateInput{WorkItemID: "work-1", LocalDate: tuesday, StartMinutes: 540, DurationMinutes: 30})
	if err != nil {
		t.Fatal(err)
	}
	lockValue := true
	locked, err := service.ChangeAllocation(ctx, ChangeAllocationInput{AllocationID: lockedAccepted.ID, ExpectedRevision: lockedAccepted.Revision, IdempotencyKey: "lock-before-stale-move", SetLocked: &lockValue})
	if err != nil || len(locked) != 1 || !locked[0].Locked {
		t.Fatalf("lock accepted allocation = %+v, %v", locked, err)
	}
	lockedAccepted = locked[0]
	accepted, err := service.Create(ctx, CreateInput{WorkItemID: "work-2", LocalDate: tuesday, StartMinutes: 600, DurationMinutes: 20})
	if err != nil {
		t.Fatal(err)
	}
	proposal, err := service.PreviewMove(ctx, PreviewMoveInput{AllocationID: accepted.ID, ExpectedRevision: accepted.Revision, LocalDate: wednesday, StartMinutes: 600})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Create(ctx, CreateInput{WorkItemID: "work-2", LocalDate: tuesday, StartMinutes: 660, DurationMinutes: 10}); err != nil {
		t.Fatal(err)
	}
	beforeRejectedApply, err := service.ListRange(ctx, tuesday, wednesday)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.ApplyMove(ctx, ApplyMoveInput{ProposalID: proposal.ID, ExpectedScheduleRevision: proposal.BaseRevision, IdempotencyKey: "stale-move"}); !errors.As(err, new(ErrScheduleRevisionConflict)) {
		t.Fatalf("stale proposal apply error = %v", err)
	}
	afterRejectedApply, err := service.ListRange(ctx, tuesday, wednesday)
	if err != nil || !reflect.DeepEqual(afterRejectedApply.Allocations, beforeRejectedApply.Allocations) {
		t.Fatalf("rejected stale proposal changed accepted allocations: before=%+v after=%+v err=%v", beforeRejectedApply.Allocations, afterRejectedApply.Allocations, err)
	}
	if len(afterRejectedApply.Allocations) != 3 {
		t.Fatalf("rejected stale proposal created an allocation: %+v", afterRejectedApply.Allocations)
	}
	lockedUnchanged := false
	targetUnchanged := false
	for _, allocation := range afterRejectedApply.Allocations {
		if allocation.ID == lockedAccepted.ID {
			lockedUnchanged = allocation.LocalDate == lockedAccepted.LocalDate && allocation.StartMinutes == lockedAccepted.StartMinutes && allocation.Revision == lockedAccepted.Revision && allocation.Locked
		}
		if allocation.ID == accepted.ID {
			targetUnchanged = allocation.LocalDate == accepted.LocalDate && allocation.StartMinutes == accepted.StartMinutes && allocation.Revision == accepted.Revision
		}
	}
	if !lockedUnchanged {
		t.Fatalf("rejected stale proposal changed accepted locked work: %+v", afterRejectedApply.Allocations)
	}
	if !targetUnchanged {
		t.Fatalf("rejected stale proposal moved its selected allocation: %+v", afterRejectedApply.Allocations)
	}

	proposal, err = service.PreviewMove(ctx, PreviewMoveInput{AllocationID: accepted.ID, ExpectedRevision: accepted.Revision, LocalDate: wednesday, StartMinutes: 600})
	if err != nil {
		t.Fatal(err)
	}
	moved, err := service.ApplyMove(ctx, ApplyMoveInput{ProposalID: proposal.ID, ExpectedScheduleRevision: proposal.BaseRevision, IdempotencyKey: "apply-move-2"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Create(ctx, CreateInput{WorkItemID: "work-2", LocalDate: tuesday, StartMinutes: 600, DurationMinutes: 10}); err != nil {
		t.Fatal(err)
	}
	undone, err := service.UndoMove(ctx, UndoMoveInput{ProposalID: proposal.ID, IdempotencyKey: "review-reverse-move"})
	if err != nil || undone.Restored || undone.ReversePreview == nil || undone.ReversePreview.LocalDate != tuesday {
		t.Fatalf("blocked reverse move = %+v, %v", undone, err)
	}
	current, err := service.ListRange(ctx, wednesday, wednesday)
	if err != nil || len(current.Allocations) != 1 || current.Allocations[0].ID != moved.ID || current.Allocations[0].LocalDate != wednesday {
		t.Fatalf("reverse preview mutated the current allocation: %+v %v", current, err)
	}
}

