package deviceworkspace

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
)

type workspaceVerifier func(context.Context, string) (identity.Principal, error)

func TestUncertainInputReturnsDistinctRefusal(t *testing.T) {
	w := httptest.NewRecorder()
	writeError(w, control.ErrDeviceTargetInputUncertain)
	require.Equal(t, http.StatusUnprocessableEntity, w.Code)
	require.Contains(t, w.Body.String(), "input_uncertain")
	require.Contains(t, w.Body.String(), "check the device")
}

func (v workspaceVerifier) Verify(ctx context.Context, token string) (identity.Principal, error) {
	return v(ctx, token)
}

func TestDeviceWorkspaceGatewayRequiresExactServiceIdentity(t *testing.T) {
	verified := identity.Principal{
		Subject: GatewayRole.Principal("web-console"), Verified: true, Kind: identity.ActorService,
		Audience: GatewayRole.Audience, Scopes: []string{GatewayRole.Scope},
	}
	tests := []struct {
		name      string
		bearer    string
		owner     string
		principal identity.Principal
		want      int
	}{
		{name: "gateway", bearer: "test-token", owner: strings.Repeat("a", 64), principal: verified, want: http.StatusOK},
		{name: "missing bearer", owner: strings.Repeat("a", 64), principal: verified, want: http.StatusUnauthorized},
		{name: "bad bearer", bearer: "wrong", owner: strings.Repeat("a", 64), principal: verified, want: http.StatusUnauthorized},
		{name: "bad owner", bearer: "test-token", owner: strings.Repeat("A", 64), principal: verified, want: http.StatusBadRequest},
		{name: "human", bearer: "test-token", owner: strings.Repeat("a", 64), principal: identity.Principal{Verified: true, Kind: identity.ActorHuman, Subject: "human"}, want: http.StatusForbidden},
	}
	extraScope := verified
	extraScope.Scopes = []string{GatewayRole.Scope, "device-control:write"}
	wrongAudience := verified
	wrongAudience.Audience = "scenario-authenticator:web-console"
	wrongSource := verified
	wrongSource.Subject = GatewayRole.Principal("other-scenario")
	for name, p := range map[string]identity.Principal{"extra scope": extraScope, "wrong audience": wrongAudience, "wrong source": wrongSource} {
		tests = append(tests, struct {
			name      string
			bearer    string
			owner     string
			principal identity.Principal
			want      int
		}{name: name, bearer: "test-token", owner: strings.Repeat("a", 64), principal: p, want: http.StatusForbidden})
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			service := control.New(strategyregistry.New())
			verifier := workspaceVerifier(func(_ context.Context, token string) (identity.Principal, error) {
				if token != "test-token" {
					return identity.Principal{}, errors.New("private token details")
				}
				return test.principal, nil
			})
			router := mux.NewRouter()
			Module(service, verifier).Mount(router)
			req := httptest.NewRequest(http.MethodGet, Path, nil)
			if test.bearer != "" {
				req.Header.Set("Authorization", "Bearer "+test.bearer)
			}
			req.Header.Set(OwnerHeader, test.owner)
			reply := httptest.NewRecorder()
			router.ServeHTTP(reply, req)
			require.Equal(t, test.want, reply.Code)
			require.Equal(t, "no-store", reply.Header().Get("Cache-Control"))
			require.NotContains(t, reply.Body.String(), "private token details")
			if test.want == http.StatusOK {
				require.JSONEq(t, `{"targets":[]}`, reply.Body.String())
			}
		})
	}
}

