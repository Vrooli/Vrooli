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

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
)

type bootFixture struct {
	*grantedAgentTarget
	boots, stops atomic.Int32
	onBoot       func()
}

func (s *bootFixture) StartIsolatedAndroid(ctx context.Context, owner string) (*control.IsolatedAndroid, error) {
	s.boots.Add(1)
	if s.onBoot != nil {
		s.onBoot()
	}
	return &control.IsolatedAndroid{Target: control.DeviceTarget{ID: "emulator-avd-fixture", Kind: "emulator", ControlID: "idle"}, Done: make(chan struct{}), Close: func() error { s.stops.Add(1); return nil }}, nil
}
func (s *bootFixture) ShareDeviceTarget(ctx context.Context, b control.DeviceTargetRunBinding, lease, epoch string) (control.DeviceTarget, error) {
	if epoch != "idle" || lease != "" || b.TargetID != "emulator-avd-fixture" {
		return control.DeviceTarget{}, control.ErrDeviceTargetLease
	}
	s.binding = b
	s.controlID = uuid.NewString()
	return s.GetDeviceTarget(ctx, b.TargetID, b.Owner)
}

func TestFreshAndroidEmulatorBelongsOnlyToItsActiveRun(t *testing.T) {
	var revoked atomic.Bool
	primary, other := uuid.NewString(), uuid.NewString()
	exp := time.Now().Add(time.Hour).Unix()
	am := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Token string `json:"token"`
		}
		if r.URL.Path != provenance.VerifyPath || json.NewDecoder(r.Body).Decode(&request) != nil || revoked.Load() {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		claims := &cliutil.VerifiedClaims{RunID: primary, Subject: "owner", ExpiresAt: exp}
		status := "running"
		switch request.Token {
		case "primary":
		case "other":
			claims.RunID = other
		case "inactive":
			status = "complete"
		case "narrow":
			claims.Meta = map[string]string{"authorization_id": "specific-action"}
		case "expired":
			claims.ExpiresAt = 1
		default:
			w.WriteHeader(401)
			return
		}
		_ = json.NewEncoder(w).Encode(cliutil.VerifyResult{Valid: true, Claims: claims, RunStatus: status})
	}))
	defer am.Close()
	f := &bootFixture{grantedAgentTarget: &grantedAgentTarget{}}
	a := AgentManagerAuthority(func(context.Context) (string, error) { return am.URL, nil })
	a.emulators.open = func(ctx context.Context, owner, _ string, _ bool) (*control.IsolatedAndroid, emulatorProvider, error) {
		session, err := f.StartIsolatedAndroid(ctx, owner)
		return session, f, err
	}
	defer a.Close()
	router := mux.NewRouter()
	AgentModule(f, a).Mount(router)
	call := func(token, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", Path+"/agent/emulator", strings.NewReader(body))
		if token != "" {
			req.Header.Set(cliutil.HeaderAgentIdentityToken, token)
		}
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		return out
	}
	require.Equal(t, 401, call("", "").Code)
	require.Equal(t, 400, call("primary", `{"target_id":"personal"}`).Code)
	for _, token := range []string{"inactive", "expired", "narrow", "invalid"} {
		require.Equal(t, 403, call(token, "").Code)
	}
	require.Zero(t, f.boots.Load())
	f.onBoot = func() { revoked.Store(true) }
	require.Equal(t, 403, call("primary", "").Code)
	require.Equal(t, int32(1), f.stops.Load())
	f.onBoot = nil
	revoked.Store(false)
	opened := call("primary", "")
	require.Equal(t, 200, opened.Code)
	require.NotContains(t, opened.Body.String(), f.binding.GrantReceipt)
	require.Equal(t, opened.Body.String(), call("primary", "").Body.String())
	require.Equal(t, int32(2), f.boots.Load())
	require.NoError(t, a.VerifyDeviceTargetGrant(t.Context(), "primary", f.binding))
	foreign := f.binding
	foreign.TargetID = "personal"
	require.ErrorIs(t, a.VerifyDeviceTargetGrant(t.Context(), "primary", foreign), ErrAgentRunRefused)
	require.ErrorIs(t, a.VerifyDeviceTargetGrant(t.Context(), "other", f.binding), ErrAgentRunRefused)
	active, err := a.DeviceTargetGrantActive(t.Context(), f.binding)
	require.NoError(t, err)
	require.True(t, active)
	revoked.Store(true)
	require.ErrorIs(t, a.VerifyDeviceTargetGrant(t.Context(), "primary", f.binding), ErrAgentRunRefused)
	a.Close()
	active, err = a.DeviceTargetGrantActive(t.Context(), f.binding)
	require.NoError(t, err)
	require.False(t, active)
	require.True(t, f.released)
	require.Equal(t, int32(2), f.stops.Load())
}
