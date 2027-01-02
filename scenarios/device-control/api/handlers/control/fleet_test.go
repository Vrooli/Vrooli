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

type fakeDispatcher struct {
	run internal.FleetRun
	err error
}

func (f fakeDispatcher) Dispatch(context.Context, internal.FleetJob) (internal.FleetRun, error) {
	return f.run, f.err
}

func TestFleetDispatchRefusesWithoutBridge(t *testing.T) {
	service := internal.New(strategyregistry.New(fakes.New("phone-1", strategy.StatusAvailable, strategy.CapInput)))
	router := mux.NewRouter()
	Module(service).Mount(router)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/fleet/dispatch", strings.NewReader(`{"node_id":"mac-mini","verb":"device list"}`)))
	require.Equal(t, http.StatusServiceUnavailable, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), "fleet_dispatch_unavailable")
}

func TestFleetDispatchReturnsRun(t *testing.T) {
	service := internal.New(strategyregistry.New(fakes.New("phone-1", strategy.StatusAvailable, strategy.CapInput)))
	service.SetFleetDispatch(fakeDispatcher{run: internal.FleetRun{ID: "run-1", Status: "RUN_STATUS_PASSED"}})
	router := mux.NewRouter()
	Module(service).Mount(router)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/fleet/dispatch", strings.NewReader(`{"node_id":"mac-mini","verb":"device list","args":["--all"]}`)))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var run internal.FleetRun
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &run))
	require.Equal(t, "run-1", run.ID)
	require.Equal(t, "RUN_STATUS_PASSED", run.Status)
}

func TestFleetNodesReturnsLocalHost(t *testing.T) {
	service := internal.New(strategyregistry.New(fakes.New("phone-1", strategy.StatusAvailable, strategy.CapInput)))
	router := mux.NewRouter()
	Module(service).Mount(router)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/fleet/nodes", nil))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var body struct {
		Nodes []struct {
			ID         string   `json:"id"`
			Substrates []string `json:"substrates"`
		} `json:"nodes"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.Len(t, body.Nodes, 1)
	require.Equal(t, "local", body.Nodes[0].ID)
	require.Contains(t, body.Nodes[0].Substrates, "host-native")
}

func TestFleetDispatchRefusesDeviceWithoutHostNode(t *testing.T) {
	service := internal.New(strategyregistry.New(fakes.New("phone-1", strategy.StatusAvailable, strategy.CapInput)))
	router := mux.NewRouter()
	Module(service).Mount(router)

	// A device with no remote host node is refused: it must run locally.
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/fleet/dispatch", strings.NewReader(`{"device_id":"ghost","verb":"device list"}`)))
	require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), "device_has_no_host_node")
}

func TestFleetDevicesIncludesLocalHost(t *testing.T) {
	service := internal.New(strategyregistry.New(fakes.New("phone-1", strategy.StatusAvailable, strategy.CapInput)))
	router := mux.NewRouter()
	Module(service).Mount(router)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/fleet/devices", nil))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), `"node_id":"local"`)
}

func TestFleetDeviceStateRefusesUnknownDevice(t *testing.T) {
	service := internal.New(strategyregistry.New(fakes.New("phone-1", strategy.StatusAvailable, strategy.CapInput)))
	router := mux.NewRouter()
	Module(service).Mount(router)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/fleet/device-state", strings.NewReader(`{"device_id":"ghost","lease_token":"t"}`)))
	require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), "remote_device_state_unavailable")
}

func TestFleetArtifactRefusesWithoutBridge(t *testing.T) {
	service := internal.New(strategyregistry.New(fakes.New("phone-1", strategy.StatusAvailable, strategy.CapInput)))
	router := mux.NewRouter()
	Module(service).Mount(router)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/fleet/artifact?ref=bridge://run/run-1/frame.png", nil))
	require.Equal(t, http.StatusServiceUnavailable, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), "fleet_artifacts_unavailable")
}
