package agentaccess

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"time"

	"github.com/vrooli/browser-automation-studio/internal/sessionpermission"
)

type tabPreviewHub interface {
	ValidateSessionStreamCookie(string, string) bool
	HasRecordingFrameSubscribers(string) bool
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
	ticker := time.NewTicker(time.Second)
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
		if !hub.HasRecordingFrameSubscribers(e.sessionID) {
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
		frame := b.selectedTabFrame(capture, e)
		if frame != nil && capture.Err() == nil && activeTabPreview(e) {
			b.addEvidenceBytes(e, len(frame))
			hub.BroadcastTabPreview(e.sessionID, cookie, frame)
		}
		stop()
		if frame == nil {
			b.RevokeStreamCookie(e.sessionID)
		}
		e.opMu.Unlock()
		if frame == nil {
			return
		}
	}
}

// The extension captures only the paired tab. Repeat the normal observe checks
// on both sides of capture so a navigation or consent change drops the frame.
func (b *Broker) selectedTabFrame(ctx context.Context, e *entry) []byte {
	if !activeTabPreview(e) || !e.profile.View || e.profile.Approval != sessionpermission.ApprovalNone {
		return nil
	}
	url, err := e.attachedTab.CurrentURL(ctx)
	if err != nil || !e.profile.AllowsURL(url) || b.authorize(ctx, e, sessionpermission.ActionRequest{Kind: "observe", CurrentURL: url, TargetURL: url}) != nil || !activeTabPreview(e) {
		return nil
	}
	tab, err := e.attachedTab.(tabPreviewSource).Preview(ctx)
	shot := tab.Screenshot
	if err != nil || tab.URL != url || shot == nil || validateSelectedTabScreenshot(shot) != nil || !activeTabPreview(e) || b.verifySelectedTabObservationResult(ctx, e, url) != nil || !activeTabPreview(e) {
		return nil
	}
	header := mustJSON(map[string]any{"version": 1, "session_id": e.sessionID, "captured_at": shot.CapturedAt, "viewport_width": shot.Width, "viewport_height": shot.Height})
	frame := binary.BigEndian.AppendUint32(nil, uint32(len(header)))
	frame = append(frame, header...)
	frame, err = base64.StdEncoding.AppendDecode(frame, []byte(shot.Data))
	if err != nil {
		return nil
	}
	return frame
}
