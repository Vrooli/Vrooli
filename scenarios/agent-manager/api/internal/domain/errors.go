package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// =============================================================================
// ERROR CODE TAXONOMY
// =============================================================================
// Unified error codes enable:
// - Machine-readable error classification
// - Consistent client-side handling
// - Log aggregation and alerting
// - API documentation generation

// ErrorCode is a machine-readable error identifier.
// Format: CATEGORY_SPECIFIC (e.g., "NOT_FOUND_TASK", "VALIDATION_FIELD")
type ErrorCode string

// ErrProviderAdmissionMaintenance is the stable owner receipt for a
// Workspace Sandbox lifecycle fence refusing process admission. SandboxLauncher
// returns it only for the exact HTTP 409 response payload; callers must still
// verify the pre-effect wrapper before treating it as proof that no work began.
var ErrProviderAdmissionMaintenance = errors.New("provider admission is closed for lifecycle maintenance")

// preEffectRefusal is an owner admission receipt, not an error-code category.
// The same provider error may occur before admission or after dispatch.
type preEffectRefusal struct{ cause error }

func (e *preEffectRefusal) Error() string { return e.cause.Error() }
func (e *preEffectRefusal) Unwrap() error { return e.cause }

// RefuseBeforeEffects marks only a failure for which the owner knows no
// dispatch or other execution effect could have occurred.
func RefuseBeforeEffects(err error) error {
	if err == nil || IsPreEffectRefusal(err) {
		return err
	}
	return &preEffectRefusal{cause: err}
}

func IsPreEffectRefusal(err error) bool {
	var refusal *preEffectRefusal
	return errors.As(err, &refusal)
}

// ModelPolicyUnavailable is a reserved current-policy overlay marker. It is
// never persisted in an execution snapshot; it prevents a fallback from
// running when its resource policy could not be re-read during recovery.
const ModelPolicyUnavailable = "__vrooli_model_policy_unavailable__"

// IsModelExcluded applies a resource-owned, exact model deny list. Both the
// runner-facing alias and its canonical pricing identity are checked so an
// alias cannot bypass the same configured exclusion.
func IsModelExcluded(model, canonical string, excluded []string) bool {
	model = strings.TrimSpace(model)
	canonical = strings.TrimSpace(canonical)
	if model == "" && canonical == "" {
		return false
	}
	for _, value := range excluded {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if value == ModelPolicyUnavailable {
			return true
		}
		if modelIdentityMatches(value, model) || modelIdentityMatches(value, canonical) {
			return true
		}
	}
	return false
}

// modelIdentityMatches accepts a resource's bare model alias together with a
// provider-prefixed spelling of that same model. A configured provider prefix
// remains exact; only a deny value without a slash may match a final model
// segment, which prevents a caller from bypassing a bare operator exclusion
// by adding an unlisted provider prefix.
func modelIdentityMatches(excluded, candidate string) bool {
	if excluded == "" || candidate == "" {
		return false
	}
	if strings.EqualFold(excluded, candidate) {
		return true
	}
	if strings.Contains(excluded, "/") {
		return false
	}
	_, candidateModel, ok := strings.Cut(candidate, "/")
	for ok {
		candidate = candidateModel
		_, candidateModel, ok = strings.Cut(candidate, "/")
	}
	return strings.EqualFold(excluded, candidate)
}

