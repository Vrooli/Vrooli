package pipeline

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
)

// Keep the supported local JSON seam exercised through the mounted API. The
// business-method tests below do not catch a route disappearing from Module.
func TestLocalReadinessAndComposeRoutes(t *testing.T) {
	h := newHandler(fixtureRoot(t, true), nil, nil)
	router := mux.NewRouter()
	h.Module().Mount(router)

	readinessResponse := httptest.NewRecorder()
	router.ServeHTTP(readinessResponse, httptest.NewRequest(http.MethodGet, "/api/v1/readiness", nil))
	if readinessResponse.Code != http.StatusOK {
		t.Fatalf("readiness status = %d, body=%s", readinessResponse.Code, readinessResponse.Body.String())
	}
	var readiness []struct {
		Scenario string `json:"scenario"`
		Eligible bool   `json:"eligible"`
	}
	if err := json.Unmarshal(readinessResponse.Body.Bytes(), &readiness); err != nil {
		t.Fatalf("decode readiness response: %v", err)
	}
	foundEligible := false
	for _, item := range readiness {
		if item.Scenario == "fixture" && item.Eligible {
			foundEligible = true
		}
	}
	if !foundEligible {
		t.Fatalf("readiness did not report eligible fixture: %s", readinessResponse.Body.String())
	}

	composeBody, err := json.Marshal(map[string]string{"scenario": "fixture", "source_revision": "local-api-test"})
	if err != nil {
		t.Fatal(err)
	}
	composeResponse := httptest.NewRecorder()
	router.ServeHTTP(composeResponse, httptest.NewRequest(http.MethodPost, "/api/v1/package/compose", bytes.NewReader(composeBody)))
	if composeResponse.Code != http.StatusOK {
		t.Fatalf("compose status = %d, body=%s", composeResponse.Code, composeResponse.Body.String())
	}
	var payload struct {
		Package struct {
			ID             string `json:"id"`
			Scenario       string `json:"scenario"`
			SourceRevision string `json:"source_revision"`
			Digest         string `json:"digest"`
		} `json:"package"`
	}
	if err := json.Unmarshal(composeResponse.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode compose response: %v", err)
	}
	if payload.Package.ID == "" || payload.Package.Scenario != "fixture" || payload.Package.SourceRevision != "local-api-test" || payload.Package.Digest == "" {
		t.Fatalf("compose response lost package identity: %s", composeResponse.Body.String())
	}
}