func TestDeviceWorkspaceRejectsOutOfContractInput(t *testing.T) {
	service := control.New(strategyregistry.New())
	verifier := workspaceVerifier(func(_ context.Context, _ string) (identity.Principal, error) {
		return identity.Principal{Subject: GatewayRole.Principal("web-console"), Verified: true, Kind: identity.ActorService, Audience: GatewayRole.Audience, Scopes: []string{GatewayRole.Scope}}, nil
	})
	router := mux.NewRouter()
	Module(service, verifier).Mount(router)
	for _, body := range []string{
		`{"kind":"tap","x":0,"y":0,"width":20,"height":20,"selector":"other"}`,
		`{"kind":"tap","y":0,"width":20,"height":20}`,
		`{"kind":"tap","x":0,"y":0,"width":20,"height":20}{}`,
		`{"kind":"tap","x":0,"y":0,"width":20,"height":20,"end_x":null}`,
		`{"kind":"tap","x":0,"y":0,"width":20,"height":20,"duration_ms":0}`,
		`{"kind":"swipe","x":1,"y":1,"end_x":2,"end_y":3,"width":20,"height":20}`,
		`{"kind":"swipe","x":1,"y":1,"end_x":2,"end_y":3,"width":20,"height":20,"duration_ms":1001}`,
		`{"kind":"swipe","x":1,"y":1,"end_x":20,"end_y":3,"width":20,"height":20,"duration_ms":300}`,
		`{"kind":"swipe","x":1,"y":1,"end_x":1,"end_y":1,"width":20,"height":20,"duration_ms":300}`,
		`{"kind":"swipe","x":1,"y":1,"end_x":2,"end_y":3,"width":20,"height":20,"duration_ms":1.5}`,
		`{"kind":"swipe","x":1,"y":1,"end_x":2,"end_y":null,"width":20,"height":20,"duration_ms":300}`,
		`{"kind":"swipe","x":1,"y":1,"end_x":2,"end_y":3,"width":20,"height":20,"duration_ms":0}`,
		`{"kind":"back","x":null}`,
		`{"kind":"home","width":0}`,
		`{"kind":"volume-down","width":0}`,
		`{"kind":"volume-up","x":null}`,
		`{"kind":"mute","duration_ms":0}`,
		`{"kind":"home","kind":"back"}`,
		`{"kind":"home","Kind":"back"}`,
		`{"kind":"launch"}`,
		`{"kind":"text"}`,
		`{"kind":"text","text":"hello","key":"KEYCODE_ENTER"}`,
		`{"kind":"key"}`,
		`{"kind":"key","key":"KEYCODE_ENTER","text":"hello"}`,
		strings.Repeat(" ", 2000),
	} {
		req := httptest.NewRequest(http.MethodPost, Path+"/android-123/input", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer test-token")
		req.Header.Set(OwnerHeader, strings.Repeat("a", 64))
		reply := httptest.NewRecorder()
		router.ServeHTTP(reply, req)
		require.Equal(t, http.StatusBadRequest, reply.Code, body)
		require.Contains(t, reply.Body.String(), "invalid_input")
	}
}

func TestDeviceWorkspaceDecodesVolumeAndKeyboardInputs(t *testing.T) {
	for _, kind := range []string{"volume-down", "volume-up", "mute"} {
		action, err := decodeDeviceTargetInput(strings.NewReader(`{"kind":"` + kind + `"}`))
		require.NoError(t, err)
		require.Equal(t, control.DeviceTargetInput{Kind: kind}, action)
	}
	key, err := decodeDeviceTargetInput(strings.NewReader(`{"kind":"key","key":"KEYCODE_ENTER"}`))
	require.NoError(t, err)
	require.Equal(t, control.DeviceTargetInput{Kind: "key", Key: "KEYCODE_ENTER"}, key)
	text, err := decodeDeviceTargetInput(strings.NewReader(`{"kind":"text","text":"hello world"}`))
	require.NoError(t, err)
	require.Equal(t, control.DeviceTargetInput{Kind: "text", Text: "hello world"}, text)
}

type workspaceNavigationFixture struct{ physicalWorkspaceFixture }

func (f *workspaceNavigationFixture) ReadScreenState(context.Context) (strategy.DeviceState, error) {
	return strategy.DeviceState{ScreenState: "on", LockState: "unlocked"}, nil
}

func (f *workspaceNavigationFixture) ReadDisplayRotation(context.Context) (string, error) {
	return "0", nil
}

func TestDeviceWorkspaceNavigationUsesHumanGatewayAndLease(t *testing.T) {
	adapter := &workspaceNavigationFixture{physicalWorkspaceFixture{
		Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapInput, strategy.CapScreenshot),
	}}
	service := control.New(strategyregistry.New(adapter))
	t.Cleanup(func() { _ = service.QuiesceObservers(context.Background()) })
	owner := strings.Repeat("a", 64)
	targets := service.ListDeviceTargets(t.Context(), owner)
	require.Len(t, targets, 1)
	target := targets[0].ID
	claim, err := service.ClaimDeviceTarget(t.Context(), target, owner, "")
	require.NoError(t, err)
	verifier := workspaceVerifier(func(_ context.Context, bearer string) (identity.Principal, error) {
		if bearer == "agent" {
			return identity.Principal{Subject: "agent", Verified: true, Kind: identity.ActorAgent}, nil
		}
		return identity.Principal{Subject: GatewayRole.Principal("web-console"), Verified: true, Kind: identity.ActorService, Audience: GatewayRole.Audience, Scopes: []string{GatewayRole.Scope}}, nil
	})
	router := mux.NewRouter()
	workspace := Module(service, verifier)
	workspace.Mount(router)
	local := LocalGatewayHandler(workspace)
	request := func(handler http.Handler, bearer, owner, lease, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, Path+"/"+target+"/input", strings.NewReader(body))
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		req.Header.Set(OwnerHeader, owner)
		req.Header.Set(LeaseHeader, lease)
		reply := httptest.NewRecorder()
		handler.ServeHTTP(reply, req)
		require.Equal(t, "no-store", reply.Header().Get("Cache-Control"))
		return reply
	}

	swipe := `{"width":2,"height":2,"x":1,"y":1,"end_x":1,"end_y":0,"duration_ms":180,"kind":"swipe"}`
	require.Equal(t, http.StatusForbidden, request(router, "agent", owner, claim.LeaseToken, swipe).Code)
	require.Equal(t, http.StatusConflict, request(router, "gateway", strings.Repeat("b", 64), claim.LeaseToken, `{"kind":"back"}`).Code)
	require.Equal(t, http.StatusConflict, request(router, "gateway", owner, "", `{"kind":"home"}`).Code)
	require.Equal(t, http.StatusConflict, request(local, "", strings.Repeat("b", 64), claim.LeaseToken, swipe).Code)
	require.Equal(t, http.StatusConflict, request(local, "", owner, "", swipe).Code)
	require.Empty(t, adapter.Calls())
	for _, body := range []string{swipe, `{"kind":"back"}`, `{"kind":"home"}`} {
		reply := request(local, "", owner, claim.LeaseToken, body)
		require.Equal(t, http.StatusNoContent, reply.Code, reply.Body.String())
	}
	require.NoError(t, service.ReleaseDeviceTarget(t.Context(), target, owner, claim.LeaseToken))
	require.Equal(t, http.StatusConflict, request(local, "", owner, claim.LeaseToken, `{"kind":"back"}`).Code)
	calls := adapter.Calls()
	require.Len(t, calls, 3)
	require.Equal(t, &strategy.PointerEvent{Kind: "swipe", X: 1, Y: 1, Button: "1,0", DurationMS: 180}, calls[0].Pointer)
	require.Equal(t, "KEYCODE_BACK", calls[1].Key.Key)
	require.Equal(t, "KEYCODE_HOME", calls[2].Key.Key)
	history, err := service.ListAudit(t.Context(), "", target)
	require.NoError(t, err)
	require.Zero(t, history.LostWrites)
	audits := history.Records
	require.Len(t, audits, 3)
	for i, verb := range []string{"device-target-swipe", "device-target-back", "device-target-home"} {
		audit := audits[len(calls)-1-i] // The receipt journal returns newest first.
		require.Equal(t, verb, audit.Verb)
		require.Equal(t, calls[i].CausationID, audit.CausationID)
		require.Equal(t, "success", audit.Outcome)
		require.Empty(t, audit.Details)
	}
}

