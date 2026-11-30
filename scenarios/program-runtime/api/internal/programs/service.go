// Package programs accepts bounded programs, executes them through a kernel
// seam, and retains a compact provenance-bearing corpus.
package programs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/santhosh-tekuri/jsonschema/v5"
	programsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/programs"
	telemetryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/telemetry"
	"program-runtime/internal/contracts"
	"program-runtime/internal/jsoncheck"
	"program-runtime/internal/shapes"
)

var ErrProgramNotFound = errors.New("program not found")

// ErrOutputSchemaMismatch means execution produced output outside the pinned
// declared contract. It says nothing about any effects that already occurred.
var (
	ErrOutputSchemaMismatch    = errors.New("declared output does not match the pinned output schema; inspect output and owner effects before retry")
	ErrDeclaredOutputTruncated = errors.New("declared output exceeded its capture limit; inspect output and owner effects before retry")
)

// ValidateOutputSchema checks one captured JSON object without rounding JSON
// numbers or accepting duplicate keys. The caller owns capture-size limits.
func ValidateOutputSchema(schema *jsonschema.Schema, captured string) error {
	if schema == nil {
		return nil
	}
	var envelope map[string]any
	decoder := json.NewDecoder(strings.NewReader(captured))
	decoder.UseNumber()
	decodeErr := decoder.Decode(&envelope)
	var extra any
	endErr := decoder.Decode(&extra)
	if decodeErr != nil || envelope == nil || endErr != io.EOF || jsoncheck.UniqueKeys([]byte(captured)) != nil || schema.Validate(envelope) != nil {
		return ErrOutputSchemaMismatch
	}
	return nil
}

type Runner interface {
	Execute(context.Context, string, string, bool) (Result, error)
}

// oneShotContextKey is set only after the owner consumes a sealed session admission.
type oneShotContextKey struct{}

type ExecutionLimits struct {
	Wall time.Duration
	CPU  time.Duration
	// DeclaredContract is supplied by the owner from the pinned declaration,
	// never by ad-hoc source. It configures the kernel helper for this call.
	DeclaredContract *HelperContract
}

type HelperContract struct {
	Version string          `json:"version"`
	Outputs json.RawMessage `json:"outputs"`
}

type BudgetedRunner interface {
	ExecuteWithMetadataAndLimits(context.Context, string, string, string, string, bool, ExecutionLimits) (Result, error)
}

// CallerBudgetedRunner is the additive runner seam for caller attribution.
// Older test runners may implement BudgetedRunner only and therefore retain
// the honest zero-value caller block.
type CallerBudgetedRunner interface {
	ExecuteWithMetadataAndLimitsAndCaller(context.Context, string, string, string, string, Caller, bool, ExecutionLimits) (Result, error)
}

type UsageSampler interface {
	CPUTime(string) (time.Duration, bool)
}

type ShapeSink interface {
	Observe(context.Context, string, string, programsv1.Provenance, time.Time) (shapes.Outcome, error)
}

type MetadataRunner interface {
	ExecuteWithMetadata(context.Context, string, string, string, string, bool) (Result, error)
}

type Result struct {
	Stdout            string
	ContextBytes      int64
	AgentBytes        int64
	MaterializedBytes int64
	OutputLimitBytes  int64
	Invocations       []Invocation
	// LearningJSON is the kernel's learn.* receipt as compact JSON, or "" when
	// the program used no learn verb.
	LearningJSON string
}

// UsageReceipt is captured by the runtime owner while the session still exists.
// It is deliberately absent for reused sessions because their aggregate meters
// cannot be attributed to one submission safely.
type UsageReceipt struct {
	Tokens, ChargeMicros               int64
	AccountingComplete, ChargeMeasured bool
	Basis                              string
}

// compactLearningJSON canonicalises the kernel's learning receipt. A missing,
// null, or malformed receipt yields "" rather than a partial document.
func compactLearningJSON(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var buffer bytes.Buffer
	if err := json.Compact(&buffer, trimmed); err != nil {
		return ""
	}
	return buffer.String()
}

type Options struct {
	OnTerminal      func(context.Context, string) error
	Clock           func() time.Time
	Runner          Runner
	ValidateSession func(string) bool
	// AuthorizeSession consumes an owner-private single-execution admission and
	// returns true only for a sealed fresh session.
	AuthorizeSession func(context.Context, string) (bool, error)
	Store            SQLExecutor
	RecordMemory     func(string, int64)
	ExecutionBudget  func(string) (ExecutionLimits, error)
	ChargeExecution  func(string, time.Duration, time.Duration) error
	UsageReceipt     func(context.Context, string) (UsageReceipt, error)
	// LibraryVersion is captured at submission time so a running session never
	// silently hot-swaps its program-library view.
	LibraryVersion func(string) string
	Events         interface {
		Append(*telemetryv1.ProgramEvent)
	}
	Preflight        func(string) []*programsv1.Diagnostic
	PreflightSession func(context.Context, string, string, []BindingSpec) []*programsv1.Diagnostic
	RecordUnresolved func(context.Context, string, string, string) error
	ShapeSink        ShapeSink
	ContractIndex    *contracts.Index
	// ProgramLeaseScope brackets one admitted program execution. The returned
	// cleanup releases demand leases when success, failure, or cancellation makes
	// the program terminal.
	ProgramLeaseScope func(context.Context, string, string) func()
}

type Service struct {
	onTerminal       func(context.Context, string) error
	clock            func() time.Time
	runner           Runner
	validateSession  func(string) bool
	authorizeSession func(context.Context, string) (bool, error)
	recordMemory     func(string, int64)
	executionBudget  func(string) (ExecutionLimits, error)
	chargeExecution  func(string, time.Duration, time.Duration) error
	usageReceipt     func(context.Context, string) (UsageReceipt, error)
	libraryVersion   func(string) string
	events           interface {
		Append(*telemetryv1.ProgramEvent)
	}
	preflight         func(string) []*programsv1.Diagnostic
	preflightSession  func(context.Context, string, string, []BindingSpec) []*programsv1.Diagnostic
	recordUnresolved  func(context.Context, string, string, string) error
	repo              Repository
	shapeSink         ShapeSink
	contractIndex     *contracts.Index
	programLeaseScope func(context.Context, string, string) func()
	eventSequence     atomic.Int64

	// terminalWaiters is the notification side of WaitForProgram. One API
	// process owns the runner, so every terminal transition happens in this
	// process and an in-process broadcast is complete — no store polling, and
	// no client-side loop.
	waiterMu        sync.Mutex
	terminalWaiters map[string][]chan struct{}
}

