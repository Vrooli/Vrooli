package agentaccess

import (
	"bytes"
	"context"
	"encoding/binary"
	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
	"testing"
	"time"
)

type previewTestTab struct {
	snapshotAttachedTab
	actions       []TabAction
	previewSource string
}

func (t *previewTestTab) CurrentURL(context.Context) (string, error) {
	return t.observedURL, nil
}

func (t *previewTestTab) Act(_ context.Context, a TabAction) error {
	t.actions = append(t.actions, a)
	return nil
}

func (t *previewTestTab) Preview(ctx context.Context) (TabObservation, error) {
	return TabObservation{URL: t.observedURL, PreviewSource: t.previewSource, Screenshot: &driver.CaptureScreenshotResponse{Data: tabJPEG(100, 80), MediaType: "image/jpeg", Width: 100, Height: 80, CapturedAt: time.Now().UTC().Format(time.RFC3339Nano)}}, nil
}
func TestAttachedTabPreviewConsentAndPaneBinding(t *testing.T) {
	run := uuid.New()
	profile := sessionpermission.Profile{ID: "shared", ProfileID: "shared", Effect: sessionpermission.EffectAct, Approval: sessionpermission.ApprovalNone, ProfileMode: "user_attached", URLAllow: []string{"https://example.test/public/*"}, View: true, Control: true}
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
	if len(list) != 1 || list[0]["can_control"] != true || list[0]["user_selected"] != true {
		t.Fatalf("unexpected candidates %v", list)
	}
	e.dedicatedAgentTab = true
	if a.ListBrowserPaneSessions(run, "grant", "shared")[0]["user_selected"] != nil {
		t.Fatal("dedicated tab advertised as manually selected")
	}
	e.dedicatedAgentTab = false
	if _, _, err := a.IssueBrowserPaneReceipt(ctx, run, "grant", "shared", e.sessionID, "control"); err != nil {
		t.Fatal(err)
	}
	_, expiry, err := a.IssueBrowserPaneReceipt(ctx, run, "grant", "shared", e.sessionID, "observe")
	if err != nil || !expiry.Equal(e.socketTicketExpiry) {
		t.Fatalf("unbound receipt %v %v", expiry, err)
	}
	frame := b.selectedTabFrame(ctx, e)
	if len(frame) < 8 || int(binary.BigEndian.Uint32(frame))+8 >= len(frame) || !bytes.HasPrefix(frame[4+binary.BigEndian.Uint32(frame):], []byte{255, 216}) || !bytes.HasSuffix(frame, []byte{255, 217}) {
		t.Fatal("missing or malformed frame")
	}
	e.identityToken = "identity"
	e.humanControlUntil = e.socketTicketExpiry
	if err := b.lockEntry(t.Context(), e); err == nil {
		e.opMu.Unlock()
		t.Fatal("agent allowed during human control")
	}
	click := mustJSON(map[string]any{"type": "pointer", "action": "click", "button": "left", "x": 0, "y": 4, "input_id": "tap", "expected_input_source": e.tabInputSource, "expected_viewport_width": 100, "expected_viewport_height": 80})
	current := func() bool { return true }
	ack, err := b.ForwardTabControlInput(e.sessionID, click, current)
	if err != nil || ack.InputID != "tap" || ack.AppliedSequence != 1 || len(tab.actions) != 1 || tab.actions[0].Type != "pointer_click" || tab.actions[0].URL != tab.observedURL {
		t.Fatalf("click failed %v %v", ack, err)
	}
	checks := 0
	if _, err := b.ForwardTabControlInput(e.sessionID, click, func() bool { checks++; return checks == 1 }); err == nil {
		t.Fatal("allowed rotated grant")
	}
	e.tabInputURL = "https://example.test/public/another"
	if _, err := b.ForwardTabControlInput(e.sessionID, click, current); !driver.IsInputSourceChanged(err) {
		t.Fatal("allowed stale frame")
	}
	e.tabInputURL = tab.observedURL
	consent.revoked.Store(true)
	if _, err := b.ForwardTabControlInput(e.sessionID, click, current); err == nil || len(tab.actions) != 1 {
		t.Fatal("allowed revoked consent")
	}
	consent.revoked.Store(false)
	tab.previewSource = "reloaded-document/1600/900"
	if b.selectedTabFrame(ctx, e) == nil {
		t.Fatal("reloaded document preview failed")
	}
	if _, err := b.ForwardTabControlInput(e.sessionID, click, current); !driver.IsInputSourceChanged(err) {
		t.Fatal("same-URL reload accepted stale input")
	}
	navigate := func(dest string) error {
		raw := mustJSON(map[string]any{"type": "navigate", "expected_input_source": e.tabInputSource, "url": dest, "input_id": "go"})
		_, err := b.ForwardTabControlInput(e.sessionID, raw, current)
		return err
	}
	for _, dest := range []string{"javascript:alert(1)", "https://example.test/private", "https://other.test/public/", "https://u:p@example.test/public/"} {
		if navigate(dest) == nil {
			t.Fatal("allowed invalid destination")
		}
	}
	if len(tab.actions) != 1 {
		t.Fatal("rejected navigation reached tab")
	}
	oldSource := e.tabInputSource
	const dest = "https://example.test/public/next"
	if err := navigate(dest); err != nil || len(tab.actions) != 2 || tab.actions[1].URL != dest || tab.actions[1].Type != "navigate" || e.tabInputSource != "" {
		t.Fatalf("navigation failed: %v", err)
	}
	if err := navigate(dest); !driver.IsInputSourceChanged(err) {
		t.Fatal("accepted input before a fresh frame")
	}
	tab.observedURL, tab.previewSource = dest, "next-document/1600/900"
	if b.selectedTabFrame(ctx, e) == nil || e.tabURL != dest || e.tabInputURL != dest || e.tabInputSource == "" || e.tabInputSource == oldSource {
		t.Fatal("navigation did not restore control on a fresh frame")
	}
	for _, operation := range []string{"invalid", "go-back", "go-forward", "reload"} {
		if b.selectedTabFrame(ctx, e) == nil {
			t.Fatal("missing preview")
		}
		raw := mustJSON(map[string]any{"type": "history", "operation": operation, "expected_input_source": e.tabInputSource})
		before := len(tab.actions)
		_, err := b.ForwardTabControlInput(e.sessionID, raw, current)
		if operation == "invalid" {
			if err == nil || len(tab.actions) != before {
				t.Fatal("accepted invalid operation")
			}
			continue
		}
		if err != nil || len(tab.actions) != before+1 || tab.actions[before].Type != "history" || tab.actions[before].Value != operation || e.tabInputSource != "" {
			t.Fatalf("history %s: %v", operation, err)
		}
		if _, err = b.ForwardTabControlInput(e.sessionID, raw, current); !driver.IsInputSourceChanged(err) {
			t.Fatal("accepted replay")
		}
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

type retryPreviewTab struct {
	previewTestTab
	attempts int
}

func (t *retryPreviewTab) Preview(ctx context.Context) (TabObservation, error) {
	t.attempts++
	if t.attempts <= 5 {
		return TabObservation{}, context.DeadlineExceeded
	}
	return t.previewTestTab.Preview(ctx)
}

type retryPreviewViewer struct{ delivered, expired bool }

func (v *retryPreviewViewer) ValidateSessionStreamCookie(string, string) bool {
	return !v.delivered && !v.expired
}
func (v *retryPreviewViewer) HasTabPreviewSubscriber(string, string) bool { return true }
func (v *retryPreviewViewer) ExpireTabPreview(string, string)             { v.expired = true }
func (v *retryPreviewViewer) PauseTabPreview(_, _ string)                 {}
func (v *retryPreviewViewer) BroadcastTabPreview(_, _ string, frame []byte) {
	v.delivered = len(frame) > 0
}

func TestPreviewRecoversAfterFiveFastCaptureMisses(t *testing.T) {
	profile := sessionpermission.Profile{ID: "shared", ProfileID: "shared", Effect: sessionpermission.EffectAct, Approval: sessionpermission.ApprovalNone, ProfileMode: "user_attached", URLAllow: []string{"https://example.test/*"}, View: true, Control: true}
	consent := &exactOriginConsent{origin: "https://example.test"}
	policy, err := sessionpermission.NewWithVerifiers(profile, nil, consent)
	if err != nil {
		t.Fatal(err)
	}
	tab := &retryPreviewTab{}
	tab.observedURL = "https://example.test/public/start"
	e := &entry{sessionID: uuid.NewString(), permissionRef: profile.ID, profile: profile, policy: policy, backend: "user_attached", leaseID: "lease", ownerID: "owner", callerID: "run:" + uuid.NewString(), grantReceipt: "grant", tabID: "9", consentReceipt: "consent", socketTicketExpiry: time.Now().Add(time.Minute), attachedTab: tab}
	b := &Broker{profiles: bridgeProfileResolver{profile: profile, authorizer: policy}, caller: bridgeCaller(e.callerID), entries: map[string]*entry{e.sessionID: e}}
	viewer := &retryPreviewViewer{}
	b.previewSelectedTab(e, viewer, "viewer", time.Now().Add(8*time.Second))
	if !viewer.delivered || viewer.expired || tab.attempts != 6 || !activeTabPreview(e) {
		t.Fatalf("failed to recover after capture burst: viewer=%+v attempts=%d", viewer, tab.attempts)
	}
}

func TestPreviewRecoveryBound(t *testing.T) {
	for _, tc := range []struct {
		misses      int
		elapsed     time.Duration
		captureOnly bool
		delay       time.Duration
		stop        bool
	}{
		{1, time.Second, true, 500 * time.Millisecond, false},
		{5, 2 * time.Second, true, time.Second, false},
		{22, 17 * time.Second, true, 2 * time.Second, false},
		{24, 30 * time.Second, true, 2 * time.Second, true},
		{4, 2 * time.Second, false, 500 * time.Millisecond, true},
		{3, 11 * time.Second, false, 500 * time.Millisecond, true},
	} {
		delay, stop := previewRecovery(tc.misses, tc.elapsed, tc.captureOnly)
		if delay != tc.delay || stop != tc.stop {
			t.Errorf("%+v: delay=%v stop=%t", tc, delay, stop)
		}
	}
}

func TestSharedPointerBindsBothEndsBeforeDispatch(t *testing.T) {
	v := &tabViewport{tabInputSource: "frame", tabInputURL: "https://example.test", tabViewportWidth: 100, tabViewportHeight: 60}
	start, edge, outside := int32(20), int32(0), int32(100)
	in := TabInput{Type: "pointer", Button: "left", Action: "drag", X: &start, Y: &start, X2: &edge, Y2: &edge, Width: 100, Height: 60, Source: "frame"}
	for _, change := range []func(*TabInput){
		func(d *TabInput) { d.X2 = &outside }, func(d *TabInput) { d.Y2 = nil },
		func(d *TabInput) { d.Source = "stale" }, func(d *TabInput) { d.Action = "down" },
		func(d *TabInput) { d.Button = "right" }, func(d *TabInput) { d.Action = "click" },
	} {
		bad := in
		change(&bad)
		if _, err := bad.action(v, nil); err == nil {
			t.Fatalf("unbound gesture was accepted: %+v", bad)
		}
	}
	got, err := in.action(v, nil)
	if err != nil || got.Type != "pointer_drag" || got.X2 == nil || *got.X2 != 0 || got.Y2 == nil || *got.Y2 != 0 {
		t.Fatal(got, err)
	}
}
