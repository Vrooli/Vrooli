import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanupTestProviders } from "@vrooli/api-base/testing";
import { cleanup, screen, waitFor, within } from "@testing-library/react";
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
  stats: { total: 3, available: 2, playground: 2, external: 1, planned: 0, requires_setup: 1 },
  controllers: [],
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
const externalSetup = catalog.benchmarks[2]!.requires_setup as string;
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
      if (path === "/api/v1/benchmarks/experiments") {
        return Promise.resolve(Response.json({ experiments: [experiment] }));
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
    expect(screen.getByText(winnerControllerName)).toBeVisible();
    expect(screen.getByText(tr(labels.meetsTarget))).toBeVisible();
    expect(screen.getByRole("heading", { name: tr(labels.routingTitle) })).toBeVisible();
    expect(screen.getByText(tr(labels.routerStateTitle))).toBeVisible();
    expect(screen.getByText(/Sim small/)).toBeVisible();
    expect(screen.getByText(/not deployable to an agent session/)).toBeVisible();
    expect(screen.getByText(/Live graph: 3 nodes/)).toBeVisible();
    expect(screen.getByText(/route-run live verification/)).toBeVisible();
    expect(screen.getByText(tr(labels.replaysTitle))).toBeVisible();
    expect(screen.getByText(tr(labels.simulationsTitle))).toBeVisible();
    expect(screen.getByText("2048")).toBeVisible();
    expect(screen.getByText(new RegExp(tr(labels.optimization, { id: "reaction-grid" })))).toBeVisible();
    expect(screen.getByText(new RegExp(tr(labels.truncated)))).toBeVisible();
    expect(screen.getByText(/reaction-time\/browser-001/)).toBeVisible();
    expect(screen.getByText(externalSetup)).toBeVisible();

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
