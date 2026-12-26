package control

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

func runRouter(t *testing.T) *mux.Router {
	t.Helper()
	service := internal.New(strategyregistry.New(&planHandlerFixture{Strategy: fakes.New("plan-fixture", strategy.StatusAvailable, strategy.CapScreenshot, strategy.CapInput, strategy.CapSemanticTree, strategy.CapAppLifecycle)}))
	require.NotEmpty(t, service.Devices(context.Background()))
	router := mux.NewRouter()
	Module(service).Mount(router)
	return router
}

// The run endpoint executes the goal's deterministic route and reports it.
func TestDeviceRunExecutesTheDeterministicRoute(t *testing.T) {
	router := runRouter(t)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/devices/plan-device/run", strings.NewReader(`{"goal":"press down","actor":"test","dry_run":true}`)))
	require.Equal(t, http.StatusOK, response.Code)

	var out struct {
		Executed bool `json:"executed"`
		Plan     struct {
			Deterministic bool `json:"deterministic"`
			Route         struct {
				StepKind string `json:"step_kind"`
			} `json:"route"`
		} `json:"plan"`
		Run *struct {
			Disposition string `json:"disposition"`
		} `json:"run"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &out))
	require.True(t, out.Executed)
	require.True(t, out.Plan.Deterministic)
	require.Equal(t, "key", out.Plan.Route.StepKind)
	require.NotNil(t, out.Run)
	require.Equal(t, "passed", out.Run.Disposition)
}

// A goal with no deterministic route is reported, not executed.
func TestDeviceRunReportsTheObservationItNeeds(t *testing.T) {
	router := runRouter(t)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/devices/plan-device/run", strings.NewReader(`{"goal":"open Settings","actor":"test"}`)))
	require.Equal(t, http.StatusOK, response.Code)

	var out struct {
		Executed bool `json:"executed"`
		Plan     struct {
			NeedsObservation []string `json:"needs_observation"`
		} `json:"plan"`
		Run *struct{} `json:"run"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &out))
	require.False(t, out.Executed)
	require.Nil(t, out.Run)
	require.Contains(t, out.Plan.NeedsObservation, strategy.ModalitySemantics)
}

func TestDeviceRunRejectsMissingGoal(t *testing.T) {
	router := runRouter(t)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/devices/plan-device/run", strings.NewReader(`{"actor":"test"}`)))
	require.Equal(t, http.StatusConflict, response.Code)
}

func TestDeviceRunRejectsUnknownDevice(t *testing.T) {
	router := runRouter(t)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/devices/missing/run", strings.NewReader(`{"goal":"press down"}`)))
	require.Equal(t, http.StatusConflict, response.Code)
}
