import { buildApiUrl } from "@vrooli/api-base";
import { API_BASE, request } from "./client";

export interface BenchmarkMetric {
  name: string;
  unit: string;
  direction: "higher" | "lower";
  target?: number | null;
  source?: string;
}

export interface LiveTask {
  goal: string;
  expect_foreground_package?: string;
  expect_selected_control?: string;
  expect_screen_state?: string;
}

export interface BenchmarkProtocol {
  trials: number;
  timeout_ms: number;
  reset: string;
}

export interface Benchmark {
  id: string;
  name: string;
  family: "playground" | "external" | "device" | "architecture";
  level: number;
  surface: string;
  status: "available" | "planned" | "requires_setup";
  description: string;
  task?: string;
  tags?: string[];
  fixture?: string;
  live?: LiveTask;
  architecture?: {
    harness: string;
    workload?: string;
    steps?: number;
    fault_at_step?: number;
    fault_duration_steps?: number;
    lag_steps?: number;
    channels?: string[];
    levels?: string[];
  };
  controller?: string;
  requires_setup?: string;
  upstream?: string;
  metric: BenchmarkMetric;
  protocol: BenchmarkProtocol;
}

export interface BenchmarkStats {
  total: number;
  available: number;
  playground: number;
  external: number;
  device?: number;
  architecture?: number;
  planned: number;
  requires_setup: number;
}

export interface ControllerSpec {
  id?: string;
  name?: string;
  kind: string;
  version?: number;
  labels?: Record<string, string>;
  options?: Record<string, unknown>;
}

export interface SearchDimension {
  option: string;
  path?: string;
  values: Array<string | number | boolean>;
}

export interface GraphMutation {
  op: string;
  id?: string;
  node?: Record<string, unknown>;
  inputs?: string[];
  output?: string;
}

export interface GraphVariant {
  option: string;
  description?: string;
  path?: string;
  operations: GraphMutation[];
}

export interface SearchSpace {
  id: string;
  description?: string;
  base: ControllerSpec;
  dimensions?: SearchDimension[];
  variants?: GraphVariant[];
  sampler?: string;
  max_candidates?: number;
  seed?: number;
}

export interface OptimizationSpace {
  id: string;
  name: string;
  description: string;
  benchmarks: string[];
  space: SearchSpace;
}

export interface ConfigRecommendation {
  config_key: string;
  controller: ControllerSpec;
  experiments: number;
  trials: number;
  valid_trials: number;
  passed_trials: number;
  success_rate?: number;
  metric_median?: number;
  metric_p95?: number;
  best_metric?: number;
  actions: number;
  wall_ms: number;
  actions_per_second?: number;
  avg_wall_ms?: number;
  avg_cost_micros?: number;
  avg_inference_calls?: number;
  inference_calls?: number;
  input_tokens?: number;
  output_tokens?: number;
  cost_micros: number;
  meets_target: boolean;
}

export interface Recommendation {
  benchmark_id: string;
  metric: BenchmarkMetric;
  evidence_experiments: number;
  ranked: ConfigRecommendation[];
  winner?: ConfigRecommendation;
}

export interface ControllerOption {
  name: string;
  description: string;
  type?: "string" | "integer" | "number" | "boolean" | "enum" | "json";
  values?: string[];
  default?: string;
  multiline?: boolean;
  format?: "graph" | "live-graph";
}

export interface ControllerInfo {
  kind: string;
  status: string;
  description: string;
  options?: ControllerOption[];
}

export interface GraphField {
  name: string;
  description: string;
  type: "string" | "integer" | "number" | "boolean" | "enum" | "json" | "object" | "array" | "map";
  values?: string[];
  default?: string;
  multiline?: boolean;
  fields?: GraphField[];
  item?: GraphField;
}

export interface GraphComponentInfo {
  type: string;
  family: string;
  description: string;
  fields?: GraphField[];
}

export interface BenchmarkSuite {
  id: string;
  name: string;
  description: string;
  benchmarks: string[];
}

