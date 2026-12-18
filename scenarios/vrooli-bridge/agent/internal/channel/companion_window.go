package channel

import (
	"context"
	"io"
	"os"
	"sync"
	"time"

	companionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/companion"
)

// Windows has no launchd. An explicitly started companion asks the current
// Windows user before opening IPC. Its lifetime pipe ends sharing even when
// Bridge exits without sending a revoke. Never guess another login or PID.
type companionWindow struct {
	mu     sync.Mutex
	start  func(string) (io.Closer, <-chan struct{}, error)
	forget func() error
	pipe   io.Closer
	done   <-chan struct{}
}

func (a localCompanionLifecycleAdapter) handleCompanionWindow(ctx context.Context, cmd *companionv1.CompanionCommand, r *companionv1.CompanionResponse, exe string) *companionv1.CompanionResponse {
	w := a.window
	w.mu.Lock()
	select {
	case <-w.done:
		w.pipe.Close()
		w.pipe = nil
		w.done = nil
	default:
	}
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
		return a.probe(ctx, r, "main", "open_companion_in_windows_login", false)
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
		w.pipe, w.done = pipe, done
	}
	w.mu.Unlock()
	return a.probe(ctx, r, "main", "approve_on_windows_then_refresh", true)
}
