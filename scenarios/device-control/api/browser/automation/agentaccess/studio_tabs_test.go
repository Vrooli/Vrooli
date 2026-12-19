package agentaccess

import (
	"testing"
	"time"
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
