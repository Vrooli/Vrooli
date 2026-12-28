package browser

import (
	"context"
	"math"

	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/agentaccess"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/browsertargets"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
)

// chromeSharing adapts the owner-driven Studio tab lease to the browser target
// contract. Web Console relays the one-time pairing code to the extension; the
// extension pairs the exact tab the owner picked and Device Control owns the
// resulting lease. No agent run and no extra permission are involved, and the
// tab is presented to Web Console exactly like any other browser target.
type chromeSharing struct {
	tabs *agentaccess.StudioTabs
}

func (c chromeSharing) Invite(owner string) (browsertargets.ChromeInvite, error) {
	invite, err := c.tabs.Invite(owner)
	if err != nil {
		return browsertargets.ChromeInvite{}, err
	}
	return browsertargets.ChromeInvite{ID: invite.ID, Origin: invite.Origin, Code: invite.Code, Expires: invite.Expires}, nil
}

func (c chromeSharing) List(owner string) []browsertargets.Target {
	return c.tabs.Targets(owner)
}

// State reports the owner's tab even while it is still connecting, so the pane
// can show a named offline target instead of a missing one.
func (c chromeSharing) State(owner, id string) (browsertargets.Target, bool) {
	tab := c.tabs.Resolve(owner, id)
	if tab == nil {
		return browsertargets.Target{}, false
	}
	target, ready := tab.State()
	if !ready {
		// The tab is named before Chrome finishes connecting, but it is not
		// watchable yet.
		target.Availability = "offline"
	}
	return target, true
}

func (c chromeSharing) Frame(ctx context.Context, owner, id string) (browsertargets.ChromeFrame, error) {
	tab := c.tabs.Resolve(owner, id)
	if tab == nil {
		return browsertargets.ChromeFrame{}, browsertargets.ErrNotFound
	}
	frame, err := tab.Frame(ctx)
	if err != nil {
		return browsertargets.ChromeFrame{}, err
	}
	return browsertargets.ChromeFrame{JPEG: frame.JPEG, Width: frame.Width, Height: frame.Height, Revision: frame.Revision}, nil
}

func (c chromeSharing) Claim(owner, id, token string) (browsertargets.Target, error) {
	tab := c.tabs.Resolve(owner, id)
	if tab == nil {
		return browsertargets.Target{}, browsertargets.ErrNotFound
	}
	return tab.Claim(token)
}

func (c chromeSharing) Release(owner, id, token string) error {
	tab := c.tabs.Resolve(owner, id)
	if tab == nil {
		return browsertargets.ErrNotFound
	}
	return tab.Release(token)
}

func (c chromeSharing) Input(ctx context.Context, owner, id, token string, event browsertargets.InputEvent) error {
	tab := c.tabs.Resolve(owner, id)
	if tab == nil {
		return browsertargets.ErrNotFound
	}
	return tab.Input(ctx, token, tabInputFromEvent(event))
}

func (c chromeSharing) NavigationHistory(ctx context.Context, owner, id, token string) (*driver.NavigationHistory, error) {
	tab := c.tabs.Resolve(owner, id)
	if tab == nil {
		return nil, browsertargets.ErrNotFound
	}
	return tab.NavigationHistory(ctx, token)
}

func (c chromeSharing) Navigate(ctx context.Context, owner, id, token string, destination browsertargets.NavigationRequest) (string, error) {
	tab := c.tabs.Resolve(owner, id)
	if tab == nil {
		return "", browsertargets.ErrNotFound
	}
	in := agentaccess.TabInput{Type: "navigate", URL: destination.URL}
	if destination.Operation != "" {
		in.Type, in.Operation, in.EntryID = "history", string(destination.Operation), destination.EntryID
	}
	return tab.Command(ctx, token, in)
}

// tabInputFromEvent maps the browser pane's pointer/wheel/keyboard event to the
// selected-tab input contract. The revision is filled in by the tab from the
// last captured frame.
func tabInputFromEvent(event browsertargets.InputEvent) agentaccess.TabInput {
	in := agentaccess.TabInput{Type: event.Type, Action: event.Action, Button: event.Button, Key: event.Key, Text: event.Text, Modifiers: event.Modifiers, ID: event.ID}
	if event.ClickCount != nil {
		in.ClickCount = *event.ClickCount
	}
	in.X, in.Y = pixelPoint(event.X), pixelPoint(event.Y)
	in.X2, in.Y2 = pixelPoint(event.X2), pixelPoint(event.Y2)
	if event.DeltaX != nil {
		in.DX = int32(math.Floor(*event.DeltaX))
	}
	if event.DeltaY != nil {
		in.DY = int32(math.Floor(*event.DeltaY))
	}
	if event.ExpectedViewportWidth != nil {
		in.Width = *event.ExpectedViewportWidth
	}
	if event.ExpectedViewportHeight != nil {
		in.Height = *event.ExpectedViewportHeight
	}
	return in
}

func pixelPoint(value *float64) *int32 {
	if value == nil {
		return nil
	}
	point := int32(math.Floor(*value))
	return &point
}
