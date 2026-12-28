// Package benchmarks exposes Device Control's benchmark catalog and
// experiment runner. Device and browser execution stays with its owners.
package benchmarks

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/mux"
	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/benchmarks"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/module"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/routecapture"
)

const maxExperimentBody = 1 << 20

var Endpoints = []module.EndpointDescriptor{
	{ID: "benchmarks_catalog", Path: "/api/v1/benchmarks", Method: "GET", Summary: "Read the declared benchmark catalog, controller vocabulary and early-stop policy defaults", Category: "benchmarks", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "benchmark_experiments_list", Path: "/api/v1/benchmarks/experiments", Method: "GET", Summary: "List recent benchmark experiments newest first", Category: "benchmarks", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "benchmark_experiment_create", Path: "/api/v1/benchmarks/experiments", Method: "POST", Summary: "Start a benchmark × controller experiment with optional early stopping", Category: "benchmarks", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "benchmark_experiment_import", Path: "/api/v1/benchmarks/experiments/import", Method: "POST", Summary: "Import a checksummed portable benchmark experiment record without overwriting existing evidence", Category: "benchmarks", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "benchmark_experiment_get", Path: "/api/v1/benchmarks/experiments/{id}", Method: "GET", Summary: "Read one benchmark experiment and its per-arm measurements", Category: "benchmarks", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "benchmark_experiment_compare", Path: "/api/v1/benchmarks/experiments/{id}/compare", Method: "GET", Summary: "Compare a benchmark experiment against a baseline or the previous matching run and report regressions", Category: "benchmarks", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "benchmark_experiment_export", Path: "/api/v1/benchmarks/experiments/{id}/export", Method: "GET", Summary: "Export a checksummed portable record of a benchmark experiment with events, trace summaries and optional full traces", Category: "benchmarks", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "benchmark_experiment_events", Path: "/api/v1/benchmarks/experiments/{id}/events", Method: "GET", Summary: "Follow one benchmark experiment's live or recorded trial and early-stop events over SSE", Category: "benchmarks", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "benchmark_experiment_cancel", Path: "/api/v1/benchmarks/experiments/{id}/cancel", Method: "POST", Summary: "Cancel a running benchmark experiment", Category: "benchmarks", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "benchmark_optimize", Path: "/api/v1/benchmarks/optimize", Method: "POST", Summary: "Expand a declared controller or graph-component search space and start an early-stopping screening experiment", Category: "benchmarks", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "benchmark_route", Path: "/api/v1/benchmarks/{benchmark}/route", Method: "GET", Summary: "Choose the best measured controller configuration under hard constraints and report the gap to best", Category: "benchmarks", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "benchmark_route_policy", Path: "/api/v1/benchmarks/{benchmark}/route-policy", Method: "POST", Summary: "Apply a deployable router policy to choose a configuration for one benchmark and target task context from training evidence", Category: "benchmarks", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "benchmark_adapter_check", Path: "/api/v1/benchmarks/{benchmark}/adapter-check", Method: "POST", Summary: "Probe an external benchmark adapter with operation=describe and report setup readiness, task inventory and issues without spending a trial", Category: "benchmarks", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "benchmark_route_decisions_list", Path: "/api/v1/benchmarks/route-decisions", Method: "GET", Summary: "List persisted runtime route-policy decisions newest first", Category: "benchmarks", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "benchmark_route_decision_get", Path: "/api/v1/benchmarks/route-decisions/{id}", Method: "GET", Summary: "Read one persisted runtime route-policy decision and its selected configuration", Category: "benchmarks", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "benchmark_route_feedback_create", Path: "/api/v1/benchmarks/route-feedback", Method: "POST", Summary: "Report a live outcome for a persisted route decision, updating regret tracking and learned router models", Category: "benchmarks", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "benchmark_route_feedback_list", Path: "/api/v1/benchmarks/route-feedback", Method: "GET", Summary: "List persisted live routing outcomes newest first", Category: "benchmarks", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "benchmark_route_feedback_get", Path: "/api/v1/benchmarks/route-feedback/{id}", Method: "GET", Summary: "Read one persisted live routing outcome with its reward, regret and model version", Category: "benchmarks", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "benchmark_router_state_list", Path: "/api/v1/benchmarks/router-state", Method: "GET", Summary: "Summarize adaptive router state, cumulative regret and recent regret drift from live outcomes", Category: "benchmarks", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "benchmark_route_evaluation_create", Path: "/api/v1/benchmarks/route-evaluations", Method: "POST", Summary: "Evaluate declared router policies against held-out task-set evidence and report selection gaps to best known", Category: "benchmarks", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "benchmark_route_evaluations_list", Path: "/api/v1/benchmarks/route-evaluations", Method: "GET", Summary: "List persisted held-out router-gap evaluations newest first", Category: "benchmarks", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "benchmark_route_evaluation_get", Path: "/api/v1/benchmarks/route-evaluations/{id}", Method: "GET", Summary: "Read one persisted held-out router-gap evaluation with per-policy and per-task results", Category: "benchmarks", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "benchmark_traces_list", Path: "/api/v1/benchmarks/traces", Method: "GET", Summary: "List recorded observation traces for offline replay", Category: "benchmarks", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "benchmark_trace_get", Path: "/api/v1/benchmarks/traces/{id}", Method: "GET", Summary: "Read one bounded observation trace with its frames and oracle labels", Category: "benchmarks", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "benchmark_trace_replay", Path: "/api/v1/benchmarks/traces/{id}/replay", Method: "POST", Summary: "Score declared detectors, state policies, Ollama models or agent graphs offline against one recorded observation trace", Category: "benchmarks", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "benchmark_replays_list", Path: "/api/v1/benchmarks/replays", Method: "GET", Summary: "List persisted offline replay evaluations", Category: "benchmarks", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "benchmark_simulations_list", Path: "/api/v1/benchmarks/simulations", Method: "GET", Summary: "List persisted closed-loop deterministic fixture simulations", Category: "benchmarks", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "benchmark_simulate", Path: "/api/v1/benchmarks/simulations", Method: "POST", Summary: "Run closed-loop deterministic fixture simulations for declared policies, action scripts or recorded state traces", Category: "benchmarks", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "benchmark_simulation_get", Path: "/api/v1/benchmarks/simulations/{id}", Method: "GET", Summary: "Read one persisted closed-loop deterministic fixture simulation", Category: "benchmarks", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "benchmark_local_vlm_status", Path: "/api/v1/benchmarks/local-vlm", Method: "GET", Summary: "Inspect the lifecycle-managed local CUDA VLM llama-server used by the OpenAI-compatible model backend", Category: "benchmarks", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "benchmark_local_vlm_start", Path: "/api/v1/benchmarks/local-vlm/start", Method: "POST", Summary: "Start the supervised local CUDA VLM llama-server after artifact, port, capacity and GPU-memory preflight and wait for health", Category: "benchmarks", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "benchmark_local_vlm_stop", Path: "/api/v1/benchmarks/local-vlm/stop", Method: "POST", Summary: "Stop the supervised local CUDA VLM llama-server, its supervisor and shared-capacity claim", Category: "benchmarks", RESTException: module.ThirdPartyJSONREST("POST")},
}

