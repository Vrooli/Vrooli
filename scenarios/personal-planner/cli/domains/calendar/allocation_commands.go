package calendar

import (
	"context"
	"fmt"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"
	"google.golang.org/protobuf/encoding/protojson"
)

func (h *handlers) assignDayCall(c cliapp.OperationContext) (*v.CreateAllocationResponse, error) {
	duration, err := parseInt32Flag(c, "duration-minutes")
	if err != nil {
		return nil, err
	}
	in := &v.CreateAllocationRequest{WorkItemId: c.Flag("work-item-id"), LocalDate: c.Flag("date"), DurationMinutes: duration, Dated: true, IdempotencyKey: c.Flag("idempotency-key")}
	result, err := h.client.CreateAllocation(context.Background(), connect.NewRequest(in))
	if err != nil {
		return nil, cliapp.WrapAPIError("assign work to a date", err, nil)
	}
	return result.Msg, nil
}

func (h *handlers) assignDayReport(_ cliapp.OperationContext, out *v.CreateAllocationResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: allocationLines([]*v.Allocation{out.Allocation})}
}

func allocationLines(allocations []*v.Allocation) []string {
	var lines []string
	for _, a := range allocations {
		when := a.LocalDate
		if !a.Dated {
			when += fmt.Sprintf(" at %02d:%02d", a.StartMinutes/60, a.StartMinutes%60)
		}
		state := a.State
		if a.Locked {
			state += " (locked)"
		}
		lines = append(lines, fmt.Sprintf("%s %q on %s, %dm (%s, revision %d).", state, a.Title, when, a.DurationMinutes, a.Id, a.Revision))
	}
	return lines
}

func changeAllocationRequest(c cliapp.OperationContext) (*v.ChangeAllocationRequest, error) {
	revision, err := parseInt64Flag(c, "revision")
	if err != nil {
		return nil, err
	}
	in := &v.ChangeAllocationRequest{AllocationId: c.Flag("allocation-id"), ExpectedRevision: revision, IdempotencyKey: c.Flag("idempotency-key")}
	move, split, cancel, lock := c.Flag("move-json"), c.Flag("split-json"), c.Flag("cancel-json"), c.Flag("lock-json")
	switch {
	case move != "" && split == "" && cancel == "" && lock == "":
		value := &v.MoveAllocation{}
		if err := protojson.Unmarshal([]byte(move), value); err != nil {
			return nil, fmt.Errorf("move-json: %w", err)
		}
		in.Change = &v.ChangeAllocationRequest_Move{Move: value}
	case split != "" && move == "" && cancel == "" && lock == "":
		value := &v.SplitAllocation{}
		if err := protojson.Unmarshal([]byte(split), value); err != nil {
			return nil, fmt.Errorf("split-json: %w", err)
		}
		in.Change = &v.ChangeAllocationRequest_Split{Split: value}
	case cancel != "" && move == "" && split == "" && lock == "":
		value := &v.CancelAllocation{}
		if err := protojson.Unmarshal([]byte(cancel), value); err != nil {
			return nil, fmt.Errorf("cancel-json: %w", err)
		}
		in.Change = &v.ChangeAllocationRequest_Cancel{Cancel: value}
	case lock != "" && move == "" && split == "" && cancel == "":
		value := &v.SetAllocationLock{}
		if err := protojson.Unmarshal([]byte(lock), value); err != nil {
			return nil, fmt.Errorf("lock-json: %w", err)
		}
		in.Change = &v.ChangeAllocationRequest_SetLock{SetLock: value}
	default:
		return nil, fmt.Errorf("choose one of --move-json, --split-json, --cancel-json or --lock-json")
	}
	return in, nil
}

func (h *handlers) changeAllocationCall(c cliapp.OperationContext) (*v.ChangeAllocationResponse, error) {
	in, err := changeAllocationRequest(c)
	if err != nil {
		return nil, err
	}
	result, err := h.client.ChangeAllocation(context.Background(), connect.NewRequest(in))
	if err != nil {
		return nil, cliapp.WrapAPIError("change accepted allocation", err, nil)
	}
	return result.Msg, nil
}

func (h *handlers) changeAllocationReport(_ cliapp.OperationContext, out *v.ChangeAllocationResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: allocationLines(out.Allocations)}
}

func (h *handlers) undoProposalCall(c cliapp.OperationContext) (*v.UndoProposalResponse, error) {
	in := &v.UndoProposalRequest{ProposalId: c.Flag("proposal-id"), IdempotencyKey: c.Flag("idempotency-key")}
	result, err := h.client.UndoProposal(context.Background(), connect.NewRequest(in))
	if err != nil {
		return nil, cliapp.WrapAPIError("undo accepted proposal", err, nil)
	}
	return result.Msg, nil
}
func (h *handlers) undoProposalReport(_ cliapp.OperationContext, out *v.UndoProposalResponse) cliapp.MutationReport {
	if len(out.ReversePreview) > 0 {
		return cliapp.MutationReport{Result: append([]string{"Later edits prevent direct undo. Review the current allocations before canceling them."}, allocationLines(out.ReversePreview)...)}
	}
	return cliapp.MutationReport{Result: allocationLines(out.Allocations)}
}