func TestPhysicalRoutesRequireGatewayAndRefuseUnknownTargets(t *testing.T) {
	service := control.New(strategyregistry.New())
	verifier := workspaceVerifier(func(_ context.Context, _ string) (identity.Principal, error) {
		return identity.Principal{Subject: GatewayRole.Principal("web-console"), Verified: true, Kind: identity.ActorService, Audience: GatewayRole.Audience, Scopes: []string{GatewayRole.Scope}}, nil
	})
	router := mux.NewRouter()
	Module(service, verifier).Mount(router)
	for _, test := range []struct {
		method, path, token string
		status              int
	}{
		{http.MethodGet, "/physical", "", http.StatusUnauthorized},
		{http.MethodGet, "/physical", "test-token", http.StatusServiceUnavailable},
		{http.MethodPost, "/android-unknown/reconnect", "", http.StatusUnauthorized},
		{http.MethodPost, "/android-unknown/reconnect", "test-token", http.StatusNotFound},
	} {
		req := httptest.NewRequest(test.method, Path+test.path, nil)
		req.Header.Set(OwnerHeader, strings.Repeat("a", 64))
		if test.token != "" {
			req.Header.Set("Authorization", "Bearer "+test.token)
		}
		reply := httptest.NewRecorder()
		router.ServeHTTP(reply, req)
		require.Equal(t, test.status, reply.Code)
		require.Equal(t, "no-store", reply.Header().Get("Cache-Control"))
	}
}

