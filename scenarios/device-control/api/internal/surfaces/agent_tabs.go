package surfaces

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/vrooli/api-core/surfaceactivity"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/agentaccess"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/browsertargets"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
)

// AgentTabs projects live selected-tab broker sessions into Device Control's
// single surface inventory for their human owner. There is no second session
// registry: the broker remains the owner of pairing, consent and lifecycle.
type AgentTabs interface {
	SubscribeOperatorTabActivity(owner, id string) (*surfaceactivity.Subscription, time.Time, error)
	ListOperatorTabs(owner string) []agentaccess.OperatorTab
	OperatorTab(owner, id string) (agentaccess.OperatorTab, bool)
	OperatorTabFrame(ctx context.Context, owner, id string) (agentaccess.OperatorTabFrame, error)
	ClaimOperatorTab(owner, id, token string) (agentaccess.OperatorTab, error)
	ReleaseOperatorTab(owner, id, token string) error
	TakeOperatorTab(owner, id, expectedControlID string) (agentaccess.OperatorTab, error)
	OperatorTabInput(ctx context.Context, owner, id, token string, in agentaccess.TabInput) error
	NavigateOperatorTab(ctx context.Context, owner, id, token, address string, operation driver.HistoryNavigation, entryID string) (string, error)
	OperatorNavigationHistory(ctx context.Context, owner, id, token string) (*driver.NavigationHistory, error)
	CloseOperatorTab(ctx context.Context, owner, id string) error
}

func agentTabView(t agentaccess.OperatorTab) Surface {
	availability := "offline"
	if t.Ready {
		availability = "ready"
	}
	driverName := "idle"
	if t.HumanControl {
		driverName = "human"
	} else if t.RunID != "" {
		driverName = "agent"
	}
	capabilities := []string{"private-view", "frame", "frame-revision", "close"}
	if t.Ready && t.CanControl {
		capabilities = append(capabilities, "input", "pointer", "keyboard", "wheel", "atomic-pointer", "navigate", "history")
	}
	controlID := ""
	if t.CanControl && (driverName == "agent" || t.HumanControl) {
		controlID = t.ControlID
	}
	v := Surface{
		DeviceTarget: control.DeviceTarget{
			ID: t.SessionID, Kind: "browser", Name: "Google Chrome", Availability: availability, Driver: driverName,
			ControlID: controlID, AgentRunID: t.RunID,
			CanObserve: t.Ready, CanControl: t.Ready && t.CanControl,
		},
		Provider: "chrome", Capabilities: capabilities, SnapshotIntervalMS: 35, URL: t.URL,
		DedicatedTab: t.Dedicated,
	}
	if driverName == "agent" && controlID != "" && t.CanControl {
		v.handoff()
	}
	return v
}

func (s *service) listAgentTabs(owner string) []Surface {
	if s.agentTabs == nil {
		return nil
	}
	tabs := s.agentTabs.ListOperatorTabs(owner)
	surfaces := make([]Surface, 0, len(tabs))
	for _, tab := range tabs {
		surfaces = append(surfaces, agentTabView(tab))
	}
	return surfaces
}

func (s *service) agentTabState(q request) (Surface, error) {
	tab, ok := s.agentTabs.OperatorTab(q.owner, q.id)
	if !ok {
		return Surface{}, browsertargets.ErrNotFound
	}
	return agentTabView(tab), nil
}

func (s *service) agentTabClaim(q request) (Surface, error) {
	tab, err := s.agentTabs.ClaimOperatorTab(q.owner, q.id, q.token)
	if err != nil {
		return Surface{}, err
	}
	v := agentTabView(tab)
	v.LeaseID = tab.LeaseID
	if !tab.LeaseExpires.IsZero() {
		expires := tab.LeaseExpires
		v.LeaseExpires = &expires
	}
	return v, nil
}

func (s *service) agentTabTake(q request, controlID string) (Surface, error) {
	tab, err := s.agentTabs.TakeOperatorTab(q.owner, q.id, controlID)
	if err != nil {
		return Surface{}, err
	}
	v := agentTabView(tab)
	v.LeaseID = tab.LeaseID
	if !tab.LeaseExpires.IsZero() {
		expires := tab.LeaseExpires
		v.LeaseExpires = &expires
	}
	return v, nil
}

func (s *service) agentTabFrame(w http.ResponseWriter, q request) (any, error) {
	frame, err := s.agentTabs.OperatorTabFrame(q.Context(), q.owner, q.id)
	if err != nil {
		return nil, err
	}
	if frame.Revision != "" {
		w.Header().Set("X-Surface-Frame-Revision", frame.Revision)
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("X-Surface-Frame-Width", strconv.Itoa(frame.Width))
	w.Header().Set("X-Surface-Frame-Height", strconv.Itoa(frame.Height))
	_, _ = w.Write(frame.JPEG)
	return nil, nil
}

func (s *service) agentTabNavigate(q request, address string, operation driver.HistoryNavigation, entryID string) (any, error) {
	if q.token == "" {
		return nil, browsertargets.ErrLease
	}
	current, err := s.agentTabs.NavigateOperatorTab(q.Context(), q.owner, q.id, q.token, address, operation, entryID)
	if err != nil {
		return nil, err
	}
	return map[string]string{"url": current}, nil
}