// HasSessionAuthorizer indicates whether sealed sessions can be admitted safely.
func (s *Service) HasSessionAuthorizer() bool { return s != nil && s.authorizeSession != nil }

// Identity names the exact declared contract that produced an execution.
// Ad-hoc submissions intentionally leave these fields empty.
type Identity struct {
	ProgramName       string
	ProgramDigest     string
	IdempotencyKey    string
	AdmissionDeadline string
	Grants            []string
	BindingScope      bool
	DeclaredBindings  []BindingSpec
	HelperContract    *HelperContract
	OutputSchema      *jsonschema.Schema
}

// Caller identifies the actor and harness that explicitly requested a run.
// Empty fields mean that the caller did not supply that value.
type Caller struct {
	RunID        string
	AgentProfile string
	SkillID      string
	Harness      string
}

func NewService(options Options) *Service {
	clock := options.Clock
	if clock == nil {
		clock = func() time.Time { return time.Now().UTC() }
	}
	repo := Repository(newMemoryRepository())
	if options.Store != nil {
		repo = NewRepository(options.Store)
	}
	return &Service{onTerminal: options.OnTerminal, clock: clock, runner: options.Runner, validateSession: options.ValidateSession, authorizeSession: options.AuthorizeSession, recordMemory: options.RecordMemory, executionBudget: options.ExecutionBudget, chargeExecution: options.ChargeExecution, usageReceipt: options.UsageReceipt, libraryVersion: options.LibraryVersion, events: options.Events, preflight: options.Preflight, preflightSession: options.PreflightSession, recordUnresolved: options.RecordUnresolved, shapeSink: options.ShapeSink, contractIndex: options.ContractIndex, programLeaseScope: options.ProgramLeaseScope, repo: repo}
}

// RecoverInterrupted must run before registering handlers or accepting submissions.
// It does not retry programs: an interrupted write may already have taken effect.
func (s *Service) RecoverInterrupted(ctx context.Context) (int64, error) {
	return s.repo.InterruptUnfinished(ctx, s.clock().UTC().Format(time.RFC3339Nano))
}

func (s *Service) SubmitWithDiagnostics(ctx context.Context, sessionID, source string, provenance programsv1.Provenance, includeMaterialized bool, explain bool, async ...bool) (*programsv1.Program, []*programsv1.Diagnostic, error) {
	return s.SubmitDeclared(ctx, sessionID, source, provenance, includeMaterialized, explain, Identity{}, Caller{}, async...)
}

// SubmitDeclared persists a program with the caller's declared-program
// identity. The identity is copied to lifecycle events before the session can
// be reclaimed, so portfolio attribution does not depend on session state.
func (s *Service) SubmitDeclared(ctx context.Context, sessionID, source string, provenance programsv1.Provenance, includeMaterialized bool, explain bool, identity Identity, caller Caller, async ...bool) (*programsv1.Program, []*programsv1.Diagnostic, error) {
	if replay, err := s.ReplayDeclared(ctx, source, provenance, includeMaterialized, identity, caller); err != nil || replay != nil {
		return replay, nil, err
	}
	if strings.TrimSpace(sessionID) == "" {
		return nil, nil, errors.New("session_id is required")
	}
	if s.validateSession != nil && !s.validateSession(sessionID) {
		return nil, nil, errors.New("session not found or reclaimed")
	}
	if s.validateSession != nil && s.authorizeSession == nil {
		return nil, nil, errors.New("session admission authorization is unavailable")
	}
	if s.authorizeSession != nil {
		oneShot, err := s.authorizeSession(ctx, sessionID)
		if err != nil {
			return nil, nil, err
		}
		if oneShot {
			ctx = context.WithValue(ctx, oneShotContextKey{}, true)
		}
	}
	if strings.TrimSpace(source) == "" {
		return nil, nil, errors.New("source is required")
	}
	if provenance == programsv1.Provenance_PROVENANCE_UNSPECIFIED {
		return nil, nil, errors.New("provenance is required")
	}
	diagnostics := []*programsv1.Diagnostic(nil)
	if s.preflightSession != nil {
		bindings := identity.DeclaredBindings
		if identity.BindingScope && bindings == nil {
			bindings = make([]BindingSpec, 0)
		}
		diagnostics = s.preflightSession(ctx, sessionID, source, bindings)
	} else if s.preflight != nil {
		diagnostics = s.preflight(source)
	}
	if explain || hasDiagnosticErrors(diagnostics) {
		now := s.clock().UTC().Format(time.RFC3339Nano)
		attribution := attributedCaller(ctx, caller)
		p := &programsv1.Program{Id: submissionID(identity), SessionId: sessionID, Source: source, Provenance: provenance, CreatedAt: now, CompletedAt: now, Status: programsv1.ProgramStatus_PROGRAM_STATUS_FAILED, OutputLimitBytes: 4096, FailureShape: preflightCause(diagnostics), FailureCause: preflightFailureCause(diagnostics), ProgramName: identity.ProgramName, ProgramDigest: identity.ProgramDigest, CallerRunId: attribution.RunID, CallerAgentProfile: attribution.AgentProfile, CallerSkillId: attribution.SkillID, CallerHarness: attribution.Harness, CallerIdentityVerified: hasVerifiedCallerIdentity(ctx)}
		if includeMaterialized {
			p.OutputLimitBytes = 65536
		}
		if explain && !hasDiagnosticErrors(diagnostics) {
			p.Status = programsv1.ProgramStatus_PROGRAM_STATUS_ACCEPTED
			p.CompletedAt = ""
			p.FailureShape = ""
			p.FailureCause = programsv1.FailureCause_FAILURE_CAUSE_UNSPECIFIED
		}
		if len(diagnostics) > 0 {
			p.FailureDetail = diagnostics[0].GetMessage()
			for _, diagnostic := range diagnostics {
				// Only an unreachable capability belongs in the ledger. A
				// protected-name assignment names something that resolves, so
				// recording it would corrupt the Act denominator's evidence.
				if IsUnresolvedNameDiagnostic(diagnostic) && s.recordUnresolved != nil {
					_ = s.recordUnresolved(ctx, sessionID, diagnostic.GetName(), provenance.String())
				}
			}
		}
		if !explain {
			admitted, created, err := s.admitProgram(ctx, p, includeMaterialized, identity, caller)
			if err != nil || !created {
				return admitted, diagnostics, err
			}
			s.emitLifecycle(p, telemetryv1.EventKind_PROGRAM_SUBMITTED)
			s.emitLifecycle(p, telemetryv1.EventKind_PROGRAM_FAILED)
		}
		return clone(p), diagnostics, nil
	}

	p, _, err := s.submit(ctx, sessionID, source, provenance, includeMaterialized, identity, caller, async...)
	return p, diagnostics, err
}

