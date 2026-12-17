package agentaccess

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"log"
	"time"

	"github.com/vrooli/browser-automation-studio/internal/sessionpermission"
)

type tabPreviewHub interface {
	ValidateSessionStreamCookie(string, string) bool
	HasTabPreviewSubscriber(string, string) bool
	ExpireTabPreview(string, string)
	BroadcastTabPreview(string, string, []byte)
}

type tabPreviewSource interface {
	Preview(context.Context) (TabObservation, error)
}

func (t *webSocketTab) Preview(ctx context.Context) (TabObservation, error) {
	msg, err := t.request(ctx, map[string]any{"type": "preview"}, "previewed")
	return msg.SelectedTab, err
}

func activeTabPreview(e *entry) bool {
	_, ok := e.attachedTab.(tabPreviewSource)
	return ok && e.backend == string(sessionpermission.BackendUserAttached) && e.tabID != "" && e.consentReceipt != "" && e.socketTicketExpiry.After(time.Now()) && ensureAttachedTabActive(e) == nil
}

func (b *Broker) previewSelectedTab(e *entry, hub tabPreviewHub, cookie string, expires time.Time) {
	ctx, cancel := context.WithDeadline(context.Background(), expires)
	defer cancel()
	misses := 0
	ticker := time.NewTicker(500 * time.Millisecond)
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
			continue
		}
		if b.lockStreamEntry(e) != nil {
			return
		}
		if !hub.ValidateSessionStreamCookie(e.sessionID, cookie) {
			e.opMu.Unlock()
			return
		}
		capture, stop := context.WithTimeout(WithBrowserAgentCredentials(ctx, e.identityToken, e.grantReceipt), 4*time.Second)
		frame, stage := b.captureTabFrame(capture, e)
		if frame != nil && capture.Err() == nil && activeTabPreview(e) {
			if misses > 0 {
				log.Printf("selected_tab_preview recovered missed_frames=%d", misses)
			}
			misses = 0
			b.addEvidenceBytes(e, len(frame))
			hub.BroadcastTabPreview(e.sessionID, cookie, frame)
		} else {
			misses++
			if misses == 1 {
				log.Printf("selected_tab_preview missed stage=%s", stage)
			}
			e.tabInputSource = ""
		}
		stop()
		live := activeTabPreview(e)
		e.opMu.Unlock()
		// A slow or dropped snapshot is not a session close. Recheck
		// authorization on every attempt and retire only this viewer.
		if !live || misses >= 4 {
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
	if b.authorize(ctx, e, sessionpermission.ActionRequest{Kind: "observe", CurrentURL: url, TargetURL: url}) != nil || !activeTabPreview(e) {
		return nil, "authorization"
	}
	tab, err := e.attachedTab.(tabPreviewSource).Preview(ctx)
	if err != nil {
		return nil, "capture"
	}
	shot := tab.Screenshot
	if len(tab.PreviewSource) > 256 || tab.URL != url || shot == nil || validateSelectedTabScreenshot(shot) != nil {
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
	if e.tabInputSource == "" || e.tabPreviewSource != tab.PreviewSource || e.tabInputURL != url || e.tabViewportWidth != shot.Width || e.tabViewportHeight != shot.Height {
		var source [16]byte
		if _, err := rand.Read(source[:]); err != nil {
			return nil, "encoding"
		}
		e.tabInputSource = hex.EncodeToString(source[:])
		e.tabPreviewSource = tab.PreviewSource
		e.tabInputURL, e.tabViewportWidth, e.tabViewportHeight = url, shot.Width, shot.Height
	}
	header := mustJSON(map[string]any{"page_origin": safeOrigin(url), "input_source": e.tabInputSource, "version": 1, "session_id": e.sessionID, "captured_at": shot.CapturedAt, "viewport_width": shot.Width, "viewport_height": shot.Height})
	frame := binary.BigEndian.AppendUint32(nil, uint32(len(header)))
	frame = append(frame, header...)
	frame, err = base64.StdEncoding.AppendDecode(frame, []byte(shot.Data))
	if err != nil {
		return nil, "encoding"
	}
	return frame, "complete"
}