type physicalWorkspaceFixture struct {
	*fakes.Strategy
}

func (f *physicalWorkspaceFixture) Enumerate(context.Context) ([]strategy.Device, error) {
	return []strategy.Device{{
		ID: "android-fixture", Serial: "fixture-serial", Model: "Fixture Android",
		StrategyID: f.ID(), Transport: "usb", Health: strategy.StatusAvailable, ObservedAt: time.Now().UTC(),
	}}, nil
}

type delayedWorkspaceDiscovery struct {
	*physicalWorkspaceFixture
	release chan struct{}
	calls   atomic.Int32
}

func (f *delayedWorkspaceDiscovery) Enumerate(ctx context.Context) ([]strategy.Device, error) {
	f.calls.Add(1)
	select {
	case <-f.release:
		return f.physicalWorkspaceFixture.Enumerate(ctx)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestDeviceWorkspaceListReturnsSnapshotWhileDiscoveryRuns(t *testing.T) {
	adapter := &delayedWorkspaceDiscovery{
		physicalWorkspaceFixture: &physicalWorkspaceFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapInput, strategy.CapScreenshot)},
		release:                  make(chan struct{}),
	}
	service := control.New(strategyregistry.New(adapter))
	t.Cleanup(func() { _ = service.QuiesceObservers(context.Background()) })
	handler := LocalGatewayHandler(Module(service, nil))
	request := func(ctx context.Context) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, Path, nil).WithContext(ctx)
		req.Header.Set(OwnerHeader, strings.Repeat("a", 64))
		reply := httptest.NewRecorder()
		handler.ServeHTTP(reply, req)
		return reply
	}
	reply := request(t.Context())
	require.Equal(t, http.StatusOK, reply.Code)
	require.JSONEq(t, `{"targets":[]}`, reply.Body.String())
	require.Zero(t, adapter.calls.Load())
	scanned := make(chan error, 1)
	go func() {
		_, err := service.DiscoverPhysicalDeviceTargets(t.Context(), strings.Repeat("a", 64))
		scanned <- err
	}()
	require.Eventually(t, func() bool { return adapter.calls.Load() == 1 }, time.Second, 5*time.Millisecond)
	reply = request(t.Context())
	require.Equal(t, http.StatusOK, reply.Code)
	require.JSONEq(t, `{"targets":[],"discovery_pending":true}`, reply.Body.String())
	close(adapter.release)
	require.NoError(t, <-scanned)

	require.EventuallyWithT(t, func(c *assert.CollectT) {
		reply := request(t.Context())
		assert.Equal(c, http.StatusOK, reply.Code)
		var snapshot struct {
			Targets          []control.DeviceTarget `json:"targets"`
			DiscoveryPending bool                   `json:"discovery_pending"`
		}
		if assert.NoError(c, json.Unmarshal(reply.Body.Bytes(), &snapshot)) && assert.Len(c, snapshot.Targets, 1) {
			assert.Equal(c, "android-fixture", snapshot.Targets[0].ID)
			assert.Equal(c, "ready", snapshot.Targets[0].Availability)
		}
		assert.False(c, snapshot.DiscoveryPending)
	}, time.Second, 10*time.Millisecond)
	require.EqualValues(t, 1, adapter.calls.Load())
}

