package agentaccess

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/browsertargets"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"
)

type operatorTestCaller string

func (c operatorTestCaller) BrowserCallerID(context.Context) (string, error) { return string(c), nil }

type operatorPreviewTab struct {
	mu          sync.Mutex
	url         string
	revoked     atomic.Bool
	closedTab   atomic.Bool
	actions     []TabAction
	previewRead atomic.Int64
}

func (t *operatorPreviewTab) CurrentURL(context.Context) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.url, nil
}

func (t *operatorPreviewTab) Observe(context.Context) (TabObservation, error) {
	return t.Preview(context.Background())
}

func (t *operatorPreviewTab) Preview(context.Context) (TabObservation, error) {
	t.previewRead.Add(1)
	t.mu.Lock()
	url := t.url
	t.mu.Unlock()
	return TabObservation{
		PreviewSource: "doc-1/4/3",
		URL:           url,
		Title:         "Example",
		Screenshot: &driver.CaptureScreenshotResponse{
			Data: tabJPEG(4, 3), MediaType: "image/jpeg", Width: 4, Height: 3,
			CapturedAt: time.Now().UTC().Format(time.RFC3339Nano),
		},
	}, nil
}

func (t *operatorPreviewTab) Act(_ context.Context, action TabAction) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.actions = append(t.actions, action)
	if action.Type == "navigate" {
		t.url = action.URL
	}
	return nil
}

func (*operatorPreviewTab) ExtensionInventory(context.Context) (AttachedExtensionInventory, error) {
	return AttachedExtensionInventory{}, nil
}
func (*operatorPreviewTab) Handoff(context.Context) error { return nil }
func (t *operatorPreviewTab) Close() error                { t.revoked.Store(true); return nil }
func (t *operatorPreviewTab) CloseTab() error {
	t.closedTab.Store(true)
	t.revoked.Store(true)
	return nil
}
func (*operatorPreviewTab) Done() <-chan struct{} { return nil }
func (t *operatorPreviewTab) Revoked() bool       { return t.revoked.Load() }

func newOperatorTabBroker(t *testing.T) (*Broker, *entry, *operatorPreviewTab) {
	t.Helper()
	profile := sessionpermission.Profile{
		ID: "operator-tab-profile", ProfileMode: "user_attached", Effect: sessionpermission.EffectAct,
		Approval: sessionpermission.ApprovalNone, View: true, Control: true,
		URLAllow: []string{"https://example.test/*"},
	}
	policy, err := sessionpermission.NewWithVerifiers(profile, nil, allowSelectedTabConsent{})
	if err != nil {
		t.Fatal(err)
	}
	tab := &operatorPreviewTab{url: "https://example.test/start"}
	runID := uuid.NewString()
	e := &entry{
		sessionID: uuid.NewString(), permissionRef: profile.ID, profile: profile, policy: policy,
		backend: string(sessionpermission.BackendUserAttached), leaseID: uuid.NewString(), ownerID: uuid.NewString(),
		callerID: "run:" + runID, runID: runID, ownerKey: operator.SubjectKey("alice"),
		grantReceipt: "grant-1", identityToken: "signed-token", openedAt: time.Now(),
		tabID: "7", tabURL: tab.url, tabTitle: "Start", consentReceipt: "consent-1",
		socketTicketExpiry: time.Now().Add(time.Hour), attachedTab: tab,
		operatorControlID: uuid.NewString(),
	}
	b := &Broker{
		profiles: bridgeProfileResolver{profile: profile, authorizer: policy},
		caller:   operatorTestCaller(e.callerID), bridge: WebSocketSelectedTabBridge{},
		evidence: bridgeNoopEvidence{}, tabConsentIssuer: &bridgeConsentRevoker{},
		entries: map[string]*entry{e.sessionID: e},
	}
	return b, e, tab
}