const (
	// --- Not Found Errors (404) ---
	ErrCodeNotFoundTask     ErrorCode = "NOT_FOUND_TASK"
	ErrCodeNotFoundRun      ErrorCode = "NOT_FOUND_RUN"
	ErrCodeNotFoundProfile  ErrorCode = "NOT_FOUND_PROFILE"
	ErrCodeNotFoundPolicy   ErrorCode = "NOT_FOUND_POLICY"
	ErrCodeNotFoundSandbox  ErrorCode = "NOT_FOUND_SANDBOX"
	ErrCodeNotFoundRunner   ErrorCode = "NOT_FOUND_RUNNER"
	ErrCodeNotFoundEvent    ErrorCode = "NOT_FOUND_EVENT"
	ErrCodeNotFoundArtifact ErrorCode = "NOT_FOUND_ARTIFACT"

	// --- Validation Errors (400) ---
	ErrCodeValidationField    ErrorCode = "VALIDATION_FIELD"
	ErrCodeValidationFormat   ErrorCode = "VALIDATION_FORMAT"
	ErrCodeValidationRange    ErrorCode = "VALIDATION_RANGE"
	ErrCodeValidationRequired ErrorCode = "VALIDATION_REQUIRED"
	ErrCodeValidationConflict ErrorCode = "VALIDATION_CONFLICT"

	// --- State Errors (409) ---
	ErrCodeStateTransition  ErrorCode = "STATE_TRANSITION_INVALID"
	ErrCodeStateTerminal    ErrorCode = "STATE_TERMINAL"
	ErrCodeStateNotReady    ErrorCode = "STATE_NOT_READY"
	ErrCodeStateConcurrency ErrorCode = "STATE_CONCURRENCY"
	// ErrCodeStateIdempotencyReplayConflict means the key already identifies a
	// durable run, but the replay request differs from that accepted request.
	ErrCodeStateIdempotencyReplayConflict ErrorCode = "STATE_IDEMPOTENCY_REPLAY_CONFLICT"

	// --- Policy Errors (403) ---
	ErrCodePolicySandbox  ErrorCode = "POLICY_SANDBOX_REQUIRED"
	ErrCodePolicyApproval ErrorCode = "POLICY_APPROVAL_REQUIRED"
	ErrCodePolicyRunner   ErrorCode = "POLICY_RUNNER_DENIED"
	ErrCodePolicyScope    ErrorCode = "POLICY_SCOPE_DENIED"
	ErrCodePolicyLimit    ErrorCode = "POLICY_LIMIT_EXCEEDED"
	// ErrCodePolicyChildDepth refuses a child run nested deeper than
	// runExecution.maxChildDepth.
	ErrCodePolicyChildDepth ErrorCode = "POLICY_CHILD_DEPTH_EXCEEDED"

	// --- Capacity Errors (503) ---
	ErrCodeCapacityRuns    ErrorCode = "CAPACITY_MAX_RUNS"
	ErrCodeCapacityScope   ErrorCode = "CAPACITY_SCOPE_LOCKED"
	ErrCodeCapacityStorage ErrorCode = "CAPACITY_STORAGE"
	ErrCodeCapacityMemory  ErrorCode = "CAPACITY_MEMORY"

	// --- Infrastructure Errors (500/503) ---
	ErrCodeRunnerUnavailable   ErrorCode = "RUNNER_UNAVAILABLE"
	ErrCodeRunnerTimeout       ErrorCode = "RUNNER_TIMEOUT"
	ErrCodeRunnerExecution     ErrorCode = "RUNNER_EXECUTION"
	ErrCodeRunnerCommunication ErrorCode = "RUNNER_COMMUNICATION"
	// ErrCodeRunnerSessionExpired marks a continuation that failed
	// because the runner-side session/thread no longer exists. The
	// canonical example is codex on resume after the in-process thread
	// state has been GC'd (or the thread id is wrong). Recovery: start
	// a fresh run instead of resuming. Retryable=false at the same
	// session id; the operator must restart.
	ErrCodeRunnerSessionExpired ErrorCode = "RUNNER_SESSION_EXPIRED"
	// ErrCodeRunnerSessionStateLost marks a *live* runner whose
	// in-memory session-state writer dropped the thread mid-run — e.g.
	// codex's `record_rollout_items: thread … not found` race during
	// rollout-file writeback. The session id is still valid in the
	// database but the runner's writer goroutine bailed; the run can't
	// continue from where it stopped. Recovery: start a fresh run;
	// the partially-written transcript is preserved for inspection.
	// Retryable=false; not auto-retried.
	ErrCodeRunnerSessionStateLost ErrorCode = "RUNNER_SESSION_STATE_LOST"
	ErrCodeSandboxCreate          ErrorCode = "SANDBOX_CREATE"
	ErrCodeSandboxApprove         ErrorCode = "SANDBOX_APPROVE"
	ErrCodeSandboxReject          ErrorCode = "SANDBOX_REJECT"
	ErrCodeSandboxOperation       ErrorCode = "SANDBOX_OPERATION"
	// ErrCodeSandboxLaunchFailed marks a protected-sandbox run that
	// produced no assistant output and exited too fast to have
	// genuinely run the agent. The validateRunOutcome categorizer in
	// orchestration emits it when bwrap-side launch failures (chdir,
	// missing executable, namespace setup errors) would otherwise be
	// indistinguishable from a clean success. Recovery: operator
	// inspects the captured stderr → fixes config → retries. NOT
	// auto-retried.
	ErrCodeSandboxLaunchFailed ErrorCode = "SANDBOX_LAUNCH_FAILED"
	// ErrCodeSandboxNoExitInfo marks a sandbox run where both SSE log
	// streams closed without the server emitting `event: exit`. After
	// the workspace-sandbox WaitForExit fix, this should not happen
	// for a real exit; callers must surface it as a hard failure
	// rather than a clean success.
	ErrCodeSandboxNoExitInfo           ErrorCode = "SANDBOX_NO_EXIT_INFO"
	ErrCodeSandboxLifecycleUnavailable ErrorCode = "SANDBOX_LIFECYCLE_UNAVAILABLE"
	// ErrCodeSandboxHomeOverlayUnavailable marks a sandbox-launch attempt
	// where the agent CLI lives under $HOME/.local/... but the sandbox's
	// per-run home overlay is not Present. Surfaced when
	// SandboxLauncher.translateCommandToNamespace returns
	// ErrCommandHomeOverlayUnavailable; replaces the silent
	// `env: …/claude: No such file or directory` exec-time failure.
	// Retryable=true: transient mount failures usually resolve on a
	// fresh sandbox.
	ErrCodeSandboxHomeOverlayUnavailable ErrorCode = "SANDBOX_HOME_OVERLAY_UNAVAILABLE"
	ErrCodeDatabaseConnection            ErrorCode = "DATABASE_CONNECTION"
	ErrCodeDatabaseQuery                 ErrorCode = "DATABASE_QUERY"
	ErrCodeConfigInvalid                 ErrorCode = "CONFIG_INVALID"
	ErrCodeConfigMissing                 ErrorCode = "CONFIG_MISSING"

	// --- Internal Errors (500) ---
	ErrCodeInternal          ErrorCode = "INTERNAL"
	ErrCodeInternalPanic     ErrorCode = "INTERNAL_PANIC"
	ErrCodeInternalAssertion ErrorCode = "INTERNAL_ASSERTION"
)

// Category returns the high-level error category.
func (c ErrorCode) Category() string {
	parts := strings.SplitN(string(c), "_", 2)
	if len(parts) > 0 {
		return parts[0]
	}
	return "UNKNOWN"
}

// =============================================================================
// RECOVERY ACTIONS
// =============================================================================
// Each error type includes explicit recovery guidance for both humans and agents.

// RecoveryAction describes what the caller can do to recover from an error.
type RecoveryAction string

