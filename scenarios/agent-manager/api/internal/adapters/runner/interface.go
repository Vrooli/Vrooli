// Package runner provides the runner adapter interface and implementations.
//
// This package defines the SEAM for agent execution. All agent runners
// (claude-code, codex, opencode) implement the Runner interface, enabling:
// - Swappable runner implementations
// - Easy testing with mock runners
// - New runners added without changing orchestration code
package runner

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	"agent-manager/internal/domain"
	"agent-manager/internal/fallback"

	"github.com/google/uuid"
	"github.com/vrooli/cli-core/cliutil"
)

// Continuation errors
var (
	// ErrContinuationNotSupported indicates the runner doesn't support
	// session continuation. Session-expiry on the wire is now signalled
	// via *domain.RunnerError with ErrCodeRunnerSessionExpired (see
	// codecs.Codec.ClassifyTerminalError).
	ErrContinuationNotSupported = errors.New("runner does not support session continuation")

	// ErrCompactionNotSupported indicates the runner cannot compact a native
	// session out of band.
	ErrGoalCompaction         = errors.New("goal continuation held for compaction")
	ErrCompactionNotSupported = errors.New("runner does not support session compaction")

	// ErrNativeLoopbackUnsupported identifies an unenforceable host network restriction.
	ErrNativeLoopbackUnsupported = errors.New("native Codex launch cannot enforce localhost-only networking without an outer sandbox")
)

// SessionCompactor compacts an idle run's native conversation out of band, so
// the next continuation re-sends a summary instead of the whole history. It is
// only called while the run has no live agent process.
type SessionCompactor interface {
	CompactSession(context.Context, CompactSessionRequest) (*CompactSessionResult, error)
}

// CompactSessionRequest identifies the session to compact and the environment
// its CLI runs in (the run-scoped home that holds the session).
type CompactSessionRequest struct {
	RunID      uuid.UUID
	SessionID  string
	Model      string
	WorkingDir string
	Env        map[string]string
	// MinContextTokens skips compaction when the session's current context is
	// smaller or unknown; zero sets no size floor. A session whose goal state
	// cannot be read, or that holds an active goal, is never compacted.
	MinContextTokens int64
}

// CompactSessionResult reports what a compaction did.
type CompactSessionResult struct {
	Compacted bool
	// ContextTokens is the session's context size before compaction; zero when
	// unknown.
	ContextTokens int64
	// Reason explains a skipped compaction.
	Reason string
}

// -----------------------------------------------------------------------------
// Runner Interface - The primary seam for agent execution
// -----------------------------------------------------------------------------

// ContinuationPreflighter checks native session readiness without launching a
// process or changing session state. Admission calls it before any effects;
// runners repeat it immediately before launch because readiness can change.
type ContinuationPreflighter interface {
	ValidateContinuation(context.Context, ContinueRequest) error
}

// Runner is the interface that all agent runner adapters must implement.
// This is the core seam for agent execution, allowing different agent types
// to be used interchangeably.
type Runner interface {
	// Type returns the runner type identifier.
	Type() domain.RunnerType

	// Capabilities returns what this runner supports.
	Capabilities() Capabilities

	// Execute runs the agent with the given configuration.
	// This is a blocking call that returns when the agent completes.
	// Events are streamed to the provided EventSink during execution.
	Execute(ctx context.Context, req ExecuteRequest) (*ExecuteResult, error)

	// Continue resumes an existing session with a follow-up message.
	// Uses the stored session_id to continue the conversation.
	// Returns a typed *domain.RunnerError (with code RUNNER_SESSION_EXPIRED
	// or RUNNER_SESSION_STATE_LOST) when the codec recognises a known
	// session/state failure shape. Returns ErrContinuationNotSupported
	// if the runner doesn't support continuation at all.
	Continue(ctx context.Context, req ContinueRequest) (*ExecuteResult, error)

	// Stop attempts to gracefully stop a running agent.
	// Returns an error if the agent cannot be stopped.
	Stop(ctx context.Context, runID uuid.UUID) error

	// IsAvailable checks if this runner is currently available.
	// Returns false with a reason if the runner cannot be used.
	IsAvailable(ctx context.Context) (bool, string)

	// ProbeModel performs a lightweight check that the given model ID is
	// usable by this runner. Implementations should avoid full inference —
	// the goal is to surface obviously-broken configurations at startup, not
	// to validate every possible failure mode. The empty string represents
	// the runner-default sentinel; probes should treat it as "accept".
	//
	// Returns nil when the model appears usable (or when the runner cannot
	// cheaply tell). Authoritative "this model is dead" signal comes from
	// runtime classification via Classify (see fallback.ClassifiedError).
	ProbeModel(ctx context.Context, modelID string) error

	// Classify converts a non-success Execute outcome (stderr +
	// exitCode) into a typed *fallback.ClassifiedError. Delegates to
	// the codec's structured-signal classifier with TextClassifier as
	// the residual safety net. Returns nil when stderr is empty AND
	// exitCode == 0.
	//
	// DOC: scenarios/agent-manager/docs/internal/EVENT_TAXONOMY.md
	// (model.fallback.attempted reason field).
	Classify(stderr string, exitCode int) *fallback.ClassifiedError
}

