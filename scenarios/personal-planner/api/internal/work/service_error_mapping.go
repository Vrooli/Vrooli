package work

import (
	"errors"

	"connectrpc.com/connect"

	"personal-planner/internal/calendar"
)

func ToConnectError(err error) error {
	if err == nil {
		return nil
	}
	var invalid ErrInvalidWorkItem
	if errors.As(err, &invalid) {
		return connect.NewError(connect.CodeInvalidArgument, invalid)
	}
	var missing ErrWorkItemNotFound
	if errors.As(err, &missing) {
		return connect.NewError(connect.CodeNotFound, missing)
	}
	var conflict ErrCreateConflict
	if errors.As(err, &conflict) {
		return connect.NewError(connect.CodeAlreadyExists, conflict)
	}
	var placement ErrPlacement
	if errors.As(err, &placement) {
		if !placement.Refused() {
			return calendar.ToConnectError(placement.Cause)
		}
		return connect.NewError(connect.CodeFailedPrecondition, placement)
	}
	switch {
	case errors.Is(err, ErrRevisionConflict), errors.Is(err, ErrArchiveChanged):
		return connect.NewError(connect.CodeAborted, err)
	case errors.Is(err, ErrReadOnly):
		// Same code as every other refused edit of source-controlled work.
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, ErrNotApplicable), errors.Is(err, ErrUndoUnavailable), errors.Is(err, ErrCurrentFocus):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewError(connect.CodeInternal, err)
}

// Refused reports that Calendar declined the slot under its placement rules
// (capacity, readiness, session policy, demand), as opposed to failing.
func (e ErrPlacement) Refused() bool {
	return connect.CodeOf(calendar.ToConnectError(e.Cause)) != connect.CodeInternal
}