func Module(service *internal.Service) module.Module {
	return module.Module{Name: "benchmarks", Endpoints: Endpoints, Mount: func(router *mux.Router) {
		router.HandleFunc("/api/v1/benchmarks", catalogHandler(service)).Methods(http.MethodGet)
		router.HandleFunc("/api/v1/benchmarks/experiments", listExperimentsHandler(service)).Methods(http.MethodGet)
		router.HandleFunc("/api/v1/benchmarks/experiments", createExperimentHandler(service)).Methods(http.MethodPost)
		router.HandleFunc("/api/v1/benchmarks/experiments/import", importExperimentHandler(service)).Methods(http.MethodPost)
		router.HandleFunc("/api/v1/benchmarks/experiments/{id}", getExperimentHandler(service)).Methods(http.MethodGet)
		router.HandleFunc("/api/v1/benchmarks/experiments/{id}/compare", compareExperimentHandler(service)).Methods(http.MethodGet)
		router.HandleFunc("/api/v1/benchmarks/experiments/{id}/export", exportExperimentHandler(service)).Methods(http.MethodGet)
		router.HandleFunc("/api/v1/benchmarks/experiments/{id}/events", experimentEventsHandler(service)).Methods(http.MethodGet)
		router.HandleFunc("/api/v1/benchmarks/experiments/{id}/cancel", cancelExperimentHandler(service)).Methods(http.MethodPost)
		router.HandleFunc("/api/v1/benchmarks/optimize", optimizeHandler(service)).Methods(http.MethodPost)
		router.HandleFunc("/api/v1/benchmarks/traces", listTracesHandler(service)).Methods(http.MethodGet)
		router.HandleFunc("/api/v1/benchmarks/traces/{id}", getTraceHandler(service)).Methods(http.MethodGet)
		router.HandleFunc("/api/v1/benchmarks/traces/{id}/replay", replayTraceHandler(service)).Methods(http.MethodPost)
		router.HandleFunc("/api/v1/benchmarks/replays", listReplaysHandler(service)).Methods(http.MethodGet)
		router.HandleFunc("/api/v1/benchmarks/simulations", listSimulationsHandler(service)).Methods(http.MethodGet)
		router.HandleFunc("/api/v1/benchmarks/simulations", runSimulationHandler(service)).Methods(http.MethodPost)
		router.HandleFunc("/api/v1/benchmarks/simulations/{id}", getSimulationHandler(service)).Methods(http.MethodGet)
		router.HandleFunc("/api/v1/benchmarks/local-vlm", localVLMStatusHandler(service)).Methods(http.MethodGet)
		router.HandleFunc("/api/v1/benchmarks/local-vlm/start", localVLMStartHandler(service)).Methods(http.MethodPost)
		router.HandleFunc("/api/v1/benchmarks/local-vlm/stop", localVLMStopHandler(service)).Methods(http.MethodPost)
		router.HandleFunc("/api/v1/benchmarks/route-decisions", listRouteDecisionsHandler(service)).Methods(http.MethodGet)
		router.HandleFunc("/api/v1/benchmarks/route-decisions/{id}", getRouteDecisionHandler(service)).Methods(http.MethodGet)
		router.HandleFunc("/api/v1/benchmarks/route-feedback", listRouteFeedbackHandler(service)).Methods(http.MethodGet)
		router.HandleFunc("/api/v1/benchmarks/route-feedback", createRouteFeedbackHandler(service)).Methods(http.MethodPost)
		router.HandleFunc("/api/v1/benchmarks/route-feedback/{id}", getRouteFeedbackHandler(service)).Methods(http.MethodGet)
		router.HandleFunc("/api/v1/benchmarks/router-state", routerStateHandler(service)).Methods(http.MethodGet)
		router.HandleFunc("/api/v1/benchmarks/route-evaluations", listRouteEvaluationsHandler(service)).Methods(http.MethodGet)
		router.HandleFunc("/api/v1/benchmarks/route-evaluations", createRouteEvaluationHandler(service)).Methods(http.MethodPost)
		router.HandleFunc("/api/v1/benchmarks/route-evaluations/{id}", getRouteEvaluationHandler(service)).Methods(http.MethodGet)
		router.HandleFunc("/api/v1/benchmarks/{benchmark}/adapter-check", adapterCheckHandler(service)).Methods(http.MethodPost)
		router.HandleFunc("/api/v1/benchmarks/{benchmark}/route", routeHandler(service)).Methods(http.MethodGet)
		router.HandleFunc("/api/v1/benchmarks/{benchmark}/route-policy", routePolicyHandler(service)).Methods(http.MethodPost)
	}}
}

