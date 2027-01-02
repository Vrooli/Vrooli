package config_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/scheduletest"
	"tunnel-manager/internal/config"
	"tunnel-manager/internal/manifest"
)

func TestDesktopConnectorRequiresSafeGrant(t *testing.T) {
	var starts atomic.Int32
	runtime := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/managed-connector" || r.Header.Get("Authorization") != "Bearer fixture" {
			http.Error(w, "unauthorized", 401)
			return
		}
		if r.Method == http.MethodPost {
			starts.Add(1)
		}
		port := 0
		if starts.Load() > 0 {
			port = 30242
		}
		fmt.Fprintf(w, `{"port":%d}`, port)
	}))
	defer runtime.Close()
	token := filepath.Join(t.TempDir(), "auth")
	require.NoError(t, os.WriteFile(token, []byte("fixture"), 0600))
	t.Setenv("VROOLI_DESKTOP_MODE", "true")
	t.Setenv("VROOLI_AUTH_LOCAL_TOKEN_FILE", token)
	t.Setenv("VROOLI_RUNTIME_URL", runtime.URL)
	tunnel := &tunnelNow{fakeIngress{live: []config.IngressRule{{Hostname: oldHost, Service: "http://localhost:1"}, {Service: "http_status:404"}}}}
	svc := config.NewService(config.Deps{
		Repo:      &fakeRepo{cfg: config.TunnelConfig{Mode: config.ModeRemote}},
		Routes:    &fakeRoutes{routes: []manifest.Route{route("new", 22222, true)}},
		Scenarios: fakeScenarioResolver{ports: map[string]int{"new": 22222}},
		Ingress:   tunnel, Ledger: newFakeLedger(), DNS: &fakeDNS{}, DNSLedger: newFakeDNSLedger(), Clock: scheduletest.New(time.Now()),
	})
	g := &guard{tunnel: tunnel}
	svc.(config.Guarded).SetAccessGuard(g)
	ctx := t.Context()
	require.ErrorContains(t, svc.ApplyGrant(ctx, newHost, "new", true), "dedicated empty tunnel")
	require.Equal(t, []string{oldHost}, tunnel.hosts())
	tunnel.live = tunnel.live[1:]
	g.refuse = func(int, string) string { return "unsafe" }
	require.Error(t, svc.ApplyGrant(ctx, newHost, "new", true))
	require.Zero(t, starts.Load())
	require.Zero(t, tunnel.pushN)
	g.refuse = nil
	require.NoError(t, svc.ApplyGrant(ctx, newHost, "new", true))
	require.Equal(t, int32(1), starts.Load())
	got, err := svc.GetConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1:30242", got.PromEndpoint)
	runtime.Close()
	require.NoError(t, svc.ApplyGrant(ctx, newHost, "new", false))
	require.Empty(t, tunnel.hosts())
}
