package sessions

import (
	"errors"

	"web-console/internal/errorcontract"

	"connectrpc.com/connect"
)

// FailureContract is the stable, transport-neutral diagnosis shared by the
// lifecycle receipt, server log and Connect response metadata. Keep wording
// safe for the operator; the shared log stores cause type and Connect status,
// not the arbitrary cause message.
type FailureContract struct {
	ConnectCode connect.Code
	Code        string
	Message     string
	Retry       bool
}

var errLaunchDelivery = errors.New("The terminal could not accept the launch command. Check the session before trying again.")

// Only fixed, public restore-state reasons may cross the RPC boundary.
// Keep underlying ledger errors and filesystem details in the server log.
type recoveryRefusal string

func (r recoveryRefusal) Error() string { return string(r) }
func (r recoveryRefusal) Unwrap() error { return ErrFailedPrecondition }

func failureContract(err error, operation string, hasIdempotencyKey bool) FailureContract {
	canRetry := operationRetryable(operation)
	connectCode := connect.CodeInternal
	code := "internal_error"
	switch {
	case errors.Is(err, ErrInvalidArgument):
		connectCode, code = connect.CodeInvalidArgument, "invalid_argument"
	case errors.Is(err, ErrNotFound):
		connectCode, code = connect.CodeNotFound, "session_not_found"
	case errors.Is(err, ErrFailedPrecondition):
		connectCode, code = connect.CodeFailedPrecondition, "session_state_conflict"
	case errors.Is(err, ErrIdempotencyConflict):
		connectCode, code = connect.CodeAlreadyExists, "idempotency_conflict"
	case errors.Is(err, ErrResourceExhausted):
		connectCode, code = connect.CodeResourceExhausted, "resource_limit_reached"
	case errors.Is(err, ErrTargetUnavailable):
		connectCode, code = connect.CodeFailedPrecondition, "dependency_unavailable"
	case errors.Is(err, ErrTargetNotFound):
		connectCode, code = connect.CodeNotFound, "target_not_found"
	case errors.Is(err, ErrUnavailable), errors.Is(err, ErrRemoteUnavailable):
		connectCode, code = connect.CodeUnavailable, "dependency_unavailable"
	default:
		connectCode = connect.CodeOf(err)
		if connectCode == connect.CodeUnknown {
			connectCode = connect.CodeInternal
		}
		switch connectCode {
		case connect.CodeUnauthenticated:
			code = "unauthorized"
		case connect.CodePermissionDenied:
			code = "permission_denied"
		case connect.CodeInvalidArgument:
			code = "invalid_argument"
		case connect.CodeNotFound:
			code = "session_not_found"
		case connect.CodeFailedPrecondition:
			code = "session_state_conflict"
		case connect.CodeAlreadyExists:
			code = "idempotency_conflict"
		case connect.CodeResourceExhausted:
			code = "resource_limit_reached"
		case connect.CodeUnavailable, connect.CodeDeadlineExceeded, connect.CodeCanceled:
			code = "dependency_unavailable"
		}
	}
	definition, ok := errorcontract.Lookup(code)
	if !ok {
		definition, _ = errorcontract.Lookup("internal_error")
	}
	retry := canRetry && (code == "dependency_unavailable" || code == "internal_error") ||
		operation == "sessions.Create" && hasIdempotencyKey &&
			(errors.Is(err, ErrResourceExhausted) || errors.Is(err, ErrTargetUnavailable))
	// A failed write may have sent partial input. Never auto-replay it.
	if operation == "sessions.Create" && errors.Is(err, errLaunchDelivery) {
		definition.Message = errLaunchDelivery.Error()
		retry = false
	}
	var refusal recoveryRefusal
	if code == "session_state_conflict" && errors.As(err, &refusal) {
		definition.Message = refusal.Error()
	}
	return FailureContract{
		ConnectCode: connectCode,
		Code:        code,
		Message:     definition.Message,
		Retry:       retry,
	}
}

func operationRetryable(operation string) bool {
	switch operation {
	case "sessions.Archive", "sessions.Unarchive", "sessions.Delete", "sessions.Recover", "sessions.Reopen", "sessions.DismissRecoverable":
		return true // These actions use stable IDs or lifecycle receipts for safe replay.
	default:
		return false
	}
}