type adapterCheckRequest struct {
	Controller     *internal.ControllerSpec `json:"controller,omitempty"`
	Command        string                   `json:"command,omitempty"`
	Args           []string                 `json:"args,omitempty"`
	WorkingDir     string                   `json:"working_dir,omitempty"`
	Env            map[string]string        `json:"env,omitempty"`
	TaskID         string                   `json:"task_id,omitempty"`
	TaskSet        string                   `json:"task_set,omitempty"`
	ProbeTimeoutMS int                      `json:"probe_timeout_ms,omitempty"`
}

func adapterCheckHandler(service *internal.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := operator.Authorize(r); !ok {
			writeProblem(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
			return
		}
		benchmark, ok := service.Catalog.Benchmark(mux.Vars(r)["benchmark"])
		if !ok {
			writeProblem(w, http.StatusNotFound, "benchmark_not_found", "No benchmark has that id.")
			return
		}
		if benchmark.Family != internal.FamilyExternal {
			writeProblem(w, http.StatusBadRequest, "benchmark_not_external", "Only external benchmarks use the external-command adapter contract.")
			return
		}
		var payload adapterCheckRequest
		raw, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
		if err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid_adapter_check", "Could not read the adapter check request.")
			return
		}
		if len(strings.TrimSpace(string(raw))) > 0 {
			if err := json.Unmarshal(raw, &payload); err != nil {
				writeProblem(w, http.StatusBadRequest, "invalid_adapter_check", "Adapter check request is not valid JSON: "+err.Error())
				return
			}
		}
		spec := internal.ControllerSpec{ID: "adapter-check", Kind: internal.ControllerExternalCommand}
		if payload.Controller != nil {
			spec = *payload.Controller
			if strings.TrimSpace(spec.ID) == "" {
				spec.ID = "adapter-check"
			}
			if strings.TrimSpace(spec.Kind) == "" {
				spec.Kind = internal.ControllerExternalCommand
			}
		}
		options := map[string]any{}
		for key, value := range spec.Options {
			options[key] = value
		}
		if strings.TrimSpace(payload.Command) != "" {
			options["command"] = payload.Command
		}
		if len(payload.Args) > 0 {
			options["args"] = payload.Args
		}
		if strings.TrimSpace(payload.WorkingDir) != "" {
			options["working_dir"] = payload.WorkingDir
		}
		if len(payload.Env) > 0 {
			env := map[string]any{}
			for key, value := range payload.Env {
				env[key] = value
			}
			options["env"] = env
		}
		if strings.TrimSpace(payload.TaskID) != "" {
			options["task_id"] = payload.TaskID
		}
		if strings.TrimSpace(payload.TaskSet) != "" {
			options["task_set"] = payload.TaskSet
		}
		if payload.ProbeTimeoutMS > 0 {
			options["probe_timeout_ms"] = payload.ProbeTimeoutMS
		}
		if len(options) > 0 {
			spec.Options = options
		}
		runner := &internal.ExternalCommandRunner{}
		if err := runner.Gate(r.Context(), benchmark, spec); err != nil {
			writeProblem(w, http.StatusBadRequest, "adapter_not_ready", err.Error())
			return
		}
		described, err := runner.Describe(r.Context(), benchmark, spec)
		if err != nil {
			writeProblem(w, http.StatusBadGateway, "adapter_probe_failed", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, described)
	}
}

