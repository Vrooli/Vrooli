// Package failures owns the stable, redacted failure vocabulary shared by
// preflight, execution, health, and presentation. Human messages are evidence
// for an operator; Code and Scope are the durable contract.
package failures

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"
)

type Category string

const (
	CategoryDestination  Category = "destination"
	CategoryCredential   Category = "credential"
	CategoryRepository   Category = "repository"
	CategorySource       Category = "source"
	CategoryCapacity     Category = "capacity"
	CategoryPlatform     Category = "platform"
	CategoryExecution    Category = "execution"
	CategoryVerification Category = "verification"
	CategoryPersistence  Category = "persistence"
)

// Code is intentionally a string rather than an enum so new codes can be
// introduced without breaking old clients. These values are safe to persist
// and expose in JSON.
type Code string

const (
	// #nosec G101 -- these are public failure-code vocabulary values, never credentials.
	DestinationMissing      Code = "destination_missing"
	DestinationUnmounted    Code = "destination_unmounted"
	DestinationDirty        Code = "destination_dirty"
	DestinationReadOnly     Code = "destination_read_only"
	DestinationWrongDevice  Code = "destination_wrong_device"
	DestinationInaccessible Code = "destination_inaccessible"
	DestinationCapacity     Code = "destination_capacity"
	DestinationWriteProbe   Code = "destination_write_probe"
	CredentialMissing       Code = "credential_missing"    // #nosec G101 -- public failure vocabulary, not a credential.
	CredentialUnreadable    Code = "credential_unreadable" // #nosec G101 -- public failure vocabulary, not a credential.
	RepositoryInvalid       Code = "repository_invalid"
	// DestinationBusy: the destination did not answer in time. That says
	// nothing about the backups on it.
	DestinationBusy Code = "destination_busy"
	// EngineUnavailable: resource-kopia did not start, so nothing was looked at.
	EngineUnavailable Code = "engine_unavailable"
	SourceMissing     Code = "source_missing"
	// SourceEmpty: it is there, and what earlier backups have of it is gone.
	SourceEmpty         Code = "source_empty"
	SourceUnreadable    Code = "source_unreadable"
	SourceUnsupported   Code = "source_unsupported"
	SourceCaptureFailed Code = "source_capture_failed"
	UnsupportedPlatform Code = "unsupported_platform"
	Transient           Code = "transient"
	RetentionFailed     Code = "retention_failed"
	CleanupFailed       Code = "cleanup_failed"
	VerificationFailed  Code = "verification_failed"
	PersistenceFailed   Code = "persistence_failed"
	ProcessInterrupted  Code = "process_interrupted"
	Unknown             Code = "unknown"
)

type Scope string

const (
	ScopePlan        Scope = "plan"
	ScopeDestination Scope = "destination"
	ScopeTarget      Scope = "target"
	ScopeRun         Scope = "run"
)

// Cause is a redacted incident. Raw command output and secret values do not
// belong in this type.
type Cause struct {
	Code          Code
	Category      Category
	Scope         Scope
	Message       string
	NextAction    string
	Retryable     bool
	RetryAfter    time.Duration
	FirstObserved time.Time
	LastObserved  time.Time
	LastKnownGood time.Time
	DestinationID string
	TargetIDs     []string
}

func (c Cause) Error() string {
	if c.Message == "" {
		return string(c.Code)
	}
	return fmt.Sprintf("%s: %s", c.Code, c.Message)
}

// StoreUnreadable is proof that a repository can't be used as it is. A disk that
// is slow, or a command that did not run, never leads to it.
type StoreUnreadable struct {
	// Finding is safe to show to an operator.
	Finding string
	Err     error
}

func (e StoreUnreadable) Error() string {
	if e.Err == nil {
		return e.Finding
	}
	return e.Finding + ": " + e.Err.Error()
}

func (e StoreUnreadable) Unwrap() error { return e.Err }

