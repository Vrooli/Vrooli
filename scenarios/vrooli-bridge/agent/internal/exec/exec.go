// Package exec is the node-agent's job runner (OT-P0-004 node side / OT-P0-007).
// It receives a typed channel.JobPush, builds an argv — never a shell string —
// and executes the node's local `vrooli` CLI AS THE NON-PRIVILEGED RUNNER,
// streaming status/log/exit RunEvents back to the control plane. There is no
// code path here that constructs or runs `sh -c`: BuildArgv produces a
// []string{bin, tokens...} that CommandRunner hands directly to os/exec, and any
// token carrying a shell metacharacter is rejected before execution. Privileged
// provisioning is a structurally separate helper (Phase 4), never this runner.
package exec

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"vrooli-bridge/agent/internal/platform"

	"github.com/vrooli/cliresolve"
	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/shared"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// rejectExitCode is reported when a job is rejected before execution (bad verb,
// unsafe token). startFailureExitCode is reported when the command cannot start.
const (
	timeoutExitCode      = 124
	cancelExitCode       = 130
	rejectExitCode       = 126
	startFailureExitCode = 127
	deviceControlCLI     = "device-control"
)

// EventReporter delivers one RunEvent back to the control plane. The channel
// package wires the production implementation (a signed RunsService
// ReportRunEvent call); tests substitute a collector.
type EventReporter interface {
	Report(ctx context.Context, ev *sharedv1.RunEvent) error
}

// ArtifactUploader is the authenticated node-to-control-plane seam for small
// produced evidence files. It is deliberately separate from EventReporter so
// run lifecycle events remain replayable and artifact bytes have their own
// bounded request contract.
type ArtifactUploader interface {
	Upload(ctx context.Context, runID, name, mediaType string, data []byte) (artifactRef string, err error)
}

// CommandRunner executes an argv in dir, streaming combined stdout/stderr to
// onLog line-by-line, and returns the process exit code. Production wires
// osCommandRunner (command.go); tests substitute a fake. It NEVER receives a
// shell string — only a pre-split argv.
type CommandRunner interface {
	Run(ctx context.Context, argv []string, dir string, onLog func(string)) (exitCode int, err error)
}

// EnvironmentCommandRunner is the optional seam for job-scoped environment
// overlays. It is additive so existing command fakes remain valid.
type EnvironmentCommandRunner interface {
	RunWithEnvironment(ctx context.Context, argv []string, dir string, env []string, onLog func(string)) (exitCode int, err error)
}

// Runner executes typed jobs and reports their progress.
type Runner struct {
	bin           string
	workDir       string
	command       CommandRunner
	reporter      EventReporter
	uploader      ArtifactUploader
	artifactDir   string
	credentialEnv CredentialEnvironment
	cliResolver   interface{ Executable(string) (string, error) }
	now           func() time.Time
}

type CredentialEnvironment interface {
	Take(logicalID, field string) ([]byte, bool)
}

// Option customises a Runner.
type Option func(*Runner)

// WithClock overrides the time source (tests).
func WithClock(now func() time.Time) Option { return func(r *Runner) { r.now = now } }

// WithCommandRunner overrides the command execution seam (tests).
func WithCommandRunner(c CommandRunner) Option { return func(r *Runner) { r.command = c } }

// WithArtifactUploader wires the node-authenticated produced-artifact sink.
func WithArtifactUploader(u ArtifactUploader) Option { return func(r *Runner) { r.uploader = u } }

// WithArtifactDir selects the private directory used for typed output files.
func WithArtifactDir(dir string) Option { return func(r *Runner) { r.artifactDir = dir } }

func WithCredentialEnvironment(provider CredentialEnvironment) Option {
	return func(r *Runner) { r.credentialEnv = provider }
}

// WithCLIResolver enables scenario-owned verbs to resolve their installed CLI
// by absolute path. Production supplies this through the dial-out channel.
func WithCLIResolver(resolver *cliresolve.Resolver) Option {
	return func(r *Runner) { r.cliResolver = resolver }
}