// GoalMarkerProvider declares the runner-owned transcript markers that can
// establish imported goal metadata. The orchestration layer consumes this
// optional seam without knowing a harness's wire format.
type GoalMarkerProvider interface {
	GoalStatusFromTranscriptLine(string) (GoalMarker, bool)
}

// GoalStatus is the lossless status vocabulary emitted by Codex thread goals.
// It is deliberately not a boolean: blocked and budget-limited runs require
// different Swarm terminal handling.
type GoalStatus string

const (
	GoalStatusActive        GoalStatus = "active"
	GoalStatusPaused        GoalStatus = "paused"
	GoalStatusBlocked       GoalStatus = "blocked"
	GoalStatusUsageLimited  GoalStatus = "usage_limited"
	GoalStatusBudgetLimited GoalStatus = "budget_limited"
	GoalStatusComplete      GoalStatus = "complete"
)

func (s GoalStatus) Valid() bool {
	switch s {
	case GoalStatusActive, GoalStatusPaused, GoalStatusBlocked, GoalStatusUsageLimited, GoalStatusBudgetLimited, GoalStatusComplete:
		return true
	default:
		return false
	}
}

type GoalMarker struct {
	Objective  string     `json:"objective"`
	Status     GoalStatus `json:"status"`
	Iteration  int        `json:"iteration,omitempty"`
	LastReason string     `json:"lastReason,omitempty"`
}

// CommandExtraction is the runner-owned interpretation of a tool-call input.
// Args preserve literal argv boundaries; callers must never evaluate them as
// shell syntax. Reason is populated when the payload has no declared command.
type CommandExtraction struct {
	Command     string
	Args        []string
	Reason      string
	LiteralArgs bool
}

// CommandExtractor declares the codec-owned command extraction seam used by
// durable invocation projection. A generic key search is only the fallback
// for standalone callers that have no selected runner.
type CommandExtractor interface {
	ExtractCommand(input map[string]any) CommandExtraction
}

// Capabilities describes what features a runner supports.
type Capabilities struct {
	// SpawnCapabilities are verified substrate/sandbox combinations. A
	// combination absent here is infeasible; callers must not infer support
	// from runner type or version.
	SpawnCapabilities []SpawnCapability
	// SupportsMessages indicates the runner can capture structured messages.
	SupportsMessages bool

	// SupportsToolEvents indicates the runner captures tool call/result events.
	SupportsToolEvents bool

	// SupportsCostTracking indicates the runner reports token usage and cost.
	SupportsCostTracking bool

	// SupportsStreaming indicates the runner can stream events in real-time.
	SupportsStreaming bool

	// SupportsCancellation indicates the runner supports mid-execution cancellation.
	SupportsCancellation bool

	// SupportsContinuation indicates the runner can resume previous sessions.
	SupportsContinuation bool
	// SupportsSessionCompaction indicates the runner implements
	// [SessionCompactor] for idle codec-pipe sessions.
	SupportsSessionCompaction bool
	// SupportsWarmIteration indicates the runner can carry an engine-owned
	// completion test across a continuation without losing session state.
	SupportsWarmIteration bool

	// SupportsImageAttachments indicates the runner can accept image file attachments.
	SupportsImageAttachments bool

	// SupportsToolRestriction reports whether this runner can enforce the
	// canonical AllowedTools restriction for an individual launch.
	SupportsToolRestriction bool

	// ToolRestrictionMappings maps canonical profile tools to native runner
	// names. An empty map is the explicit unsupported stance.
	ToolRestrictionMappings map[string]string

	// SupportsEffort reports whether this runner applies the canonical effort
	// control to each launch and continuation.
	SupportsEffort bool

	// EffortMappings documents canonical-to-native effort translation. An empty
	// map is the explicit unsupported stance unless EffortModelSpecific is true.
	EffortMappings map[string]string

	// EffortModelSpecific means the runner accepts effort only for a declared
	// provider/model domain. Such runners intentionally publish no universal
	// mapping; their codec validates the selected model before launch.
	EffortModelSpecific bool

	// MaxTurns is the maximum number of turns this runner supports (0 = unlimited).
	MaxTurns int

	// SupportedModels contains only runtime-discovered model facts. Concrete
	// coding-agent selections come from resource-owned role resolution and are
	// captured in immutable run snapshots, never composed into runner mechanics.
	SupportedModels []string

	// SupportsRunnerDefault reports whether omitting the model flag is a valid
	// execution choice for this runner.
	SupportsRunnerDefault bool

	// DynamicModelPrefixes names runtime-discovered namespaces owned by the
	// codec.
	DynamicModelPrefixes []string

	// SupportedFeatures lists which typed FeatureFlags this runner supports.
	// Unsupported features are silently ignored during arg building.
	SupportedFeatures []string

	// AllowedExtraFlags is the allowlist of extra CLI flags this runner accepts.
	// Flags not in this list are rejected during validation.
	AllowedExtraFlags []string
}