func (s *Service) Submit(ctx context.Context, sessionID, source string, provenance programsv1.Provenance, includeMaterialized bool, async ...bool) (*programsv1.Program, error) {
	p, _, err := s.SubmitWithDiagnostics(ctx, sessionID, source, provenance, includeMaterialized, false, async...)
	return p, err
}

func (s *Service) submit(ctx context.Context, sessionID, source string, provenance programsv1.Provenance, includeMaterialized bool, identity Identity, caller Caller, async ...bool) (*programsv1.Program, []*programsv1.Diagnostic, error) {
	if strings.TrimSpace(sessionID) == "" {
		return nil, nil, errors.New("session_id is required")
	}
	if s.validateSession != nil && !s.validateSession(sessionID) {
		return nil, nil, errors.New("session not found or reclaimed")
	}
	if strings.TrimSpace(source) == "" {
		return nil, nil, errors.New("source is required")
	}
	if provenance == programsv1.Provenance_PROVENANCE_UNSPECIFIED {
		return nil, nil, errors.New("provenance is required")
	}

	now := s.clock().UTC().Format(time.RFC3339Nano)
	attribution := attributedCaller(ctx, caller)
	p := &programsv1.Program{Id: submissionID(identity), SessionId: sessionID, Source: source, Provenance: provenance, CreatedAt: now, Status: programsv1.ProgramStatus_PROGRAM_STATUS_ACCEPTED, OutputLimitBytes: 4096, ProgramName: identity.ProgramName, ProgramDigest: identity.ProgramDigest, CallerRunId: attribution.RunID, CallerAgentProfile: attribution.AgentProfile, CallerSkillId: attribution.SkillID, CallerHarness: attribution.Harness, CallerIdentityVerified: hasVerifiedCallerIdentity(ctx)}
	if s.libraryVersion != nil {
		p.LibraryVersion = s.libraryVersion(sessionID)
	}
	if includeMaterialized {
		p.OutputLimitBytes = 65536
	}
	admitted, created, err := s.admitProgram(ctx, p, includeMaterialized, identity, caller)
	if err != nil || !created {
		return admitted, nil, err
	}
	s.emitLifecycle(p, telemetryv1.EventKind_PROGRAM_SUBMITTED)
	s.emitLifecycle(p, telemetryv1.EventKind_PROGRAM_ACCEPTED)
	if len(async) > 0 && async[0] {
		// Async programs outlive the submitting RPC by design. Preserve request
		// values for logging/tracing, but do not let client disconnects cancel
		// accepted work; the execution budget remains the authoritative bound.
		// #nosec G118 -- accepted async work is intentionally detached from the RPC.
		// Execution owns a private snapshot. The submission response may be
		// cloned or inspected by the caller while the runner updates status and
		// progress; sharing p here would create a data race and expose partial
		// state across the RPC boundary.
		execution := clone(p)
		declaredBindings := cloneDeclaredBindings(identity)
		go s.execute(context.WithoutCancel(ctx), execution, includeMaterialized, identity.HelperContract, identity.OutputSchema, declaredBindings, identity.BindingScope)
		return clone(p), nil, nil
	}
	// A synchronous submission is bounded well inside the HTTP write deadline.
	// Without this the handler could outlive the deadline, the connection was
	// severed mid-write, and the caller saw `unexpected EOF` — a string outside
	// the closed failure-cause vocabulary that named neither the limit nor the
	// remedy. Exceeding the bound is now a typed `deadline_exceeded` that names
	// the async path, and the program keeps running under its session budget
	// rather than being discarded.
	syncCtx, cancel := context.WithTimeout(ctx, SyncExecutionBudget)
	defer cancel()
	done := make(chan struct{})
	// #nosec G118 -- the goroutine is bounded by the session execution budget.
	execution := clone(p)
	go func() {
		defer close(done)
		s.execute(context.WithoutCancel(ctx), execution, includeMaterialized, identity.HelperContract, identity.OutputSchema, cloneDeclaredBindings(identity), identity.BindingScope)
	}()
	select {
	case <-done:
		return clone(execution), nil, nil
	case <-syncCtx.Done():
		// Do not inspect execution while its goroutine is still running. The
		// original admission snapshot accurately reports a pending run, and the
		// caller can retrieve its terminal state through WaitForProgram.
		pending := clone(p)
		return pending, nil, &SyncDeadlineExceededError{Limit: SyncExecutionBudget, ProgramID: p.Id}
	}
}

// SyncExecutionBudget bounds a synchronous submission. It mirrors
// budgets.SyncSubmit; the value is duplicated here rather than imported to keep
// internal/programs free of a dependency on the handler-side budget package,
// and TestSyncExecutionBudgetMatchesTheLadder pins the two together.
const SyncExecutionBudget = 2 * time.Minute

// SyncDeadlineExceededError reports that a synchronous submission outran its
// bound. The program is still running: it is addressable by id through
// WaitForProgram, which is what the message tells the caller to do.
type SyncDeadlineExceededError struct {
	Limit     time.Duration
	ProgramID string
}

func (e *SyncDeadlineExceededError) Error() string {
	return fmt.Sprintf(
		"deadline_exceeded: synchronous submission exceeded %s; the program is still running as %s — "+
			"resubmit with --async and block once with `programs wait`",
		e.Limit, e.ProgramID)
}

func hasDiagnosticErrors(diagnostics []*programsv1.Diagnostic) bool {
	for _, diagnostic := range diagnostics {
		if diagnostic != nil && diagnostic.GetSeverity() == "error" {
			return true
		}
	}
	return false
}

func cloneDeclaredBindings(identity Identity) []BindingSpec {
	if identity.DeclaredBindings == nil {
		if identity.BindingScope {
			return make([]BindingSpec, 0)
		}
		return nil
	}
	return append(make([]BindingSpec, 0, len(identity.DeclaredBindings)), identity.DeclaredBindings...)
}

