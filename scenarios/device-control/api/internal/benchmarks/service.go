package benchmarks

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

const schemaSQL = `
CREATE TABLE IF NOT EXISTS device_control_benchmark_experiments (
  id TEXT PRIMARY KEY,
  status TEXT NOT NULL,
  request_json TEXT NOT NULL,
  experiment_json TEXT NOT NULL,
  events_json TEXT NOT NULL DEFAULT '[]',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_device_control_benchmark_experiments_created
  ON device_control_benchmark_experiments(created_at DESC);
CREATE TABLE IF NOT EXISTS device_control_benchmark_traces (
  id TEXT PRIMARY KEY,
  experiment_id TEXT NOT NULL,
  benchmark_id TEXT NOT NULL,
  controller_id TEXT NOT NULL,
  trial INTEGER NOT NULL,
  fixture TEXT NOT NULL,
  created_at TEXT NOT NULL,
  trace_json TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_device_control_benchmark_traces_experiment
  ON device_control_benchmark_traces(experiment_id, created_at DESC);
CREATE TABLE IF NOT EXISTS device_control_benchmark_replays (
  id TEXT PRIMARY KEY,
  trace_id TEXT NOT NULL,
  created_at TEXT NOT NULL,
  replay_json TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_device_control_benchmark_replays_trace
  ON device_control_benchmark_replays(trace_id, created_at DESC);
CREATE TABLE IF NOT EXISTS device_control_benchmark_simulations (
  id TEXT PRIMARY KEY,
  fixture TEXT NOT NULL,
  created_at TEXT NOT NULL,
  simulation_json TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_device_control_benchmark_simulations_fixture
  ON device_control_benchmark_simulations(fixture, created_at DESC);
CREATE TABLE IF NOT EXISTS device_control_benchmark_route_evaluations (
  id TEXT PRIMARY KEY,
  task_set_id TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  evaluation_json TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_device_control_benchmark_route_evaluations_created
  ON device_control_benchmark_route_evaluations(created_at DESC);
CREATE TABLE IF NOT EXISTS device_control_benchmark_route_decisions (
  id TEXT PRIMARY KEY,
  benchmark_id TEXT NOT NULL,
  policy_id TEXT NOT NULL,
  created_at TEXT NOT NULL,
  decision_json TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_device_control_benchmark_route_decisions_benchmark
  ON device_control_benchmark_route_decisions(benchmark_id, created_at DESC);
CREATE TABLE IF NOT EXISTS device_control_benchmark_route_feedback (
  id TEXT PRIMARY KEY,
  benchmark_id TEXT NOT NULL,
  policy_id TEXT NOT NULL,
  task_set_id TEXT NOT NULL DEFAULT '',
  decision_id TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  feedback_json TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_device_control_benchmark_route_feedback_state
  ON device_control_benchmark_route_feedback(benchmark_id, policy_id, created_at DESC);
`

func Schema() string { return schemaSQL }

// Database is the narrow persistence surface the benchmark service needs.
type Database interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type liveExperiment struct {
	mu          sync.RWMutex
	experiment  Experiment
	events      []Event
	subscribers map[chan Event]struct{}
	done        chan struct{}
	cancel      context.CancelFunc
	persisted   bool
}

// Service owns the catalog, playground oracle and benchmark experiments.
type Service struct {
	Catalog       Catalog
	Oracle        *PlaygroundOracle
	Browser       ScriptedBrowserFactory
	DB            Database
	Now           func() time.Time
	LocalVLM      *LocalVLMManager
	AgentSessions DeviceAgentBackend
	LiveSessions  LiveSessionBackend

	mu   sync.Mutex
	live map[string]*liveExperiment

	traceMu               sync.Mutex
	traceMemory           map[string]ObservationTrace
	replayMemory          map[string]ReplayEvaluation
	simulationMemory      map[string]SimulationEvaluation
	routeEvaluationMemory map[string]RouteEvaluation
	routeDecisionMemory   map[string]RoutePolicyDecision
	routeFeedbackMemory   map[string]RouteFeedback
}

