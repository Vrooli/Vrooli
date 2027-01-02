// Package types provides shared types for workspace sandboxes.
// This file contains domain error types that represent business-level failures.
package types

import (
	"fmt"
	"net/http"
)

// --- Domain Error Interface ---

// DomainError represents an error that has business meaning and can be
// mapped to an HTTP status code. This interface enables consistent
// error handling across the API.
type DomainError interface {
	error
	// HTTPStatus returns the appropriate HTTP status code for this error.
	HTTPStatus() int
	// IsRetryable indicates if the operation could succeed on retry.
	IsRetryable() bool
}

// --- Concrete Domain Errors ---

// NotFoundError indicates a requested resource was not found.
type NotFoundError struct {
	Resource string // e.g., "sandbox", "file"
	ID       string
}

func (e *NotFoundError) Error() string {
	if e.Resource != "" {
		return fmt.Sprintf("%s not found: %s. Verify the ID is correct and the %s hasn't been deleted.", e.Resource, e.ID, e.Resource)
	}
	return fmt.Sprintf("resource not found: %s. Verify the ID is correct.", e.ID)
}

func (e *NotFoundError) HTTPStatus() int {
	return http.StatusNotFound
}

func (e *NotFoundError) IsRetryable() bool {
	return false
}

// Hint returns actionable guidance for resolving this error.
func (e *NotFoundError) Hint() string {
	return "Use GET /api/v1/sandboxes to list available sandboxes and their IDs."
}

// NewNotFoundError creates a NotFoundError for a sandbox.
func NewNotFoundError(id string) *NotFoundError {
	return &NotFoundError{Resource: "sandbox", ID: id}
}

// ScopeConflictError indicates a scope path conflict with existing sandboxes.
type ScopeConflictError struct {
	Conflicts []PathConflict
}

func (e *ScopeConflictError) Error() string {
	if len(e.Conflicts) == 1 {
		c := e.Conflicts[0]
		return fmt.Sprintf("scope conflict: path overlaps with sandbox %s (scope: %s). Sandboxes cannot have overlapping paths.", c.ExistingID, c.ExistingScope)
	}
	return fmt.Sprintf("scope conflicts with %d existing sandboxes. Sandboxes cannot have overlapping paths.", len(e.Conflicts))
}

func (e *ScopeConflictError) HTTPStatus() int {
	return http.StatusConflict
}

func (e *ScopeConflictError) IsRetryable() bool {
	return false // Conflicts are deterministic
}

// Hint returns actionable guidance for resolving this error.
func (e *ScopeConflictError) Hint() string {
	return "Either delete or stop the conflicting sandbox, or choose a non-overlapping scope path."
}

// Details returns structured information about the conflicts for API responses.
func (e *ScopeConflictError) Details() map[string]interface{} {
	conflicts := make([]map[string]interface{}, len(e.Conflicts))
	for i, c := range e.Conflicts {
		conflicts[i] = map[string]interface{}{
			"sandboxId":    c.ExistingID,
			"scope":        c.ExistingScope,
			"conflictType": string(c.ConflictType),
		}
	}
	return map[string]interface{}{
		"conflicts": conflicts,
	}
}

// ValidationError indicates input validation failed.
type ValidationError struct {
	Field   string
	Message string
	Hint    string // Optional hint for resolution
}

func (e *ValidationError) Error() string {
	if e.Field != "" {
		return fmt.Sprintf("validation error for '%s': %s", e.Field, e.Message)
	}
	return fmt.Sprintf("validation error: %s", e.Message)
}

func (e *ValidationError) HTTPStatus() int {
	return http.StatusBadRequest
}

func (e *ValidationError) IsRetryable() bool {
	return false
}

// GetHint returns actionable guidance for resolving this error.
func (e *ValidationError) GetHint() string {
	if e.Hint != "" {
		return e.Hint
	}
	return "Check the API documentation for valid field values and formats."
}

// NewValidationError creates a ValidationError.
func NewValidationError(field, message string) *ValidationError {
	return &ValidationError{Field: field, Message: message}
}

// NewValidationErrorWithHint creates a ValidationError with a resolution hint.
func NewValidationErrorWithHint(field, message, hint string) *ValidationError {
	return &ValidationError{Field: field, Message: message, Hint: hint}
}

// StateError indicates an operation was attempted in an invalid state.
// This wraps InvalidTransitionError for HTTP response purposes.
type StateError struct {
	Message       string
	Wrapped       error
	CurrentStatus Status
	Operation     string
}

