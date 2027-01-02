package main

import (
	"context"
	"encoding/json"
	"fmt"
	config "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/config/config_v1connect"
	exposurev1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/exposure"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	exposure "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/exposure/exposure_v1connect"
	routes "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/routes/routes_v1connect"
)

// A fresh process prevents development port caches from masking a missing
// desktop peer or contaminating discovery for later tests.
func TestPhoneDesktopDiscovery(t *testing.T) {
	if os.Getenv("TEST_PHONE_DESKTOP_CHILD") != "1" {
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(exe, "-test.run=^TestPhoneDesktopDiscovery$")
		cmd.Env = []string{"TEST_PHONE_DESKTOP_CHILD=1", "VROOLI_DESKTOP_MODE=true", "PATH=" + t.TempDir(), "HOME=" + t.TempDir(), "TMPDIR=" + t.TempDir(), "SystemRoot=" + os.Getenv("SystemRoot"), "TEMP=" + t.TempDir()}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return
	}
	broker := &phoneBroker{protected: true}
	mux := http.NewServeMux()
	mux.Handle(routes.RoutesServiceListRoutesProcedure, connect.NewUnaryHandler(routes.RoutesServiceListRoutesProcedure, broker.ListRoutes))
	mux.Handle(routes.RoutesServiceCreateRouteProcedure, connect.NewUnaryHandler(routes.RoutesServiceCreateRouteProcedure, broker.CreateRoute))
	mux.Handle(exposure.ExposureServiceIsExposedProcedure, connect.NewUnaryHandler(exposure.ExposureServiceIsExposedProcedure, broker.IsExposed))
	mux.Handle(exposure.ExposureServiceListLeasesProcedure, connect.NewUnaryHandler(exposure.ExposureServiceListLeasesProcedure, broker.ListLeases))
	mux.Handle(config.ConfigServiceGetAuthenticationBindingProcedure, connect.NewUnaryHandler(config.ConfigServiceGetAuthenticationBindingProcedure, broker.GetAuthenticationBinding))
	mux.Handle(exposure.ExposureServiceListExposuresProcedure, connect.NewUnaryHandler(exposure.ExposureServiceListExposuresProcedure, func(context.Context, *connect.Request[exposurev1.ListExposuresRequest]) (*connect.Response[exposurev1.ListExposuresResponse], error) {
		return connect.NewResponse(&exposurev1.ListExposuresResponse{Exposures: []*exposurev1.Exposure{
			{Scenario: "web-console", PublicUrl: "https://stale.example.com", LocalPort: 23455, Enabled: true, Tier: "core"},
			{Scenario: "web-console", PublicUrl: "https://web-console.example.com", LocalPort: 23456, Enabled: true, Tier: "leased", Lease: &exposurev1.Lease{Scenario: "web-console", Id: "current", Status: exposurev1.LeaseStatus_LEASE_STATUS_ACTIVE, UntilStopped: true}},
		}}), nil
	}))
	manager := httptest.NewServer(mux)
	defer manager.Close()
	ports := map[string]int{"tunnel-manager/API_PORT": manager.Listener.Addr().(*net.TCPAddr).Port, "tunnel-manager/UI_PORT": 24567, "web-console/UI_PORT": 23456}
	runtime := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		port := ports[q.Get("scenario")+"/"+q.Get("port_name")]
		if r.URL.Path != "/scenario-port" || r.Header.Get("Authorization") != "Bearer fixture" || port == 0 {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"port":%d}`, port)
	}))
	defer runtime.Close()
	root := t.TempDir()
	t.Setenv("BUNDLE_ROOT", root)
	t.Setenv("APP_DATA_DIR", root)
	if err := os.Mkdir(filepath.Join(root, "runtime"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{"bundle.json": `{"ipc":{"auth_token_path":"runtime/auth-token"}}`, "runtime/auth-token": "fixture", "runtime/ipc_port": fmt.Sprint(runtime.Listener.Addr().(*net.TCPAddr).Port)} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, method := range []string{"GET", "POST"} {
		r := httptest.NewRequest(method, "/api/v1/phone-access", strings.NewReader(`{"action":"register","domain":"example.com"}`))
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Origin", "http://localhost:23456")
		r = r.WithContext(identity.WithPrincipal(r.Context(), identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Verified: true}))
		w := httptest.NewRecorder()
		(&Server{}).phoneAccessHandler(w, r)
		var state phoneAccessResponse
		if w.Header().Get("Cache-Control") != "no-store" || w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &state) != nil || !strings.HasSuffix(state.ManagerURL, ":24567") || method == "GET" && !state.CanRegister {
			t.Fatalf("%s %d %s", method, w.Code, w.Body.String())
		}
	}
	if broker.saved.GetLocalPort() != 23456 || broker.saved.GetEnabled() {
		t.Fatalf("expected disabled route to bundled UI, got %v", broker.saved)
	}

	actor := identity.Principal{Source: identity.SourceCloudflareAccess, Audience: "console", Issuer: "https://team.example", ExpiresAt: time.Now().Add(time.Hour)}
	ctx := context.Background()
	lookup := resolveStreamGrant(ctx, "web-console.example.com", actor)
	if lookup == nil {
		t.Fatal("bundled manager unavailable")
	}
	current, err := lookup(ctx)
	if err != nil || current.GetLease().GetId() != "current" {
		t.Fatalf("grant: %v %v", current, err)
	}
	if stale, err := resolveStreamGrant(ctx, "stale.example.com", actor)(ctx); err != nil || stale != nil {
		t.Fatal("accepted stale desktop port")
	}
	actor.Audience = "unrelated"
	if resolveStreamGrant(ctx, "web-console.example.com", actor) != nil {
		t.Fatal("accepted wrong Access audience")
	}
}