func TestDeviceWorkspacePrepareGatewayAndProviderOutcomes(t *testing.T) {
	adapter := &physicalWorkspaceFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapInput, strategy.CapScreenControl, strategy.CapScreenshot)}
	service := control.New(strategyregistry.New(adapter))
	t.Cleanup(func() { _ = service.QuiesceObservers(context.Background()) })
	owner := strings.Repeat("a", 64)
	targets := service.ListDeviceTargets(t.Context(), owner)
	require.Len(t, targets, 1)
	target := targets[0].ID
	require.Equal(t, "device", targets[0].Kind)
	require.NoError(t, service.ConfigureWorkspacePrepareOwners(`{"`+target+`":"`+owner+`"}`))
	verifier := workspaceVerifier(func(_ context.Context, token string) (identity.Principal, error) {
		if token == "agent" {
			return identity.Principal{Subject: "agent", Verified: true, Kind: identity.ActorAgent}, nil
		}
		return identity.Principal{Subject: GatewayRole.Principal("web-console"), Verified: true, Kind: identity.ActorService, Audience: GatewayRole.Audience, Scopes: []string{GatewayRole.Scope}}, nil
	})
	router := mux.NewRouter()
	Module(service, verifier).Mount(router)
	request := func(id, token, owner, query, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, Path+"/"+id+"/ready"+query, strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		req.Header.Set(OwnerHeader, owner)
		reply := httptest.NewRecorder()
		router.ServeHTTP(reply, req)
		require.Equal(t, "no-store", reply.Header().Get("Cache-Control"))
		return reply
	}
	for _, test := range []struct {
		id, token, owner, query, body string
		status                        int
		code                          string
	}{
		{target, "", owner, "", "", http.StatusUnauthorized, "identity_required"},
		{target, "agent", owner, "", "", http.StatusForbidden, "gateway_refused"},
		{target, "gateway", strings.Repeat("b", 64), "", "", http.StatusForbidden, "prepare_forbidden"},
		{target, "gateway", owner, "", "{}", http.StatusBadRequest, "invalid_prepare"},
		{target, "gateway", owner, "?profile=other", "", http.StatusBadRequest, "invalid_prepare"},
		{"android-unknown", "gateway", owner, "", "", http.StatusNotFound, "unknown_target"},
		{target, "gateway", owner, "", "", http.StatusServiceUnavailable, "target_unavailable"},
	} {
		reply := request(test.id, test.token, test.owner, test.query, test.body)
		require.Equal(t, test.status, reply.Code)
		require.Contains(t, reply.Body.String(), test.code)
	}
	hold, err := service.AcquireContext(t.Context(), target, "fixture-operator", time.Minute)
	require.NoError(t, err)
	reply := request(target, "gateway", owner, "", "")
	require.Equal(t, http.StatusConflict, reply.Code)
	require.Contains(t, reply.Body.String(), "control_busy")
	require.NotContains(t, reply.Body.String(), hold.LeaseToken)
	require.NotContains(t, reply.Body.String(), hold.Actor)
	_, err = service.ReleaseContext(t.Context(), hold.ID)
	require.NoError(t, err)
	require.Empty(t, service.ListLiveSessions())
	require.Empty(t, adapter.Calls())
}

func TestDeviceWorkspaceLocalPrepareRequiresPrivateHumanWriteProof(t *testing.T) {
	adapter := &physicalWorkspaceFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapScreenControl, strategy.CapScreenshot)}
	service := control.New(strategyregistry.New(adapter))
	t.Cleanup(func() { _ = service.QuiesceObservers(context.Background()) })
	owner := strings.Repeat("a", 64)
	require.Len(t, service.ListDeviceTargets(t.Context(), owner), 1)
	verifier := workspaceVerifier(func(_ context.Context, _ string) (identity.Principal, error) {
		return identity.Principal{Subject: GatewayRole.Principal("web-console"), Verified: true, Kind: identity.ActorService, Audience: GatewayRole.Audience, Scopes: []string{GatewayRole.Scope}}, nil
	})
	module := Module(service, verifier)
	tcp := mux.NewRouter()
	module.Mount(tcp)
	local := LocalGatewayHandler(module)
	for _, test := range []struct {
		handler http.Handler
		proof   []string
		status  int
	}{
		{tcp, []string{"1"}, http.StatusForbidden},
		{local, nil, http.StatusForbidden},
		{local, []string{"1", "1"}, http.StatusForbidden},
		{local, []string{"1"}, http.StatusServiceUnavailable}, // Admitted, with no saved handset profile.
	} {
		req := httptest.NewRequest(http.MethodPost, Path+"/android-fixture/ready", nil)
		req.Header.Set("Authorization", "Bearer workspace-gateway")
		req.Header.Set(OwnerHeader, owner)
		for _, proof := range test.proof {
			req.Header.Add(PrepareHeader, proof)
		}
		rec := httptest.NewRecorder()
		test.handler.ServeHTTP(rec, req)
		require.Equal(t, test.status, rec.Code, rec.Body.String())
	}
	require.Empty(t, service.ListLiveSessions())
	require.Empty(t, adapter.Calls())
}

