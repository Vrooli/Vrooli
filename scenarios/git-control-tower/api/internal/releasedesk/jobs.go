package releasedesk

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"git-control-tower/internal/reviewjobs"
)

// Advisory operations recorded in gct_review_jobs. They share the staged
// message lifecycle: durable admission, claimed dispatch, a stable owner
// idempotency key, monotonic cancellation and background settlement.
const (
	OpAreaSummary = "release-area-summary"
	OpThemes      = "release-themes"
	OpDraft       = "release-draft"
	OpSection     = "release-section"

	PolicyVersion = "release-desk-v1"
	// PromptVersion invalidates cached summaries when prompts or validation
	// change meaningfully.
	PromptVersion = "release-extractive-v2"

	TierFast   = "fast"
	TierStrong = "strong"
)

// ProgramAdmission pins the exact declared program, actor and deadline before dispatch.
type ProgramAdmission struct {
	Digest     string `json:"digest"`
	Key        string `json:"key"`
	Deadline   string `json:"deadline"`
	AgentRunID string `json:"agent_run_id,omitempty"`
}

// Task is the immutable job input. Packet is the bounded model context; the
// desk validates the model's text against SourceIDs and AreaKeys.
type Task struct {
	PromptVersion string            `json:"prompt_version,omitempty"`
	Program       *ProgramAdmission `json:"program,omitempty"`
	Kind          string            `json:"kind"` // area, themes, draft, section
	Tier          string            `json:"tier"`
	RepositoryID  string            `json:"repository_id"`
	DeskID        string            `json:"desk_id"`
	AreaKey       string            `json:"area_key,omitempty"`
	Fingerprint   string            `json:"fingerprint,omitempty"`
	SectionID     string            `json:"section_id,omitempty"`
	Packet        json.RawMessage   `json:"packet"`
	SourceIDs     []string          `json:"source_ids,omitempty"`
	AreaKeys      []string          `json:"area_keys,omitempty"`
	Basis         map[string]string `json:"basis,omitempty"`
	Sources       []Source          `json:"sources,omitempty"`
	Omissions     []string          `json:"omissions,omitempty"`
}

// Source is one citable input. IDs are stable within a task.
type Source struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Reference string `json:"reference"`
	Title     string `json:"title"`
	Detail    string `json:"detail,omitempty"`
	Excerpt   string `json:"excerpt,omitempty"`
}

func (t Task) operation() string {
	switch t.Kind {
	case "area":
		return OpAreaSummary
	case "themes":
		return OpThemes
	case "draft":
		return OpDraft
	default:
		return OpSection
	}
}

// Execution is the provider's authoritative view of one workflow execution.
// Text is the raw final result; the desk never trusts it before validation.
type Execution struct {
	WallTimeMillis int64
	ID             string
	Status         string // queued, running, cancelling, succeeded, failed, cancelled
	Text           string
	Error          string
	ErrorCode      string
	Retryable      bool
	TokensUsed     int64
	TokensKnown    bool
	ChargeMicroUSD int64
	ChargeKnown    bool
}

// Provider runs text-only workflows. Start must honor key as an owner-side
// idempotency key so a retried dispatch adopts the same execution.
type Provider interface {
	Start(ctx context.Context, task Task, key string) (Execution, error)
	Get(ctx context.Context, id string, task Task) (Execution, error)
	Cancel(ctx context.Context, id string, task Task) (Execution, error)
}

// CredentialChecker is implemented by providers that act only with the
// caller's own credentials. CanStart reports whether ctx carries credentials
// the provider can forward; without them the desk makes no provider call, so
// a credential-less reader never turns queued work into failed dispatches.
type CredentialChecker interface {
	CanStart(ctx context.Context) bool
}

// WaitingForCredentials explains a run that cannot advance for this reader.
const WaitingForCredentials = "Waiting for a signed-in reader: GCT forwards only the current reader’s verified credentials and never stores them. Keep the desk open to continue."

// PermanentError marks a dispatch refusal that a retry with the same input
// cannot fix.
type PermanentError struct{ Err error }

func (e PermanentError) Error() string { return e.Err.Error() }
func (e PermanentError) Unwrap() error { return e.Err }

// Runner advances release jobs one lifecycle step at a time.
type Runner struct {
	Jobs     *reviewjobs.Store
	Provider Provider
	Validate func(Task, Execution) (string, error)
	NewID    func(prefix string) string
}

// ResultError is a validation refusal of a model result.
type ResultError struct {
	Code    string
	Message string
}

func (e ResultError) Error() string { return e.Message }

func digestOf(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func shortDigest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])[:20]
}

