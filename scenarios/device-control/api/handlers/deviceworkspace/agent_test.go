package deviceworkspace

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/workspaceipc"
	"github.com/vrooli/cli-core/cliutil"
)

type grantedAgentTarget struct {
	binding     control.DeviceTargetRunBinding
	controlID   string
	taps        int
	released    bool
	checkpoints []string
}

func (s *grantedAgentTarget) DeviceTargetAgentTurn(_ context.Context, id string) (control.DeviceTargetRunBinding, string, error) {
	if s.released || id != s.binding.TargetID {
		return control.DeviceTargetRunBinding{}, "", control.ErrDeviceTargetLease
	}
	return s.binding, s.controlID, nil
}

func (s *grantedAgentTarget) GetDeviceTarget(_ context.Context, id, owner string) (control.DeviceTarget, error) {
	if id != s.binding.TargetID || owner != s.binding.Owner {
		return control.DeviceTarget{}, control.ErrDeviceTargetUnknown
	}
	return control.DeviceTarget{ID: id, Driver: "agent", ControlID: s.controlID, Availability: "ready", CanControl: true}, nil
}

func (s *grantedAgentTarget) ObserveDeviceTarget(_ context.Context, _ string) (strategy.Frame, error) {
	return strategy.Frame{Bytes: []byte("synthetic-png")}, nil
}

func (s *grantedAgentTarget) WithDeviceTargetAgent(ctx context.Context, binding control.DeviceTargetRunBinding, controlID string, act func(context.Context) error) error {
	if s.released || binding != s.binding || s.controlID != controlID {
		return control.ErrDeviceTargetLease
	}
	return act(ctx)
}

func (s *grantedAgentTarget) InputDeviceTargetAgent(ctx context.Context, binding control.DeviceTargetRunBinding, controlID string, tap control.DeviceTargetInput) error {
	return s.WithDeviceTargetAgent(ctx, binding, controlID, func(context.Context) error {
		if tap.X == nil || *tap.X != 0 || tap.Y == nil || *tap.Y != 1 || tap.Width != 2 || tap.Height != 2 {
			return control.ErrDeviceTargetInput
		}
		s.taps++
		return nil
	})
}

func (s *grantedAgentTarget) ReleaseDeviceTargetAgent(ctx context.Context, binding control.DeviceTargetRunBinding, controlID string) error {
	return s.WithDeviceTargetAgent(ctx, binding, controlID, func(context.Context) error {
		s.released = true
		return nil
	})
}

func (s *grantedAgentTarget) QueueDeviceTargetCheckpoint(_ context.Context, _ control.DeviceTargetRunBinding, _ string, action string, _ func(context.Context) error) {
	s.checkpoints = append(s.checkpoints, action)
}

