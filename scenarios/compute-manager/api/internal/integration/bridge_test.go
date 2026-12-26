package integration

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestBridgeRefusesMissingOwnerUnsafeOriginsAndRedirect(t *testing.T) {
	ctx := context.Background()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			t.Error("followed a redirect")
			return
		}
		if r.Header.Get("Authorization") != "Bearer fixture-owner" {
			t.Error("unverified owner")
		}
		calls.Add(1)
		http.Redirect(w, r, "/redirect", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	at := server.URL
	client := &BridgeClient{Address: func(context.Context) (string, error) { return at, nil }, Client: server.Client()}
	if _, err := client.FirstBoot(ctx); err == nil || calls.Load() != 0 {
		t.Fatal("missing owner contacted Bridge")
	}
	var resolutions atomic.Int32
	client.Authorization = func(context.Context) (string, error) { resolutions.Add(1); return "Bearer fixture-owner", nil }
	for _, origin := range []string{"http://bridge.invalid", server.URL + "?query=1", server.URL + "/extra", "https://user@bridge.invalid", ""} {
		at = origin
		if _, err := client.FirstBoot(ctx); err == nil || resolutions.Load() != 0 {
			t.Fatalf("resolved owner for unsafe origin %q", origin)
		}
	}
	at = server.URL
	if _, err := client.StartOnboarding(ctx, "192.0.2.3", "root", "machine"); err == nil || calls.Load() != 1 || resolutions.Load() != 1 {
		t.Fatal("expected exactly one authorized request")
	}
}