type SpawnCapability struct {
	ExecutionMode   string
	SandboxModes    []string
	NativeObjective bool
}

// ExecuteRequest contains everything needed to execute an agent.
type ExecuteRequest struct {
	// EngineGoalLoop delegates clean, tool-free turns to the bounded goal driver.
	EngineGoalLoop bool
	PrepareLaunch  func(context.Context, *LaunchRequest) (func(), error)
	// RunID identifies this execution for tracking and cancellation.
	RunID uuid.UUID

	// Tag is a custom identifier for this run (used in logs, process names).
	// If empty, defaults to RunID.String().
	Tag string

	// Profile contains the agent configuration (may be nil if using ResolvedConfig).
	Profile *domain.AgentProfile

	// ResolvedConfig contains the merged config (profile + inline overrides).
	// This takes precedence over Profile when set.
	ResolvedConfig *domain.RunConfig

	// Task contains the work to be performed.
	Task *domain.Task

	// WorkingDir is the directory where the agent should execute.
	// For sandboxed runs, this is the sandbox merged directory.
	// For in-place runs, this is the actual project directory.
	WorkingDir string

	// SandboxID identifies the workspace-sandbox container for this run when
	// the run is sandboxed. Required for protected-mode launches (the runner
	// uses it to construct a SandboxLauncher via SandboxLauncherFactory).
	// nil for in-place runs.
	SandboxID *uuid.UUID

	// Prompt is the user message for the agent (context data, task question).
	// For runners that support system prompts, this contains only the user-facing
	// content. For runners that don't, SystemPrompt is prepended to this.
	Prompt string

	// SystemPrompt contains stable instructions/methodology that should be
	// delivered via the runner's system prompt mechanism when supported.
	// Claude Code: passed via --append-system-prompt flag.
	// Codex/OpenCode: prepended to Prompt with <system-instructions> tags.
	SystemPrompt string

	// EventSink receives events as they occur during execution.
	EventSink EventSink

	// Environment contains additional environment variables.
	Environment map[string]string

	// PolicyFiles are owner-created launch policy, not user-supplied config.
	PolicyFiles []PolicyFile

	// Attachments contains image/file attachments for this request.
	Attachments []Attachment

	// Transcript config enables durable stdout capture and replay across
	// agent-manager restarts. When nil, runners fall back to the legacy
	// in-process streaming path.
	Transcript *TranscriptConfig
}

// EffectivePrompt returns the prompt with the system prompt prepended using
// XML tags, for runners that don't support a native system prompt mechanism.
// If SystemPrompt is empty, returns Prompt unchanged.
func (r *ExecuteRequest) EffectivePrompt() string {
	if r.SystemPrompt == "" {
		return r.Prompt
	}
	if r.Prompt == "" {
		return r.SystemPrompt
	}
	return "<system-instructions>\n" + r.SystemPrompt + "\n</system-instructions>\n\n" + r.Prompt
}

