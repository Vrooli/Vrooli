//go:build !windows

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vrooli/cli-core/cliutil"
	"web-console/internal/backend"
	"web-console/internal/config"
	"web-console/internal/pty"
	"web-console/session"

	creackpty "github.com/creack/pty/v2"
	"github.com/google/uuid"
	platform "github.com/vrooli/platform-go"
)

// errPTYClosed is returned when I/O is attempted on a closed tmuxPTY.
var errPTYClosed = session.ErrPTYClosed

var systemdRunProbe = struct {
	sync.Once
	available bool
}{}

func systemdRunUsable() bool {
	systemdRunProbe.Do(func() {
		if runtime.GOOS == "linux" {
			_, err := exec.LookPath("systemd-run")
			systemdRunProbe.available = err == nil
		}
		log.Printf("tmux capability: systemd-run=%t (goos=%s)", systemdRunProbe.available, runtime.GOOS)
	})
	return systemdRunProbe.available
}

// tmuxSessionPrefix distinguishes web console sessions from user tmux sessions.
const tmuxSessionPrefix = "wc-"

// defaultTmuxSocket is the dedicated tmux socket name for web-console sessions.
// Using a separate socket ensures the tmux server is distinct from the user's
// default tmux server, giving us full lifecycle control.
const defaultTmuxSocket = "wc"

// tmuxScopePrefix identifies the systemd scopes that isolate the tmux server
// from the parent service's cgroup. Without this, the tmux server inherits
// the API's cgroup (e.g., vrooli-autoheal.service), and gets killed when that
// service restarts.
const tmuxScopePrefix = "wc-tmux-server"

// tmuxPTY implements the PTY interface using a tmux session as the backing process.
// The shell runs inside a detached tmux session; I/O is streamed via
// `tmux attach-session` wrapped in a local PTY.
type tmuxPTY struct {
	attachedSize creackpty.Winsize
	sessionName  string   // tmux session name: "wc-{id}"
	ptmx         *os.File // PTY master connected to tmux attach process
	cmd          *exec.Cmd
	control      *tmuxControl
	mu           sync.Mutex
	closed       bool
}

// AttachmentSize describes the initial grid, before browser resize leases.
func (p *tmuxPTY) AttachmentSize() (uint16, uint16) {
	return p.attachedSize.Cols, p.attachedSize.Rows
}

func (p *tmuxPTY) TerminalEchoState() (session.EchoState, error) {
	// The attach PTY has its own termios. Query the pane's slave tty instead;
	// that is the terminal whose ECHO bit the shell/application changes for a
	// password prompt. The tty path is supplied by tmux and is validated before
	// it reaches stty so this remains a data query, never a shell command.
	ctx, cancel := context.WithTimeout(context.Background(), tmuxCommandTimeout)
	defer cancel()
	paneOut, err := p.tmuxOutput(ctx, "display-message", "-t", p.sessionName, "-p", "#{pane_tty}")
	if err != nil {
		return session.EchoState{}, fmt.Errorf("tmux pane tty: %w", err)
	}
	tty := strings.TrimSpace(string(paneOut))
	if !strings.HasPrefix(tty, "/dev/") || strings.ContainsAny(tty, " \t\r\n") {
		return session.EchoState{}, fmt.Errorf("tmux returned invalid pane tty %q", tty)
	}
	// The control channel supplies the pane tty path. Read its termios
	// directly so echo sampling remains a channel request plus ioctl: no
	// per-sample stty process is spawned.
	return readPTYEchoPath(tty)
}

func (p *tmuxPTY) Read(buf []byte) (int, error) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return 0, io.EOF
	}
	p.mu.Unlock()
	return p.ptmx.Read(buf)
}

// WriteInput delivers bytes to the tmux pane using the kind-appropriate
// mode-safe path. Writing to the attach PTY master directly (as the old
// code did) is NOT safe for text input: tmux interprets those bytes as
// CLIENT input, meaning any payload sent while the client is in
// copy-mode / command-prompt / menu / prefix-pending is consumed as a
// tmux command and never reaches the pane's running program. This was
// the root cause of the long-standing "message is lost, Ctrl+C
// unblocks it" bug.
//
//   - pty.KindControl: raw bytes to the attach PTY master. These are
//     best-effort client controls, with no mode
//     cancellation or replay semantics.
//   - pty.KindKeystroke: `tmux send-keys -t <session> -l -- <data>`.
//     The `-l` (literal) flag tells tmux to deliver the bytes to the
//     active pane's stdin verbatim, bypassing key-name lookup AND
//     client-mode interpretation. This path handles arbitrary byte
//     sequences including control characters.
//   - pty.KindPaste: `tmux load-buffer -b <buf> -` (piped stdin) then
//     `tmux paste-buffer -d -p -b <buf> -t <session>`. The `-d` flag
//     deletes the buffer after paste so our per-session buffers don't
//     accumulate; `-p` lets tmux add bracketed-paste markers when the
//     pane's application asked for them. The buffer name is scoped
//     per-session with a per-call counter to guarantee no cross-call
//     collision.
//
// Size, not kind, chooses the transport: keystroke payloads above
// maxKeystrokeArgvBytes cannot fit in a tmux command and fall back to
// the same buffer mechanism, minus the bracketing. Keep those two
// decisions separate — conflating them is what made a single wrong
// constant silently drop every paste between 16 KiB and 64 KiB.
//
// Both input branches surface tmux's stderr in the returned error
// so the caller can forward it as stdin_ack.reason.
func (p *tmuxPTY) WriteInput(data []byte, kind pty.InputKind) error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return errPTYClosed
	}
	sessionName := p.sessionName
	ptmx := p.ptmx
	p.mu.Unlock()

	if len(data) == 0 {
		return nil
	}

	if kind == pty.KindControl {
		if _, err := ptmx.Write(data); err != nil {
			return fmt.Errorf("tmux control passthrough write: %w", err)
		}
		return nil
	}

	switch kind {
	case pty.KindPaste:
		return p.deliverBulkText(sessionName, data)
	default:
		return p.deliverTyping(sessionName, data)
	}
}

