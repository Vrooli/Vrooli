package browsertarget

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/browsertargets"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

type fakeTargetService struct {
	target     browsertargets.Target
	frame      *driver.GetFrameResponse
	frameErr   error
	claimErr   error
	releaseErr error
	inputErr   error
	claimToken string
	claims     int
	releases   int
	events     []browsertargets.InputEvent
	openCalls  int
	tree       *driver.AccessibilityTreeResponse
	treeErr    error
	refs       []string
	refErr     error
}

func (f *fakeTargetService) Get(string, uuid.UUID) (browsertargets.Target, error) {
	if f.target.ID == uuid.Nil {
		return browsertargets.Target{}, browsertargets.ErrNotFound
	}
	return f.target, nil
}

func (f *fakeTargetService) Open(context.Context, string, uuid.UUID) (browsertargets.Target, error) {
	f.openCalls++
	return f.target, nil
}

func (f *fakeTargetService) Frame(context.Context, string, uuid.UUID) (*driver.GetFrameResponse, error) {
	if f.frameErr != nil {
		return nil, f.frameErr
	}
	return f.frame, nil
}

func (f *fakeTargetService) AccessibilityTree(context.Context, string, uuid.UUID) (*driver.AccessibilityTreeResponse, error) {
	if f.treeErr != nil {
		return nil, f.treeErr
	}
	return f.tree, nil
}

func (f *fakeTargetService) ActivateSemanticRef(_ context.Context, _ string, _ uuid.UUID, _ string, ref string) error {
	if f.refErr != nil {
		return f.refErr
	}
	f.refs = append(f.refs, ref)
	return nil
}

func (f *fakeTargetService) Claim(context.Context, string, uuid.UUID, string) (browsertargets.Target, error) {
	if f.claimErr != nil {
		return browsertargets.Target{}, f.claimErr
	}
	f.claims++
	if f.claimToken == "" {
		f.claimToken = uuid.NewString()
	}
	target := f.target
	target.LeaseID = f.claimToken
	return target, nil
}

func (f *fakeTargetService) Release(context.Context, string, uuid.UUID, string) error {
	f.releases++
	return f.releaseErr
}

func (f *fakeTargetService) Input(_ context.Context, _ string, _ uuid.UUID, _ string, event browsertargets.InputEvent) (*driver.ForwardInputResponse, error) {
	if f.inputErr != nil {
		return nil, f.inputErr
	}
	f.events = append(f.events, event)
	return &driver.ForwardInputResponse{Status: "applied"}, nil
}

func testFrame(width, height int) *driver.GetFrameResponse {
	raw := []byte{0xff, 0xd8, 0xff, 0xd9}
	return &driver.GetFrameResponse{
		Image: "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(raw),
		Mime:  "image/jpeg", Width: width, Height: height,
		CapturedAt: time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC).Format(time.RFC3339Nano),
	}
}

func readyTarget(id uuid.UUID) browsertargets.Target {
	return browsertargets.Target{ID: id, Name: "fixture browser", Availability: "ready", Driver: "idle", Provider: "managed"}
}

func TestAdapterDescribesManagedBrowserModalities(t *testing.T) {
	id := uuid.New()
	service := &fakeTargetService{target: readyTarget(id)}
	adapter := New(service, "owner", id)
	require.Equal(t, ID, adapter.ID())
	require.Equal(t, DevicePrefix+id.String(), adapter.DeviceID())
	declaration, err := adapter.Describe(context.Background())
	require.NoError(t, err)
	require.Equal(t, strategy.StatusAvailable, declaration.Status)
	require.Equal(t, ID, declaration.StrategyID)
	require.Equal(t, strategy.StatusAvailable, declaration.Capabilities[strategy.CapScreenshot].Status)
	input := declaration.Capabilities[strategy.CapInput]
	require.Equal(t, strategy.StatusAvailable, input.Status)
	require.ElementsMatch(t, []string{"tap", "key", "text", "semantic-target"}, input.InputSteps)
	require.Equal(t, strategy.StatusAvailable, declaration.Capabilities[strategy.CapSemanticTree].Status)
	require.Nil(t, declaration.Capabilities[strategy.CapSemanticTree].ControllerProfile)
	require.NotNil(t, input.KeySupport)
	require.Contains(t, declaration.Tiers, "observer")

	service.target = browsertargets.Target{ID: id, Name: "offline", Availability: "offline"}
	declaration, err = adapter.Describe(context.Background())
	require.NoError(t, err)
	require.Equal(t, strategy.StatusUnavailable, declaration.Status)
	require.Contains(t, declaration.Capabilities[strategy.CapInput].Reason, "offline")
}

