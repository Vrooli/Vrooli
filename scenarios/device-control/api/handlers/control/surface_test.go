package control

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

// The surface endpoint composes the operation and observation catalogs into one
// per-device read: executable steps, each modality's availability, and the
// device identity.
func TestDeviceSurfaceHandlerReturnsStepsAndObservations(t *testing.T) {
	adapter := &streamFixture{Strategy: fakes.New("stream-fixture", strategy.StatusAvailable, strategy.CapSemanticTree)}
	service := internal.New(strategyregistry.New(adapter))
	require.NotEmpty(t, service.Devices(context.Background()))

	router := mux.NewRouter()
	Module(service).Mount(router)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/devices/stream-device/surface", nil))
	require.Equal(t, http.StatusOK, response.Code)

	var body struct {
		Device struct {
			ID string `json:"id"`
		} `json:"device"`
		Transports []struct {
			Transport       string   `json:"transport"`
			ExecutableSteps []string `json:"executable_steps"`
			Observations    []struct {
				Modality  string `json:"modality"`
				Available bool   `json:"available"`
			} `json:"observations"`
		} `json:"transports"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.Equal(t, "stream-device", body.Device.ID)
	require.Len(t, body.Transports, 1)
	require.Contains(t, body.Transports[0].ExecutableSteps, "semantic-assert")

	available := map[string]bool{}
	for _, observation := range body.Transports[0].Observations {
		available[observation.Modality] = observation.Available
	}
	require.True(t, available["semantics"])
	require.True(t, available["state"])
}

func TestDeviceSurfaceHandlerRejectsUnknownDevice(t *testing.T) {
	router := mux.NewRouter()
	Module(internal.New(strategyregistry.New())).Mount(router)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/devices/missing/surface", nil))
	require.Equal(t, http.StatusNotFound, response.Code)
}
