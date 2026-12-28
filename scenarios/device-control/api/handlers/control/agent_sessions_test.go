package control

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"

	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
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
	call(http.MethodPost, "/api/v1/agent-sessions/"+id+"/plan", `{bad`, http.StatusBadRequest)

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
	runtimeMissingRevision := call(http.MethodPost, "/api/v1/agent-sessions/"+id+"/runtime", `{"variant":"alternate"}`, http.StatusBadRequest)
	require.Equal(t, "agent_session_failed", runtimeMissingRevision["code"])
	runtimeStale := call(http.MethodPost, "/api/v1/agent-sessions/"+id+"/runtime", `{"variant":"alternate","expected_revision":999}`, http.StatusConflict)
	require.Equal(t, "agent_session_stale", runtimeStale["code"])
	runMissingSkill := call(http.MethodPost, "/api/v1/agent-sessions/"+id+"/run", `{"expected_revision":1}`, http.StatusBadRequest)
	require.Equal(t, "agent_session_failed", runMissingSkill["code"])
	call(http.MethodPost, "/api/v1/agent-sessions/"+id+"/take-over", `{}`, http.StatusOK)
	call(http.MethodPost, "/api/v1/agent-sessions/"+id+"/release", `{}`, http.StatusOK)
	call(http.MethodPost, "/api/v1/agent-sessions/"+id+"/cancel", `{}`, http.StatusOK)
	call(http.MethodPost, "/api/v1/agent-sessions/"+id+"/resume", `{}`, http.StatusConflict)

	configured := call(http.MethodPost, "/api/v1/agent-sessions/"+id+"/configure", `{"goal":"Too late"}`, http.StatusConflict)
	require.Equal(t, "agent_session_state", configured["code"])
	call(http.MethodGet, "/api/v1/agent-sessions/missing", "", http.StatusNotFound)
	call(http.MethodPost, "/api/v1/agent-sessions/missing/plan", `{}`, http.StatusNotFound)
	call(http.MethodGet, "/api/v1/agent-sessions", "", http.StatusOK)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/agent-sessions", nil))
	require.Equal(t, http.StatusForbidden, response.Code)
}

type failedProbePlanner struct{}

func (failedProbePlanner) Plan(ctx context.Context, world internalflows.AgentWorld) (internalflows.AgentPlan, error) {
	plan, _, err := failedProbePlanner{}.PlanWithEvidence(ctx, world)
	return plan, err
}

func (failedProbePlanner) PlanWithEvidence(context.Context, internalflows.AgentWorld) (internalflows.AgentPlan, *internalflows.AgentInferenceEvidence, error) {
	return internalflows.AgentPlan{}, &internalflows.AgentInferenceEvidence{
		Role: internalflows.AgentPlanRole, Provider: "fixture", Model: "fixture-model",
		GatewayCallAttempted: true, ProviderCallsMade: 2, PlannerAttempts: 2,
		ValidationErrors: []string{"agent key requires a value and no action", "agent wait value must be settle milliseconds from 0 to 60000"},
	}, fmt.Errorf("agent wait value must be settle milliseconds from 0 to 60000")
}

