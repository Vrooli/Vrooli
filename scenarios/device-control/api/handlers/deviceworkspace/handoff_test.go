package deviceworkspace

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
)

type handoffAndroid struct{ *fakes.Strategy }

func (h handoffAndroid) ReadState(context.Context) (strategy.DeviceState, error) {
	return strategy.DeviceState{ScreenState: "on", LockState: "unlocked"}, nil
}

func (h handoffAndroid) Enumerate(context.Context) ([]strategy.Device, error) {
	return []strategy.Device{{
		ID: "android-fixture", Serial: "fixture", Model: "Test phone", Transport: "usb",
		StrategyID: h.ID(), Health: strategy.StatusAvailable, ObservedAt: time.Now().UTC(),
	}}, nil
}

func TestDeviceWorkspaceHandoffGatewayScopesExactTargetAndOwner(t *testing.T) {
	service := control.New(strategyregistry.New(handoffAndroid{fakes.New("android-adb", strategy.StatusAvailable, strategy.CapInput, strategy.CapScreenshot)}))
	t.Cleanup(func() { _ = service.QuiesceObservers(context.Background()) })
	owner, other := strings.Repeat("a", 64), strings.Repeat("b", 64)
	initial := service.ListDeviceTargets(t.Context(), owner)[0]
	verifier := workspaceVerifier(func(_ context.Context, token string) (identity.Principal, error) {
		source := "web-console"
		if token == "other" {
			source = "other-scenario"
		}
		return identity.Principal{Subject: GatewayRole.Principal(source), Verified: true, Kind: identity.ActorService, Audience: GatewayRole.Audience, Scopes: []string{GatewayRole.Scope}}, nil
	})
	router := mux.NewRouter()
	statusCalls := 0
	statusActive, statusErr := true, error(nil)
	ModuleWithRunStatus(service, verifier, func(_ context.Context, binding control.DeviceTargetRunBinding) (bool, error) {
		statusCalls++
		require.Equal(t, initial.ID, binding.TargetID)
		require.Equal(t, owner, binding.Owner)
		return statusActive, statusErr
	}, NewViewers(service)).Mount(router)
	post := func(action, caller, bearer, lease string, payload handoffRequest) *httptest.ResponseRecorder {
		body, err := json.Marshal(payload)
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, Path+"/"+initial.ID+"/"+action, strings.NewReader(string(body)))
		req.Header.Set("Authorization", "Bearer "+bearer)
		req.Header.Set(OwnerHeader, caller)
		if lease != "" {
			req.Header.Set(LeaseHeader, lease)
		}
		reply := httptest.NewRecorder()
		router.ServeHTTP(reply, req)
		require.Equal(t, "no-store", reply.Header().Get("Cache-Control"))
		return reply
	}
	decision := handoffDecision{TargetID: initial.ID, RunID: uuid.New(), OwnerKey: owner, GrantReceipt: "private-receipt", ExpiresAt: time.Now().Add(time.Minute)}
	share := handoffRequest{ControlID: initial.ControlID, Decision: &decision}
	require.Equal(t, http.StatusForbidden, post("share", owner, "other", "", share).Code)
	require.Equal(t, http.StatusBadRequest, post("share", other, "gateway", "", share).Code)
	decision.TargetID = "another-device"
	require.Equal(t, http.StatusBadRequest, post("share", owner, "gateway", "", share).Code)
	decision.TargetID = initial.ID

	reply := post("share", owner, "gateway", "", share)
	require.Equal(t, http.StatusOK, reply.Code, reply.Body.String())
	require.NotContains(t, reply.Body.String(), "private-receipt")
	require.NotContains(t, reply.Body.String(), "lease_id")
	var agent control.DeviceTarget
	require.NoError(t, json.Unmarshal(reply.Body.Bytes(), &agent))
	require.Equal(t, decision.RunID.String(), agent.AgentRunID)

	take := handoffRequest{ControlID: agent.ControlID}
	require.Equal(t, http.StatusConflict, post("take-control", other, "gateway", "", take).Code)
	reply = post("take-control", owner, "gateway", "", take)
	require.Equal(t, http.StatusOK, reply.Code, reply.Body.String())
	var human control.DeviceTargetClaim
	require.NoError(t, json.Unmarshal(reply.Body.Bytes(), &human))
	require.Equal(t, decision.RunID.String(), human.ReturnToRunID)
	require.NotEmpty(t, human.LeaseToken)

	share.ControlID = human.ControlID
	require.Equal(t, http.StatusConflict, post("return", owner, "gateway", "", share).Code)
	reply = post("return", owner, "gateway", human.LeaseToken, share)
	require.Equal(t, http.StatusOK, reply.Code, reply.Body.String())
	require.NotContains(t, reply.Body.String(), human.LeaseToken)
	require.NotContains(t, reply.Body.String(), "private-receipt")

	state := func(caller string) control.DeviceTarget {
		req := httptest.NewRequest(http.MethodGet, Path+"/"+initial.ID+"/state", nil)
		req.Header.Set("Authorization", "Bearer gateway")
		req.Header.Set(OwnerHeader, caller)
		reply := httptest.NewRecorder()
		router.ServeHTTP(reply, req)
		require.Equal(t, http.StatusOK, reply.Code, reply.Body.String())
		var target control.DeviceTarget
		require.NoError(t, json.Unmarshal(reply.Body.Bytes(), &target))
		return target
	}
	statusActive, statusErr = false, errors.New("temporary authority failure")
	require.Equal(t, "agent", state(other).Driver)
	require.Zero(t, statusCalls)
	require.Equal(t, "agent", state(owner).Driver)
	require.Equal(t, 1, statusCalls)
	statusErr = nil
	require.Equal(t, "idle", state(owner).Driver)
	require.Equal(t, 2, statusCalls)
}