// GetTag returns the tag for this request, defaulting to RunID if not set.
func (r *ExecuteRequest) GetTag() string {
	if r.Tag != "" {
		return r.Tag
	}
	return r.RunID.String()
}

// GetConfig returns the effective configuration, preferring ResolvedConfig over Profile.
func (r *ExecuteRequest) GetConfig() *domain.RunConfig {
	if r.ResolvedConfig != nil {
		return r.ResolvedConfig
	}
	if r.Profile != nil {
		cfg := domain.DefaultRunConfig()
		cfg.ApplyProfile(r.Profile)
		return cfg
	}
	return domain.DefaultRunConfig()
}

// ContinueRequest contains parameters for continuing an existing session.
type ContinueRequest struct {
	// OnCompaction requests a native summary on this admitted goal resume and receives its status.
	OnCompaction func(string)
	// EngineGoalLoop delegates clean, tool-free turns to the bounded goal driver.
	EngineGoalLoop bool
	PrepareLaunch  func(context.Context, *LaunchRequest) (func(), error)
	// Tag retains the run's process identity across continuation and restart.
	Tag string
	// RunID identifies the run being continued (for tracking).
	RunID uuid.UUID

	// SessionID is the runner-specific session identifier to resume.
	SessionID string

	// Prompt is the follow-up message to send to the agent.
	Prompt string

	// WorkingDir is the directory where the agent should execute.
	WorkingDir string

	// EventSink receives events as they occur during execution.
	EventSink EventSink

	// Environment contains additional environment variables.
	Environment map[string]string

	// PolicyFiles must be revalidated and enforced on every continuation.
	PolicyFiles []PolicyFile

	// Attachments contains image/file attachments for this request.
	Attachments []Attachment

	// Transcript config enables durable stdout capture and replay across
	// agent-manager restarts for continuation turns.
	Transcript *TranscriptConfig

	// ResolvedConfig carries the run's resolved sandbox/runner config so
	// continuation routes through the same Launcher (host vs sandbox) as
	// the original Execute call. Populated by the orchestrator from the
	// stored Run.ResolvedConfig.
	ResolvedConfig *domain.RunConfig

	// SandboxID identifies the workspace-sandbox container the original
	// Execute call ran in, when the run was sandboxed. Required for
	// protected-mode routing on the continuation; nil otherwise.
	SandboxID *uuid.UUID
}

// GetConfig returns the resolved configuration for the continuation,
// falling back to the runtime default. Mirrors ExecuteRequest.GetConfig
// so launcherSelector.PickFor can route both call shapes uniformly.
func (r *ContinueRequest) GetConfig() *domain.RunConfig {
	if r.ResolvedConfig != nil {
		return r.ResolvedConfig
	}
	return domain.DefaultRunConfig()
}

type TranscriptConfig struct {
	TranscriptPath string
	StderrPath     string
	StdoutFile     *os.File
	StderrFile     *os.File
	OnProcessStart func(pid, pgid int) error
	OnAdvance      func(cursor, lastSeq int64) error
	OnSessionID    func(sessionID string) error
}

// Attachment represents a file attachment to include in a request.
type Attachment struct {
	ID          string
	FileName    string
	ContentType string
	FilePath    string // Absolute filesystem path
}

// ExecuteResult contains the outcome of an agent execution.
type ExecuteResult struct {
	// CodingLimit is observed from the native provider's structured stream in
	// this invocation, never from assistant text or caller input.
	CodingLimit *cliutil.CodingLimit
	// Success indicates whether the agent completed without errors.
	Success bool

	// ExitCode is the agent process exit code.
	ExitCode int

	// Summary contains the structured output from the agent.
	Summary *domain.RunSummary

	// Result is the canonical provenance-bearing terminal output. Summary is
	// derived from it for compatibility after resolution.
	Result *domain.RunResult

	// ErrorMessage contains any error message if Success is false.
	ErrorMessage string

	// Duration is how long the execution took.
	Duration time.Duration

	// Metrics contains execution metrics.
	Metrics ExecutionMetrics

	// SessionID is the runner-specific session identifier for conversation continuation.
	// Populated from runner stream events (session_id, thread_id, sessionID).
	SessionID string

	// TerminalError carries a typed error when the runner detected a
	// terminal failure (e.g. ErrSandboxNoExitInfo bubbling up from the
	// sandbox launcher's Wait). When non-nil, the orchestration layer
	// promotes it to e.execErr so the typed-error path classifies the
	// failure correctly (SANDBOX_NO_EXIT_INFO, etc.). Optional —
	// runners that don't have typed errors leave it nil and orchestration
	// falls back to ErrorMessage as before.
	TerminalError error
}