func TestAdapterObserveAndStateUseTargetFrame(t *testing.T) {
	id := uuid.New()
	service := &fakeTargetService{target: readyTarget(id), frame: testFrame(800, 600)}
	adapter := New(service, "owner", id)
	frame, err := adapter.Observe(context.Background())
	require.NoError(t, err)
	require.Equal(t, 800, frame.Width)
	require.Equal(t, 600, frame.Height)
	require.Equal(t, "image/jpeg", frame.MediaType)
	require.Equal(t, []byte{0xff, 0xd8, 0xff, 0xd9}, frame.Bytes)
	require.Equal(t, time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC), frame.Timestamp)

	state, err := adapter.ReadState(context.Background())
	require.NoError(t, err)
	require.Equal(t, "on", state.ScreenState)
	require.Equal(t, "unlocked", state.LockState)
	require.Equal(t, 800, state.DisplayWidth)
	require.Equal(t, 600, state.DisplayHeight)

	service.frame = &driver.GetFrameResponse{Image: "data:image/png;base64,AAAA", Width: 10, Height: 10}
	_, err = adapter.Observe(context.Background())
	require.ErrorContains(t, err, "JPEG data URL")
}

func TestAdapterActuatesNormalizedTapTextAndKeyUnderTargetLease(t *testing.T) {
	id := uuid.New()
	service := &fakeTargetService{target: readyTarget(id), frame: testFrame(800, 600)}
	adapter := New(service, "owner", id)
	_, err := adapter.Observe(context.Background())
	require.NoError(t, err)

	require.NoError(t, adapter.Actuate(context.Background(), strategy.Actuation{Pointer: &strategy.PointerEvent{Kind: "tap", Normalized: true, X: 0.25, Y: 0.75}}))
	require.NoError(t, adapter.Actuate(context.Background(), strategy.Actuation{Text: "hello"}))
	require.NoError(t, adapter.Actuate(context.Background(), strategy.Actuation{Key: &strategy.KeyEvent{Kind: "press", Key: "Enter"}}))
	require.Equal(t, 3, service.claims)
	require.Equal(t, 3, service.releases)
	require.Len(t, service.events, 3)
	require.Equal(t, "pointer", service.events[0].Type)
	require.Equal(t, "click", service.events[0].Action)
	require.Equal(t, 200.0, *service.events[0].X)
	require.Equal(t, 450.0, *service.events[0].Y)
	require.Equal(t, "keyboard", service.events[1].Type)
	require.Equal(t, "hello", service.events[1].Text)
	require.Equal(t, "keyboard", service.events[2].Type)
	require.Equal(t, "Enter", service.events[2].Key)

	// Pixel coordinates outside the live viewport are rejected before claim.
	err = adapter.Actuate(context.Background(), strategy.Actuation{Pointer: &strategy.PointerEvent{Kind: "tap", Normalized: true, X: 1, Y: 1}})
	require.ErrorContains(t, err, "outside the current 800x600 frame")
	require.Equal(t, 3, service.claims)
}

func TestAdapterFailsClosedOnClaimInputAndUnsupportedActions(t *testing.T) {
	id := uuid.New()
	service := &fakeTargetService{target: readyTarget(id), frame: testFrame(800, 600), claimErr: browsertargets.ErrClaimed}
	adapter := New(service, "owner", id)
	err := adapter.Actuate(context.Background(), strategy.Actuation{Text: "hello"})
	require.ErrorContains(t, err, "claim managed browser target")
	require.ErrorIs(t, err, browsertargets.ErrClaimed)
	require.Zero(t, service.releases)

	service.claimErr = nil
	service.inputErr = errors.New("driver rejected input")
	err = adapter.Actuate(context.Background(), strategy.Actuation{Text: "hello"})
	require.ErrorContains(t, err, "managed browser target input")
	require.Equal(t, 1, service.releases, "a claimed target must be released after input failure")

	err = adapter.Actuate(context.Background(), strategy.Actuation{Pointer: &strategy.PointerEvent{Kind: "swipe", Normalized: true, X: 0.5, Y: 0.5}})
	require.ErrorContains(t, err, "does not support pointer action")
	err = adapter.Actuate(context.Background(), strategy.Actuation{Action: "scroll-to"})
	require.ErrorContains(t, err, "does not support this actuation")
}

func TestAdapterFailsClosedWhenTargetServiceReturnsInvalidReceipt(t *testing.T) {
	id := uuid.New()
	service := &fakeTargetService{target: readyTarget(id), frame: testFrame(800, 600)}
	adapter := New(service, "owner", id)
	// Missing frame dimensions are read from the target before click mapping.
	require.NoError(t, adapter.Actuate(context.Background(), strategy.Actuation{Pointer: &strategy.PointerEvent{Kind: "tap", Normalized: true, X: 0.5, Y: 0.5}}))
	require.Len(t, service.events, 1)
	require.Equal(t, 400.0, *service.events[0].X)
	require.Equal(t, 300.0, *service.events[0].Y)
	encoded, err := json.Marshal(service.events[0])
	require.NoError(t, err)
	require.Contains(t, string(encoded), `"type":"pointer"`)
}

