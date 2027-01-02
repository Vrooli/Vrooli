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

type planHandlerFixture struct {
	*fakes.Strategy
}

func (f *planHandlerFixture) Enumerate(context.Context) ([]strategy.Device, error) {
	return []strategy.Device{{
		ID: "plan-device", Name: "Plan Device", StrategyID: f.ID(), Transport: "usb",
		Health: strategy.StatusAvailable, ObservedAt: time.Now().UTC(), IdentityKey: "plan-device-identity",
		Transports: []strategy.DeviceTransport{{
			StrategyID: f.ID(), Name: "usb", Health: strategy.StatusAvailable,
			Capabilities: map[string]strategy.Capability{
				strategy.CapScreenshot:   {Name: strategy.CapScreenshot, Status: strategy.StatusAvailable},
				strategy.CapInput:        {Name: strategy.CapInput, Status: strategy.StatusAvailable, InputSteps: append(strategy.TouchInputSteps(), "screen")},
				strategy.CapSemanticTree: {Name: strategy.CapSemanticTree, Status: strategy.StatusAvailable},
				strategy.CapAppLifecycle: {Name: strategy.CapAppLifecycle, Status: strategy.StatusAvailable},
			},
		}},
	}}, nil
}

func (f *planHandlerFixture) ObserveSemantics(context.Context) (strategy.SemanticSnapshot, error) {
	return strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Gmail", Clickable: true, Enabled: true}}, ObservedAt: time.Now().UTC()}, nil
}

func TestDevicePlanReturnsTheDeterministicRoute(t *testing.T) {
	service := internal.New(strategyregistry.New(&planHandlerFixture{Strategy: fakes.New("plan-fixture", strategy.StatusAvailable, strategy.CapScreenshot, strategy.CapInput, strategy.CapSemanticTree, strategy.CapAppLifecycle)}))
	require.NotEmpty(t, service.Devices(context.Background()))

	router := mux.NewRouter()
	Module(service).Mount(router)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/devices/plan-device/plan?goal=open+package:com.example.app", nil))
	require.Equal(t, http.StatusOK, response.Code)

	var body struct {
		Deterministic bool `json:"deterministic"`
		Route         struct {
			StepKind string `json:"step_kind"`
			Action   string `json:"action"`
			Source   string `json:"source"`
		} `json:"route"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.True(t, body.Deterministic)
	require.Equal(t, "launch", body.Route.StepKind)
	require.Equal(t, "typed-direct", body.Route.Source)
}

func TestDevicePlanRejectsMissingGoal(t *testing.T) {
	service := internal.New(strategyregistry.New(&planHandlerFixture{Strategy: fakes.New("plan-fixture", strategy.StatusAvailable, strategy.CapScreenshot, strategy.CapInput, strategy.CapSemanticTree, strategy.CapAppLifecycle)}))
	service.Devices(context.Background())
	router := mux.NewRouter()
	Module(service).Mount(router)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/devices/plan-device/plan", nil))
	require.Equal(t, http.StatusBadRequest, response.Code)
}

func TestDevicePlanRejectsUnknownDevice(t *testing.T) {
	router := mux.NewRouter()
	Module(internal.New(strategyregistry.New())).Mount(router)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/devices/missing/plan?goal=open+x", nil))
	require.Equal(t, http.StatusNotFound, response.Code)
}