func NewService(catalog Catalog, oracle *PlaygroundOracle, browser ScriptedBrowserFactory, db Database) *Service {
	service := &Service{
		Catalog: catalog, Oracle: oracle, Browser: browser, DB: db,
		Now: time.Now, LocalVLM: NewLocalVLMManager(), live: map[string]*liveExperiment{},
		traceMemory: map[string]ObservationTrace{}, replayMemory: map[string]ReplayEvaluation{},
		simulationMemory: map[string]SimulationEvaluation{}, routeEvaluationMemory: map[string]RouteEvaluation{},
		routeDecisionMemory: map[string]RoutePolicyDecision{}, routeFeedbackMemory: map[string]RouteFeedback{},
	}
	if oracle == nil {
		service.Oracle = NewPlaygroundOracle()
	}
	if db != nil {
		// A running experiment cannot survive a process restart because its
		// browser session and controller are process-owned. Mark it honestly
		// rather than showing a stale in-progress record.
		_, _ = db.ExecContext(context.Background(), `UPDATE device_control_benchmark_experiments SET status='interrupted', updated_at=? WHERE status='running'`, service.timestamp())
	}
	return service
}

func (s *Service) timestamp() string {
	return s.Now().UTC().Format(time.RFC3339Nano)
}

// experimentRunContext keeps the creating caller's authority and operator
// provenance for an asynchronous experiment while detaching its lifetime from
// the HTTP request. It never adds authority the request did not already hold.
func experimentRunContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithCancel(context.WithoutCancel(ctx))
}

// CreateExperiment validates and starts an asynchronous experiment. baseURL
// is the local API origin the managed browser uses to load the playground.
func (s *Service) CreateExperiment(ctx context.Context, owner, baseURL string, req ExperimentRequest) (Experiment, error) {
	return s.createExperiment(ctx, owner, baseURL, req, nil)
}

