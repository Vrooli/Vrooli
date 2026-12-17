package desktopwebrtc

import (
	"context"
	"errors"
	"time"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

// LifecycleInventory reports every session owned by this manager. Active
// sessions, pending capture cancellation, in-flight provider calls, and
// failed cleanup remain visible blockers until the owner has a terminal
// receipt.
func (m *Manager) LifecycleInventory(ctx context.Context) ([]*commonv1.LifecycleWorkItem, []*commonv1.LifecycleBlocker, bool) {
	if err := ctx.Err(); err != nil {
		return nil, []*commonv1.LifecycleBlocker{{Code: "desktop_webrtc_inventory_unavailable", Message: err.Error(), Disposition: commonv1.LifecycleBlockerDisposition_LIFECYCLE_BLOCKER_DISPOSITION_UNKNOWN, Observed: true}}, false
	}
	if m == nil {
		return []*commonv1.LifecycleWorkItem{{Id: "owner/desktop-webrtc", Kind: "desktop-webrtc", Status: "idle"}}, nil, true
	}
	if !m.mu.TryLock() {
		return []*commonv1.LifecycleWorkItem{{Id: "owner/desktop-webrtc", Kind: "desktop-webrtc", Status: "unknown"}}, []*commonv1.LifecycleBlocker{{Code: "desktop_webrtc_inventory_busy", Message: "desktop WebRTC owner state is being updated and could not be snapshotted", Disposition: commonv1.LifecycleBlockerDisposition_LIFECYCLE_BLOCKER_DISPOSITION_UNKNOWN, Observed: true}}, false
	}
	defer m.mu.Unlock()

	if len(m.sessions) == 0 && len(m.sharing) == 0 && !m.sharingCleanup {
		return []*commonv1.LifecycleWorkItem{{Id: "owner/desktop-webrtc", Kind: "desktop-webrtc", Status: "idle"}}, nil, true
	}
	work := make([]*commonv1.LifecycleWorkItem, 0, len(m.sessions))
	blockers := make([]*commonv1.LifecycleBlocker, 0, len(m.sessions))
	complete := true
	if len(m.sharing) != 0 || m.sharingCleanup {
		status, message := "pending", "desktop sharing request awaiting confirmation"
		if m.sharingCleanup {
			status, message = "stopping", "desktop sharing cleanup pending"
		}
		work = append(work, &commonv1.LifecycleWorkItem{Id: "desktop-webrtc/sharing", Kind: "desktop-webrtc", Status: status})
		blockers = append(blockers, &commonv1.LifecycleBlocker{Code: "desktop_webrtc_sharing_pending", Message: message, Disposition: commonv1.LifecycleBlockerDisposition_LIFECYCLE_BLOCKER_DISPOSITION_BLOCKING, Observed: true})
	}
	for id, s := range m.sessions {
		if s == nil || s.session == nil {
			complete = false
			work = append(work, &commonv1.LifecycleWorkItem{Id: "desktop-webrtc/" + id, Kind: "desktop-webrtc", Status: "unknown"})
			blockers = append(blockers, &commonv1.LifecycleBlocker{Code: "desktop_webrtc_owner_state_unknown", Message: "desktop WebRTC session " + id + " has no complete owner state", Disposition: commonv1.LifecycleBlockerDisposition_LIFECYCLE_BLOCKER_DISPOSITION_UNKNOWN, Observed: true})
			continue
		}

		status := "active"
		disposition := commonv1.LifecycleBlockerDisposition_LIFECYCLE_BLOCKER_DISPOSITION_BLOCKING
		message := "desktop WebRTC session " + id + " remains open"
		switch {
		case s.cleanupError != "":
			status = "uncertain"
			disposition = commonv1.LifecycleBlockerDisposition_LIFECYCLE_BLOCKER_DISPOSITION_UNKNOWN
			message = "desktop WebRTC session " + id + " cleanup is unconfirmed: " + s.cleanupError
		case s.revoked && (s.cleanupPending || s.inFlight != 0 || captureRunning(s.captureDone)):
			status = "stopping"
			message = "desktop WebRTC session " + id + " cleanup has not reached a terminal receipt"
		case s.revoked:
			status = "completed"
		}
		work = append(work, &commonv1.LifecycleWorkItem{Id: "desktop-webrtc/" + id, Kind: "desktop-webrtc", Status: status})
		if status != "completed" {
			blockers = append(blockers, &commonv1.LifecycleBlocker{Code: "desktop_webrtc_work_pending", Message: message, Disposition: disposition, Observed: true})
		}
	}
	return work, blockers, complete
}

func captureRunning(done <-chan struct{}) bool {
	if done == nil {
		return false
	}
	select {
	case <-done:
		return false
	default:
		return true
	}
}

// Maintain retires leases even when the last browser tab disappears without
// making a close request. The companion owns the maintenance goroutine.
func (m *Manager) Maintain(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.mu.Lock()
			m.reapExpiredLocked("")
			now := m.now()
			var pending []string
			for id, s := range m.sessions {
				if !s.revoked || s.releasing || s.inFlight > 0 || captureRunning(s.captureDone) {
					continue
				}
				if s.cleanupPending {
					pending = append(pending, id)
				} else if !s.session.GetExpiresAt().AsTime().After(now) {
					delete(m.sessions, id)
				}
			}
			m.mu.Unlock()
			for _, id := range pending {
				m.Revoke(id)
			}
		}
	}
}

// Shutdown is called by the standalone companion when its listener stops.
// The API lifecycle manager has its own drain policy and does not invoke it
// on a failed readiness check or during normal session maintenance.
func (m *Manager) Shutdown(ctx context.Context) error {
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		m.mu.Lock()
		m.stopping = true
		var failures error
		waiting := len(m.sharing) != 0
		for _, cancel := range m.sharing {
			cancel()
		}
		if m.sharingCleanup {
			if err := m.closeProviderIfIdleLocked(ctx, ""); err != nil {
				failures = errors.Join(failures, err)
			} else {
				m.sharingCleanup = false
			}
		}
		for _, s := range m.sessions {
			err := m.retireLocked(ctx, s)
			if errors.Is(err, ErrCleanupPending) {
				waiting = true
			} else if err != nil {
				failures = errors.Join(failures, err)
			}
		}
		m.mu.Unlock()
		if failures != nil || !waiting {
			return failures
		}
		select {
		case <-ctx.Done():
			return errors.Join(ErrCleanupPending, ctx.Err())
		case <-ticker.C:
		}
	}
}