const (
	// RecoveryRetryImmediate - Retry the operation immediately (transient error)
	RecoveryRetryImmediate RecoveryAction = "retry_immediate"

	// RecoveryRetryBackoff - Retry with exponential backoff
	RecoveryRetryBackoff RecoveryAction = "retry_backoff"

	// RecoveryWait - Wait for a condition to change, then retry
	RecoveryWait RecoveryAction = "wait"

	// RecoveryFixInput - Correct the input and retry
	RecoveryFixInput RecoveryAction = "fix_input"

	// RecoveryUseAlternative - Try a different approach or resource
	RecoveryUseAlternative RecoveryAction = "use_alternative"

	// RecoveryEscalate - Human intervention or escalation needed
	RecoveryEscalate RecoveryAction = "escalate"

	// RecoveryAbort - Stop and preserve state; no automatic recovery
	RecoveryAbort RecoveryAction = "abort"

	// RecoveryNone - No recovery possible; terminal error
	RecoveryNone RecoveryAction = "none"
)

// =============================================================================
// BASE ERROR INTERFACE
// =============================================================================
// All domain errors implement DomainError for consistent handling.

// DomainError provides structured error information for consistent handling.
type DomainError interface {
	error

	// Code returns the machine-readable error code
	Code() ErrorCode

	// Recovery returns the recommended recovery action
	Recovery() RecoveryAction

	// Retryable returns whether this error can be retried
	Retryable() bool

	// UserMessage returns a user-friendly message (no internal details)
	UserMessage() string

	// Details returns structured error context for logging/debugging
	Details() map[string]interface{}
}

// =============================================================================
// NOT FOUND ERROR
// =============================================================================

// NotFoundError indicates a requested entity does not exist.
type NotFoundError struct {
	EntityType string
	ID         string
}

func (e *NotFoundError) Error() string {
	return fmt.Sprintf("%s not found: %s", e.EntityType, e.ID)
}

func (e *NotFoundError) Code() ErrorCode {
	switch e.EntityType {
	case "Task":
		return ErrCodeNotFoundTask
	case "Run":
		return ErrCodeNotFoundRun
	case "AgentProfile":
		return ErrCodeNotFoundProfile
	case "Policy":
		return ErrCodeNotFoundPolicy
	case "Sandbox":
		return ErrCodeNotFoundSandbox
	default:
		return ErrorCode("NOT_FOUND_" + strings.ToUpper(e.EntityType))
	}
}

func (e *NotFoundError) Recovery() RecoveryAction {
	return RecoveryFixInput
}

func (e *NotFoundError) Retryable() bool {
	return false // The entity doesn't exist; retrying won't help
}

func (e *NotFoundError) UserMessage() string {
	return fmt.Sprintf("The requested %s could not be found. Please verify the ID is correct.", e.EntityType)
}

func (e *NotFoundError) Details() map[string]interface{} {
	return map[string]interface{}{
		"entity_type": e.EntityType,
		"entity_id":   e.ID,
	}
}

// NewNotFoundError creates a NotFoundError for the given entity.
func NewNotFoundError(entityType string, id uuid.UUID) *NotFoundError {
	return &NotFoundError{EntityType: entityType, ID: id.String()}
}

// NewNotFoundErrorWithID creates a NotFoundError for string identifiers.
func NewNotFoundErrorWithID(entityType, id string) *NotFoundError {
	return &NotFoundError{EntityType: entityType, ID: id}
}

// =============================================================================
// VALIDATION ERROR
// =============================================================================

// ValidationError indicates invalid input data.
type ValidationError struct {
	Field   string
	Message string
	Hint    string
	code    ErrorCode // optional override
}

func (e *ValidationError) Error() string {
	if e.Hint != "" {
		return fmt.Sprintf("validation error on %s: %s (hint: %s)", e.Field, e.Message, e.Hint)
	}
	return fmt.Sprintf("validation error on %s: %s", e.Field, e.Message)
}

func (e *ValidationError) Code() ErrorCode {
	if e.code != "" {
		return e.code
	}
	return ErrCodeValidationField
}

func (e *ValidationError) Recovery() RecoveryAction {
	return RecoveryFixInput
}

func (e *ValidationError) Retryable() bool {
	return false // Invalid input won't change on retry
}

func (e *ValidationError) UserMessage() string {
	if e.Hint != "" {
		return fmt.Sprintf("Invalid value for %s: %s. %s", e.Field, e.Message, e.Hint)
	}
	return fmt.Sprintf("Invalid value for %s: %s", e.Field, e.Message)
}

func (e *ValidationError) Details() map[string]interface{} {
	d := map[string]interface{}{
		"field":   e.Field,
		"message": e.Message,
	}
	if e.Hint != "" {
		d["hint"] = e.Hint
	}
	return d
}

// NewValidationError creates a ValidationError.
func NewValidationError(field, message string) *ValidationError {
	return &ValidationError{Field: field, Message: message}
}

// NewValidationErrorWithHint creates a ValidationError with a helpful hint.
func NewValidationErrorWithHint(field, message, hint string) *ValidationError {
	return &ValidationError{Field: field, Message: message, Hint: hint}
}

// NewValidationErrorWithCode creates a ValidationError with a specific code.
func NewValidationErrorWithCode(field, message string, code ErrorCode) *ValidationError {
	return &ValidationError{Field: field, Message: message, code: code}
}

// =============================================================================
// STATE ERROR
// =============================================================================

// StateError indicates an operation is not valid for the current state.
type StateError struct {
	EntityType   string
	EntityID     string // optional, for context
	CurrentState string
	Operation    string
	Reason       string
	IsTerminal   bool // true if the entity is in a terminal state
}

// IdempotencyReplayConflictError means an accepted run already owns the
// idempotency key, but a later request does not match that run's frozen
// request identity. It is a state conflict so callers know the owner may
// already have an active effect and must reconcile instead of creating anew.
type IdempotencyReplayConflictError struct {
	Message string
}