// exitModeIfAny ensures the pane is NOT in copy-mode / command-prompt /
// menu / any tmux mode before subsequent input is delivered. `send-keys
// -l` and `paste-buffer` both respect the current client mode: if the
// pane is in copy-mode, the bytes are interpreted as mode commands
// rather than delivered to the pane's running program. This was the
// root cause of the "Ctrl+C unblocks lost input" bug.
//
// We query `#{pane_in_mode}` first because `send-keys -X cancel`
// returns a non-zero exit status and prints "not in a mode" when the
// pane isn't in a mode, which would otherwise be surfaced as a
// spurious stdin_ack.ok=false. Skipping the cancel when not needed is
// also the hot path (no mode is the steady state).
func (p *tmuxPTY) exitModeIfAny(sessionName string) error {
	ctx, cancel := context.WithTimeout(context.Background(), tmuxCommandTimeout)
	defer cancel()
	out, err := p.tmuxOutput(ctx, "display-message", "-t", sessionName, "-p", "#{pane_in_mode}")
	if err != nil {
		// If display-message fails the session likely died; surface
		// it as a typed write failure via the caller.
		return fmt.Errorf("tmux display-message: %w", err)
	}
	if strings.TrimSpace(string(out)) != "1" {
		return nil
	}
	cancelOut, cancelErr := p.tmuxOutput(ctx, "send-keys", "-t", sessionName, "-X", "cancel")
	if cancelErr != nil {
		// Treat as fatal: if we can't exit the mode, subsequent input
		// will be eaten by the mode. Better to surface the failure.
		return fmt.Errorf("tmux send-keys -X cancel: %w (%s)", cancelErr, strings.TrimSpace(cancelOut))
	}
	return nil
}

// maxKeystrokeArgvBytes is the largest payload we hand to `send-keys`
// as a command argument.
//
// The binding constraint is NOT exec(2)'s argv limit — `tmux send-keys`
// does not exec anything. The tmux client packs the whole command
// (name, flags, and every argument) into a single imsg, which is capped
// at MAX_IMSGSIZE = 16 KiB. Past that tmux rejects the command outright
// with "command too long"; no quoting or splitting of the argument
// works around it. Measured ceiling against tmux 3.4 with a realistic
// `wc-<uuid>` target is 16,304 bytes.
//
// 8 KiB is deliberately conservative: it leaves headroom for the
// command name, flags, and session names longer than a UUID (tests use
// descriptive ones) without recomputing a budget on the typing hot
// path. Anything larger takes the buffer path, which streams via stdin
// and is not subject to the command ceiling at all.
//
// TestTmuxSendKeysCeiling_IsAboveOurThreshold measures what the
// installed tmux actually accepts and fails if this constant is not
// safely below it — so a tmux change that tightens the limit surfaces
// as a red test rather than as silently dropped user input.
const maxKeystrokeArgvBytes = 8 * 1024

const tmuxCommandTimeout = 5 * time.Second

func tmuxCmdWithTimeout(args ...string) (*exec.Cmd, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(context.Background(), tmuxCommandTimeout)
	return tmuxCmdContext(ctx, args...), cancel
}

// deliverTyping sends data via `tmux send-keys -t <target> -l --`.
// Payloads too large for a single tmux command fall through to the
// buffer path. Before delivery, any tmux mode on the pane is cancelled
// so the bytes reach the running program rather than being interpreted
// as mode commands.
func (p *tmuxPTY) deliverTyping(sessionName string, data []byte) error {
	// Oversized keystroke payloads (a large paste arriving through
	// xterm's onData, or voice transcription producing very long
	// text) go through the buffer path.
	//
	// This is a *transport* fallback and nothing more: the bytes still
	// carry keystroke semantics, so they must not be bracketed. Any
	// bracketed-paste markers the client wanted are already embedded
	// in data — see deliverBuffer's contract.
	if len(data) > maxKeystrokeArgvBytes {
		return p.deliverBuffer(sessionName, data, false)
	}
	if err := p.exitModeIfAny(sessionName); err != nil {
		return err
	}
	return p.deliverControlText(sessionName, data)
}

// deliverControlText keeps control-mode commands line-oriented without
// changing the byte stream delivered to the pane. tmux's Enter key is the
// protocol-safe representation of a newline; all other chunks remain literal
// send-keys payloads.
func (p *tmuxPTY) deliverControlText(sessionName string, data []byte) error {
	chunks := bytes.Split(data, []byte{'\n'})
	for index, chunk := range chunks {
		if len(chunk) > 0 {
			ctx, cancel := context.WithTimeout(context.Background(), tmuxCommandTimeout)
			out, err := p.tmuxOutput(ctx, "send-keys", "-t", sessionName, "-l", "--", string(chunk))
			cancel()
			if err != nil {
				return fmt.Errorf("tmux send-keys failed: %w (%s)", err, strings.TrimSpace(out))
			}
		}
		if index < len(chunks)-1 {
			ctx, cancel := context.WithTimeout(context.Background(), tmuxCommandTimeout)
			out, err := p.tmuxOutput(ctx, "send-keys", "-t", sessionName, "Enter")
			cancel()
			if err != nil {
				return fmt.Errorf("tmux send-keys Enter failed: %w (%s)", err, strings.TrimSpace(out))
			}
		}
	}
	return nil
}

// tmuxPasteBufferSeq increments per call to produce unique buffer
// names, avoiding collisions when paste calls overlap for the same
// session (rare, but possible under test harness or retry paths).
var tmuxPasteBufferSeq uint64

// deliverBulkText delivers bulk text that arrived as raw text — the
// context-menu paste path reads navigator.clipboard directly, so the
// payload carries no bracketed-paste markers of its own. tmux supplies
// them, and only when the pane's application has actually requested
// bracketed paste.
func (p *tmuxPTY) deliverBulkText(sessionName string, data []byte) error {
	return p.deliverBuffer(sessionName, data, true)
}

