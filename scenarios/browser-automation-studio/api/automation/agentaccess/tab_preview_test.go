package agentaccess

import (
	"bytes"
	"context"
	"encoding/binary"
	"github.com/google/uuid"
	"github.com/vrooli/browser-automation-studio/automation/driver"
	"github.com/vrooli/browser-automation-studio/internal/sessionpermission"
	"testing"
	"time"
)

type previewTestTab struct{ snapshotAttachedTab }

func (t *previewTestTab) Preview(ctx context.Context) (TabObservation, error) {
	return TabObservation{URL: t.observedURL, Screenshot: &driver.CaptureScreenshotResponse{Data: "/9j/2Q==", MediaType: "image/jpeg", Width: 100, Height: 80, CapturedAt: time.Now().UTC().Format(time.RFC3339Nano)}}, nil
}
func TestAttachedTabPreviewConsentAndPaneBinding(t *testing.T) {
	run := uuid.New()
	profile := sessionpermission.Profile{ID: "shared", ProfileID: "shared", Effect: sessionpermission.EffectAct, Approval: sessionpermission.ApprovalNone, ProfileMode: "user_attached", URLAllow: []string{"https://example.test/*"}, View: true, Control: true}
	consent := &exactOriginConsent{origin: "https://example.test"}
	policy, err := sessionpermission.NewWithVerifiers(profile, nil, consent)
	if err != nil {
		t.Fatal(err)
	}
	tab := &previewTestTab{}
	tab.observedURL = "https://example.test/public/start"
	e := &entry{sessionID: uuid.NewString(), permissionRef: profile.ID, profile: profile, policy: policy, backend: "user_attached", leaseID: "lease", ownerID: "owner", callerID: "run:" + run.String(), grantReceipt: "grant", tabID: "9", consentReceipt: "consent", socketTicketExpiry: time.Now().Add(time.Minute)}
	b := &Broker{profiles: bridgeProfileResolver{profile: profile, authorizer: policy}, caller: bridgeCaller(e.callerID), entries: map[string]*entry{e.sessionID: e}}
	a := NewPaneStreamReceiptAuthority(b)
	ctx := context.Background()
	if len(a.ListBrowserPaneSessions(run, "grant", "shared")) != 0 {
		t.Fatal("listed before pairing")
	}
	e.attachedTab = tab
	list := a.ListBrowserPaneSessions(run, "grant", "shared")
	if len(list) != 1 || list[0]["can_control"] != false {
		t.Fatalf("unexpected candidates %v", list)
	}
	if _, _, err := a.IssueBrowserPaneReceipt(ctx, run, "grant", "shared", e.sessionID, "control"); err == nil {
		t.Fatal("allowed control")
	}
	_, expiry, err := a.IssueBrowserPaneReceipt(ctx, run, "grant", "shared", e.sessionID, "observe")
	if err != nil || !expiry.Equal(e.socketTicketExpiry) {
		t.Fatalf("unbound receipt %v %v", expiry, err)
	}
	frame := b.selectedTabFrame(ctx, e)
	if len(frame) < 8 || int(binary.BigEndian.Uint32(frame))+8 != len(frame) || !bytes.HasSuffix(frame, []byte{255, 216, 255, 217}) {
		t.Fatal("missing or malformed frame")
	}
	consent.calls.Store(0)
	consent.revokeAfterFirst = true
	if b.selectedTabFrame(ctx, e) != nil || consent.calls.Load() != 2 {
		t.Fatal("consent not rechecked after capture")
	}
	tab.revoked.Store(true)
	if len(a.ListBrowserPaneSessions(run, "grant", "shared")) != 0 {
		t.Fatal("listed revoked tab")
	}
}
