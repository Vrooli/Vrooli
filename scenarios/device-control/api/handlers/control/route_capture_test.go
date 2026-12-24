package control

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"

	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/routecapture"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

type handlerRouteSink struct {
	mu         sync.Mutex
	runtime    routecapture.Runtime
	runtimeErr error
	outcomes   []routecapture.Outcome
}

func (s *handlerRouteSink) BindRouteDecision(_ context.Context, decisionID string) (routecapture.Binding, error) {
	if decisionID == "missing" {
		return routecapture.Binding{}, routecapture.ErrDecisionNotFound
	}
	return routecapture.Binding{
		DecisionID: decisionID, BenchmarkID: "sample", PolicyID: "global",
		SelectedConfigKey: "model", Metric: routecapture.Metric{Name: "score", Unit: "points", Direction: "higher"},
	}, nil
}

func (s *handlerRouteSink) ResolveRouteRuntime(ctx context.Context, decisionID string) (routecapture.Binding, routecapture.Runtime, error) {
	binding, err := s.BindRouteDecision(ctx, decisionID)
	if err != nil {
		return routecapture.Binding{}, routecapture.Runtime{}, err
	}
	if s.runtimeErr != nil {
		return routecapture.Binding{}, routecapture.Runtime{}, s.runtimeErr
	}
	return binding, s.runtime, nil
}

func (s *handlerRouteSink) RecordRouteOutcome(_ context.Context, outcome routecapture.Outcome) (routecapture.Receipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.outcomes = append(s.outcomes, outcome)
	return routecapture.Receipt{FeedbackID: "feedback-1", DecisionID: outcome.DecisionID, Source: outcome.Source, SourceID: outcome.SourceID, Reward: 1, Regret: 0, Optimal: true, ModelVersion: 1}, nil
}

func TestFlowAndAgentSessionHandlersRouteCapture(t *testing.T) {
	fixture := &sessionHandlerFixture{Strategy: fakes.New("route-handler", strategy.StatusAvailable, strategy.CapInput, strategy.CapScreenshot, strategy.CapSemanticTree)}
	service := internal.New(strategyregistry.New(fixture))
	require.NotEmpty(t, service.Devices(context.Background()))
	sink := &handlerRouteSink{}
	service.SetRouteOutcomeSink(sink)
	router := mux.NewRouter()
	Module(service).Mount(router)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, scopedControlRequest(http.MethodPost, "/api/v1/flows/run", `{"device_id":"session-phone","flow":{"steps":[{"id":"home","kind":"key","target":"KEYCODE_HOME"}]},"route":{"decision_id":"missing","metric":12}}`))
	require.Equal(t, http.StatusNotFound, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), "route_decision_not_found")
	require.Empty(t, sink.outcomes)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedControlRequest(http.MethodPost, "/api/v1/flows/run", `{"device_id":"session-phone","flow":{"steps":[{"id":"home","kind":"key","target":"KEYCODE_HOME"}]},"route":{"decision_id":"decision-1","metric":12.5,"note":"handler live"}}`))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var body map[string]any
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	capture, ok := body["route_capture"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "feedback-1", capture["feedback_id"])
	require.Equal(t, "flow", capture["source"])
	require.Len(t, sink.outcomes, 1)
	require.Equal(t, 12.5, *sink.outcomes[0].Metric)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedControlRequest(http.MethodPost, "/api/v1/agent-sessions", `{"device_id":"session-phone","goal":"Inspect","modalities":["state"]}`))
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	var created struct {
		Session struct {
			ID       string `json:"id"`
			Revision int64  `json:"revision"`
		} `json:"session"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &created))
	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedControlRequest(http.MethodPost, "/api/v1/agent-sessions/"+created.Session.ID+"/run",
		`{"expected_revision":1,"skill_available":true,"route":{"decision_id":"missing"}}`))
	require.Equal(t, http.StatusNotFound, response.Code, response.Body.String())
	require.Contains(t, strings.ToLower(response.Body.String()), "route decision not found")

	// A selected controller that cannot drive a live session or conflicts with
	// explicit run settings fails closed with a typed error code.
	sink.runtimeErr = routecapture.ErrRuntimeNotApplicable
	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedControlRequest(http.MethodPost, "/api/v1/agent-sessions/"+created.Session.ID+"/run",
		`{"expected_revision":1,"skill_available":true,"route":{"decision_id":"decision-1"}}`))
	require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), "route_runtime_not_applicable")
	sink.runtimeErr = routecapture.ErrRuntimeConflict
	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedControlRequest(http.MethodPost, "/api/v1/agent-sessions/"+created.Session.ID+"/run",
		`{"expected_revision":1,"skill_available":true,"planning_mode":"automatic","route":{"decision_id":"decision-1"}}`))
	require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), "route_runtime_conflict")
	sink.runtimeErr = nil

	// A deployable selected runtime is applied and recorded on the session run.
	sink.runtime = routecapture.Runtime{
		PlanningMode: routecapture.PlanningModeDirect, ObservationPreference: routecapture.ObservationSemanticOnly,
		MaxIterations: 2, MaxDurationMS: 5000,
	}
	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedControlRequest(http.MethodPost, "/api/v1/agent-sessions/"+created.Session.ID+"/run",
		`{"expected_revision":`+strconv.FormatInt(created.Session.Revision, 10)+`,"skill_available":true,"route":{"decision_id":"decision-1"}}`))
	require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
	require.Eventually(t, func() bool {
		get := httptest.NewRecorder()
		router.ServeHTTP(get, scopedControlRequest(http.MethodGet, "/api/v1/agent-sessions/"+created.Session.ID, ``))
		if get.Code != http.StatusOK {
			return false
		}
		var snapshot struct {
			Session struct {
				ActiveRunID string `json:"active_run_id"`
				Runs        []struct {
					State   string                `json:"state"`
					Runtime *routecapture.Runtime `json:"runtime"`
				} `json:"runs"`
			} `json:"session"`
		}
		if json.Unmarshal(get.Body.Bytes(), &snapshot) != nil || len(snapshot.Session.Runs) != 1 || snapshot.Session.Runs[0].State == "running" {
			return false
		}
		runtime := snapshot.Session.Runs[0].Runtime
		return snapshot.Session.ActiveRunID == "" && runtime != nil &&
			runtime.PlanningMode == routecapture.PlanningModeDirect &&
			runtime.ObservationPreference == routecapture.ObservationSemanticOnly &&
			runtime.MaxIterations == 2 && runtime.MaxDurationMS == 5000
	}, 5*time.Second, 20*time.Millisecond)

	// Without a configured sink, a route-bound request fails closed.
	unwired := internal.New(strategyregistry.New(fixture))
	unwiredRouter := mux.NewRouter()
	Module(unwired).Mount(unwiredRouter)
	response = httptest.NewRecorder()
	unwiredRouter.ServeHTTP(response, scopedControlRequest(http.MethodPost, "/api/v1/flows/run", `{"device_id":"session-phone","flow":{"steps":[{"id":"home","kind":"key","target":"KEYCODE_HOME"}]},"route":{"decision_id":"decision-1"}}`))
	require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), "invalid_route_capture")
}