// deliverBuffer pipes data into a dedicated tmux buffer and then pastes
// it into the session's pane. Before delivery, any tmux mode on the
// pane is cancelled so the payload reaches the running program. The
// `-d` flag on paste-buffer deletes the buffer after delivery so our
// per-call buffers don't accumulate.
//
// bracketed selects `paste-buffer -p`, which wraps the payload in
// \e[200~ / \e[201~ if — and only if — the pane's application has
// enabled bracketed paste (DECSET 2004). Callers must set it from the
// *semantics* of the input, never from which transport was chosen:
//
//   - true  for pty.KindPaste: raw clipboard text with no markers.
//     Without this, every newline in a multi-line paste lands on a TUI
//     as a separate Enter press, so an agent submits the first line and
//     treats the rest as follow-up prompts.
//   - false for oversized pty.KindKeystroke payloads. xterm.js already
//     bracketed those itself before they reached the wire (its
//     bracketTextForPaste runs on the browser side), so adding -p here
//     would double-wrap them and leak a literal \e[200~ into the
//     application's input.
func (p *tmuxPTY) deliverBuffer(sessionName string, data []byte, bracketed bool) error {
	if err := p.exitModeIfAny(sessionName); err != nil {
		return err
	}

	seq := atomic.AddUint64(&tmuxPasteBufferSeq, 1)
	buf := fmt.Sprintf("wc-paste-%s-%d", sessionName, seq)

	loadCmd, cancelLoad := tmuxCmdWithTimeout("load-buffer", "-b", buf, "-")
	defer cancelLoad()
	loadCmd.Stdin = bytes.NewReader(data)
	if out, err := loadCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("tmux load-buffer failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}

	pasteArgs := []string{"paste-buffer", "-d"}
	if bracketed {
		pasteArgs = append(pasteArgs, "-p")
	}
	pasteArgs = append(pasteArgs, "-b", buf, "-t", sessionName)
	pasteCmd, cancelPaste := tmuxCmdWithTimeout(pasteArgs...)
	defer cancelPaste()
	if out, err := pasteCmd.CombinedOutput(); err != nil {
		// Best-effort cleanup of the orphaned buffer; ignore errors.
		cleanupCmd, cancelCleanup := tmuxCmdWithTimeout("delete-buffer", "-b", buf)
		_ = cleanupCmd.Run()
		cancelCleanup()
		return fmt.Errorf("tmux paste-buffer failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// tmuxProbeReadyPollInterval is how often ProbeReady re-queries tmux for
// attached clients. Kept short because the typical handshake completes in
// 50–500 ms — we want to return quickly once tmux is ready.
var tmuxProbeReadyPollInterval = 25 * time.Millisecond

// ProbeReady waits until `tmux list-clients -t <session>` reports at least
// one attached client (our attach-session process), which guarantees that
// subsequent writes to the PTY master will be relayed into the tmux pane
// rather than silently buffered in the unattached attach process.
//
// Returns context.DeadlineExceeded if the handshake does not complete
// within the caller's deadline; returns errPTYClosed if Close races with
// the probe.
func (p *tmuxPTY) ProbeReady(ctx context.Context) error {
	for {
		p.mu.Lock()
		closed := p.closed
		sessionName := p.sessionName
		p.mu.Unlock()
		if closed {
			return errPTYClosed
		}

		out, err := p.tmuxOutput(ctx, "list-clients", "-t", sessionName, "-F", "#{client_tty}")
		if err == nil && len(strings.TrimSpace(out)) > 0 {
			return nil
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(tmuxProbeReadyPollInterval):
		}
	}
}

func (p *tmuxPTY) CurrentDir(_ context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), tmuxCommandTimeout)
	defer cancel()
	out, err := p.tmuxOutput(ctx, "display-message", "-t", p.sessionName, "-p", "#{pane_current_path}")
	if err != nil {
		return "", fmt.Errorf("tmux display-message cwd: %w", err)
	}
	cwd := strings.TrimSpace(out)
	if cwd == "" {
		return "", fmt.Errorf("tmux current path is empty")
	}
	return filepath.Clean(cwd), nil
}

func (p *tmuxPTY) SetSize(cols, rows uint16) error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return errPTYClosed
	}
	p.mu.Unlock()
	// Resize the tmux window directly (not the local PTY)
	ctx, cancel := context.WithTimeout(context.Background(), tmuxCommandTimeout)
	defer cancel()
	if _, err := p.tmuxOutput(ctx, "resize-window", "-t", p.sessionName,
		"-x", strconv.Itoa(int(cols)),
		"-y", strconv.Itoa(int(rows))); err != nil {
		return fmt.Errorf("tmux resize: %w", err)
	}
	// Also resize the local PTY so the attach process knows the new size
	return creackpty.Setsize(p.ptmx, &creackpty.Winsize{Rows: rows, Cols: cols})
}

func (p *tmuxPTY) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	control := p.control
	ptmx := p.ptmx
	p.mu.Unlock()
	if control != nil {
		_ = control.Close()
	}
	return ptmx.Close()
}

func (p *tmuxPTY) Kill() error {
	p.mu.Lock()
	closed := p.closed
	p.mu.Unlock()

	// Kill the tmux session, which kills the shell inside it
	if err := tmuxCmd("kill-session", "-t", p.sessionName).Run(); err != nil {
		log.Printf("tmux: kill-session %s failed: %v", p.sessionName, err)
	}
	// Also kill the attach process (only if ptmx wasn't already closed)
	if !closed && p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
	}
	return nil
}

func (p *tmuxPTY) ExitCode() int {
	// Check pane_dead first — pane_dead_status is only meaningful when the pane
	// has exited. Without this guard, a running pane returns "0" for
	// pane_dead_status which is indistinguishable from "exited with code 0".
	ctx, cancel := context.WithTimeout(context.Background(), tmuxCommandTimeout)
	defer cancel()
	out, err := p.tmuxOutput(ctx, "display-message", "-t", p.sessionName, "-p", "#{pane_dead}:#{pane_dead_status}")
	if err == nil {
		parts := strings.SplitN(strings.TrimSpace(out), ":", 2)
		if len(parts) == 2 && parts[0] == "1" {
			if code, parseErr := strconv.Atoi(parts[1]); parseErr == nil {
				return code
			}
		}
	}
	// Fall back to the attach process. ProcessState is set after Wait() returns,
	// so check it first to avoid calling Wait() twice (which panics).
	return exitCodeOnce(p.cmd)
}

