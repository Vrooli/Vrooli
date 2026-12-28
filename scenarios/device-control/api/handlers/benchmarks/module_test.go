package benchmarks

import (
	"context"
	"database/sql"
	"encoding/json"
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/benchmarks"
	_ "modernc.org/sqlite"
)

type handlerSession struct {
	oracle *internal.PlaygroundOracle
	token  string
}

func (s *handlerSession) Navigate(_ context.Context, address string) error {
	parsed, err := url.Parse(address)
	if err != nil {
		return err
	}
	s.token = parsed.Query().Get("token")
	s.oracle.Register(s.token, "reaction-time", 1)
	s.oracle.ReportState(s.token, internal.PlaygroundState{Phase: "waiting", Sequence: 1})
	return nil
}

func (s *handlerSession) Click(context.Context, float64, float64) error {
	metric := 55.0
	s.oracle.ReportResult(s.token, internal.PlaygroundResult{Metric: &metric, Success: true})
	return nil
}

func (s *handlerSession) Text(context.Context, string) error { return nil }
func (s *handlerSession) Key(context.Context, string) error  { return nil }
func (s *handlerSession) Close(context.Context) error        { return nil }
func (s *handlerSession) Frame(context.Context) (image.Image, error) {
	img := image.NewRGBA(image.Rect(0, 0, 800, 600))
	for y := 220; y < 380; y++ {
		for x := 280; x < 520; x++ {
			img.Set(x, y, color.RGBA{31, 157, 85, 255})
		}
	}
	return img, nil
}

type handlerFactory struct{ oracle *internal.PlaygroundOracle }

func (f handlerFactory) Open(context.Context, string) (internal.ScriptedSession, error) {
	return &handlerSession{oracle: f.oracle}, nil
}

func scopedRequest(method, path, body string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	principal := identity.Principal{
		Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator, Verified: true,
		Subject: "operator", Scopes: []string{"device-control:read", "device-control:write"},
	}
	return req.WithContext(identity.WithPrincipal(req.Context(), principal))
}

func TestBenchmarkModuleExposesCatalogCreatesAndReadsExperiments(t *testing.T) {
	catalog, err := internal.LoadCatalog("")
	require.NoError(t, err)
	oracle := internal.NewPlaygroundOracle()
	service := internal.NewService(catalog, oracle, handlerFactory{oracle: oracle}, nil)
	router := mux.NewRouter()
	Module(service).Mount(router)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks", ""))
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), `"available":33`)
	require.Contains(t, response.Body.String(), `"architecture":10`)
	require.Contains(t, response.Body.String(), `"planned":0`)
	require.Contains(t, response.Body.String(), `"recommendations":{}`)
	require.Contains(t, response.Body.String(), `"playground_url":"/benchmarks/playground"`)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/benchmarks", nil))
	require.Equal(t, http.StatusForbidden, response.Code)

	body := `{"benchmarks":["reaction-time"],"controllers":[{"id":"frame","kind":"scripted-browser","options":{"observation":"frame","poll_ms":1}}],"policy":{"max_trials":1}}`
	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/experiments", body))
	require.Equal(t, http.StatusCreated, response.Code)
	var created internal.Experiment
	require.NoError(t, json.NewDecoder(strings.NewReader(response.Body.String())).Decode(&created))
	require.NotEmpty(t, created.ID)

	require.Eventually(t, func() bool {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/experiments/"+created.ID, ""))
		if response.Code != http.StatusOK {
			return false
		}
		var got internal.Experiment
		if json.NewDecoder(strings.NewReader(response.Body.String())).Decode(&got) != nil {
			return false
		}
		if got.Status != "completed" {
			return false
		}
		require.Len(t, got.Arms, 1)
		require.Equal(t, 1, got.Arms[0].TrialsRun)
		require.NotNil(t, got.Arms[0].MetricMedian)
		require.Equal(t, 55.0, *got.Arms[0].MetricMedian)
		require.NotEmpty(t, got.Environment["goos"])
		return true
	}, 5*time.Second, 10*time.Millisecond)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/experiments/missing", ""))
	require.Equal(t, http.StatusNotFound, response.Code)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/experiments", `{"benchmarks":["osworld"],"controllers":[{"kind":"external-command"}]}`))
	require.Equal(t, http.StatusBadRequest, response.Code)
}

