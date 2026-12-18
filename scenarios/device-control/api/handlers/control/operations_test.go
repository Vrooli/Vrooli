package control

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

// The operations endpoint exposes the native step catalog with each step's
// requirement, so a caller can plan flows without parsing documentation.
func TestListOperationsReturnsTheStepCatalog(t *testing.T) {
	router := mux.NewRouter()
	Module(internal.New(strategyregistry.New())).Mount(router)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/operations", nil))
	require.Equal(t, http.StatusOK, response.Code)

	var body struct {
		Operations []struct {
			Kind        string `json:"kind"`
			Requirement string `json:"requirement"`
			Agent       string `json:"agent"`
		} `json:"operations"`
		Contracts []struct {
			Capability string `json:"capability"`
			Required   string `json:"required"`
		} `json:"capability_contracts"`
		Capabilities []string `json:"capabilities"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.NotEmpty(t, body.Operations)

	requirement := map[string]string{}
	for _, op := range body.Operations {
		requirement[op.Kind] = op.Requirement
	}
	require.Equal(t, "Bounded `settle_ms`", requirement["wait"])
	require.NotEmpty(t, requirement["tap"])
	require.NotEmpty(t, requirement["install"])

	// The capability contracts name the executor interface each capability needs.
	contract := map[string]string{}
	for _, c := range body.Contracts {
		contract[c.Capability] = c.Required
	}
	require.Equal(t, "Observer", contract["screenshot"])
	require.Equal(t, "MediaController", contract["media"])
	require.Contains(t, body.Capabilities, "screenshot")
	require.Contains(t, body.Capabilities, "controller-state")
}