func (s *Service) execute(ctx context.Context, p *programsv1.Program, includeMaterialized bool, helperContract *HelperContract, outputSchema *jsonschema.Schema, declaredBindings []BindingSpec, bindingScope bool) {
	defer func() {
		if s.onTerminal != nil {
			_ = s.onTerminal(context.Background(), p.Id)
		}
	}()
	started := s.clock()
	p.Status = programsv1.ProgramStatus_PROGRAM_STATUS_RUNNING
	_ = s.repo.Save(context.Background(), p)
	s.emitLifecycle(p, telemetryv1.EventKind_PROGRAM_RUNNING)
	limits := ExecutionLimits{}
	if s.executionBudget != nil {
		if value, err := s.executionBudget(p.SessionId); err != nil {
			p.WallTimeMillis = time.Since(started).Milliseconds()
			s.fail(p, err)
			return
		} else {
			limits = value
		}
	}
	limits.DeclaredContract = helperContract
	if s.programLeaseScope != nil {
		if release := s.programLeaseScope(ctx, p.SessionId, p.Id); release != nil {
			defer release()
		}
	}
	if limits.Wall > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, limits.Wall)
		defer cancel()
	}
	var result Result
	var runErr error
	var cpuBefore time.Duration
	if sampler, ok := s.runner.(UsageSampler); ok {
		cpuBefore, _ = sampler.CPUTime(p.SessionId)
	}
	if s.runner != nil {
		progress := func(update Result) {
			p.Stdout, p.ContextBytes, p.AgentBytes = update.Stdout, update.ContextBytes, update.AgentBytes
			p.Stdout = boundedText(p.Stdout, int(p.OutputLimitBytes))
			_ = s.repo.Save(context.Background(), p)
		}
		if bindingScope {
			if scopedRunner, ok := s.runner.(DeclaredBindingRunner); ok {
				result, runErr = scopedRunner.ExecuteWithMetadataAndLimitsAndCallerAndBindings(ctx, p.SessionId, p.Id, p.Provenance.String(), p.Source, Caller{RunID: p.CallerRunId, AgentProfile: p.CallerAgentProfile, SkillID: p.CallerSkillId, Harness: p.CallerHarness}, includeMaterialized, limits, declaredBindings)
			} else {
				runErr = errors.New("declared contract bindings require a scoped runtime runner")
			}
		} else if callerRunner, ok := s.runner.(CallerBudgetedRunner); ok {
			result, runErr = callerRunner.ExecuteWithMetadataAndLimitsAndCaller(ctx, p.SessionId, p.Id, p.Provenance.String(), p.Source, Caller{RunID: p.CallerRunId, AgentProfile: p.CallerAgentProfile, SkillID: p.CallerSkillId, Harness: p.CallerHarness}, includeMaterialized, limits)
		} else if budgeted, ok := s.runner.(BudgetedRunner); ok {
			if streaming, supportsStreaming := s.runner.(ProgressRunner); supportsStreaming {
				result, runErr = streaming.ExecuteWithMetadataAndLimitsAndProgress(ctx, p.SessionId, p.Id, p.Provenance.String(), p.Source, includeMaterialized, limits, progress)
			} else {
				result, runErr = budgeted.ExecuteWithMetadataAndLimits(ctx, p.SessionId, p.Id, p.Provenance.String(), p.Source, includeMaterialized, limits)
			}
		} else if metadataRunner, ok := s.runner.(MetadataRunner); ok {
			result, runErr = metadataRunner.ExecuteWithMetadata(ctx, p.SessionId, p.Id, p.Provenance.String(), p.Source, includeMaterialized)
		} else {
			result, runErr = s.runner.Execute(ctx, p.SessionId, p.Source, includeMaterialized)
		}
	}
	p.Stdout, p.ContextBytes, p.AgentBytes = result.Stdout, result.ContextBytes, result.AgentBytes
	p.Stdout = boundedText(p.Stdout, int(p.OutputLimitBytes))
	if runErr == nil && outputSchema != nil {
		if len(result.Stdout) > int(p.OutputLimitBytes) || (result.OutputLimitBytes > 0 && result.ContextBytes > result.AgentBytes) {
			runErr = ErrDeclaredOutputTruncated
		} else {
			runErr = ValidateOutputSchema(outputSchema, p.Stdout)
		}
	}
	p.LearningJson = result.LearningJSON
	p.WallTimeMillis = time.Since(started).Milliseconds()
	if s.usageReceipt != nil {
		usage, usageErr := s.usageReceipt(context.Background(), p.SessionId)
		if usageErr == nil {
			p.UsageTokens = usage.Tokens
			p.UsageChargeMicros = usage.ChargeMicros
			p.UsageAccountingComplete = usage.AccountingComplete
			p.UsageChargeMeasured = usage.ChargeMeasured
			p.UsageBasis = usage.Basis
		}
	}
	if sampler, ok := s.runner.(UsageSampler); ok {
		if cpu, available := sampler.CPUTime(p.SessionId); available {
			if cpu > cpuBefore {
				cpu -= cpuBefore
			}
			p.CpuTimeMillis = cpu.Milliseconds()
		}
	}
	if s.recordMemory != nil {
		if sampler, ok := s.runner.(MemorySampler); ok {
			if bytes, available := sampler.MemoryBytes(p.SessionId); available {
				s.recordMemory(p.SessionId, bytes)
			}
		}
	}
	// The relay has already been closed by the runner. Reclaim the one-shot
	// kernel only after its CPU and memory samples have been captured.
	if oneShot, _ := ctx.Value(oneShotContextKey{}).(bool); oneShot {
		if reclaimer, ok := s.runner.(interface{ KillSession(string) }); ok {
			reclaimer.KillSession(p.SessionId)
		}
	}
	if runErr != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) && limits.Wall > 0 && !errors.Is(runErr, ErrAuthorityEffectUncertain) {
			runErr = fmt.Errorf("wall-clock budget exhausted: ceiling=%s consumed=%s", limits.Wall, time.Duration(p.WallTimeMillis)*time.Millisecond)
		}
		s.fail(p, runErr)
	} else {
		p.Status = programsv1.ProgramStatus_PROGRAM_STATUS_SUCCEEDED
		p.CompletedAt = s.clock().UTC().Format(time.RFC3339Nano)
		if err := s.repo.Save(context.Background(), p); err != nil {
			clearUsageReceipt(p)
		}
		if s.shapeSink != nil {
			_, _ = s.shapeSink.Observe(context.Background(), p.GetId(), p.GetSessionId(), p.GetProvenance(), s.clock())
		}
		s.emitMeasuredLifecycle(p, telemetryv1.EventKind_PROGRAM_SUCCEEDED)
		s.notifyTerminal(p.Id)
	}
	for _, invocation := range result.Invocations {
		if s.events != nil {
			s.appendEvent(&telemetryv1.ProgramEvent{EventId: uuid.NewString(), OccurredAt: s.clock().UTC().Format(time.RFC3339Nano), Kind: telemetryv1.EventKind_BINDING_INVOKED, ProgramId: p.Id, SessionId: p.SessionId, BindingId: invocation.BindingID, Effect: invocation.Effect, Provenance: p.Provenance.String(), ProgramName: p.ProgramName, ProgramDigest: p.ProgramDigest, CallerRunId: p.CallerRunId, CallerAgentProfile: p.CallerAgentProfile, CallerSkillId: p.CallerSkillId, CallerHarness: p.CallerHarness})
		}
	}
	if s.chargeExecution != nil {
		_ = s.chargeExecution(p.SessionId, time.Duration(p.WallTimeMillis)*time.Millisecond, time.Duration(p.CpuTimeMillis)*time.Millisecond)
	}
}

