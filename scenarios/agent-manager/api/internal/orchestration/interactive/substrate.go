// This file defines the substrate dependencies used by interactive sessions.
package interactive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"agent-manager/internal/adapters/runner"
	"agent-manager/internal/adapters/webconsole"
	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration/phases"

	"github.com/google/uuid"
)

const (
	// defaultDiscoveryTimeout bounds how long Launch waits for the agent's first
	// transcript to appear after the session is created. It must cover a real
	// interactive CLI's cold boot (node startup, sandbox/bubblewrap init, TUI
	// render) plus the first prompt landing and starting a turn. A cold,
	// run-scoped Codex home was observed to still be initializing its TUI, model
	// cache, and plugin cache after 55 seconds; keep a three-minute budget so a
	// valid first launch is not classified as a failed run before it can create
	// its first transcript. This is a launch budget, not a polling cadence.
	defaultDiscoveryTimeout = 3 * time.Minute
	defaultPollInterval     = 250 * time.Millisecond
	defaultStopGrace        = 750 * time.Millisecond
	// defaultShellReadyTimeout bounds the wait for the shell created by
	// web-console before the launch command is submitted. Codex sessions can
	// spend several seconds creating a fresh persistent pane; sending the
	// command before Bash has a prompt drops it, and the later task prompt then
	// lands in Bash instead of the agent TUI.
	defaultShellReadyTimeout = 15 * time.Second
	// defaultPromptBootDelay is the beat we wait after the session is created
	// (which launches the CLI) before pasting the run's initial prompt. A paste
	// into a not-yet-rendered TUI can be silently dropped, so we let claude/codex
	// draw their first frame first. Bounded and best-effort — the resend below is
	// the real safety net.
	defaultPromptBootDelay = 2 * time.Second
	// defaultPromptResendAfter is the interval discovery waits, with no transcript
	// yet, before re-delivering the prompt. A freshly launched CLI writes no
	// transcript until its first turn starts, so transcript appearance is the
	// natural ack that the prompt landed. Re-delivery (bounded by the discovery
	// timeout) recovers a paste dropped by a slow boot AND clears a one-shot
	// in-band gate that swallows a delivery — notably claude's first-run
	// "trust this folder?" dialog: the earlier paste accepts the dialog, a later
	// one lands the prompt. Kept comfortably above turn-start latency so a
	// delivered prompt is detected before the next re-delivery.
	defaultPromptResendAfter = 5 * time.Second
	// defaultGoalInstallTimeout bounds the wait for the native objective to
	// appear as an active marker in the current transcript before the task prompt
	// is pasted. A transcript file alone is not an acknowledgement: the TUI may
	// still be composing the /goal command.
	defaultGoalInstallTimeout = 15 * time.Second
)

// LaunchInfoResolver resolves the per-agent launch facts (tag env key, binary
// path) for a runner type. A registry-backed resolver ([RegistryLaunchInfo]) is
// used in production; tests supply a trivial one.
type LaunchInfoResolver func(domain.RunnerType) (runner.AgentLaunchInfo, error)

// RegistryLaunchInfo adapts a runner.Registry to a LaunchInfoResolver, resolving
// the runner and asserting it exposes runner.AgentLaunchInfo — the same
// resolve-then-assert pattern transcript recovery uses for TranscriptParser.
func RegistryLaunchInfo(reg runner.Registry) LaunchInfoResolver {
	return func(rt domain.RunnerType) (runner.AgentLaunchInfo, error) {
		if reg == nil {
			return nil, fmt.Errorf("runner registry is not configured")
		}
		r, err := reg.Get(rt)
		if err != nil {
			return nil, err
		}
		info, ok := r.(runner.AgentLaunchInfo)
		if !ok {
			return nil, fmt.Errorf("runner %s does not expose interactive launch info", rt)
		}
		return info, nil
	}
}

// Substrate creates, launches, and stops interactive web-console sessions for a
// run. It owns the session lifecycle and the launch-command + transcript-
// discovery contract; it does not tail the transcript or interpret events —
// that is Phase 3/4, which build on the TranscriptPath this substrate resolves.
type Substrate struct {
	sessions   webconsole.SessionController
	launchInfo LaunchInfoResolver

	// homeDir overrides the user home for claude transcript discovery (tests).
	homeDir string

	discoveryTimeout   time.Duration
	pollInterval       time.Duration
	stopGrace          time.Duration
	promptBootDelay    time.Duration
	promptResendAfter  time.Duration
	goalInstallTimeout time.Duration
	now                func() time.Time
}

// Option configures a Substrate.
type Option func(*Substrate)

// WithHomeDir overrides the home directory used for claude transcript discovery.
func WithHomeDir(dir string) Option { return func(s *Substrate) { s.homeDir = dir } }

// WithDiscoveryTimeout bounds how long Launch waits for the transcript to appear.
func WithDiscoveryTimeout(d time.Duration) Option {
	return func(s *Substrate) {
		if d > 0 {
			s.discoveryTimeout = d
		}
	}
}

// WithPollInterval sets the transcript-discovery poll cadence.
func WithPollInterval(d time.Duration) Option {
	return func(s *Substrate) {
		if d > 0 {
			s.pollInterval = d
		}
	}
}

