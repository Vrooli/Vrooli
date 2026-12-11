package focus

import (
	"errors"

	"connectrpc.com/connect"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/focus"
)

func ToConnectError(err error) error {
	if err == nil {
		return nil
	}
	var overlap ErrActualOverlap
	if errors.As(err, &overlap) {
		result := connect.NewError(connect.CodeFailedPrecondition, overlap)
		payload := &v.FocusActualOverlap{}
		for _, session := range overlap.Sessions {
			payload.Sessions = append(payload.Sessions, &v.FocusOverlapCandidate{SessionId: session.SessionID, Revision: session.Revision})
		}
		if detail, err := connect.NewErrorDetail(payload); err == nil {
			result.AddDetail(detail)
		}
		return result
	}
	var actualMissing ErrActualNotFound
	if errors.As(err, &actualMissing) {
		return connect.NewError(connect.CodeNotFound, actualMissing)
	}

	var invalid ErrInvalidFocus
	if errors.As(err, &invalid) {
		return connect.NewError(connect.CodeInvalidArgument, invalid)
	}
	var missing ErrSessionNotFound
	if errors.As(err, &missing) {
		return connect.NewError(connect.CodeNotFound, missing)
	}
	var transition ErrInvalidTransition
	if errors.As(err, &transition) {
		return connect.NewError(connect.CodeFailedPrecondition, transition)
	}
	var conflict ErrSessionConflict
	if errors.As(err, &conflict) {
		return connect.NewError(connect.CodeAlreadyExists, conflict)
	}
	var revision ErrRevisionConflict
	if errors.As(err, &revision) {
		return connect.NewError(connect.CodeAborted, revision)
	}
	return connect.NewError(connect.CodeInternal, err)
}
