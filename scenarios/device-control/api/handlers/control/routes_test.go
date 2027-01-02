package control

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

type routeFixture struct {
	*fakes.Strategy
}

func (f *routeFixture) Enumerate(context.Context) ([]strategy.Device, error) {
	return []strategy.Device{{
		ID: "route-device", Name: "Route Device", StrategyID: f.ID(), Transport: "usb",
		Health: strategy.StatusAvailable, ObservedAt: time.Now().UTC(), IdentityKey: "route-device-identity",
		Transports: []strategy.DeviceTransport{{
			StrategyID: f.ID(), Name: "usb", Health: strategy.StatusAvailable, ObservedAt: strategy.TimePtr(time.Now().UTC()),
			Capabilities: map[string]strategy.Capability{
				strategy.CapScreenshot: {Name: strategy.CapScreenshot, Status: strategy.StatusAvailable},
				strategy.CapInput:      {Name: strategy.CapInput, Status: strategy.StatusAvailable, InputSteps: append(strategy.TouchInputSteps(), "screen"), KeySupport: &strategy.KeySupport{Mode: "any"}},
			},
		}},
	}}, nil
}

func TestDeviceRoutesHandlerReturnsPlansAndExactRequests(t *testing.T) {
	adapter := &routeFixture{Strategy: fakes.New("route-fixture", strategy.StatusAvailable, strategy.CapScreenshot, strategy.CapInput)}
	service := internal.New(strategyregistry.New(adapter))
	require.Len(t, service.Devices(context.Background()), 1)
	router := mux.NewRouter()
	Module(service).Mount(router)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/devices/route-device/routes", nil))
	require.Equal(t, http.StatusOK, response.Code)
	var body struct {
		DeviceID string               `json:"device_id"`
		Plans    []strategy.RoutePlan `json:"plans"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.Equal(t, "route-device", body.DeviceID)
	require.NotEmpty(t, body.Plans)
	byOp := map[string]strategy.RoutePlan{}
	for _, plan := range body.Plans {
		byOp[plan.Operation] = plan
	}
	require.Equal(t, "usb", byOp[strategy.RouteOpFrame].Selected)

	exact := httptest.NewRecorder()
	router.ServeHTTP(exact, httptest.NewRequest(http.MethodGet, "/api/v1/devices/route-device/routes?operation=key&key=KEYCODE_TAB", nil))
	require.Equal(t, http.StatusOK, exact.Code)
	var exactBody struct {
		Plan strategy.RoutePlan `json:"plan"`
	}
	require.NoError(t, json.Unmarshal(exact.Body.Bytes(), &exactBody))
	require.Equal(t, strategy.RouteOpKey, exactBody.Plan.Operation)
	require.Equal(t, "usb", exactBody.Plan.Selected)

	bad := httptest.NewRecorder()
	router.ServeHTTP(bad, httptest.NewRequest(http.MethodGet, "/api/v1/devices/route-device/routes?operation=teleport", nil))
	require.Equal(t, http.StatusBadRequest, bad.Code)

	missing := httptest.NewRecorder()
	router.ServeHTTP(missing, httptest.NewRequest(http.MethodGet, "/api/v1/devices/missing/routes", nil))
	require.Equal(t, http.StatusNotFound, missing.Code)
}

func TestComponentAndActionHandlersExposeReadinessAndSpecs(t *testing.T) {
	service := internal.New(strategyregistry.New(fakes.New("android-adb", strategy.StatusAvailable)))
	router := mux.NewRouter()
	Module(service).Mount(router)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/components", nil))
	require.Equal(t, http.StatusOK, response.Code)
	var body struct {
		Components []struct {
			Name       string                       `json:"name"`
			ActionIDs  strategy.ComponentActions    `json:"action_ids"`
			Artifacts  []strategy.ComponentArtifact `json:"artifacts"`
			RequiredBy []struct {
				StrategyID string `json:"strategy_id"`
			} `json:"required_by"`
		} `json:"components"`
		Actions []strategy.ActionSpec `json:"actions"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.NotEmpty(t, body.Components)
	require.NotEmpty(t, body.Actions)
	byName := map[string]bool{}
	for _, component := range body.Components {
		byName[component.Name] = true
		require.NotEmpty(t, component.Artifacts)
		require.NotEmpty(t, component.ActionIDs.Install)
	}
	require.True(t, byName[strategy.ComponentADB])

	actions := httptest.NewRecorder()
	router.ServeHTTP(actions, httptest.NewRequest(http.MethodGet, "/api/v1/actions", nil))
	require.Equal(t, http.StatusOK, actions.Code)
	var actionBody struct {
		Actions []strategy.ActionSpec `json:"actions"`
	}
	require.NoError(t, json.Unmarshal(actions.Body.Bytes(), &actionBody))
	require.NotEmpty(t, actionBody.Actions)
}