func (s *Service) fail(p *programsv1.Program, runErr error) {
	p.Status = programsv1.ProgramStatus_PROGRAM_STATUS_FAILED
	p.CompletedAt = s.clock().UTC().Format(time.RFC3339Nano)
	p.FailureDetail = runErr.Error()
	var deadlineErr *DeadlineExceededError
	if errors.Is(runErr, ErrAuthorityEffectUncertain) {
		p.FailureShape = "effect_uncertain"
		p.FailureCause = programsv1.FailureCause_FAILURE_CAUSE_EFFECT_UNCERTAIN
	} else if errors.Is(runErr, ErrOutputSchemaMismatch) {
		p.FailureShape = "output_schema_mismatch"
		p.FailureCause = programsv1.FailureCause_FAILURE_CAUSE_OUTPUT_SCHEMA_MISMATCH
	} else if errors.Is(runErr, ErrDeclaredOutputTruncated) {
		p.FailureShape = "output_truncated"
		p.FailureCause = programsv1.FailureCause_FAILURE_CAUSE_OUTPUT_TRUNCATED
	} else if errors.As(runErr, &deadlineErr) {
		p.FailureShape = "deadline_exceeded"
		p.FailureCause = programsv1.FailureCause_FAILURE_CAUSE_DEADLINE_EXCEEDED
	} else {
		p.FailureShape, p.FailureCause = failureShape(runErr.Error())
	}
	if err := s.repo.Save(context.Background(), p); err != nil {
		clearUsageReceipt(p)
	}
	s.emitMeasuredLifecycle(p, telemetryv1.EventKind_PROGRAM_FAILED)
	s.notifyTerminal(p.Id)
}

func clearUsageReceipt(p *programsv1.Program) {
	p.UsageTokens = 0
	p.UsageChargeMicros = 0
	p.UsageAccountingComplete = false
	p.UsageChargeMeasured = false
	p.UsageBasis = ""
}

func (s *Service) emitLifecycle(p *programsv1.Program, kind telemetryv1.EventKind) {
	if s.events != nil {
		s.appendEvent(s.lifecycleEvent(p, kind))
	}
}

func (s *Service) emitMeasuredLifecycle(p *programsv1.Program, kind telemetryv1.EventKind) {
	if s.events != nil {
		event := s.lifecycleEvent(p, kind)
		wallTimeMillis := p.GetWallTimeMillis()
		event.ExecutionWallTimeMs = &wallTimeMillis
		s.appendEvent(event)
	}
}

func (s *Service) lifecycleEvent(p *programsv1.Program, kind telemetryv1.EventKind) *telemetryv1.ProgramEvent {
	event := &telemetryv1.ProgramEvent{EventId: uuid.NewString(), OccurredAt: s.clock().UTC().Format(time.RFC3339Nano), Kind: kind, ProgramId: p.Id, SessionId: p.SessionId, Provenance: p.Provenance.String(), FailureShape: p.FailureShape, ContextBytes: p.ContextBytes, Reason: p.FailureDetail, ProgramName: p.ProgramName, ProgramDigest: p.ProgramDigest, CallerRunId: p.CallerRunId, CallerAgentProfile: p.CallerAgentProfile, CallerSkillId: p.CallerSkillId, CallerHarness: p.CallerHarness}
	event.Reason = resumeReceiptPattern.ReplaceAllString(event.Reason, "[resume receipt redacted]")
	if kind == telemetryv1.EventKind_PROGRAM_FAILED {
		event.FailureLocation = failureLocation(p.FailureDetail)
	}
	return event
}

func (s *Service) appendEvent(event *telemetryv1.ProgramEvent) {
	if s.events != nil {
		event.Sequence = s.eventSequence.Add(1)
		s.events.Append(event)
	}
}

func (s *Service) Get(ctx context.Context, id string) (*programsv1.Program, error) {
	return s.repo.Get(ctx, id)
}

// ExecutionIdentity returns only server-persisted declared execution identity
// for the private binding bridge. Caller-supplied request metadata is never
// consulted here.
func (s *Service) ExecutionIdentity(ctx context.Context, id string) (programName, programDigest, sessionID string, err error) {
	p, err := s.repo.Get(ctx, strings.TrimSpace(id))
	if err != nil {
		return "", "", "", err
	}
	if p.GetId() == "" || p.GetProgramName() == "" || p.GetProgramDigest() == "" || p.GetSessionId() == "" {
		return "", "", "", errors.New("execution has no pinned declared program identity")
	}
	return p.GetProgramName(), p.GetProgramDigest(), p.GetSessionId(), nil
}

// IsTerminal reports whether a status can still change.
func IsTerminal(status programsv1.ProgramStatus) bool {
	switch status {
	case programsv1.ProgramStatus_PROGRAM_STATUS_SUCCEEDED,
		programsv1.ProgramStatus_PROGRAM_STATUS_FAILED,
		programsv1.ProgramStatus_PROGRAM_STATUS_CANCELLED:
		return true
	default:
		return false
	}
}