// buildTmuxNewSessionArgs constructs the argv suffix (everything after
// `tmux -L <socket>`) for creating a detached tmux session. spec.Env keys
// are passed as `-e KEY=VAL` so they scope to this specific tmux session;
// shells spawned later inside the session inherit them. This is the only
// reliable way to get per-session env on a long-lived tmux server — the
// server's own environment is frozen at first-session creation time.
func buildTmuxNewSessionArgs(sessionName, workingDir string, spec pty.LaunchSpec) []string {
	return buildTmuxNewSessionArgsWithEnvironment(sessionName, workingDir, spec, nil)
}

func buildTmuxNewSessionArgsWithEnvironment(sessionName, workingDir string, spec pty.LaunchSpec, environment []string) []string {
	args := []string{
		"new-session", "-d",
		"-s", sessionName,
		"-c", workingDir,
		"-x", strconv.Itoa(int(spec.Cols)),
		"-y", strconv.Itoa(int(spec.Rows)),
	}
	sessionEnv := make(map[string]string, len(spec.Env)+3)
	for k, v := range spec.Env {
		sessionEnv[k] = v
	}
	for _, key := range []string{"PATH", cliutil.LaunchSourceRootEnv, cliutil.LaunchRepoRootEnv} {
		if value := sessionEnvironmentValue(environment, key); value != "" {
			sessionEnv[key] = value
		}
	}
	keys := make([]string, 0, len(sessionEnv))
	for k := range sessionEnv {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		args = append(args, "-e", k+"="+sessionEnv[k])
	}
	args = append(args, spec.Shell)
	// Only the initial shell needs restart context. Drop the tmux copy in
	// the same command queue before attaching or opening another window.
	if _, exists := spec.Env["WC_RESTART_SUMMARY"]; exists {
		args = append(args, ";", "set-environment", "-u", "-t", "="+sessionName, "WC_RESTART_SUMMARY")
	}
	return args
}

func init() {
	backend.TmuxSocketPath = resolveTmuxSocket
}

// resolveTmuxSocket returns the tmux socket name used for web-console
// persistent sessions. Tests override this to isolate themselves from the live
// app's persistent-session server; production keeps the stable default.
func resolveTmuxSocket() string {
	if socket := strings.TrimSpace(os.Getenv("WC_TMUX_SOCKET")); socket != "" {
		absolute := socket
		if !filepath.IsAbs(absolute) {
			// tmux sockets are subject to a short UNIX-domain path limit. Test
			// and operator-provided socket labels therefore live under /tmp
			// rather than gaining the scenario working directory prefix.
			absolute = filepath.Join(os.TempDir(), absolute+".sock")
		}
		var err error
		absolute, err = filepath.Abs(absolute)
		if err == nil {
			_ = os.MkdirAll(filepath.Dir(absolute), 0o755)
			return absolute
		}
	}
	path := filepath.Join(resolveSessionStateRoot(), "tmux", defaultTmuxSocket+".sock")
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	return path
}

// tmuxContainedSpec is the console's tmux server born under the agent slice:
// the same ceiling every coding-agent session carries, applied through the
// platform-go seam the launcher uses, so a console shell cannot take the host
// either. The scope carries the slice's task ceiling and share; memory is
// bounded by the slice.
func tmuxContainedSpec(socketName string, sessionArgs, env []string, output *bytes.Buffer) platform.ContainedSpec {
	return platform.ContainedSpec{
		Path:   "tmux",
		Args:   append([]string{"-S", socketName}, sessionArgs...),
		Env:    env,
		Stdout: output,
		Stderr: output,
		Scope:  resolveTmuxScopeName(),
		Containment: platform.Containment{
			Slice:     agentSlice,
			CPUWeight: agentSliceCPUWeight,
			TasksMax:  agentSliceTasksMax,
		},
	}
}

// The agent slice the agent_session_containment safeguard converges and the
// per-scope ceilings the launcher applies (its D3 defaults).
const (
	agentSlice          = "vrooli-agents.slice"
	agentSliceCPUWeight = 50
	agentSliceTasksMax  = 4096
)

func resolveTmuxScopeName() string {
	if scope := strings.TrimSpace(os.Getenv("WC_TMUX_SCOPE_NAME")); scope != "" {
		return scope
	}
	// systemd retains failed transient units. Reusing their names forces
	// the fallback path to start tmux in the API cgroup, where the next
	// restart kills every pane. The socket remains stable across launches.
	return tmuxScopePrefix + "-" + uuid.NewString()
}

// tmuxCmd builds a tmux command that uses the dedicated web-console socket.
// All tmux operations MUST go through this helper to ensure they target the
// correct server (isolated from the parent service's cgroup and test sockets).
func tmuxCmd(args ...string) *exec.Cmd {
	fullArgs := append([]string{"-S", resolveTmuxSocket()}, args...)
	return exec.Command("tmux", fullArgs...)
}

// tmuxCmdContext is like tmuxCmd but accepts a context for timeout/cancellation.
func tmuxCmdContext(ctx context.Context, args ...string) *exec.Cmd {
	fullArgs := append([]string{"-S", resolveTmuxSocket()}, args...)
	return exec.CommandContext(ctx, "tmux", fullArgs...)
}

// tmuxOutput uses the persistent control client for session operations. The
// nil-control path is intentionally retained for older servers and for
// construction-time operations that happen before an attach client exists.
func (p *tmuxPTY) tmuxOutput(ctx context.Context, args ...string) (string, error) {
	p.mu.Lock()
	control := p.control
	p.mu.Unlock()
	if control != nil {
		return control.Exec(ctx, args...)
	}
	out, err := tmuxCmdContext(ctx, args...).Output()
	return string(out), err
}