func catalogHandler(service *internal.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := operator.Authorize(r); !ok {
			writeProblem(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
			return
		}
		recommendations, err := service.Recommendations(r.Context())
		if err != nil {
			recommendations = map[string]internal.Recommendation{}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"version":                service.Catalog.Version,
			"benchmarks":             service.Catalog.Benchmarks,
			"stats":                  service.Catalog.Stats(),
			"controllers":            internal.Controllers(),
			"architecture_harnesses": internal.ArchitectureHarnesses(),
			"graph_components":       internal.GraphComponents(),
			"live_graph_components":  control.LiveAgentGraphComponents(),
			"replay_detectors":       internal.ReplayDetectors(),
			"replay_policies":        internal.ReplayPolicies(),
			"simulators":             internal.Simulators(),
			"task_sets":              service.Catalog.TaskSets,
			"suites":                 service.Catalog.Suites,
			"optimization_spaces":    service.Catalog.OptimizationSpaces,
			"route_policies":         internal.RoutePolicies(),
			"recommendations":        recommendations,
			"playground_url":         "/benchmarks/playground",
			"context_help":           "Each experiment may declare a context object (platform, application, task, hardware, ...). Route with ?context=key=value,key=value to scope evidence to experiments whose context contains every pair.",
			"route_evaluation_help":  "POST route-evaluations with {task_set_id} or {holdout:{...},train:{...},strip_context_keys:[...]}, optional benchmarks, policies and constraints. Held-out experiments are excluded from training; policies choose from training evidence and are scored by metric gap to the best known eligible configuration on each held-out (benchmark, context) task.",
			"route_policy_help":      "POST /api/v1/benchmarks/{benchmark}/route-policy with {policy, context, constraints?, task_set_id?, strip_context_keys?} to apply a deployable router policy (global, context-exact, context-nearest, context-tree, context-linucb, rules) to a new task context using stored training and live feedback evidence; the response includes decision_id, learned policies return their fitted model, and oracle is refused because it requires held-out outcomes.",
			"route_run_help":         "POST /api/v1/benchmarks/experiments with {route_decision_id, route_note?, policy?, seed?, workers?} to run the single benchmark, context and controller selected by a persisted route decision (omit benchmarks/controllers/context; they are owned by the decision). Completion automatically records D-102 route feedback, attaches route_capture with feedback id/reward/regret/model version, and returns the experiment id; use benchmark route-run in the CLI.",
			"route_feedback_help":    "POST /api/v1/benchmarks/route-feedback with {decision_id, metric, success?, wall_ms?, actions?, cost_micros?, inference_calls?, note?} to record a live outcome. The outcome is scored against the best known eligible configuration for the decision context; reward/regret are persisted, learned router models are refitted with the feedback, and GET /api/v1/benchmarks/router-state reports cumulative regret plus recent drift.",
			"router_state_help":      "GET /api/v1/benchmarks/router-state?benchmark_id=&policy_id=&task_set_id=&drift_window= summarizes one adaptive stream per (benchmark, policy id, task set), including mean reward/regret, optimal rate, latest model version and improvement/degradation drift.",
			"replay_model_help":      "Pass model: {id, options} to replay an Ollama state policy over recorded turn states or an Ollama vision detector over recorded frames; pass graphs: [{id, spec, options}] to replay declared agent graphs over recorded turn states; options reuse the ollama-browser vocabulary.",
			"simulation_help":        "POST simulations with {fixture, policies, seeds} to run declared policies closed-loop against deterministic Go fixture models, with {fixture, seed, actions} to step one explicit action script, or with {trace_id} to replay recorded state-trace actions through the seeded fixture model and report state agreement and model outcome.",
			"local_vlm_help":         "GET /api/v1/benchmarks/local-vlm reports the supervised local CUDA llama-server, its detached supervisor PID/socket and shared-capacity VRAM claim; POST .../local-vlm/start accepts {port?, model_alias?, model_blob?, lib_dir?, min_free_gpu_mib?, context_size?, timeout_ms?, force?}; context_size bounds the llama-server KV cache (512-32768, default 8192) so an operator can fit a smaller GPU window under contention, discovers the installed Ollama CUDA llama-server and launches a detached supervisor that admits a renewable service-tier no-reclaim VRAM reservation, checks port and free GPU memory, starts llama-server with --jinja --reasoning off --reasoning-budget 0, waits for /health and persists state. The supervisor survives API restarts and keeps the claim accounted; status/start reattach through its Unix socket and stop asks it to terminate the server, release the claim and exit (falling back to process-group cleanup). Scenario shutdown stops it; Linux also ties the child to the supervisor so supervisor death cannot orphan it. Use the returned endpoint with model backend openai.",
			"optimization_help":      "POST optimize with {benchmarks, space, policy?, seed?, context?, workers?}. Search dimensions vary flat controller options, or set an optional path into base.options using dot-separated map keys and numeric or id-addressed array elements (for example graph.nodes.slow.config.prompt_style or graph.nodes.route.config.rules.0.value). Graph-browser spaces can therefore search node config and guard values. Optional declarative `variants` name full graph-document structural edits (operations add_node, remove_node, set_inputs, set_output) applied to deep-copied base.options before dimensions, letting one space search added/removed/rewired graph nodes through the ordinary experiment/early-stop engine. The catalog's optimization_spaces are ready-to-run declared presets pairing benchmarks with a SearchSpace; CLI benchmark optimize --preset <id> and Studio use the same POST optimize endpoint.",
			"comparison_help":        "GET /api/v1/benchmarks/experiments/{id}/compare?baseline=<experiment-id>&tolerance_percent=5 compares a candidate against an explicit baseline or the most recent older experiment with the same benchmark/controller/context signature. Per-benchmark/controller arms report primary metric, success-rate and efficiency deltas, config_changed drift, added/removed arms and a regressed/improved/mixed/unchanged verdict so a suite can gate itself on real regressions.",
			"events_help":            "GET /api/v1/benchmarks/experiments/{id}/events is an SSE stream with monotonic sequence ids; ?after=<sequence> or Last-Event-ID replays the persisted event ledger for completed or interrupted experiments after a restart, and legacy rows without stored events return one experiment_state event.",
			"export_help":            "GET /api/v1/benchmarks/experiments/{id}/export returns a checksummed device-control.benchmark-experiment-export/v1 record containing the experiment, event ledger, trace summaries, optional full traces (?include_traces=1, bounded to 50 traces / 8 MiB with traces_truncated) and routing decision/feedback lineage; checksum_sha256 covers the canonical JSON with that field omitted.",
			"import_help":            "POST /api/v1/benchmarks/experiments/import accepts a checksummed export record, verifies schema/version/checksum/identity, and stores the experiment, ledger, full traces and compatible routing lineage transactionally. An existing experiment id is always refused (409 experiment_exists); conflicting shared trace/decision/feedback rows are refused (409 export_conflict); identical shared rows are skipped idempotently.",
			"architecture_help":      "Architecture-resilience benchmarks run on a deterministic in-process harness built on the real agentgraph execution engine (trial evidence surface=in-process, engine=agentgraph). Benchmark data declares workload/steps/fault window/channels; the architecture-harness controller selects the architecture policy under test (observation_preference, disable_fallback, staleness_policy, steering_policy, takeover_policy, cadence, delegation, pressure_workers, tokens_per_round_trip). Metrics are measured by the harness instrumentation; delegation tokens are explicitly modeled from counted parent round trips.",
			"early_stop_policy": map[string]any{
				"min_trials":           "Minimum observations before target/below-target or halving decisions (default 1).",
				"max_trials":           "Per-arm trial ceiling (default benchmark.protocol.trials).",
				"round_trials":         "Trials per arm per screening round before decisions (default 1).",
				"patience":             "Consecutive rounds below target before stopping an arm (default 1).",
				"max_failures":         "Stop an arm after this many failed or invalid trials.",
				"eta":                  "Successive-halving reduction factor (default 2).",
				"max_total_trials":     "Whole-experiment trial budget.",
				"max_wall_ms":          "Whole-experiment wall-clock budget.",
				"max_actions":          "Whole-experiment action budget.",
				"max_cost_micros":      "Whole-experiment inference cost ceiling.",
				"target":               "Override the benchmark's default primary-metric target.",
				"stop_when_target_met": "Stop an arm once its median meets target (default true).",
				"stop_below_target":    "Stop an arm after patience rounds below target (default true).",
			},
		})
	}
}