// Wait blocks until the program reaches a terminal state, the deadline
// elapses, or the caller's context is cancelled. The returned bool reports
// whether the program is terminal; false means the deadline arrived first and
// the caller may wait again on the same id.
//
// This is the primitive that replaced a 50ms client-side GetProgram loop. The
// wait is registered *before* the state is re-read, so a program that
// completes between the read and the registration still wakes the waiter
// rather than hanging until the deadline.
func (s *Service) Wait(ctx context.Context, id string, timeout time.Duration) (*programsv1.Program, bool, error) {
	notify := s.registerTerminalWaiter(id)
	defer s.releaseTerminalWaiter(id, notify)

	program, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, false, err
	}
	if IsTerminal(program.GetStatus()) {
		return program, true, nil
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-notify:
		program, err = s.repo.Get(ctx, id)
		if err != nil {
			return nil, false, err
		}
		return program, IsTerminal(program.GetStatus()), nil
	case <-timer.C:
		program, err = s.repo.Get(ctx, id)
		if err != nil {
			return nil, false, err
		}
		return program, IsTerminal(program.GetStatus()), nil
	case <-ctx.Done():
		return nil, false, ctx.Err()
	}
}

func (s *Service) registerTerminalWaiter(id string) chan struct{} {
	notify := make(chan struct{}, 1)
	s.waiterMu.Lock()
	defer s.waiterMu.Unlock()
	if s.terminalWaiters == nil {
		s.terminalWaiters = make(map[string][]chan struct{})
	}
	s.terminalWaiters[id] = append(s.terminalWaiters[id], notify)
	return notify
}

func (s *Service) releaseTerminalWaiter(id string, notify chan struct{}) {
	s.waiterMu.Lock()
	defer s.waiterMu.Unlock()
	waiters := s.terminalWaiters[id]
	for index, candidate := range waiters {
		if candidate == notify {
			s.terminalWaiters[id] = append(waiters[:index], waiters[index+1:]...)
			break
		}
	}
	if len(s.terminalWaiters[id]) == 0 {
		delete(s.terminalWaiters, id)
	}
}

// notifyTerminal wakes every waiter on a program that just reached a terminal
// state. Sends are non-blocking onto buffered channels, so a slow or departed
// waiter can never stall the execution path that produced the result.
func (s *Service) notifyTerminal(id string) {
	s.waiterMu.Lock()
	waiters := append([]chan struct{}(nil), s.terminalWaiters[id]...)
	s.waiterMu.Unlock()
	for _, notify := range waiters {
		select {
		case notify <- struct{}{}:
		default:
		}
	}
}

func (s *Service) List(ctx context.Context, sessionID string, includeOperator bool) []*programsv1.Program {
	out, err := s.repo.List(ctx, sessionID, includeOperator)
	if err != nil {
		return nil
	}
	sort.Slice(out, func(i, j int) bool { return out[i].GetCreatedAt() < out[j].GetCreatedAt() })
	return out
}

// ListFiltered applies the optional provenance and time-window selectors at
// the service boundary while preserving the existing repository contract.
func (s *Service) ListFiltered(ctx context.Context, sessionID string, includeOperator bool, provenance string, since, until time.Time, limit int32) []*programsv1.Program {
	out, _ := s.ListFilteredWithError(ctx, sessionID, includeOperator, provenance, since, until, limit)
	return out
}

// ListFilteredWithError is the error-preserving service boundary used by RPC
// handlers. ListFiltered remains as a compatibility helper for callers that
// intentionally treat an unavailable corpus as empty.
func (s *Service) ListFilteredWithError(ctx context.Context, sessionID string, includeOperator bool, provenance string, since, until time.Time, limit int32) ([]*programsv1.Program, error) {
	return s.ListFilteredWithIdentityWithError(ctx, sessionID, includeOperator, provenance, since, until, limit, "", "")
}

// ListFilteredWithIdentityWithError adds exact declared-contract selectors
// without changing the compatibility surface used by existing callers.
func (s *Service) ListFilteredWithIdentityWithError(ctx context.Context, sessionID string, includeOperator bool, provenance string, since, until time.Time, limit int32, programName, programDigest string) ([]*programsv1.Program, error) {
	provenance = strings.TrimSpace(strings.ToLower(provenance))
	var values []programsv1.Provenance
	if provenance != "" {
		for _, candidate := range []programsv1.Provenance{programsv1.Provenance_PROVENANCE_AGENT, programsv1.Provenance_PROVENANCE_OPERATOR, programsv1.Provenance_PROVENANCE_TEST} {
			shortName := strings.TrimPrefix(strings.ToLower(candidate.String()), "provenance_")
			if strings.EqualFold(candidate.String(), provenance) || shortName == provenance {
				values = append(values, candidate)
				break
			}
		}
		if len(values) == 0 {
			return nil, fmt.Errorf("unknown provenance %q", provenance)
		}
	}
	items, err := s.repo.ListFiltered(ctx, ListFilter{SessionID: sessionID, ProgramName: programName, ProgramDigest: programDigest, IncludeOperator: includeOperator, Provenance: values, Since: since, Until: until, Limit: limit})
	if err != nil {
		return nil, err
	}
	return items, nil
}

// UsageByName reports runs per named program inside the trailing window. It
// is the cheap counterpart of PortfolioStats for callers that only rank by
// usage (the library search corpus) and must not pay for the full CTE.
func (s *Service) UsageByName(ctx context.Context, windowDays int32) (map[string]int64, error) {
	since := time.Time{}
	if windowDays > 0 {
		since = s.clock().UTC().Add(-time.Duration(windowDays) * 24 * time.Hour)
	}
	return s.repo.UsageByName(ctx, since)
}