func TestBenchmarkModuleSupportsOptimizationAndRoute(t *testing.T) {
	catalog, err := internal.LoadCatalog("")
	require.NoError(t, err)
	oracle := internal.NewPlaygroundOracle()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "benchmark-handlers.sqlite")+"?_pragma=busy_timeout(5000)")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(internal.Schema())
	require.NoError(t, err)
	service := internal.NewService(catalog, oracle, handlerFactory{oracle: oracle}, db)
	router := mux.NewRouter()
	Module(service).Mount(router)

	body := `{"benchmarks":["reaction-time"],"space":{"id":"reaction-grid","base":{"kind":"scripted-browser","options":{"observation":"frame","poll_ms":1}},"dimensions":[{"option":"poll_ms","values":[1,5]}],"max_candidates":2},"policy":{"max_trials":1}}`
	response := httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/optimize", body))
	require.Equal(t, http.StatusCreated, response.Code)
	var created internal.Experiment
	require.NoError(t, json.NewDecoder(strings.NewReader(response.Body.String())).Decode(&created))
	require.NotEmpty(t, created.ID)
	require.NotNil(t, created.Optimization)
	require.Equal(t, "reaction-grid", created.Optimization.SearchSpaceID)
	require.Equal(t, 2, created.Optimization.CandidateCount)
	require.Len(t, created.Arms, 2)

	require.Eventually(t, func() bool {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/experiments/"+created.ID, ""))
		if response.Code != http.StatusOK {
			return false
		}
		var got internal.Experiment
		if json.NewDecoder(strings.NewReader(response.Body.String())).Decode(&got) != nil {
			return false
		}
		return got.Status == "completed" && got.Optimization != nil && got.Optimization.SearchSpaceID == "reaction-grid"
	}, 5*time.Second, 10*time.Millisecond)

	route := func(query string) *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/reaction-time/route"+query, ""))
		return response
	}
	response = route("?require_target=true&max_wall_ms=100000")
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var decision internal.RouteDecision
	require.NoError(t, json.NewDecoder(strings.NewReader(response.Body.String())).Decode(&decision))
	require.True(t, decision.Routed)
	require.NotNil(t, decision.Selected)
	require.NotNil(t, decision.BestKnown)
	require.NotNil(t, decision.MetricGap)
	require.Equal(t, 0.0, *decision.MetricGap)
	require.Equal(t, 2, decision.Eligible)

	response = route("?allowed_kinds=ollama-browser")
	require.Equal(t, http.StatusOK, response.Code)
	decision = internal.RouteDecision{}
	require.NoError(t, json.NewDecoder(strings.NewReader(response.Body.String())).Decode(&decision))
	require.False(t, decision.Routed)
	require.Nil(t, decision.Selected)
	require.NotEmpty(t, decision.Rejected)

	require.Equal(t, http.StatusBadRequest, route("?max_wall_ms=not-a-number").Code)
	require.Equal(t, http.StatusBadRequest, route("?allowed_kinds=not-a-controller").Code)
	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/missing/route", ""))
	require.Equal(t, http.StatusNotFound, response.Code)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/optimize", `{"space":{"base":{"kind":"missing"}}}`))
	require.Equal(t, http.StatusBadRequest, response.Code)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/benchmarks/reaction-time/route", nil))
	require.Equal(t, http.StatusForbidden, response.Code)
}

func TestBenchmarkModuleScopesRoutingByContextAndExposesGraphComponents(t *testing.T) {
	catalog, err := internal.LoadCatalog("")
	require.NoError(t, err)
	oracle := internal.NewPlaygroundOracle()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "benchmark-context.sqlite")+"?_pragma=busy_timeout(5000)")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(internal.Schema())
	require.NoError(t, err)
	service := internal.NewService(catalog, oracle, handlerFactory{oracle: oracle}, db)
	router := mux.NewRouter()
	Module(service).Mount(router)

	catalogResponse := httptest.NewRecorder()
	router.ServeHTTP(catalogResponse, scopedRequest(http.MethodGet, "/api/v1/benchmarks", ""))
	require.Equal(t, http.StatusOK, catalogResponse.Code)
	require.Contains(t, catalogResponse.Body.String(), `"graph_components"`)
	require.Contains(t, catalogResponse.Body.String(), `"live_graph_components"`)
	require.Contains(t, catalogResponse.Body.String(), `"graph-browser"`)
	require.Contains(t, catalogResponse.Body.String(), `"context_help"`)
	require.Contains(t, catalogResponse.Body.String(), `"suites"`)
	require.Contains(t, catalogResponse.Body.String(), `"reactive-control"`)
	require.Contains(t, catalogResponse.Body.String(), `"optimization_spaces"`)
	require.Contains(t, catalogResponse.Body.String(), `"reaction-observation-grid"`)

	body := `{"benchmarks":["reaction-time"],"controllers":[{"id":"frame","kind":"scripted-browser","options":{"observation":"frame","poll_ms":1}}],"policy":{"max_trials":1},"context":{"platform":"linux","app":"chromium"}}`
	response := httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/experiments", body))
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	var created internal.Experiment
	require.NoError(t, json.NewDecoder(strings.NewReader(response.Body.String())).Decode(&created))
	require.Equal(t, "linux", created.Context["platform"])
	require.Eventually(t, func() bool {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/experiments/"+created.ID, ""))
		if response.Code != http.StatusOK {
			return false
		}
		var got internal.Experiment
		return json.NewDecoder(strings.NewReader(response.Body.String())).Decode(&got) == nil && got.Status == "completed"
	}, 5*time.Second, 10*time.Millisecond)

	route := func(query string) internal.RouteDecision {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/reaction-time/route"+query, ""))
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		var decision internal.RouteDecision
		require.NoError(t, json.NewDecoder(strings.NewReader(response.Body.String())).Decode(&decision))
		return decision
	}
	matched := route("?context=platform=linux,app=chromium")
	require.True(t, matched.Routed)
	require.Equal(t, "linux", matched.Context["platform"])
	unmatched := route("?context=platform=android")
	require.False(t, unmatched.Routed)
	require.Contains(t, unmatched.Reason, "in context platform=android")
	require.Equal(t, http.StatusBadRequest, func() int {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/reaction-time/route?context=broken", ""))
		return response.Code
	}())
	require.Equal(t, http.StatusBadRequest, func() int {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/experiments", `{"benchmarks":["reaction-time"],"controllers":[{"kind":"scripted-browser"}],"context":{"": "x"}}`))
		return response.Code
	}())
}

