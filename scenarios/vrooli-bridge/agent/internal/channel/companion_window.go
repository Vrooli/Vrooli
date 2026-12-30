package channel

import (
	"context"
	"io"
	"os"
	"sync"
	"time"

	"github.com/vrooli/platform-go/desktopowner"
	companionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/companion"
)

// Windows has no launchd. An explicitly started companion asks the current
// Windows user before opening IPC. Its lifetime pipe ends sharing even when
// Bridge exits without sending a revoke. Never guess another login or PID.
type companionWindow struct {
	mu         sync.Mutex
	start      func(string) (io.Closer, <-chan int, error)
	forget     func() error
	remembered func() bool
	lastExit   int
	exited     bool
	pipe       io.Closer
	done       <-chan int
}

func (a localCompanionLifecycleAdapter) handleCompanionWindow(ctx context.Context, cmd *companionv1.CompanionCommand, r *companionv1.CompanionResponse, exe string) *companionv1.CompanionResponse {
	w := a.window
	w.mu.Lock()
	w.collectExit()
	switch cmd.GetKind() {
	case companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_REVOKE, companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_REMOVE:
		defer w.mu.Unlock()
		// A user may already have closed the window. Forget their standing
		// choice even then, but never claim to have closed a manual window.
		managed := w.pipe != nil
		if managed {
			_ = w.pipe.Close()
			select {
			case <-w.done:
				w.pipe = nil
				w.done = nil
			case <-ctx.Done():
				return companionFailure(r, "revoke_pending", "close_the_companion_on_windows")
			case <-time.After(7 * time.Second):
				return companionFailure(r, "revoke_pending", "close_the_companion_on_windows")
			}
		}
		if w.forget != nil && w.forget() != nil {
			return companionFailure(r, "forget_failed", "forget_desktop_sharing_on_windows")
		}
		if !managed {
			return companionFailure(r, "unmanaged_window", "close_the_companion_on_windows")
		}
		r.State = companionv1.CompanionState_COMPANION_STATE_REVOKED
		r.ReasonCode = "companion_stopped"
		if cmd.GetKind() == companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_REMOVE {
			if err := os.Remove(exe); err != nil && !os.IsNotExist(err) {
				return companionFailure(r, "remove_failed", "remove_the_stopped_companion_locally")
			}
			r.State = companionv1.CompanionState_COMPANION_STATE_REMOVED
			r.ReasonCode = "companion_removed"
		}
		return r
	case companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_INSPECT:
		w.mu.Unlock()
		return a.probeWindow(ctx, r, false)
	}
	if cmd.GetDisplayId() != "" && cmd.GetDisplayId() != "main" {
		w.mu.Unlock()
		return companionFailure(r, "display_not_selected", "select_the_main_display")
	}
	if w.pipe == nil {
		info, err := os.Lstat(exe)
		if err != nil || !info.Mode().IsRegular() {
			w.mu.Unlock()
			return companionFailure(r, "artifact_not_installed", "deliver_verified_companion_artifact")
		}
		pipe, done, err := w.start(exe)
		if err != nil {
			w.mu.Unlock()
			return companionFailure(r, "no_interactive_session", "open_companion_in_windows_login")
		}
		w.pipe, w.done, w.exited, w.lastExit = pipe, done, false, 0
	}
	w.mu.Unlock()
	return a.probeWindow(ctx, r, true)
}

// collectExit is called with the window locked. Keep the last result until
// the next explicit start so an inspection doesn't erase the failure.
func (w *companionWindow) collectExit() {
	select {
	case code := <-w.done:
		_ = w.pipe.Close()
		w.pipe, w.done, w.exited, w.lastExit = nil, nil, true, code
	default:
	}
}

// Only a successful live probe can indicate readiness. When the companion
// cannot answer, distinguish local startup failures from a pending choice.
func (a localCompanionLifecycleAdapter) probeWindow(ctx context.Context, r *companionv1.CompanionResponse, starting bool) *companionv1.CompanionResponse {
	r = a.probe(ctx, r, "main", "open_companion_in_windows_login", starting)
	if r.GetState() != companionv1.CompanionState_COMPANION_STATE_DEGRADED || r.GetReasonCode() != "companion_probe_failed" {
		return r
	}
	w := a.window
	w.mu.Lock()
	defer w.mu.Unlock()
	w.collectExit()
	switch {
	case w.exited:
		switch w.lastExit {
		case desktopowner.ExitDesktopLogin:
			r.ReasonCode, r.Recovery = "no_interactive_session", "open_companion_in_windows_login"
		case desktopowner.ExitDesktopNotApproved:
			r.ReasonCode, r.Recovery = "windows_sharing_not_approved", "start_when_ready_to_share"
		case desktopowner.ExitDesktopListener:
			r.ReasonCode, r.Recovery = "windows_companion_listener_failed", "check_private_companion_connection"
		default:
			r.ReasonCode, r.Recovery = "windows_companion_stopped", "start_companion_in_windows_login"
		}
	case w.pipe == nil:
		r.ReasonCode, r.Recovery = "windows_companion_stopped", "start_companion_in_windows_login"
	case w.remembered != nil && w.remembered():
		r.ReasonCode, r.Recovery = "windows_companion_unreachable", "check_private_companion_connection"
	}
	return r
}
