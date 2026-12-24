package benchmarks

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"

	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/benchmarks"
)

func TestRouteBoundExperimentHandlerFailsClosedForUnknownDecision(t *testing.T) {
	catalog, err := internal.LoadCatalog("")
	require.NoError(t, err)
	service := internal.NewService(catalog, internal.NewPlaygroundOracle(), nil, nil)
	router := mux.NewRouter()
	Module(service).Mount(router)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/experiments", `{"route_decision_id":"missing"}`))
	require.Equal(t, http.StatusNotFound, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), "route_decision_not_found")

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/experiments", `{"route_note":"orphan"}`))
	require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), "invalid_experiment")
}