func TestAdapterObserveSemanticsMapsAccessibilityTreeToSharedSnapshot(t *testing.T) {
	id := uuid.New()
	service := &fakeTargetService{
		target: readyTarget(id), frame: testFrame(800, 600),
		tree: &driver.AccessibilityTreeResponse{Tree: &driver.AccessibilityTree{
			Contract: "bas-accessibility-tree-observation/v1", URL: "https://example.test/", Truncated: false,
			Root: driver.AccessibilityTreeNode{Role: "RootWebArea", Children: []driver.AccessibilityTreeNode{
				{Role: "heading", Name: "Welcome"},
				{Role: "button", Ref: "e12", Name: "Continue", States: []string{"focused"}},
				{Role: "textbox", Ref: "e13", Name: "Email", States: []string{"focused"}},
				{Role: "button", Ref: "e14", Name: "Disabled", States: []string{"disabled"}},
				{Role: "checkbox", Ref: "e15", Name: "Remember me", States: []string{"checked"}},
			}},
		}},
	}
	adapter := New(service, "owner", id)
	snapshot, err := adapter.ObserveSemantics(context.Background())
	require.NoError(t, err)
	require.Equal(t, "browser_accessibility_tree", snapshot.Source)
	require.False(t, snapshot.Truncated)
	require.Len(t, snapshot.Elements, 5)
	button := snapshot.Elements[1]
	require.Equal(t, "Continue", button.Text)
	require.Equal(t, "e12", button.Ref)
	require.True(t, button.Clickable)
	require.True(t, button.Focusable)
	require.True(t, button.Focused)
	require.True(t, button.Enabled)
	require.False(t, button.Editable)
	field := snapshot.Elements[2]
	require.True(t, field.Editable)
	require.Equal(t, "e13", field.Ref)
	require.False(t, snapshot.Elements[3].Enabled)
	require.NotNil(t, snapshot.Elements[4].Checked)
	require.True(t, *snapshot.Elements[4].Checked)
	require.Empty(t, snapshot.Elements[0].Ref, "static headings are observable but not reference-actionable")
}

func TestAdapterActuateSemanticRefUsesTargetLeaseAndFailsClosed(t *testing.T) {
	id := uuid.New()
	service := &fakeTargetService{target: readyTarget(id), frame: testFrame(800, 600)}
	adapter := New(service, "owner", id)
	require.NoError(t, adapter.ActuateSemanticRef(context.Background(), " e12 "))
	require.Equal(t, []string{"e12"}, service.refs)
	require.Equal(t, 1, service.claims)
	require.Equal(t, 1, service.releases)

	err := adapter.ActuateSemanticRef(context.Background(), " ")
	require.ErrorContains(t, err, "semantic reference is required")
	require.Len(t, service.refs, 1)

	service.refErr = errors.New("stale accessibility reference")
	err = adapter.ActuateSemanticRef(context.Background(), "e12")
	require.ErrorContains(t, err, "activate managed browser target semantic reference")
	require.Equal(t, 2, service.releases, "a claimed target must be released after a rejected activation")
}

func TestAdapterBeginControlBatchReusesOneLeaseAcrossActions(t *testing.T) {
	id := uuid.New()
	service := &fakeTargetService{target: readyTarget(id), frame: testFrame(800, 600)}
	adapter := New(service, "owner", id)
	_, err := adapter.Observe(context.Background())
	require.NoError(t, err)

	batchCtx, release, err := adapter.BeginControlBatch(context.Background())
	require.NoError(t, err)
	require.Equal(t, 1, service.claims)
	require.Zero(t, service.releases)
	for i := 0; i < 4; i++ {
		require.NoError(t, adapter.Actuate(batchCtx, strategy.Actuation{Key: &strategy.KeyEvent{Kind: "press", Key: "Tab"}}))
		require.NoError(t, adapter.ActuateSemanticRef(batchCtx, "ref-1"))
	}
	require.Equal(t, 1, service.claims, "a batch reuses its one claimed turn")
	require.Zero(t, service.releases)
	release()
	release()
	require.Equal(t, 1, service.releases, "release runs once at batch end")
	require.Equal(t, []string{"ref-1", "ref-1", "ref-1", "ref-1"}, service.refs)

	// Without a batch lease each operation still claims and releases its turn.
	require.NoError(t, adapter.Actuate(context.Background(), strategy.Actuation{Text: "x"}))
	require.Equal(t, 2, service.claims)
	require.Equal(t, 2, service.releases)

	service.claimErr = browsertargets.ErrClaimed
	_, _, err = adapter.BeginControlBatch(context.Background())
	require.ErrorIs(t, err, browsertargets.ErrClaimed)
}
