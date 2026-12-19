package calendar

import (
	"errors"
	"fmt"

	"connectrpc.com/connect"
)

func ToConnectError(err error) error {
	var stored ErrInvalidCalendarData
	if errors.As(err, &stored) {
		return connect.NewError(connect.CodeDataLoss, stored)
	}
	var dependency ErrPlacementDependency
	if errors.As(err, &dependency) {
		return connect.NewError(connect.CodeFailedPrecondition, err)
	}

	var invalid ErrInvalidAllocation
	var missing ErrWorkItemNotFound
	if errors.As(err, &invalid) {
		return connect.NewError(connect.CodeInvalidArgument, err)
	}
	if errors.As(err, &missing) {
		return connect.NewError(connect.CodeNotFound, err)
	}
	var allocationMissing ErrAllocationNotFound
	if errors.As(err, &allocationMissing) {
		return connect.NewError(connect.CodeNotFound, err)
	}
	var routineMissing ErrRoutineNotFound
	var sourceMissing ErrSourceNotFound
	if errors.As(err, &routineMissing) || errors.As(err, &sourceMissing) {
		return connect.NewError(connect.CodeNotFound, err)
	}
	var sourceConflict ErrSourceRevisionConflict
	if errors.As(err, &sourceConflict) {
		return connect.NewError(connect.CodeAborted, err)
	}
	var routineConflict ErrRoutineRevisionConflict
	if errors.As(err, &routineConflict) {
		return connect.NewError(connect.CodeAborted, err)
	}
	var undoUnavailable ErrRoutineUndoUnavailable
	if errors.As(err, &undoUnavailable) {
		return connect.NewError(connect.CodeFailedPrecondition, err)
	}
	var undoMissing ErrRoutineUndoNotFound
	if errors.As(err, &undoMissing) {
		return connect.NewError(connect.CodeNotFound, err)
	}
	var conflict ErrAllocationConflict
	if errors.As(err, &conflict) {
		return connect.NewError(connect.CodeAlreadyExists, err)
	}
	var demand ErrDemandExceeded
	var workCompleted ErrCompletedWorkPlacement
	var allocationLocked ErrAllocationLocked
	var policy ErrSessionPolicy
	if errors.As(err, &demand) || errors.As(err, &workCompleted) || errors.As(err, &policy) || errors.As(err, &allocationLocked) {
		return connect.NewError(connect.CodeFailedPrecondition, err)
	}
	var changeConflict ErrAllocationRevisionConflict
	if errors.As(err, &changeConflict) {
		return connect.NewError(connect.CodeAborted, err)
	}
	var commandConflict ErrScheduleCommandConflict
	if errors.As(err, &commandConflict) {
		return connect.NewError(connect.CodeAlreadyExists, err)
	}
	var staleDemand ErrStaleProposalDemand
	var staleConstraints ErrStaleProposalConstraints
	var stalePolicy ErrStaleSessionPolicy
	if errors.As(err, &staleDemand) || errors.As(err, &staleConstraints) || errors.As(err, &stalePolicy) {
		return connect.NewError(connect.CodeAborted, err)
	}
	var revision ErrScheduleRevisionConflict
	if errors.As(err, &revision) {
		return connect.NewError(connect.CodeAborted, err)
	}
	var proposalMissing ErrProposalNotFound
	if errors.As(err, &proposalMissing) {
		return connect.NewError(connect.CodeNotFound, err)
	}
	var proposalNotFeasible ErrProposalNotFeasible
	if errors.As(err, &proposalNotFeasible) {
		return connect.NewError(connect.CodeFailedPrecondition, err)
	}
	var proposalApplied ErrProposalAlreadyApplied
	if errors.As(err, &proposalApplied) {
		return connect.NewError(connect.CodeAlreadyExists, err)
	}
	var ownerRequired ErrEventOwnerRequired
	if errors.As(err, &ownerRequired) {
		return connect.NewError(connect.CodeUnauthenticated, err)
	}
	var eventMissing ErrEventNotFound
	if errors.As(err, &eventMissing) {
		return connect.NewError(connect.CodeNotFound, err)
	}
	var eventRevision ErrEventRevisionConflict
	if errors.As(err, &eventRevision) {
		return connect.NewError(connect.CodeAborted, err)
	}
	var eventIdempotency ErrEventIdempotencyConflict
	if errors.As(err, &eventIdempotency) {
		return connect.NewError(connect.CodeAlreadyExists, err)
	}
	var eventIdentity ErrEventIdentityConflict
	if errors.As(err, &eventIdentity) {
		return connect.NewError(connect.CodeAlreadyExists, err)
	}
	return connect.NewError(connect.CodeInternal, fmt.Errorf("calendar: %w", err))
}