func (e *StateError) Error() string {
	return e.Message
}

func (e *StateError) HTTPStatus() int {
	return http.StatusConflict
}

func (e *StateError) IsRetryable() bool {
	return false
}

func (e *StateError) Unwrap() error {
	return e.Wrapped
}

// Hint returns actionable guidance for resolving this error.
func (e *StateError) Hint() string {
	switch e.CurrentStatus {
	case StatusDeleted:
		return "This sandbox has been deleted and cannot be modified."
	case StatusApproved:
		return "This sandbox has already been approved. Create a new sandbox to make additional changes."
	case StatusRejected:
		return "This sandbox has been rejected. Create a new sandbox to try again."
	case StatusError:
		return "This sandbox is in an error state. Delete it and create a new one."
	default:
		return "Check the sandbox status with GET /api/v1/sandboxes/{id} and review valid state transitions."
	}
}

// NewStateError creates a StateError from an InvalidTransitionError.
func NewStateError(err *InvalidTransitionError) *StateError {
	return &StateError{
		Message:       err.Error(),
		Wrapped:       err,
		CurrentStatus: err.Current,
		Operation:     string(err.Attempted),
	}
}

// DriverError indicates an error from the filesystem driver.
type DriverError struct {
	Operation string // e.g., "mount", "unmount", "cleanup"
	Message   string
	Wrapped   error
}

func (e *DriverError) Error() string {
	if e.Operation != "" {
		return fmt.Sprintf("driver %s failed: %s", e.Operation, e.Message)
	}
	return fmt.Sprintf("driver error: %s", e.Message)
}

func (e *DriverError) HTTPStatus() int {
	return http.StatusInternalServerError
}

func (e *DriverError) IsRetryable() bool {
	return true // Driver operations might succeed on retry
}

func (e *DriverError) Unwrap() error {
	return e.Wrapped
}

// Hint returns actionable guidance for resolving this error.
func (e *DriverError) Hint() string {
	switch e.Operation {
	case "mount":
		return "Check that overlayfs/fuse-overlayfs is available and the user has appropriate permissions. Check GET /api/v1/driver/info for driver status."
	case "unmount":
		return "Ensure no processes are using the sandbox workspace. The sandbox may need to be forcefully cleaned up."
	case "cleanup":
		return "The sandbox directories may need manual cleanup. Check the server logs for the specific path."
	default:
		return "Check the server logs for detailed error information. This operation may succeed on retry."
	}
}

// NewDriverError creates a DriverError.
func NewDriverError(operation string, err error) *DriverError {
	return &DriverError{
		Operation: operation,
		Message:   err.Error(),
		Wrapped:   err,
	}
}

// IsolationProfileNotFoundError indicates the requested isolation profile
// could not be loaded from the profile store. The only realistic trigger
// is a typo in the request — the builtin profiles ("full", "vrooli-aware")
// are guaranteed by DefaultProfiles().
type IsolationProfileNotFoundError struct {
	ProfileID string
}

func (e *IsolationProfileNotFoundError) Error() string {
	return fmt.Sprintf("isolation profile not found: %q. Use a builtin profile or define a custom one.", e.ProfileID)
}

func (e *IsolationProfileNotFoundError) HTTPStatus() int   { return http.StatusBadRequest }
func (e *IsolationProfileNotFoundError) IsRetryable() bool { return false }

// Hint returns actionable guidance for resolving this error.
func (e *IsolationProfileNotFoundError) Hint() string {
	return "Use a builtin profile ('full' or 'vrooli-aware'), or list profiles via GET /api/v1/profiles."
}

// Details returns structured information for API responses.
func (e *IsolationProfileNotFoundError) Details() map[string]interface{} {
	return map[string]interface{}{"profileId": e.ProfileID}
}

// NewIsolationProfileNotFoundError creates an IsolationProfileNotFoundError.
func NewIsolationProfileNotFoundError(profileID string) *IsolationProfileNotFoundError {
	return &IsolationProfileNotFoundError{ProfileID: profileID}
}

// ExecutionModeUnavailableError means the caller requested protected
// execution but the selected driver/host cannot provide it. Copying a
// workspace is intentionally not accepted as a protected-mode substitute.
type ExecutionModeUnavailableError struct {
	Mode   string
	Driver string
	Reason string
}