func (e *IdempotencyReplayConflictError) Error() string {
	if e == nil || e.Message == "" {
		return "idempotency key is bound to a different accepted request"
	}
	return e.Message
}

func (*IdempotencyReplayConflictError) Code() ErrorCode          { return ErrCodeStateIdempotencyReplayConflict }
func (*IdempotencyReplayConflictError) Recovery() RecoveryAction { return RecoveryEscalate }
func (*IdempotencyReplayConflictError) Retryable() bool          { return false }
func (e *IdempotencyReplayConflictError) UserMessage() string {
	return "This idempotency key already identifies an accepted run with different request terms. Reconcile the existing run before retrying."
}

func (*IdempotencyReplayConflictError) Details() map[string]interface{} {
	return map[string]interface{}{"operation": "run_create_replay", "accepted_run_exists": true}
}

func NewIdempotencyReplayConflictError() *IdempotencyReplayConflictError {
	return &IdempotencyReplayConflictError{}
}

func (e *StateError) Error() string {
	return fmt.Sprintf("cannot %s %s in %s state: %s", e.Operation, e.EntityType, e.CurrentState, e.Reason)
}

func (e *StateError) Code() ErrorCode {
	if e.IsTerminal {
		return ErrCodeStateTerminal
	}
	return ErrCodeStateTransition
}

func (e *StateError) Recovery() RecoveryAction {
	if e.IsTerminal {
		return RecoveryNone // Terminal states can't be changed
	}
	return RecoveryWait // Non-terminal: wait for state to change
}

func (e *StateError) Retryable() bool {
	return !e.IsTerminal // Non-terminal states may become valid
}

func (e *StateError) UserMessage() string {
	if e.IsTerminal {
		return fmt.Sprintf("This %s has completed and cannot be modified.", e.EntityType)
	}
	return fmt.Sprintf("Cannot %s this %s while it is %s. Please wait or cancel.", e.Operation, e.EntityType, e.CurrentState)
}

func (e *StateError) Details() map[string]interface{} {
	d := map[string]interface{}{
		"entity_type":   e.EntityType,
		"current_state": e.CurrentState,
		"operation":     e.Operation,
		"reason":        e.Reason,
		"is_terminal":   e.IsTerminal,
	}
	if e.EntityID != "" {
		d["entity_id"] = e.EntityID
	}
	return d
}

// NewStateError creates a StateError.
func NewStateError(entityType, currentState, operation, reason string) *StateError {
	isTerminal := isTerminalState(entityType, currentState)
	return &StateError{
		EntityType:   entityType,
		CurrentState: currentState,
		Operation:    operation,
		Reason:       reason,
		IsTerminal:   isTerminal,
	}
}

// NewStateErrorWithID creates a StateError with entity ID context.
func NewStateErrorWithID(entityType, entityID, currentState, operation, reason string) *StateError {
	e := NewStateError(entityType, currentState, operation, reason)
	e.EntityID = entityID
	return e
}

func isTerminalState(entityType, state string) bool {
	switch entityType {
	case "Task":
		return TaskStatus(state).IsTerminal()
	case "Run":
		return state == string(RunStatusComplete) ||
			state == string(RunStatusFailed) ||
			state == string(RunStatusCancelled)
	default:
		return false
	}
}

// =============================================================================
// SCOPE CONFLICT ERROR
// =============================================================================

// ScopeConflictError indicates overlapping scope paths prevent execution.
type ScopeConflictError struct {
	RequestedPath string
	ProjectRoot   string
	ConflictsWith []ScopeConflict
	WaitEstimate  time.Duration // estimated wait time if known
}

func (e *ScopeConflictError) Error() string {
	return fmt.Sprintf("scope path %s conflicts with %d existing scope(s)", e.RequestedPath, len(e.ConflictsWith))
}

func (e *ScopeConflictError) Code() ErrorCode {
	return ErrCodeCapacityScope
}

func (e *ScopeConflictError) Recovery() RecoveryAction {
	return RecoveryWait // Wait for conflicting runs to complete
}

func (e *ScopeConflictError) Retryable() bool {
	return true // Locks are released when runs complete
}

func (e *ScopeConflictError) UserMessage() string {
	if e.WaitEstimate > 0 {
		return fmt.Sprintf("Another run is using this scope. Estimated wait: %s", e.WaitEstimate.Round(time.Second))
	}
	return "Another run is currently using this scope. Please wait for it to complete."
}

func (e *ScopeConflictError) Details() map[string]interface{} {
	conflicts := make([]map[string]string, len(e.ConflictsWith))
	for i, c := range e.ConflictsWith {
		conflicts[i] = map[string]string{
			"run_id":     c.RunID.String(),
			"scope_path": c.ScopePath,
		}
	}
	return map[string]interface{}{
		"requested_path": e.RequestedPath,
		"project_root":   e.ProjectRoot,
		"conflicts":      conflicts,
		"wait_estimate":  e.WaitEstimate.String(),
	}
}

// ScopeConflict represents a single scope overlap.
type ScopeConflict struct {
	RunID     uuid.UUID
	ScopePath string
}

// =============================================================================
// POLICY VIOLATION ERROR
// =============================================================================

// PolicyViolationError indicates a policy rule was violated.
type PolicyViolationError struct {
	PolicyID     uuid.UUID
	PolicyName   string
	Rule         string
	Message      string
	RequiredBy   string // what requires this policy (e.g., "security", "operator")
	Overrideable bool   // whether an admin can override
}

func (e *PolicyViolationError) Error() string {
	return fmt.Sprintf("policy violation [%s]: %s - %s", e.PolicyName, e.Rule, e.Message)
}