// ClassifyCapture classifies a source-capture error. Unlike Classify it must
// never collapse an unrecognised failure into "backup operation failed": a
// capture error already identifies the failing target, and the bounded detail
// is what lets an operator fix the source instead of guessing.
func ClassifyCapture(err error) Cause {
	if err == nil {
		return Cause{}
	}
	if cause, ok := errors.AsType[Cause](err); ok {
		return cause // The source knows best what is wrong with it.
	}
	if errors.Is(err, fs.ErrNotExist) {
		return Cause{
			Code: SourceMissing, Category: CategorySource, Scope: ScopeTarget,
			Message:    "source path is missing: " + BoundedDetail(err),
			NextAction: "restore the source path or deregister the stale target",
		}
	}
	// Permission failures must be recognized before Classify's broad "stat"
	// match. Otherwise lstat(...): permission denied is reported as a missing
	// source, which sends owners down the wrong repair path and invites repeats.
	lower := strings.ToLower(err.Error())
	if strings.Contains(lower, "permission denied") || strings.Contains(lower, "operation not permitted") {
		return Cause{
			Code: SourceUnreadable, Category: CategorySource, Scope: ScopeTarget,
			Message:    "source tree cannot be read: " + BoundedDetail(err),
			NextAction: "restore owner-authorized read and traversal access to this source, or explicitly deregister it and leave coverage degraded",
		}
	}
	c := Classify(err)
	if c.Code != Unknown {
		return c
	}
	c.Code, c.Category, c.Scope = SourceCaptureFailed, CategorySource, ScopeTarget
	c.Message = "source capture failed: " + BoundedDetail(err)
	c.NextAction = "resolve the reported source error, then retry the plan"
	return c
}

// boundedDetailLimit caps raw error text carried into persisted evidence.
const boundedDetailLimit = 240

// BoundedDetail renders one bounded line from an error for operator evidence.
// It deliberately keeps no secret: callers only pass errors whose text is
// already operator-safe (paths and syscall messages, never credentials).
func BoundedDetail(err error) string {
	if err == nil {
		return ""
	}
	text := strings.Join(strings.Fields(err.Error()), " ")
	if len(text) > boundedDetailLimit {
		return text[:boundedDetailLimit] + "…"
	}
	return text
}

// TooSlow reports whether err only says that time ran out. Commands and other
// services pass that on as text.
func TooSlow(err error) bool {
	return err != nil && (errors.Is(err, context.DeadlineExceeded) || strings.Contains(strings.ToLower(err.Error()), "deadline exceeded"))
}

// interrupted reports whether err only says that the work was stopped.
func interrupted(err error, text string) bool {
	return errors.Is(err, context.Canceled) || strings.Contains(text, "context canceled") || strings.Contains(text, "signal: killed")
}

// Busy is the cause for a destination that did not answer in time.
func Busy() Cause {
	return Cause{
		Code: DestinationBusy, Category: CategoryDestination, Scope: ScopeDestination, Retryable: true,
		Message:    "the backup destination was too busy to answer in time; this says nothing about the backups on it",
		NextAction: "wait for other work on this drive to end; the backup is tried again automatically",
	}
}

// NothingLearned reports whether a failure with this code says nothing about
// the destination or the backups on it. Trying again later is all it takes.
func NothingLearned(code Code) bool {
	return code == DestinationBusy || code == EngineUnavailable
}

// engineDidNotStart recognizes what the CLI and the system say before any
// command of resource-kopia has run.
func engineDidNotStart(text string) bool {
	for _, said := range []string{"cli refresh", "cli-refresh", "cli build admission", "could not verify source freshness", "cli remains stale", "executable file not found"} {
		if strings.Contains(text, said) {
			return true
		}
	}
	return false
}

// engineTooOld recognizes a program that was asked for what only a newer one
// can do: a command or option of resource-kopia, or a repository that a newer
// kopia has written.
func engineTooOld(text string) bool {
	if !strings.Contains(text, "kopia") {
		return false
	}
	for _, said := range []string{"unknown command", "flag provided but not defined", "does not support feature"} {
		if strings.Contains(text, said) {
			return true
		}
	}
	return false
}

func onDestination(text string) bool {
	for _, word := range []string{"repo", "kopia", "destination", "volume", "filesystem"} {
		if strings.Contains(text, word) {
			return true
		}
	}
	return false
}