func (e *ExecutionModeUnavailableError) Error() string {
	return fmt.Sprintf("execution mode %q is unavailable for driver %q: %s", e.Mode, e.Driver, e.Reason)
}

func (e *ExecutionModeUnavailableError) HTTPStatus() int   { return http.StatusConflict }
func (e *ExecutionModeUnavailableError) IsRetryable() bool { return true }
func (e *ExecutionModeUnavailableError) Code() string      { return "EXECUTION_MODE_UNAVAILABLE" }
func (e *ExecutionModeUnavailableError) Hint() string {
	return "Request tracking mode for copy-only execution, or select a driver and host that provide the requested protected containment."
}

func (e *ExecutionModeUnavailableError) Details() map[string]interface{} {
	return map[string]interface{}{"mode": e.Mode, "driver": e.Driver, "reason": e.Reason}
}

// --- Idempotency and Concurrency Errors ---

// ConcurrentModificationError indicates an update conflicted with a concurrent change.
// This occurs when optimistic locking detects a version mismatch.
type ConcurrentModificationError struct {
	Resource        string
	ID              string
	ExpectedVersion int64
	ActualVersion   int64
}

func (e *ConcurrentModificationError) Error() string {
	return fmt.Sprintf("%s %s was modified by another operation (expected version %d, found %d). Re-fetch and retry.",
		e.Resource, e.ID, e.ExpectedVersion, e.ActualVersion)
}

func (e *ConcurrentModificationError) HTTPStatus() int {
	return http.StatusConflict
}

func (e *ConcurrentModificationError) IsRetryable() bool {
	return true // Can retry after re-fetching the current state
}

// Hint returns actionable guidance for resolving this error.
func (e *ConcurrentModificationError) Hint() string {
	return "Fetch the latest sandbox state with GET /api/v1/sandboxes/{id}, then retry your operation with the current version."
}

// NewConcurrentModificationError creates a ConcurrentModificationError.
func NewConcurrentModificationError(id string, expected, actual int64) *ConcurrentModificationError {
	return &ConcurrentModificationError{
		Resource:        "sandbox",
		ID:              id,
		ExpectedVersion: expected,
		ActualVersion:   actual,
	}
}

// AlreadyExistsError indicates a duplicate resource creation was attempted.
// Sandbox create retries with mismatched task identity use the redacted
// IdempotencyIdentityConflictError below instead.
type AlreadyExistsError struct {
	Resource       string
	IdempotencyKey string
	ExistingID     string
}

// IdempotencyIdentityConflictError indicates that an idempotency key was
// reused for a sandbox with a different owner or workspace identity. It
// intentionally omits the existing sandbox ID so a conflicting caller cannot
// learn another task's resource ID from a retry response.
type IdempotencyIdentityConflictError struct{}

func (e *IdempotencyIdentityConflictError) Error() string {
	return "sandbox idempotency key was already used with a different owner or workspace identity"
}

func (e *IdempotencyIdentityConflictError) HTTPStatus() int { return http.StatusConflict }

func (e *IdempotencyIdentityConflictError) IsRetryable() bool { return false }

func (e *IdempotencyIdentityConflictError) Hint() string {
	return "Repeat the original owner and workspace scope, or use a new idempotency key for a different task."
}

func (e *AlreadyExistsError) Error() string {
	return fmt.Sprintf("%s already exists with idempotency key '%s' (existing ID: %s). Cannot create duplicate with same key but different parameters.",
		e.Resource, e.IdempotencyKey, e.ExistingID)
}

func (e *AlreadyExistsError) HTTPStatus() int {
	return http.StatusConflict
}

func (e *AlreadyExistsError) IsRetryable() bool {
	return false // Idempotency key conflict is deterministic
}

// Hint returns actionable guidance for resolving this error.
func (e *AlreadyExistsError) Hint() string {
	return fmt.Sprintf("Use the existing sandbox %s, or generate a new idempotency key for a new sandbox.", e.ExistingID)
}

// NewAlreadyExistsError creates an AlreadyExistsError.
func NewAlreadyExistsError(idempotencyKey, existingID string) *AlreadyExistsError {
	return &AlreadyExistsError{
		Resource:       "sandbox",
		IdempotencyKey: idempotencyKey,
		ExistingID:     existingID,
	}
}