// PortfolioStats answers portfolio questions with grouped SQL over the durable
// program corpus. Contract metadata is deliberately joined here from the
// current index so execution counts remain historical while budget and digest
// readings describe the declaration on disk now.
func (s *Service) PortfolioStats(ctx context.Context, req *programsv1.PortfolioStatsRequest) (*programsv1.PortfolioStatsResponse, error) {
	end := s.clock().UTC()
	start := time.Time{}
	if days := req.GetWindowDays(); days > 0 {
		start = end.Add(-time.Duration(days) * 24 * time.Hour)
	}
	provenance, err := portfolioProvenance(req.GetProvenance())
	if err != nil {
		return nil, err
	}
	aggregate, err := s.repo.PortfolioStats(ctx, PortfolioFilter{Since: start, Until: end, Scenario: strings.TrimSpace(req.GetScenario()), ProgramName: strings.TrimSpace(req.GetProgramName()), Provenance: provenance, IncludeAdHoc: req.GetIncludeAdHoc()})
	if err != nil {
		return nil, err
	}
	response := &programsv1.PortfolioStatsResponse{
		ProgramsExecuted: aggregate.ProgramsExecuted, RowsWithoutIdentity: aggregate.RowsWithoutIdentity,
		UnattributedAgentRuns: aggregate.UnattributedAgentRuns, WindowEnd: end.Format(time.RFC3339Nano),
		PortfolioRunCount: aggregate.PortfolioRunCount, EligibleRunDenominator: aggregate.EligibleRunDenominator,
		VerifiedAgentRuns: aggregate.VerifiedAgentRuns, AgentIdentityAbsentRuns: aggregate.AgentIdentityAbsentRuns,
		AgentIdentityPresentUnverifiedRuns: aggregate.AgentIdentityPresentUnverifiedRuns,
		AgentIdentityVerifiedRuns:          aggregate.AgentIdentityVerifiedRuns,
		AgentIdentityInconsistentRuns:      aggregate.AgentIdentityInconsistentRuns,
		EligibilityScope:                   "Invocation rows in the time window and optional scenario/program name, independent of provenance and ad-hoc filters. Eligible means a named agent or operator invocation. Identity-deficient agent rows remain in the denominator and not the numerator. Ad-hoc rows cannot be assigned to a selected scenario or program; filtered counts cover named rows only.",
	}
	for reason, count := range aggregate.EligibilityExclusions {
		response.EligibilityExclusions = append(response.EligibilityExclusions, &programsv1.PortfolioEligibilityExclusion{Reason: reason, Runs: count})
	}
	sort.Slice(response.EligibilityExclusions, func(i, j int) bool {
		return response.EligibilityExclusions[i].GetReason() < response.EligibilityExclusions[j].GetReason()
	})
	if !start.IsZero() {
		response.WindowStart = start.Format(time.RFC3339Nano)
	}
	contractsByID := map[string]contracts.Contract{}
	contractIndexReason := ""
	if s.contractIndex == nil {
		contractIndexReason = "contract index unavailable: no index configured"
	} else {
		declared := s.contractIndex.List()
		if len(declared) == 0 {
			contractIndexReason = "contract index unavailable: no contracts loaded"
		} else {
			response.ProgramsDeclared = int64(len(declared))
			for _, contract := range declared {
				contractsByID[contract.ID] = contract
			}
		}
	}
	for _, group := range aggregate.Groups {
		row := group.Row
		if contract, ok := contractsByID[row.GetName()]; ok {
			row.DeclaredWallMillis = contract.WallMS
			row.CurrentDigest = contract.Digest
			row.DigestDrifted = group.LatestDigest != "" && group.LatestDigest != contract.Digest
			if row.DeclaredWallMillis > 0 {
				row.BudgetPressure = float64(row.P95Millis) / float64(row.DeclaredWallMillis)
			}
		}
		response.Rows = append(response.Rows, row)
	}
	if len(contractsByID) > 0 {
		executed := make(map[string]struct{}, len(response.Rows))
		for _, row := range response.Rows {
			if row.GetName() != "<ad-hoc>" {
				executed[row.GetName()] = struct{}{}
			}
		}
		for name := range contractsByID {
			if _, ok := executed[name]; !ok {
				response.NeverExecuted = append(response.NeverExecuted, name)
			}
		}
		sort.Strings(response.NeverExecuted)
	}
	response.ContractIndexReason = contractIndexReason
	return response, nil
}

func portfolioProvenance(value string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "":
		return "", nil
	case "agent", "provenance_agent":
		return strconv.Itoa(int(programsv1.Provenance_PROVENANCE_AGENT)), nil
	case "operator", "provenance_operator":
		return strconv.Itoa(int(programsv1.Provenance_PROVENANCE_OPERATOR)), nil
	case "test", "provenance_test":
		return strconv.Itoa(int(programsv1.Provenance_PROVENANCE_TEST)), nil
	case "replay", "provenance_replay":
		return strconv.Itoa(int(programsv1.Provenance_PROVENANCE_REPLAY)), nil
	default:
		return "", fmt.Errorf("unknown provenance %q", value)
	}
}

func (s *Service) MineFailures(ctx context.Context, includeOperator bool) []*programsv1.FailureShape {
	return s.MineFailuresSince(ctx, includeOperator, time.Time{})
}

func (s *Service) MineFailuresSince(ctx context.Context, includeOperator bool, since time.Time) []*programsv1.FailureShape {
	out, err := s.repo.MineFailures(ctx, includeOperator, since)
	if err != nil {
		return nil
	}
	return out
}

func (s *Service) MineRefusals(ctx context.Context, includeOperator bool) []*programsv1.RefusalShape {
	out, err := s.repo.MineRefusals(ctx, includeOperator)
	if err != nil {
		return nil
	}
	return out
}

func (s *Service) MineUnresolvedBindings(ctx context.Context, includeOperator bool) []*programsv1.UnresolvedBindingShape {
	out, err := s.repo.MineUnresolvedBindings(ctx, includeOperator)
	if err != nil {
		return nil
	}
	return out
}

func (s *Service) GovernanceShare(ctx context.Context, since time.Time, includeOperator bool) (int64, int64, []*programsv1.ObservedCommand, error) {
	return s.repo.GovernanceShare(ctx, since, includeOperator)
}

var locationError = regexp.MustCompile(`(?i)(line\s+\d+|field\s+[a-z0-9_.-]+)`)

