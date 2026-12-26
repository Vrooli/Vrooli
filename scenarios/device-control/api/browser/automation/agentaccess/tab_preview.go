package agentaccess

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"log"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
)

type tabPreviewHub interface {
	ValidateSessionStreamCookie(string, string) bool
	HasTabPreviewSubscriber(string, string) bool
	ExpireTabPreview(string, string)
	BroadcastTabPreview(string, string, []byte)
	PauseTabPreview(string, string)
}

type tabPreviewSource interface {
	Preview(context.Context) (TabObservation, error)
}

func (t *webSocketTab) Preview(ctx context.Context) (TabObservation, error) {
	msg, err := t.request(ctx, map[string]any{"type": "preview"}, "previewed")
	if err != nil {
		// Never log arbitrary messages from the extension or the page.
		if msg.Type == "denied" && msg.Reason == "private_content" {
			return TabObservation{}, previewFailure("private_content")
		}
		switch msg.Error {
		case "page_changed", "preview_timeout", "preview_unavailable":
			return TabObservation{}, previewFailure(msg.Error)
		}
	}
	return msg.SelectedTab, err
}

func activeTabPreview(e *entry) bool {
	_, ok := e.attachedTab.(tabPreviewSource)
	return ok && e.backend == string(sessionpermission.BackendUserAttached) && e.tabID != "" && e.consentReceipt != "" && e.socketTicketExpiry.After(time.Now()) && ensureAttachedTabActive(e) == nil
}

type previewFailure string

func (f previewFailure) Error() string { return string(f) }

// A stalled renderer must not repeatedly rotate the controller cookie.
// Slow down after a burst, stay inside the viewer deadline and continue to
// verify consent on every attempt. Never deliver input against stale pixels.
func previewRecovery(misses int, elapsed time.Duration, captureOnly bool) (time.Duration, bool) {
	const normal = 500 * time.Millisecond
	if !captureOnly {
		return normal, misses >= 4 || elapsed >= 10*time.Second
	}
	if elapsed >= 10*time.Second {
		return 2 * time.Second, elapsed >= 30*time.Second
	}
	if misses >= 4 {
		return time.Second, false
	}
	return normal, false
}

func (b *Broker) previewSelectedTab(e *entry, hub tabPreviewHub, cookie string, expires time.Time) {
	ctx, cancel := context.WithDeadline(context.Background(), expires)
	defer cancel()
	misses := 0
	var firstMiss time.Time
	captureOnly := true
	ticker := time.NewTimer(0)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if !hub.ValidateSessionStreamCookie(e.sessionID, cookie) {
			return
		}
		if !hub.HasTabPreviewSubscriber(e.sessionID, cookie) {
			ticker.Reset(250 * time.Millisecond)
			continue
		}
		// Human input has priority over the next capture. The extension also
		// serializes commands, so issuing another screenshot while an input
		// waits would add a full capture round trip to click latency.
		if e.inputPending.Load() > 0 {
			ticker.Reset(20 * time.Millisecond)
			continue
		}
		if b.lockStreamEntry(e) != nil {
			hub.ExpireTabPreview(e.sessionID, cookie)
			b.RevokeStreamCookie(e.sessionID)
			return
		}
		if !hub.ValidateSessionStreamCookie(e.sessionID, cookie) {
			e.opMu.Unlock()
			return
		}
		if e.inputPending.Load() > 0 {
			e.opMu.Unlock()
			ticker.Reset(20 * time.Millisecond)
			continue
		}
		capture, stop := context.WithTimeout(WithBrowserAgentCredentials(ctx, e.identityToken, e.grantReceipt), 6*time.Second)
		started := time.Now()
		frame, stage := b.captureTabFrame(capture, e)
		exhausted := false
		credentialRejected := false
		if frame != nil && capture.Err() == nil && activeTabPreview(e) {
			if misses > 0 {
				log.Printf("selected_tab_preview recovered missed_frames=%d", misses)
			}
			// One capture at a time. Leave room for input even if capture
			// took longer than the target interval.
			cadence := 200 * time.Millisecond
			if time.Now().Before(e.humanControlUntil) {
				cadence = 80 * time.Millisecond
			}
			ticker.Reset(max(20*time.Millisecond, cadence-time.Since(started)))
			misses = 0
			captureOnly = true
			b.addEvidenceBytes(e, len(frame))
			hub.BroadcastTabPreview(e.sessionID, cookie, frame)
		} else if stage == "private_content" && capture.Err() == nil && activeTabPreview(e) {
			// A password prompt deliberately yields no pixels. Pause this
			// viewer without expiring its control lease or retaining input.
			// Recheck scope and consent on every subsequent attempt.
			e.tabInputSource = ""
			misses = 0
			captureOnly = true
			ticker.Reset(time.Second)
			hub.PauseTabPreview(e.sessionID, cookie)
		} else if stage == "credential_rejected" {
			credentialRejected = true
			exhausted = true
			log.Printf("selected_tab_preview stopped stage=credential_rejected")
		} else {
			misses++
			if misses == 1 {
				firstMiss = started
				log.Printf("selected_tab_preview missed stage=%s duration_ms=%d", stage, time.Since(started).Milliseconds())
			}
			switch stage {
			case "capture", "capture_timeout", "page_changed", "preview_timeout", "preview_unavailable":
			default:
				captureOnly = false
			}
			var delay time.Duration
			delay, exhausted = previewRecovery(misses, time.Since(firstMiss), captureOnly)
			// A slow screenshot must pause preview, not revoke an active human
			// control lease. Keep retrying at a bounded cadence while the person
			// still owns the tab.
			if exhausted && time.Now().Before(e.humanControlUntil) {
				log.Printf("selected_tab_preview slowed during active human control missed_frames=%d", misses)
				misses, firstMiss, exhausted = 0, time.Time{}, false
				delay = 2 * time.Second
			}
			ticker.Reset(delay)
			// Keep the last verified input revision through transient capture
			// misses. Input still rechecks the current URL and scope; only a
			// document/viewport change rotates the revision in bindViewport.
		}
		stop()
		live := activeTabPreview(e)
		e.opMu.Unlock()
		if credentialRejected {
			b.expireSelectedTabEntry(e)
			hub.ExpireTabPreview(e.sessionID, cookie)
			return
		}
		// A slow or dropped snapshot is not a session close. Recheck
		// authorization on every attempt and retire only this viewer.
		if !live || exhausted {
			log.Printf("selected_tab_preview stopped live=%t missed_frames=%d", live, misses)
			hub.ExpireTabPreview(e.sessionID, cookie)
			return
		}
	}
}