// IdempotentSuccessResult represents the result of an idempotent operation
// that was already completed. The WasNoOp field indicates whether this was
// a replay of an already-completed operation.
type IdempotentSuccessResult struct {
	WasNoOp       bool   `json:"wasNoOp"`
	Message       string `json:"message,omitempty"`
	PriorResultID string `json:"priorResultId,omitempty"` // ID of the result from the original operation
}

// --- Conflict Detection Errors (OT-P2-002) ---

// RepoChangedError indicates the canonical repository has changed since sandbox creation.
// This is detected when the current commit hash differs from BaseCommitHash.
type RepoChangedError struct {
	SandboxID      string
	BaseCommitHash string // Commit hash at sandbox creation
	CurrentHash    string // Current commit hash in canonical repo
	AffectedFiles  []string
}

func (e *RepoChangedError) Error() string {
	return fmt.Sprintf("canonical repository has changed since sandbox %s was created (base: %s, current: %s). Patch application may fail or produce unexpected results.",
		e.SandboxID, truncateHash(e.BaseCommitHash), truncateHash(e.CurrentHash))
}

func (e *RepoChangedError) HTTPStatus() int {
	return http.StatusConflict
}

func (e *RepoChangedError) IsRetryable() bool {
	return false // Requires manual intervention or sandbox recreation
}

// Hint returns actionable guidance for resolving this error.
func (e *RepoChangedError) Hint() string {
	return "The canonical repository has new commits since this sandbox was created. Options: " +
		"(1) Review and force-apply the patch if changes don't overlap, " +
		"(2) Regenerate the diff against the current state, " +
		"(3) Create a new sandbox from the current repo state and re-apply your changes."
}

// HasAffectedFiles returns true if specific files are known to be affected by the conflict.
func (e *RepoChangedError) HasAffectedFiles() bool {
	return len(e.AffectedFiles) > 0
}

// NewRepoChangedError creates a RepoChangedError.
func NewRepoChangedError(sandboxID, baseHash, currentHash string) *RepoChangedError {
	return &RepoChangedError{
		SandboxID:      sandboxID,
		BaseCommitHash: baseHash,
		CurrentHash:    currentHash,
	}
}

// NewRepoChangedErrorWithFiles creates a RepoChangedError with affected file information.
func NewRepoChangedErrorWithFiles(sandboxID, baseHash, currentHash string, files []string) *RepoChangedError {
	return &RepoChangedError{
		SandboxID:      sandboxID,
		BaseCommitHash: baseHash,
		CurrentHash:    currentHash,
		AffectedFiles:  files,
	}
}

// PatchConflictError indicates patch application failed due to conflicts.
type PatchConflictError struct {
	SandboxID       string
	ConflictingFile string
	RejectFile      string // Path to .rej file if generated
	Details         string
}

func (e *PatchConflictError) Error() string {
	if e.ConflictingFile != "" {
		return fmt.Sprintf("patch conflict in file '%s' for sandbox %s: %s", e.ConflictingFile, e.SandboxID, e.Details)
	}
	return fmt.Sprintf("patch conflict for sandbox %s: %s", e.SandboxID, e.Details)
}

func (e *PatchConflictError) HTTPStatus() int {
	return http.StatusConflict
}

func (e *PatchConflictError) IsRetryable() bool {
	return false // Requires manual resolution
}

// Hint returns actionable guidance for resolving this error.
func (e *PatchConflictError) Hint() string {
	if e.RejectFile != "" {
		return fmt.Sprintf("The patch could not be applied cleanly. Review the reject file at %s to see what couldn't be applied. "+
			"Options: (1) Manually resolve conflicts and retry, (2) Create a new sandbox with the latest repo state.", e.RejectFile)
	}
	return "The patch could not be applied cleanly. Create a new sandbox with the latest repo state and re-apply your changes."
}

// NewPatchConflictError creates a PatchConflictError.
func NewPatchConflictError(sandboxID, details string) *PatchConflictError {
	return &PatchConflictError{
		SandboxID: sandboxID,
		Details:   details,
	}
}

// NewPatchConflictErrorForFile creates a PatchConflictError for a specific file.
func NewPatchConflictErrorForFile(sandboxID, file, rejectFile, details string) *PatchConflictError {
	return &PatchConflictError{
		SandboxID:       sandboxID,
		ConflictingFile: file,
		RejectFile:      rejectFile,
		Details:         details,
	}
}

// UndoRefusedError says why an approved change was not put back. Nothing was
// written when it is returned.
type UndoRefusedError struct {
	Reason       string
	ChangedFiles []string
}