func TestBenchmarkModuleTracesAndOfflineReplay(t *testing.T) {
	catalog, err := internal.LoadCatalog("")
	require.NoError(t, err)
	oracle := internal.NewPlaygroundOracle()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "benchmark-traces.sqlite")+"?_pragma=busy_timeout(5000)")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(internal.Schema())
	require.NoError(t, err)
	service := internal.NewService(catalog, oracle, handlerFactory{oracle: oracle}, db)
	require.NoError(t, service.RecordTrace(context.Background(), internal.ObservationTrace{
		ID: "trace-handler", ExperimentID: "exp-1", BenchmarkID: "reaction-time",
		ControllerID: "frame", Trial: 1, Fixture: "reaction-time", Source: "frame",
		CreatedAt: time.Now().UTC(), Seen: 1,
		Entries: []internal.TraceEntry{{Sequence: 1, Phase: "ready", Positive: true}},
	}))
	router := mux.NewRouter()
	Module(service).Mount(router)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks", ""))
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), `"replay_detectors"`)
	require.Contains(t, response.Body.String(), `"green-target"`)
	require.Contains(t, response.Body.String(), `"replay_policies"`)
	require.Contains(t, response.Body.String(), `"heuristic-2048"`)
	require.Contains(t, response.Body.String(), `"replay_model_help"`)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/traces?experiment_id=exp-1", ""))
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), `"trace-handler"`)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/traces/trace-handler", ""))
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), `"fixture":"reaction-time"`)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/traces/missing", ""))
	require.Equal(t, http.StatusNotFound, response.Code)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/traces/trace-handler/replay", `{}`))
	require.Equal(t, http.StatusCreated, response.Code)
	require.Contains(t, response.Body.String(), `"green-target"`)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/traces/trace-handler/replay", `{"detectors":["brown-mole"]}`))
	require.Equal(t, http.StatusBadRequest, response.Code)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/traces/missing/replay", `{}`))
	require.Equal(t, http.StatusNotFound, response.Code)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/replays?trace_id=trace-handler", ""))
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), `"trace_id":"trace-handler"`)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/benchmarks/traces", nil))
	require.Equal(t, http.StatusForbidden, response.Code)
}