// WithStopGrace sets the delay between the interrupt sequence and the archive
// fallback in Stop.
func WithStopGrace(d time.Duration) Option {
	return func(s *Substrate) {
		if d >= 0 {
			s.stopGrace = d
		}
	}
}

// WithPromptBootDelay sets the delay between session creation and pasting the
// run's initial prompt (giving the CLI's TUI a beat to render). Zero disables
// the delay (used by tests and by the no-prompt path).
func WithPromptBootDelay(d time.Duration) Option {
	return func(s *Substrate) {
		if d >= 0 {
			s.promptBootDelay = d
		}
	}
}

// WithPromptResendAfter sets how long discovery waits with no transcript before
// resending the initial prompt once.
func WithPromptResendAfter(d time.Duration) Option {
	return func(s *Substrate) {
		if d > 0 {
			s.promptResendAfter = d
		}
	}
}

// WithGoalInstallTimeout bounds the required native-objective installation
// acknowledgement before the initial task prompt may be submitted.
func WithGoalInstallTimeout(d time.Duration) Option {
	return func(s *Substrate) {
		if d > 0 {
			s.goalInstallTimeout = d
		}
	}
}

// WithClock overrides the clock (tests).
func WithClock(now func() time.Time) Option {
	return func(s *Substrate) {
		if now != nil {
			s.now = now
		}
	}
}

