package agentaccess

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/browsertargets"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
)

func TestStudioConsentSeparatesOwnersAndExpires(t *testing.T) {
	const origin = "http://127.0.0.1:41981"
	if NewStudioTabs("https://example.org", SelectedTabExtensionOrigin) != nil || NewStudioTabs(origin, "") != nil {
		t.Fatal("accepted a remote broker or unknown extension")
	}
	registry := NewStudioTabs(origin, SelectedTabExtensionOrigin)
	defer registry.Close()
	invite := func(owner string) StudioInvitation {
		t.Helper()
		v, err := registry.Invite(owner)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	old := invite("alex")
	mine := invite("alex")
	other := invite("sam")
	if registry.Resolve("alex", old.ID) != nil || registry.Resolve("sam", mine.ID) != nil || registry.Resolve("", mine.ID) != nil || registry.Resolve("sam", other.ID) == nil {
		t.Fatal("invitation leaked or displaced a different operator")
	}
	if len(registry.Targets("alex")) != 0 {
		t.Fatal("advertised an unconnected tab")
	}
	req := PairTabRequest{PairingCode: old.Code}
	req.Tab.ID = 15
	req.Tab.URL = "https://example.org/demo"
	if _, err := registry.pair(req); err == nil {
		t.Fatal("superseded request accepted")
	}
	req.PairingCode = mine.Code
	for _, address := range []string{"file:///local", "chrome://settings", "https://user:password@example.org/"} {
		req.Tab.URL = address
		if _, err := registry.pair(req); err == nil {
			t.Fatal("accepted a private URL")
		}
	}
	req.Tab.URL = "https://example.org/demo"
	grant, err := registry.pair(req)
	if err != nil || grant.SessionID != mine.ID || !grant.PermissionProfile.View || !grant.PermissionProfile.Control || grant.ExpiresAt.After(time.Now().Add(8*time.Hour)) {
		t.Fatal("incorrect selected tab grant", err)
	}
	if _, err := registry.pair(req); err == nil {
		t.Fatal("pairing code replayed")
	}
	retained := registry.Resolve("alex", mine.ID)
	if retained == nil {
		t.Fatal("paired tab not retained")
	}
	if target := retained.target(); target.Name != "Google Chrome" || target.URL != req.Tab.URL || target.Provider != "chrome" {
		t.Fatalf("unexpected Chrome target identity: %+v", target)
	}
	invite("alex")
	if retained == nil || registry.Resolve("alex", mine.ID) != retained {
		t.Fatal("new invitation ended the previous share")
	}
	if _, err := retained.Claim(""); err == nil {
		t.Fatal("claimed before document approval")
	}
	pending := registry.Resolve("sam", other.ID)
	pending.mu.Lock()
	pending.expires = time.Now().Add(-time.Second)
	pending.mu.Unlock()
	req.PairingCode = other.Code
	if _, err := registry.pair(req); err == nil {
		t.Fatal("expired invitation paired")
	}
	registry.End(retained)
	if registry.Resolve("alex", mine.ID) != nil {
		t.Fatal("revoked share remained addressable")
	}
}

func studioTestTab(t *testing.T) (*StudioTab, *websocket.Conn) {
	t.Helper()
	attached, peer := openTypedTestTab(t, 0)
	socket, ok := attached.(*webSocketTab)
	if !ok {
		t.Fatal("expected a websocket tab")
	}
	return &StudioTab{
		id: uuid.New(), owner: "owner", socket: socket, token: "lease",
		deadline: time.Now().Add(time.Minute), expires: time.Now().Add(time.Hour),
	}, peer
}

// The owner's address bar must keep working immediately after a navigation,
// before the next preview frame re-binds the viewport. Navigation addresses the
// document, so it must not depend on a bound frame; pixel input still must.
func TestStudioCommandNavigatesWithoutABoundFrame(t *testing.T) {
	studio, peer := studioTestTab(t)
	if studio.viewport.tabInputSource != "" || studio.viewport.tabInputURL != "" {
		t.Fatal("expected an unbound viewport")
	}
	type command struct {
		Type   string    `json:"type"`
		ID     string    `json:"request_id"`
		Action TabAction `json:"action"`
	}
	done := make(chan error, 1)
	var address string
	go func() {
		next, err := studio.Command(context.Background(), "lease", TabInput{Type: "navigate", URL: "https://example.test/next"})
		address = next
		done <- err
	}()
	require.NoError(t, peer.SetReadDeadline(time.Now().Add(2*time.Second)))
	var in command
	require.NoError(t, peer.ReadJSON(&in))
	require.Equal(t, "act", in.Type)
	require.Equal(t, "navigate", in.Action.Type)
	require.Equal(t, "https://example.test/next", in.Action.URL)
	require.NoError(t, peer.WriteJSON(map[string]any{"type": "action_complete", "request_id": in.ID}))
	require.NoError(t, <-done)
	require.Equal(t, "https://example.test/next", address)

	// Pixel input still requires a frame that was captured for the document.
	require.ErrorIs(t, studio.Input(context.Background(), "lease", TabInput{
		Type: "pointer", Action: "click", Button: "left", X: i32(10), Y: i32(10), Width: 390, Height: 844,
	}), browsertargets.ErrViewportChanged)
}

func i32(value int32) *int32 { return &value }

func TestStudioTabNavigationMenuAndStaleTraversal(t *testing.T) {
	studio, peer := studioTestTab(t)
	ctx := context.Background()
	_, err := studio.NavigationHistory(ctx, "expired")
	require.ErrorIs(t, err, browsertargets.ErrLease)
	done := make(chan error, 1)
	var menu *driver.NavigationHistory
	go func() {
		var readErr error
		menu, readErr = studio.NavigationHistory(ctx, "lease")
		done <- readErr
	}()
	var in struct {
		ID     string    `json:"request_id"`
		Action TabAction `json:"action"`
	}
	require.NoError(t, peer.SetReadDeadline(time.Now().Add(2*time.Second)))
	require.NoError(t, peer.ReadJSON(&in))
	require.Equal(t, "navigation-history", in.Action.Type)
	expected := &driver.NavigationHistory{CurrentIndex: 1, Entries: []driver.NavigationEntry{
		{ID: "9/13/11", URL: "https://example.test/old", Title: "Older"},
		{ID: "9/13/13", URL: "https://example.test/current"},
	}}
	require.NoError(t, peer.WriteJSON(bridgeMessage{Type: "action_complete", RequestID: in.ID, History: expected}))
	require.NoError(t, <-done)
	require.Equal(t, expected, menu)
	go func() {
		_, err := studio.Command(ctx, "lease", TabInput{Type: "history", Operation: "traverse", EntryID: menu.Entries[0].ID})
		done <- err
	}()
	require.NoError(t, peer.ReadJSON(&in))
	require.Equal(t, "9/13/11", in.Action.EntryID)
	require.NoError(t, peer.WriteJSON(bridgeMessage{Type: "denied", RequestID: in.ID, Reason: "navigation_unavailable"}))
	require.ErrorIs(t, <-done, driver.ErrNavigationUnavailable)
}

func TestStudioHistoryRecognizesLegacyExtensionReplies(t *testing.T) {
	studio, peer := studioTestTab(t)
	require.NoError(t, peer.SetReadDeadline(time.Now().Add(2*time.Second)))
	for _, reason := range []string{"unsupported_action", "invalid_preview_input"} {
		done := make(chan error, 1)
		go func() {
			if reason == "unsupported_action" {
				_, err := studio.NavigationHistory(context.Background(), "lease")
				done <- err
				return
			}
			_, err := studio.Command(context.Background(), "lease", TabInput{Type: "history", Operation: "go-back"})
			done <- err
		}()
		var in struct {
			ID string `json:"request_id"`
		}
		require.NoError(t, peer.ReadJSON(&in))
		require.NoError(t, peer.WriteJSON(bridgeMessage{Type: "denied", RequestID: in.ID, Reason: reason}))
		require.ErrorIs(t, <-done, browsertargets.ErrHistoryExtension)
	}
}
