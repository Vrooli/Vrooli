import { request } from "./client";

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
  family: "playground" | "external" | "device";
  level: number;
  surface: string;
  status: "available" | "planned" | "requires_setup";
  description: string;
  task?: string;
  tags?: string[];
  fixture?: string;
  live?: LiveTask;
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

export interface BenchmarkCatalog {
  version: number;
  benchmarks: Benchmark[];
  stats: BenchmarkStats;
  controllers: Array<{ kind: string; status: string; description: string }>;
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

export interface BenchmarkExperiment {
  id: string;
  status: string;
  request: {
    benchmarks: string[];
    controllers: ControllerSpec[];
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
    seed?: number;
  },
  signal?: AbortSignal,
): Promise<BenchmarkExperiment> {
  return request<BenchmarkExperiment>("/api/v1/benchmarks/experiments", {
    method: "POST",
    body: JSON.stringify(body),
    signal,
  });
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