func listExperimentsHandler(service *internal.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := operator.Authorize(r); !ok {
			writeProblem(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
			return
		}
		limit := 20
		if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
			if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
				limit = parsed
			}
		}
		items, err := service.ListExperiments(r.Context(), limit)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "experiment_store_failed", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"experiments": items})
	}
}

func createExperimentHandler(service *internal.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		owner, ok := operator.Authorize(r)
		if !ok {
			writeProblem(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
			return
		}
		var request internal.ExperimentRequest
		decoder := json.NewDecoder(io.LimitReader(r.Body, maxExperimentBody+1))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid_request", "Experiment request is not valid JSON: "+err.Error())
			return
		}
		baseURL := requestBaseURL(r)
		experiment, err := service.CreateExperiment(r.Context(), owner, baseURL, request)
		if err != nil {
			if errors.Is(err, routecapture.ErrDecisionNotFound) {
				writeProblem(w, http.StatusNotFound, "route_decision_not_found", err.Error())
				return
			}
			writeProblem(w, http.StatusBadRequest, "invalid_experiment", err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, experiment)
	}
}

func importExperimentHandler(service *internal.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := operator.Authorize(r); !ok {
			writeProblem(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
			return
		}
		var export internal.ExperimentExport
		const maxExportBody = 16 << 20
		decoder := json.NewDecoder(io.LimitReader(r.Body, maxExportBody+1))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&export); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid_export", "Experiment export is not valid JSON: "+err.Error())
			return
		}
		result, err := service.ImportExperiment(r.Context(), export)
		if errors.Is(err, internal.ErrExperimentExists) {
			writeProblem(w, http.StatusConflict, "experiment_exists", "An experiment with that id already exists; imports never overwrite evidence.")
			return
		}
		if errors.Is(err, internal.ErrExportConflict) {
			writeProblem(w, http.StatusConflict, "export_conflict", err.Error())
			return
		}
		if err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid_export", err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, result)
	}
}

func optimizeHandler(service *internal.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		owner, ok := operator.Authorize(r)
		if !ok {
			writeProblem(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
			return
		}
		var request internal.OptimizationRequest
		decoder := json.NewDecoder(io.LimitReader(r.Body, maxExperimentBody+1))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid_request", "Optimization request is not valid JSON: "+err.Error())
			return
		}
		experiment, err := service.CreateOptimization(r.Context(), owner, requestBaseURL(r), request)
		if err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid_optimization", err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, experiment)
	}
}

func listTracesHandler(service *internal.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := operator.Authorize(r); !ok {
			writeProblem(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
			return
		}
		limit := 20
		if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
			if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
				limit = parsed
			}
		}
		traces, err := service.ListTraces(r.Context(), r.URL.Query().Get("experiment_id"), limit)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "trace_store_failed", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"traces": traces})
	}
}

func getTraceHandler(service *internal.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := operator.Authorize(r); !ok {
			writeProblem(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
			return
		}
		trace, found, err := service.GetTrace(r.Context(), mux.Vars(r)["id"])
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "trace_store_failed", err.Error())
			return
		}
		if !found {
			writeProblem(w, http.StatusNotFound, "trace_not_found", "No observation trace has that id.")
			return
		}
		writeJSON(w, http.StatusOK, trace)
	}
}

func replayTraceHandler(service *internal.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := operator.Authorize(r); !ok {
			writeProblem(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
			return
		}
		var request internal.ReplayRequest
		decoder := json.NewDecoder(io.LimitReader(r.Body, maxExperimentBody+1))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil && !errors.Is(err, io.EOF) {
			writeProblem(w, http.StatusBadRequest, "invalid_trace_replay", "Replay request is not valid JSON: "+err.Error())
			return
		}
		evaluation, err := service.ReplayTrace(r.Context(), mux.Vars(r)["id"], request)
		if err != nil {
			if errors.Is(err, internal.ErrTraceNotFound) {
				writeProblem(w, http.StatusNotFound, "trace_not_found", "No observation trace has that id.")
				return
			}
			writeProblem(w, http.StatusBadRequest, "invalid_trace_replay", err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, evaluation)
	}
}

func listReplaysHandler(service *internal.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := operator.Authorize(r); !ok {
			writeProblem(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
			return
		}
		limit := 20
		if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
			if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
				limit = parsed
			}
		}
		replays, err := service.ListReplays(r.Context(), r.URL.Query().Get("trace_id"), limit)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "trace_store_failed", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"replays": replays})
	}
}