// ExecutionMetrics contains statistics about the execution.
type ExecutionMetrics struct {
	TurnsUsed           int
	TokensInput         int
	TokensOutput        int
	CacheReadTokens     int
	CacheCreationTokens int
	ToolCallCount       int
	// SuccessfulToolResults counts tool results that reported success
	// (ToolResultEventData.Success). It is the "did the agent's actions
	// actually land?" signal: a run can emit a tool call yet produce no
	// successful result (e.g. a write to a hallucinated path, or a tool
	// call narrated as text the runner never executed). Codecs use this to
	// distinguish real work from a silent no-op in PostClassify.
	SuccessfulToolResults int
	CostEstimateUSD       float64
	// UsageBaseline is the provider session counter before the invocation's
	// first cumulative report; codecs that report cumulative counters derive
	// the token fields from it rather than summing reports.
	UsageBaseline *domain.UsageCounters
}

// TotalTokens returns total tokens used, including cache tokens.
func TotalTokens(metrics ExecutionMetrics) int {
	return metrics.TokensInput + metrics.TokensOutput + metrics.CacheReadTokens + metrics.CacheCreationTokens
}

// -----------------------------------------------------------------------------
// EventSink - Interface for receiving execution events
// -----------------------------------------------------------------------------

// EventSink receives events during agent execution.
// This interface allows the orchestration layer to capture events
// without the runner knowing how they will be stored or streamed.
type EventSink interface {
	// Emit sends an event to the sink.
	// This should be non-blocking; implementations should buffer if needed.
	Emit(event *domain.RunEvent) error

	// Close signals that no more events will be sent.
	Close() error
}

// SequencedEventSink is an optional EventSink extension that exposes the last
// persisted run_events.sequence value after Emit() succeeds.
type SequencedEventSink interface {
	EventSink
	LastSequence() int64
}

// TranscriptParseResult is the normalized output from a runner-specific
// transcript parser when consuming durable stdout from transcript.ndjson.
type TranscriptParseResult struct {
	Events    []*domain.RunEvent
	SessionID string
	// UserTurnStarted is native turn-boundary metadata, independent of user
	// content retention. Consumers must discard cached terminal evidence from
	// an earlier turn even when the parser emits no user-message event.
	UserTurnStarted bool
	// ProviderTurnStarted identifies a new provider execution turn when the
	// transcript exposes that boundary separately from user input.
	ProviderTurnStarted bool
	// Label and LabelSource are optional transcript metadata. They are emitted
	// by providers that carry a durable title (for example Claude's ai-title)
	// and are consumed by import orchestration.
	Label       string
	LabelSource domain.RunLabelSource
	// Timestamp is the source timestamp for this transcript line.
	Timestamp time.Time
	Terminal  *TranscriptTerminal
	// Goal is an optional runner-native objective update observed in the
	// transcript. A complete marker is terminal success for objective-driven
	// interactive runs even when the TUI remains open at its input prompt.
	Goal *GoalMarker
	Err  error
}

// TranscriptTerminal captures runner-native terminal state discovered from the
// transcript itself, which is required when the orchestrator dies before it can
// synthesize final status events.
type TranscriptTerminal struct {
	Success      bool
	ExitCode     int
	ErrorMessage string
	Summary      *domain.RunSummary
	// TerminalReason is the explicit rule that ended an interactive transcript.
	// Empty preserves the legacy codec-pipe terminal contract.
	TerminalReason string
	// TerminalClass and StopReason are the typed terminal pair the codec
	// observed: a deliberate verdict (complete/blocked/abstained) or an
	// involuntary interruption (usage_window/timeout/crash/session_lost). Empty
	// means the terminal was synthesized outside a codec (for example a timeout
	// or a process crash) and the caller classifies it.
	TerminalClass domain.RunTerminalClass
	StopReason    domain.RunStopReason
}

// TranscriptParser is an optional runner seam used by transcript recovery.
// Implementations should reuse the same per-runner parsing logic used for live
// execution rather than introducing a second translation layer.
type TranscriptParser interface {
	ParseTranscriptLine(runID uuid.UUID, line string) TranscriptParseResult
}