// NewSubstrate builds a Substrate from a web-console session controller and a
// launch-info resolver.
func NewSubstrate(sessions webconsole.SessionController, launchInfo LaunchInfoResolver, opts ...Option) *Substrate {
	s := &Substrate{
		sessions:           sessions,
		launchInfo:         launchInfo,
		discoveryTimeout:   defaultDiscoveryTimeout,
		pollInterval:       defaultPollInterval,
		stopGrace:          defaultStopGrace,
		promptBootDelay:    defaultPromptBootDelay,
		promptResendAfter:  defaultPromptResendAfter,
		goalInstallTimeout: defaultGoalInstallTimeout,
		now:                time.Now,
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// LaunchParams is the input to Launch.
type LaunchParams struct {
	RequestedSessionID string
	RunID              uuid.UUID
	RunnerType         domain.RunnerType
	Tag                string
	// StoreOwnerID is the durable Agent Manager store identity used by the host
	// reaper to distinguish this launch from workers owned by another instance.
	StoreOwnerID string
	WorkingDir   string
	// RunDir is the agent-manager-owned per-run directory. codex/grok session
	// homes are created under it; claude ignores it.
	RunDir string
	// DisplayLabel is the web-console sidebar label; defaults to the tag.
	DisplayLabel string
	// Prompt is the run's initial task prompt, typed into the freshly launched
	// CLI to start the first turn (locked decision 4 — the prompt is typed into
	// the session, not passed on the command line). Empty means no prompt is
	// delivered (the launch just creates the session and discovers the transcript
	// — used by the fake-CLI integration harnesses that self-start a turn).
	Prompt string
	// NativeObjective is an optional harness-native completion objective. It is
	// delivered before the task prompt only when the resolved runner capability
	// explicitly supports it.
	NativeObjective  string
	FreshRecovery    bool
	NativeGoalOrigin webconsole.NativeGoalOrigin
	// PromptCarriedFallback is the same task prompt with the complete finish line
	// included. If native objective acknowledgement fails after command submission
	// and the launch context is still live, Launch delivers this prompt instead
	// of abandoning otherwise usable work.
	PromptCarriedFallback string
	Model                 string
	Effort                domain.Effort
	Config                *domain.RunConfig
	// HumanOwnerSubject is the verified human this interactive run is attributed
	// to, set ONLY when the run was spawned by a verified independent human (a
	// tunnel-UI spawn). It is forwarded to web-console so the session's
	// stable-create owner is the operator, not agent-manager's service principal.
	// Empty for service/agent-spawned runs.
	HumanOwnerSubject string
	// AgentRunIdentityToken is sent only in the typed reserved Create request; it is never part of the launch command.
	AgentRunIdentityToken                 string
	ManagedResearchReview                 bool
	PersistManagedReviewCreateFingerprint func(context.Context, string) error
}

// LaunchResult is the durable outcome of a launch.
type LaunchResult struct {
	SessionID      string
	TranscriptPath string
	LaunchCommand  string
	ExecutionMode  domain.ExecutionMode
	// GoalDelivery records how the completion objective reached the harness.
	// Empty when the run has no completion objective.
	GoalDelivery string
}

// Goal delivery mechanisms recorded on a run. native_verified is upgraded by
// the coordinator when a terminal native goal marker is observed;
// native_unverified means the active objective was acknowledged but no terminal
// native goal marker has been observed yet.
const (
	GoalDeliveryNativeVerified   = "native_verified"
	GoalDeliveryNativeUnverified = "native_unverified"
	GoalDeliveryPromptCarried    = "prompt_carried"
	// GoalDeliveryPromptFallback records that native goal acknowledgement failed
	// and the complete finish line was delivered with the task prompt.
	GoalDeliveryPromptFallback = "prompt_carried_fallback"
)

// Launch creates a web-console session running the real interactive agent CLI,
// submits the launch command after the shell boot window, delivers the run's initial task prompt into it, and resolves the agent-owned
// transcript path. The flow (design §1 + §4 addendum) is: resolve launch info →
// build env-scoped launch command → create session with execute_launch_command
// → paste the initial prompt (after a boot beat) → discover the transcript the
// first turn produces.
//
// Prompt delivery MUST precede discovery: a freshly launched claude/codex TUI
// sits idle and writes no transcript until its first turn starts, so the paste
// is what makes the transcript appear. Transcript appearance is therefore the
// natural ack — while none shows, discovery re-delivers the prompt every
// promptResendAfter (bounded by the discovery timeout), recovering a paste lost
// to a slow boot and clearing a one-shot in-band gate that swallows a delivery
// (claude's first-run trust dialog), before failing with a clear error.
//
// The returned LaunchResult always carries the created SessionID (once the
// session exists) even when prompt delivery or transcript discovery fails, so
// the caller can persist the session id and still tear the session down.
// ExecutionMode is set to interactive on the happy path.
func (s *Substrate) Launch(ctx context.Context, p LaunchParams) (LaunchResult, error) {
	spec, ok := specFor(p.RunnerType)
	if !ok {
		return LaunchResult{}, fmt.Errorf("interactive mode is not supported for runner %q (descoped from v1)", p.RunnerType)
	}

	info, err := s.launchInfo(p.RunnerType)
	if err != nil {
		return LaunchResult{}, fmt.Errorf("resolve interactive launch info for %s: %w", p.RunnerType, err)
	}
	promptToDeliver := p.Prompt
	goalDelivery := ""
	nativeObjectiveEnabled := p.NativeObjective != ""
	var goalParserFactory runner.TranscriptParserFactory
	if nativeObjectiveEnabled {
		factory, ok := info.(runner.TranscriptParserFactory)
		if !ok {
			if strings.TrimSpace(p.PromptCarriedFallback) == "" {
				return LaunchResult{}, fmt.Errorf("runner %s has no transcript parser for native objective acknowledgement and no prompt-carried fallback", p.RunnerType)
			}
			nativeObjectiveEnabled = false
			promptToDeliver = p.PromptCarriedFallback
			goalDelivery = GoalDeliveryPromptFallback
		} else {
			goalParserFactory = factory
		}
	}
	fallbackToPrompt := func() bool {
		if ctx.Err() != nil || strings.TrimSpace(p.PromptCarriedFallback) == "" {
			return false
		}
		promptToDeliver = p.PromptCarriedFallback
		goalDelivery = GoalDeliveryPromptFallback
		return true
	}

	// Pre-create the relocated session home and seed it with the shared home's
	// credentials so the launched CLI stays authenticated (design §4) — a fresh
	// home with no auth drops the CLI to a sign-in wall and it never starts a turn.
	if spec.relocatesHome() {
		home := homeDirFor(spec, p.RunDir)
		if err := os.MkdirAll(home, 0o755); err != nil {
			return LaunchResult{}, fmt.Errorf("create %s for %s: %w", spec.homeEnvVar, p.RunnerType, err)
		}
		if err := seedRelocatedHome(spec, home, p.WorkingDir, s.homeDir); err != nil {
			return LaunchResult{}, err
		}
	}
	if p.RunnerType == domain.RunnerTypeClaudeCode {
		// Claude keeps its authenticated shared home, but workspace trust is
		// keyed by the exact cwd. Protected runs use a generated merged path,
		// so the canonical repository's existing trust entry is insufficient.
		if err := ensureClaudeProjectTrusted(s.homeDir, p.WorkingDir); err != nil {
			return LaunchResult{}, fmt.Errorf("pre-authorize Claude workspace %s: %w", p.WorkingDir, err)
		}
	}

	launchCmd, err := BuildLaunchCommand(LaunchCommandParams{
		RunnerType:   p.RunnerType,
		BinaryPath:   info.BinaryPath(),
		TagEnvKey:    info.TagEnvKey(),
		Tag:          p.Tag,
		StoreOwnerID: p.StoreOwnerID,
		WorkingDir:   p.WorkingDir,
		RunDir:       p.RunDir,
		Model:        p.Model,
		Effort:       p.Effort,
		Config:       p.Config,
		ControlArgs:  info.ControlArgs,
	})
	if err != nil {
		return LaunchResult{}, err
	}

	label := p.DisplayLabel
	if label == "" {
		label = p.Tag
	}
	nativeCodexGoal := p.RunnerType == domain.RunnerTypeCodex && strings.TrimSpace(p.NativeObjective) != ""
	create := webconsole.CreateSessionParams{
		RequestedSessionID: p.RequestedSessionID,
		LaunchCommand:      launchCmd,
		// Submit explicitly below after the shell boot window. Web Console's
		// create-time execute path only bracket-pastes this command, which
		// leaves it pending at a POSIX shell prompt.
		Execute:               false,
		DisplayLabel:          label,
		Backend:               "persistent",
		HumanOwnerSubject:     p.HumanOwnerSubject,
		AgentRunIdentityToken: p.AgentRunIdentityToken,
	}
	if nativeCodexGoal {
		provider, ok := info.(runner.NativeCodexLaunchInfo)
		if !ok {
			return LaunchResult{}, errors.New("native Codex launch has no typed settings provider")
		}
		cfg := p.Config
		if cfg == nil {
			cfg = &domain.RunConfig{Model: p.Model, Effort: p.Effort}
		}
		settings, settingsErr := provider.NativeCodexSettings(cfg)
		if settingsErr != nil {
			return LaunchResult{}, fmt.Errorf("translate native Codex controls: %w", settingsErr)
		}
		codexHome := filepath.Join(p.RunDir, "codex")
		launchEnvironment := map[string]string{"CODEX_HOME": codexHome}
		if strings.TrimSpace(p.StoreOwnerID) != "" {
			launchEnvironment[phases.AgentManagerStoreOwnerEnv] = p.StoreOwnerID
		}
		descriptor, marshalErr := json.Marshal(struct {
			runner.CodexLaunchSettings
			Agent          string            `json:"agent"`
			LaunchMode     string            `json:"launchMode"`
			WorkspaceRoots []string          `json:"workspaceRoots"`
			Environment    map[string]string `json:"environment"`
		}{settings, "codex", "codex_app_server", []string{p.WorkingDir}, launchEnvironment})
		if marshalErr != nil {
			return LaunchResult{}, fmt.Errorf("encode managed Codex launch descriptor: %w", marshalErr)
		}
		create.ManagedResearchReview = p.ManagedResearchReview && settings.NetworkAccessDisabled && p.AgentRunIdentityToken != ""
		if create.ManagedResearchReview {
			create.PersistManagedReviewCreateFingerprint = p.PersistManagedReviewCreateFingerprint
		}
		create.LaunchCommand = ""
		create.AgentType = "codex"
		create.LaunchMode = "codex_app_server"
		create.LaunchDescriptorJSON = string(descriptor)
		create.WorkingDir = p.WorkingDir
	}

	launchedAt := s.now()
	sessionID, err := s.sessions.CreateSession(ctx, create)
	if err != nil {
		return LaunchResult{}, fmt.Errorf("create interactive session for %s: %w", p.RunnerType, err)
	}

	if p.RequestedSessionID != "" && sessionID != p.RequestedSessionID {
		return LaunchResult{}, fmt.Errorf("reserved interactive session identity mismatch")
	}
	result := LaunchResult{
		SessionID:     sessionID,
		LaunchCommand: launchCmd,
		ExecutionMode: domain.ExecutionModeInteractive,
	}
	if nativeCodexGoal {
		controller, ok := s.sessions.(webconsole.NativeGoalController)
		if !ok {
			return result, errors.New("managed Codex session has no native goal controller")
		}
		sender, ok := s.sessions.(webconsole.NativeOwnerPromptSender)
		if !ok {
			return result, errors.New("managed Codex session has no receiver-bound native prompt sender")
		}
		probe, ok := s.sessions.(webconsole.NativeAgentProbe)
		if !ok {
			return result, errors.New("managed Codex session has no native owner state reader")
		}
		info, err := s.sessions.GetSession(ctx, sessionID)
		if err != nil {
			return result, fmt.Errorf("read created managed Codex session: %w", err)
		}
		if info.ID != sessionID || info.LaunchMode != "codex_app_server" || info.ControlMode != "native_capable" || info.NativeOwner == "" || info.NativeThreadID == "" {
			return result, errors.New("created Agent Manager Codex session did not establish its native owner binding")
		}
		observation, err := probe.ObserveNativeAgent(ctx, sessionID, info.NativeThreadID)
		if err != nil || (observation.State != webconsole.NativeAgentIdle && observation.State != webconsole.NativeAgentBusy) || observation.Generation != info.NativeOwner {
			if err == nil {
				err = fmt.Errorf("native owner is not live in the created generation (state=%q generationMatch=%t)", observation.State, observation.Generation == info.NativeOwner)
			}
			return result, fmt.Errorf("verify created Codex native owner before goal installation: %w", err)
		}
		if carryRecoveredGoal(p, observation) {
			promptToDeliver = p.PromptCarriedFallback
			result.GoalDelivery = GoalDeliveryPromptCarried
		} else {
			objective := runner.NativeGoalObjective(p.NativeObjective)
			goalStatus, err := controller.SetNativeGoalForSession(ctx, sessionID, info.NativeThreadID, observation.Generation, objective, "active", p.NativeGoalOrigin, nil)
			if err != nil {
				return result, fmt.Errorf("install Codex provider-owned goal: %w", err)
			}
			if goalStatus != "active" {
				return result, fmt.Errorf("Codex provider goal status = %q, want active", goalStatus)
			}
			observation, err = probe.ObserveNativeAgent(ctx, sessionID, info.NativeThreadID)
			if err != nil || observation.State == webconsole.NativeAgentUnknown || observation.Generation != info.NativeOwner || !observation.GoalAvailable || !observation.HasGoal || observation.GoalStatus != "active" {
				if err == nil {
					err = fmt.Errorf("native owner did not confirm the exact active goal (state=%q goalAvailable=%t hasGoal=%t status=%q)", observation.State, observation.GoalAvailable, observation.HasGoal, observation.GoalStatus)
				}
				return result, fmt.Errorf("verify Codex provider-owned goal: %w", err)
			}
			if promptToDeliver != "" {
				if err := awaitGoalTurn(ctx, probe, info, observation); err != nil {
					return result, err
				}
			}
			result.GoalDelivery = GoalDeliveryNativeUnverified
		}
		if promptToDeliver != "" {
			submission, submitErr := sender.SendPromptForNativeOwner(ctx, sessionID, info.NativeThreadID, info.NativeOwner, promptToDeliver, interactivePromptSource(p.RunID))
			if submitErr != nil {
				return result, fmt.Errorf("deliver initial task through Codex native owner: %w", submitErr)
			}
			if !submission.Verified {
				return result, errors.New("initial Codex native prompt delivery was not verified")
			}
		}

		result.LaunchCommand = ""
		transcriptPath, err := s.discoverTranscript(ctx, DiscoverParams{RunnerType: p.RunnerType, WorkingDir: p.WorkingDir, RunDir: p.RunDir, LaunchedAt: launchedAt, HomeDir: s.homeDir}, nil)
		if err != nil {
			return result, err
		}
		result.TranscriptPath = transcriptPath
		return result, nil
	}
	// Web Console's launch-command create option bracket-pastes the command but
	// does not submit it. Stage the command at create time so it remains durable
	// session metadata, then submit it after the shell boot window through the
	// literal-input seam. Sending the command before the shell is ready can lose
	// it; sending the later prompt first would feed task text to Bash.
	if err := s.awaitBoot(ctx); err != nil {
		return result, err
	}
	if s.promptBootDelay > 0 && (p.Prompt != "" || p.NativeObjective != "") {
		if err := s.awaitShellReady(ctx, sessionID); err != nil {
			return result, err
		}
	}
	if err := s.sessions.SendText(ctx, sessionID, launchCmd+"\n", interactivePromptSource(p.RunID)); err != nil {
		return result, fmt.Errorf("deliver launch command to %s: %w", p.RunnerType, err)
	}
	// The launch command is submitted to a shell, so the shell must finish
	// replacing itself with the selected TUI before either the native objective
	// or task prompt is typed. Codex can take longer than the shell hand-off on
	// a cold session; without this second beat those inputs are consumed by
	// Bash, producing a misleading "no viable assistant" run.
	if err := s.awaitBoot(ctx); err != nil {
		return result, err
	}
	// Give the just-created interactive process its normal boot window before
	// typing the first task into its TUI. Interactive agents must receive the
	// task through Web Console's paste-plus-Enter path: a positional CLI prompt
	// can leave current Codex releases idle without creating a thread or
	// transcript (observed with codex-cli 0.144.6).
	var resend func() error
	if promptToDeliver != "" || nativeObjectiveEnabled {
		if nativeObjectiveEnabled {
			// Establish the transcript parser state and byte cursor before sending
			// /goal. Existing active markers are only prefix context; they cannot
			// acknowledge this request.
			discovery := DiscoverParams{
				RunnerType: p.RunnerType,
				WorkingDir: p.WorkingDir,
				RunDir:     p.RunDir,
				LaunchedAt: launchedAt,
				HomeDir:    s.homeDir,
			}
			watcher, err := s.newGoalInstallWatcher(ctx, discovery, goalParserFactory, p.RunID, singleLine(p.NativeObjective))
			if err != nil {
				if !fallbackToPrompt() {
					return result, fmt.Errorf("prepare native objective acknowledgement: %w", err)
				}
			} else {
				// Native slash commands must be typed as literal text, not bracketed
				// paste. SendCommand waits for composer ingest and uses a named Enter
				// with bounded screen verification.
				if _, err := s.sessions.SendCommand(ctx, sessionID, "/goal "+singleLine(p.NativeObjective), interactivePromptSource(p.RunID)); err != nil {
					return result, fmt.Errorf("deliver native objective to %s: %w", p.RunnerType, err)
				}
				// Do not submit task text until this run's transcript parser observes
				// a fresh, exact active objective in the current native session.
				if err := s.awaitGoalInstalled(ctx, discovery, watcher); err != nil {
					if !fallbackToPrompt() {
						return result, fmt.Errorf("wait for native objective acknowledgement before initial prompt: %w", err)
					}
				} else {
					goalDelivery = GoalDeliveryNativeUnverified
				}
			}
		}
		var deliver func() error
		if promptToDeliver != "" {
			deliver = func() error {
				// An unverified submit is left to transcript discovery to confirm;
				// ErrPromptNotSubmitted (the task is visibly stuck) fails the launch.
				_, err := s.sessions.SendPrompt(ctx, sessionID, promptToDeliver, interactivePromptSource(p.RunID))
				return err
			}
			if err := deliver(); err != nil {
				return result, fmt.Errorf("deliver initial prompt to %s: %w", p.RunnerType, err)
			}
			// Transcript appearance acknowledges that the prompt reached a turn. If
			// a cold TUI consumed an early paste during startup, retry on the bounded
			// discovery cadence so the task eventually lands on its input surface.
			resend = deliver
		}
	}
	// Record how the completion objective was delivered. A native objective
	// starts unverified; the coordinator upgrades it to native_verified when it
	// observes a goal marker. No native support means the finish line rode in
	// the task prompt.
	switch {
	case goalDelivery != "":
		result.GoalDelivery = goalDelivery
	case p.NativeObjective != "":
		result.GoalDelivery = GoalDeliveryNativeUnverified
	case p.Config != nil && strings.TrimSpace(p.Config.Until) != "":
		result.GoalDelivery = GoalDeliveryPromptCarried
	}

	transcriptPath, err := s.discoverTranscript(ctx, DiscoverParams{
		RunnerType: p.RunnerType,
		WorkingDir: p.WorkingDir,
		RunDir:     p.RunDir,
		LaunchedAt: launchedAt,
		HomeDir:    s.homeDir,
	}, resend)
	if err != nil {
		// Session is live; return it so the caller can persist + tear down.
		return result, fmt.Errorf("discover transcript for %s (session %s): %w", p.RunnerType, sessionID, err)
	}
	result.TranscriptPath = transcriptPath
	return result, nil
}

// awaitShellReady waits until web-console has attached the PTY shell. A
// CreateSession response only means the session record exists; the shell can
// still be booting. This distinction matters for slow Codex launches because
// SendText is literal PTY input and is otherwise silently lost before Bash is
// reading.
func (s *Substrate) awaitShellReady(ctx context.Context, sessionID string) error {
	deadline := s.now().Add(defaultShellReadyTimeout)
	for {
		screen, err := s.sessions.Screen(ctx, sessionID, false)
		if err == nil && shellPromptReady(screen) {
			return nil
		}
		if !s.now().Before(deadline) {
			if err != nil {
				return fmt.Errorf("wait for web-console shell for %s: %w", sessionID, err)
			}
			return fmt.Errorf("web-console shell for %s did not become ready within %s", sessionID, defaultShellReadyTimeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(s.pollInterval):
		}
	}
}

func shellPromptReady(screen string) bool {
	for _, line := range strings.Split(screen, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasSuffix(trimmed, "$") || strings.HasSuffix(trimmed, "#") {
			return true
		}
	}
	return false
}

func interactivePromptSource(runID uuid.UUID) string {
	return "agent-manager:run-" + runID.String()
}

// singleLine collapses an objective to one line so it can be submitted as a
// single slash command. Interactive TUIs treat the first newline as the Enter
// keypress, so a multi-line objective would be truncated at its first line.
func singleLine(objective string) string {
	return runner.NativeGoalObjective(objective)
}

// awaitBoot waits promptBootDelay (or returns immediately when disabled),
// honouring context cancellation so a stopped launch does not block.
func (s *Substrate) awaitBoot(ctx context.Context) error {
	if s.promptBootDelay <= 0 {
		return nil
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(s.promptBootDelay):
		return nil
	}
}

// discoverTranscript polls findTranscript until the transcript appears or the
// discovery timeout elapses. If resend is non-nil, it re-delivers the prompt
// every promptResendAfter while no transcript has appeared — recovering a paste
// dropped by a not-yet-rendered TUI and clearing a one-shot in-band launch gate
// that swallows a delivery (claude's first-run trust dialog). Re-delivery is
// bounded by the discovery deadline; a resend error is non-fatal because the
// deadline is the authoritative failure.
// goalInstallWatcher keeps the selected parser state and byte offset across
// polls. The prefix present before /goal is parsed to seed session correlation,
// but only bytes appended afterward may acknowledge the requested objective.
type goalInstallWatcher struct {
	factory       runner.TranscriptParserFactory
	parser        runner.TranscriptParser
	runID         uuid.UUID
	objective     string
	path          string
	cursor        int64
	freshFloor    int64
	recordIsFresh bool
	sessionID     string
}

func (s *Substrate) newGoalInstallWatcher(ctx context.Context, p DiscoverParams, factory runner.TranscriptParserFactory, runID uuid.UUID, objective string) (*goalInstallWatcher, error) {
	if factory == nil || strings.TrimSpace(objective) == "" {
		return nil, fmt.Errorf("native objective acknowledgement is not configured")
	}
	w := &goalInstallWatcher{factory: factory, runID: runID, objective: objective}
	if err := w.resetParser(); err != nil {
		return nil, err
	}
	path, err := findTranscript(p)
	if err != nil {
		return nil, fmt.Errorf("discover transcript before native objective: %w", err)
	}
	if path == "" {
		return w, nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("inspect transcript before native objective: %w", err)
	}
	w.path = path
	// Consume only the observed prefix to seed parser/session state. Goal
	// callbacks are intentionally absent: markers in this bounded byte extent
	// predate the /goal send that follows this snapshot. Consume returns the
	// last complete-line boundary; retain it so a partial final record can be
	// completed by a later append instead of starting the next read mid-JSON.
	extent := info.Size()
	w.freshFloor = extent
	if extent > 0 {
		w.cursor, _, err = runner.Consume(ctx, runner.ConsumeArgs{
			RunID: runID, Transcript: path, EndAt: extent, ParseFn: w.parser.ParseTranscriptLine,
			OnSessionID: func(id string) error {
				if strings.TrimSpace(id) != "" {
					w.sessionID = strings.TrimSpace(id)
				}
				return nil
			},
		})
		if err != nil {
			return nil, fmt.Errorf("read transcript prefix before native objective: %w", err)
		}
	}
	return w, nil
}

func (w *goalInstallWatcher) resetParser() error {
	w.parser = w.factory.NewTranscriptParser()
	if w.parser == nil {
		return fmt.Errorf("runner returned a nil transcript parser")
	}
	if setter, ok := w.parser.(interface {
		SetGoalContext(uuid.UUID, string, string)
	}); ok {
		setter.SetGoalContext(w.runID, "", w.objective)
	}
	w.cursor = 0
	w.freshFloor = 0
	w.recordIsFresh = false
	w.sessionID = ""
	return nil
}

// awaitGoalInstalled waits until the runner parser reports the exact active
// objective in a session represented by this transcript. A pre-existing file
// or old active marker cannot release SendPrompt. Timeout/cancellation fails
// Launch before task submission.
func (s *Substrate) awaitGoalInstalled(ctx context.Context, p DiscoverParams, w *goalInstallWatcher) error {
	deadline := s.now().Add(s.goalInstallTimeout)
	for {
		path, err := findTranscript(p)
		if err != nil {
			return fmt.Errorf("discover transcript while awaiting native objective: %w", err)
		}
		if path != "" {
			if w.path != "" && path != w.path {
				return fmt.Errorf("transcript changed while awaiting native objective")
			}
			if w.path == "" {
				// The first transcript appeared after the pre-send snapshot; the
				// launched process owns this run-scoped transcript stream.
				w.path = path
			}
			info, err := os.Stat(path)
			if err != nil {
				return fmt.Errorf("inspect transcript while awaiting native objective: %w", err)
			} else {
				if info.Size() < w.cursor {
					return fmt.Errorf("transcript was truncated while awaiting native objective")
				}
				installed := false
				lineStart := w.cursor
				parseLine := func(runID uuid.UUID, line string) runner.TranscriptParseResult {
					w.recordIsFresh = lineStart >= w.freshFloor
					lineStart += int64(len(line))
					return w.parser.ParseTranscriptLine(runID, line)
				}
				next, _, consumeErr := runner.Consume(ctx, runner.ConsumeArgs{
					RunID: w.runID, Transcript: path, StartAt: w.cursor, ParseFn: parseLine,
					OnSessionID: func(id string) error {
						if strings.TrimSpace(id) != "" {
							w.sessionID = strings.TrimSpace(id)
						}
						return nil
					},
					OnGoalStatus: func(marker runner.GoalMarker) error {
						installed = w.recordIsFresh && w.sessionID != "" && marker.Status == runner.GoalStatusActive && marker.Objective == w.objective
						return nil
					},
					StopAfterTranscriptResult: func(runner.TranscriptParseResult) bool { return installed },
				})
				w.cursor = next
				if installed {
					return nil
				}
				if consumeErr != nil {
					return fmt.Errorf("parse transcript while awaiting native objective: %w", consumeErr)
				}
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if !s.now().Before(deadline) {
			return fmt.Errorf("native objective was not acknowledged within %s", s.goalInstallTimeout)
		}
		remaining := deadline.Sub(s.now())
		wait := s.pollInterval
		if wait > remaining {
			wait = remaining
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func (s *Substrate) discoverTranscript(ctx context.Context, p DiscoverParams, resend func() error) (string, error) {
	start := s.now()
	deadline := start.Add(s.discoveryTimeout)
	nextResend := start.Add(s.promptResendAfter)
	for {
		path, err := findTranscript(p)
		if err != nil {
			return "", err
		}
		if path != "" {
			return path, nil
		}
		now := s.now()
		if now.After(deadline) {
			return "", fmt.Errorf("transcript did not appear within %s (%s)", s.discoveryTimeout, transcriptDiscoveryLocation(p))
		}
		if resend != nil && !now.Before(nextResend) {
			_ = resend()
			nextResend = now.Add(s.promptResendAfter)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(s.pollInterval):
		}
	}
}

// transcriptDiscoveryLocation identifies the exact durable location being
// watched. Include it in timeouts so an operator can distinguish a slow agent
// boot from an incompatible CLI storage layout without reconstructing the
// run-scoped home by hand.
func transcriptDiscoveryLocation(p DiscoverParams) string {
	spec, ok := specFor(p.RunnerType)
	if !ok {
		return "unsupported runner"
	}
	switch p.RunnerType {
	case domain.RunnerTypeCodex:
		return filepath.Join(homeDirFor(spec, p.RunDir), "sessions", "YYYY", "MM", "DD", "rollout-*.jsonl")
	case domain.RunnerTypeGrok:
		return filepath.Join(homeDirFor(spec, p.RunDir), "sessions", "<cwd>", "<session>", "updates.jsonl")
	case domain.RunnerTypeClaudeCode:
		home := p.HomeDir
		if home == "" {
			home, _ = os.UserHomeDir()
		}
		return filepath.Join(home, ".claude", "projects", SlugifyCwd(p.WorkingDir), "*.jsonl")
	default:
		return "unsupported runner"
	}
}

// Stop ends an interactive run's session. It sends the graceful interrupt
// sequence (Escape then Ctrl+C), waits a short grace so the CLI can react, then
// archives the session as the hard-kill fallback (design decision 6, risk R5):
// the process ends while web-console keeps the transcript. Archive is
// idempotent, so Stop always finalizes the session even if the
// interrupt left the CLI mid-turn. An interrupt failure is non-fatal as long as
// the archive succeeds.
func (s *Substrate) Stop(ctx context.Context, sessionID, source string) error {
	if sessionID == "" {
		return fmt.Errorf("interactive stop: empty session id")
	}
	interruptErr := s.sessions.Interrupt(ctx, sessionID, source)

	if s.stopGrace > 0 {
		select {
		case <-ctx.Done():
			// fall through to the archive fallback even on cancellation so the
			// session is not leaked.
		case <-time.After(s.stopGrace):
		}
	}

	if archiveErr := s.sessions.ArchiveSession(ctx, sessionID); archiveErr != nil {
		return errors.Join(interruptErr, archiveErr)
	}
	return nil
}

// ensureClaudeProjectTrusted records Claude's directory-trust bit for exactly
// workingDir in the user's shared config. Claude deliberately does not use a
// relocated config home: moving it would discard authenticated state and cause
// an OAuth gate. The update is idempotent and atomic so a restart cannot leave
// a partially written config file.
func ensureClaudeProjectTrusted(homeDir, workingDir string) error {
	workingDir = strings.TrimSpace(workingDir)
	if workingDir == "" {
		return fmt.Errorf("working directory is required")
	}
	if homeDir == "" {
		var err error
		homeDir, err = os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("resolve home directory: %w", err)
		}
	}
	if err := os.MkdirAll(homeDir, 0o700); err != nil {
		return fmt.Errorf("create home directory: %w", err)
	}

	configPath := filepath.Join(homeDir, ".claude.json")
	root := map[string]any{}
	mode := os.FileMode(0o600)
	if info, err := os.Stat(configPath); err == nil {
		mode = info.Mode().Perm()
		data, readErr := os.ReadFile(configPath)
		if readErr != nil {
			return fmt.Errorf("read config: %w", readErr)
		}
		if len(strings.TrimSpace(string(data))) > 0 {
			if err := json.Unmarshal(data, &root); err != nil {
				return fmt.Errorf("parse config: %w", err)
			}
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("stat config: %w", err)
	}
	if root == nil {
		root = map[string]any{}
	}
	projects, ok := root["projects"].(map[string]any)
	if !ok || projects == nil {
		projects = map[string]any{}
		root["projects"] = projects
	}
	project, ok := projects[workingDir].(map[string]any)
	if !ok || project == nil {
		project = map[string]any{}
		projects[workingDir] = project
	}
	if accepted, ok := project["hasTrustDialogAccepted"].(bool); ok && accepted {
		return nil
	}
	project["hasTrustDialogAccepted"] = true

	data, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(homeDir, ".claude.json.agent-manager-*")
	if err != nil {
		return fmt.Errorf("create temporary config: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("set config permissions: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write config: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync config: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close config: %w", err)
	}
	if err := os.Rename(tmpPath, configPath); err != nil {
		return fmt.Errorf("replace config: %w", err)
	}
	return nil
}

// CleanupCredentials removes the seeded credential/config files from a run's
// relocated home after its interactive session has been torn down. Callers pass
// the agent-manager-owned run dir (codex/grok relocate their home under it);
// it is a no-op for shared-home agents like claude. Call only once the CLI is
// dead (post-Stop or a failed launch), so a live session's authentication is
// never pulled out from under it.
func (s *Substrate) CleanupCredentials(runnerType domain.RunnerType, runDir string) error {
	spec, ok := specFor(runnerType)
	if !ok {
		return nil
	}
	return cleanupSeededHome(spec, homeDirFor(spec, runDir))
}

// ApplyToRun writes the durable interactive facts onto a run record: execution
// mode, web-console session id, and the resolved agent-owned transcript path
// (reusing Run.TranscriptPath — provenance differs from codec-pipe but the
// field is the same, per design §5). The caller persists the run afterwards.
func ApplyToRun(run *domain.Run, res LaunchResult) {
	if run == nil {
		return
	}
	if res.ExecutionMode != "" {
		run.ExecutionMode = res.ExecutionMode
	}
	if res.SessionID != "" {
		run.WebConsoleSessionID = res.SessionID
	}
	if res.TranscriptPath != "" {
		run.TranscriptPath = res.TranscriptPath
	}
	if res.GoalDelivery != "" {
		run.GoalDelivery = res.GoalDelivery
	}
}

// A recovery inherits completion criteria, not authority to create a new native
// goal. Decide before any mutation, never replay a failed or uncertain write.
func carryRecoveredGoal(p LaunchParams, state webconsole.NativeAgentObservation) bool {
	return p.FreshRecovery && !p.ManagedResearchReview && p.NativeGoalOrigin == webconsole.NativeGoalAutomatic &&
		state.State == webconsole.NativeAgentIdle && state.ActiveTurnID == "" && state.GoalAvailable && !state.HasGoal &&
		strings.TrimSpace(p.PromptCarriedFallback) != ""
}