// tmuxPTYFactory creates a tmux-backed PTY for persistent sessions.
func tmuxPTYFactory(spec pty.LaunchSpec) (pty.PTY, error) {
	sessionName := tmuxSessionPrefix + spec.SessionID
	baseEnvironment := buildBaseSessionEnv(spec)
	environment, workingDir, err := prepareSessionEnvironment(baseEnvironment, resolveLaunchDir(spec))
	if err != nil {
		return nil, fmt.Errorf("resolve tmux launch context: %w", err)
	}

	// 1. Create detached tmux session with the target shell.
	// We use systemd-run --scope to launch the tmux new-session command in
	// its own systemd scope. On the FIRST invocation (when no tmux server
	// exists), this causes the forked tmux server to live in the scope
	// instead of inheriting the parent's cgroup (e.g., vrooli-autoheal.service).
	// This is critical: without it, a service restart kills the tmux server.
	//
	// Subsequent calls reuse the running server. Avoid creating a transient
	// systemd scope for every recovered pane.
	//
	// Setpgid isolates the child from the API's process group so that
	// lifecycle SIGTERM (kill -TERM -$pgid) doesn't kill tmux processes.
	//
	// Session-scoped env vars are injected via `tmux new-session -e KEY=VAL`
	// so panes opened inside THIS session (even when the tmux server was
	// created by a previous session and thus has frozen server env) see the
	// correct WC_WEB_CONSOLE_SESSION_ID / WC_SESSION_STATE_ROOT. The native
	// agent launcher derives the per-agent home from those values only when an
	// agent starts. Without the per-session identity, later panes on the same
	// tmux server would inherit the first session's attribution and break
	// conversation tracking.
	sessionArgs := buildTmuxNewSessionArgsWithEnvironment(sessionName, workingDir, spec, environment)
	// The first client also starts the server. Its process environment
	// becomes the default for every future session on this socket. Supply
	// pane-specific settings only through new-session, never to the server.
	serverEnv := buildBaseSessionEnv(pty.LaunchSpec{})
	socketName := resolveTmuxSocket()
	if systemdRunUsable() {
		// -N forbids starting a server outside the scope if the socket is
		// stale or the last session exits between the check and the call.
		if info, err := os.Stat(socketName); err == nil && info.Mode()&os.ModeSocket != 0 {
			client := tmuxCmd(append([]string{"-N"}, sessionArgs...)...)
			client.Env = serverEnv
			if client.Run() == nil {
				goto configureTmuxSession
			}
		}
		var output bytes.Buffer
		contained, err := platform.ContainedCommand(tmuxContainedSpec(socketName, sessionArgs, serverEnv, &output))
		if err == nil {
			_ = platform.ConfigureCommand(contained.Cmd, platform.ProcessOptions{Detached: true})
			if err = contained.Start(); err == nil {
				err = contained.Cmd.Wait()
			}
			contained.Release()
		}
		if err == nil {
			goto configureTmuxSession
		} else if strings.TrimSpace(output.String()) != "" {
			log.Printf("tmux systemd-run create failed: %s", strings.TrimSpace(output.String()))
		} else {
			log.Printf("tmux contained create failed: %v", err)
		}
	}
	{
		fallbackCmd := tmuxCmd(sessionArgs...)
		_ = platform.ConfigureCommand(fallbackCmd, platform.ProcessOptions{Detached: true})
		fallbackCmd.Env = serverEnv
		if output, err := fallbackCmd.CombinedOutput(); err != nil {
			return nil, fmt.Errorf("tmux new-session: %w (%s)", err, strings.TrimSpace(string(output)))
		}
	}

configureTmuxSession:
	// 2. Configure session options
	applyTmuxOptions(sessionName, spec.TmuxMouseMode)

	// 3. Attach to tmux session via a PTY for I/O streaming
	p, err := tmuxAttach(sessionName)
	if err != nil {
		_ = tmuxCmd("kill-session", "-t", sessionName).Run()
		return nil, err
	}
	return p, nil
}

// applyTmuxOptions configures session options (mouse mode, scrollback, titles).
// Errors are logged but not fatal — a session with missing options is still
// usable, and callers need to know something went wrong for debugging.
func applyTmuxOptions(sessionName string, mouseMode bool) {
	opts := [][2]string{
		{"remain-on-exit", "on"},
		{"mouse", tmuxMouseModeValue(mouseMode)},
		{"history-limit", strconv.Itoa(config.DefaultTerminalScrollbackLines)},
		{"set-titles", "on"},
		{"set-titles-string", "#{pane_title}"},
	}
	for _, opt := range opts {
		if err := tmuxCmd("set-option", "-t", sessionName, opt[0], opt[1]).Run(); err != nil {
			log.Printf("tmux: set-option %s=%s on %s failed: %v", opt[0], opt[1], sessionName, err)
		}
	}
}

// refreshTmuxOptions reapplies options that are safe to normalize during
// recovery. Mouse mode is deliberately omitted so existing persistent
// sessions retain the choice made when they were created.
func refreshTmuxOptions(sessionName string) {
	ctx, cancel := context.WithTimeout(context.Background(), tmuxCommandTimeout)
	defer cancel()
	target := sessionName
	if err := tmuxCmdContext(ctx,
		"set-option", "-t", target, "remain-on-exit", "on", ";",
		"set-option", "-t", target, "history-limit", strconv.Itoa(config.DefaultTerminalScrollbackLines), ";",
		"set-option", "-t", target, "set-titles", "on", ";",
		"set-option", "-t", target, "set-titles-string", "#{pane_title}",
	).Run(); err != nil {
		log.Printf("tmux: refresh options on %s failed: %v", sessionName, err)
	}
}

// SetMouseMode changes capture for one running persistent pane.
func (p *tmuxPTY) SetMouseMode(enabled bool) error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return errPTYClosed
	}
	sessionName := p.sessionName
	p.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), tmuxCommandTimeout)
	defer cancel()
	if _, err := p.tmuxOutput(ctx, "set-option", "-t", sessionName, "mouse", tmuxMouseModeValue(enabled)); err != nil {
		return fmt.Errorf("tmux set mouse mode: %w", err)
	}
	return nil
}