func listSimulationsHandler(service *internal.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := operator.Authorize(r); !ok {
			writeProblem(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
			return
		}
		limit := 20
		if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
			if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
				limit = parsed
			}
		}
		simulations, err := service.ListSimulations(r.Context(), r.URL.Query().Get("fixture"), limit)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "simulation_store_failed", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"simulations": simulations})
	}
}

func runSimulationHandler(service *internal.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := operator.Authorize(r); !ok {
			writeProblem(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
			return
		}
		var request internal.SimulationRequest
		decoder := json.NewDecoder(io.LimitReader(r.Body, maxExperimentBody+1))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid_simulation", "Simulation request is not valid JSON: "+err.Error())
			return
		}
		evaluation, err := service.RunSimulation(r.Context(), request)
		if err != nil {
			if errors.Is(err, internal.ErrTraceNotFound) {
				writeProblem(w, http.StatusNotFound, "trace_not_found", "No observation trace has that id.")
				return
			}
			writeProblem(w, http.StatusBadRequest, "invalid_simulation", err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, evaluation)
	}
}

func getSimulationHandler(service *internal.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := operator.Authorize(r); !ok {
			writeProblem(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
			return
		}
		evaluation, found, err := service.GetSimulation(r.Context(), mux.Vars(r)["id"])
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "simulation_store_failed", err.Error())
			return
		}
		if !found {
			writeProblem(w, http.StatusNotFound, "simulation_not_found", "No simulation has that id.")
			return
		}
		writeJSON(w, http.StatusOK, evaluation)
	}
}

func listRouteDecisionsHandler(service *internal.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := operator.Authorize(r); !ok {
			writeProblem(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
			return
		}
		limit := 20
		if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
			if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
				limit = parsed
			}
		}
		decisions, err := service.ListRouteDecisions(r.Context(), r.URL.Query().Get("benchmark_id"), r.URL.Query().Get("policy_id"), limit)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "route_decision_store_failed", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"route_decisions": decisions})
	}
}

func getRouteDecisionHandler(service *internal.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := operator.Authorize(r); !ok {
			writeProblem(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
			return
		}
		decision, found, err := service.GetRouteDecision(r.Context(), mux.Vars(r)["id"])
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "route_decision_store_failed", err.Error())
			return
		}
		if !found {
			writeProblem(w, http.StatusNotFound, "route_decision_not_found", "No route decision has that id.")
			return
		}
		writeJSON(w, http.StatusOK, decision)
	}
}

func createRouteFeedbackHandler(service *internal.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := operator.Authorize(r); !ok {
			writeProblem(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
			return
		}
		var request internal.RouteFeedbackRequest
		decoder := json.NewDecoder(io.LimitReader(r.Body, maxExperimentBody+1))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid_route_feedback", "Route feedback request is not valid JSON: "+err.Error())
			return
		}
		feedback, err := service.RecordRouteFeedback(r.Context(), request)
		if err != nil {
			if errors.Is(err, internal.ErrRouteDecisionNotFound) {
				writeProblem(w, http.StatusNotFound, "route_decision_not_found", "No route decision has that id.")
				return
			}
			writeProblem(w, http.StatusBadRequest, "invalid_route_feedback", err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, feedback)
	}
}

func listRouteFeedbackHandler(service *internal.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := operator.Authorize(r); !ok {
			writeProblem(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
			return
		}
		limit := 20
		if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
			if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
				limit = parsed
			}
		}
		feedback, err := service.ListRouteFeedback(r.Context(), internal.RouteFeedbackFilter{
			BenchmarkID: r.URL.Query().Get("benchmark_id"),
			PolicyID:    r.URL.Query().Get("policy_id"),
			TaskSetID:   r.URL.Query().Get("task_set_id"),
			Limit:       limit,
		})
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "route_feedback_store_failed", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"route_feedback": feedback})
	}
}

func getRouteFeedbackHandler(service *internal.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := operator.Authorize(r); !ok {
			writeProblem(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
			return
		}
		feedback, found, err := service.GetRouteFeedback(r.Context(), mux.Vars(r)["id"])
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "route_feedback_store_failed", err.Error())
			return
		}
		if !found {
			writeProblem(w, http.StatusNotFound, "route_feedback_not_found", "No route feedback has that id.")
			return
		}
		writeJSON(w, http.StatusOK, feedback)
	}
}

func routerStateHandler(service *internal.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := operator.Authorize(r); !ok {
			writeProblem(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
			return
		}
		query := internal.RouteFeedbackStateQuery{
			BenchmarkID: r.URL.Query().Get("benchmark_id"),
			PolicyID:    r.URL.Query().Get("policy_id"),
			TaskSetID:   r.URL.Query().Get("task_set_id"),
		}
		if raw := strings.TrimSpace(r.URL.Query().Get("drift_window")); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil {
				writeProblem(w, http.StatusBadRequest, "invalid_drift_window", "drift_window must be an integer")
				return
			}
			query.DriftWindow = parsed
		}
		summaries, err := service.RouterState(r.Context(), query)
		if err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid_router_state_query", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"router_state": summaries})
	}
}

func createRouteEvaluationHandler(service *internal.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := operator.Authorize(r); !ok {
			writeProblem(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
			return
		}
		var request internal.RouteEvaluationRequest
		decoder := json.NewDecoder(io.LimitReader(r.Body, maxExperimentBody+1))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid_route_evaluation", "Route evaluation request is not valid JSON: "+err.Error())
			return
		}
		evaluation, err := service.RunRouteEvaluation(r.Context(), request)
		if err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid_route_evaluation", err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, evaluation)
	}
}

