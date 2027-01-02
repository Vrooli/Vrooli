package agentaccess

import (
	"context"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/browsertargets"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
)

// Only the human controller can request this tab's navigation menu. This is
// separate from an agent's permission to read or export browsing history.
func (t *webSocketTab) navigationHistory(ctx context.Context, expected string, allowed func(string) bool) (*driver.NavigationHistory, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	msg, err := t.performAction(ctx, TabAction{Type: "navigation-history", URL: expected}, false)
	if msg.Type == "denied" && msg.Reason == "unsupported_action" {
		return nil, browsertargets.ErrHistoryExtension
	}
	if err != nil {
		return nil, err
	}
	h := msg.History
	if h == nil || h.CurrentIndex < 0 || h.CurrentIndex >= len(h.Entries) || len(h.Entries) > 101 {
		return nil, driver.ErrNavigationUnavailable
	}
	if expected != "" && h.Entries[h.CurrentIndex].URL != expected {
		return nil, browsertargets.ErrViewportChanged
	}
	for _, entry := range h.Entries {
		if entry.ID == "" || len(entry.ID) > 128 || !allowed(entry.URL) {
			return nil, sessionpermission.ErrDenied
		}
	}
	return h, nil
}

func (t *StudioTab) NavigationHistory(ctx context.Context, token string) (*driver.NavigationHistory, error) {
	t.wire.Lock()
	defer t.wire.Unlock()
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.ready() || !t.holds(token) {
		return nil, browsertargets.ErrLease
	}
	ctx, cancel := context.WithDeadline(ctx, t.deadline)
	defer cancel()
	return t.socket.navigationHistory(ctx, "", studioURL)
}

func (b *Broker) OperatorNavigationHistory(ctx context.Context, owner, id, token string) (*driver.NavigationHistory, error) {
	var result *driver.NavigationHistory
	err := b.withOperatorNavigation(owner, id, token, func(e *entry) error {
		socket, ok := e.attachedTab.(*webSocketTab)
		if !ok || !e.profile.AllowsURL(e.tabInputURL) {
			return sessionpermission.ErrDenied
		}
		ctx, cancel := context.WithDeadline(WithBrowserAgentCredentials(ctx, e.identityToken, e.grantReceipt), e.operatorControlUntil)
		defer cancel()
		if err := b.authorize(ctx, e, sessionpermission.ActionRequest{Kind: "navigate", CurrentURL: e.tabInputURL, TargetURL: e.tabInputURL}); err != nil {
			return err
		}
		var err error
		result, err = socket.navigationHistory(ctx, e.tabInputURL, e.profile.AllowsURL)
		return err
	})
	return result, err
}