// Classify converts errors from resource adapters into the stable vocabulary.
// Matching is deliberately conservative and only uses lower-cased, bounded
// error text; callers should replace Message with a redacted operator message.
func Classify(err error) Cause {
	if err == nil {
		return Cause{}
	}
	if store, ok := errors.AsType[StoreUnreadable](err); ok {
		return Cause{
			Code: RepositoryInvalid, Category: CategoryRepository, Scope: ScopeDestination, Message: store.Finding,
			NextAction: "preserve repository bytes and credentials; resolve what cannot be read before writing backups",
		}
	}
	text := strings.ToLower(err.Error())
	c := Cause{Code: Unknown, Category: CategoryExecution, Scope: ScopeRun, Message: "backup operation failed"}
	switch {
	case strings.Contains(text, "credential is not configured"), strings.Contains(text, "passphrase") && strings.Contains(text, "not configured"):
		c.Code, c.Category, c.Scope = CredentialMissing, CategoryCredential, ScopeDestination
		c.Message, c.NextAction = "repository credential is unavailable", "restore the repository credential in the credential authority, then run readiness again"
	case strings.Contains(text, "credential authority"),
		strings.Contains(text, "read repository passphrase"),
		strings.Contains(text, "repository credential"):
		c.Code, c.Category, c.Scope = CredentialUnreadable, CategoryCredential, ScopeDestination
		c.Message, c.NextAction = "repository credential could not be read", "restore credential-authority access and retry readiness"
	// Its refusal explains itself at length, and mentions capacity and memory.
	case engineDidNotStart(text):
		c.Code, c.Scope, c.Retryable = EngineUnavailable, ScopeDestination, true
		c.Message, c.NextAction = "the backup program could not start; this says nothing about the backups", "the backup is tried again automatically; if this stays, check resource-kopia"
	// It names the repository or the command it was asked for, and is no word
	// about either.
	case engineTooOld(text):
		c.Code, c.Scope, c.Retryable = EngineUnavailable, ScopeDestination, true
		c.Message, c.NextAction = "the installed backup program is too old for this; this says nothing about the backups", "update resource-kopia and kopia; the backup is tried again automatically"
	// Before every other reading of the text: a command that ran out of time
	// or was stopped also names the repository it was asked about.
	case TooSlow(err) && onDestination(text):
		return Busy()
	case TooSlow(err), interrupted(err, text):
		c.Code, c.Category, c.Scope = ProcessInterrupted, CategoryExecution, ScopeRun
		c.Message, c.NextAction = "backup process was interrupted", "retry after the service is healthy"
	case strings.Contains(text, "not proven ready"), strings.Contains(text, "readiness is unknown"), strings.Contains(text, "filesystem health is not proven"):
		c.Code, c.Category, c.Scope = DestinationInaccessible, CategoryDestination, ScopeDestination
		c.Message, c.NextAction = "destination readiness could not be established", "inspect destination identity and filesystem readiness before retrying"
	case strings.Contains(text, "read-only"), strings.Contains(text, "read only"):
		c.Code, c.Category, c.Scope = DestinationReadOnly, CategoryDestination, ScopeDestination
		c.Message, c.NextAction = "destination is mounted read-only", "run destination readiness to attribute the cause, then remediate it under explicit confirmation"
	case strings.Contains(text, "not mounted"), strings.Contains(text, "unmounted"), strings.Contains(text, "no such file or directory"):
		c.Code, c.Category, c.Scope = DestinationUnmounted, CategoryDestination, ScopeDestination
		c.Message, c.NextAction = "destination is not mounted or its path is absent", "mount the intended volume, then recheck device identity and readiness"
	case strings.Contains(text, "dirty"), strings.Contains(text, "needs-check"), strings.Contains(text, "needs check"):
		c.Code, c.Category, c.Scope = DestinationDirty, CategoryDestination, ScopeDestination
		c.Message, c.NextAction = "destination filesystem reports a dirty or needs-check state", "check and repair the destination filesystem under explicit confirmation, then recheck readiness"
	case strings.Contains(text, "capacity"), strings.Contains(text, "storage cap"):
		c.Code, c.Category, c.Scope = DestinationCapacity, CategoryCapacity, ScopeDestination
		c.Message, c.NextAction = "destination capacity policy blocks this backup", "free capacity or change the destination policy deliberately"
	case strings.Contains(text, "repo status"), strings.Contains(text, "repository"), strings.Contains(text, "kopia"):
		c.Code, c.Category, c.Scope = RepositoryInvalid, CategoryRepository, ScopeDestination
		c.Message, c.NextAction = "repository readiness probe failed", "inspect the repository and credential reference before retrying"
	case strings.Contains(text, "no capturer"), strings.Contains(text, "unsupported source"):
		c.Code, c.Category, c.Scope = SourceUnsupported, CategorySource, ScopeTarget
		c.Message, c.NextAction = "source kind is not available on this platform", "use a supported source adapter or mark this target partial"

	case strings.Contains(text, "stat "), strings.Contains(text, "lstat "), strings.Contains(text, "source") && strings.Contains(text, "not found"):
		c.Code, c.Category, c.Scope = SourceMissing, CategorySource, ScopeTarget
		c.Message, c.NextAction = "source path is missing or inaccessible", "restore the source path or deregister the stale target"
	}
	return c
}