// NewRunner constructs a Runner. bin is the local vrooli CLI (default "vrooli"),
// workDir the directory jobs run in, reporter the event sink.
func NewRunner(bin, workDir string, reporter EventReporter, opts ...Option) *Runner {
	r := &Runner{
		bin:         strings.TrimSpace(bin),
		workDir:     workDir,
		reporter:    reporter,
		command:     osCommandRunner{},
		artifactDir: filepath.Join(os.TempDir(), "vrooli-bridge-artifacts"),
		now:         time.Now,
	}
	if r.bin == "" {
		r.bin = "vrooli"
	}
	for _, opt := range opts {
		opt(r)
	}
	return r
}

// BuildArgv translates a typed job into the argv the runner executes:
//
//	[bin] + <verb tokens split on whitespace> + [scenario] + [args...]
//
// e.g. JobPush{verb:"scenario test", scenario:"web-search"} → ["vrooli",
// "scenario", "test", "web-search"]. Scenario-owned verbs (for example
// `system-monitor metrics devices`) are translated to the scenario CLI
// directly; the scenario name is already the first verb token and must not be
// appended as a root-CLI argument. It is pure and exported so the no-shell-path
// property is directly testable. It returns an error (not an argv) when the
// verb is empty or ANY token carries a shell metacharacter — so a malicious
// typed field can never reach execution.
func BuildArgv(bin string, job *channelv1.JobPush) ([]string, error) {
	if job == nil {
		return nil, fmt.Errorf("nil job")
	}
	verb := strings.TrimSpace(job.GetVerb())
	if verb == "" {
		return nil, fmt.Errorf("job verb is required")
	}

	verbTokens := strings.Fields(verb)
	argv := make([]string, 0, len(verbTokens)+len(job.GetArgs())+2)
	argv = append(argv, strings.TrimSpace(bin))
	argv = append(argv, verbTokens...)
	if sc := strings.TrimSpace(job.GetScenario()); sc != "" && sc != "vrooli" {
		argv = append(argv, sc)
	}
	argv = append(argv, job.GetArgs()...)

	// A local absolute executable can contain Windows directory separators.
	// Normalize only that token for validation, preserving the native argv
	// and checking every job-supplied field verbatim.
	for i, tok := range argv {
		if i == 0 && localAbsolutePath(tok) {
			tok = filepath.ToSlash(tok)
		}
		if err := cliresolve.ValidateArgvToken(tok); err != nil {
			return nil, fmt.Errorf("unsafe token %q: %w", argv[i], err)
		}
	}
	return argv, nil
}