// paneScrollState reports, in one round-trip, whether the pane is on the
// alternate screen and how many lines of tmux history sit above its viewport.
//
// These are the two facts that decide how a back-scroll is served:
//
//   - alternate screen (alternate_on == 1): a full-screen program owns the
//     whole viewport and keeps no tmux scrollback; the only tmux history is a
//     handful of pre-launch shell lines, which is noise, not the transcript the
//     user wants. tmux often reports a non-zero history_size here (that
//     remnant), so a size check alone is not enough — alternate_on is the real
//     signal. These panes are scrolled by forwarding wheel input to the program.
//   - history_size: for a normal-screen pane this is the real scrollback; zero
//     means a fresh pane with nothing to reveal.
//   - pane_in_mode: whether the pane is currently in copy-mode (or any tmux
//     mode). A pane can be stranded there — e.g. a prior wheel event that tmux
//     mouse mode hijacked — and send-keys would then be routed into copy-mode
//     navigation instead of the program, so the forward path must cancel it.
//
// All three are queried together in one round-trip.
func (p *tmuxPTY) paneScrollState(ctx context.Context, sessionName string) (altOn bool, histSize int, inMode bool, err error) {
	out, err := p.tmuxOutput(ctx, "display-message", "-t", sessionName, "-p", "#{alternate_on} #{history_size} #{pane_in_mode}")
	if err != nil {
		return false, 0, false, fmt.Errorf("tmux display-message alternate_on/history_size/pane_in_mode: %w", err)
	}
	fields := strings.Fields(strings.TrimSpace(out))
	if len(fields) != 3 {
		return false, 0, false, fmt.Errorf("tmux alternate_on/history_size/pane_in_mode %q: unexpected format", strings.TrimSpace(out))
	}
	histSize, convErr := strconv.Atoi(fields[1])
	if convErr != nil {
		return false, 0, false, fmt.Errorf("tmux history_size %q: %w", fields[1], convErr)
	}
	return fields[0] == "1", histSize, fields[2] == "1", nil
}

// forwardScrollToApp returns a full-screen pane to live (if a prior gesture
// stranded it in copy-mode) and forwards the wheel gesture to the program so it
// scrolls its own transcript.
func (p *tmuxPTY) forwardScrollToApp(ctx context.Context, sessionName string, lines int, inMode bool) error {
	if inMode {
		// send-keys into a pane in copy-mode drives copy-mode navigation, not
		// the program. Cancel first so the wheel reaches the program.
		if _, err := p.tmuxOutput(ctx, "send-keys", "-t", sessionName, "-X", "cancel"); err != nil {
			return fmt.Errorf("tmux cancel copy-mode: %w", err)
		}
	}
	return p.forwardWheelToApp(ctx, sessionName, lines)
}

// appWheelLinesPerNotch approximates how many transcript lines one forwarded
// wheel notch moves in the full-screen agents we host (measured against Codex,
// which advances ~3 lines per notch). It only affects scroll feel, not
// correctness.
const appWheelLinesPerNotch = 3

// forwardWheelToApp sends mouse-wheel input straight to the program running in
// the pane, so a full-screen agent that keeps no tmux scrollback scrolls its
// own transcript. Negative lines scroll back (wheel up), positive scroll
// forward (wheel down), matching the Scroll sign convention.
//
// send-keys -H injects the raw bytes as program input, bypassing tmux's own
// mouse handling, so this works whether or not tmux mouse mode is on and whether
// or not the program advertised mouse tracking: Codex ignores mouse reporting
// yet still scrolls on these sequences, and Claude/OpenCode capture the mouse
// and scroll too.
func (p *tmuxPTY) forwardWheelToApp(ctx context.Context, sessionName string, lines int) error {
	if lines == 0 {
		return nil
	}
	magnitude := lines
	if magnitude < 0 {
		magnitude = -magnitude
	}
	notches := (magnitude + appWheelLinesPerNotch - 1) / appWheelLinesPerNotch
	// SGR 1006 wheel event at a fixed in-pane coordinate (col/row = 10): the
	// button code is 64 for wheel-up (scroll back) and 65 for wheel-down.
	button := "64"
	if lines > 0 {
		button = "65"
	}
	args := append([]string{"send-keys", "-t", sessionName, "-H"}, hexArgs("\x1b[<"+button+";10;10M")...)
	for i := 0; i < notches; i++ {
		if _, err := p.tmuxOutput(ctx, args...); err != nil {
			return fmt.Errorf("tmux send-keys wheel: %w", err)
		}
	}
	return nil
}

// hexArgs renders each byte of s as a two-digit hex string, the form tmux
// `send-keys -H` expects (one hex byte per argument).
func hexArgs(s string) []string {
	out := make([]string, len(s))
	for i := 0; i < len(s); i++ {
		out[i] = fmt.Sprintf("%02x", s[i])
	}
	return out
}

// Scroll moves the pane's copy-mode view through its own history.
//
// Negative lines scroll back toward older output, positive scroll forward
// toward live output, matching the browser's wheel and touch sign convention.
//
// This is the only real scrollback a persistent pane has. A tmux client puts
// the browser terminal into the alternate screen buffer the moment it
// attaches, so the browser's own scrollback can never hold pane history; the
// pane's `history-limit` buffer holds all of it.
func (p *tmuxPTY) Scroll(lines int) error {
	if lines == 0 {
		return nil
	}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return errPTYClosed
	}
	sessionName := p.sessionName
	p.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), tmuxCommandTimeout)
	defer cancel()

	if lines < 0 {
		altOn, histSize, inMode, err := p.paneScrollState(ctx, sessionName)
		if err != nil {
			return err
		}
		if altOn {
			// Full-screen program: tmux holds no transcript, but the program
			// scrolls its own on wheel input. Forward the gesture to it rather
			// than entering copy-mode (which would reveal only pre-launch noise
			// and strand the pane in a mode the user never asked for). Report
			// the forward so the client can point once at the full transcript in
			// Messages.
			if err := p.forwardScrollToApp(ctx, sessionName, lines, inMode); err != nil {
				return err
			}
			return errScrollForwardedToApp
		}
		if histSize == 0 {
			// A fresh normal-screen pane with nothing above the viewport.
			// Entering copy-mode would reveal nothing and only strand the pane
			// in a mode the user never asked for.
			return errScrollNoHistory
		}
		// Entering copy-mode when the pane is already in it is a no-op that
		// preserves the current scroll position, so this needs no probe.
		if _, err := p.tmuxOutput(ctx, "copy-mode", "-t", sessionName); err != nil {
			return fmt.Errorf("tmux copy-mode: %w", err)
		}
		if _, err := p.tmuxOutput(ctx, "send-keys", "-t", sessionName, "-X",
			"-N", strconv.Itoa(-lines), "scroll-up"); err != nil {
			return fmt.Errorf("tmux scroll-up: %w", err)
		}
		return nil
	}

	// Forward scrolling. A full-screen program scrolls its own transcript back
	// toward live on forwarded wheel-down input, mirroring the back-scroll path.
	altOn, _, inMode, err := p.paneScrollState(ctx, sessionName)
	if err != nil {
		return err
	}
	if altOn {
		return p.forwardScrollToApp(ctx, sessionName, lines, inMode)
	}

	// On a normal-screen pane, forward scrolling only means something while
	// scrolled back. Entering copy-mode to scroll down would strand the pane in
	// a mode it was never in, and would swallow the next keystroke to cancel it.
	if !inMode {
		return nil
	}
	if _, err := p.tmuxOutput(ctx, "send-keys", "-t", sessionName, "-X",
		"-N", strconv.Itoa(lines), "scroll-down"); err != nil {
		return fmt.Errorf("tmux scroll-down: %w", err)
	}
	// tmux clamps scroll-down at the live edge and stays in copy-mode. Leaving
	// the pane there would make the next keystroke spend itself cancelling the
	// mode, so returning to the bottom returns the pane to live.
	out, err := p.tmuxOutput(ctx, "display-message", "-t", sessionName, "-p", "#{scroll_position}")
	if err != nil {
		return fmt.Errorf("tmux display-message scroll_position: %w", err)
	}
	if strings.TrimSpace(out) == "0" {
		if _, err := p.tmuxOutput(ctx, "send-keys", "-t", sessionName, "-X", "cancel"); err != nil {
			return fmt.Errorf("tmux cancel copy-mode: %w", err)
		}
	}
	return nil
}

