package control

import (
	"encoding/json"
	"fmt"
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

func TestSkillCatalogAndSessionSkillHTTP(t *testing.T) {
	fixture := &sessionHandlerFixture{Strategy: fakes.New("session-skill-handler", strategy.StatusAvailable, strategy.CapInput, strategy.CapScreenshot, strategy.CapSemanticTree)}
	service := internal.New(strategyregistry.New(fixture))
	require.NotEmpty(t, service.Devices(t.Context()))
	router := mux.NewRouter()
	Module(service).Mount(router)

	call := func(method, path, body string, expected int) map[string]any {
		t.Helper()
		response := httptest.NewRecorder()
		router.ServeHTTP(response, scopedControlRequest(method, path, body))
		require.Equal(t, expected, response.Code, response.Body.String())
		var decoded map[string]any
		if response.Body.Len() > 0 {
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &decoded))
		}
		return decoded
	}

	catalog := call(http.MethodGet, "/api/v1/skills", "", http.StatusOK)
	require.Equal(t, 1.0, catalog["catalog_version"])
	require.NotEmpty(t, catalog["skills"].([]any))
	foundSettle := false
	for _, raw := range catalog["skills"].([]any) {
		skill := raw.(map[string]any)
		if skill["id"] == "settle" {
			foundSettle = true
		}
	}
	require.True(t, foundSettle)

	one := call(http.MethodGet, "/api/v1/skills/settle", "", http.StatusOK)
	require.Equal(t, "settle", one["skill"].(map[string]any)["id"])
	call(http.MethodGet, "/api/v1/skills/not-declared", "", http.StatusNotFound)

	created := call(http.MethodPost, "/api/v1/agent-sessions", `{"device_id":"session-phone","goal":"Use skills","modalities":["state"]}`, http.StatusCreated)
	id := created["session"].(map[string]any)["id"].(string)

	projected := call(http.MethodGet, "/api/v1/agent-sessions/"+id+"/skills", "", http.StatusOK)
	require.Equal(t, id, projected["session_id"])
	revision := projected["revision"].(float64)
	require.Greater(t, revision, 1.0)
	byID := map[string]map[string]any{}
	for _, raw := range projected["skills"].([]any) {
		view := raw.(map[string]any)
		byID[view["id"].(string)] = view
	}
	require.Equal(t, true, byID["settle"]["applicable"])
	require.Equal(t, true, byID["select-control"]["applicable"])
	require.Equal(t, false, byID["launch-app"]["applicable"])
	require.NotEmpty(t, byID["launch-app"]["gaps"])

	ran := call(http.MethodPost, "/api/v1/agent-sessions/"+id+"/skill",
		fmt.Sprintf(`{"skill":"settle","arguments":{"settle_ms":1,"count":2},"expected_revision":%d}`, int64(revision)), http.StatusOK)
	outcomes := ran["outcomes"].([]any)
	require.Len(t, outcomes, 2)
	for _, raw := range outcomes {
		require.Equal(t, "passed", raw.(map[string]any)["status"])
	}
	session := ran["session"].(map[string]any)
	require.Greater(t, session["revision"].(float64), 1.0)
	events := session["events"].([]any)
	var skillEvent map[string]any
	for _, raw := range events {
		event := raw.(map[string]any)
		if event["type"] == "skill_executed" {
			skillEvent = event["detail"].(map[string]any)
		}
	}
	require.NotNil(t, skillEvent)
	require.Equal(t, "settle", skillEvent["skill"])
	require.Equal(t, "catalog", skillEvent["source"])

	missingRevision := call(http.MethodPost, "/api/v1/agent-sessions/"+id+"/skill",
		`{"skill":"settle"}`, http.StatusBadRequest)
	require.Equal(t, "agent_session_failed", missingRevision["code"])
	inapplicable := call(http.MethodPost, "/api/v1/agent-sessions/"+id+"/skill",
		fmt.Sprintf(`{"skill":"launch-app","arguments":{"package":"com.example.app"},"expected_revision":%d}`, int64(revision)), http.StatusBadRequest)
	require.Contains(t, inapplicable["message"], "not applicable")

	forbidden := httptest.NewRecorder()
	router.ServeHTTP(forbidden, httptest.NewRequest(http.MethodGet, "/api/v1/agent-sessions/"+id+"/skills", nil))
	require.Equal(t, http.StatusForbidden, forbidden.Code)
}