func (e *PolicyViolationError) Code() ErrorCode {
	switch e.Rule {
	case "sandbox_required":
		return ErrCodePolicySandbox
	case "approval_required":
		return ErrCodePolicyApproval
	case "runner_denied":
		return ErrCodePolicyRunner
	case "scope_denied":
		return ErrCodePolicyScope
	default:
		return ErrCodePolicyLimit
	}
}

func (e *PolicyViolationError) Recovery() RecoveryAction {
	if e.Overrideable {
		return RecoveryEscalate // Admin can override
	}
	return RecoveryUseAlternative // Use different settings/scope
}

func (e *PolicyViolationError) Retryable() bool {
	return false // Policy won't change on retry
}

func (e *PolicyViolationError) UserMessage() string {
	if e.Overrideable {
		return fmt.Sprintf("Policy '%s' prevents this action: %s. An administrator may override.", e.PolicyName, e.Message)
	}
	return fmt.Sprintf("Policy '%s' prevents this action: %s", e.PolicyName, e.Message)
}

func (e *PolicyViolationError) Details() map[string]interface{} {
	return map[string]interface{}{
		"policy_id":    e.PolicyID.String(),
		"policy_name":  e.PolicyName,
		"rule":         e.Rule,
		"message":      e.Message,
		"required_by":  e.RequiredBy,
		"overrideable": e.Overrideable,
	}
}

// =============================================================================
// CHILD DEPTH EXCEEDED ERROR
// =============================================================================

// ChildDepthExceededError refuses a child run that would nest deeper than the
// configured maximum. It is a policy refusal raised before any admission
// effect, so the caller can fall back to its harness's native sub-agents.
type ChildDepthExceededError struct {
	ParentRunID uuid.UUID
	Depth       int // depth the child would have
	MaxDepth    int // runExecution.maxChildDepth
}

func (e *ChildDepthExceededError) Error() string {
	return fmt.Sprintf("child run depth %d exceeds runExecution.maxChildDepth %d (parent run %s)", e.Depth, e.MaxDepth, e.ParentRunID)
}

func (e *ChildDepthExceededError) Code() ErrorCode { return ErrCodePolicyChildDepth }

func (e *ChildDepthExceededError) Recovery() RecoveryAction { return RecoveryUseAlternative }

func (e *ChildDepthExceededError) Retryable() bool { return false }

// childDepthHint names both ways forward: delegate natively, or have the
// operator raise the setting.
const childDepthHint = "do this work in the current session or with the harness's native sub-agents; an operator can raise runExecution.maxChildDepth with `agent-manager settings orchestration update --file <settings.json>`"

func (e *ChildDepthExceededError) UserMessage() string {
	return fmt.Sprintf("A child of run %s would be at depth %d; the maximum is %d. To continue, %s.", e.ParentRunID, e.Depth, e.MaxDepth, childDepthHint)
}

func (e *ChildDepthExceededError) Details() map[string]interface{} {
	return map[string]interface{}{
		"parent_run_id":   e.ParentRunID.String(),
		"depth":           e.Depth,
		"max_child_depth": e.MaxDepth,
		"setting":         "runExecution.maxChildDepth",
		"hint":            childDepthHint,
	}
}

// =============================================================================
// CAPACITY EXCEEDED ERROR
// =============================================================================

// CapacityExceededError indicates resource limits have been reached.
type CapacityExceededError struct {
	Resource     string
	Current      int
	Maximum      int
	WaitEstimate time.Duration
	Scope        string // optional: scope or context for the limit
}

func (e *CapacityExceededError) Error() string {
	return fmt.Sprintf("capacity exceeded for %s: %d/%d", e.Resource, e.Current, e.Maximum)
}

func (e *CapacityExceededError) Code() ErrorCode {
	switch e.Resource {
	case "runs", "concurrent_runs":
		return ErrCodeCapacityRuns
	case "scope_locks":
		return ErrCodeCapacityScope
	case "storage":
		return ErrCodeCapacityStorage
	case "memory":
		return ErrCodeCapacityMemory
	default:
		return ErrCodeCapacityRuns
	}
}

func (e *CapacityExceededError) Recovery() RecoveryAction {
	return RecoveryRetryBackoff // Wait with backoff for capacity
}

func (e *CapacityExceededError) Retryable() bool {
	return true // Capacity may be freed
}

func (e *CapacityExceededError) UserMessage() string {
	if e.WaitEstimate > 0 {
		return fmt.Sprintf("System is at capacity (%d/%d %s). Estimated wait: %s",
			e.Current, e.Maximum, e.Resource, e.WaitEstimate.Round(time.Second))
	}
	return fmt.Sprintf("System is at capacity (%d/%d %s). Please try again shortly.", e.Current, e.Maximum, e.Resource)
}

func (e *CapacityExceededError) Details() map[string]interface{} {
	d := map[string]interface{}{
		"resource":      e.Resource,
		"current":       e.Current,
		"maximum":       e.Maximum,
		"wait_estimate": e.WaitEstimate.String(),
	}
	if e.Scope != "" {
		d["scope"] = e.Scope
	}
	return d
}

// =============================================================================
// RUNNER ERROR
// =============================================================================

// RunnerError indicates a problem with the agent runner.
type RunnerError struct {
	RunnerType  RunnerType
	Operation   string
	Cause       error
	IsTransient bool   // true for timeouts, connection issues
	Alternative string // alternative runner if available
	// ExecutionStartedKnown/ExecutionStarted are set by runner adapters when
	// they can prove whether a provider process was launched.  This is an
	// accounting fact: a pre-launch refusal has authoritative zero usage, while
	// a post-launch failure must retain usage as unresolved until a provider
	// receipt arrives.
	ExecutionStartedKnown bool
	ExecutionStarted      bool
}

func (e *RunnerError) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("runner %s error during %s: %v", e.RunnerType, e.Operation, e.Cause)
	}
	return fmt.Sprintf("runner %s error during %s", e.RunnerType, e.Operation)
}