// Admit durably creates (or adopts) the job for requestKey.
func (r *Runner) Admit(ctx context.Context, task Task, requestKey string) (reviewjobs.Job, error) {
	raw, err := json.Marshal(task)
	if err != nil {
		return reviewjobs.Job{}, err
	}
	if len(raw) > 1<<20 {
		return reviewjobs.Job{}, fmt.Errorf("release job input exceeds 1 MiB")
	}
	idempotency := "release:" + task.RepositoryID + ":" + task.DeskID + ":" + task.Kind + ":" + requestKey
	inputDigest := digestOf(raw)
	// Admission identity is frozen alongside the payload and survives both
	// caller disconnects and process restarts. A pre-existing row owns its
	// original route, including legacy Agent Manager dispatches with no handle.
	if p, ok := r.Provider.(interface {
		Prepare(context.Context, string) (*ProgramAdmission, error)
	}); ok {
		existing, readErr := r.Jobs.GetByIdempotency(ctx, idempotency)
		if readErr == nil {
			if existing.InputDigest != inputDigest {
				return reviewjobs.Job{}, fmt.Errorf("%w: request key reused for different input", ErrConflict)
			}
			return existing, nil
		}
		if !errors.Is(readErr, sql.ErrNoRows) {
			return reviewjobs.Job{}, readErr
		}
		task.Program, err = p.Prepare(ctx, idempotency)
		if err != nil {
			return reviewjobs.Job{}, err
		}
	}
	// Bind cached results to the prompt used at admission. A pre-upgrade
	// job may still return its old result after the new server starts.
	task.PromptVersion = PromptVersion
	raw, err = json.Marshal(task)
	if err != nil {
		return reviewjobs.Job{}, err
	}
	job := reviewjobs.Job{
		ID: r.NewID("release-"), IdempotencyKey: idempotency, InputDigest: inputDigest, InputJSON: string(raw),
		Operation: task.operation(), RepositoryID: task.RepositoryID, PolicyVersion: PolicyVersion, State: reviewjobs.Queued,
	}
	return r.createIdempotent(ctx, job)
}

func decodeTask(job reviewjobs.Job) (Task, error) {
	var task Task
	if err := json.Unmarshal([]byte(job.InputJSON), &task); err != nil {
		return Task{}, fmt.Errorf("decode release job input: %w", err)
	}
	return task, nil
}

// Cancel records a monotonic cancellation; Advance finishes it with the owner.
func (r *Runner) Cancel(ctx context.Context, job reviewjobs.Job) (reviewjobs.Job, error) {
	if job.State.Terminal() {
		return job, nil
	}
	if err := r.Jobs.RequestAdvisoryCancel(ctx, job.ID, job.RepositoryID); err != nil {
		return reviewjobs.Job{}, err
	}
	saved, err := r.Jobs.Get(ctx, job.ID)
	if err != nil {
		return reviewjobs.Job{}, err
	}
	return r.Advance(ctx, saved.ID)
}

// Advance performs exactly one owner interaction for a job and records it.
func (r *Runner) Advance(ctx context.Context, id string) (reviewjobs.Job, error) {
	job, err := r.Jobs.Get(ctx, id)
	if err != nil {
		return reviewjobs.Job{}, err
	}
	if job.State.Terminal() || job.State == reviewjobs.AwaitingProvider {
		return job, nil
	}
	task, err := decodeTask(job)
	if err != nil {
		return job, err
	}
	if r.Provider == nil {
		return r.providerUnavailable(ctx, job)
	}
	if job.CancelRequested {
		return r.finishCancel(ctx, job, task)
	}
	if job.ExecutionID == "" {
		return r.dispatch(ctx, job, task)
	}
	ex, err := r.Provider.Get(ctx, job.ExecutionID, task)
	if err != nil {
		return r.recordStatusReadFailure(ctx, job, err)
	}
	return r.record(ctx, job, task, ex)
}