func (s *Service) createExperiment(ctx context.Context, owner, baseURL string, req ExperimentRequest, optimization *OptimizationSummary) (Experiment, error) {
	if err := s.applyRouteDecisionToRequest(ctx, &req); err != nil {
		return Experiment{}, err
	}
	if len(req.Benchmarks) == 0 {
		for _, item := range s.Catalog.Benchmarks {
			if item.Status == StatusAvailable {
				req.Benchmarks = append(req.Benchmarks, item.ID)
			}
		}
	}
	scope, err := normalizeContextMap(req.Context)
	if err != nil {
		return Experiment{}, err
	}
	req.Context = scope
	if err := ValidateRequest(s.Catalog, req); err != nil {
		return Experiment{}, err
	}
	needsBrowser := false
	needsAgentSessions := false
	for _, controller := range req.Controllers {
		if controller.Kind == ControllerScriptedBrowser || controller.Kind == ControllerOllamaBrowser || controller.Kind == ControllerGraphBrowser {
			needsBrowser = true
		}
		if controller.Kind == ControllerAgentSession {
			needsAgentSessions = true
		}
	}
	if needsBrowser {
		if s.Browser == nil {
			return Experiment{}, fmt.Errorf("managed browser is unavailable")
		}
		if s.Oracle == nil {
			return Experiment{}, fmt.Errorf("playground oracle is unavailable")
		}
	}
	if needsAgentSessions && s.AgentSessions == nil {
		return Experiment{}, fmt.Errorf("agent-session benchmark backend is unavailable")
	}
	host, _ := os.Hostname()
	environment := map[string]string{
		"goos": runtime.GOOS, "goarch": runtime.GOARCH, "host": host,
		"catalog_version": strconv.Itoa(s.Catalog.Version),
		"workers":         strconv.Itoa(effectiveWorkers(req.Workers)),
	}
	if buildIdentity := os.Getenv("VROOLI_BUILD_IDENTITY"); buildIdentity != "" {
		environment["build_identity"] = buildIdentity
	}
	exp := Experiment{
		ID: uuid.NewString(), Status: "running", Request: req,
		Optimization: optimization, Context: copyStringMap(scope),
		Environment: environment, StartedAt: s.Now().UTC(), Winners: map[string]string{},
	}
	for _, benchmarkID := range req.Benchmarks {
		for _, controller := range req.Controllers {
			if controller.Name == "" {
				controller.Name = controller.EffectiveID()
			}
			exp.Arms = append(exp.Arms, ArmState{
				BenchmarkID: benchmarkID, Controller: controller, Status: "active",
			})
		}
	}
	// Continue the operator's request authority (including a local operator
	// marker) into the asynchronous experiment without inheriting request
	// cancellation. A remote or signed caller keeps its own narrower identity,
	// so this never elevates an unauthenticated caller to the local desktop.
	runCtx, cancel := experimentRunContext(ctx)
	live := &liveExperiment{
		experiment: exp, subscribers: map[chan Event]struct{}{},
		done: make(chan struct{}), cancel: cancel,
	}
	s.mu.Lock()
	s.live[exp.ID] = live
	s.mu.Unlock()
	if err := s.persist(live, nil); err != nil {
		cancel()
		s.mu.Lock()
		delete(s.live, exp.ID)
		s.mu.Unlock()
		close(live.done)
		return Experiment{}, fmt.Errorf("persist benchmark experiment: %w", err)
	}
	runner := &CompositeRunner{External: &ExternalCommandRunner{}, Architecture: &ArchitectureRunner{LiveSessions: s.LiveSessions, Browser: s.Browser, BaseURL: baseURL, Owner: owner}}
	if needsBrowser {
		runner.Scripted = &ScriptedRunner{
			Oracle: s.Oracle, Browser: s.Browser, BaseURL: baseURL, Owner: owner,
			Traces: s,
		}
	}
	if s.AgentSessions != nil {
		runner.Agent = &AgentSessionRunner{Backend: s.AgentSessions, Owner: owner}
	}
	go func() {
		defer close(live.done)
		defer cancel()
		final := RunExperiment(runCtx, s.Catalog, exp.ID, req, runner, func(event Event) {
			s.publish(live, event)
		})
		// Always close the browser session opened by the runner.
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = runner.Close(closeCtx)
		closeCancel()
		if final.Status == "completed" || final.Status == "cancelled" || final.Status == "failed" {
			live.mu.Lock()
			final.StartedAt = live.experiment.StartedAt
			final.Optimization = live.experiment.Optimization
			final.Context = copyStringMap(live.experiment.Context)
			if final.Environment == nil {
				final.Environment = live.experiment.Environment
			}
			live.experiment = final
			events := append([]Event(nil), live.events...)
			live.mu.Unlock()
			if err := s.persist(live, events); err != nil {
				// The live view stays readable; surface persistence failure in status.
				live.mu.Lock()
				live.experiment.Error = appendError(live.experiment.Error, "persist result: "+err.Error())
				live.mu.Unlock()
			}
			if final.Status == "completed" && req.RouteDecisionID != "" {
				recordCtx, recordCancel := context.WithTimeout(context.Background(), routeExperimentRecordTimeout)
				capture := s.recordExperimentRouteOutcome(recordCtx, final)
				recordCancel()
				live.mu.Lock()
				live.experiment.RouteCapture = capture
				events := append([]Event(nil), live.events...)
				live.mu.Unlock()
				if err := s.persist(live, events); err != nil {
					live.mu.Lock()
					live.experiment.Error = appendError(live.experiment.Error, "persist route capture: "+err.Error())
					live.mu.Unlock()
				}
			}
		}
		s.finishSubscribers(live)
	}()
	return exp, nil
}

func appendError(existing, added string) string {
	if existing == "" {
		return added
	}
	return existing + "; " + added
}

func (s *Service) publish(live *liveExperiment, event Event) {
	live.mu.Lock()
	live.events = append(live.events, event)
	applyLiveEvent(&live.experiment, event)
	subscribers := make([]chan Event, 0, len(live.subscribers))
	for subscriber := range live.subscribers {
		subscribers = append(subscribers, subscriber)
	}
	live.mu.Unlock()
	// Checkpoint the ledger after every event so a process crash or interrupted
	// run still replays the events that actually happened after restart.
	if err := s.persist(live, nil); err != nil {
		live.mu.Lock()
		live.experiment.Error = appendError(live.experiment.Error, "persist event: "+err.Error())
		live.mu.Unlock()
	}
	for _, subscriber := range subscribers {
		select {
		case subscriber <- event:
		default:
		}
	}
}