// Execute runs the job and streams its lifecycle back as RunEvents: a STATUS
// "running" (or a rejection STATUS), LOG chunks, and a terminal EXIT. It never
// returns the run's failure as a Go error — a non-zero exit is reported via the
// EXIT event, not the return value; the return error is reserved for a reporter
// transport failure the caller may log.
func (r *Runner) Execute(ctx context.Context, job *channelv1.JobPush) error {
	var seq uint64
	emit := func(ev *sharedv1.RunEvent) error {
		seq++
		ev.RunId = job.GetRunId()
		ev.Sequence = seq
		ev.EmittedAt = timestamppb.New(r.now().UTC())
		reportCtx := ctx
		if ev.GetKind() == sharedv1.RunEventKind_RUN_EVENT_KIND_EXIT {
			// A cancelled execution still needs to publish its terminal evidence.
			// Keep that report independent of the run context, but bounded so a
			// broken control-plane transport cannot strand the agent forever.
			var cancel context.CancelFunc
			reportCtx, cancel = context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cancel()
		}
		return r.reporter.Report(reportCtx, ev)
	}

	argv, outputs, err := r.buildArgvWithOutputs(job)
	if err != nil {
		_ = emit(statusEvent("rejected: " + err.Error()))
		return emit(exitEvent(rejectExitCode))
	}

	if err := emit(statusEvent("running")); err != nil {
		return errors.Join(err, emit(exitEvent(rejectExitCode)))
	}
	if ctx.Err() != nil {
		return emit(exitEvent(rejectExitCode))
	}

	runCtx := ctx
	if job.GetTimeoutSeconds() > 0 {
		var cancel context.CancelFunc
		runCtx, cancel = context.WithTimeout(ctx, time.Duration(job.GetTimeoutSeconds())*time.Second)
		defer cancel()
	}

	env, clearEnv, envErr := r.credentialEnvironment(job)
	if envErr != nil {
		_ = emit(statusEvent("rejected: " + envErr.Error()))
		return emit(exitEvent(rejectExitCode))
	}
	defer clearEnv()

	// stdout and stderr are drained concurrently. Preserve event order and
	// never report a pass with a truncated evidence stream.
	var logMu sync.Mutex
	var logErr error
	onLog := func(chunk string) {
		logMu.Lock()
		defer logMu.Unlock()
		if logErr == nil {
			logErr = emit(logEvent(chunk))
		}
	}
	var exitCode int
	var runErr error
	if len(env) > 0 {
		if runner, ok := r.command.(EnvironmentCommandRunner); ok {
			exitCode, runErr = runner.RunWithEnvironment(runCtx, argv, r.workDir, env, onLog)
		} else {
			_ = emit(statusEvent("rejected: command runner does not support credential environments"))
			return emit(exitEvent(rejectExitCode))
		}
	} else {
		exitCode, runErr = r.command.Run(runCtx, argv, r.workDir, onLog)
	}
	if logErr != nil {
		return errors.Join(logErr, emit(exitEvent(startFailureExitCode)))
	}
	// A stopped command may leave a partial file. Its absence or contents
	// must not replace the actual timeout or cancellation outcome.
	if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		return emit(exitEvent(timeoutExitCode))
	}
	if runCtx.Err() != nil {
		return emit(exitEvent(cancelExitCode))
	}
	if runErr != nil && exitCode == 0 {
		// The process could not start (or was killed without yielding a code).
		_ = emit(statusEvent("error: " + runErr.Error()))
		exitCode = startFailureExitCode
	}
	// Upload declared evidence even when the command exits non-zero. Validation
	// evidence is intentionally diagnostic: a failed launch must still publish
	// its digest, target facts, and failure trace for the release gate.
	for _, output := range outputs {
		data, readErr := platform.ReadRegular(output.path, output.maxBytes)
		if errors.Is(readErr, platform.ErrSizeLimit) {
			_ = emit(statusEvent(fmt.Sprintf("artifact %q exceeds its byte limit", output.name)))
			return emit(exitEvent(rejectExitCode))
		}
		if readErr != nil {
			_ = emit(statusEvent("artifact upload failed: " + readErr.Error()))
			return emit(exitEvent(startFailureExitCode))
		}
		if r.uploader == nil {
			_ = emit(statusEvent("artifact upload failed: no uploader configured"))
			return emit(exitEvent(startFailureExitCode))
		}
		ref, uploadErr := r.uploader.Upload(runCtx, job.GetRunId(), output.name, output.mediaType, data)
		if uploadErr != nil {
			_ = emit(statusEvent("artifact upload failed: " + uploadErr.Error()))
			return emit(exitEvent(startFailureExitCode))
		}
		if err := emit(&sharedv1.RunEvent{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_ARTIFACT_REF, ArtifactRef: ref}); err != nil {
			return errors.Join(err, emit(exitEvent(startFailureExitCode)))
		}
	}
	return emit(exitEvent(exitCode))
}

func (r *Runner) credentialEnvironment(job *channelv1.JobPush) ([]string, func(), error) {
	if len(job.GetCredentialInjections()) == 0 {
		return nil, func() {}, nil
	}
	if r.credentialEnv == nil {
		return nil, func() {}, fmt.Errorf("credential environment provider is unavailable")
	}
	env := make([]string, 0, len(job.GetCredentialInjections()))
	owned := make([][]byte, 0, len(job.GetCredentialInjections()))
	for _, injection := range job.GetCredentialInjections() {
		envName := strings.TrimSpace(injection.GetEnvName())
		if envName == "" || strings.ContainsAny(envName, "=\\x00 \t\r\n") {
			return nil, func() {}, fmt.Errorf("invalid credential environment name")
		}
		value, ok := r.credentialEnv.Take(injection.GetLogicalId(), injection.GetField())
		if !ok {
			for _, previous := range owned {
				credentialZero(previous)
			}
			return nil, func() {}, fmt.Errorf("ephemeral credential %s:%s is unavailable", injection.GetLogicalId(), injection.GetField())
		}
		owned = append(owned, value)
		env = append(env, envName+"="+string(value))
	}
	return env, func() {
		for _, value := range owned {
			credentialZero(value)
		}
	}, nil
}