// TranscriptDocumentParser is an optional adapter for native session files
// whose wire format is one complete document instead of JSONL. The indexer
// still owns capture, search projection and checkpointing; the harness codec
// package owns document decoding.
type TranscriptDocumentParser interface {
	ParseTranscriptDocument(runID uuid.UUID, document []byte) TranscriptParseResult
}

// TranscriptParserFactory creates a fresh parser for one logical transcript
// consumption. Callers that tail live output and then perform a final drain
// must share the returned parser across both Consume calls so replay state
// follows the transcript stream rather than resetting per line.
type TranscriptParserFactory interface {
	NewTranscriptParser() TranscriptParser
}

// TranscriptModelSetter supplies the resolved model to transcript-derived
// parsers. Recovery/import paths do not replay BuildArgs, so they must carry
// this attribution explicitly instead of silently emitting an unlabeled use.
type TranscriptModelSetter interface {
	SetTranscriptModel(string)
}

// TranscriptBillingSetter supplies the immutable billing context stamped for
// the run. Replay must never infer billing from current resource policy.
type TranscriptBillingSetter interface {
	SetTranscriptBilling(domain.BillingSnapshot)
}

// TranscriptSessionSetter names the provider session a parser or stream
// state reads and whether it reads that session from its start. A parser that
// starts at a cursor (an interactive tail, a recovery drain, a continuation)
// never sees the session's first line, yet its usage reports must name the
// session whose cumulative counters they carry, and must not count a counter
// that covers earlier turns as new usage.
type TranscriptSessionSetter interface {
	SetTranscriptSession(sessionID string, fromStart bool)
}

// TranscriptInterruptedTurnFinalizer closes the final turn of a transcript whose
// harness was stopped before it wrote its own turn boundary. It returns that
// turn's usage receipt only when the transcript proves no model request was
// outstanding when it ended; otherwise ok is false and usage stays unknown.
// Call it once, after every line has been parsed with the same parser.
type TranscriptInterruptedTurnFinalizer interface {
	FinalizeInterruptedTurn(runID uuid.UUID, at time.Time) (events []*domain.RunEvent, ok bool)
}

// BillingStateSetter supplies the immutable billing context stamped for the
// run to a per-run codec state used by the live decode path. A codec that
// emits a runner-reported charge must honor this basis: a subscription or
// local run records an explicit zero charge, never a metered estimate.
// The durable-transcript replay path uses TranscriptBillingSetter instead.
type BillingStateSetter interface {
	SetStateBilling(domain.BillingSnapshot)
}

// TranscriptRetentionSetter selects whether echoed user/operator turns are
// retained during a durable transcript import. Live execution keeps the
// historical suppression behavior; imported evidence opts into redacted,
// typed user turns for intervention and progression analysis.
type TranscriptRetentionSetter interface {
	SetTranscriptRetention(bool)
}

// TranscriptVersioner names the version of the events a parser derives from
// a transcript. A parser bumps it when the same lines start producing
// different events; the Transcript Indexer re-imports files that an older
// version read. A parser without it is version 0.
type TranscriptVersioner interface {
	TranscriptVersion() int
}

// AgentLaunchInfo exposes the per-agent facts the interactive execution
// substrate needs to build a launch command for the real interactive CLI: the
// per-run tag env key (so the reconciler can attribute the process from
// /proc) and the resolved binary path. core.Runner satisfies this by
// delegating to its codec, mirroring how it satisfies [TranscriptParser].
// Callers resolve it via Registry.Get(runnerType) + a type assertion, the same
// pattern transcript recovery uses.
type AgentLaunchInfo interface {
	Type() domain.RunnerType
	TagEnvKey() string
	BinaryPath() string
	ControlArgs(cfg *domain.RunConfig) ([]string, error)
}

// CodexLaunchSettings is the typed wire contract for managed app-server launches.
// Permission selection remains codec-owned; consumers only render these controls.
type CodexLaunchSettings struct {
	ControlsVersion       int    `json:"controlsVersion"`
	Model                 string `json:"model,omitempty"`
	ReasoningEffort       string `json:"reasoningEffort,omitempty"`
	ContextLimitTokens    int    `json:"contextLimitTokens,omitempty"`
	ApprovalPolicy        string `json:"approvalPolicy"`
	Sandbox               string `json:"sandbox"`
	NetworkAccessDisabled bool   `json:"networkAccessDisabled,omitempty"`
}