func applyLiveEvent(exp *Experiment, event Event) {
	if event.Type == "experiment_finished" {
		finished := event.At
		exp.FinishedAt = &finished
		if exp.Winners == nil {
			exp.Winners = map[string]string{}
		}
		return
	}
	if event.BenchmarkID == "" || event.ControllerID == "" {
		return
	}
	for index := range exp.Arms {
		arm := &exp.Arms[index]
		if arm.BenchmarkID != event.BenchmarkID || arm.Controller.EffectiveID() != event.ControllerID {
			continue
		}
		switch event.Type {
		case "trial_finished":
			if event.Result != nil {
				arm.Trials = append(arm.Trials, *event.Result)
				arm.TrialsRun++
				updateArmStats(arm)
			}
		case "arm_stopped":
			arm.Status = "stopped"
			arm.StopReason = event.StopReason
			arm.StopDetail = event.Detail
			updateArmStats(arm)
		}
		return
	}
}

func (s *Service) finishSubscribers(live *liveExperiment) {
	live.mu.Lock()
	for subscriber := range live.subscribers {
		close(subscriber)
		delete(live.subscribers, subscriber)
	}
	live.mu.Unlock()
}

func (s *Service) GetExperiment(ctx context.Context, id string) (Experiment, bool, error) {
	s.mu.Lock()
	live := s.live[id]
	s.mu.Unlock()
	if live != nil {
		return liveExperimentSnapshot(live), true, nil
	}
	if s.DB == nil {
		return Experiment{}, false, nil
	}
	var raw string
	err := s.DB.QueryRowContext(ctx, `SELECT experiment_json FROM device_control_benchmark_experiments WHERE id=?`, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return Experiment{}, false, nil
	}
	if err != nil {
		return Experiment{}, false, err
	}
	var exp Experiment
	if err := json.Unmarshal([]byte(raw), &exp); err != nil {
		return Experiment{}, false, err
	}
	if exp.Status == "running" {
		// A stored running experiment has no live runner in this process, so
		// it cannot make progress. Report it honestly even if the startup
		// sweep could not update the row (for example a busy database).
		exp.Status = "interrupted"
		rawUpdated, err := json.Marshal(exp)
		if err == nil {
			_, _ = s.DB.ExecContext(ctx, `UPDATE device_control_benchmark_experiments SET status='interrupted', experiment_json=?, updated_at=? WHERE id=? AND status='running'`, string(rawUpdated), s.timestamp(), id)
		}
	}
	return exp, true, nil
}