// ReturnToLive cancels any tmux mode (copy-mode / view mode) the pane is
// stranded in and returns it to the live program, without delivering any
// keystroke. It is the explicit recovery path for a pane that a scroll
// gesture parked in copy-mode where the client can no longer type its way
// out — a follower that holds no input lease, or a mobile gesture layer
// wedged mid-scroll. Typing already runs exitModeIfAny before every
// keystroke; this exposes that same cancel as a standalone, side-effect-free
// action so a plain button can recover a pane that is otherwise unresponsive.
//
// It is idempotent: exitModeIfAny is a no-op when the pane is not in a mode,
// so pressing it on a live pane changes nothing. That is deliberate — the
// client may offer it generously without needing to know the exact copy-mode
// state.
func (p *tmuxPTY) ReturnToLive() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return errPTYClosed
	}
	sessionName := p.sessionName
	p.mu.Unlock()
	return p.exitModeIfAny(sessionName)
}

// PaneInAltScreen reports whether the program running *inside* the pane is on
// the alternate screen.
//
// This is deliberately not the emulator's view of the attach stream. tmux
// emits its own `\x1b[?1049h` on attach, so an emulator reading that stream
// reports "alternate buffer" for every tmux session no matter what the pane
// runs. Only the pane's own `alternate_on` distinguishes a full-screen program
// from a shell.
func (p *tmuxPTY) PaneInAltScreen() (bool, error) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return false, errPTYClosed
	}
	sessionName := p.sessionName
	p.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), tmuxCommandTimeout)
	defer cancel()
	out, err := p.tmuxOutput(ctx, "display-message", "-t", sessionName, "-p", "#{alternate_on}")
	if err != nil {
		return false, fmt.Errorf("tmux display-message alternate_on: %w", err)
	}
	return strings.TrimSpace(out) == "1", nil
}

func tmuxMouseModeValue(enabled bool) string {
	if enabled {
		return "on"
	}
	return "off"
}

func (p *tmuxPTY) MouseMode() (bool, error) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return false, errPTYClosed
	}
	sessionName := p.sessionName
	p.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), tmuxCommandTimeout)
	defer cancel()
	out, err := p.tmuxOutput(ctx, "show-options", "-t", sessionName, "-v", "mouse")
	if err != nil {
		return false, fmt.Errorf("tmux show mouse mode: %w", err)
	}
	return strings.TrimSpace(out) == "on", nil
}

// tmuxAttachTimeout bounds how long we wait for `tmux attach-session` to start.
// If the tmux server is hung or saturated, this prevents recovery goroutines
// from blocking indefinitely.
const tmuxAttachTimeout = 10 * time.Second

// tmuxAttach connects to an existing tmux session for I/O.
// Used by both tmuxPTYFactory (new sessions) and recovery (existing sessions).
func tmuxAttach(sessionName string) (*tmuxPTY, error) {
	// Verify the session exists and tmux responds before committing to attach.
	// This fails fast if the tmux server is hung or the session was killed.
	ctx, cancel := context.WithTimeout(context.Background(), tmuxAttachTimeout)
	defer cancel()
	live, err := liveTmuxSessions(ctx, "-s", "-t", "="+sessionName)
	if err != nil {
		return nil, err
	}
	if !live[sessionName] {
		return nil, fmt.Errorf("tmux session %s has no live pane", sessionName)
	}

	attachCmd := tmuxCmd("attach-session", "-t", sessionName)
	// NOTE: No Setpgid here — pty.Start() below sets Setsid=true internally,
	// which already puts the attach process in its own session+process group,
	// isolating it from lifecycle SIGTERM (kill -TERM -$pgid). Setting both
	// Setpgid and Setsid causes EPERM because a session leader cannot setpgid.
	//
	// The server process may have TERM=dumb (common when started by a
	// non-interactive lifecycle manager). tmux attach requires a terminal
	// type that supports basic operations like clear, so we ensure
	// TERM=xterm-256color — matching what ensureTermEnv sets for shells.
	attachCmd.Env = ensureTermEnv(os.Environ())
	// The last browser resize survives in tmux, while stored dimensions can
	// still describe launch. A wider attach client draws padding in the
	// composer, indistinguishable from draft input to terminal automation.
	var initial *creackpty.Winsize
	var serverVersion string
	if out, err := tmuxCmdContext(ctx, "display-message", "-p", "-t", "="+sessionName+":", "#{window_width} #{window_height} #{version}").Output(); err == nil {
		var cols, rows uint16
		if _, err := fmt.Sscan(string(out), &cols, &rows, &serverVersion); err == nil && cols > 0 && rows > 0 && int64(cols)*int64(rows) <= 1<<20 {
			initial = &creackpty.Winsize{Cols: cols, Rows: rows}
		}
	}
	ptmx, err := creackpty.StartWithSize(attachCmd, initial)
	if err != nil {
		return nil, fmt.Errorf("tmux attach %s: %w", sessionName, err)
	}
	p := &tmuxPTY{
		sessionName: sessionName,
		ptmx:        ptmx,
		cmd:         attachCmd,
	}
	if initial != nil {
		p.attachedSize = *initial
	}
	if !tmuxControlSafe(serverVersion) {
		return p, nil
	}
	control, controlErr := newTmuxControl(sessionName)
	if controlErr != nil {
		// The fork path remains a deliberate degraded-mode fallback. It keeps
		// the terminal usable when tmux control mode is unavailable, while all
		// normal hosts use one persistent command channel.
		log.Printf("tmux control channel unavailable for %s; using fork fallback: %v", sessionName, controlErr)
	} else {
		p.control = control
	}
	return p, nil
}