func failureShape(detail string) (string, programsv1.FailureCause) {
	lower := strings.ToLower(detail)
	classifications := []struct {
		needle string
		name   string
		cause  programsv1.FailureCause
	}{
		{"taskauthorityunavailable", "authority_unavailable", programsv1.FailureCause_FAILURE_CAUSE_AUTHORITY_UNAVAILABLE},
		{"does not resolve", "unresolved_name", programsv1.FailureCause_FAILURE_CAUSE_UNRESOLVED_NAME},
		{"unknown field", "unknown_field", programsv1.FailureCause_FAILURE_CAUSE_UNKNOWN_FIELD},
		{"accepts named proto fields", "unknown_field", programsv1.FailureCause_FAILURE_CAUSE_UNKNOWN_FIELD},
		// A list-valued or misnamed kwarg fails protojson decoding at the bridge.
		// It reached the corpus as `kernel_runtime` and pointed the reader at the
		// program instead of at the argument.
		{"decode binding arguments", "unknown_field", programsv1.FailureCause_FAILURE_CAUSE_UNKNOWN_FIELD},
		{"no determinable primary response", "ambiguous_response", programsv1.FailureCause_FAILURE_CAUSE_AMBIGUOUS_RESPONSE},
		{"unreachable", "unreachable_scenario", programsv1.FailureCause_FAILURE_CAUSE_UNREACHABLE_SCENARIO},
		{"not run eligible", "refused_not_run_eligible", programsv1.FailureCause_FAILURE_CAUSE_REFUSED_NOT_RUN_ELIGIBLE},
		{"run_eligible", "refused_not_run_eligible", programsv1.FailureCause_FAILURE_CAUSE_REFUSED_NOT_RUN_ELIGIBLE},
		{"requires confirmation", "refused_no_grant", programsv1.FailureCause_FAILURE_CAUSE_REFUSED_NO_GRANT},
		{"grant", "refused_no_grant", programsv1.FailureCause_FAILURE_CAUSE_REFUSED_NO_GRANT},
		{"inference spend", "inference_spend_exceeded", programsv1.FailureCause_FAILURE_CAUSE_INFERENCE_SPEND_EXCEEDED},
		{"delegated", "delegated_run_spend_exceeded", programsv1.FailureCause_FAILURE_CAUSE_DELEGATED_RUN_SPEND_EXCEEDED},
		{"schema_mismatch", "workflow_rejected", programsv1.FailureCause_FAILURE_CAUSE_UNCLASSIFIED},
		{"not_found_workflowrevision", "workflow_rejected", programsv1.FailureCause_FAILURE_CAUSE_UNCLASSIFIED},
		{"workflow input", "workflow_rejected", programsv1.FailureCause_FAILURE_CAUSE_UNCLASSIFIED},
		{"workflow rejected", "workflow_rejected", programsv1.FailureCause_FAILURE_CAUSE_UNCLASSIFIED},
		// The target scenario answered with an error status: it ran, and its
		// answer is the outcome. Distinct from transport, which never reached it.
		{"remote status", "remote_error", programsv1.FailureCause_FAILURE_CAUSE_UNCLASSIFIED},
		{"syntaxerror", "kernel_syntax", programsv1.FailureCause_FAILURE_CAUSE_KERNEL_SYNTAX},
		{"bridge unavailable", "bridge_transport", programsv1.FailureCause_FAILURE_CAUSE_BRIDGE_TRANSPORT},
		{"transport", "bridge_transport", programsv1.FailureCause_FAILURE_CAUSE_BRIDGE_TRANSPORT},
		// A connection severed by a deadline is a transport failure, not a
		// defect in the program. These four shapes all reached the corpus as
		// `kernel_runtime` with a raw Python exception in the detail, which
		// pointed a reader at their own source instead of at the boundary that
		// actually failed.
		{"remotedisconnected", "bridge_transport", programsv1.FailureCause_FAILURE_CAUSE_BRIDGE_TRANSPORT},
		{"remote end closed connection", "bridge_transport", programsv1.FailureCause_FAILURE_CAUSE_BRIDGE_TRANSPORT},
		{"unexpected eof", "bridge_transport", programsv1.FailureCause_FAILURE_CAUSE_BRIDGE_TRANSPORT},
		{"connection reset", "bridge_transport", programsv1.FailureCause_FAILURE_CAUSE_BRIDGE_TRANSPORT},
		// `deadline_exceeded` is checked late because several needles above are
		// substrings of ordinary deadline messages; a caller that hit a budget
		// should see the budget, not a guess at what it was doing.
		{"wall-clock budget exhausted", "deadline_exceeded", programsv1.FailureCause_FAILURE_CAUSE_DEADLINE_EXCEEDED},
		{"deadline_exceeded", "deadline_exceeded", programsv1.FailureCause_FAILURE_CAUSE_DEADLINE_EXCEEDED},
		{"timed out", "deadline_exceeded", programsv1.FailureCause_FAILURE_CAUSE_DEADLINE_EXCEEDED},
		{"deadline exceeded", "deadline_exceeded", programsv1.FailureCause_FAILURE_CAUSE_DEADLINE_EXCEEDED},
		{"deadlineexceeded", "deadline_exceeded", programsv1.FailureCause_FAILURE_CAUSE_DEADLINE_EXCEEDED},
	}
	for _, item := range classifications {
		if strings.Contains(lower, item.needle) {
			return item.name, item.cause
		}
	}
	return "kernel_runtime", programsv1.FailureCause_FAILURE_CAUSE_KERNEL_RUNTIME
}

func failureLocation(detail string) string {
	if match := locationError.FindString(detail); match != "" {
		return match
	}
	return "program"
}

func boundedText(s string, max int) string {
	if max < 1 {
		return ""
	}
	encoded := []byte(s)
	if len(encoded) <= max {
		return s
	}
	suffix := []byte("…")
	if len(suffix) >= max {
		return string(encoded[:max])
	}
	prefix := encoded[:max-len(suffix)]
	for len(prefix) > 0 && !utf8.Valid(prefix) {
		prefix = prefix[:len(prefix)-1]
	}
	return string(prefix) + string(suffix)
}

func clone(p *programsv1.Program) *programsv1.Program {
	q := *p
	return &q
}

// preflightCause names why a submission was refused before execution. An
// unresolved capability is `unresolved_name`; a refusal that only involves
// names which do resolve — assigning a protected runtime name — is
// `unclassified` rather than being mislabelled as a missing capability.
func preflightCause(diagnostics []*programsv1.Diagnostic) string {
	for _, diagnostic := range diagnostics {
		if IsUnresolvedNameDiagnostic(diagnostic) {
			return "unresolved_name"
		}
		if IsProtectedNameMisuseDiagnostic(diagnostic) {
			return "protected_name_misuse"
		}
	}
	return "unclassified"
}

func preflightFailureCause(diagnostics []*programsv1.Diagnostic) programsv1.FailureCause {
	if preflightCause(diagnostics) == "unresolved_name" {
		return programsv1.FailureCause_FAILURE_CAUSE_UNRESOLVED_NAME
	}
	for _, diagnostic := range diagnostics {
		if IsProtectedNameMisuseDiagnostic(diagnostic) {
			return programsv1.FailureCause_FAILURE_CAUSE_PROTECTED_NAME_MISUSE
		}
	}
	return programsv1.FailureCause_FAILURE_CAUSE_UNCLASSIFIED
}