// ListExperiments returns newest-first experiments, optionally capped. Running
// experiments are overlaid from the live registry so pollers see trial and arm
// updates between initial persistence and final persistence.
func (s *Service) ListExperiments(ctx context.Context, limit int) ([]Experiment, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if s.DB == nil {
		return []Experiment{}, nil
	}
	out, err := s.queryExperiments(ctx, `SELECT experiment_json FROM device_control_benchmark_experiments ORDER BY created_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	live := make(map[string]*liveExperiment, len(s.live))
	for id, item := range s.live {
		live[id] = item
	}
	s.mu.Unlock()
	for i := range out {
		if item := live[out[i].ID]; item != nil {
			out[i] = liveExperimentSnapshot(item)
		}
	}
	return out, nil
}

// liveExperimentSnapshot returns a detached copy so JSON encoding cannot race
// with live trial updates mutating the in-memory experiment.
func liveExperimentSnapshot(live *liveExperiment) Experiment {
	live.mu.RLock()
	defer live.mu.RUnlock()
	raw, err := json.Marshal(live.experiment)
	if err != nil {
		return live.experiment
	}
	var snapshot Experiment
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return live.experiment
	}
	return snapshot
}

// listAllExperiments reads every stored experiment. Recommendations and
// router evaluations must not silently ignore older evidence beyond the
// bounded list API's default page size.
func (s *Service) listAllExperiments(ctx context.Context) ([]Experiment, error) {
	if s.DB == nil {
		return []Experiment{}, nil
	}
	return s.queryExperiments(ctx, `SELECT experiment_json FROM device_control_benchmark_experiments ORDER BY created_at DESC, id DESC`)
}

func (s *Service) queryExperiments(ctx context.Context, query string, args ...any) ([]Experiment, error) {
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Experiment{}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var exp Experiment
		if err := json.Unmarshal([]byte(raw), &exp); err != nil {
			return nil, err
		}
		if exp.Status == "running" {
			s.mu.Lock()
			_, live := s.live[exp.ID]
			s.mu.Unlock()
			if !live {
				exp.Status = "interrupted"
			}
		}
		out = append(out, exp)
	}
	return out, rows.Err()
}

func (s *Service) CancelExperiment(id string) (bool, error) {
	s.mu.Lock()
	live := s.live[id]
	s.mu.Unlock()
	if live == nil {
		return false, nil
	}
	live.cancel()
	return true, nil
}

// Subscribe returns already-produced events and a live channel. The channel
// closes after experiment_finished or cancellation. For a completed or
// interrupted experiment whose runner is no longer live in this process, the
// persisted event ledger is replayed from sequence after+1; only a legacy row
// with no stored events falls back to one synthetic experiment_state event.
func (s *Service) Subscribe(ctx context.Context, id string, after int64) ([]Event, <-chan Event, error) {
	s.mu.Lock()
	live := s.live[id]
	s.mu.Unlock()
	if live == nil {
		exp, found, err := s.GetExperiment(ctx, id)
		if err != nil {
			return nil, nil, err
		}
		if !found {
			return nil, nil, sql.ErrNoRows
		}
		events, err := s.storedEvents(ctx, id)
		if err != nil {
			return nil, nil, err
		}
		if len(events) > 0 {
			backlog := make([]Event, 0, len(events))
			for _, event := range events {
				if event.Sequence > after {
					backlog = append(backlog, event)
				}
			}
			return backlog, closedEvents(), nil
		}
		if after >= 1 {
			return []Event{}, closedEvents(), nil
		}
		synthetic := []Event{{Sequence: 1, Type: "experiment_state", ExperimentID: id, Message: exp.Status}}
		return synthetic, closedEvents(), nil
	}
	live.mu.Lock()
	defer live.mu.Unlock()
	backlog := make([]Event, 0, len(live.events))
	for _, event := range live.events {
		if event.Sequence > after {
			backlog = append(backlog, event)
		}
	}
	select {
	case <-live.done:
		return backlog, closedEvents(), nil
	default:
	}
	ch := make(chan Event, 64)
	live.subscribers[ch] = struct{}{}
	return backlog, ch, nil
}

// storedEvents reads the persisted event ledger for an experiment. A missing
// or malformed ledger is treated as empty so legacy rows stay readable through
// the honest synthetic state event path.
func (s *Service) storedEvents(ctx context.Context, id string) ([]Event, error) {
	if s.DB == nil {
		return nil, nil
	}
	var raw string
	err := s.DB.QueryRowContext(ctx, `SELECT events_json FROM device_control_benchmark_experiments WHERE id=?`, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(raw) == "" || strings.TrimSpace(raw) == "null" {
		return nil, nil
	}
	var events []Event
	if err := json.Unmarshal([]byte(raw), &events); err != nil {
		return nil, nil
	}
	return events, nil
}

func closedEvents() <-chan Event {
	ch := make(chan Event)
	close(ch)
	return ch
}

func (s *Service) persist(live *liveExperiment, events []Event) error {
	if s.DB == nil {
		return nil
	}
	live.mu.RLock()
	exp := live.experiment
	if events == nil {
		events = append([]Event(nil), live.events...)
	}
	live.mu.RUnlock()
	reqJSON, err := json.Marshal(exp.Request)
	if err != nil {
		return err
	}
	expJSON, err := json.Marshal(exp)
	if err != nil {
		return err
	}
	eventsJSON, err := json.Marshal(events)
	if err != nil {
		return err
	}
	now := s.timestamp()
	created := exp.StartedAt.UTC().Format(time.RFC3339Nano)
	if created == "0001-01-01T00:00:00Z" {
		created = now
	}
	_, err = s.DB.ExecContext(context.Background(), `
INSERT INTO device_control_benchmark_experiments(id,status,request_json,experiment_json,events_json,created_at,updated_at)
VALUES(?,?,?,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET status=excluded.status, request_json=excluded.request_json,
  experiment_json=excluded.experiment_json, events_json=excluded.events_json, updated_at=excluded.updated_at`,
		exp.ID, exp.Status, string(reqJSON), string(expJSON), string(eventsJSON), created, now)
	return err
}
