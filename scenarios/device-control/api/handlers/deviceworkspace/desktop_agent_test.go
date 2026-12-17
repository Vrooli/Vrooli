package deviceworkspace

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/hostdesktop"
)

type pendingDesktop struct {
	grantedAgentTarget // a deliberately permissive mobile path that must never handle desktop
	pending            *control.TurnRequest
}

func (s *pendingDesktop) CurrentDesktopAgent(context.Context) *control.DesktopAgentTurn { return nil }

func (s *pendingDesktop) RequestDesktopTurn(_ context.Context, b control.DeviceTargetRunBinding) (*control.TurnRequest, error) {
	s.pending = control.NewTurnRequest(b, b.ExpiresAt)
	return s.pending, nil
}

func TestDesktopInvitationNeverAuthorizesCaptureOrMobileFallback(t *testing.T) {
	b := control.DeviceTargetRunBinding{TargetID: hostdesktop.ID, Owner: "workspace", GrantReceipt: "private-receipt", RunID: uuid.New(), ExpiresAt: time.Now().UTC().Add(time.Minute)}
	target := &pendingDesktop{grantedAgentTarget: grantedAgentTarget{binding: b, controlID: uuid.NewString()}}
	var lookups atomic.Int32
	am := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lookups.Add(1)
		assert.Equal(t, agentManagerDevicePath, r.URL.Path)
		assert.Equal(t, "ordinary", r.Header.Get(cliutil.HeaderAgentIdentityToken))
		assert.Empty(t, r.Header.Get(cliutil.HeaderWorkspaceTargetCredential))
		assert.Empty(t, r.Header.Get(deviceGrantHeader))
		assert.Empty(t, r.Header.Get("Authorization"))
		var selector map[string]any
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&selector))
		assert.Equal(t, map[string]any{"target_id": hostdesktop.ID, "request_turn": true}, selector)
		writeJSON(w, http.StatusOK, deviceTargetDecision{TargetID: b.TargetID, RunID: b.RunID, OwnerKey: b.Owner, GrantReceipt: b.GrantReceipt, ExpiresAt: b.ExpiresAt})
	}))
	defer am.Close()
	authority := AgentManagerAuthority(func(context.Context) (string, error) { return am.URL, nil })
	defer authority.Close()
	router := mux.NewRouter()
	AgentModule(target, authority).Mount(router)
	call := func(action, ordinary, mobile string) *httptest.ResponseRecorder {
		method := http.MethodPost
		if action == "frame" {
			method = http.MethodGet
		}
		r := httptest.NewRequest(method, Path+"/"+b.TargetID+"/agent/"+action, nil)
		if ordinary != "" {
			r.Header.Set(cliutil.HeaderAgentIdentityToken, ordinary)
		}
		if mobile != "" {
			r.Header.Set(cliutil.HeaderWorkspaceTargetCredential, mobile)
		}
		if action != "attach" {
			r.Header.Set(ControlHeader, target.controlID)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		require.NotContains(t, w.Body.String(), b.GrantReceipt)
		require.NotContains(t, w.Body.String(), target.controlID)
		return w
	}
	const mobile = "aquila-native-target:v1:synthetic"
	require.Equal(t, http.StatusUnauthorized, call("attach", "", "").Code)
	require.Equal(t, http.StatusUnauthorized, call("attach", "ordinary", mobile).Code)
	require.Equal(t, http.StatusForbidden, call("attach", "", mobile).Code)
	require.Zero(t, lookups.Load())
	result := call("attach", "ordinary", "")
	require.Equal(t, http.StatusForbidden, result.Code)
	require.Contains(t, result.Body.String(), "owner_approval_pending")
	require.NotNil(t, target.pending)
	require.Equal(t, b, target.pending.RequestedBinding())
	for _, op := range []string{"frame", "input", "release"} {
		require.Equal(t, http.StatusForbidden, call(op, "ordinary", "").Code)
	}
	require.EqualValues(t, 1, lookups.Load())
	require.False(t, target.released)
	require.Empty(t, target.checkpoints)
}
