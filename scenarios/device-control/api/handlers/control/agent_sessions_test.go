package control

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"

	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

type sessionHandlerFixture struct {
	*fakes.Strategy
}

func (f *sessionHandlerFixture) Enumerate(context.Context) ([]strategy.Device, error) {
	return []strategy.Device{{ID: "session-phone", Serial: "serial", IdentityKey: "serial", IdentityKind: "adb-serial", StrategyID: f.ID(), Transport: "usb", Health: strategy.StatusAvailable}}, nil
}

func (f *sessionHandlerFixture) ReadState(context.Context) (strategy.DeviceState, error) {
	return strategy.DeviceState{ForegroundPackage: "com.example.app", ScreenState: "on", LockState: "unlocked"}, nil
}

func (f *sessionHandlerFixture) ObserveSemantics(context.Context) (strategy.SemanticSnapshot, error) {
	return strategy.SemanticSnapshot{Source: "fixture", ObservedAt: time.Now().UTC(), Elements: []strategy.SemanticElement{{Text: "Settings", ResourceID: "settings", Clickable: true, Enabled: true}}}, nil
}

func scopedControlRequest(method, path, body string) *http.Request {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	principal := identity.Principal{
		Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator, Verified: true,
		Subject: "operator", Scopes: []string{"device-control:read", "device-control:write"},
	}
	return request.WithContext(identity.WithPrincipal(request.Context(), principal))
}

func TestAgentSessionHTTPLifecycleAndOwnerBoundary(t *testing.T) {
	fixture := &sessionHandlerFixture{Strategy: fakes.New("session-handler", strategy.StatusAvailable, strategy.CapInput, strategy.CapScreenshot, strategy.CapSemanticTree)}
	service := internal.New(strategyregistry.New(fixture))
	require.NotEmpty(t, service.Devices(context.Background()))
	router := mux.NewRouter()
	Module(service).Mount(router)

	call := func(method, path, body string, expected int) map[string]any {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, scopedControlRequest(method, path, body))
		require.Equal(t, expected, response.Code, response.Body.String())
		var decoded map[string]any
		if response.Body.Len() > 0 {
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &decoded))
		}
		return decoded
	}

	created := call(http.MethodPost, "/api/v1/agent-sessions", `{"device_id":"session-phone","goal":"Open settings","modalities":["state","semantics"],"context":{"platform":"android"}}`, http.StatusCreated)
	session := created["session"].(map[string]any)
	id := session["id"].(string)
	require.Equal(t, "active", session["state"])

	list := call(http.MethodGet, "/api/v1/agent-sessions", "", http.StatusOK)
	require.Len(t, list["sessions"].([]any), 1)

	observed := call(http.MethodPost, "/api/v1/agent-sessions/"+id+"/observe", `{}`, http.StatusOK)
	observation := observed["observation"].(map[string]any)
	modalities := observation["modalities"].([]any)
	require.Len(t, modalities, 2)
	require.Equal(t, "available", modalities[1].(map[string]any)["status"])

	steered := call(http.MethodPost, "/api/v1/agent-sessions/"+id+"/steer", `{"instruction":"Use dark mode"}`, http.StatusOK)
	require.Len(t, steered["session"].(map[string]any)["steering"].([]any), 1)

	call(http.MethodPost, "/api/v1/agent-sessions/"+id+"/pause", `{}`, http.StatusOK)
	call(http.MethodPost, "/api/v1/agent-sessions/"+id+"/act", `{"actions":[{"kind":"key","target":"KEYCODE_BACK"}],"expected_revision":1}`, http.StatusConflict)
	call(http.MethodPost, "/api/v1/agent-sessions/"+id+"/resume", `{}`, http.StatusOK)
	stale := call(http.MethodPost, "/api/v1/agent-sessions/"+id+"/act", `{"actions":[{"kind":"key","target":"KEYCODE_BACK"}],"expected_revision":1}`, http.StatusConflict)
	require.Equal(t, "agent_session_stale", stale["code"])
	runMissingRevision := call(http.MethodPost, "/api/v1/agent-sessions/"+id+"/run", `{"skill_available":true}`, http.StatusBadRequest)
	require.Equal(t, "agent_session_failed", runMissingRevision["code"])
	runMissingSkill := call(http.MethodPost, "/api/v1/agent-sessions/"+id+"/run", `{"expected_revision":1}`, http.StatusBadRequest)
	require.Equal(t, "agent_session_failed", runMissingSkill["code"])
	call(http.MethodPost, "/api/v1/agent-sessions/"+id+"/take-over", `{}`, http.StatusOK)
	call(http.MethodPost, "/api/v1/agent-sessions/"+id+"/release", `{}`, http.StatusOK)
	call(http.MethodPost, "/api/v1/agent-sessions/"+id+"/cancel", `{}`, http.StatusOK)
	call(http.MethodPost, "/api/v1/agent-sessions/"+id+"/resume", `{}`, http.StatusConflict)

	configured := call(http.MethodPost, "/api/v1/agent-sessions/"+id+"/configure", `{"goal":"Too late"}`, http.StatusConflict)
	require.Equal(t, "agent_session_state", configured["code"])
	call(http.MethodGet, "/api/v1/agent-sessions/missing", "", http.StatusNotFound)
	call(http.MethodGet, "/api/v1/agent-sessions", "", http.StatusOK)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/agent-sessions", nil))
	require.Equal(t, http.StatusForbidden, response.Code)
}