type NativeCodexLaunchInfo interface {
	NativeCodexSettings(*domain.RunConfig) (CodexLaunchSettings, error)
}

// RuntimeVersionReporter exposes the concrete CLI runtime version observed for
// the resolved runner. It is the live-only runtime identity a run admission
// persists as RuntimeVersion and a qualification receipt requires. Callers
// type-assert it and treat an absent reporter or an error as "runtime version
// not observable" rather than as zero, so an unobserved value never qualifies a
// dependent route.
type RuntimeVersionReporter interface {
	RuntimeVersion(ctx context.Context) (string, error)
}

// -----------------------------------------------------------------------------
// FlagValidator - Validates runner-specific flags against allowlists
// -----------------------------------------------------------------------------

// FlagValidator validates runner-specific flags against runner allowlists.
// This is a SEAM: testable without real runners, swappable in tests.
type FlagValidator interface {
	ValidateFlags(runnerType domain.RunnerType, flags []string) error
	AllowedFlags(runnerType domain.RunnerType) []string
	SupportedFeatures(runnerType domain.RunnerType) []string
}

// RegistryFlagValidator derives allowlists from runner Capabilities.
type RegistryFlagValidator struct {
	registry Registry
}

// NewRegistryFlagValidator creates a FlagValidator backed by a runner registry.
func NewRegistryFlagValidator(registry Registry) *RegistryFlagValidator {
	return &RegistryFlagValidator{registry: registry}
}

// ValidateFlags checks that all flags are in the runner's allowlist.
func (v *RegistryFlagValidator) ValidateFlags(rt domain.RunnerType, flags []string) error {
	r, err := v.registry.Get(rt)
	if err != nil {
		return err
	}
	allowed := make(map[string]bool)
	for _, f := range r.Capabilities().AllowedExtraFlags {
		allowed[f] = true
	}
	var invalid []string
	for _, flag := range flags {
		name := flag
		if idx := strings.Index(flag, "="); idx > 0 {
			name = flag[:idx]
		}
		if !allowed[name] {
			invalid = append(invalid, flag)
		}
	}
	if len(invalid) > 0 {
		return domain.NewValidationError("extraFlags",
			"runner "+string(rt)+" does not allow: "+strings.Join(invalid, ", ")+
				" (allowed: "+strings.Join(r.Capabilities().AllowedExtraFlags, ", ")+")")
	}
	return nil
}

// AllowedFlags returns the allowlist for the given runner type.
func (v *RegistryFlagValidator) AllowedFlags(rt domain.RunnerType) []string {
	r, err := v.registry.Get(rt)
	if err != nil {
		return nil
	}
	return r.Capabilities().AllowedExtraFlags
}

// SupportedFeatures returns the supported features for the given runner type.
func (v *RegistryFlagValidator) SupportedFeatures(rt domain.RunnerType) []string {
	r, err := v.registry.Get(rt)
	if err != nil {
		return nil
	}
	return r.Capabilities().SupportedFeatures
}

// Verify interface compliance
var _ FlagValidator = (*RegistryFlagValidator)(nil)

// -----------------------------------------------------------------------------
// Registry - Runner registration and lookup
// -----------------------------------------------------------------------------

// Registry manages available runner implementations.
type Registry interface {
	// Register adds a runner to the registry.
	Register(runner Runner) error

	// Get retrieves a runner by type.
	Get(runnerType domain.RunnerType) (Runner, error)

	// List returns all registered runners.
	List() []Runner

	// Available returns runners that are currently available.
	Available(ctx context.Context) []Runner
}

// -----------------------------------------------------------------------------
// Factory - Runner creation
// -----------------------------------------------------------------------------

// Factory creates runner instances with specific configurations.
type Factory interface {
	// Create creates a runner for the specified type.
	Create(runnerType domain.RunnerType, config Config) (Runner, error)
}

// Config holds common runner configuration.
type Config struct {
	// BinaryPath is the path to the runner binary (if applicable).
	BinaryPath string

	// Timeout is the default execution timeout.
	Timeout time.Duration

	// WorkDir is the default working directory.
	WorkDir string

	// Environment contains default environment variables.
	Environment map[string]string
}