// The extension captures only the paired tab. Repeat the normal observe checks
// on both sides of capture so a navigation or consent change drops the frame.
func (b *Broker) selectedTabFrame(ctx context.Context, e *entry) []byte {
	frame, _ := b.captureTabFrame(ctx, e)
	return frame
}

// Keep diagnostics independent of private URLs, extension responses and pixels.
func (b *Broker) captureTabFrame(ctx context.Context, e *entry) ([]byte, string) {
	if !activeTabPreview(e) || !e.profile.View || e.profile.Approval != sessionpermission.ApprovalNone {
		return nil, "access"
	}
	url, err := e.attachedTab.CurrentURL(ctx)
	if err != nil || !e.profile.AllowsURL(url) {
		return nil, "scope"
	}
	if err := b.authorize(ctx, e, sessionpermission.ActionRequest{Kind: "observe", CurrentURL: url, TargetURL: url}); err != nil {
		if errors.Is(err, ErrBrowserCredentialRejected) {
			return nil, "credential_rejected"
		}
		return nil, "authorization"
	}
	if !activeTabPreview(e) {
		return nil, "authorization"
	}
	tab, err := e.attachedTab.(tabPreviewSource).Preview(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return nil, "capture_timeout"
		}
		var failure previewFailure
		if errors.As(err, &failure) {
			return nil, string(failure)
		}
		return nil, "capture"
	}
	shot := tab.Screenshot
	pixels, err := decodeSelectedTabScreenshot(shot)
	if err != nil || len(tab.PreviewSource) > 256 || tab.URL != url {
		return nil, "validation"
	}
	if !activeTabPreview(e) || b.verifySelectedTabObservationResult(ctx, e, url) != nil || !activeTabPreview(e) {
		return nil, "consent"
	}
	// Keep origin-based tab reuse aligned with the verified document after navigation.
	if e.tabURL != url {
		b.mu.Lock()
		e.tabURL, e.tabTitle = url, tab.Title
		b.mu.Unlock()
	}
	if e.bindViewport(tab) != nil {
		return nil, "encoding"
	}
	header := mustJSON(map[string]any{"page_origin": safeOrigin(url), "input_source": e.tabInputSource, "version": 1, "session_id": e.sessionID, "captured_at": shot.CapturedAt, "viewport_width": shot.Width, "viewport_height": shot.Height})
	frame := binary.BigEndian.AppendUint32(make([]byte, 0, 4+len(header)+len(pixels)), uint32(len(header)))
	frame = append(frame, header...)
	return append(frame, pixels...), "complete"
}

type tabViewport struct {
	tabInputSource, tabInputURL, tabPreviewSource string
	tabViewportWidth, tabViewportHeight           int
}

func (e *tabViewport) bindViewport(tab TabObservation) error {
	shot, url := tab.Screenshot, tab.URL
	if e.tabInputSource == "" || e.tabPreviewSource != tab.PreviewSource || e.tabInputURL != url || e.tabViewportWidth != shot.Width || e.tabViewportHeight != shot.Height {
		var source [16]byte
		if _, err := rand.Read(source[:]); err != nil {
			return err
		}
		e.tabInputSource = hex.EncodeToString(source[:])
		e.tabPreviewSource = tab.PreviewSource
		e.tabInputURL, e.tabViewportWidth, e.tabViewportHeight = url, shot.Width, shot.Height
	}
	return nil
}