func listRouteEvaluationsHandler(service *internal.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := operator.Authorize(r); !ok {
			writeProblem(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
			return
		}
		limit := 20
		if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
			if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
				limit = parsed
			}
		}
		evaluations, err := service.ListRouteEvaluations(r.Context(), r.URL.Query().Get("task_set_id"), limit)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "route_evaluation_store_failed", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"route_evaluations": evaluations})
	}
}

func getRouteEvaluationHandler(service *internal.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := operator.Authorize(r); !ok {
			writeProblem(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
			return
		}
		evaluation, found, err := service.GetRouteEvaluation(r.Context(), mux.Vars(r)["id"])
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "route_evaluation_store_failed", err.Error())
			return
		}
		if !found {
			writeProblem(w, http.StatusNotFound, "route_evaluation_not_found", "No route evaluation has that id.")
			return
		}
		writeJSON(w, http.StatusOK, evaluation)
	}
}

func routePolicyHandler(service *internal.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := operator.Authorize(r); !ok {
			writeProblem(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
			return
		}
		benchmarkID := mux.Vars(r)["benchmark"]
		if _, ok := service.Catalog.Benchmark(benchmarkID); !ok {
			writeProblem(w, http.StatusNotFound, "benchmark_not_found", "No benchmark has that id.")
			return
		}
		var request internal.RoutePolicyRequest
		decoder := json.NewDecoder(io.LimitReader(r.Body, maxExperimentBody+1))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid_route_policy", "Route policy request is not valid JSON: "+err.Error())
			return
		}
		decision, err := service.RouteUsingPolicy(r.Context(), benchmarkID, request)
		if err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid_route_policy", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, decision)
	}
}

func routeHandler(service *internal.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := operator.Authorize(r); !ok {
			writeProblem(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
			return
		}
		benchmarkID := mux.Vars(r)["benchmark"]
		if _, ok := service.Catalog.Benchmark(benchmarkID); !ok {
			writeProblem(w, http.StatusNotFound, "benchmark_not_found", "No benchmark has that id.")
			return
		}
		constraints, err := parseRouteConstraints(r)
		if err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid_route_constraints", err.Error())
			return
		}
		decision, err := service.Route(r.Context(), benchmarkID, constraints)
		if err != nil {
			writeProblem(w, http.StatusBadRequest, "route_failed", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, decision)
	}
}

func parseRouteConstraints(r *http.Request) (internal.RouteConstraints, error) {
	query := r.URL.Query()
	var constraints internal.RouteConstraints
	parseFloat := func(name string) (*float64, error) {
		raw := strings.TrimSpace(query.Get(name))
		if raw == "" {
			return nil, nil
		}
		value, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return nil, fmt.Errorf("%s must be a number", name)
		}
		return &value, nil
	}
	var err error
	if constraints.MaxWallMS, err = parseFloat("max_wall_ms"); err != nil {
		return constraints, err
	}
	if constraints.MaxCostMicros, err = parseFloat("max_cost_micros"); err != nil {
		return constraints, err
	}
	if constraints.MaxInferenceCalls, err = parseFloat("max_inference_calls"); err != nil {
		return constraints, err
	}
	if constraints.MinSuccessRate, err = parseFloat("min_success_rate"); err != nil {
		return constraints, err
	}
	if raw := strings.TrimSpace(query.Get("require_target")); raw != "" {
		value, err := strconv.ParseBool(raw)
		if err != nil {
			return constraints, fmt.Errorf("require_target must be a boolean")
		}
		constraints.RequireTarget = value
	}
	splitKinds := func(name string) []string {
		var out []string
		for _, part := range strings.Split(query.Get(name), ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				out = append(out, trimmed)
			}
		}
		return out
	}
	constraints.AllowedKinds = splitKinds("allowed_kinds")
	constraints.ExcludedKinds = splitKinds("excluded_kinds")
	if constraints.Context, err = parseRouteContext(query); err != nil {
		return constraints, err
	}
	return constraints, nil
}

func parseRouteContext(query url.Values) (map[string]string, error) {
	rawValues := query["context"]
	if len(rawValues) == 0 {
		return nil, nil
	}
	out := map[string]string{}
	for _, raw := range rawValues {
		for _, pair := range strings.Split(raw, ",") {
			pair = strings.TrimSpace(pair)
			if pair == "" {
				continue
			}
			key, value, found := strings.Cut(pair, "=")
			if !found {
				return nil, fmt.Errorf("context entry %q must be key=value", pair)
			}
			key, value = strings.TrimSpace(key), strings.TrimSpace(value)
			if key == "" || value == "" {
				return nil, fmt.Errorf("context entry %q requires a key and value", pair)
			}
			if _, repeated := out[key]; repeated {
				return nil, fmt.Errorf("context key %q is repeated", key)
			}
			out[key] = value
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func getExperimentHandler(service *internal.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := operator.Authorize(r); !ok {
			writeProblem(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
			return
		}
		experiment, found, err := service.GetExperiment(r.Context(), mux.Vars(r)["id"])
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "experiment_store_failed", err.Error())
			return
		}
		if !found {
			writeProblem(w, http.StatusNotFound, "experiment_not_found", "No benchmark experiment has that id.")
			return
		}
		writeJSON(w, http.StatusOK, experiment)
	}
}

func cancelExperimentHandler(service *internal.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := operator.Authorize(r); !ok {
			writeProblem(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
			return
		}
		cancelled, err := service.CancelExperiment(mux.Vars(r)["id"])
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "experiment_cancel_failed", err.Error())
			return
		}
		if !cancelled {
			writeProblem(w, http.StatusConflict, "experiment_not_running", "The experiment is not running in this process.")
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{"status": "cancelling"})
	}
}

