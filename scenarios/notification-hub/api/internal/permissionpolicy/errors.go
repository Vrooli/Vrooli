package permissionpolicy

import (
	"errors"
	"fmt"
)

type ErrorKind string

const (
	ErrorInvalidPolicy      ErrorKind = "invalid_policy"
	ErrorInvalidCatalog     ErrorKind = "invalid_catalog"
	ErrorInvalidRequest     ErrorKind = "invalid_request"
	ErrorPersistence        ErrorKind = "persistence"
	ErrorCorruptState       ErrorKind = "corrupt_state"
	ErrorRevisionConflict   ErrorKind = "revision_conflict"
	ErrorForbidden          ErrorKind = "forbidden"
	ErrorPermissionDisabled ErrorKind = "permission_disabled"
	ErrorCooldownActive     ErrorKind = "cooldown_active"
	ErrorProposalNotFound   ErrorKind = "proposal_not_found"
	ErrorApprovalRequired   ErrorKind = "approval_required"
	ErrorProposalConflict   ErrorKind = "proposal_conflict"
)

// PolicyError keeps caller-facing categorization separate from storage and
// validation detail. Cause is for logs and diagnostics, not a wire message.
type PolicyError struct {
	Kind   ErrorKind
	Field  string
	Reason string
	Cause  error
}

func (e *PolicyError) Error() string {
	if e == nil {
		return ""
	}
	if e.Field != "" {
		return fmt.Sprintf("%s: %s", e.Field, e.Reason)
	}
	if e.Reason != "" {
		return e.Reason
	}
	return string(e.Kind)
}

func (e *PolicyError) Unwrap() error { return e.Cause }

func policyError(kind ErrorKind, field, reason string, cause error) error {
	return &PolicyError{Kind: kind, Field: field, Reason: reason, Cause: cause}
}

func IsKind(err error, kind ErrorKind) bool {
	var target *PolicyError
	return errors.As(err, &target) && target.Kind == kind
}