func TestOperatorTabsProjectOnlyOwnedLiveSelectedTabs(t *testing.T) {
	b, e, _ := newOperatorTabBroker(t)
	owner := operator.SubjectKey("alice")
	tabs := b.ListOperatorTabs(owner)
	if len(tabs) != 1 || tabs[0].SessionID != e.sessionID || !tabs[0].Ready || !tabs[0].CanControl || tabs[0].LeaseID != "" {
		t.Fatalf("owned live tabs = %#v", tabs)
	}
	if got := b.ListOperatorTabs(operator.SubjectKey("bob")); len(got) != 0 {
		t.Fatalf("other owner saw tabs: %#v", got)
	}
	if _, ok := b.OperatorTab(operator.SubjectKey("bob"), e.sessionID); ok {
		t.Fatal("other owner resolved the tab")
	}
	if _, err := b.OperatorTabFrame(context.Background(), operator.SubjectKey("bob"), e.sessionID); !errors.Is(err, browsertargets.ErrNotFound) {
		t.Fatalf("other owner frame error = %v", err)
	}
}

func TestOperatorTabViewClaimInputNavigateAndRelease(t *testing.T) {
	b, e, tab := newOperatorTabBroker(t)
	owner := operator.SubjectKey("alice")
	ctx := context.Background()

	frame, err := b.OperatorTabFrame(ctx, owner, e.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(frame.JPEG) == 0 || frame.Width != 4 || frame.Height != 3 || frame.Revision == "" || frame.URL != e.tabURL {
		t.Fatalf("frame = %#v", frame)
	}

	x, y := int32(1), int32(2)
	state, ok := b.OperatorTab(owner, e.sessionID)
	if !ok || !state.CanControl || state.ControlID == "" || state.HumanControl {
		t.Fatalf("agent state = %#v ok=%v", state, ok)
	}
	claimed, err := b.ClaimOperatorTab(owner, e.sessionID, "")
	if err != nil || claimed.LeaseID == "" || !claimed.HumanControl {
		t.Fatalf("claim = %#v, %v", claimed, err)
	}
	// A second viewer cannot steal the active control lease.
	if _, err := b.ClaimOperatorTab(owner, e.sessionID, ""); !errors.Is(err, browsertargets.ErrClaimed) {
		t.Fatalf("second claim error = %v", err)
	}
	renewed, err := b.ClaimOperatorTab(owner, e.sessionID, claimed.LeaseID)
	if err != nil || renewed.LeaseID != claimed.LeaseID || renewed.ControlID != claimed.ControlID {
		t.Fatalf("renew = %#v, %v", renewed, err)
	}
	if err := b.ReleaseOperatorTab(owner, e.sessionID, "wrong-token"); !errors.Is(err, browsertargets.ErrLease) {
		t.Fatalf("wrong release error = %v", err)
	}
	if err := b.ReleaseOperatorTab(owner, e.sessionID, claimed.LeaseID); err != nil {
		t.Fatalf("release: %v", err)
	}
	if err := b.OperatorTabInput(ctx, owner, e.sessionID, claimed.LeaseID, TabInput{
		Source: frame.Revision, Type: "pointer", Action: "click", Button: "left", X: &x, Y: &y, Width: 4, Height: 3,
	}); !errors.Is(err, browsertargets.ErrLease) {
		t.Fatalf("input after release error = %v", err)
	}
	state, ok = b.OperatorTab(owner, e.sessionID)
	if !ok || state.HumanControl || state.ControlID == "" {
		t.Fatalf("state after release = %#v ok=%v", state, ok)
	}
	if _, err := b.TakeOperatorTab(owner, e.sessionID, "stale-control-id"); !errors.Is(err, browsertargets.ErrLease) {
		t.Fatalf("stale take error = %v", err)
	}
	taken, err := b.TakeOperatorTab(owner, e.sessionID, state.ControlID)
	if err != nil {
		t.Fatalf("take: %v", err)
	}
	if taken.LeaseID == "" || !taken.HumanControl || taken.ControlID == "" {
		t.Fatalf("taken = %#v", taken)
	}
	lease := taken.LeaseID
	if err := b.OperatorTabInput(ctx, owner, e.sessionID, lease, TabInput{
		Source: frame.Revision, Type: "pointer", Action: "click", Button: "left", X: &x, Y: &y, Width: 4, Height: 3, ID: "input-1",
	}); err != nil {
		t.Fatalf("input: %v", err)
	}
	tab.mu.Lock()
	if len(tab.actions) != 1 || tab.actions[0].Type != "pointer_click" {
		t.Fatalf("actions = %#v", tab.actions)
	}
	tab.mu.Unlock()

	address, err := b.NavigateOperatorTab(ctx, owner, e.sessionID, lease, "https://example.test/next", "", "")
	if err != nil || address != "https://example.test/next" {
		t.Fatalf("navigate = %q, %v", address, err)
	}
	if _, err := b.NavigateOperatorTab(ctx, owner, e.sessionID, lease, "https://outside.test/", "", ""); !errors.Is(err, sessionpermission.ErrDenied) {
		t.Fatalf("out-of-scope navigate error = %v", err)
	}
	if err := b.ReleaseOperatorTab(owner, e.sessionID, lease); err != nil {
		t.Fatalf("release: %v", err)
	}
	if err := b.OperatorTabInput(ctx, owner, e.sessionID, lease, TabInput{
		Source: frame.Revision, Type: "pointer", Action: "click", Button: "left", X: &x, Y: &y, Width: 4, Height: 3,
	}); !errors.Is(err, browsertargets.ErrLease) {
		t.Fatalf("input after release error = %v", err)
	}
}

func TestOperatorTabExpiresWithRunCredential(t *testing.T) {
	b, e, _ := newOperatorTabBroker(t)
	owner := operator.SubjectKey("alice")
	e.tokenExpiresAt = time.Now().Add(-time.Second)
	if _, ok := b.OperatorTab(owner, e.sessionID); ok {
		t.Fatal("session outlived its run credential")
	}
	if got := b.ListOperatorTabs(owner); len(got) != 0 {
		t.Fatalf("expired session listed: %#v", got)
	}
}

func TestPaneDiscoveryHidesExpiredRunCredential(t *testing.T) {
	b, e, _ := newOperatorTabBroker(t)
	e.profile.ProfileID = e.permissionRef
	e.tokenExpiresAt = time.Now().Add(-time.Second)
	runID := uuid.MustParse(e.runID)
	authority := NewPaneStreamReceiptAuthority(b)
	if sessions := authority.ListBrowserPaneSessions(runID, e.grantReceipt, e.permissionRef); len(sessions) != 0 {
		t.Fatalf("expired session remained discoverable: %#v", sessions)
	}
	if _, err := b.get(e.sessionID); !errors.Is(err, ErrSessionNotOwned) {
		t.Fatalf("expired entry still resolved: %v", err)
	}
}

func TestOperatorTabCloseRevokesOwnTabWithoutAgentCaller(t *testing.T) {
	b, e, tab := newOperatorTabBroker(t)
	owner := operator.SubjectKey("alice")
	if _, err := b.ClaimOperatorTab(owner, e.sessionID, ""); err != nil {
		t.Fatal(err)
	}
	if err := b.CloseOperatorTab(context.Background(), owner, e.sessionID); err != nil {
		t.Fatalf("close: %v", err)
	}
	if !tab.revoked.Load() {
		t.Fatal("operator close did not stop the Chrome tab share")
	}
	if _, ok := b.OperatorTab(owner, e.sessionID); ok {
		t.Fatal("closed tab remained in operator inventory")
	}
	if got := b.ListOperatorTabs(owner); len(got) != 0 {
		t.Fatalf("closed tab still listed: %#v", got)
	}
	if err := b.CloseOperatorTab(context.Background(), operator.SubjectKey("bob"), e.sessionID); !errors.Is(err, browsertargets.ErrNotFound) {
		t.Fatalf("other owner close error = %v", err)
	}
}

func TestOperatorCloseDedicatedAgentTabClosesBrowserTab(t *testing.T) {
	b, e, tab := newOperatorTabBroker(t)
	e.dedicatedAgentTab = true
	owner := operator.SubjectKey("alice")
	if err := b.CloseOperatorTab(context.Background(), owner, e.sessionID); err != nil {
		t.Fatalf("close dedicated tab: %v", err)
	}
	if !tab.closedTab.Load() || !tab.revoked.Load() {
		t.Fatalf("dedicated agent close did not close Chrome tab: closed=%t revoked=%t", tab.closedTab.Load(), tab.revoked.Load())
	}
}