func compareExperimentHandler(service *internal.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := operator.Authorize(r); !ok {
			writeProblem(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
			return
		}
		tolerance := 0.05
		if raw := strings.TrimSpace(r.URL.Query().Get("tolerance_percent")); raw != "" {
			parsed, err := strconv.ParseFloat(raw, 64)
			if err != nil || parsed < 0 || parsed > 100 {
				writeProblem(w, http.StatusBadRequest, "invalid_comparison", "tolerance_percent must be a number between 0 and 100.")
				return
			}
			tolerance = parsed / 100
		}
		comparison, err := service.CompareExperiments(r.Context(), mux.Vars(r)["id"], strings.TrimSpace(r.URL.Query().Get("baseline")), tolerance)
		if errors.Is(err, internal.ErrExperimentNotFound) {
			writeProblem(w, http.StatusNotFound, "experiment_not_found", "No benchmark experiment has that id.")
			return
		}
		if errors.Is(err, internal.ErrBaselineNotFound) {
			writeProblem(w, http.StatusNotFound, "baseline_not_found", "No matching baseline benchmark experiment was found; pass baseline=<experiment-id>.")
			return
		}
		if err != nil {
			writeProblem(w, http.StatusBadRequest, "comparison_failed", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, comparison)
	}
}

func exportExperimentHandler(service *internal.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := operator.Authorize(r); !ok {
			writeProblem(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
			return
		}
		includeTraces := false
		switch strings.ToLower(strings.TrimSpace(r.URL.Query().Get("include_traces"))) {
		case "1", "true", "yes", "on":
			includeTraces = true
		}
		export, err := service.ExportExperiment(r.Context(), mux.Vars(r)["id"], includeTraces)
		if errors.Is(err, internal.ErrExperimentNotFound) {
			writeProblem(w, http.StatusNotFound, "experiment_not_found", "No benchmark experiment has that id.")
			return
		}
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "experiment_export_failed", err.Error())
			return
		}
		w.Header().Set("Content-Disposition", `attachment; filename="benchmark-experiment-`+export.Experiment.ID+`.json"`)
		writeJSON(w, http.StatusOK, export)
	}
}

func experimentEventsHandler(service *internal.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := operator.Authorize(r); !ok {
			writeProblem(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
			return
		}
		id := mux.Vars(r)["id"]
		var after int64
		if raw := strings.TrimSpace(r.Header.Get("Last-Event-ID")); raw != "" {
			after, _ = strconv.ParseInt(raw, 10, 64)
		}
		if raw := strings.TrimSpace(r.URL.Query().Get("after")); raw != "" {
			if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil {
				after = parsed
			}
		}
		backlog, events, err := service.Subscribe(r.Context(), id, after)
		if errors.Is(err, sql.ErrNoRows) {
			writeProblem(w, http.StatusNotFound, "experiment_not_found", "No benchmark experiment has that id.")
			return
		}
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "experiment_events_failed", err.Error())
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			writeProblem(w, http.StatusInternalServerError, "streaming_unavailable", "Streaming is unavailable on this response.")
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("X-Accel-Buffering", "no")
		writeEvent := func(event internal.Event) bool {
			raw, err := json.Marshal(event)
			if err != nil {
				return false
			}
			if _, err := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", event.Sequence, event.Type, raw); err != nil {
				return false
			}
			flusher.Flush()
			return true
		}
		for _, event := range backlog {
			if !writeEvent(event) {
				return
			}
		}
		heartbeat := time.NewTicker(15 * time.Second)
		defer heartbeat.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case <-heartbeat.C:
				if _, err := io.WriteString(w, ": keepalive\n\n"); err != nil {
					return
				}
				flusher.Flush()
			case event, open := <-events:
				if !open {
					return
				}
				if !writeEvent(event) {
					return
				}
			}
		}
	}
}

func localVLMStatusHandler(service *internal.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := operator.Authorize(r); !ok {
			writeProblem(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
			return
		}
		writeJSON(w, http.StatusOK, service.LocalVLM.Status(r.Context()))
	}
}

func localVLMStartHandler(service *internal.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := operator.Authorize(r); !ok {
			writeProblem(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
			return
		}
		var request internal.LocalVLMStartRequest
		decoder := json.NewDecoder(io.LimitReader(r.Body, maxExperimentBody+1))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil && !errors.Is(err, io.EOF) {
			writeProblem(w, http.StatusBadRequest, "invalid_local_vlm", "Local VLM start request is not valid JSON: "+err.Error())
			return
		}
		status, err := service.LocalVLM.Start(r.Context(), request)
		if err != nil {
			code := http.StatusBadRequest
			if strings.Contains(err.Error(), "insufficient free GPU memory") || strings.Contains(err.Error(), "is not available on 127.0.0.1") || strings.Contains(err.Error(), "running but not healthy") {
				code = http.StatusConflict
			}
			writeProblem(w, code, "local_vlm_start_failed", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, status)
	}
}

func localVLMStopHandler(service *internal.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := operator.Authorize(r); !ok {
			writeProblem(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
			return
		}
		result, err := service.LocalVLM.Stop(r.Context())
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "local_vlm_stop_failed", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, result)
	}
}

func requestBaseURL(r *http.Request) string {
	// The local CLI reaches the API through the owner transport, whose
	// synthetic Host (owner.vrooli.local) is not resolvable by a browser.
	// Prefer the real loopback listener port supplied by the lifecycle.
	if port := strings.TrimSpace(os.Getenv("API_PORT")); port != "" {
		return "http://127.0.0.1:" + port
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	host := strings.TrimSpace(r.Host)
	if host == "" {
		host = "127.0.0.1"
	}
	return scheme + "://" + host
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeProblem(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"status": "failed", "code": code, "message": message})
}