func TestAgentSessionPlannerProbeFailureIncludesEvidence(t *testing.T) {
	fixture := &sessionHandlerFixture{Strategy: fakes.New("session-probe-handler", strategy.StatusAvailable, strategy.CapInput, strategy.CapScreenshot, strategy.CapSemanticTree)}
	service := internal.New(strategyregistry.New(fixture))
	require.NotEmpty(t, service.Devices(context.Background()))
	service.SetAgentPlanner(failedProbePlanner{})
	router := mux.NewRouter()
	Module(service).Mount(router)
	created := httptest.NewRecorder()
	router.ServeHTTP(created, scopedControlRequest(http.MethodPost, "/api/v1/agent-sessions", `{"device_id":"session-phone","goal":"Open settings","modalities":["state","semantics"]}`))
	require.Equal(t, http.StatusCreated, created.Code, created.Body.String())
	var createdBody struct {
		Session struct {
			ID string `json:"id"`
		} `json:"session"`
	}
	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &createdBody))

	response := httptest.NewRecorder()
	router.ServeHTTP(response, scopedControlRequest(http.MethodPost, "/api/v1/agent-sessions/"+createdBody.Session.ID+"/plan", `{}`))
	require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
	var decoded struct {
		Code  string                            `json:"code"`
		Probe internal.AgentSessionPlannerProbe `json:"probe"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &decoded))
	require.Equal(t, "agent_session_failed", decoded.Code)
	require.NotNil(t, decoded.Probe.Evidence)
	require.Equal(t, 2, decoded.Probe.Evidence.PlannerAttempts)
	require.Equal(t, int32(2), decoded.Probe.Evidence.ProviderCallsMade)
	require.Len(t, decoded.Probe.Evidence.ValidationErrors, 2)
}

func TestAgentSessionFollowHTTPStreamSwitchesLive(t *testing.T) {
	fixture := &sessionHandlerFixture{Strategy: fakes.New("session-follow-handler", strategy.StatusAvailable, strategy.CapInput, strategy.CapScreenshot, strategy.CapSemanticTree)}
	service := internal.New(strategyregistry.New(fixture))
	require.NotEmpty(t, service.Devices(context.Background()))
	router := mux.NewRouter()
	Module(service).Mount(router)
	var routerWithOperator http.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal := identity.Principal{
			Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator, Verified: true,
			Subject: "operator", Scopes: []string{"device-control:read", "device-control:write"},
		}
		router.ServeHTTP(w, r.WithContext(identity.WithPrincipal(r.Context(), principal)))
	})
	server := httptest.NewServer(routerWithOperator)
	defer server.Close()

	created := httptest.NewRecorder()
	router.ServeHTTP(created, scopedControlRequest(http.MethodPost, "/api/v1/agent-sessions", `{"device_id":"session-phone","goal":"Inspect","modalities":["semantics"]}`))
	require.Equal(t, http.StatusCreated, created.Code, created.Body.String())
	var createdBody struct {
		Session struct {
			ID string `json:"id"`
		} `json:"session"`
	}
	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &createdBody))
	id := createdBody.Session.ID
	require.NotEmpty(t, id)

	streamCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	request, err := http.NewRequestWithContext(streamCtx, http.MethodGet, server.URL+"/api/v1/agent-sessions/"+id+"/follow?modality=semantics&interval_ms=250", nil)
	require.NoError(t, err)
	response, err := server.Client().Do(request)
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	require.Contains(t, response.Header.Get("Content-Type"), "text/event-stream")

	reader := bufio.NewReader(response.Body)
	readEvent := func() internal.ObservationEvent {
		t.Helper()
		for {
			line, readErr := reader.ReadString('\n')
			require.NoError(t, readErr)
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			var event internal.ObservationEvent
			require.NoError(t, json.Unmarshal([]byte(strings.TrimSpace(strings.TrimPrefix(line, "data: "))), &event))
			return event
		}
	}
	selection := readEvent()
	require.Equal(t, internal.ModalitySelection, selection.Modality)
	require.Contains(t, string(selection.Data), "semantics")
	snapshot := readEvent()
	require.Equal(t, strategy.ModalitySemantics, snapshot.Modality)
	require.Equal(t, internal.ObservationKindSnapshot, snapshot.Kind)

	switchRequest := httptest.NewRecorder()
	router.ServeHTTP(switchRequest, scopedControlRequest(http.MethodPost, "/api/v1/agent-sessions/"+id+"/observe", `{"modalities":["state"]}`))
	require.Equal(t, http.StatusOK, switchRequest.Code, switchRequest.Body.String())
	selection = readEvent()
	require.Equal(t, internal.ModalitySelection, selection.Modality)
	require.Contains(t, string(selection.Data), "state")
	stateSnapshot := readEvent()
	require.Equal(t, strategy.ModalityState, stateSnapshot.Modality)
	require.Equal(t, internal.ObservationKindSnapshot, stateSnapshot.Kind)
	cancel()

	// Validation and authorization happen before the streaming response commits.
	invalid := httptest.NewRecorder()
	router.ServeHTTP(invalid, scopedControlRequest(http.MethodGet, "/api/v1/agent-sessions/"+id+"/follow?modality=unknown", ""))
	require.Equal(t, http.StatusBadRequest, invalid.Code)
	logs := httptest.NewRecorder()
	router.ServeHTTP(logs, scopedControlRequest(http.MethodGet, "/api/v1/agent-sessions/"+id+"/follow?modality=logs", ""))
	require.Equal(t, http.StatusBadRequest, logs.Code)
	missing := httptest.NewRecorder()
	router.ServeHTTP(missing, scopedControlRequest(http.MethodGet, "/api/v1/agent-sessions/missing/follow", ""))
	require.Equal(t, http.StatusNotFound, missing.Code)
	forbidden := httptest.NewRecorder()
	router.ServeHTTP(forbidden, httptest.NewRequest(http.MethodGet, "/api/v1/agent-sessions/"+id+"/follow", nil))
	require.Equal(t, http.StatusForbidden, forbidden.Code)
}
