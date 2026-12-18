package surfaces

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	devices "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/devices/devices_v1connect"
	strategies "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/strategies/strategies_v1connect"
	controlH "github.com/vrooli/vrooli/scenarios/device-control/api/handlers/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

type discoveryCounter struct {
	*fakes.Strategy
	describes, enumerations atomic.Int32
}

func (c *discoveryCounter) Describe(ctx context.Context) (strategy.Declaration, error) {
	c.describes.Add(1)
	return c.Strategy.Describe(ctx)
}
func (c *discoveryCounter) Enumerate(context.Context) ([]strategy.Device, error) {
	c.enumerations.Add(1)
	return []strategy.Device{{ID: c.ID() + "-fixture", Serial: "serial", Name: "Synthetic", StrategyID: c.ID(), Transport: "usb", Health: strategy.StatusAvailable, ObservedAt: time.Now()}}, nil
}

type attachedCounter struct{ calls atomic.Int32 }

func (c *attachedCounter) Get(context.Context, string) (control.AttachedDevice, error) {
	c.calls.Add(1)
	return control.AttachedDevice{}, context.Canceled
}

func (c *attachedCounter) List(context.Context) ([]control.AttachedDevice, error) {
	c.calls.Add(1)
	return nil, nil
}

func TestPrivateInventoryRequiresAnExplicitAuthorizedScan(t *testing.T) { // [REQ:DVC-P0-019]
	// Counting every possible adapter, including declarations and Bridge,
	// catches discovery hidden behind an apparently passive inventory read.
	counters := map[string]*discoveryCounter{}
	var adapters []strategy.Strategy
	for _, id := range []string{"android-adb", "android-tv-remote", "google-cast", "host-desktop", "ios-simctl", "ios-xcuitest", "home-assistant-rest"} {
		adapter := &discoveryCounter{Strategy: fakes.New(id, strategy.StatusAvailable, strategy.CapInput)}
		counters[id] = adapter
		adapters = append(adapters, adapter)
	}
	attached := &attachedCounter{}
	native := control.NewWithAttached(registry.New(adapters...), attached)
	t.Cleanup(func() { require.NoError(t, native.QuiesceObservers(t.Context())) })
	router := mux.NewRouter()
	(&service{native: native}).module().Mount(router)
	operator.Native(controlH.Module(native)).Mount(router)
	invoke := func(method, path, body, scope, header string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Connect-Protocol-Version", "1")
		if scope != "" {
			principal := identity.Principal{Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator, Verified: true, Subject: "fixture", Scopes: []string{"device-control:" + scope}}
			r = r.WithContext(identity.WithPrincipal(r.Context(), principal))
		}
		if header != "" {
			r.Header.Set(header, "https://foreign.invalid")
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		require.Equal(t, want, w.Code, "%s %s: %s", method, path, w.Body.String())
		return w
	}
	for range 3 {
		for _, path := range []string{Path, "/api/v1/devices", "/api/v1/devices?cached=true", "/api/v1/devices/relations", "/api/v1/devices/diagnostics"} {
			invoke("GET", path, "", "read", "", 200)
		}
		invoke("GET", "/api/v1/devices/missing", "", "read", "", 404)
		invoke("POST", devices.DeviceServiceListDevicesProcedure, "{}", "read", "", 200)
	}
	invoke("GET", "/api/v1/strategies", "", "read", "", 403)
	invoke("POST", strategies.StrategyServiceListStrategiesProcedure, "{}", "read", "", 403)
	const path = "/api/v1/devices/discover"
	const android = `{"scope":"android"}`
	invoke("GET", path, "", "read", "", 404)
	for _, scope := range []string{"", "read"} {
		invoke("POST", path, android, scope, "", 403)
	}
	for _, header := range []string{"Origin", "Sec-Fetch-Site", "X-Agent-Identity-Token", "X-Surface-Owner", "X-Vrooli-Workspace-Target-Credential"} {
		invoke("POST", path, android, "write", header, 403)
	}
	for _, body := range []string{"{}", `{"scope":"bogus"}`, `{"scope":"android","scope":"all"}`, `{"scope":"android","Scope":"all"}`, `{"scope":"android","endpoint":"arbitrary"}`, `{"scope":"nearby","device_id":"arbitrary"}`, `{"scope":"nearby","services":["_other._tcp"]}`, `{"scope":"google-tv","device_id":"../untrusted"}`, `{"scope":"android","timeout_seconds":31}`, android + "{}"} {
		invoke("POST", path, body, "write", "", 400)
	}
	invoke("POST", path+"?scope=all", android, "write", "", 400)
	for _, target := range []string{"/pair/start", "/pair/complete", "/pair/cancel", "/reconnect"} {
		invoke("POST", "/api/v1/devices/android-tv:fixture"+target+"?pin=123456", "{}", "write", "", 400)
		invoke("POST", "/api/v1/devices/android-tv:fixture"+target, `{"endpoint":"192.0.2.10"}`, "write", "", 400)
	}
	invoke("POST", "/api/v1/devices/missing/reconnect", "{}", "write", "", 409)
	invoke("POST", "/api/v1/devices/missing/pair/start", "{}", "write", "", 409)
	for id, c := range counters {
		require.Zero(t, c.describes.Load(), id)
		require.Zero(t, c.enumerations.Load(), id)
	}
	require.Zero(t, attached.calls.Load())
	invoke("POST", path, android, "write", "", 200)
	saved := invoke("GET", Path, "", "read", "", 200)
	require.Contains(t, saved.Body.String(), "android-adb-fixture")
	for id, c := range counters {
		expected := int32(0)
		if id == "android-adb" {
			expected = 1
		}
		require.Equal(t, expected, c.enumerations.Load(), id)
		require.Equal(t, expected, c.describes.Load(), id)
	}
	require.Zero(t, attached.calls.Load())
}

func TestPrivateInventoryHeadChecksOnlyAccess(t *testing.T) { // [REQ:DVC-P0-019]
	// Keep native, guest and browser providers absent until GET. Even
	// desktop resolution would be an unintended dependency here.
	s := &service{}
	router := mux.NewRouter()
	s.module().Mount(router)
	request := func(method, who, origin string, want int) string {
		t.Helper()
		r := scoped(httptest.NewRequest(method, Path, nil), who)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		rsp := httptest.NewRecorder()
		router.ServeHTTP(rsp, r)
		require.Equal(t, want, rsp.Code)
		require.Equal(t, "private, no-store", rsp.Header().Get("Cache-Control"))
		if method == http.MethodHead {
			require.Empty(t, rsp.Body.Bytes())
		}
		return rsp.Header().Get("X-Surface-Scope")
	}
	require.Empty(t, request(http.MethodHead, "", "", 403))
	require.Empty(t, request(http.MethodHead, "human", "https://foreign.invalid", 403))
	scope := request(http.MethodHead, "human", "", 200)
	require.NotEmpty(t, scope)
	require.NotEqual(t, scope, request(http.MethodHead, "other", "", 200))
	s.native = control.New(registry.New())
	require.Equal(t, scope, request(http.MethodGet, "human", "", 200))
	require.NoError(t, s.native.QuiesceObservers(t.Context()))
}