func TestAndroidAgentRoutesRecheckRunAndControlForEveryOperation(t *testing.T) {
	s := &grantedAgentTarget{binding: control.DeviceTargetRunBinding{
		TargetID: "android-fixture", Owner: strings.Repeat("a", 64), GrantReceipt: "opaque-fixture-receipt",
		RunID: uuid.New(), ExpiresAt: time.Now().UTC().Add(time.Minute),
	}, controlID: uuid.NewString()}
	var exchanges atomic.Int32
	var revoked atomic.Bool
	am := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		exchanges.Add(1)
		if r.URL.Path != agentManagerDevicePath || r.Method != http.MethodPost || r.Header.Get("Authorization") != "" ||
			r.Header.Get(deviceGrantHeader) != s.binding.GrantReceipt {
			t.Errorf("invalid AM exchange shape")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var selector map[string]string
		if err := json.NewDecoder(r.Body).Decode(&selector); err != nil || len(selector) != 1 || selector["target_id"] != s.binding.TargetID {
			t.Errorf("invalid AM selector")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if revoked.Load() || r.Header.Get(cliutil.HeaderAgentIdentityToken) != "fixture-current-run-identity" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		writeJSON(w, http.StatusOK, deviceTargetDecision{TargetID: s.binding.TargetID, RunID: s.binding.RunID, OwnerKey: s.binding.Owner,
			GrantReceipt: s.binding.GrantReceipt, ExpiresAt: s.binding.ExpiresAt})
	}))
	t.Cleanup(am.Close)
	router := mux.NewRouter()
	AgentModule(s, AgentManagerAuthority(func(context.Context) (string, error) { return am.URL, nil })).Mount(router)
	call := func(method, id, action, identityToken, controlID, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, Path+"/"+id+"/agent/"+action, strings.NewReader(body))
		if identityToken != "" {
			req.Header.Set(cliutil.HeaderAgentIdentityToken, identityToken)
		}
		if controlID != "" {
			req.Header.Set(ControlHeader, controlID)
		}
		req.Header.Set(deviceGrantHeader, "untrusted-client-grant-ignored")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		require.Equal(t, "no-store", response.Header().Get("Cache-Control"))
		require.NotContains(t, response.Body.String(), s.binding.GrantReceipt)
		require.NotContains(t, response.Body.String(), s.binding.Owner)
		return response
	}
	id := s.binding.TargetID
	run := "fixture-current-run-identity"
	require.Equal(t, http.StatusUnauthorized, call(http.MethodPost, id, "attach", "", "", "").Code)
	require.Equal(t, http.StatusForbidden, call(http.MethodPost, "wrong-device", "attach", run, "", "").Code)
	require.Zero(t, exchanges.Load())
	require.Equal(t, http.StatusForbidden, call(http.MethodPost, id, "attach", "other-run", "", "").Code)
	attached := call(http.MethodPost, id, "attach", run, "", "")
	require.Equal(t, http.StatusOK, attached.Code, attached.Body.String())
	require.Contains(t, attached.Body.String(), s.controlID)
	require.Equal(t, http.StatusOK, call(http.MethodGet, id, "frame", run, s.controlID, "").Code)
	tap := `{"kind":"tap","x":0,"y":1,"width":2,"height":2}`
	require.Equal(t, http.StatusConflict, call(http.MethodPost, id, "input", run, uuid.NewString(), tap).Code)
	require.Equal(t, http.StatusNoContent, call(http.MethodPost, id, "input", run, s.controlID, tap).Code)
	revoked.Store(true)
	require.Equal(t, http.StatusForbidden, call(http.MethodPost, id, "input", run, s.controlID, tap).Code)
	require.Equal(t, http.StatusForbidden, call(http.MethodGet, id, "frame", run, s.controlID, "").Code)
	require.Equal(t, http.StatusForbidden, call(http.MethodPost, id, "release", run, s.controlID, "").Code)
	require.Equal(t, 1, s.taps)
	require.Equal(t, []string{"attach", "tap"}, s.checkpoints)
	require.False(t, s.released)
	revoked.Store(false)
	require.Equal(t, http.StatusNoContent, call(http.MethodPost, id, "release", run, s.controlID, "").Code)
	require.Equal(t, http.StatusForbidden, call(http.MethodPost, id, "attach", run, "", "").Code)
	require.True(t, s.released)
	require.EqualValues(t, 9, exchanges.Load())
}

