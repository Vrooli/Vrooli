import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanupTestProviders } from "@vrooli/api-base/testing";
import { act, cleanup, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { renderWithProviders } from "../test-utils";
import { i18n, setLocale } from "../i18n";
import { strings } from "../consts/strings";
import BenchmarksPage from "./BenchmarksPage";

const labels = strings.pages.benchmarks;
const translate = i18n.t as unknown as (key: string, options?: Record<string, unknown>) => string;
const tr = (key: string, vars?: Record<string, string | number>) => translate(key, vars);

const catalog = {
  version: 1,
  benchmarks: [
    {
      id: "reaction-time",
      name: "Reaction time",
      family: "playground",
      level: 2,
      surface: "browser",
      status: "available",
      description: "Click the target as soon as it turns green.",
      fixture: "reaction-time",
      controller: "scripted-browser",
      metric: { name: "reaction_ms", unit: "ms", direction: "lower", target: 450 },
      protocol: { trials: 5, timeout_ms: 15000, reset: "page-reload" },
    },
    {
      id: "aim-trainer",
      name: "Aim trainer",
      family: "playground",
      level: 2,
      surface: "browser",
      status: "available",
      description: "Click targets quickly.",
      fixture: "aim-trainer",
      controller: "scripted-browser",
      metric: { name: "targets_per_second", unit: "targets/s", direction: "higher", target: 2.5 },
      protocol: { trials: 5, timeout_ms: 20000, reset: "page-reload" },
    },
    {
      id: "dynamic-capability-loss",
      name: "Dynamic capability loss",
      family: "architecture",
      level: 5,
      surface: "multi",
      status: "available",
      description: "Preferred observation channel loss with declared fallback.",
      controller: "architecture-harness",
      architecture: { harness: "capability-loss", steps: 6 },
      metric: { name: "recovery_success_rate", unit: "ratio", direction: "higher" },
      protocol: { trials: 5, timeout_ms: 120000, reset: "task" },
    },
    {
      id: "osworld",
      name: "OSWorld",
      family: "external",
      level: 4,
      surface: "desktop",
      status: "requires_setup",
      description: "Real desktop tasks.",
      requires_setup: "Provision OSWorld VMs and configure an adapter.",
      metric: { name: "success_rate", unit: "ratio", direction: "higher" },
      protocol: { trials: 10, timeout_ms: 600000, reset: "adapter" },
    },
  ],
  stats: { total: 4, available: 3, playground: 2, external: 1, architecture: 1, planned: 0, requires_setup: 1 },
  controllers: [
    {
      kind: "scripted-browser",
      status: "available",
      description: "Drive the managed browser through the local playground.",
      options: [
        {
          name: "observation",
          description: "Reaction-time observation source.",
          type: "enum",
          values: ["frame", "oracle"],
          default: "frame",
        },
        { name: "poll_ms", description: "Polling interval.", type: "integer", default: "25" },
        { name: "record_trace", description: "Record a trace.", type: "boolean", default: "false" },
      ],
    },
    {
      kind: "architecture-harness",
      status: "available",
      description: "Run an architecture-resilience benchmark on the deterministic in-process harness.",
      options: [
        {
          name: "staleness_policy",
          description: "Stale observation policy.",
          values: ["check", "ignore"],
          default: "check",
        },
      ],
    },
    {
      kind: "graph-browser",
      status: "available",
      description: "Compose a graph architecture.",
      options: [
        {
          name: "graph",
          description: "Graph document with nodes and output.",
          type: "json",
          multiline: true,
          format: "graph",
        },
        { name: "poll_ms", description: "Polling interval.", type: "integer", default: "5" },
      ],
    },
    {
      kind: "agent-session",
      status: "available",
      description: "Run a live agent session.",
      options: [
        {
          name: "graph",
          description: "Live graph document.",
          type: "json",
          multiline: true,
          format: "live-graph",
        },
      ],
    },
  ],
  graph_components: [
    {
      type: "observer.frame",
      family: "observation",
      description: "Capture the current frame.",
    },
    {
      type: "memory.recent",
      family: "memory",
      description: "Return recent actions.",
      fields: [
        { name: "max", description: "Recent actions retained.", type: "integer", default: "4" },
      ],
    },
    {
      type: "executor.browser",
      family: "execution",
      description: "Execute the canonical decision.",
    },
    {
      type: "detector.color",
      family: "perception",
      description: "Detect a color region.",
      fields: [
        {
          name: "regions",
          description: "Regions to scan.",
          type: "array",
          item: {
            name: "",
            description: "Region.",
            type: "object",
            fields: [
              {
                name: "center",
                description: "Region center.",
                type: "array",
                item: { name: "", description: "Coordinate.", type: "number" },
              },
              { name: "min_matches", description: "Minimum matches.", type: "integer" },
            ],
          },
        },
        {
          name: "predicate",
          description: "Color threshold.",
          type: "object",
          fields: [
            { name: "min_green", description: "Minimum green.", type: "integer" },
          ],
        },
      ],
    },
  ],
  live_graph_components: [
    {
      type: "observer.world",
      family: "observation",
      description: "Expose the world summary.",
    },
    {
      type: "bridge.plan",
      family: "adapter",
      description: "Bridge a frame action to a live plan.",
      fields: [
        {
          name: "key_map",
          description: "Platform key map.",
          type: "map",
          item: { name: "", description: "Platform key.", type: "string" },
        },
      ],
    },
  ],
  suites: [
    {
      id: "smoke",
      name: "Quick smoke",
      description: "Short smoke suite.",
      benchmarks: ["reaction-time", "aim-trainer"],
    },
    {
      id: "architecture-resilience",
      name: "Architecture resilience",
      description: "In-process architecture fault-injection suite.",
      benchmarks: ["dynamic-capability-loss"],
    },
  ],
  optimization_spaces: [
    {
      id: "reaction-grid",
      name: "Reaction observation grid",
      description: "Compare frame and oracle observations on reaction-time.",
      benchmarks: ["reaction-time"],
      space: {
        id: "reaction-grid",
        description: "Compare frame and oracle observations on reaction-time.",
        base: {
          kind: "scripted-browser",
          options: { observation: "frame", poll_ms: 25 },
        },
        dimensions: [{ option: "observation", values: ["frame", "oracle"] }],
        sampler: "grid",
        max_candidates: 4,
      },
    },
  ],
  recommendations: {
    "reaction-time": {
      benchmark_id: "reaction-time",
      metric: { name: "reaction_ms", unit: "ms", direction: "lower", target: 450 },
      evidence_experiments: 1,
      ranked: [],
      winner: {
        config_key: "scripted:abc",
        controller: { id: "frame", kind: "scripted-browser" },
        experiments: 1,
        trials: 3,
        valid_trials: 3,
        passed_trials: 3,
        success_rate: 1,
        metric_median: 88,
        actions: 3,
        wall_ms: 900,
        avg_wall_ms: 300,
        cost_micros: 0,
        meets_target: true,
      },
    },
  },
  playground_url: "/benchmarks/playground",
  early_stop_policy: {},
};

const routeDecision = {
  decision_id: "decision-12345678",
  benchmark_id: "reaction-time",
  metric: { name: "reaction_ms", unit: "ms", direction: "lower", target: 450 },
  policy_id: "context-linucb",
  context: { platform: "linux", app: "chromium" },
  routed: true,
  selected: { id: "sim-small", kind: "simulated-policy", name: "Sim small" },
  selected_config_key: "simulated-policy:abc",
  reason: "selected sim-small",
  evaluated_at: "2026-12-23T14:00:00Z",
  model: { kind: "context-linucb", samples: 2 },
  runtime_error:
    'route decision configuration cannot be applied to a live agent session: controller kind "simulated-policy" is not deployable to an agent session',
};
const graphDecision = {
  ...routeDecision,
  decision_id: "decision-graph-live",
  selected: { id: "graph-rules", kind: "agent-session", name: "Graph rules" },
  selected_config_key: "agent-session:graph-rules",
  runtime_error: undefined,
  runtime: {
    planning_mode: "automatic",
    observation_preference: "semantic-only",
    inference_profile: "local-first",
    max_iterations: 3,
    max_duration_ms: 20000,
    graph: {
      output: "verify",
      nodes: [{ id: "world" }, { id: "plan" }, { id: "verify" }],
    },
  },
};
const routerState = {
  benchmark_id: "reaction-time",
  policy_id: "context-linucb",
  observations: 2,
  successes: 2,
  failures: 0,
  mean_reward: 0.5,
  cumulative_regret: 1,
  mean_regret: 0.5,
  drift: "stable",
  model_version: 2,
};
const routeFeedback = {
  id: "feedback-12345678",
  decision_id: routeDecision.decision_id,
  benchmark_id: "reaction-time",
  policy_id: "context-linucb",
  observed_metric: 64,
  success: true,
  reward: 0.5,
  regret: 0.5,
  optimal: false,
  model_version: 2,
  source: "benchmark-experiment",
  note: "route-run live verification",
  recorded_at: "2026-12-23T14:01:00Z",
};
const replayEvaluation = {
  id: "replay-1",
  trace_id: "trace-12345678",
  benchmark_id: "reaction-time",
  fixture: "reaction-time",
  created_at: "2026-12-23T13:00:00Z",
  results: [{ detector: "green-target", accuracy: 0.9 }],
};
const simulationEvaluation = {
  id: "simulation-1",
  fixture: "2048",
  mode: "policies",
  created_at: "2026-12-23T13:30:00Z",
  trials: [{ fixture: "2048", seed: 1, success: true, metric: 16 }],
};

const reactionName = catalog.benchmarks[0]!.name;
const aimName = catalog.benchmarks[1]!.name;
const externalSetup = catalog.benchmarks.find((item) => item.id === "osworld")!.requires_setup as string;
const winnerControllerName = "frame";

const experiment = {
  id: "abcdefgh-1234-5678-9012-abcdefghijkl",
  status: "completed",
  request: {
    benchmarks: ["reaction-time"],
    controllers: [{ id: "browser-001", kind: "scripted-browser" }],
  },
  optimization: {
    search_space_id: "reaction-grid",
    sampler: "grid",
    seed: 1,
    space_size: 4,
    max_candidates: 2,
    candidate_count: 2,
    truncated: true,
  },
  arms: [
    {
      benchmark_id: "reaction-time",
      controller: { id: "browser-001", kind: "scripted-browser" },
      status: "stopped",
      stop_reason: "target_met",
      trials_run: 1,
      valid_trials: 1,
      passed_trials: 1,
      failed_trials: 0,
      invalid_trials: 0,
      metric_median: 88,
      success_rate: 1,
      actions: 1,
      wall_ms: 420,
      actions_per_second: 2.4,
      avg_wall_ms: 420,
      cost_micros: 0,
    },
  ],
  winners: { "reaction-time": "reaction-time/browser-001" },
  started_at: "2026-12-23T12:00:00Z",
};

const comparison = {
  candidate: { id: experiment.id, status: "completed", started_at: "2026-12-23T12:00:00Z" },
  baseline: { id: "previous-1234", status: "completed", started_at: "2026-12-23T10:00:00Z" },
  baseline_auto: true,
  tolerance: 0.05,
  verdict: "improved",
  summary: { improved: 1, regressed: 0, mixed: 0, unchanged: 0, incomparable: 0, added: 0, removed: 0 },
  arms: [
    {
      benchmark_id: "reaction-time",
      controller_id: "browser-001",
      key: "reaction-time/browser-001",
      candidate: { status: "stopped", config_key: "scripted:new", trials_run: 1, valid_trials: 1, passed_trials: 1, metric_median: 88, success_rate: 1, avg_wall_ms: 420, avg_cost_micros: 0, avg_inference_calls: 0 },
      baseline: { status: "stopped", config_key: "scripted:old", trials_run: 1, valid_trials: 1, passed_trials: 1, metric_median: 120, success_rate: 1, avg_wall_ms: 500, avg_cost_micros: 0, avg_inference_calls: 0 },
      metric: { name: "reaction_ms", unit: "ms", direction: "lower", baseline: 120, candidate: 88, delta: -32, improvement: true },
      classification: "improved",
      improvements: ["metric"],
      config_changed: true,
    },
  ],
};

function setupFetch() {
  const calls: Array<{ url: string; method: string; body?: unknown }> = [];
  vi.stubGlobal(
    "fetch",
    vi.fn((url: unknown, init: RequestInit = {}) => {
      const path = new URL(String(url), window.location.origin).pathname;
      const method = init.method ?? "GET";
      calls.push({
        url: String(url),
        method,
        body: typeof init.body === "string" ? JSON.parse(init.body) : undefined,
      });
      if (path === "/api/v1/benchmarks") return Promise.resolve(Response.json(catalog));
      if (path === "/api/v1/benchmarks/experiments" && method === "POST") {
        return Promise.resolve(
          Response.json(
            { ...experiment, id: "new-experiment-id", status: "running", optimization: undefined },
            { status: 201 },
          ),
        );
      }
      if (path === "/api/v1/benchmarks/optimize" && method === "POST") {
        return Promise.resolve(
          Response.json(
            {
              ...experiment,
              id: "optimized-experiment-id",
              status: "running",
              optimization: {
                search_space_id: "reaction-grid",
                sampler: "grid",
                seed: 0,
                space_size: 2,
                max_candidates: 4,
                candidate_count: 2,
                truncated: false,
              },
            },
            { status: 201 },
          ),
        );
      }
      if (path === "/api/v1/benchmarks/experiments") {
        return Promise.resolve(Response.json({ experiments: [experiment] }));
      }
      if (path === `/api/v1/benchmarks/experiments/${experiment.id}/compare`) {
        return Promise.resolve(Response.json(comparison));
      }
      if (path === "/api/v1/benchmarks/route-decisions") {
        return Promise.resolve(Response.json({ route_decisions: [routeDecision, graphDecision] }));
      }
      if (path === "/api/v1/benchmarks/router-state") {
        return Promise.resolve(Response.json({ router_state: [routerState] }));
      }
      if (path === "/api/v1/benchmarks/route-feedback") {
        return Promise.resolve(Response.json({ route_feedback: [routeFeedback] }));
      }
      if (path === "/api/v1/benchmarks/replays") {
        return Promise.resolve(Response.json({ replays: [replayEvaluation] }));
      }
      if (path === "/api/v1/benchmarks/simulations") {
        return Promise.resolve(Response.json({ simulations: [simulationEvaluation] }));
      }
      return Promise.resolve(Response.json({ code: "not_found" }, { status: 404 }));
    }),
  );
  return calls;
}

describe("Benchmarks page", () => {
  beforeEach(async () => {
    await setLocale("en");
  });
  afterEach(() => {
    cleanup();
    cleanupTestProviders();
    vi.unstubAllGlobals();
  });

  it("shows the playground, measured recommendations, catalog, and recent experiments", async () => {
    setupFetch();
    renderWithProviders(<BenchmarksPage />);

    expect(await screen.findByRole("heading", { name: tr(labels.title) })).toBeVisible();
    const frame = await screen.findByTitle(reactionName);
    expect(frame).toHaveAttribute("src", expect.stringContaining("/benchmarks/playground/reaction-time"));
    expect(screen.getByRole("link", { name: new RegExp(tr(labels.openPlayground)) })).toHaveAttribute(
      "href",
      expect.stringContaining("/benchmarks/playground/reaction-time"),
    );
    expect(screen.getByText(new RegExp(tr(labels.recommendationsTitle)))).toBeVisible();
    expect(screen.getAllByText(winnerControllerName).length).toBeGreaterThan(0);
    expect(screen.getByText(tr(labels.meetsTarget))).toBeVisible();
    expect(screen.getByRole("heading", { name: tr(labels.routingTitle) })).toBeVisible();
    expect(screen.getByText(tr(labels.routerStateTitle))).toBeVisible();
    expect(screen.getByText(/Sim small/)).toBeVisible();
    expect(screen.getByText(/not deployable to an agent session/)).toBeVisible();
    expect(screen.getByText(/Live graph: 3 nodes/)).toBeVisible();
    expect(
      screen.getByText(tr(labels.liveRuntimeProfile, { profile: "local-first" })),
    ).toBeVisible();
    expect(screen.getByText(/route-run live verification/)).toBeVisible();
    expect(screen.getByText(tr(labels.replaysTitle))).toBeVisible();
    expect(screen.getByText(tr(labels.simulationsTitle))).toBeVisible();
    expect(screen.getByText("2048")).toBeVisible();
    expect(screen.getByText(new RegExp(tr(labels.optimization, { id: "reaction-grid" })))).toBeVisible();
    expect(screen.getByText(new RegExp(tr(labels.truncated)))).toBeVisible();
    expect(screen.getByText(/reaction-time\/browser-001/)).toBeVisible();
    expect(screen.getByText(externalSetup)).toBeVisible();
    expect(screen.getByRole("link", { name: new RegExp(tr(labels.exportRecord)) })).toHaveAttribute(
      "download",
      expect.stringContaining(experiment.id),
    );

    await userEvent.setup().click(screen.getByRole("button", { name: aimName }));
    expect(await screen.findByTitle(aimName)).toHaveAttribute(
      "src",
      expect.stringContaining("/benchmarks/playground/aim-trainer"),
    );
  });

  it("starts a single-trial experiment from a catalog card", async () => {
    const calls = setupFetch();
    renderWithProviders(<BenchmarksPage />);
    const catalogSection = (await screen.findByRole("heading", { name: tr(labels.catalogTitle) })).closest("section");
    expect(catalogSection).not.toBeNull();
    const card = within(catalogSection as HTMLElement).getByText(reactionName, { selector: "strong" }).closest("article");
    expect(card).not.toBeNull();
    await userEvent.setup().click(
      within(card as HTMLElement).getByRole("button", { name: new RegExp(tr(labels.runTrial)) }),
    );
    await waitFor(() => {
      const post = calls.find(
        (call) => call.method === "POST" && new URL(call.url, location.origin).pathname === "/api/v1/benchmarks/experiments",
      );
      expect(post?.body).toEqual({
        benchmarks: ["reaction-time"],
        controllers: [{ id: "scripted-browser", kind: "scripted-browser" }],
        policy: { min_trials: 1, max_trials: 1 },
      });
    });
  });

  it("cancels a running experiment from the experiments list", async () => {
    const runningExperiment = {
      ...experiment,
      id: "running-experiment-1234",
      status: "running",
      finished_at: undefined,
      winners: {},
      route_capture: undefined,
      arms: [{ ...experiment.arms[0], status: "active", stop_reason: undefined, stop_detail: undefined }],
    };
    const calls: Array<{ url: string; method: string; body?: unknown }> = [];
    vi.stubGlobal(
      "fetch",
      vi.fn((url: unknown, init: RequestInit = {}) => {
        const path = new URL(String(url), window.location.origin).pathname;
        const method = init.method ?? "GET";
        calls.push({
          url: String(url),
          method,
          body: typeof init.body === "string" ? JSON.parse(init.body) : undefined,
        });
        if (path === "/api/v1/benchmarks") return Promise.resolve(Response.json(catalog));
        if (path === "/api/v1/benchmarks/experiments/running-experiment-1234/cancel" && method === "POST") {
          return Promise.resolve(Response.json({ status: "cancelling" }, { status: 202 }));
        }
        if (path === "/api/v1/benchmarks/experiments") {
          return Promise.resolve(Response.json({ experiments: [runningExperiment] }));
        }
        if (path === "/api/v1/benchmarks/route-decisions") {
          return Promise.resolve(Response.json({ route_decisions: [] }));
        }
        if (path === "/api/v1/benchmarks/router-state") return Promise.resolve(Response.json({ router_state: [] }));
        if (path === "/api/v1/benchmarks/route-feedback") {
          return Promise.resolve(Response.json({ route_feedback: [] }));
        }
        if (path === "/api/v1/benchmarks/replays") return Promise.resolve(Response.json({ replays: [] }));
        if (path === "/api/v1/benchmarks/simulations") return Promise.resolve(Response.json({ simulations: [] }));
        return Promise.resolve(Response.json({ code: "not_found" }, { status: 404 }));
      }),
    );
    renderWithProviders(<BenchmarksPage />);
    const experimentsSection = (await screen.findByRole("heading", { name: tr(labels.experimentsTitle) })).closest("section");
    expect(experimentsSection).not.toBeNull();
    await userEvent.setup().click(
      within(experimentsSection as HTMLElement).getByRole("button", {
        name: new RegExp(tr(labels.cancelExperiment)),
      }),
    );
    await waitFor(() => {
      const post = calls.find(
        (call) =>
          call.method === "POST" &&
          new URL(call.url, location.origin).pathname ===
            "/api/v1/benchmarks/experiments/running-experiment-1234/cancel",
      );
      expect(post?.body).toEqual({});
    });
  });

  it("renders honest empty states when nothing has been measured", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn((url: unknown) => {
        const path = new URL(String(url), window.location.origin).pathname;
        if (path === "/api/v1/benchmarks") {
          return Promise.resolve(
            Response.json({
              ...catalog,
              benchmarks: [],
              recommendations: {},
              stats: { total: 0, available: 0, playground: 0, external: 0, planned: 0, requires_setup: 0 },
            }),
          );
        }
        if (path === "/api/v1/benchmarks/experiments") return Promise.resolve(Response.json({ experiments: [] }));
        if (path === "/api/v1/benchmarks/route-decisions") {
          return Promise.resolve(Response.json({ route_decisions: [] }));
        }
        if (path === "/api/v1/benchmarks/router-state") return Promise.resolve(Response.json({ router_state: [] }));
        if (path === "/api/v1/benchmarks/route-feedback") {
          return Promise.resolve(Response.json({ route_feedback: [] }));
        }
        if (path === "/api/v1/benchmarks/replays") return Promise.resolve(Response.json({ replays: [] }));
        if (path === "/api/v1/benchmarks/simulations") return Promise.resolve(Response.json({ simulations: [] }));
        return Promise.resolve(Response.json({ code: "not_found" }, { status: 404 }));
      }),
    );
    renderWithProviders(<BenchmarksPage />);
    expect(await screen.findByText(tr(labels.recommendationsEmpty))).toBeVisible();
    expect(screen.getByText(tr(labels.experimentsEmpty))).toBeVisible();
    expect(screen.getByText(tr(labels.routeDecisionsEmpty))).toBeVisible();
    expect(screen.getByText(tr(labels.replaysEmpty))).toBeVisible();
    expect(screen.getByText(tr(labels.simulationsEmpty))).toBeVisible();
  });

  it("builds a sandbox experiment and streams live trial events", async () => {
    class FakeEventSource {
      static instances: FakeEventSource[] = [];
      url: string;
      listeners = new Map<string, Set<(event: Event) => void>>();
      closed = false;
      constructor(url: string) {
        this.url = url;
        FakeEventSource.instances.push(this);
      }
      addEventListener(type: string, listener: EventListenerOrEventListenerObject) {
        const fn =
          typeof listener === "function"
            ? listener
            : (event: Event) => listener.handleEvent(event);
        const listeners = this.listeners.get(type) ?? new Set();
        listeners.add(fn);
        this.listeners.set(type, listeners);
      }
      close() {
        this.closed = true;
      }
      emit(type: string, data: unknown) {
        for (const listener of this.listeners.get(type) ?? []) {
          listener({ data: JSON.stringify(data) } as MessageEvent);
        }
      }
    }
    FakeEventSource.instances = [];
    vi.stubGlobal("EventSource", FakeEventSource);
    const calls = setupFetch();
    renderWithProviders(<BenchmarksPage />);

    const sandbox = (await screen.findByRole("heading", { name: tr(labels.sandboxTitle) })).closest("section");
    expect(sandbox).not.toBeNull();
    const scope = within(sandbox as HTMLElement);
    const maxTrialsField = "max_trials";
    await userEvent.setup().click(scope.getByRole("button", { name: "Quick smoke" }));
    await userEvent.setup().type(scope.getByLabelText(maxTrialsField), "2");
    const workers = scope.getByLabelText(tr(labels.workersLabel));
    await userEvent.setup().clear(workers);
    await userEvent.setup().type(workers, "2");
    await userEvent.setup().click(scope.getByRole("button", { name: new RegExp(tr(labels.startExperiment)) }));

    await waitFor(() => {
      const post = calls.find(
        (call) =>
          call.method === "POST" &&
          new URL(call.url, location.origin).pathname === "/api/v1/benchmarks/experiments",
      );
      expect(post?.body).toEqual({
        benchmarks: ["reaction-time", "aim-trainer"],
        controllers: [
          {
            id: "scripted-browser",
            kind: "scripted-browser",
            options: { observation: "frame", poll_ms: 25, record_trace: false },
          },
        ],
        policy: { max_trials: 2 },
        workers: 2,
      });
    });
    await waitFor(() => expect(FakeEventSource.instances).toHaveLength(1));
    const stream = FakeEventSource.instances[0]!;
    expect(stream.url).toContain("/api/v1/benchmarks/experiments/new-experiment-id/events");
    act(() => {
      stream.emit("trial_finished", {
        sequence: 1,
        type: "trial_finished",
        experiment_id: "new-experiment-id",
        benchmark_id: "reaction-time",
        controller_id: "scripted-browser",
        trial: 1,
        result: {
          benchmark_id: "reaction-time",
          controller_id: "scripted-browser",
          trial: 1,
          outcome: "passed",
          metric: 88,
          success: true,
          wall_ms: 300,
          actions: 1,
        },
      });
    });
    expect(await scope.findByText(/Trial finished.*88 ms/)).toBeVisible();
  });

  it("composes a graph-browser topology with schema-generated nested node fields", async () => {
    const calls = setupFetch();
    renderWithProviders(<BenchmarksPage />);
    const sandbox = (await screen.findByRole("heading", { name: tr(labels.sandboxTitle) })).closest("section");
    expect(sandbox).not.toBeNull();
    const scope = within(sandbox as HTMLElement);
    const user = userEvent.setup();

    await user.selectOptions(scope.getByLabelText(tr(labels.controller)), "graph-browser");
    await user.click(scope.getByRole("button", { name: new RegExp(tr(labels.graphAddNode)) }));
    let nodes = scope.getAllByTestId("benchmarks-graph-node");
    expect(nodes).toHaveLength(1);
    await user.clear(within(nodes[0]!).getByLabelText(tr(labels.graphNodeId, { index: 1 })));
    await user.type(within(nodes[0]!).getByLabelText(tr(labels.graphNodeId, { index: 1 })), "mem");
    await user.selectOptions(
      within(nodes[0]!).getByLabelText(tr(labels.graphNodeType, { index: 1 })),
      "memory.recent",
    );
    nodes = scope.getAllByTestId("benchmarks-graph-node");
    const maxField = "max";
    const maxInput = within(nodes[0]!).getByLabelText(maxField);
    await user.clear(maxInput);
    await user.type(maxInput, "6");

    await user.click(scope.getByRole("button", { name: new RegExp(tr(labels.graphAddNode)) }));
    nodes = scope.getAllByTestId("benchmarks-graph-node");
    expect(nodes).toHaveLength(2);
    await user.selectOptions(
      within(nodes[1]!).getByLabelText(tr(labels.graphNodeType, { index: 2 })),
      "executor.browser",
    );
    await user.type(
      within(nodes[1]!).getByLabelText(tr(labels.graphNodeInputs, { index: 2 })),
      "mem",
    );
    await user.selectOptions(scope.getByLabelText(tr(labels.graphOutputLabel)), "node-2");
    await user.click(scope.getByRole("button", { name: new RegExp(tr(labels.startExperiment)) }));

    await waitFor(() => {
      const post = calls.find(
        (call) =>
          call.method === "POST" &&
          new URL(call.url, location.origin).pathname === "/api/v1/benchmarks/experiments",
      );
      expect(post?.body).toMatchObject({
        controllers: [
          {
            id: "scripted-browser",
            kind: "graph-browser",
            options: {
              poll_ms: 5,
              graph: {
                output: "node-2",
                nodes: [
                  { id: "mem", type: "memory.recent", config: { max: 6 } },
                  { id: "node-2", type: "executor.browser", inputs: ["mem"] },
                ],
              },
            },
          },
        ],
      });
    });
  });

  it("edits nested object and array graph fields without raw JSON", async () => {
    const calls = setupFetch();
    renderWithProviders(<BenchmarksPage />);
    const sandbox = (await screen.findByRole("heading", { name: tr(labels.sandboxTitle) })).closest("section");
    expect(sandbox).not.toBeNull();
    const scope = within(sandbox as HTMLElement);
    const user = userEvent.setup();

    await user.selectOptions(scope.getByLabelText(tr(labels.controller)), "graph-browser");
    await user.click(scope.getByRole("button", { name: new RegExp(tr(labels.graphAddNode)) }));
    const node = scope.getByTestId("benchmarks-graph-node");
    await user.selectOptions(
      within(node).getByLabelText(tr(labels.graphNodeType, { index: 1 })),
      "detector.color",
    );
    const minGreenField = "min_green";
    const minGreen = within(node).getByLabelText(minGreenField);
    await user.clear(minGreen);
    await user.type(minGreen, "120");

    const regions = within(node).getByRole("group", { name: "regions" });
    await user.click(within(regions).getByRole("button", { name: new RegExp(tr(labels.schemaAddItem)) }));
    const region = within(regions).getByRole("group", { name: tr(labels.schemaItemLabel, { index: 1 }) });
    const minMatchesField = "min_matches";
    const minMatches = within(region).getByLabelText(minMatchesField);
    await user.type(minMatches, "2");
    const center = within(region).getByRole("group", { name: "center" });
    await user.click(within(center).getByRole("button", { name: new RegExp(tr(labels.schemaAddItem)) }));
    const firstCoordinate = within(center).getByLabelText(
      tr(labels.schemaItemValue, { index: 1 }),
    );
    await user.clear(firstCoordinate);
    await user.type(firstCoordinate, "400");
    await user.click(within(center).getByRole("button", { name: new RegExp(tr(labels.schemaAddItem)) }));
    const secondCoordinate = within(center).getByLabelText(
      tr(labels.schemaItemValue, { index: 2 }),
    );
    await user.clear(secondCoordinate);
    await user.type(secondCoordinate, "300");
    await user.selectOptions(scope.getByLabelText(tr(labels.graphOutputLabel)), "node-1");
    await user.click(scope.getByRole("button", { name: new RegExp(tr(labels.startExperiment)) }));

    await waitFor(() => {
      const post = calls.find(
        (call) =>
          call.method === "POST" &&
          new URL(call.url, location.origin).pathname === "/api/v1/benchmarks/experiments",
      );
      expect(post?.body).toMatchObject({
        controllers: [
          {
            kind: "graph-browser",
            options: {
              graph: {
                output: "node-1",
                nodes: [
                  {
                    id: "node-1",
                    type: "detector.color",
                    config: {
                      predicate: { min_green: 120 },
                      regions: [{ center: [400, 300], min_matches: 2 }],
                    },
                  },
                ],
              },
            },
          },
        ],
      });
    });
  });

  it("edits live graph map fields through the declared live-graph format", async () => {
    const calls = setupFetch();
    renderWithProviders(<BenchmarksPage />);
    const sandbox = (await screen.findByRole("heading", { name: tr(labels.sandboxTitle) })).closest("section");
    expect(sandbox).not.toBeNull();
    const scope = within(sandbox as HTMLElement);
    const user = userEvent.setup();

    await user.selectOptions(scope.getByLabelText(tr(labels.controller)), "agent-session");
    await user.click(scope.getByRole("button", { name: new RegExp(tr(labels.graphAddNode)) }));
    const node = scope.getByTestId("benchmarks-graph-node");
    await user.selectOptions(
      within(node).getByLabelText(tr(labels.graphNodeType, { index: 1 })),
      "bridge.plan",
    );
    const keyMap = within(node).getByRole("group", { name: "key_map" });
    await user.click(within(keyMap).getByRole("button", { name: new RegExp(tr(labels.schemaAddEntry)) }));
    const keyInput = within(keyMap).getByLabelText(tr(labels.schemaMapKey, { index: 1 }));
    await user.clear(keyInput);
    await user.type(keyInput, "up");
    const valueInput = within(keyMap).getByLabelText(tr(labels.schemaMapValue, { index: 1 }));
    await user.type(valueInput, "KEYCODE_DPAD_UP");
    await user.selectOptions(scope.getByLabelText(tr(labels.graphOutputLabel)), "node-1");
    await user.click(scope.getByRole("button", { name: new RegExp(tr(labels.startExperiment)) }));

    await waitFor(() => {
      const post = calls.find(
        (call) =>
          call.method === "POST" &&
          new URL(call.url, location.origin).pathname === "/api/v1/benchmarks/experiments",
      );
      expect(post?.body).toMatchObject({
        controllers: [
          {
            kind: "agent-session",
            options: {
              graph: {
                output: "node-1",
                nodes: [
                  {
                    id: "node-1",
                    type: "bridge.plan",
                    config: { key_map: { up: "KEYCODE_DPAD_UP" } },
                  },
                ],
              },
            },
          },
        ],
      });
    });
  });

  it("runs a declared optimization space from the sandbox", async () => {
    const calls = setupFetch();
    renderWithProviders(<BenchmarksPage />);

    const sandbox = (await screen.findByRole("heading", { name: tr(labels.sandboxTitle) })).closest("section");
    expect(sandbox).not.toBeNull();
    const scope = within(sandbox as HTMLElement);
    expect(scope.getByText(tr(labels.optimizationSearchTitle))).toBeVisible();
    expect(
      scope.getByText(
        tr(labels.optimizationSpaceSummary, {
          base: "scripted-browser",
          dimensions: 1,
          variants: 0,
          sampler: "grid",
          candidates: 4,
        }),
      ),
    ).toBeVisible();
    expect(
      scope.getByText(tr(labels.optimizationSpaceBenchmarks, { benchmarks: reactionName })),
    ).toBeVisible();
    const maxTrialsField = "max_trials";
    await userEvent.setup().type(scope.getByLabelText(maxTrialsField), "2");
    await userEvent.setup().click(scope.getByRole("button", { name: new RegExp(tr(labels.startOptimization)) }));

    await waitFor(() => {
      const post = calls.find(
        (call) =>
          call.method === "POST" &&
          new URL(call.url, location.origin).pathname === "/api/v1/benchmarks/optimize",
      );
      expect(post?.body).toEqual({
        benchmarks: ["reaction-time"],
        space: catalog.optimization_spaces[0]!.space,
        policy: { max_trials: 2 },
      });
    });
  });

  it("generates controller option controls from the catalog schema", async () => {
    const calls = setupFetch();
    renderWithProviders(<BenchmarksPage />);

    const sandbox = (await screen.findByRole("heading", { name: tr(labels.sandboxTitle) })).closest("section");
    expect(sandbox).not.toBeNull();
    const scope = within(sandbox as HTMLElement);
    const user = userEvent.setup();
    const observationField = "observation";
    const pollField = "poll_ms";
    const traceField = "record_trace";
    await user.selectOptions(scope.getByLabelText(observationField), "oracle");
    const poll = scope.getByLabelText(pollField);
    await user.clear(poll);
    await user.type(poll, "10");
    await user.click(scope.getByLabelText(traceField));
    await user.click(scope.getByRole("button", { name: new RegExp(tr(labels.startExperiment)) }));

    await waitFor(() => {
      const post = calls.find(
        (call) =>
          call.method === "POST" &&
          new URL(call.url, location.origin).pathname === "/api/v1/benchmarks/experiments",
      );
      expect(post?.body).toMatchObject({
        controllers: [
          {
            id: "scripted-browser",
            kind: "scripted-browser",
            options: { observation: "oracle", poll_ms: 10, record_trace: true },
          },
        ],
      });
    });
    cleanupTestProviders();
  });

  it("selects compatible controller arms for an architecture suite", async () => {
    const calls = setupFetch();
    renderWithProviders(<BenchmarksPage />);

    const sandbox = (await screen.findByRole("heading", { name: tr(labels.sandboxTitle) })).closest("section");
    expect(sandbox).not.toBeNull();
    const scope = within(sandbox as HTMLElement);
    await userEvent.setup().click(scope.getByRole("button", { name: "Architecture resilience" }));
    await userEvent.setup().click(scope.getByRole("button", { name: new RegExp(tr(labels.startExperiment)) }));

    await waitFor(() => {
      const post = calls.find(
        (call) =>
          call.method === "POST" &&
          new URL(call.url, location.origin).pathname === "/api/v1/benchmarks/experiments",
      );
      expect(post?.body).toMatchObject({
        benchmarks: ["dynamic-capability-loss"],
        controllers: [
          {
            id: "architecture-harness",
            kind: "architecture-harness",
            options: { staleness_policy: "check" },
          },
        ],
      });
    });
    cleanupTestProviders();
  });

  it("shows the comparison against the previous matching run when watching a completed experiment", async () => {
    const calls = setupFetch();
    renderWithProviders(<BenchmarksPage />);
    const experimentsSection = (await screen.findByRole("heading", { name: tr(labels.experimentsTitle) })).closest("section");
    expect(experimentsSection).not.toBeNull();
    await userEvent.setup().click(
      within(experimentsSection as HTMLElement).getByRole("button", {
        name: new RegExp(tr(labels.sandboxWatch)),
      }),
    );
    await waitFor(() => {
      expect(
        calls.some((call) =>
          new URL(call.url, location.origin).pathname.endsWith(`/experiments/${experiment.id}/compare`),
        ),
      ).toBe(true);
    });
    expect(await screen.findByText(tr(labels.comparisonTitle))).toBeVisible();
    expect(screen.getByText(/reaction_ms: 120 → 88 \(-32\) ms/)).toBeVisible();
    expect(screen.getByText(new RegExp(tr(labels.comparisonConfigChanged)))).toBeVisible();
  });

  it("runs the selected configuration from a persisted route decision", async () => {
    const calls = setupFetch();
    renderWithProviders(<BenchmarksPage />);
    const routingSection = (await screen.findByRole("heading", { name: tr(labels.routingTitle) })).closest("section");
    expect(routingSection).not.toBeNull();
    const runButtons = within(routingSection as HTMLElement).getAllByRole("button", {
      name: new RegExp(tr(labels.runSelectedConfig)),
    });
    await userEvent.setup().click(runButtons[0]!);
    await waitFor(() => {
      const post = calls.find(
        (call) =>
          call.method === "POST" &&
          new URL(call.url, location.origin).pathname === "/api/v1/benchmarks/experiments",
      );
      expect(post?.body).toEqual({
        route_decision_id: routeDecision.decision_id,
        policy: { min_trials: 1, max_trials: 1 },
      });
    });
  });
});