func (e *RunnerError) Unwrap() error {
	return e.Cause
}

func (e *RunnerError) Code() ErrorCode {
	switch e.Operation {
	case "execute", "execution":
		// Preserve this typed pre-launch host failure through the runner wrapper
		// so workflow consumers can offer a safe retry instead of collapsing it
		// into a generic runner execution error.
		var coded interface{ Code() ErrorCode }
		if errors.As(e.Cause, &coded) && coded.Code() == ErrCodeSandboxLifecycleUnavailable {
			return ErrCodeSandboxLifecycleUnavailable
		}
		return ErrCodeRunnerExecution
	case "connect", "communication":
		return ErrCodeRunnerCommunication
	case "timeout":
		return ErrCodeRunnerTimeout
	case "session_expired":
		return ErrCodeRunnerSessionExpired
	case "session_state_lost":
		return ErrCodeRunnerSessionStateLost
	default:
		return ErrCodeRunnerUnavailable
	}
}

func (e *RunnerError) Recovery() RecoveryAction {
	if e.Alternative != "" {
		return RecoveryUseAlternative
	}
	var coded interface{ Code() ErrorCode }
	if errors.As(e.Cause, &coded) && coded.Code() == ErrCodeSandboxLifecycleUnavailable {
		return RecoveryRetryImmediate
	}
	if e.IsTransient {
		return RecoveryRetryBackoff
	}
	return RecoveryEscalate
}

func (e *RunnerError) Retryable() bool {
	if e.IsTransient {
		return true
	}
	var retryable interface{ Retryable() bool }
	return errors.As(e.Cause, &retryable) && retryable.Retryable()
}

func (e *RunnerError) UserMessage() string {
	if e.Alternative != "" {
		return fmt.Sprintf("Runner %s is unavailable. You can try using %s instead.", e.RunnerType, e.Alternative)
	}
	if e.IsTransient {
		return fmt.Sprintf("Runner %s is temporarily unavailable. Please try again.", e.RunnerType)
	}
	return fmt.Sprintf("Runner %s encountered an error. Please check runner configuration.", e.RunnerType)
}

func (e *RunnerError) Details() map[string]interface{} {
	d := map[string]interface{}{
		"runner_type":  string(e.RunnerType),
		"operation":    e.Operation,
		"is_transient": e.IsTransient,
	}
	if e.Cause != nil {
		d["cause"] = e.Cause.Error()
	}
	if e.Alternative != "" {
		d["alternative"] = e.Alternative
	}
	if e.ExecutionStartedKnown {
		d["execution_started_known"] = true
		d["execution_started"] = e.ExecutionStarted
	}
	return d
}

// NewRunnerSessionExpiredError marks a continuation that the runner
// rejected because the session/thread no longer exists. Construct it
// with the runner type and the underlying stderr message that the
// codec used to identify the condition. The orchestration layer
// surfaces it on the run timeline as ErrCodeRunnerSessionExpired —
// distinct from a generic INTERNAL so operators can filter.
//
// IsTransient is false: the session id will not exist again. Recovery
// is "start a fresh run", not "retry the continuation."
func NewRunnerSessionExpiredError(runnerType RunnerType, cause error) *RunnerError {
	return &RunnerError{
		RunnerType:  runnerType,
		Operation:   "session_expired",
		Cause:       cause,
		IsTransient: false,
	}
}

// NewRunnerSessionStateLostError marks a *live* runner whose
// in-memory session-state writer dropped the thread mid-run (the
// canonical case is codex's `record_rollout_items: thread … not
// found` race during rollout-file writeback). The session was valid
// when the run started; it became invalid before the run finished.
// Recovery is "start a fresh run" — the partially-written transcript
// is preserved for inspection.
//
// IsTransient is false: the failure is structural (a writer goroutine
// race), not load-related; immediate retry would just hit the same
// race window again.
func NewRunnerSessionStateLostError(runnerType RunnerType, cause error) *RunnerError {
	return &RunnerError{
		RunnerType:  runnerType,
		Operation:   "session_state_lost",
		Cause:       cause,
		IsTransient: false,
	}
}

// =============================================================================
// SANDBOX ERROR
// =============================================================================

// SandboxError indicates a problem with sandbox operations.
type SandboxError struct {
	SandboxID    *uuid.UUID
	Operation    string
	Cause        error
	IsTransient  bool                   // true for connection issues
	CanRetry     bool                   // true if the operation can be safely retried
	ExtraDetails map[string]interface{} // Additional details from the underlying error (e.g., conflicting sandboxes)
}

func (e *SandboxError) Error() string {
	if e.SandboxID != nil {
		return fmt.Sprintf("sandbox %s error during %s: %v", e.SandboxID, e.Operation, e.Cause)
	}
	return fmt.Sprintf("sandbox error during %s: %v", e.Operation, e.Cause)
}

func (e *SandboxError) Unwrap() error {
	return e.Cause
}

func (e *SandboxError) Code() ErrorCode {
	switch e.Operation {
	case "create":
		return ErrCodeSandboxCreate
	case "approve", "apply":
		return ErrCodeSandboxApprove
	case "reject":
		return ErrCodeSandboxReject
	case "launch_failed":
		return ErrCodeSandboxLaunchFailed
	case "no_exit_info":
		return ErrCodeSandboxNoExitInfo
	case "lifecycle_control_unavailable":
		return ErrCodeSandboxLifecycleUnavailable
	default:
		return ErrCodeSandboxOperation
	}
}