export interface BenchmarkCatalog {
  version: number;
  benchmarks: Benchmark[];
  stats: BenchmarkStats;
  controllers: ControllerInfo[];
  graph_components?: GraphComponentInfo[];
  live_graph_components?: GraphComponentInfo[];
  suites?: BenchmarkSuite[];
  optimization_spaces?: OptimizationSpace[];
  recommendations: Record<string, Recommendation>;
  playground_url: string;
  early_stop_policy: Record<string, string>;
}

export interface TrialResult {
  benchmark_id: string;
  controller_id: string;
  trial: number;
  outcome: string;
  metric?: number;
  success: boolean;
  reason?: string;
  wall_ms: number;
  actions: number;
  observation_calls?: number;
  inference_calls?: number;
  input_tokens?: number;
  output_tokens?: number;
  cost_micros?: number;
}

export interface ArmState {
  benchmark_id: string;
  controller: ControllerSpec;
  status: string;
  stop_reason?: string;
  stop_detail?: string;
  trials_run: number;
  valid_trials: number;
  passed_trials: number;
  failed_trials: number;
  invalid_trials: number;
  metric_median?: number;
  metric_p95?: number;
  best_metric?: number;
  success_rate?: number;
  actions: number;
  wall_ms: number;
  actions_per_second?: number;
  inference_calls?: number;
  cost_micros: number;
  trials?: TrialResult[];
}

export interface OptimizationSummary {
  search_space_id: string;
  description?: string;
  sampler: string;
  seed: number;
  space_size: number;
  max_candidates: number;
  candidate_count: number;
  truncated: boolean;
}

export interface RouteCapture {
  decision_id: string;
  benchmark_id?: string;
  source?: string;
  source_id?: string;
  metric?: number;
  feedback_id?: string;
  reward?: number;
  regret?: number;
  optimal?: boolean;
  model_version?: number;
  error?: string;
}

export interface BenchmarkEvent {
  sequence: number;
  at?: string;
  type: string;
  experiment_id: string;
  benchmark_id?: string;
  controller_id?: string;
  trial?: number;
  result?: TrialResult;
  stop_reason?: string;
  detail?: string;
  message?: string;
}

export interface BenchmarkExperiment {
  id: string;
  status: string;
  request: {
    benchmarks: string[];
    controllers: ControllerSpec[];
    policy?: Record<string, unknown>;
    workers?: number;
    seed?: number;
    context?: Record<string, string>;
    route_decision_id?: string;
    route_note?: string;
  };
  optimization?: OptimizationSummary;
  environment?: Record<string, string>;
  arms: ArmState[];
  winners?: Record<string, string>;
  pareto_frontier?: Record<string, Array<{ arm: string; controller_id: string; metric?: number }>>;
  route_capture?: RouteCapture;
  started_at: string;
  finished_at?: string;
  error?: string;
}

export interface RouteRuntime {
  planning_mode?: string;
  observation_preference?: string;
  inference_profile?: string;
  max_iterations?: number;
  max_duration_ms?: number;
  planner_timeout_ms?: number;
  planner_max_output_tokens?: number;
  navigation_memory?: string;
  graph?: { nodes?: unknown[]; output?: string } & Record<string, unknown>;
}

export interface RouteDecision {
  decision_id: string;
  benchmark_id: string;
  metric: BenchmarkMetric;
  policy_id: string;
  context?: Record<string, string>;
  routed: boolean;
  selected?: ControllerSpec;
  selected_config_key?: string;
  reason: string;
  evaluated_at: string;
  model?: { kind?: string; samples?: number };
  runtime?: RouteRuntime;
  runtime_error?: string;
}

export interface RouteFeedback {
  id: string;
  decision_id: string;
  benchmark_id: string;
  policy_id: string;
  selected_config_key?: string;
  observed_metric?: number;
  success: boolean;
  wall_ms?: number;
  actions?: number;
  reward: number;
  regret: number;
  optimal: boolean;
  model_version: number;
  source?: string;
  source_id?: string;
  note?: string;
  recorded_at: string;
}

export interface RouterState {
  benchmark_id: string;
  policy_id: string;
  task_set_id?: string;
  observations: number;
  successes: number;
  failures: number;
  optimal_rate?: number;
  mean_reward?: number;
  cumulative_regret: number;
  mean_regret?: number;
  drift: string;
  regret_drift?: number;
  model_version: number;
  last_observed_at?: string;
}