// tmuxAttachAsPTY wraps tmuxAttach to return the PTY interface, matching
// session.TmuxAttachFunc's signature so production code and tests use the same type.
func tmuxAttachAsPTY(sessionName string) (pty.PTY, error) {
	return tmuxAttach(sessionName)
}

// reconcileTmuxGlobalEnvironment removes every variable an operator terminal
// must not inherit (terminalInheritsEnv) from the console tmux server's global
// environment. A new tmux session takes the server's global environment plus
// its own -e values, and a long-lived server keeps the environment it was born
// with. Without this, a server started by an older web-console, or from an
// agent session, hands every new pane web-console's process identity
// (VROOLI_PROCESS_ID, VROOLI_RUNTIME_INSTANCE_ID, SCENARIO_NAME) and agent
// markers (CODEX_CI, CODEX_SESSION_ID), even though each session's own
// environment is filtered. Panes already open keep theirs; new windows and
// sessions start clean. A missing server is not an error.
func reconcileTmuxGlobalEnvironment() {
	show, cancel := tmuxCmdWithTimeout("show-environment", "-g")
	out, err := show.Output()
	cancel()
	if err != nil {
		return
	}
	entries := strings.Split(string(out), "\n")
	for _, line := range entries {
		name, value, ok := strings.Cut(line, "=")
		// tmux prints a variable already marked for removal as "-NAME".
		if !ok || name == "" || strings.HasPrefix(name, "-") || (terminalInheritsEnv(name) && !inheritedPaneHome(name, value, entries)) {
			continue
		}
		unset, cancelUnset := tmuxCmdWithTimeout("set-environment", "-g", "-u", name)
		_ = unset.Run()
		cancelUnset()
	}
}

// DiscoverTmuxSessions finds surviving web console tmux sessions.
// Returns session IDs (without the "wc-" prefix).
func DiscoverTmuxSessions() ([]string, error) {
	// An attach or inventory request can fail while every pane is alive.
	// A stopped server may leave its socket behind.
	ctx, cancel := context.WithTimeout(context.Background(), tmuxAttachTimeout)
	defer cancel()
	if _, err := os.Lstat(resolveTmuxSocket()); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	live, err := liveTmuxSessions(ctx, "-a")
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 && strings.TrimSpace(string(exit.Stderr)) == "no server running on "+resolveTmuxSocket() {
			return nil, nil
		}
		return nil, err
	}
	var ids []string
	for name := range live {
		if id, ok := strings.CutPrefix(name, tmuxSessionPrefix); ok {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// remain-on-exit retains scrollback after the process exits. A session
// survives if any of its windows still has a running pane.
func liveTmuxSessions(ctx context.Context, scope ...string) (map[string]bool, error) {
	args := append([]string{"list-panes"}, scope...)
	cmd := tmuxCmdContext(ctx, append(args, "-F", "#{pane_dead} #{session_name}")...)
	_ = platform.ConfigureCommand(cmd, platform.ProcessOptions{Detached: true})
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("inspect Web Console tmux panes: %w", err)
	}
	live := make(map[string]bool)
	for _, line := range strings.Split(strings.TrimSuffix(string(out), "\n"), "\n") {
		dead, name, ok := strings.Cut(line, " ")
		if !ok || name == "" || (dead != "0" && dead != "1") {
			return nil, errors.New("invalid tmux pane inventory")
		}
		if dead == "0" {
			live[name] = true
		}
	}
	return live, nil
}

// discoverHostTmuxSessions distinguishes absent tmux from an unreadable
// executor inventory. An existing socket must answer before host drain.
func discoverHostTmuxSessions(ctx context.Context) ([]string, error) {
	if _, err := os.Lstat(resolveTmuxSocket()); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	out, err := tmuxCmdContext(ctx, "list-sessions", "-F", "#{session_name}").Output()
	if err != nil {
		return nil, fmt.Errorf("inspect Web Console tmux sessions: %w", err)
	}
	return parseTmuxSessionNames(out), nil
}

func parseTmuxSessionNames(out []byte) []string {
	var sessions []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if strings.HasPrefix(line, tmuxSessionPrefix) {
			sessions = append(sessions, strings.TrimPrefix(line, tmuxSessionPrefix))
		}
	}
	return sessions
}

func tmuxPaneCurrentCommand(ctx context.Context, id string) ([]byte, error) {
	return tmuxCmdContext(ctx, "display-message", "-t", tmuxSessionPrefix+id, "-p", "#{pane_current_command}").Output()
}

// list-sessions projects the active pane once per session. Treat titles
// as optional so an unavailable tmux server cannot break the session list.
func tmuxPaneTitles(ctx context.Context) map[string]string {
	ctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	cmd := tmuxCmdContext(ctx, "list-sessions", "-F", "#{session_name}\t#{host}\t#{pane_title}")
	_ = platform.ConfigureCommand(cmd, platform.ProcessOptions{Detached: true})
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	titles := make(map[string]string)
	for _, line := range strings.Split(strings.TrimSuffix(string(out), "\n"), "\n") {
		name, rest, ok := strings.Cut(line, "\t")
		host, title, found := strings.Cut(rest, "\t")
		if !ok || !found {
			return nil
		}
		if id, managed := strings.CutPrefix(name, tmuxSessionPrefix); managed && title != host {
			titles[id] = title
		}
	}
	return titles
}