func credentialZero(value []byte) {
	for i := range value {
		value[i] = 0
	}
}

type preparedOutput struct {
	name      string
	mediaType string
	maxBytes  int64
	path      string
}

func (r *Runner) buildArgvWithOutputs(job *channelv1.JobPush) ([]string, []preparedOutput, error) {
	argv, err := r.buildArgv(job)
	if err != nil {
		return nil, nil, err
	}
	outputs := make([]preparedOutput, 0, len(job.GetOutputs()))
	if len(job.GetOutputs()) > 0 {
		if strings.TrimSpace(job.GetRunId()) == "" || strings.ContainsAny(job.GetRunId(), `/\:`) {
			return nil, nil, fmt.Errorf("artifact output requires a local run id")
		}
		if err := os.MkdirAll(r.artifactDir, 0o700); err != nil {
			return nil, nil, fmt.Errorf("create artifact directory: %w", err)
		}
		for _, spec := range job.GetOutputs() {
			name := strings.TrimSpace(spec.GetName())
			flag := strings.TrimSpace(spec.GetOutputFlag())
			if name == "" || flag == "" || strings.ContainsAny(name, `/\\`) || strings.ContainsAny(flag, " \t\r\n") {
				return nil, nil, fmt.Errorf("invalid typed artifact output")
			}
			path := filepath.Join(r.artifactDir, job.GetRunId()+"-"+name)
			if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
				return nil, nil, errors.New("artifact output must be a new file")
			}
			argv = append(argv, flag, path)
			outputs = append(outputs, preparedOutput{name: name, mediaType: strings.TrimSpace(spec.GetMediaType()), maxBytes: spec.GetMaxBytes(), path: path})
		}
	}
	return argv, outputs, nil
}

func (r *Runner) buildArgv(job *channelv1.JobPush) ([]string, error) {
	if job == nil {
		return BuildArgv(r.bin, job)
	}
	verb := strings.TrimSpace(job.GetVerb())
	// `scenario ...` is a root-CLI command even when the request is scoped to
	// another scenario. Resolving it through that scenario's installed CLI
	// would produce e.g. `system-monitor scenario status`, which the scenario
	// CLI correctly rejects. Scenario-owned verbs remain resolver-backed below.
	if r.cliResolver == nil || strings.TrimSpace(job.GetScenario()) == "" || strings.TrimSpace(job.GetScenario()) == "vrooli" || verb == "scenario" || strings.HasPrefix(verb, "scenario ") {
		return BuildArgv(r.bin, job)
	}
	resolved, err := r.cliResolver.Executable(strings.TrimSpace(job.GetScenario()))
	if err != nil {
		return nil, fmt.Errorf("resolve scenario CLI %q: %w", job.GetScenario(), err)
	}
	copy, ok := proto.Clone(job).(*channelv1.JobPush)
	if !ok {
		return nil, fmt.Errorf("clone job for scenario CLI resolution")
	}
	// The derived Bridge vocabulary qualifies scenario-owned verbs with the
	// scenario name (for example, "system-monitor metrics current"), while
	// the scenario executable receives only its own command namespace. Keep
	// the qualified form at the control-plane boundary, then remove exactly
	// one leading scenario token before direct execution.
	qualified := strings.TrimSpace(copy.GetVerb())
	prefix := strings.TrimSpace(job.GetScenario())
	if qualified == prefix {
		copy.Verb = ""
	} else if strings.HasPrefix(qualified, prefix+" ") {
		copy.Verb = strings.TrimSpace(strings.TrimPrefix(qualified, prefix+" "))
	}
	copy.Scenario = ""
	return BuildArgv(resolved, copy)
}

func statusEvent(status string) *sharedv1.RunEvent {
	return &sharedv1.RunEvent{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_STATUS, Status: status}
}

func logEvent(chunk string) *sharedv1.RunEvent {
	return &sharedv1.RunEvent{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_LOG, LogChunk: chunk}
}

func exitEvent(code int) *sharedv1.RunEvent {
	return &sharedv1.RunEvent{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_EXIT, ExitCode: int32(code)} // #nosec G115 -- runner exit codes are bounded OS process statuses.
}