export interface ReplayEvaluation {
  id: string;
  trace_id: string;
  benchmark_id?: string;
  fixture?: string;
  created_at: string;
  results?: Array<{ detector: string; accuracy?: number; mean_latency_ms?: number }>;
  policies?: Array<{ policy: string; action_agreement?: number; mean_latency_ms?: number }>;
  graphs?: Array<{ graph: string; action_agreement?: number; ticks?: number; errors?: number }>;
}

export interface SimulationEvaluation {
  id: string;
  fixture: string;
  trace_id?: string;
  mode: string;
  created_at: string;
  wall_ms?: number;
  policy_results?: Array<{ policy: string; trials: number; successes: number; metric_median?: number }>;
  trials: unknown[];
}

export interface ComparisonDelta {
  baseline?: number;
  candidate?: number;
  delta?: number;
  relative_delta?: number;
  improvement?: boolean;
}

export interface MetricComparison extends ComparisonDelta {
  name: string;
  unit?: string;
  direction: "higher" | "lower";
}

export interface ArmSnapshot {
  status: string;
  stop_reason?: string;
  config_key: string;
  trials_run: number;
  valid_trials: number;
  passed_trials: number;
  success_rate?: number;
  metric_median?: number;
  metric_p95?: number;
  best_metric?: number;
  avg_wall_ms: number;
  actions_per_second?: number;
  avg_cost_micros: number;
  avg_inference_calls: number;
}

export interface ArmComparison {
  benchmark_id: string;
  controller_id: string;
  key: string;
  config_changed?: boolean;
  baseline?: ArmSnapshot;
  candidate?: ArmSnapshot;
  metric?: MetricComparison;
  success_rate?: ComparisonDelta;
  avg_wall_ms?: ComparisonDelta;
  actions_per_second?: ComparisonDelta;
  avg_cost_micros?: ComparisonDelta;
  avg_inference_calls?: ComparisonDelta;
  classification: string;
  improvements?: string[];
  regressions?: string[];
}

export interface BenchmarkComparison {
  candidate: { id: string; status: string; started_at: string; finished_at?: string };
  baseline: { id: string; status: string; started_at: string; finished_at?: string };
  baseline_auto?: boolean;
  tolerance: number;
  verdict: string;
  summary: Record<string, number>;
  arms: ArmComparison[];
}

export interface BenchmarkExperimentList {
  experiments: BenchmarkExperiment[];
}

export const benchmarkKeys = {
  catalog: ["benchmarks"] as const,
  experiments: ["benchmark-experiments"] as const,
  routeDecisions: ["benchmark-route-decisions"] as const,
  routerState: ["benchmark-router-state"] as const,
  routeFeedback: ["benchmark-route-feedback"] as const,
  replays: ["benchmark-replays"] as const,
  simulations: ["benchmark-simulations"] as const,
  experimentComparison: (id: string) => ["benchmark-experiment-comparison", id] as const,
};

export function getBenchmarks(signal?: AbortSignal): Promise<BenchmarkCatalog> {
  return request<BenchmarkCatalog>("/api/v1/benchmarks", { signal });
}

export function listBenchmarkExperiments(
  limit = 12,
  signal?: AbortSignal,
): Promise<BenchmarkExperimentList> {
  return request<BenchmarkExperimentList>(`/api/v1/benchmarks/experiments?limit=${limit}`, { signal });
}

export function createBenchmarkExperiment(
  body: {
    benchmarks: string[];
    controllers: ControllerSpec[];
    policy?: Record<string, unknown>;
    workers?: number;
    seed?: number;
    context?: Record<string, string>;
  },
  signal?: AbortSignal,
): Promise<BenchmarkExperiment> {
  return request<BenchmarkExperiment>("/api/v1/benchmarks/experiments", {
    method: "POST",
    body: JSON.stringify(body),
    signal,
  });
}

export function createBenchmarkOptimization(
  body: {
    benchmarks: string[];
    space: SearchSpace;
    policy?: Record<string, unknown>;
    workers?: number;
    seed?: number;
    context?: Record<string, string>;
  },
  signal?: AbortSignal,
): Promise<BenchmarkExperiment> {
  return request<BenchmarkExperiment>("/api/v1/benchmarks/optimize", {
    method: "POST",
    body: JSON.stringify(body),
    signal,
  });
}

