package main

import (
	"net/http"
	"testing"

	"github.com/vrooli/scenarios/api-library/api/internal/testutil"
)

func TestCatalogStatusLifecycle(t *testing.T) {
	env := setupTestEnvironment(t)
	api := setupTestAPI(t, env.DB, "Status lifecycle")

	for _, status := range []string{"beta", "deprecated", "sunset", "active"} {
		response := callHandler(t, env.Router.ServeHTTP, testutil.Request{
			Method: http.MethodPut,
			Path:   "/api/v1/apis/" + api.API.ID + "/status",
			Body:   map[string]any{"status": status},
		})
		if response.Code != http.StatusOK {
			t.Fatalf("status %q update = %d: %s", status, response.Code, response.Body.String())
		}
	}

	response := callHandler(t, env.Router.ServeHTTP, testutil.Request{
		Method: http.MethodPut,
		Path:   "/api/v1/apis/" + api.API.ID + "/status",
		Body:   map[string]any{"status": "unknown"},
	})
	if response.Code != http.StatusBadRequest {
		t.Fatalf("invalid status update = %d, want 400", response.Code)
	}
}