// recordStatusReadFailure keeps the owner handle and active lifecycle intact,
// while making a transient inability to observe it visible to the operator.
// The next Advance still reads this same execution; it never dispatches a new
// one. Identical consecutive failures do not churn the durable row.
func (r *Runner) recordStatusReadFailure(ctx context.Context, job reviewjobs.Job, cause error) (reviewjobs.Job, error) {
	next := job
	switch connect.CodeOf(cause) {
	case connect.CodeNotFound:
		next.ErrorCode = "execution_missing"
		next.Error = "The release text provider no longer has the saved execution. This job is stale; no replacement was started."
		next.Retryable = false
		if err := next.Transition(reviewjobs.Stale); err != nil {
			return job, err
		}
	case connect.CodeUnauthenticated, connect.CodePermissionDenied:
		next.ErrorCode = "authentication_required"
		next.Error = "The release text provider could not verify access to this execution. Restore access to continue checking the same execution."
		next.Retryable = true
	default:
		next.ErrorCode = "execution_status_unavailable"
		next.Error = "The release text provider could not confirm this execution's status. GCT will check the same execution again."
		next.Retryable = true
	}
	if job.State == next.State && job.ErrorCode == next.ErrorCode && job.Error == next.Error && job.Retryable == next.Retryable {
		return job, nil
	}
	changed, err := r.Jobs.UpdateAdvisory(ctx, job, next)
	if err != nil {
		return job, err
	}
	if !changed {
		return r.Jobs.Get(ctx, job.ID)
	}
	return r.Jobs.Get(ctx, job.ID)
}

func (r *Runner) dispatch(ctx context.Context, job reviewjobs.Job, task Task) (reviewjobs.Job, error) {
	claimed, changed, err := r.Jobs.ClaimAdvisoryDispatch(ctx, job)
	if err != nil {
		return job, err
	}
	if !changed {
		return r.Jobs.Get(ctx, job.ID)
	}
	if claimed.CancelRequested {
		return r.finishCancel(ctx, claimed, task)
	}
	attempted, marked, err := r.Jobs.MarkAdvisoryDispatchAttempt(ctx, claimed)
	if err != nil {
		return claimed, err
	}
	if !marked {
		return r.Jobs.Get(ctx, job.ID)
	}
	ex, err := r.Provider.Start(ctx, task, attempted.IdempotencyKey)
	if err != nil {
		var permanent PermanentError
		if errors.As(err, &permanent) {
			next := attempted
			_ = next.Transition(reviewjobs.Failed)
			next.ErrorCode, next.Error, next.Retryable = "dispatch_refused", permanent.Error(), true
			next.ExecutionStarted, next.ExecutionStartedKnown = false, true
			if _, updateErr := r.Jobs.UpdateAdvisory(ctx, attempted, next); updateErr != nil {
				return attempted, updateErr
			}
			return r.Jobs.Get(ctx, job.ID)
		}
		// Unconfirmed dispatch: keep the row in dispatching. The next advance
		// reuses the same owner idempotency key and adopts any accepted run.
		next := attempted
		next.ErrorCode, next.Error = "dispatch_unconfirmed", "The release text provider did not confirm the start: "+boundText(err.Error(), 300)
		if _, updateErr := r.Jobs.UpdateAdvisory(ctx, attempted, next); updateErr != nil {
			return attempted, updateErr
		}
		return r.Jobs.Get(ctx, job.ID)
	}
	return r.record(ctx, attempted, task, ex)
}

func (r *Runner) finishCancel(ctx context.Context, job reviewjobs.Job, task Task) (reviewjobs.Job, error) {
	if job.ExecutionID == "" {
		if job.DispatchAttemptedKnown && !job.DispatchAttempted || job.State == reviewjobs.Queued {
			return r.cancelBeforeStart(ctx, job)
		}
		// A start may have reached the owner: adopt it by key, then cancel.
		ex, err := r.recoverExecution(ctx, task, job.IdempotencyKey)
		if err != nil {
			return job, nil
		}
		job.ExecutionID = ex.ID
	}
	ex, err := r.Provider.Cancel(ctx, job.ExecutionID, task)
	if err != nil {
		return job, nil
	}
	if !slices.Contains([]string{"cancelled", "failed", "succeeded"}, ex.Status) {
		next := job
		next.ExecutionID = ex.ID
		if job.State != reviewjobs.Cancelling {
			if err := next.Transition(reviewjobs.Cancelling); err != nil {
				return job, nil
			}
		}
		_, _ = r.Jobs.UpdateAdvisory(ctx, job, next)
		return r.Jobs.Get(ctx, job.ID)
	}
	ex.Status = "cancelled"
	return r.record(ctx, job, task, ex)
}

// record maps an owner observation onto the durable job row.
func (r *Runner) record(ctx context.Context, job reviewjobs.Job, task Task, ex Execution) (reviewjobs.Job, error) {
	if job.ExecutionID != "" && ex.ID != "" && ex.ID != job.ExecutionID {
		return job, fmt.Errorf("owner returned a different execution handle; the original is retained")
	}
	next := job
	if ex.ID != "" {
		next.ExecutionID = ex.ID
	}
	next.TokensUsed, next.TokensKnown = ex.TokensUsed, ex.TokensKnown
	next.ChargeMicroUSD, next.ChargeKnown = ex.ChargeMicroUSD, ex.ChargeKnown
	next.ErrorCode, next.Error, next.Retryable = "", "", false
	target := r.observeExecution(&next, task, ex)
	if job.State != target {
		if err := next.Transition(target); err != nil {
			return job, err
		}
	}
	if _, err := r.Jobs.UpdateAdvisory(ctx, job, next); err != nil {
		return job, err
	}
	return r.Jobs.Get(ctx, job.ID)
}

