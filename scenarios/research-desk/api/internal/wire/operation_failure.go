package wire

import (
	"errors"
	"net/http"
	"strings"
)

// FailureCause describes which owner should act after an operation fails.
type FailureCause string

const (
	OperatorDecision      FailureCause = "operator_decision"
	GrantRequired         FailureCause = "grant_required"
	OutsideScope          FailureCause = "outside_scope"
	AuthorityUnavailable  FailureCause = "authority_unavailable"
	CommissioningDisabled FailureCause = "commissioning_disabled"
	InfrastructureFailure FailureCause = "infrastructure_failure"
)

const (
	FailureCauseHeader = "Research-Desk-Failure-Cause"
	OperationHeader    = "Research-Desk-Operation"
	TargetHeader       = "Research-Desk-Target"
)

// SetFailureEvidence writes the same metadata for a rejected RPC and a
// retained asynchronous launch failure.
func SetFailureEvidence(header http.Header, cause, operation, target string) {
	if cause == "" {
		return
	}
	header.Set(FailureCauseHeader, cause)
	if operation != "" {
		header.Set(OperationHeader, operation)
	}
	if target != "" && !strings.ContainsAny(target, "\r\n\x00") {
		header.Set(TargetHeader, target)
	}
}

// OperationFailure carries the exact authorized or attempted operation and
// target. Its cause is independent of the display message.
type OperationFailure struct {
	Cause     FailureCause
	Operation string
	Target    string
	err       error
}

func (e *OperationFailure) Error() string { return e.err.Error() }
func (e *OperationFailure) Unwrap() error { return e.err }

func operationFailure(cause FailureCause, operation, target string, err error) error {
	return &OperationFailure{Cause: cause, Operation: operation, Target: target, err: err}
}

// AdmittedInfrastructureFailure labels a failed dependency after the Desk
// admitted the exact commission operation.
func AdmittedInfrastructureFailure(operation, id string, err error) error {
	return operationFailure(InfrastructureFailure, operation, "research-desk:commission/"+id, err)
}

func FailureOf(err error) FailureCause {
	var failure *OperationFailure
	if errors.As(err, &failure) {
		return failure.Cause
	}
	return ""
}