func TestBenchmarkModuleClosedLoopSimulations(t *testing.T) {
	catalog, err := internal.LoadCatalog("")
	require.NoError(t, err)
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "benchmark-simulations.sqlite")+"?_pragma=busy_timeout(5000)")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(internal.Schema())
	require.NoError(t, err)
	oracle := internal.NewPlaygroundOracle()
	service := internal.NewService(catalog, oracle, handlerFactory{oracle: oracle}, db)
	router := mux.NewRouter()
	Module(service).Mount(router)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks", ""))
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), `"simulators"`)
	require.Contains(t, response.Body.String(), `"default_max_steps"`)
	require.Contains(t, response.Body.String(), `"simulation_help"`)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/simulations",
		`{"fixture":"2048","policies":["heuristic-2048"],"seeds":[1]}`))
	require.Equal(t, http.StatusCreated, response.Code)
	var created internal.SimulationEvaluation
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &created))
	require.NotEmpty(t, created.ID)
	require.Equal(t, internal.SimulationModePolicies, created.Mode)
	require.Len(t, created.Trials, 1)
	require.Equal(t, "heuristic-2048", created.Trials[0].Policy)
	require.Equal(t, 256.0, created.Trials[0].Metric)
	require.Len(t, created.Policies, 1)
	require.NotNil(t, created.Policies[0].SuccessRate)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/simulations/"+created.ID, ""))
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), `"fixture":"2048"`)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/simulations?fixture=2048", ""))
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), created.ID)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/simulations",
		`{"fixture":"snake","seed":3,"actions":[{"action":"right"},{"action":"right"}]}`))
	require.Equal(t, http.StatusCreated, response.Code)
	require.Contains(t, response.Body.String(), `"mode":"actions"`)
	require.Contains(t, response.Body.String(), `"steps":2`)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/simulations",
		`{"fixture":"snake","policies":["heuristic-2048"]}`))
	require.Equal(t, http.StatusBadRequest, response.Code)
	require.Contains(t, response.Body.String(), `"invalid_simulation"`)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/simulations",
		`{"fixture":"snake","unknown_field":true}`))
	require.Equal(t, http.StatusBadRequest, response.Code)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/simulations",
		`{"trace_id":"missing-trace"}`))
	require.Equal(t, http.StatusNotFound, response.Code)
	require.Contains(t, response.Body.String(), `"trace_not_found"`)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/simulations/missing", ""))
	require.Equal(t, http.StatusNotFound, response.Code)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/benchmarks/simulations", strings.NewReader(`{"fixture":"2048"}`)))
	require.Equal(t, http.StatusForbidden, response.Code)
}