// NewSandboxLifecycleUnavailableError records a transient host-control
// failure before the agent process exists. The execution-effect receipt is
// authoritative, so consumers can report zero usage without guessing.
func NewSandboxLifecycleUnavailableError(cause error) *SandboxError {
	return &SandboxError{
		Operation:   "lifecycle_control_unavailable",
		Cause:       cause,
		IsTransient: true,
		CanRetry:    true,
		ExtraDetails: map[string]interface{}{
			"execution_started_known": true,
			"execution_started":       false,
		},
	}
}

// NewSandboxLaunchFailedError marks a protected-sandbox run that
// produced no assistant output before exit and almost certainly failed
// inside bwrap (chdir, missing executable, namespace setup error). The
// orchestration layer constructs this from validateRunOutcome and the
// classifier surfaces it as ErrCodeSandboxLaunchFailed. Recovery is
// "fix the configuration → retry"; not auto-retried.
func NewSandboxLaunchFailedError(message string) *SandboxError {
	return &SandboxError{
		Operation:   "launch_failed",
		Cause:       errors.New(message),
		IsTransient: false,
		CanRetry:    false,
	}
}

// NewSandboxNoExitInfoError marks a sandbox run whose log streams closed
// without the workspace-sandbox server emitting `event: exit`. After the
// 2026-04-28 WaitForExit fix server-side, the only remaining causes are
// (a) the log-stream HTTP endpoint failed before SSE started — e.g. a
// middleware regression that breaks http.Flusher, the original symptom —
// or (b) the connection dropped between exit and notify. Either way the
// run is NOT a clean success; recovery is operator inspection followed
// by a fresh dispatch. The classifier surfaces this as
// ErrCodeSandboxNoExitInfo. Wraps the launcher's underlying error so
// errors.Is(err, sandbox.ErrSandboxNoExitInfo) keeps working.
func NewSandboxNoExitInfoError(cause error) *SandboxError {
	return &SandboxError{
		Operation:   "no_exit_info",
		Cause:       cause,
		IsTransient: false,
		CanRetry:    false,
	}
}

func (e *SandboxError) Recovery() RecoveryAction {
	if e.CanRetry {
		return RecoveryRetryImmediate
	}
	if e.IsTransient {
		return RecoveryRetryBackoff
	}
	return RecoveryEscalate
}

func (e *SandboxError) Retryable() bool {
	return e.CanRetry || e.IsTransient
}

func (e *SandboxError) UserMessage() string {
	switch e.Operation {
	case "create":
		if e.Cause != nil {
			return fmt.Sprintf("Workspace sandbox unavailable during create: %v. agent-manager attempted run-time recovery; inspect workspace-sandbox status and logs if this persists.", e.Cause)
		}
		return "Unable to create isolated workspace. The sandbox service may be unavailable."
	case "approve", "apply":
		return "Unable to apply changes. Please verify the sandbox still exists and try again."
	case "apply_at_run_end":
		if e.Cause != nil {
			return fmt.Sprintf("Workspace sandbox unavailable during apply-at-run-end: %v. Inspect workspace-sandbox status and logs.", e.Cause)
		}
		return "Unable to apply run-end sandbox changes. Please verify workspace-sandbox is healthy and try again."
	case "turn_checkpoint":
		if e.Cause != nil {
			return fmt.Sprintf("Workspace sandbox unavailable during turn checkpoint: %v. Inspect workspace-sandbox status and logs.", e.Cause)
		}
		return "Unable to checkpoint sandbox changes. Please verify workspace-sandbox is healthy and try again."
	case "workspace_sandbox_ensure":
		if e.Cause != nil {
			return fmt.Sprintf("Unable to ensure workspace-sandbox is running: %v. Inspect workspace-sandbox lifecycle logs.", e.Cause)
		}
		return "Unable to ensure workspace-sandbox is running. Inspect workspace-sandbox lifecycle logs."
	case "reject":
		return "Unable to discard changes. Please try again."
	case "launch_failed":
		return "The agent's sandbox failed to launch and produced no output. This usually indicates a configuration error inside the sandbox (missing executable, bad working directory, or namespace setup). Check the workspace-sandbox stderr log and re-dispatch."
	case "no_exit_info":
		return "The sandbox process ended without reporting exit information. Check workspace-sandbox health and re-dispatch."
	case "lifecycle_control_unavailable":
		return "Workspace Sandbox could not access its private lifecycle control socket. The agent did not start; check Workspace Sandbox health, then retry the saved input."
	default:
		return "A sandbox operation failed. Please try again."
	}
}

func (e *SandboxError) Details() map[string]interface{} {
	d := map[string]interface{}{
		"operation":    e.Operation,
		"is_transient": e.IsTransient,
		"can_retry":    e.CanRetry,
	}
	if e.SandboxID != nil {
		d["sandbox_id"] = e.SandboxID.String()
	}
	if e.Cause != nil {
		d["cause"] = e.Cause.Error()
	}
	// Merge extra details (e.g., conflicting sandbox info)
	for k, v := range e.ExtraDetails {
		d[k] = v
	}
	return d
}

// =============================================================================
// DATABASE ERROR
// =============================================================================

// DatabaseError indicates a persistence layer failure.
type DatabaseError struct {
	Operation   string
	EntityType  string
	EntityID    string
	Cause       error
	IsTransient bool
}

func (e *DatabaseError) Error() string {
	if e.EntityID != "" {
		return fmt.Sprintf("database error during %s of %s %s: %v", e.Operation, e.EntityType, e.EntityID, e.Cause)
	}
	return fmt.Sprintf("database error during %s: %v", e.Operation, e.Cause)
}

func (e *DatabaseError) Unwrap() error {
	return e.Cause
}

func (e *DatabaseError) Code() ErrorCode {
	if e.IsTransient {
		return ErrCodeDatabaseConnection
	}
	return ErrCodeDatabaseQuery
}