const benchmarkEventTypes = [
  "experiment_started",
  "trial_started",
  "trial_finished",
  "arm_stopped",
  "experiment_finished",
  "experiment_state",
] as const;

export function compareBenchmarkExperiment(
  id: string,
  baseline?: string,
  tolerancePercent = 5,
  signal?: AbortSignal,
): Promise<BenchmarkComparison> {
  const query = new URLSearchParams({ tolerance_percent: String(tolerancePercent) });
  if (baseline) query.set("baseline", baseline);
  return request<BenchmarkComparison>(
    `/api/v1/benchmarks/experiments/${encodeURIComponent(id)}/compare?${query.toString()}`,
    { signal },
  );
}

/** Subscribe to one experiment's live events. Running experiments stream as they happen; completed or interrupted experiments replay their persisted ledger (one synthetic state event only for legacy rows). Either terminal event closes the stream so EventSource does not reconnect in a loop. */
export function watchBenchmarkExperiment(
  id: string,
  onEvent: (event: BenchmarkEvent) => void,
): () => void {
  if (typeof EventSource === "undefined") return () => {};
  const source = new EventSource(
    buildApiUrl(`/api/v1/benchmarks/experiments/${encodeURIComponent(id)}/events`, {
      baseUrl: API_BASE,
    }),
  );
  let closed = false;
  const close = () => {
    if (closed) return;
    closed = true;
    source.close();
  };
  const handler = (message: Event) => {
    const data = (message as MessageEvent<unknown>).data;
    if (typeof data !== "string") return;
    try {
      const value: unknown = JSON.parse(data);
      if (typeof value !== "object" || value === null || !("type" in value)) return;
      const event = value as BenchmarkEvent;
      if (typeof event.type !== "string") return;
      onEvent(event);
      if (event.type === "experiment_finished" || event.type === "experiment_state") close();
    } catch {
      // Ignore malformed frames; the stream stays open for the next event.
    }
  };
  for (const type of benchmarkEventTypes) source.addEventListener(type, handler);
  return close;
}

export function listRouteDecisions(
  limit = 6,
  signal?: AbortSignal,
): Promise<{ route_decisions: RouteDecision[] }> {
  return request(`/api/v1/benchmarks/route-decisions?limit=${limit}`, { signal });
}

export function listRouterState(
  driftWindow = 5,
  signal?: AbortSignal,
): Promise<{ router_state: RouterState[] }> {
  return request(`/api/v1/benchmarks/router-state?drift_window=${driftWindow}`, { signal });
}

export function listRouteFeedback(
  limit = 6,
  signal?: AbortSignal,
): Promise<{ route_feedback: RouteFeedback[] }> {
  return request(`/api/v1/benchmarks/route-feedback?limit=${limit}`, { signal });
}

export function listReplays(
  limit = 6,
  signal?: AbortSignal,
): Promise<{ replays: ReplayEvaluation[] }> {
  return request(`/api/v1/benchmarks/replays?limit=${limit}`, { signal });
}

export function listSimulations(
  limit = 6,
  signal?: AbortSignal,
): Promise<{ simulations: SimulationEvaluation[] }> {
  return request(`/api/v1/benchmarks/simulations?limit=${limit}`, { signal });
}

export function cancelBenchmarkExperiment(
  id: string,
  signal?: AbortSignal,
): Promise<{ status: string }> {
  return request<{ status: string }>(
    `/api/v1/benchmarks/experiments/${encodeURIComponent(id)}/cancel`,
    { method: "POST", body: "{}", signal },
  );
}

export function createBenchmarkRouteRun(
  decisionID: string,
  body: { policy?: Record<string, unknown>; route_note?: string; seed?: number } = {},
  signal?: AbortSignal,
): Promise<BenchmarkExperiment> {
  return request<BenchmarkExperiment>("/api/v1/benchmarks/experiments", {
    method: "POST",
    body: JSON.stringify({ route_decision_id: decisionID, ...body }),
    signal,
  });
}