func TestBenchmarkModuleHeldOutRouteEvaluations(t *testing.T) {
	catalog, err := internal.LoadCatalog("")
	require.NoError(t, err)
	oracle := internal.NewPlaygroundOracle()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "benchmark-route-eval.sqlite")+"?_pragma=busy_timeout(5000)")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(internal.Schema())
	require.NoError(t, err)
	service := internal.NewService(catalog, oracle, handlerFactory{oracle: oracle}, db)
	router := mux.NewRouter()
	Module(service).Mount(router)

	catalogResponse := httptest.NewRecorder()
	router.ServeHTTP(catalogResponse, scopedRequest(http.MethodGet, "/api/v1/benchmarks", ""))
	require.Equal(t, http.StatusOK, catalogResponse.Code)
	require.Contains(t, catalogResponse.Body.String(), `"task_sets"`)
	require.Contains(t, catalogResponse.Body.String(), `"simulated-context-holdout-v1"`)
	require.Contains(t, catalogResponse.Body.String(), `"route_policies"`)
	require.Contains(t, catalogResponse.Body.String(), `"context-nearest"`)
	require.Contains(t, catalogResponse.Body.String(), `"route_evaluation_help"`)

	metric := func(value float64) *float64 { return &value }
	passed := func(value float64) internal.TrialResult {
		return internal.TrialResult{Outcome: internal.OutcomePassed, Success: true, Metric: metric(value), WallMS: 100, Actions: 1}
	}
	arm := func(id, kind string, value float64) internal.ArmState {
		return internal.ArmState{
			BenchmarkID: "2048", Status: "stopped", ValidTrials: 1, PassedTrials: 1,
			Controller:   internal.ControllerSpec{ID: id, Kind: kind},
			MetricMedian: metric(value), SuccessRate: metric(1),
			Trials: []internal.TrialResult{passed(value)},
		}
	}
	experiments := []internal.Experiment{
		{
			ID: "handler-train", Status: "completed", Context: map[string]string{"platform": "linux", "split": "train"},
			Arms: []internal.ArmState{
				arm("model", internal.ControllerOllamaBrowser, 512),
				arm("scripted", internal.ControllerScriptedBrowser, 256),
			},
		},
		{
			ID: "handler-holdout", Status: "completed", Context: map[string]string{"platform": "linux", "split": "holdout"},
			Arms: []internal.ArmState{
				arm("model", internal.ControllerOllamaBrowser, 64),
				arm("scripted", internal.ControllerScriptedBrowser, 256),
			},
		},
	}
	for _, exp := range experiments {
		raw, marshalErr := json.Marshal(exp)
		require.NoError(t, marshalErr)
		_, err = db.Exec(`INSERT INTO device_control_benchmark_experiments(id,status,request_json,experiment_json,events_json,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`,
			exp.ID, "completed", "{}", string(raw), "[]", "2026-12-23T00:00:00Z", "2026-12-23T00:00:00Z")
		require.NoError(t, err)
	}

	response := httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/route-evaluations", `{"task_set_id":"simulated-context-holdout-v1"}`))
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	var evaluation internal.RouteEvaluation
	require.NoError(t, json.NewDecoder(strings.NewReader(response.Body.String())).Decode(&evaluation))
	require.NotEmpty(t, evaluation.ID)
	require.Equal(t, "simulated-context-holdout-v1", evaluation.TaskSetID)
	require.Equal(t, 1, evaluation.TrainingExperiments)
	require.Equal(t, 1, evaluation.HoldoutExperiments)
	require.Equal(t, 1, evaluation.Tasks)
	require.Len(t, evaluation.Policies, 6)
	var policyIDs []string
	for _, policy := range evaluation.Policies {
		policyIDs = append(policyIDs, policy.PolicyID)
	}
	require.Contains(t, policyIDs, "context-tree")
	require.Contains(t, policyIDs, "context-linucb")
	// Training prefers the 512 model but the held-out task favors scripted.
	global := evaluation.Policies[0]
	require.Equal(t, "global", global.PolicyID)
	require.Equal(t, "model", global.Tasks[0].Chosen.ID)
	require.Equal(t, 192.0, *global.Tasks[0].MetricGap)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/route-evaluations?task_set_id=simulated-context-holdout-v1", ""))
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), `"route_evaluations"`)
	require.Contains(t, response.Body.String(), evaluation.ID)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/route-evaluations/"+evaluation.ID, ""))
	require.Equal(t, http.StatusOK, response.Code)
	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/route-evaluations/missing", ""))
	require.Equal(t, http.StatusNotFound, response.Code)
	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/route-evaluations", `{}`))
	require.Equal(t, http.StatusBadRequest, response.Code)
	response = httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/benchmarks/route-evaluations", strings.NewReader(`{"task_set_id":"simulated-context-holdout-v1"}`)))
	require.Equal(t, http.StatusForbidden, response.Code)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/2048/route-policy", `{"policy":{"kind":"context-nearest"},"context":{"platform":"linux"},"task_set_id":"simulated-context-holdout-v1"}`))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var policyDecision internal.RoutePolicyDecision
	require.NoError(t, json.NewDecoder(strings.NewReader(response.Body.String())).Decode(&policyDecision))
	require.True(t, policyDecision.Routed)
	require.NotNil(t, policyDecision.Selected)
	require.Equal(t, "model", policyDecision.Selected.ID)
	require.Equal(t, "context-nearest", policyDecision.SelectionSource)
	require.Equal(t, "2048", policyDecision.BenchmarkID)
	require.NotEmpty(t, policyDecision.DecisionID)
	require.False(t, policyDecision.EvaluatedAt.IsZero())

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/2048/route-policy", `{"policy":{"kind":"context-tree"},"context":{"platform":"linux"},"task_set_id":"simulated-context-holdout-v1"}`))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var treeDecision internal.RoutePolicyDecision
	require.NoError(t, json.NewDecoder(strings.NewReader(response.Body.String())).Decode(&treeDecision))
	require.True(t, treeDecision.Routed)
	require.Equal(t, "context-tree", treeDecision.SelectionSource)
	require.NotNil(t, treeDecision.Model)
	require.NotNil(t, treeDecision.Model.Tree)
	require.NotEmpty(t, treeDecision.DecisionID)

	// A persisted decision can be audited and receives live outcome feedback.
	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/route-decisions/"+treeDecision.DecisionID, ""))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var storedDecision internal.RoutePolicyDecision
	require.NoError(t, json.NewDecoder(strings.NewReader(response.Body.String())).Decode(&storedDecision))
	require.Equal(t, treeDecision.SelectedConfigKey, storedDecision.SelectedConfigKey)
	require.Equal(t, "simulated-context-holdout-v1", storedDecision.TaskSetID)

	feedbackBody := `{"decision_id":"` + treeDecision.DecisionID + `","metric":64,"success":true,"wall_ms":400,"actions":2,"note":"handler live check"}`
	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/route-feedback", feedbackBody))
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	var feedback internal.RouteFeedback
	require.NoError(t, json.NewDecoder(strings.NewReader(response.Body.String())).Decode(&feedback))
	require.NotEmpty(t, feedback.ID)
	require.Equal(t, treeDecision.DecisionID, feedback.DecisionID)
	require.Equal(t, "2048", feedback.BenchmarkID)
	require.True(t, feedback.Success)
	require.Equal(t, 1, feedback.ModelVersion)
	require.NotNil(t, feedback.Model)
	require.NotNil(t, feedback.Summary)
	require.Equal(t, 1, feedback.Summary.Observations)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/route-feedback/"+feedback.ID, ""))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/route-feedback?benchmark_id=2048&policy_id=context-tree&limit=5", ""))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), `"route_feedback"`)
	require.Contains(t, response.Body.String(), feedback.ID)
	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/router-state?benchmark_id=2048&policy_id=context-tree&drift_window=5", ""))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var statePayload struct {
		RouterState []internal.RouteFeedbackSummary `json:"router_state"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &statePayload))
	require.Len(t, statePayload.RouterState, 1)
	require.Equal(t, 1, statePayload.RouterState[0].Observations)
	require.Equal(t, "insufficient", statePayload.RouterState[0].Drift)
	require.NotNil(t, statePayload.RouterState[0].Model)
	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/route-decisions?benchmark_id=2048", ""))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), treeDecision.DecisionID)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/route-feedback", `{"decision_id":"missing","metric":10}`))
	require.Equal(t, http.StatusNotFound, response.Code)
	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/route-feedback", `{}`))
	require.Equal(t, http.StatusBadRequest, response.Code)
	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/route-feedback/missing", ""))
	require.Equal(t, http.StatusNotFound, response.Code)
	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/route-decisions/missing", ""))
	require.Equal(t, http.StatusNotFound, response.Code)
	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/router-state?drift_window=99", ""))
	require.Equal(t, http.StatusBadRequest, response.Code)
	response = httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/benchmarks/route-feedback", strings.NewReader(feedbackBody)))
	require.Equal(t, http.StatusForbidden, response.Code)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/2048/route-policy", `{"policy":{"kind":"oracle"},"context":{"platform":"linux"}}`))
	require.Equal(t, http.StatusBadRequest, response.Code)
	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/missing/route-policy", `{"policy":{"kind":"global"}}`))
	require.Equal(t, http.StatusNotFound, response.Code)
	response = httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/benchmarks/2048/route-policy", strings.NewReader(`{"policy":{"kind":"global"}}`)))
	require.Equal(t, http.StatusForbidden, response.Code)
}

func TestBenchmarkLocalVLMHandlersStatusAuthAndValidation(t *testing.T) {
	catalog, err := internal.LoadCatalog("")
	require.NoError(t, err)
	service := internal.NewService(catalog, internal.NewPlaygroundOracle(), nil, nil)
	service.LocalVLM = &internal.LocalVLMManager{StateDir: t.TempDir()}
	router := mux.NewRouter()
	Module(service).Mount(router)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/benchmarks/local-vlm", nil))
	require.Equal(t, http.StatusForbidden, response.Code)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/local-vlm", ""))
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), `"running":false`)
	require.Contains(t, response.Body.String(), `"backend":"openai"`)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/local-vlm/start", `{"port":70000}`))
	require.Equal(t, http.StatusBadRequest, response.Code)
	require.Contains(t, response.Body.String(), "port must be between 1 and 65535")

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/local-vlm/start", `{"unknown":true}`))
	require.Equal(t, http.StatusBadRequest, response.Code)
	require.Contains(t, response.Body.String(), "invalid_local_vlm")

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/local-vlm/stop", ""))
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), `"stopped":false`)
}

func TestBenchmarkModuleComparesExperimentsAndReplaysStoredEvents(t *testing.T) {
	catalog, err := internal.LoadCatalog("")
	require.NoError(t, err)
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "benchmarks.sqlite"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(internal.Schema())
	require.NoError(t, err)
	service := internal.NewService(catalog, internal.NewPlaygroundOracle(), nil, db)
	router := mux.NewRouter()
	Module(service).Mount(router)

	metric := func(value float64) *float64 { return &value }
	arm := func(metricValue float64) internal.ArmState {
		return internal.ArmState{
			BenchmarkID: "2048", Status: "stopped", TrialsRun: 1, ValidTrials: 1, PassedTrials: 1,
			Controller:   internal.ControllerSpec{ID: "sim", Kind: internal.ControllerSimulated},
			MetricMedian: metric(metricValue), SuccessRate: metric(1), WallMS: 1000, Actions: 10,
			Trials: []internal.TrialResult{{Outcome: internal.OutcomePassed, Success: true, Metric: metric(metricValue), WallMS: 1000, Actions: 10}},
		}
	}
	makeExp := func(id, started string, metricValue float64) internal.Experiment {
		parsed, parseErr := time.Parse(time.RFC3339, started)
		require.NoError(t, parseErr)
		return internal.Experiment{
			ID: id, Status: "completed", StartedAt: parsed,
			Request: internal.ExperimentRequest{
				Benchmarks:  []string{"2048"},
				Controllers: []internal.ControllerSpec{{ID: "sim", Kind: internal.ControllerSimulated}},
			},
			Context: map[string]string{"app": "chromium"},
			Arms:    []internal.ArmState{arm(metricValue)},
		}
	}
	events := []internal.Event{
		{Sequence: 1, Type: "experiment_started", ExperimentID: "newer"},
		{Sequence: 2, Type: "experiment_finished", ExperimentID: "newer"},
	}
	eventsJSON, err := json.Marshal(events)
	require.NoError(t, err)
	for _, exp := range []internal.Experiment{
		makeExp("older", "2026-12-24T01:00:00Z", 128),
		makeExp("newer", "2026-12-24T02:00:00Z", 64),
	} {
		raw, marshalErr := json.Marshal(exp)
		require.NoError(t, marshalErr)
		storedEvents := "[]"
		if exp.ID == "newer" {
			storedEvents = string(eventsJSON)
		}
		_, err = db.Exec(`INSERT INTO device_control_benchmark_experiments(id,status,request_json,experiment_json,events_json,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`,
			exp.ID, "completed", "{}", string(raw), storedEvents, exp.StartedAt.Format(time.RFC3339Nano), exp.StartedAt.Format(time.RFC3339Nano))
		require.NoError(t, err)
	}

	response := httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/experiments/newer/compare?tolerance_percent=0", ""))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var comparison internal.ExperimentComparison
	require.NoError(t, json.NewDecoder(strings.NewReader(response.Body.String())).Decode(&comparison))
	require.Equal(t, "older", comparison.Baseline.ID)
	require.True(t, comparison.BaselineAuto)
	require.Equal(t, internal.CompareRegressed, comparison.Verdict)
	require.Equal(t, 0.0, comparison.Tolerance)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/experiments/newer/compare?baseline=missing", ""))
	require.Equal(t, http.StatusNotFound, response.Code)
	require.Contains(t, response.Body.String(), "baseline_not_found")

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/experiments/newer/events?after=1", ""))
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), "event: experiment_finished")
	require.NotContains(t, response.Body.String(), "experiment_started")

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/experiments/older/events", ""))
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), "experiment_state")

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/experiments/newer/export?include_traces=1", ""))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Contains(t, response.Header().Get("Content-Disposition"), "attachment; filename=\"benchmark-experiment-newer.json\"")
	var exported internal.ExperimentExport
	require.NoError(t, json.NewDecoder(strings.NewReader(response.Body.String())).Decode(&exported))
	require.Equal(t, internal.ExperimentExportSchema, exported.Schema)
	require.Equal(t, "newer", exported.Experiment.ID)
	require.Len(t, exported.Events, 2)
	require.False(t, exported.TracesIncluded, "no traces were recorded in this handler fixture")
	require.NoError(t, internal.VerifyExperimentExportChecksum(exported))

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/experiments/missing/export", ""))
	require.Equal(t, http.StatusNotFound, response.Code)
	require.Contains(t, response.Body.String(), "experiment_not_found")

	response = httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/benchmarks/experiments/newer/export", nil))
	require.Equal(t, http.StatusForbidden, response.Code)
}

func TestBenchmarkModuleImportsChecksummedExportWithoutOverwrite(t *testing.T) {
	catalog, err := internal.LoadCatalog("")
	require.NoError(t, err)
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "benchmarks.sqlite"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(internal.Schema())
	require.NoError(t, err)
	service := internal.NewService(catalog, internal.NewPlaygroundOracle(), nil, db)
	router := mux.NewRouter()
	Module(service).Mount(router)

	started := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	metric := 256.0
	export := internal.ExperimentExport{
		Schema: internal.ExperimentExportSchema, ExportedAt: started, CatalogVersion: catalog.Version,
		Experiment: internal.Experiment{
			ID: "imported-exp", Status: "completed", StartedAt: started,
			Request: internal.ExperimentRequest{
				Benchmarks:  []string{"2048"},
				Controllers: []internal.ControllerSpec{{ID: "sim", Kind: internal.ControllerSimulated}},
			},
			Arms: []internal.ArmState{{
				BenchmarkID: "2048", Status: "stopped", TrialsRun: 1, ValidTrials: 1, PassedTrials: 1,
				Controller:   internal.ControllerSpec{ID: "sim", Kind: internal.ControllerSimulated},
				MetricMedian: &metric, SuccessRate: &metric,
				Trials: []internal.TrialResult{{Outcome: internal.OutcomePassed, Success: true, Metric: &metric, WallMS: 1000, Actions: 40}},
			}},
		},
		Events: []internal.Event{
			{Sequence: 1, Type: "experiment_started", ExperimentID: "imported-exp"},
			{Sequence: 2, Type: "experiment_finished", ExperimentID: "imported-exp"},
		},
		TraceSummaries: []internal.TraceSummary{{ID: "imported-trace", ExperimentID: "imported-exp"}},
		TracesIncluded: true,
		Traces: []internal.ObservationTrace{{
			ID: "imported-trace", ExperimentID: "imported-exp", BenchmarkID: "2048", ControllerID: "sim",
			Trial: 1, Fixture: "2048", Source: "state", CreatedAt: started,
		}},
	}
	export.ChecksumSHA256, err = internal.ExperimentExportChecksum(export)
	require.NoError(t, err)
	body, err := json.Marshal(export)
	require.NoError(t, err)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/experiments/import", string(body)))
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	var result internal.ImportExperimentResult
	require.NoError(t, json.NewDecoder(strings.NewReader(response.Body.String())).Decode(&result))
	require.True(t, result.Imported)
	require.Equal(t, "imported-exp", result.ExperimentID)
	require.Equal(t, 2, result.Events)
	require.Equal(t, 1, result.Traces)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/experiments/imported-exp", ""))
	require.Equal(t, http.StatusOK, response.Code)
	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodGet, "/api/v1/benchmarks/experiments/imported-exp/export", ""))
	require.Equal(t, http.StatusOK, response.Code)
	var reExport internal.ExperimentExport
	require.NoError(t, json.NewDecoder(strings.NewReader(response.Body.String())).Decode(&reExport))
	require.NoError(t, internal.VerifyExperimentExportChecksum(reExport))
	require.Equal(t, "imported-exp", reExport.Experiment.ID)

	// Existing ids are never overwritten.
	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/experiments/import", string(body)))
	require.Equal(t, http.StatusConflict, response.Code)
	require.Contains(t, response.Body.String(), "experiment_exists")

	// Tampered records fail before any write.
	tampered := export
	tampered.Experiment.Status = "failed"
	tamperedJSON, err := json.Marshal(tampered)
	require.NoError(t, err)
	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/experiments/import", string(tamperedJSON)))
	require.Equal(t, http.StatusBadRequest, response.Code)
	require.Contains(t, response.Body.String(), "checksum mismatch")

	response = httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/benchmarks/experiments/import", strings.NewReader(string(body))))
	require.Equal(t, http.StatusForbidden, response.Code)
}

func TestBenchmarkModuleProbesExternalAdapterDescribeContract(t *testing.T) {
	catalog, err := internal.LoadCatalog("")
	require.NoError(t, err)
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "benchmarks.sqlite"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(internal.Schema())
	require.NoError(t, err)
	service := internal.NewService(catalog, internal.NewPlaygroundOracle(), nil, db)
	router := mux.NewRouter()
	Module(service).Mount(router)

	script := filepath.Join(t.TempDir(), "describe.sh")
	require.NoError(t, os.WriteFile(script, []byte("#!/bin/sh\ncat >/dev/null\nprintf '%s' '{\"schema\":\"vrooli.device-control.benchmark-adapter/v1\",\"adapter\":\"fixture\",\"version\":\"2.0.0\",\"ready\":true,\"tasks\":[\"click-button\"],\"capabilities\":[\"describe\"],\"issues\":[]}'\n"), 0o755))

	response := httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/osworld/adapter-check", `{"command":"`+script+`","args":["--suite","smoke"],"task_id":"click-button","task_set":"smoke","probe_timeout_ms":2000}`))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var described internal.ExternalAdapterDescription
	require.NoError(t, json.NewDecoder(strings.NewReader(response.Body.String())).Decode(&described))
	require.Equal(t, "osworld", described.BenchmarkID)
	require.Equal(t, "fixture", described.Adapter)
	require.Equal(t, "2.0.0", described.Version)
	require.True(t, described.Ready)
	require.Equal(t, []string{"click-button"}, described.Tasks)
	require.False(t, described.CheckedAt.IsZero())

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/osworld/adapter-check", `{}`))
	require.Equal(t, http.StatusBadRequest, response.Code)
	require.Contains(t, response.Body.String(), "adapter_not_ready")

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/reaction-time/adapter-check", `{}`))
	require.Equal(t, http.StatusBadRequest, response.Code)
	require.Contains(t, response.Body.String(), "benchmark_not_external")

	response = httptest.NewRecorder()
	router.ServeHTTP(response, scopedRequest(http.MethodPost, "/api/v1/benchmarks/not-a-benchmark/adapter-check", `{}`))
	require.Equal(t, http.StatusNotFound, response.Code)
	require.Contains(t, response.Body.String(), "benchmark_not_found")

	response = httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/benchmarks/osworld/adapter-check", strings.NewReader(`{"command":"`+script+`"}`)))
	require.Equal(t, http.StatusForbidden, response.Code)
}