func (e *UndoRefusedError) Error() string { return e.Reason }

func (e *UndoRefusedError) HTTPStatus() int { return http.StatusConflict }

func (e *UndoRefusedError) IsRetryable() bool { return false }

// Code is the stable name callers match on.
func (e *UndoRefusedError) Code() string { return "UNDO_REFUSED" }

// Hint returns actionable guidance for resolving this error.
func (e *UndoRefusedError) Hint() string {
	if len(e.ChangedFiles) > 0 {
		return "Put the named files back to how the approval left them, or undo the change by hand from the archived diff."
	}
	return "The archived diff, when there is one, shows what the approval changed."
}

// Details names the files for API responses.
func (e *UndoRefusedError) Details() map[string]interface{} {
	return map[string]interface{}{"changedFiles": append([]string{}, e.ChangedFiles...)}
}

// truncateHash returns a shortened version of a git hash for display.
func truncateHash(hash string) string {
	if len(hash) > 8 {
		return hash[:8]
	}
	return hash
}

// --- Home Overlay Errors ---

// HomeOverlayUnavailableError indicates the driver tried to mount a
// per-sandbox $HOME overlay and failed (mount syscall errored, post-mount
// verification failed, or the layout was invalid). Surfaces internally so
// the driver can record HomeOverlayState=Absent on the sandbox; never
// returned to callers as a 5xx — it becomes HomeOverlayRequiredError at
// exec time when the requested profile needs the overlay.
//
// DOC: home-overlay seam. See docs/internal/SEAMS.md.
type HomeOverlayUnavailableError struct {
	Cause error
}

func (e *HomeOverlayUnavailableError) Error() string {
	if e.Cause == nil {
		return "home overlay unavailable"
	}
	return fmt.Sprintf("home overlay unavailable: %v", e.Cause)
}

func (e *HomeOverlayUnavailableError) HTTPStatus() int   { return http.StatusInternalServerError }
func (e *HomeOverlayUnavailableError) IsRetryable() bool { return true }
func (e *HomeOverlayUnavailableError) Unwrap() error     { return e.Cause }
func (e *HomeOverlayUnavailableError) Code() string      { return "HOME_OVERLAY_UNAVAILABLE" }

// NewHomeOverlayUnavailableError wraps cause as a HomeOverlayUnavailableError.
func NewHomeOverlayUnavailableError(cause error) *HomeOverlayUnavailableError {
	return &HomeOverlayUnavailableError{Cause: cause}
}

// HomeOverlayRequiredError indicates a process-launch attempt where the
// requested isolation profile sets HomeOverlayRequirement=required, but
// the sandbox's HomeOverlayState is anything other than Present. The
// handler returns HTTP 409. Recoverable by selecting a profile that
// does not require the overlay or recreating the sandbox after fixing
// the mount.
//
// DOC: home-overlay seam. See docs/internal/SEAMS.md.
type HomeOverlayRequiredError struct {
	SandboxID string
	Profile   string
	State     string // current HomeOverlayState
}

func (e *HomeOverlayRequiredError) Error() string {
	return fmt.Sprintf(
		"isolation profile %q requires a home overlay but sandbox %s has state=%q; recreate the sandbox or select a profile that does not require the overlay",
		e.Profile, e.SandboxID, e.State,
	)
}

func (e *HomeOverlayRequiredError) HTTPStatus() int   { return http.StatusConflict }
func (e *HomeOverlayRequiredError) IsRetryable() bool { return false }
func (e *HomeOverlayRequiredError) Code() string      { return "HOME_OVERLAY_REQUIRED" }

// Hint returns actionable guidance for resolving this error.
func (e *HomeOverlayRequiredError) Hint() string {
	return "Recreate the sandbox after fixing the home-overlay mount cause (check workspace-sandbox logs), or pick a profile that does not require host $HOME visibility (e.g., 'full')."
}

// Details returns structured information for API responses.
func (e *HomeOverlayRequiredError) Details() map[string]interface{} {
	return map[string]interface{}{
		"sandboxId":        e.SandboxID,
		"profile":          e.Profile,
		"homeOverlayState": e.State,
	}
}

// NewHomeOverlayRequiredError creates a HomeOverlayRequiredError.
func NewHomeOverlayRequiredError(sandboxID, profile, state string) *HomeOverlayRequiredError {
	return &HomeOverlayRequiredError{
		SandboxID: sandboxID,
		Profile:   profile,
		State:     state,
	}
}