func mustJSON(v any) string {
	data, _ := json.Marshal(v)
	return string(data)
}

// GetJob reads a release job, mapping a missing row to ErrNotFound.
func (r *Runner) GetJob(ctx context.Context, id string) (reviewjobs.Job, error) {
	if strings.TrimSpace(id) == "" {
		return reviewjobs.Job{}, ErrNotFound
	}
	job, err := r.Jobs.Get(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return reviewjobs.Job{}, ErrNotFound
	}
	return job, err
}

func jobDuration(job reviewjobs.Job) time.Duration {
	if job.UpdatedAt.IsZero() || job.CreatedAt.IsZero() {
		return 0
	}
	return job.UpdatedAt.Sub(job.CreatedAt)
}

func (r *Runner) providerUnavailable(ctx context.Context, job reviewjobs.Job) (reviewjobs.Job, error) {
	next := job
	if job.ExecutionID == "" && job.State == reviewjobs.Queued {
		_ = next.Transition(reviewjobs.Failed)
		next.ErrorCode, next.Error, next.Retryable = "provider_unavailable", "The release text provider is unavailable. No AI work was started.", true
		next.ExecutionStarted, next.ExecutionStartedKnown = false, true
		next.TokensUsed, next.TokensKnown, next.ChargeMicroUSD, next.ChargeKnown = 0, true, 0, true
		if _, err := r.Jobs.UpdateAdvisory(ctx, job, next); err != nil {
			return job, err
		}
	}
	return r.Jobs.Get(ctx, job.ID)
}

func (r *Runner) createIdempotent(ctx context.Context, job reviewjobs.Job) (reviewjobs.Job, error) {
	created, _, err := r.Jobs.Create(ctx, job)
	if err != nil {
		return reviewjobs.Job{}, err
	}
	if created.InputDigest != job.InputDigest {
		return reviewjobs.Job{}, fmt.Errorf("%w: request key reused for different input", ErrConflict)
	}

	return created, nil
}

func (r *Runner) cancelBeforeStart(ctx context.Context, job reviewjobs.Job) (reviewjobs.Job, error) {
	next := job
	if job.State != reviewjobs.Cancelled {
		if err := next.Transition(reviewjobs.Cancelled); err != nil {
			return job, err
		}
		next.ExecutionStarted, next.ExecutionStartedKnown = false, true
		if _, err := r.Jobs.UpdateAdvisory(ctx, job, next); err != nil {
			return job, err
		}
	}

	return r.Jobs.Get(ctx, job.ID)
}

func (r *Runner) recoverExecution(ctx context.Context, task Task, key string) (Execution, error) {
	if closer, ok := r.Provider.(interface {
		Close(context.Context, Task, string) (Execution, error)
	}); ok && task.Program != nil {
		return closer.Close(ctx, task, key)
	}
	return r.Provider.Start(ctx, task, key)
}

func (r *Runner) observeExecution(next *reviewjobs.Job, task Task, ex Execution) reviewjobs.State {
	var target reviewjobs.State
	switch ex.Status {
	case "queued", "running", "awaiting_input":
		target = reviewjobs.Running
		next.ExecutionStarted, next.ExecutionStartedKnown = true, true
	case "cancelling":
		target = reviewjobs.Cancelling
	case "succeeded":
		next.ExecutionStarted, next.ExecutionStartedKnown = true, true
		result, err := r.Validate(task, ex)
		if err != nil {
			target = reviewjobs.Failed
			var refused ResultError
			if errors.As(err, &refused) {
				next.ErrorCode, next.Error = refused.Code, refused.Message
			} else {
				next.ErrorCode, next.Error = "invalid_result", err.Error()
			}
			next.Retryable = true
			// Keep the raw text for diagnosis; it is never applied.
			next.ResultJSON = mustJSON(map[string]string{"rejected_text": boundText(ex.Text, 16000)})
		} else {
			target = reviewjobs.Succeeded
			next.ResultJSON = result
		}
	case "cancelled":
		target = reviewjobs.Cancelled
		next.Error = ex.Error
	default:
		target = reviewjobs.Failed
		next.ErrorCode, next.Error, next.Retryable = ex.ErrorCode, ex.Error, true
		if next.Error == "" {
			next.Error = "The AI job failed without an owner message."
		}
	}

	return target
}
