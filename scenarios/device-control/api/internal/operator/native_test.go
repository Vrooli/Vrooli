package operator_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	controlH "github.com/vrooli/vrooli/scenarios/device-control/api/handlers/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/cli-core/cliutil"
	devices "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/devices/devices_v1connect"
	sessions "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/sessions/sessions_v1connect"
)

func TestNativeIngressProtectsRESTAndConnectAndOnlyDelegatesAgentStart(t *testing.T) {
	native := control.New(registry.New())
	t.Cleanup(func() { require.NoError(t, native.QuiesceObservers(context.Background())) })
	var grantChecks int
	auth := func(_ context.Context, credential, device string) (func(context.Context) error, control.Session, error) {
		grantChecks++
		require.Equal(t, "unverified", credential)
		require.Equal(t, "fixture", device)
		return nil, control.Session{}, errors.New("target not shared")
	}
	router := mux.NewRouter()
	operator.Native(controlH.ModuleWithAgentAuthority(native, nil, auth)).Mount(router)
	router.HandleFunc("/api/v1/surfaces", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
	check := func(method, path, scope, header string, want int) {
		t.Helper()
		body := "{}"
		if path == "/api/v1/agents/start" {
			body = `{"device_id":"fixture","goal":"fixture","skill_available":true}`
		}
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if scope != "" {
			p := identity.Principal{Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator, Verified: true, Subject: "operator", Scopes: []string{"device-control:" + scope}}
			r = r.WithContext(identity.WithPrincipal(r.Context(), p))
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Connect-Protocol-Version", "1")
		if header != "" {
			r.Header.Set(header, "unverified")
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		require.Equal(t, want, w.Code, "%s %s: %s", method, path, w.Body.String())
		if want != 204 {
			require.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
		}
	}
	check("GET", "/api/v1/surfaces", "", "", 204)
	for _, header := range []string{"", cliutil.HeaderAgentIdentityToken, cliutil.HeaderWorkspaceTargetCredential, "X-Device-Target-Owner"} {
		check("GET", "/api/v1/devices", "", header, 403)
		check("POST", devices.DeviceServiceListDevicesProcedure, "", header, 403)
		check("POST", "/api/v1/devices/fixture/actuate", "", header, 403)
		check("POST", sessions.SessionServiceKillSessionProcedure, "", header, 403)
	}
	check("GET", "/api/v1/devices", "read", "", 200)
	check("POST", devices.DeviceServiceListDevicesProcedure, "read", "", 200)
	// Read-scope admission passes the gate and reaches request validation.
	check("POST", devices.DeviceServicePlanDeviceProcedure, "read", "", 400)
	check("POST", devices.DeviceServiceSurfaceDeviceProcedure, "read", "", 404)
	// A device goal that can actuate stays a write.
	check("POST", devices.DeviceServiceRunDeviceProcedure, "read", "", 403)
	check("POST", sessions.SessionServiceAcquireSessionProcedure, "read", "", 403)
	check("POST", "/api/v1/agents/start", "read", "", 403)
	check("POST", "/api/v1/agents/start", "", cliutil.HeaderAgentOperationToken, 403)
	require.Zero(t, grantChecks)
	for _, header := range []string{cliutil.HeaderAgentIdentityToken, cliutil.HeaderWorkspaceTargetCredential} {
		check("POST", "/api/v1/agents/start", "", header, 412)
	}
	require.Equal(t, 2, grantChecks)
	require.Empty(t, native.ListAgents())
}

// A verified agent run reaches the native control surface by default; a
// resource an owner names as protected stays refused to it and is restorable.
func TestNativeAdmitsVerifiedAgentByDefaultAndKeepsAnOptedInResource(t *testing.T) {
	native := control.New(registry.New())
	t.Cleanup(func() { require.NoError(t, native.QuiesceObservers(context.Background())) })
	auth := func(context.Context, string, string) (func(context.Context) error, control.Session, error) {
		return nil, control.Session{}, errors.New("target not shared")
	}
	router := mux.NewRouter()
	operator.Native(controlH.ModuleWithAgentAuthority(native, nil, auth)).Mount(router)
	agent := func(target string) *http.Request {
		r := httptest.NewRequest(http.MethodPost, target, strings.NewReader("{}"))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Connect-Protocol-Version", "1")
		r.Header.Set("X-Agent-Identity-Token", "verified-run")
		return r.WithContext(provenance.NewContext(r.Context(), provenance.Provenance{
			Actor:              provenance.ActorAgent,
			VerificationStatus: provenance.VerificationVerified,
			RunID:              "run-1",
		}))
	}
	call := func(r *http.Request) int {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w.Code
	}
	require.Equal(t, 200, call(agent(devices.DeviceServiceListDevicesProcedure)),
		"a verified agent reaches the device list by default")

	undo := operator.Protect(devices.DeviceServiceListDevicesProcedure)
	require.Equal(t, 403, call(agent(devices.DeviceServiceListDevicesProcedure)),
		"an opted-in protected resource stays refused to the agent")
	undo()
	require.Equal(t, 200, call(agent(devices.DeviceServiceListDevicesProcedure)),
		"removing the opt-in restores the agent default")
}