func (e *DatabaseError) Recovery() RecoveryAction {
	if e.IsTransient {
		return RecoveryRetryBackoff
	}
	return RecoveryEscalate
}

func (e *DatabaseError) Retryable() bool {
	return e.IsTransient
}

func (e *DatabaseError) UserMessage() string {
	if e.IsTransient {
		return "Database temporarily unavailable. Please try again."
	}
	return "A database error occurred. Please contact support if this persists."
}

func (e *DatabaseError) Details() map[string]interface{} {
	d := map[string]interface{}{
		"operation":    e.Operation,
		"is_transient": e.IsTransient,
	}
	if e.EntityType != "" {
		d["entity_type"] = e.EntityType
	}
	if e.EntityID != "" {
		d["entity_id"] = e.EntityID
	}
	if e.Cause != nil {
		d["cause"] = e.Cause.Error()
	}
	return d
}

// =============================================================================
// CONFIG ERROR
// =============================================================================

// ConfigError indicates invalid or missing configuration.
type ConfigError struct {
	Setting string
	Message string
	Cause   error
	Missing bool
}

func (e *ConfigError) Error() string {
	if e.Setting != "" {
		return fmt.Sprintf("config error for %s: %s", e.Setting, e.Message)
	}
	return fmt.Sprintf("config error: %s", e.Message)
}

func (e *ConfigError) Unwrap() error {
	return e.Cause
}

func (e *ConfigError) Code() ErrorCode {
	if e.Missing {
		return ErrCodeConfigMissing
	}
	return ErrCodeConfigInvalid
}

func (e *ConfigError) Recovery() RecoveryAction {
	return RecoveryFixInput
}

func (e *ConfigError) Retryable() bool {
	return false
}

func (e *ConfigError) UserMessage() string {
	if e.Missing {
		return "Required configuration is missing. Please update settings and retry."
	}
	return "Configuration is invalid. Please update settings and retry."
}

func (e *ConfigError) Details() map[string]interface{} {
	d := map[string]interface{}{
		"message": e.Message,
	}
	if e.Setting != "" {
		d["setting"] = e.Setting
	}
	if e.Cause != nil {
		d["cause"] = e.Cause.Error()
	}
	return d
}

func NewConfigMissingError(setting, message string, cause error) *ConfigError {
	return &ConfigError{
		Setting: setting,
		Message: message,
		Cause:   cause,
		Missing: true,
	}
}

func NewConfigInvalidError(setting, message string, cause error) *ConfigError {
	return &ConfigError{
		Setting: setting,
		Message: message,
		Cause:   cause,
	}
}

// =============================================================================
// INTERNAL ERROR
// =============================================================================

// InternalError indicates an unexpected failure in the system.
type InternalError struct {
	Message string
	Cause   error
	CodeTag ErrorCode
}

func (e *InternalError) Error() string {
	if e.Message != "" {
		if e.Cause != nil {
			return fmt.Sprintf("%s: %v", e.Message, e.Cause)
		}
		return e.Message
	}
	if e.Cause != nil {
		return e.Cause.Error()
	}
	return "internal error"
}

func (e *InternalError) Unwrap() error {
	return e.Cause
}

func (e *InternalError) Code() ErrorCode {
	if e.CodeTag != "" {
		return e.CodeTag
	}
	return ErrCodeInternal
}

func (e *InternalError) Recovery() RecoveryAction {
	return RecoveryEscalate
}

func (e *InternalError) Retryable() bool {
	return false
}

func (e *InternalError) UserMessage() string {
	return "An unexpected error occurred. Please try again or contact support."
}

func (e *InternalError) Details() map[string]interface{} {
	d := map[string]interface{}{}
	if e.Cause != nil {
		d["cause"] = e.Cause.Error()
	}
	return d
}

func NewInternalError(message string, cause error) *InternalError {
	return &InternalError{
		Message: message,
		Cause:   cause,
	}
}

// AsDomainError guarantees a DomainError for consistent error handling.
func AsDomainError(err error) DomainError {
	if err == nil {
		return NewInternalError("nil error", nil)
	}
	var de DomainError
	if errors.As(err, &de) {
		return de
	}
	return NewInternalError("internal error", err)
}

// =============================================================================
// ERROR RESPONSE TYPE (for HTTP responses)
// =============================================================================

// ErrorResponse is the standard API error response format.
type ErrorResponse struct {
	Code        ErrorCode              `json:"code"`
	Message     string                 `json:"message"`
	UserMessage string                 `json:"userMessage,omitempty"`
	Recovery    RecoveryAction         `json:"recovery,omitempty"`
	Retryable   bool                   `json:"retryable"`
	Details     map[string]interface{} `json:"details,omitempty"`
	RequestID   string                 `json:"requestId,omitempty"`
}

// ToErrorResponse converts a DomainError to an ErrorResponse.
func ToErrorResponse(err error, requestID string) ErrorResponse {
	de := AsDomainError(err)
	if de != nil {
		return ErrorResponse{
			Code:        de.Code(),
			Message:     de.Error(),
			UserMessage: de.UserMessage(),
			Recovery:    de.Recovery(),
			Retryable:   de.Retryable(),
			Details:     de.Details(),
			RequestID:   requestID,
		}
	}
	return ErrorResponse{}
}

// =============================================================================
// HELPER: Check if an error is retryable
// =============================================================================

// IsRetryable returns true if the error can be retried.
func IsRetryable(err error) bool {
	return AsDomainError(err).Retryable()
}

// GetRecoveryAction returns the recommended recovery action for an error.
func GetRecoveryAction(err error) RecoveryAction {
	return AsDomainError(err).Recovery()
}

// GetErrorCode returns the error code for an error.
func GetErrorCode(err error) ErrorCode {
	return AsDomainError(err).Code()
}
