package androidadb

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/androidinput"
)

const workspaceInputIdle = 5 * time.Second
const workspaceInputRetry = 30 * time.Second

type workspaceInputExecutor interface {
	Execute(context.Context, androidinput.Command) error
	Close() error
}

type workspaceInputState struct {
	gate       chan struct{}
	bridge     workspaceInputExecutor
	selector   string
	idle       *time.Timer
	retryAfter time.Time
}

type workspaceInputRegistry struct {
	mu     sync.Mutex
	states map[string]*workspaceInputState
}

func newWorkspaceInputRegistry() *workspaceInputRegistry {
	return &workspaceInputRegistry{states: make(map[string]*workspaceInputState)}
}

func (r *workspaceInputRegistry) forIdentity(identity string) *workspaceInputState {
	newState := func() *workspaceInputState {
		s := &workspaceInputState{gate: make(chan struct{}, 1)}
		s.gate <- struct{}{}
		return s
	}
	if r == nil || identity == "" {
		return newState()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.states[identity] == nil {
		r.states[identity] = newState()
	}
	return r.states[identity]
}

// inputBridgeEligible reports whether this adapter can use the persistent
// on-device input bridge. It is a transport capability, not a caller mode:
// every input path shares one bridge per verified device identity.
func (a *Adapter) inputBridgeEligible() bool {
	if a == nil || a.workspaceInput == nil || (a.transport != "usb" && a.transport != "wireless") || (a.serial == "" && a.endpoint == "") {
		return false
	}
	_, ok := a.runner.(streamingRunner)
	return ok
}

func (a *Adapter) inputSelector() string {
	if a.endpoint != "" {
		return a.endpoint
	}
	return a.serial
}

// ensureInputBridge lazily starts the bridge while the per-device gate is
// held. A failed start is retried after a bounded cooldown instead of on every
// input action, and a selector change retires the old pipe.
func (a *Adapter) ensureInputBridge(ctx context.Context, state *workspaceInputState, selector string) workspaceInputExecutor {
	if state.idle != nil {
		state.idle.Stop()
		state.idle = nil
	}
	if state.selector != selector {
		if state.bridge != nil {
			_ = state.bridge.Close()
			state.bridge = nil
		}
		state.selector = selector
		state.retryAfter = time.Time{}
	}
	if state.bridge == nil && !time.Now().Before(state.retryAfter) {
		bridge, err := a.startWorkspaceInput(ctx)
		if err == nil {
			state.bridge, state.selector = bridge, selector
		} else {
			state.retryAfter = time.Now().Add(workspaceInputRetry)
		}
	}
	return state.bridge
}

// scheduleInputIdle closes an unused bridge after the idle window. It is called
// with the gate held; the holder of the gate always re-arms it on release, so a
// timer that finds the gate busy can safely do nothing.
func scheduleInputIdle(state *workspaceInputState, bridge workspaceInputExecutor) {
	if state.idle != nil {
		state.idle.Stop()
	}
	state.idle = time.AfterFunc(workspaceInputIdle, func() {
		select {
		case <-state.gate:
			if state.bridge == bridge {
				_ = bridge.Close()
				state.bridge = nil
				state.selector = ""
			}
			state.gate <- struct{}{}
		default:
		}
	})
}

// runPersistentInput dispatches bounded input commands through the per-device
// persistent Android input bridge when the transport supports it. handled is
// false only when the bridge could not be established before any command was
// sent, so the caller may use the ordinary adb shell input path. Once a
// command is sent, the error is authoritative: an uncertain delivery is never
// replayed through the fallback.
func (a *Adapter) runPersistentInput(ctx context.Context, commands []androidinput.Command) (bool, error) {
	if ctx == nil || len(commands) == 0 || !a.inputBridgeEligible() {
		return false, nil
	}
	state := a.workspaceInput
	select {
	case <-ctx.Done():
		return false, ctx.Err()
	case <-state.gate:
	}
	bridge := a.ensureInputBridge(ctx, state, a.inputSelector())
	if bridge == nil {
		state.gate <- struct{}{}
		if err := ctx.Err(); err != nil {
			return false, err
		}
		return false, nil
	}
	var sendErr error
	for _, command := range commands {
		if err := ctx.Err(); err != nil {
			sendErr = err
			break
		}
		if err := bridge.Execute(ctx, command); err != nil {
			sendErr = err
			break
		}
	}
	if sendErr != nil {
		_ = bridge.Close()
		if state.bridge == bridge {
			state.bridge = nil
			state.selector = ""
		}
	} else if state.bridge == bridge {
		scheduleInputIdle(state, bridge)
	}
	state.gate <- struct{}{}
	return true, sendErr
}

// AcquireWorkspaceInput holds the per-device input fence until release. The
// caller must check its lease and fresh display *after* acquiring this fence,
// and must release it on every path. A nil sender means the ordinary input
// implementation should be used; no input has been sent during setup.
func (a *Adapter) AcquireWorkspaceInput(ctx context.Context) (func(androidinput.Command) error, func(), error) {
	if ctx == nil {
		return nil, nil, errors.New("workspace input requires a context")
	}
	state := a.workspaceInput
	if !a.inputBridgeEligible() {
		return nil, func() {}, nil
	}
	select {
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	case <-state.gate:
	}
	bridge := a.ensureInputBridge(ctx, state, a.inputSelector())
	if bridge == nil {
		state.gate <- struct{}{}
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		return nil, func() {}, nil
	}
	var once sync.Once
	var sendMu sync.Mutex
	var released, sent bool
	release := func() {
		once.Do(func() {
			sendMu.Lock()
			released = true
			sendMu.Unlock()
			if state.bridge == bridge {
				scheduleInputIdle(state, bridge)
			}
			state.gate <- struct{}{}
		})
	}
	send := func(command androidinput.Command) error {
		sendMu.Lock()
		defer sendMu.Unlock()
		if released || sent {
			return errors.New("workspace input fence already used or released")
		}
		sent = true
		if err := ctx.Err(); err != nil {
			return err
		}
		err := bridge.Execute(ctx, command)
		if err != nil && !errors.Is(err, androidinput.ErrInvalidCommand) {
			_ = bridge.Close()
			state.bridge = nil
			state.selector = ""
		}
		return err
	}
	return send, release, nil
}

type workspaceInputWire struct {
	archive string
	stdin   io.WriteCloser
	stdout  io.ReadCloser
	cancel  context.CancelFunc
	done    <-chan struct{}
	once    sync.Once
}

func (w *workspaceInputWire) Read(p []byte) (int, error)  { return w.stdout.Read(p) }
func (w *workspaceInputWire) Write(p []byte) (int, error) { return w.stdin.Write(p) }
func (w *workspaceInputWire) Close() error {
	w.once.Do(func() {
		// Closing stdin prevents new commands while the current Android input
		// completes its down/up sequence. Keep the lease fence held until the
		// helper exits or the bounded drain expires.
		_ = w.stdin.Close()
		timer := time.NewTimer(2 * time.Second)
		defer timer.Stop()
		select {
		case <-w.done:
		case <-timer.C:
			w.cancel()
		}
		_ = w.stdout.Close()
		w.cancel()
	})
	return nil
}

// startWorkspaceInput performs only setup; it never sends an input event.
func (a *Adapter) startWorkspaceInput(ctx context.Context) (workspaceInputExecutor, error) {
	probe, err := a.runner.Run(ctx, "adb", a.args("shell", "getprop", "ro.build.version.sdk")...)
	if err != nil {
		return nil, err
	}
	sdk, err := strconv.Atoi(strings.TrimSpace(string(probe)))
	if err != nil || sdk < 26 {
		return nil, errors.New("Android input bridge unsupported")
	}
	if _, err := a.runner.Run(ctx, "adb", a.args("shell", "test", "-f", "/system/framework/input.jar")...); err != nil {
		return nil, err
	}
	wire, err := a.openWorkspaceHelper(ctx, shellInput)
	if err != nil {
		return nil, err
	}
	return androidinput.NewClient(ctx, wire)
}

type workspaceHelper uint8

const (
	shellInput workspaceHelper = iota
	guestControl
)

// Use the same private, verified archive for the fixed entry points. Guest
// helpers may only be opened after a private AVD transport has been pinned.
func (a *Adapter) openWorkspaceHelper(ctx context.Context, helper workspaceHelper) (*workspaceInputWire, error) {
	if helper != shellInput && a.pinnedGuest() == nil {
		return nil, ErrWorkspaceDisplayUnavailable
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return nil, err
	}
	remote := "/data/local/tmp/vrooli-input-" + hex.EncodeToString(random[:]) + ".jar"
	// Noclobber creates a private, unpredictable path without overwriting an
	// existing device file. The name contains only our fixed prefix and hex.
	if _, err := a.runner.Run(ctx, "adb", a.args("shell", "-T", "umask 077; set -C; : > "+remote)...); err != nil {
		return nil, err
	}
	cleanup := func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_, _ = a.runner.Run(cleanupCtx, "adb", a.args("shell", "rm", "-f", remote)...)
	}
	owned := true
	defer func() {
		if owned {
			cleanup()
		}
	}()
	local, err := os.CreateTemp("", "vrooli-input-*.jar")
	if err != nil {
		return nil, err
	}
	defer os.Remove(local.Name())
	contents := androidinput.BridgeJar()
	_, writeErr := local.Write(contents)
	closeErr := local.Close()
	if writeErr != nil {
		return nil, writeErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if _, err := a.runner.Run(ctx, "adb", a.args("push", local.Name(), remote)...); err != nil {
		return nil, err
	}
	if _, err := a.runner.Run(ctx, "adb", a.args("shell", "chmod", "400", remote)...); err != nil {
		return nil, err
	}
	sumOutput, err := a.runner.Run(ctx, "adb", a.args("shell", "sha256sum", remote)...)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(contents)
	fields := strings.Fields(string(sumOutput))
	if len(fields) < 1 || fields[0] != hex.EncodeToString(sum[:]) {
		return nil, errors.New("Android input bridge checksum mismatch")
	}
	command := fmt.Sprintf("trap 'rm -f %s' EXIT; CLASSPATH=/system/framework/input.jar:%s app_process /system/bin InputBridge", remote, remote)
	if helper != shellInput {
		command = fmt.Sprintf("trap 'rm -f %s' EXIT; CLASSPATH=%s app_process /system/bin GuestDisplay", remote, remote)
	}
	wire, err := a.startWorkspaceProcess(command, cleanup)
	if err != nil {
		return nil, err
	}
	owned = false
	wire.archive = remote
	return wire, nil
}

func (a *Adapter) startWorkspaceProcess(command string, cleanup func()) (*workspaceInputWire, error) {
	runner, ok := a.runner.(streamingRunner)
	if !ok {
		return nil, ErrWorkspaceDisplayUnavailable
	}
	processCtx, cancel := context.WithCancel(context.Background())
	cmd, err := runner.stream(processCtx, "adb", a.args("shell", "-T", command)...)
	if err != nil {
		cancel()
		return nil, err
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		cancel()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		cancel()
		return nil, err
	}
	done := make(chan struct{})
	wire := &workspaceInputWire{stdin: stdin, stdout: stdout, cancel: cancel, done: done}
	go func() {
		_ = cmd.Wait()
		close(done)
		if cleanup != nil {
			cleanup()
		}
	}()
	return wire, nil
}