type emulatorLifecycleFixture struct {
	started string
	err     error
}

func (f *emulatorLifecycleFixture) List(context.Context) ([]control.AndroidEmulatorProfile, error) {
	return []control.AndroidEmulatorProfile{{ID: "api36", Name: "API 36"}}, nil
}

func (f *emulatorLifecycleFixture) Start(_ context.Context, id string) (control.AndroidEmulatorBoot, error) {
	f.started = id
	return control.AndroidEmulatorBoot{}, f.err
}

func TestDeviceWorkspaceEmulatorLifecycleRequiresGatewayAndRelaysRefusals(t *testing.T) {
	service := control.New(strategyregistry.New())
	verifier := workspaceVerifier(func(_ context.Context, token string) (identity.Principal, error) {
		if token != "test-token" {
			return identity.Principal{}, errors.New("private verifier error")
		}
		return identity.Principal{Subject: GatewayRole.Principal("web-console"), Verified: true, Kind: identity.ActorService, Audience: GatewayRole.Audience, Scopes: []string{GatewayRole.Scope}}, nil
	})
	emulators := &emulatorLifecycleFixture{err: control.ErrAndroidEmulatorBusy}
	router := mux.NewRouter()
	workspace := moduleWithEmulators(service, verifier, emulators, nil, NewViewers(service))
	workspace.Mount(router)
	local := LocalGatewayHandler(workspace)
	request := func(handler http.Handler, method, path, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, Path+path, nil)
		req.Host = "workspace-provider.local"
		req.Header.Set(OwnerHeader, strings.Repeat("a", 64))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		reply := httptest.NewRecorder()
		handler.ServeHTTP(reply, req)
		return reply
	}
	reply := request(router, http.MethodPost, "/emulators/api36/start", "")
	require.Equal(t, http.StatusUnauthorized, reply.Code)
	require.Empty(t, emulators.started)

	for _, gateway := range []struct {
		handler http.Handler
		token   string
	}{{router, "test-token"}, {local, ""}} {
		reply = request(gateway.handler, http.MethodGet, "/emulators", gateway.token)
		require.Equal(t, http.StatusOK, reply.Code)
		require.JSONEq(t, `{"emulators":[{"id":"api36","name":"API 36"}]}`, reply.Body.String())
		emulators.started = ""
		reply = request(gateway.handler, http.MethodPost, "/emulators/api36/start", gateway.token)
		require.Equal(t, http.StatusConflict, reply.Code)
		require.Equal(t, "api36", emulators.started)
		require.Contains(t, reply.Body.String(), "emulator_busy")
	}

	emulators.err = control.ErrAndroidEmulatorUnknown
	reply = request(local, http.MethodPost, "/emulators/other/start", "")
	require.Equal(t, http.StatusNotFound, reply.Code)
	require.Contains(t, reply.Body.String(), "unknown_emulator")

	req := httptest.NewRequest(http.MethodGet, Path+"/emulators", nil)
	reply = httptest.NewRecorder()
	local.ServeHTTP(reply, req)
	require.Equal(t, http.StatusBadRequest, reply.Code)
	require.Contains(t, reply.Body.String(), "invalid_owner")

	reply = request(local, http.MethodPost, "/android-1/agent/attach", "")
	require.Equal(t, http.StatusNotFound, reply.Code)
}

func TestDesktopSharingDeniedIsDistinctFromMissingDesktop(t *testing.T) {
	reply := httptest.NewRecorder()
	writeError(reply, control.ErrDesktopSharingDeclined)
	require.Equal(t, http.StatusConflict, reply.Code)
	require.Contains(t, reply.Body.String(), "desktop_sharing_declined")
	reply = httptest.NewRecorder()
	writeError(reply, control.ErrDeviceTargetUnavailable)
	require.Equal(t, http.StatusServiceUnavailable, reply.Code)
	require.NotContains(t, reply.Body.String(), "desktop_sharing_declined")
}