func TestAndroidNativeAgentUsesOnlyExactHeldTurn(t *testing.T) {
	s := &grantedAgentTarget{binding: control.DeviceTargetRunBinding{
		TargetID: "android-native", Owner: strings.Repeat("b", 64), GrantReceipt: "held-grant",
		RunID: uuid.New(), ExpiresAt: time.Now().UTC().Add(time.Minute),
	}, controlID: uuid.NewString()}
	const nativeToken = "aquila-native-target:v1:fixture"
	var exchanges atomic.Int32
	var mismatchedGrant atomic.Bool
	am := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		exchanges.Add(1)
		if r.URL.Path != agentManagerDevicePath || r.Method != http.MethodPost || r.Header.Get("Authorization") != "" ||
			r.Header.Get(cliutil.HeaderAgentIdentityToken) != "" || r.Header.Get(cliutil.HeaderAgentOperationToken) != "" ||
			r.Header.Get(cliutil.HeaderWorkspaceTargetCredential) != nativeToken || r.Header.Get(deviceGrantHeader) != s.binding.GrantReceipt {
			t.Error("invalid native Agent Manager exchange")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var selector struct {
			TargetID string `json:"target_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&selector); err != nil || selector.TargetID != s.binding.TargetID {
			t.Error("native exchange did not select the held device target")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		receipt := s.binding.GrantReceipt
		if mismatchedGrant.Load() {
			receipt = "replacement-grant"
		}
		writeJSON(w, http.StatusOK, deviceTargetDecision{TargetID: s.binding.TargetID, RunID: s.binding.RunID,
			OwnerKey: s.binding.Owner, GrantReceipt: receipt, ExpiresAt: s.binding.ExpiresAt})
	}))
	t.Cleanup(am.Close)
	router := mux.NewRouter()
	AgentModule(s, AgentManagerAuthority(func(context.Context) (string, error) { return am.URL, nil })).Mount(router)
	call := func(method, action, controlID, body string, headers http.Header) int {
		t.Helper()
		req := httptest.NewRequest(method, Path+"/"+s.binding.TargetID+"/agent/"+action, strings.NewReader(body))
		req.Header = headers.Clone()
		if controlID != "" {
			req.Header.Set(ControlHeader, controlID)
		}
		req.Header.Set(deviceGrantHeader, "client-grant-ignored")
		req.Header.Set("Authorization", "Bearer client-authority-ignored")
		req.Header.Set(cliutil.HeaderAgentOperationToken, "client-operation-ignored")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		require.Equal(t, "no-store", response.Header().Get("Cache-Control"))
		require.NotContains(t, response.Body.String(), nativeToken)
		require.NotContains(t, response.Body.String(), s.binding.GrantReceipt)
		return response.Code
	}
	for _, header := range []http.Header{
		{cliutil.HeaderWorkspaceTargetCredential: {nativeToken}, cliutil.HeaderAgentIdentityToken: {"legacy-run"}},
		{cliutil.HeaderWorkspaceTargetCredential: {nativeToken, nativeToken}},
		{cliutil.HeaderWorkspaceTargetCredential: {nativeToken + "," + nativeToken}},
		{cliutil.HeaderWorkspaceTargetCredential: {"legacy-run"}},
		{cliutil.HeaderAgentIdentityToken: {nativeToken}},
	} {
		require.Equal(t, http.StatusUnauthorized, call(http.MethodPost, "attach", "", "", header))
	}
	require.Zero(t, exchanges.Load())
	native := http.Header{cliutil.HeaderWorkspaceTargetCredential: {nativeToken}}
	require.Equal(t, http.StatusOK, call(http.MethodPost, "attach", "", "", native))
	require.Equal(t, http.StatusOK, call(http.MethodGet, "frame", s.controlID, "", native))
	tap := `{"kind":"tap","x":0,"y":1,"width":2,"height":2}`
	mismatchedGrant.Store(true)
	require.Equal(t, http.StatusForbidden, call(http.MethodPost, "input", s.controlID, tap, native))
	require.Zero(t, s.taps)
	mismatchedGrant.Store(false)
	require.Equal(t, http.StatusNoContent, call(http.MethodPost, "input", s.controlID, tap, native))
	require.Equal(t, http.StatusNoContent, call(http.MethodPost, "release", s.controlID, "", native))
	require.Equal(t, []string{"attach", "tap"}, s.checkpoints)
	require.EqualValues(t, 5, exchanges.Load())
}

type statusRoundTripper func(*http.Request) (*http.Response, error)

func (f statusRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAndroidAgentStatusUsesPrivateProviderAndPreservesUnknown(t *testing.T) {
	binding := control.DeviceTargetRunBinding{TargetID: "android-fixture", RunID: uuid.New(),
		Owner: strings.Repeat("d", 64), GrantReceipt: "fixture-old-grant", ExpiresAt: time.Now().UTC()}
	for _, fixture := range []struct {
		body    string
		code    int
		active  bool
		unknown bool
	}{
		{body: `{"active":true}`, code: http.StatusOK, active: true},
		{body: `{"active":false}`, code: http.StatusOK},
		{body: `{}`, code: http.StatusOK, unknown: true},
		{body: `{"active":false}`, code: http.StatusForbidden, unknown: true},
		{body: `{"active":false}`, code: http.StatusServiceUnavailable, unknown: true},
	} {
		client := &http.Client{Timeout: 5 * time.Second, Transport: statusRoundTripper(func(r *http.Request) (*http.Response, error) {
			require.Equal(t, workspaceipc.BaseURL+agentManagerDeviceStatusPath, r.URL.String())
			require.Equal(t, http.MethodPost, r.Method)
			require.Empty(t, r.Header.Get("Authorization"))
			require.Empty(t, r.Header.Get(cliutil.HeaderAgentIdentityToken))
			require.Empty(t, r.Header.Get(cliutil.HeaderWorkspaceTargetCredential))
			var got deviceTargetDecision
			if err := json.NewDecoder(r.Body).Decode(&got); err != nil || got.TargetID != binding.TargetID || got.RunID != binding.RunID ||
				got.OwnerKey != binding.Owner || got.GrantReceipt != binding.GrantReceipt || !got.ExpiresAt.Equal(binding.ExpiresAt) {
				t.Error("provider request did not preserve the exact grant")
			}
			reply := httptest.NewRecorder()
			reply.WriteHeader(fixture.code)
			_, _ = reply.WriteString(fixture.body)
			return reply.Result(), nil
		})}
		active, err := (&agentManagerStatusAuthority{client: client}).DeviceTargetGrantActive(t.Context(), binding)
		require.Equal(t, fixture.active, active)
		if fixture.unknown {
			require.ErrorIs(t, err, ErrAgentRunUnavailable)
		} else {
			require.NoError(t, err)
		}
	}
}
