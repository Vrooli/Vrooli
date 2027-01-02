import { useEffect, useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Activity, Download, ExternalLink, Gauge, Play, Plus, RefreshCw, Square, Trash2, Trophy } from "lucide-react";
import { buildApiUrl } from "@vrooli/api-base";

import { API_BASE } from "../api/client";
import {
  benchmarkKeys,
  cancelBenchmarkExperiment,
  compareBenchmarkExperiment,
  createBenchmarkExperiment,
  createBenchmarkOptimization,
  createBenchmarkRouteRun,
  getBenchmarks,
  listBenchmarkExperiments,
  listReplays,
  listRouteDecisions,
  listRouteFeedback,
  listRouterState,
  listSimulations,
  watchBenchmarkExperiment,
  type ArmComparison,
  type ArmState,
  type Benchmark,
  type BenchmarkEvent,
  type BenchmarkExperiment,
  type ControllerInfo,
  type GraphComponentInfo,
  type ControllerSpec,
  type OptimizationSpace,
  type Recommendation,
  type ReplayEvaluation,
  type RouteDecision,
  type RouteFeedback,
  type RouterState,
  type SimulationEvaluation,
} from "../api/benchmarks";
import { Failure, Loading } from "../components/Feedback";
import { AgentGraphEditor, JsonOptionInput, SchemaFieldEditor } from "../components/AgentGraphEditor";
import { schemaFieldType } from "../lib/schemaField";
import { strings } from "../consts/strings";
import { selectors } from "../consts/selectors";
import { useTranslation } from "../i18n";
import "./benchmarks.css";

function formatValue(value: number): string {
  if (!Number.isFinite(value)) return "—";
  if (Number.isInteger(value)) return String(value);
  return value.toFixed(value < 10 ? 2 : 1);
}

function formatDelta(value?: number): string {
  if (value == null || !Number.isFinite(value)) return "—";
  const sign = value > 0 ? "+" : "";
  return `${sign}${formatValue(value)}`;
}

function controllerName(arm: ArmState): string {
  return arm.controller.name || arm.controller.id || arm.controller.kind;
}

function metricUnit(benchmarks: Benchmark[], id: string): string {
  return benchmarks.find((item) => item.id === id)?.metric.unit ?? "";
}

type SandboxArm = {
  id: string;
  kind: string;
  optionsText: string;
};

function prettyJSON(value: unknown): string {
  return JSON.stringify(value, null, 2);
}

function defaultControllerOptions(info: ControllerInfo | undefined): Record<string, unknown> {
  const options: Record<string, unknown> = {};
  for (const option of info?.options ?? []) {
    const raw = option.default?.trim() ?? "";
    if (!raw) continue;
    if (option.values && option.values.length > 0 && !option.values.includes(raw)) continue;
    if (raw === "true") options[option.name] = true;
    else if (raw === "false") options[option.name] = false;
    else if (/^-?\d+(\.\d+)?$/.test(raw)) options[option.name] = Number(raw);
    else options[option.name] = raw;
  }
  return options;
}

function sandboxArmFromController(info: ControllerInfo, index = 0): SandboxArm {
  return {
    id: index === 0 ? info.kind : `${info.kind}-${index + 1}`,
    kind: info.kind,
    optionsText: prettyJSON(defaultControllerOptions(info)),
  };
}

function parseOptionsObject(text: string): Record<string, unknown> | null {
  try {
    const parsed: unknown = JSON.parse(text.trim() === "" ? "{}" : text);
    if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return null;
    return parsed as Record<string, unknown>;
  } catch {
    return null;
  }
}

function parseSandboxPolicy(
  policy: Record<string, string>,
  invalidNumber: (field: string) => Error,
): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  for (const key of [
    "min_trials",
    "max_trials",
    "round_trials",
    "patience",
    "max_failures",
    "max_total_trials",
    "max_wall_ms",
    "max_actions",
  ]) {
    const raw = policy[key]?.trim();
    if (!raw) continue;
    const value = Number(raw);
    if (!Number.isFinite(value) || value <= 0) throw invalidNumber(key);
    out[key] = Math.trunc(value);
  }
  for (const key of ["eta", "target"]) {
    const raw = policy[key]?.trim();
    if (!raw) continue;
    const value = Number(raw);
    if (!Number.isFinite(value)) throw invalidNumber(key);
    out[key] = value;
  }
  return out;
}

function parseSandboxWorkers(raw: string, invalidNumber: (field: string) => Error): number {
  const workers = Number(raw.trim() || "1");
  if (!Number.isInteger(workers) || workers < 1 || workers > 16) {
    throw invalidNumber("workers");
  }
  return workers;
}

function parseSandboxSeed(raw: string, invalidNumber: (field: string) => Error): number | undefined {
  const trimmed = raw.trim();
  if (!trimmed) return undefined;
  const seed = Number(trimmed);
  if (!Number.isFinite(seed) || !Number.isInteger(seed)) throw invalidNumber("seed");
  return seed;
}

function ControllerOptionsForm({
  info,
  options,
  graphComponents,
  liveGraphComponents,
  onChange,
}: {
  info: ControllerInfo | undefined;
  options: Record<string, unknown>;
  graphComponents?: GraphComponentInfo[];
  liveGraphComponents?: GraphComponentInfo[];
  onChange: (next: Record<string, unknown>) => void;
}) {
  const { t } = useTranslation();
  const labels = strings.pages.benchmarks;
  const declared = info?.options ?? [];
  if (declared.length === 0) return null;
  const update = (name: string, value: unknown) => {
    const next: Record<string, unknown> = {};
    for (const [key, current] of Object.entries(options)) {
      if (key !== name) next[key] = current;
    }
    if (value !== undefined) next[name] = value;
    onChange(next);
  };
  return (
    <div className="benchmarks-options-form">
      {declared.map((option) => {
        const value = options[option.name];
        const components =
          option.format === "graph"
            ? graphComponents
            : option.format === "live-graph"
              ? liveGraphComponents
              : undefined;
        if (schemaFieldType(option) === "json" && components && components.length > 0) {
          return (
            <div className="benchmarks-option" key={option.name}>
              <span className="muted">{option.name}</span>
              <AgentGraphEditor
                value={value}
                components={components}
                onChange={(next) => update(option.name, next)}
              />
              <span className="muted benchmarks-option-description">{option.description}</span>
              <details>
                <summary className="muted">{t(labels.advancedOptions)}</summary>
                <JsonOptionInput
                  field={option}
                  value={value}
                  onChange={(next) => update(option.name, next)}
                />
              </details>
            </div>
          );
        }
        return (
          <SchemaFieldEditor
            key={option.name}
            field={option}
            value={value}
            onChange={(next) => update(option.name, next)}
          />
        );
      })}
    </div>
  );
}

function parseContext(raw: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const part of raw.split(",")) {
    const trimmed = part.trim();
    if (!trimmed) continue;
    const separator = trimmed.indexOf("=");
    if (separator <= 0) continue;
    const key = trimmed.slice(0, separator).trim();
    const value = trimmed.slice(separator + 1).trim();
    if (key && value) out[key] = value;
  }
  return out;
}

export default function BenchmarksPage() {
  const { t, i18n } = useTranslation();
  const labels = strings.pages.benchmarks;
  const queryClient = useQueryClient();
  const [selectedGameID, setSelectedGameID] = useState("");
  const [startingBenchmark, setStartingBenchmark] = useState<string | null>(null);
  const [startingDecision, setStartingDecision] = useState<string | null>(null);
  const [cancellingExperiment, setCancellingExperiment] = useState<string | null>(null);
  const [sandboxBenchmarks, setSandboxBenchmarks] = useState<string[]>([]);
  const [sandboxArms, setSandboxArms] = useState<SandboxArm[]>([]);
  const [sandboxPolicy, setSandboxPolicy] = useState<Record<string, string>>({});
  const [sandboxWorkers, setSandboxWorkers] = useState("1");
  const [sandboxSeed, setSandboxSeed] = useState("");
  const [sandboxContext, setSandboxContext] = useState("");
  const [sandboxSpaceID, setSandboxSpaceID] = useState("");
  const [sandboxSpaceDraft, setSandboxSpaceDraft] = useState<string | null>(null);
  const [watchingExperimentID, setWatchingExperimentID] = useState<string | null>(null);
  const [liveEvents, setLiveEvents] = useState<BenchmarkEvent[]>([]);

  const catalog = useQuery({
    queryKey: benchmarkKeys.catalog,
    queryFn: ({ signal }) => getBenchmarks(signal),
  });
  const experiments = useQuery({
    queryKey: benchmarkKeys.experiments,
    queryFn: ({ signal }) => listBenchmarkExperiments(12, signal),
    refetchInterval: (query) =>
      query.state.data?.experiments.some((item) => item.status === "running") ? 1000 : false,
  });
  const routeDecisions = useQuery({
    queryKey: benchmarkKeys.routeDecisions,
    queryFn: ({ signal }) => listRouteDecisions(6, signal),
  });
  const routerState = useQuery({
    queryKey: benchmarkKeys.routerState,
    queryFn: ({ signal }) => listRouterState(5, signal),
  });
  const routeFeedback = useQuery({
    queryKey: benchmarkKeys.routeFeedback,
    queryFn: ({ signal }) => listRouteFeedback(6, signal),
  });
  const replays = useQuery({
    queryKey: benchmarkKeys.replays,
    queryFn: ({ signal }) => listReplays(6, signal),
  });
  const simulations = useQuery({
    queryKey: benchmarkKeys.simulations,
    queryFn: ({ signal }) => listSimulations(6, signal),
  });
  const optimizationSpaces = useMemo(
    () => catalog.data?.optimization_spaces ?? [],
    [catalog.data],
  );
  const selectedOptimizationSpace = useMemo<OptimizationSpace | undefined>(
    () =>
      optimizationSpaces.find((space) => space.id === sandboxSpaceID) ?? optimizationSpaces[0],
    [optimizationSpaces, sandboxSpaceID],
  );
  const runTrial = useMutation({
    mutationFn: async (benchmarkID: string) => {
      setStartingBenchmark(benchmarkID);
      try {
        return await createBenchmarkExperiment({
          benchmarks: [benchmarkID],
          controllers: [{ id: "scripted-browser", kind: "scripted-browser" }],
          policy: { min_trials: 1, max_trials: 1 },
        });
      } finally {
        setStartingBenchmark(null);
      }
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: benchmarkKeys.experiments });
    },
  });
  const runRoute = useMutation({
    mutationFn: async (decisionID: string) => {
      setStartingDecision(decisionID);
      try {
        return await createBenchmarkRouteRun(decisionID, {
          policy: { min_trials: 1, max_trials: 1 },
        });
      } finally {
        setStartingDecision(null);
      }
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: benchmarkKeys.experiments });
      void queryClient.invalidateQueries({ queryKey: benchmarkKeys.routeDecisions });
      void queryClient.invalidateQueries({ queryKey: benchmarkKeys.routerState });
      void queryClient.invalidateQueries({ queryKey: benchmarkKeys.routeFeedback });
    },
  });

  const cancelExperiment = useMutation({
    mutationFn: async (experimentID: string) => {
      setCancellingExperiment(experimentID);
      try {
        return await cancelBenchmarkExperiment(experimentID);
      } finally {
        setCancellingExperiment(null);
      }
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: benchmarkKeys.experiments });
    },
  });

  const startSandbox = useMutation({
    mutationFn: async () => {
      const catalogData = catalog.data;
      if (!catalogData) throw new Error(t(labels.errorCatalog));
      const availableIDs = new Set(
        catalogData.benchmarks.filter((item) => item.status === "available").map((item) => item.id),
      );
      const benchmarks = sandboxBenchmarks.filter((id) => availableIDs.has(id));
      if (benchmarks.length === 0) throw new Error(t(labels.sandboxSelectBenchmark));
      const controllers: ControllerSpec[] = sandboxArms.map((arm) => {
        if (!arm.kind) throw new Error(t(labels.sandboxAddController));
        let options: Record<string, unknown> = {};
        if (arm.optionsText.trim()) {
          try {
            const parsed: unknown = JSON.parse(arm.optionsText);
            if (typeof parsed !== "object" || parsed === null || Array.isArray(parsed)) {
              throw new Error("options must be an object");
            }
            options = parsed as Record<string, unknown>;
          } catch {
            throw new Error(t(labels.sandboxInvalidOptions, { controller: arm.id.trim() || arm.kind }));
          }
        }
        return {
          id: arm.id.trim() || arm.kind,
          kind: arm.kind,
          ...(Object.keys(options).length > 0 ? { options } : {}),
        };
      });
      if (controllers.length === 0) throw new Error(t(labels.sandboxAddController));
      const invalidNumber = (field: string) => new Error(t(labels.sandboxInvalidNumber, { field }));
      const policy = parseSandboxPolicy(sandboxPolicy, invalidNumber);
      const workers = parseSandboxWorkers(sandboxWorkers, invalidNumber);
      const seed = parseSandboxSeed(sandboxSeed, invalidNumber);
      const context = parseContext(sandboxContext);
      return createBenchmarkExperiment({
        benchmarks,
        controllers,
        ...(Object.keys(policy).length > 0 ? { policy } : {}),
        ...(workers > 1 ? { workers } : {}),
        ...(seed !== undefined ? { seed } : {}),
        ...(Object.keys(context).length > 0 ? { context } : {}),
      });
    },
    onSuccess: (created) => {
      setLiveEvents([]);
      setWatchingExperimentID(created.id);
      void queryClient.invalidateQueries({ queryKey: benchmarkKeys.experiments });
    },
  });

  const startOptimization = useMutation({
    mutationFn: async () => {
      if (!catalog.data) throw new Error(t(labels.errorCatalog));
      if (!selectedOptimizationSpace) throw new Error(t(labels.optimizationSpaceEmpty));
      const availableIDs = new Set(
        catalog.data.benchmarks
          .filter((item) => item.status === "available")
          .map((item) => item.id),
      );
      const benchmarks = selectedOptimizationSpace.benchmarks.filter((id) => availableIDs.has(id));
      if (benchmarks.length === 0) throw new Error(t(labels.sandboxSelectBenchmark));
      let space = selectedOptimizationSpace.space;
      if (sandboxSpaceDraft !== null) {
        try {
          const parsed: unknown = JSON.parse(sandboxSpaceDraft);
          if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
            throw new Error("space must be an object");
          }
          space = parsed as typeof space;
        } catch {
          throw new Error(t(labels.optimizationSpaceInvalid));
        }
      }
      const invalidNumber = (field: string) => new Error(t(labels.sandboxInvalidNumber, { field }));
      const policy = parseSandboxPolicy(sandboxPolicy, invalidNumber);
      const workers = parseSandboxWorkers(sandboxWorkers, invalidNumber);
      const seed = parseSandboxSeed(sandboxSeed, invalidNumber);
      const context = parseContext(sandboxContext);
      return createBenchmarkOptimization({
        benchmarks,
        space,
        ...(Object.keys(policy).length > 0 ? { policy } : {}),
        ...(workers > 1 ? { workers } : {}),
        ...(seed !== undefined ? { seed } : {}),
        ...(Object.keys(context).length > 0 ? { context } : {}),
      });
    },
    onSuccess: (created) => {
      setLiveEvents([]);
      setWatchingExperimentID(created.id);
      void queryClient.invalidateQueries({ queryKey: benchmarkKeys.experiments });
    },
  });

  const catalogData = catalog.data;
  const data = catalogData;
  const playgroundFixtures = useMemo(
    () => (data?.benchmarks ?? []).filter((item) => item.family === "playground" && item.fixture),
    [data],
  );
  const availableBenchmarks = useMemo(
    () => (data?.benchmarks ?? []).filter((item) => item.status === "available"),
    [data?.benchmarks],
  );
  const suites = data?.suites ?? [];

  useEffect(() => {
    if (!data) return;
    setSandboxBenchmarks((current) => {
      if (current.length > 0) return current;
      const first =
        playgroundFixtures[0]?.id ?? data.benchmarks.find((item) => item.status === "available")?.id;
      return first ? [first] : [];
    });
    setSandboxArms((current) => {
      if (current.length > 0 || data.controllers.length === 0) return current;
      const preferred =
        data.controllers.find((item) => item.kind === "scripted-browser") ??
        data.controllers.find((item) => item.status === "available") ??
        data.controllers[0];
      return preferred ? [sandboxArmFromController(preferred)] : [];
    });
  }, [data, playgroundFixtures]);

  useEffect(() => {
    if (!watchingExperimentID) return;
    setLiveEvents([]);
    const stop = watchBenchmarkExperiment(watchingExperimentID, (event) => {
      setLiveEvents((current) => [...current.slice(-49), event]);
      if (event.type === "experiment_finished") {
        void queryClient.invalidateQueries({ queryKey: benchmarkKeys.experiments });
      }
    });
    return stop;
  }, [watchingExperimentID, queryClient]);
  const selectedGame =
    playgroundFixtures.find((item) => item.id === selectedGameID) ?? playgroundFixtures[0];
  const playgroundBase = data
    ? buildApiUrl(data.playground_url, { baseUrl: API_BASE }).replace(/\/$/, "")
    : "";
  const playgroundSrc =
    playgroundBase && selectedGame
      ? `${playgroundBase}/${encodeURIComponent(selectedGame.id)}`
      : "";
  const recommendations = useMemo(
    () => Object.values(data?.recommendations ?? {}),
    [data?.recommendations],
  );
  const benchmarkNames = useMemo(
    () => new Map((data?.benchmarks ?? []).map((item) => [item.id, item.name])),
    [data?.benchmarks],
  );
  const stamp = useMemo(
    () => new Intl.DateTimeFormat(i18n.language, { dateStyle: "short", timeStyle: "medium" }),
    [i18n.language],
  );
  const watchedExperiment = experiments.data?.experiments.find(
    (item) => item.id === watchingExperimentID,
  );
  const comparison = useQuery({
    queryKey: benchmarkKeys.experimentComparison(watchingExperimentID ?? ""),
    queryFn: ({ signal }) =>
      compareBenchmarkExperiment(watchingExperimentID as string, undefined, 5, signal),
    enabled: Boolean(
      watchingExperimentID &&
        watchedExperiment &&
        watchedExperiment.status !== "running",
    ),
    retry: false,
  });
  const describeEvent = (event: BenchmarkEvent): string => {
    const benchmarkName = event.benchmark_id
      ? (benchmarkNames.get(event.benchmark_id) ?? event.benchmark_id)
      : "";
    const controller = event.controller_id ?? "";
    switch (event.type) {
      case "experiment_started":
        return [t(labels.sandboxEventStarted), event.message].filter(Boolean).join(" · ");
      case "trial_started":
        return [
          t(labels.sandboxEventTrialStarted),
          event.trial != null ? `#${event.trial}` : "",
          benchmarkName,
          controller,
        ]
          .filter(Boolean)
          .join(" · ");
      case "trial_finished": {
        const result = event.result;
        const unit = event.benchmark_id
          ? metricUnit(data?.benchmarks ?? [], event.benchmark_id)
          : "";
        const metric = result?.metric != null ? `${formatValue(result.metric)} ${unit}`.trim() : "";
        return [
          t(labels.sandboxEventTrialFinished),
          event.trial != null ? `#${event.trial}` : "",
          benchmarkName,
          controller,
          result?.outcome,
          metric,
          result?.wall_ms != null ? `${result.wall_ms} ms` : "",
        ]
          .filter(Boolean)
          .join(" · ");
      }
      case "arm_stopped":
        return [
          t(labels.sandboxEventArmStopped),
          benchmarkName,
          controller,
          event.stop_reason,
          event.detail,
        ]
          .filter(Boolean)
          .join(" · ");
      case "experiment_finished":
        return [t(labels.sandboxEventFinished), event.message].filter(Boolean).join(" · ");
      case "experiment_state":
        return [t(labels.sandboxEventState), event.message].filter(Boolean).join(" · ");
      default:
        return [event.type, benchmarkName, controller, event.message].filter(Boolean).join(" · ");
    }
  };

  if (catalog.isPending) return <Loading />;

  return (
    <div className="stack benchmarks" data-testid={selectors.pages.benchmarks}>
      <div className="row wrap benchmarks-title">
        <div className="grow">
          <h1>
            <Gauge size={26} aria-hidden /> {t(labels.title)}
          </h1>
          <p className="muted">{t(labels.subtitle)}</p>
        </div>
        <button
          type="button"
          className="ghost"
          onClick={() => {
            void catalog.refetch();
            void experiments.refetch();
            void routeDecisions.refetch();
            void routerState.refetch();
            void routeFeedback.refetch();
            void replays.refetch();
            void simulations.refetch();
          }}
        >
          <RefreshCw size={16} aria-hidden /> {t(labels.refresh)}
        </button>
      </div>

      <Failure
        error={catalog.error}
        heading={t(labels.errorCatalog)}
        retry={() => void catalog.refetch()}
      />
      <Failure
        error={experiments.error}
        heading={t(labels.errorExperiments)}
        retry={() => void experiments.refetch()}
      />
      <Failure error={runTrial.error} />
      <Failure error={runRoute.error} />
      <Failure error={cancelExperiment.error} />

      {data && (
        <>
          <p className="muted benchmarks-stats">
            {t(labels.available)}: {data.stats.available}/{data.stats.total} ·{" "}
            {t(labels.local)}: {data.stats.playground} · {t(labels.device)}: {data.stats.device ?? 0} · {t(labels.external)}: {data.stats.external}
          </p>

          <section className="panel benchmarks-playground" aria-labelledby="benchmarks-playground-title">
            <div className="row wrap">
              <div className="grow">
                <h2 id="benchmarks-playground-title">{t(labels.playgroundTitle)}</h2>
                <p className="muted">{t(labels.playgroundHint)}</p>
              </div>
              {selectedGame && playgroundBase && (
                <a
                  className="button ghost"
                  href={`${playgroundBase}/${encodeURIComponent(selectedGame.id)}`}
                  target="_blank"
                  rel="noreferrer"
                >
                  <ExternalLink size={16} aria-hidden /> {t(labels.openPlayground)}
                </a>
              )}
            </div>
            {playgroundFixtures.length > 0 ? (
              <>
                <div className="benchmarks-games" role="group" aria-label={t(labels.selectGame)}>
                  {playgroundFixtures.map((item) => (
                    <button
                      type="button"
                      key={item.id}
                      className={selectedGame?.id === item.id ? "primary" : "ghost"}
                      aria-pressed={selectedGame?.id === item.id}
                      onClick={() => setSelectedGameID(item.id)}
                    >
                      {item.name}
                    </button>
                  ))}
                </div>
                {selectedGame && playgroundSrc && (
                  <iframe
                    key={selectedGame.id}
                    className="benchmarks-stage"
                    title={selectedGame.name}
                    src={playgroundSrc}
                    loading="lazy"
                  />
                )}
              </>
            ) : (
              <p className="muted">{t(labels.playgroundEmpty)}</p>
            )}
          </section>

          <section className="panel benchmarks-sandbox" aria-labelledby="benchmarks-sandbox-title">
            <div className="row wrap">
              <div className="grow">
                <h2 id="benchmarks-sandbox-title">{t(labels.sandboxTitle)}</h2>
                <p className="muted">{t(labels.sandboxHint)}</p>
              </div>
              {watchingExperimentID && (
                <button
                  type="button"
                  className="ghost"
                  onClick={() => {
                    setWatchingExperimentID(null);
                    setLiveEvents([]);
                  }}
                >
                  {t(labels.sandboxClearWatch)}
                </button>
              )}
            </div>
            {suites.length > 0 && (
              <div className="benchmarks-suite-bar">
                <span className="muted">{t(labels.suitesLabel)}</span>
                <div className="benchmarks-games" role="group" aria-label={t(labels.suitesLabel)}>
                  {suites.map((suite) => (
                    <button
                      key={suite.id}
                      type="button"
                      className="ghost"
                      title={suite.description}
                      onClick={() => {
                        const selected = suite.benchmarks.filter((id) =>
                          availableBenchmarks.some((item) => item.id === id),
                        );
                        setSandboxBenchmarks(selected);
                        const declaredKinds = Array.from(
                          new Set(
                            selected
                              .map((id) => data.benchmarks.find((item) => item.id === id)?.controller)
                              .filter(
                                (kind): kind is string =>
                                  Boolean(kind) &&
                                  data.controllers.some((controller) => controller.kind === kind),
                              ),
                          ),
                        );
                        if (declaredKinds.length === 0) return;
                        setSandboxArms((current) => {
                          const compatible = current.filter((arm) =>
                            declaredKinds.includes(arm.kind),
                          );
                          const additions = declaredKinds
                            .filter((kind) => !compatible.some((arm) => arm.kind === kind))
                            .flatMap((kind, offset) => {
                              const info = data.controllers.find(
                                (controller) => controller.kind === kind,
                              );
                              return info
                                ? [sandboxArmFromController(info, compatible.length + offset)]
                                : [];
                            });
                          return [...compatible, ...additions];
                        });
                      }}
                    >
                      {suite.name}
                    </button>
                  ))}
                </div>
              </div>
            )}
            <div className="benchmarks-sandbox-grid">
              <div className="stack tight">
                <h3>{t(labels.benchmarksLabel)}</h3>
                <div className="benchmarks-games" role="group" aria-label={t(labels.benchmarksLabel)}>
                  {availableBenchmarks.map((item) => (
                    <label key={item.id} className="benchmarks-check">
                      <input
                        type="checkbox"
                        checked={sandboxBenchmarks.includes(item.id)}
                        onChange={(event) => {
                          setSandboxBenchmarks((current) =>
                            event.target.checked
                              ? current.includes(item.id)
                                ? current
                                : [...current, item.id]
                              : current.filter((id) => id !== item.id),
                          );
                        }}
                      />
                      <span>{item.name}</span>
                    </label>
                  ))}
                </div>
                <h3>{t(labels.controllersLabel)}</h3>
                {sandboxArms.map((arm, index) => (
                  <div className="benchmarks-arm-editor" key={index}>
                    <div className="row wrap">
                      <label className="grow">
                        <span className="muted">{t(labels.controllerId)}</span>
                        <input
                          value={arm.id}
                          onChange={(event) =>
                            setSandboxArms((current) =>
                              current.map((item, at) =>
                                at === index ? { ...item, id: event.target.value } : item,
                              ),
                            )
                          }
                        />
                      </label>
                      <label className="grow">
                        <span className="muted">{t(labels.controller)}</span>
                        <select
                          value={arm.kind}
                          onChange={(event) => {
                            const info = data.controllers.find(
                              (item) => item.kind === event.target.value,
                            );
                            setSandboxArms((current) =>
                              current.map((item, at) =>
                                at === index
                                  ? {
                                      ...item,
                                      kind: event.target.value,
                                      optionsText: info
                                        ? prettyJSON(defaultControllerOptions(info))
                                        : item.optionsText,
                                    }
                                  : item,
                              ),
                            );
                          }}
                        >
                          {data.controllers.map((controller) => (
                            <option key={controller.kind} value={controller.kind}>
                              {controller.kind}
                            </option>
                          ))}
                        </select>
                      </label>
                      <button
                        type="button"
                        className="ghost icon"
                        aria-label={t(labels.removeArm)}
                        disabled={sandboxArms.length <= 1}
                        onClick={() =>
                          setSandboxArms((current) => current.filter((_, at) => at !== index))
                        }
                      >
                        <Trash2 size={15} aria-hidden />
                      </button>
                    </div>
                    <ControllerOptionsForm
                      info={data.controllers.find((item) => item.kind === arm.kind)}
                      options={parseOptionsObject(arm.optionsText) ?? {}}
                      graphComponents={data.graph_components}
                      liveGraphComponents={data.live_graph_components}
                      onChange={(next) =>
                        setSandboxArms((current) =>
                          current.map((item, at) =>
                            at === index
                              ? { ...item, optionsText: prettyJSON(next) }
                              : item,
                          ),
                        )
                      }
                    />
                    <details>
                      <summary className="muted">{t(labels.advancedOptions)}</summary>
                      <label>
                        <span className="muted">{t(labels.controllerOptions)}</span>
                        <textarea
                          rows={4}
                          className="benchmarks-code"
                          value={arm.optionsText}
                          onChange={(event) =>
                            setSandboxArms((current) =>
                              current.map((item, at) =>
                                at === index ? { ...item, optionsText: event.target.value } : item,
                              ),
                            )
                          }
                        />
                      </label>
                    </details>
                  </div>
                ))}
                <div className="row wrap">
                  <button
                    type="button"
                    className="ghost"
                    disabled={data.controllers.length === 0}
                    onClick={() => {
                      const preferred =
                        data.controllers.find((item) => item.kind === "scripted-browser") ??
                        data.controllers.find((item) => item.status === "available") ??
                        data.controllers[0];
                      if (!preferred) return;
                      setSandboxArms((current) => [
                        ...current,
                        sandboxArmFromController(preferred, current.length),
                      ]);
                    }}
                  >
                    <Plus size={15} aria-hidden /> {t(labels.addArm)}
                  </button>
                </div>
              </div>
              <div className="stack tight">
                <h3>{t(labels.policyTitle)}</h3>
                <p className="muted">{t(labels.policyHint)}</p>
                <div className="benchmarks-policy-grid">
                  {[
                    "min_trials",
                    "max_trials",
                    "round_trials",
                    "patience",
                    "max_failures",
                    "max_total_trials",
                    "max_wall_ms",
                    "max_actions",
                    "eta",
                    "target",
                  ].map((field) => (
                    <label key={field}>
                      <span className="benchmarks-code">{field}</span>
                      <input
                        inputMode="decimal"
                        value={sandboxPolicy[field] ?? ""}
                        onChange={(event) =>
                          setSandboxPolicy((current) => ({
                            ...current,
                            [field]: event.target.value,
                          }))
                        }
                      />
                    </label>
                  ))}
                  <label>
                    <span className="muted">{t(labels.workersLabel)}</span>
                    <input
                      inputMode="numeric"
                      value={sandboxWorkers}
                      onChange={(event) => setSandboxWorkers(event.target.value)}
                    />
                  </label>
                  <label>
                    <span className="muted">{t(labels.seedLabel)}</span>
                    <input
                      inputMode="numeric"
                      value={sandboxSeed}
                      onChange={(event) => setSandboxSeed(event.target.value)}
                    />
                  </label>
                </div>
                <label>
                  <span className="muted">{t(labels.contextLabel)}</span>
                  <input
                    placeholder={t(labels.contextPlaceholder)}
                    value={sandboxContext}
                    onChange={(event) => setSandboxContext(event.target.value)}
                  />
                </label>
                <Failure error={startSandbox.error} />
                <div className="row wrap">
                  <button
                    type="button"
                    className="primary"
                    disabled={startSandbox.isPending}
                    onClick={() => startSandbox.mutate()}
                  >
                    <Play size={15} aria-hidden />
                    {startSandbox.isPending
                      ? t(labels.startingExperiment)
                      : t(labels.startExperiment)}
                  </button>
                </div>
              </div>
            </div>
            {optimizationSpaces.length > 0 && selectedOptimizationSpace && (
              <section className="benchmarks-optimizer" aria-labelledby="benchmarks-optimizer-title">
                <div className="row wrap">
                  <div className="grow">
                    <h3 id="benchmarks-optimizer-title">{t(labels.optimizationSearchTitle)}</h3>
                    <p className="muted">{t(labels.optimizationSearchHint)}</p>
                  </div>
                </div>
                <div className="benchmarks-optimizer-grid">
                  <label>
                    <span className="muted">{t(labels.optimizationSpaceLabel)}</span>
                    <select
                      value={selectedOptimizationSpace.id}
                      onChange={(event) => {
                        setSandboxSpaceID(event.target.value);
                        setSandboxSpaceDraft(null);
                      }}
                    >
                      {optimizationSpaces.map((space) => (
                        <option key={space.id} value={space.id}>
                          {space.name}
                        </option>
                      ))}
                    </select>
                  </label>
                  <div className="benchmarks-optimizer-summary">
                    <span>{selectedOptimizationSpace.description}</span>
                    <small className="muted">
                      {t(labels.optimizationSpaceSummary, {
                        base: selectedOptimizationSpace.space.base.kind,
                        dimensions: selectedOptimizationSpace.space.dimensions?.length ?? 0,
                        variants: selectedOptimizationSpace.space.variants?.length ?? 0,
                        sampler: selectedOptimizationSpace.space.sampler ?? "grid",
                        candidates: selectedOptimizationSpace.space.max_candidates ?? "—",
                      })}
                    </small>
                    <small className="muted">
                      {t(labels.optimizationSpaceBenchmarks, {
                        benchmarks: selectedOptimizationSpace.benchmarks
                          .map((id) => benchmarkNames.get(id) ?? id)
                          .join(" · "),
                      })}
                    </small>
                    <details>
                      <summary className="muted">{t(labels.advancedOptions)}</summary>
                      <textarea
                        aria-label={t(labels.optimizationSpaceJson)}
                        rows={7}
                        className="benchmarks-code"
                        value={sandboxSpaceDraft ?? prettyJSON(selectedOptimizationSpace.space)}
                        onChange={(event) => setSandboxSpaceDraft(event.target.value)}
                      />
                    </details>
                  </div>
                  <div>
                    <Failure error={startOptimization.error} />
                    <button
                      type="button"
                      className="primary"
                      disabled={startOptimization.isPending}
                      onClick={() => startOptimization.mutate()}
                    >
                      <Play size={15} aria-hidden />
                      {startOptimization.isPending
                        ? t(labels.startingOptimization)
                        : t(labels.startOptimization)}
                    </button>
                  </div>
                </div>
              </section>
            )}

            <div className="benchmarks-live" aria-live="polite">
              <h3>
                <Activity size={16} aria-hidden /> {t(labels.sandboxWatchTitle)}
              </h3>
              {!watchingExperimentID ? (
                <p className="muted">{t(labels.sandboxWatchEmpty)}</p>
              ) : (
                <>
                  <div className="row wrap">
                    <span className="benchmarks-code">{watchingExperimentID.slice(0, 8)}</span>
                    {watchedExperiment && (
                      <span className="benchmarks-pill" data-status={watchedExperiment.status}>
                        {watchedExperiment.status}
                      </span>
                    )}
                    {watchedExperiment?.request.benchmarks && (
                      <small className="muted">
                        {watchedExperiment.request.benchmarks
                          .map((id) => benchmarkNames.get(id) ?? id)
                          .join(" · ")}
                      </small>
                    )}
                  </div>
                  {liveEvents.length === 0 ? (
                    <p className="muted">{t(labels.sandboxWaiting)}</p>
                  ) : (
                    <ol className="benchmarks-event-list">
                      {liveEvents.map((event) => (
                        <li
                          key={`${event.sequence}-${event.type}-${event.benchmark_id ?? ""}-${event.trial ?? ""}`}
                        >
                          <small className="muted">
                            {event.at ? stamp.format(new Date(event.at)) : ""}
                          </small>{" "}
                          <span className="benchmarks-code">{describeEvent(event)}</span>
                        </li>
                      ))}
                    </ol>
                  )}
                  {comparison.data && (
                    <div className="benchmarks-comparison">
                      <div className="row wrap">
                        <strong>{t(labels.comparisonTitle)}</strong>
                        <span
                          className="benchmarks-pill"
                          data-status={comparison.data.verdict}
                        >
                          {comparison.data.verdict}
                        </span>
                        <small className="muted">
                          {t(labels.comparisonBaseline, {
                            id: comparison.data.baseline.id.slice(0, 8),
                            tolerance: formatValue(comparison.data.tolerance * 100),
                          })}
                        </small>
                      </div>
                      <ul className="benchmarks-event-list">
                        {comparison.data.arms.map((arm: ArmComparison) => (
                          <li key={arm.key}>
                            <span className="benchmarks-code">
                              {arm.benchmark_id} / {arm.controller_id}
                            </span>{" "}
                            <span
                              className="benchmarks-pill"
                              data-status={arm.classification}
                            >
                              {arm.classification}
                            </span>
                            {arm.metric && (
                              <small className="muted">
                                {" "}
                                {t(labels.comparisonMetric, {
                                  name: arm.metric.name,
                                  before:
                                    arm.metric.baseline != null
                                      ? formatValue(arm.metric.baseline)
                                      : "—",
                                  after:
                                    arm.metric.candidate != null
                                      ? formatValue(arm.metric.candidate)
                                      : "—",
                                  delta: formatDelta(arm.metric.delta),
                                  unit: arm.metric.unit ? ` ${arm.metric.unit}` : "",
                                })}
                              </small>
                            )}
                            {arm.config_changed && (
                              <small className="muted">
                                {" · "}
                                {t(labels.comparisonConfigChanged)}
                              </small>
                            )}
                          </li>
                        ))}
                      </ul>
                    </div>
                  )}
                </>
              )}
            </div>
          </section>

          <section className="panel" aria-labelledby="benchmarks-recommendations-title">
            <h2 id="benchmarks-recommendations-title">{t(labels.recommendationsTitle)}</h2>
            {recommendations.length === 0 ? (
              <p className="muted">{t(labels.recommendationsEmpty)}</p>
            ) : (
              <div className="benchmarks-cards">
                {recommendations.map((recommendation) => (
                  <RecommendationCard
                    key={recommendation.benchmark_id}
                    recommendation={recommendation}
                    benchmarkName={
                      benchmarkNames.get(recommendation.benchmark_id) ?? recommendation.benchmark_id
                    }
                  />
                ))}
              </div>
            )}
          </section>

          <section className="panel" aria-labelledby="benchmarks-catalog-title">
            <h2 id="benchmarks-catalog-title">{t(labels.catalogTitle)}</h2>
            <div className="benchmarks-cards">
              {data.benchmarks.map((item) => (
                <article className="benchmarks-card" key={item.id}>
                  <div className="row wrap">
                    <strong className="grow">{item.name}</strong>
                    <span className="benchmarks-pill" data-status={item.status}>
                      {item.status === "available"
                        ? t(labels.available)
                        : item.status === "planned"
                          ? t(labels.planned)
                          : t(labels.requiresSetup)}
                    </span>
                  </div>
                  <p className="muted">{item.description}</p>
                  <small className="muted">
                    {[
                      item.family === "playground"
                        ? t(labels.local)
                        : item.family === "device"
                          ? t(labels.device)
                          : item.family === "architecture"
                            ? t(labels.architecture)
                            : t(labels.external),
                      `L${item.level}`,
                      item.surface,
                      item.metric.name,
                      item.metric.target != null
                        ? t(labels.metricTarget, {
                            value: formatValue(item.metric.target),
                            unit: item.metric.unit,
                          })
                        : "",
                    ]
                      .filter(Boolean)
                      .join(" · ")}
                  </small>
                  {item.status === "available" && item.family === "playground" && (
                    <div className="row wrap">
                      <button
                        type="button"
                        className="primary"
                        disabled={runTrial.isPending}
                        onClick={() => runTrial.mutate(item.id)}
                      >
                        <Play size={15} aria-hidden />
                        {startingBenchmark === item.id
                          ? t(labels.runningTrial)
                          : t(labels.runTrial)}
                      </button>
                    </div>
                  )}
                  {item.status !== "available" && item.requires_setup && (
                    <small>{item.requires_setup}</small>
                  )}
                </article>
              ))}
            </div>
          </section>

          <section className="panel" aria-labelledby="benchmarks-experiments-title">
            <h2 id="benchmarks-experiments-title">{t(labels.experimentsTitle)}</h2>
            {experiments.isPending ? (
              <Loading />
            ) : (experiments.data?.experiments.length ?? 0) === 0 ? (
              <p className="muted">{t(labels.experimentsEmpty)}</p>
            ) : (
              <div className="benchmarks-experiments">
                {experiments.data?.experiments.map((experiment) => (
                  <ExperimentRow
                    key={experiment.id}
                    experiment={experiment}
                    benchmarkNames={benchmarkNames}
                    unitFor={(id) => metricUnit(data.benchmarks, id)}
                    stamp={stamp}
                    watching={watchingExperimentID === experiment.id}
                    onWatch={() => {
                      setLiveEvents([]);
                      setWatchingExperimentID(experiment.id);
                    }}
                    cancelling={cancellingExperiment === experiment.id}
                    cancelDisabled={cancelExperiment.isPending}
                    onCancel={() => cancelExperiment.mutate(experiment.id)}
                  />
                ))}
              </div>
            )}
          </section>

          <section className="panel" aria-labelledby="benchmarks-routing-title">
            <h2 id="benchmarks-routing-title">{t(labels.routingTitle)}</h2>
            <p className="muted">{t(labels.routingHint)}</p>
            <Failure error={routeDecisions.error ?? routerState.error ?? routeFeedback.error} heading={t(labels.errorRouting)} retry={() => { void routeDecisions.refetch(); void routerState.refetch(); void routeFeedback.refetch(); }} />
            <h3>{t(labels.routerStateTitle)}</h3>
            {routerState.isPending ? (
              <Loading />
            ) : (routerState.data?.router_state.length ?? 0) === 0 ? (
              <p className="muted">{t(labels.routerStateEmpty)}</p>
            ) : (
              <div className="benchmarks-cards">
                {routerState.data?.router_state.map((state) => (
                  <RouterStateCard
                    key={state.benchmark_id + "/" + state.policy_id + "/" + (state.task_set_id ?? "")}
                    state={state}
                    benchmarkName={benchmarkNames.get(state.benchmark_id) ?? state.benchmark_id}
                  />
                ))}
              </div>
            )}
            <h3>{t(labels.routeDecisionsTitle)}</h3>
            {routeDecisions.isPending ? (
              <Loading />
            ) : (routeDecisions.data?.route_decisions.length ?? 0) === 0 ? (
              <p className="muted">{t(labels.routeDecisionsEmpty)}</p>
            ) : (
              <div className="benchmarks-experiments">
                {routeDecisions.data?.route_decisions.map((decision) => (
                  <RouteDecisionRow
                    key={decision.decision_id}
                    decision={decision}
                    benchmarkName={benchmarkNames.get(decision.benchmark_id) ?? decision.benchmark_id}
                    stamp={stamp}
                    running={startingDecision === decision.decision_id}
                    disabled={runRoute.isPending}
                    onRun={() => runRoute.mutate(decision.decision_id)}
                  />
                ))}
              </div>
            )}
            <h3>{t(labels.routeFeedbackTitle)}</h3>
            {routeFeedback.isPending ? (
              <Loading />
            ) : (routeFeedback.data?.route_feedback.length ?? 0) === 0 ? (
              <p className="muted">{t(labels.routeFeedbackEmpty)}</p>
            ) : (
              <div className="benchmarks-experiments">
                {routeFeedback.data?.route_feedback.map((feedback) => (
                  <RouteFeedbackRow
                    key={feedback.id}
                    feedback={feedback}
                    benchmarkName={benchmarkNames.get(feedback.benchmark_id) ?? feedback.benchmark_id}
                    unit={metricUnit(data.benchmarks, feedback.benchmark_id)}
                    stamp={stamp}
                  />
                ))}
              </div>
            )}
          </section>

          <section className="panel" aria-labelledby="benchmarks-offline-title">
            <h2 id="benchmarks-offline-title">{t(labels.replaysSimulationsTitle)}</h2>
            <Failure error={replays.error ?? simulations.error} heading={t(labels.errorOffline)} retry={() => { void replays.refetch(); void simulations.refetch(); }} />
            <div className="benchmarks-cards">
              <div className="stack tight">
                <h3>{t(labels.replaysTitle)}</h3>
                {replays.isPending ? (
                  <Loading />
                ) : (replays.data?.replays.length ?? 0) === 0 ? (
                  <p className="muted">{t(labels.replaysEmpty)}</p>
                ) : (
                  replays.data?.replays.map((replay) => (
                    <ReplayRow key={replay.id} replay={replay} stamp={stamp} />
                  ))
                )}
              </div>
              <div className="stack tight">
                <h3>{t(labels.simulationsTitle)}</h3>
                {simulations.isPending ? (
                  <Loading />
                ) : (simulations.data?.simulations.length ?? 0) === 0 ? (
                  <p className="muted">{t(labels.simulationsEmpty)}</p>
                ) : (
                  simulations.data?.simulations.map((simulation) => (
                    <SimulationRow key={simulation.id} simulation={simulation} stamp={stamp} />
                  ))
                )}
              </div>
            </div>
          </section>
        </>
      )}
    </div>
  );
}

function RouterStateCard({ state, benchmarkName }: { state: RouterState; benchmarkName: string }) {
  const { t } = useTranslation();
  const labels = strings.pages.benchmarks;
  return (
    <article className="benchmarks-card">
      <div className="row wrap">
        <strong className="grow">{benchmarkName}</strong>
        <span className="benchmarks-pill" data-status={state.drift === "degrading" ? "failed" : "completed"}>
          {state.drift}
        </span>
      </div>
      <small className="muted">
        {state.policy_id}
        {state.task_set_id ? " · " + state.task_set_id : ""}
      </small>
      <small className="muted">
        {t(labels.observations, { count: state.observations })} ·{" "}
        {t(labels.modelVersion, { version: state.model_version })}
        {state.mean_reward != null &&
          " · " + t(labels.meanReward, { value: formatValue(state.mean_reward) })}
        {" · " + t(labels.cumulativeRegret, { value: formatValue(state.cumulative_regret) })}
      </small>
    </article>
  );
}

function RouteDecisionRow({
  decision,
  benchmarkName,
  stamp,
  running,
  disabled,
  onRun,
}: {
  decision: RouteDecision;
  benchmarkName: string;
  stamp: Intl.DateTimeFormat;
  running: boolean;
  disabled: boolean;
  onRun: () => void;
}) {
  const { t } = useTranslation();
  const labels = strings.pages.benchmarks;
  const maybeSelected = decision.selected;
  const selected = maybeSelected
    ? maybeSelected.name || maybeSelected.id || maybeSelected.kind
    : null;
  const context = Object.entries(decision.context ?? {})
    .map(([key, value]) => `${key}=${value}`)
    .join(", ");
  return (
    <article className="benchmarks-experiment">
      <div className="row wrap">
        <strong className="grow">
          {benchmarkName} · {decision.policy_id}
        </strong>
        <span className="benchmarks-pill" data-status={decision.routed ? "completed" : "failed"}>
          {decision.routed ? t(labels.routed) : t(labels.notRouted)}
        </span>
      </div>
      <small className="muted">
        {t(labels.started, { value: stamp.format(new Date(decision.evaluated_at)) })} ·{" "}
        <span className="benchmarks-code">{decision.decision_id.slice(0, 8)}</span>
      </small>
      {selected && decision.routed ? (
        <p>{t(labels.selectedConfig, { controller: selected })}</p>
      ) : (
        <p className="muted">{decision.reason}</p>
      )}
      {decision.routed && decision.runtime && (
        <small className="muted">
          {t(labels.liveRuntime, {
            planning: decision.runtime.planning_mode ?? "automatic",
            observation: decision.runtime.observation_preference ?? "semantic-first",
            iterations: decision.runtime.max_iterations ?? 8,
            duration: decision.runtime.max_duration_ms ?? 90000,
          })}
        </small>
      )}
      {decision.routed && decision.runtime?.inference_profile && (
        <small className="muted">
          {t(labels.liveRuntimeProfile, { profile: decision.runtime.inference_profile })}
        </small>
      )}
      {decision.routed &&
        decision.runtime &&
        (decision.runtime.planner_timeout_ms != null ||
          decision.runtime.planner_max_output_tokens != null ||
          decision.runtime.navigation_memory != null) && (
          <small className="muted">
            {t(labels.liveRuntimePlanner, {
              timeout: decision.runtime.planner_timeout_ms ?? 30000,
              tokens: decision.runtime.planner_max_output_tokens ?? 256,
              memory: decision.runtime.navigation_memory ?? "auto",
            })}
          </small>
        )}
      {decision.routed && decision.runtime?.graph && (
        <small className="muted">
          {t(labels.liveGraph, {
            nodes: Array.isArray(decision.runtime.graph.nodes) ? decision.runtime.graph.nodes.length : 0,
            output: decision.runtime.graph.output ?? "verify",
          })}
        </small>
      )}
      {decision.routed && decision.runtime_error && (
        <small className="muted">
          {t(labels.liveRuntimeUnavailable, { reason: decision.runtime_error })}
        </small>
      )}
      {context && (
        <small className="muted">
          {t(labels.contextLabel)}: {context}
        </small>
      )}
      {decision.routed && decision.selected && (
        <div className="row wrap">
          <button type="button" className="primary" disabled={disabled} onClick={onRun}>
            <Play size={15} aria-hidden />
            {running ? t(labels.runningSelectedConfig) : t(labels.runSelectedConfig)}
          </button>
        </div>
      )}
    </article>
  );
}

function RouteFeedbackRow({
  feedback,
  benchmarkName,
  unit,
  stamp,
}: {
  feedback: RouteFeedback;
  benchmarkName: string;
  unit: string;
  stamp: Intl.DateTimeFormat;
}) {
  const { t } = useTranslation();
  const labels = strings.pages.benchmarks;
  const metric = feedback.observed_metric != null ? formatValue(feedback.observed_metric) : "—";
  return (
    <article className="benchmarks-experiment">
      <div className="row wrap">
        <strong className="grow">
          {benchmarkName} · {feedback.policy_id}
        </strong>
        <span className="benchmarks-pill" data-status={feedback.success ? "completed" : "failed"}>
          {feedback.success ? t(labels.available) : t(labels.planned)}
        </span>
      </div>
      <small className="muted">
        {t(labels.started, { value: stamp.format(new Date(feedback.recorded_at)) })} ·{" "}
        {feedback.source ? t(labels.feedbackSource, { source: feedback.source }) : ""} ·{" "}
        {t(labels.modelVersion, { version: feedback.model_version })}
      </small>
      <p>
        {t(labels.feedbackScore, {
          value: metric,
          unit,
          reward: formatValue(feedback.reward),
          regret: formatValue(feedback.regret),
        })}
      </p>
      {feedback.note && <small className="muted">{feedback.note}</small>}
    </article>
  );
}

function ReplayRow({ replay, stamp }: { replay: ReplayEvaluation; stamp: Intl.DateTimeFormat }) {
  const { t } = useTranslation();
  const labels = strings.pages.benchmarks;
  const count = (replay.results?.length ?? 0) + (replay.policies?.length ?? 0) + (replay.graphs?.length ?? 0);
  return (
    <article className="benchmarks-card">
      <strong>{replay.fixture || replay.benchmark_id || t(labels.replayFallback)}</strong>
      <small className="muted">
        {t(labels.replaySummary, { trace: replay.trace_id.slice(0, 8), count })}
      </small>
      <small className="muted">{stamp.format(new Date(replay.created_at))}</small>
    </article>
  );
}

function SimulationRow({ simulation, stamp }: { simulation: SimulationEvaluation; stamp: Intl.DateTimeFormat }) {
  const { t } = useTranslation();
  const labels = strings.pages.benchmarks;
  return (
    <article className="benchmarks-card">
      <strong>{simulation.fixture}</strong>
      <small className="muted">
        {t(labels.simulationSummary, { mode: simulation.mode, count: simulation.trials.length })}
      </small>
      <small className="muted">{stamp.format(new Date(simulation.created_at))}</small>
    </article>
  );
}

function RecommendationCard({
  recommendation,
  benchmarkName,
}: {
  recommendation: Recommendation;
  benchmarkName: string;
}) {
  const { t } = useTranslation();
  const labels = strings.pages.benchmarks;
  const winner = recommendation.winner;
  if (!winner) return null;
  const controller = winner.controller.name || winner.controller.id || winner.controller.kind;
  return (
    <article className="benchmarks-card">
      <div className="row wrap">
        <strong className="grow">{benchmarkName}</strong>
        <span className="benchmarks-pill" data-status={winner.meets_target ? "available" : "planned"}>
          {winner.meets_target ? t(labels.meetsTarget) : t(labels.belowTarget)}
        </span>
      </div>
      <p>
        <Trophy size={14} aria-hidden /> {t(labels.winner)}
        {": "}
        <strong>{controller}</strong> <small className="muted">({winner.controller.kind})</small>
      </p>
      <small className="muted">
        {winner.metric_median != null &&
          t(labels.median, {
            value: formatValue(winner.metric_median),
            unit: recommendation.metric.unit,
          })}
        {winner.success_rate != null &&
          " · " + t(labels.successRate, { value: Math.round(winner.success_rate * 100) })}
        {winner.avg_wall_ms != null &&
          " · " + t(labels.wallTime, { value: formatValue(winner.avg_wall_ms) })}
        {" · "}
        {t(labels.evidence, { experiments: winner.experiments, trials: winner.trials })}
      </small>
    </article>
  );
}

function ExperimentRow({
  experiment,
  benchmarkNames,
  unitFor,
  stamp,
  watching,
  onWatch,
  cancelling,
  cancelDisabled,
  onCancel,
}: {
  experiment: BenchmarkExperiment;
  benchmarkNames: Map<string, string>;
  unitFor: (id: string) => string;
  stamp: Intl.DateTimeFormat;
  watching: boolean;
  onWatch: () => void;
  cancelling: boolean;
  cancelDisabled: boolean;
  onCancel: () => void;
}) {
  const { t } = useTranslation();
  const labels = strings.pages.benchmarks;
  const winners = Object.entries(experiment.winners ?? {});
  return (
    <article className="benchmarks-experiment">
      <div className="row wrap">
        <strong className="grow">
          {experiment.request.benchmarks.map((id) => benchmarkNames.get(id) ?? id).join(" · ")}
        </strong>
        <span className="benchmarks-pill" data-status={experiment.status}>
          {experiment.status}
        </span>
      </div>
      <small className="muted">
        {t(labels.started, { value: stamp.format(new Date(experiment.started_at)) })} ·{" "}
        {t(labels.arms, { count: experiment.arms.length })} ·{" "}
        <span className="benchmarks-code">{experiment.id.slice(0, 8)}</span>
      </small>
      <div className="row wrap">
        <button
          type="button"
          className={watching ? "primary" : "ghost"}
          onClick={onWatch}
        >
          <Activity size={14} aria-hidden />
          {watching ? t(labels.sandboxWatching) : t(labels.sandboxWatch)}
        </button>
        {experiment.status === "running" && (
          <button type="button" className="ghost" disabled={cancelDisabled} onClick={onCancel}>
            <Square size={14} aria-hidden />
            {cancelling ? t(labels.cancellingExperiment) : t(labels.cancelExperiment)}
          </button>
        )}
        <a
          className="button ghost"
          href={buildApiUrl(`/api/v1/benchmarks/experiments/${encodeURIComponent(experiment.id)}/export`, {
            baseUrl: API_BASE,
          })}
          download={`benchmark-experiment-${experiment.id}.json`}
        >
          <Download size={14} aria-hidden />
          {t(labels.exportRecord)}
        </a>
      </div>
      {experiment.request.route_decision_id && (
        <small className="muted">
          {t(labels.experimentRoute, {
            decision: experiment.request.route_decision_id.slice(0, 8),
          })}
        </small>
      )}
      {experiment.route_capture &&
        (experiment.route_capture.error ? (
          <small className="muted">
            {t(labels.routeCaptureError, { error: experiment.route_capture.error })}
          </small>
        ) : (
          <small className="muted">
            {t(labels.routeCapture, {
              id: (experiment.route_capture.feedback_id ?? "").slice(0, 8),
              reward: formatValue(experiment.route_capture.reward ?? 0),
              regret: formatValue(experiment.route_capture.regret ?? 0),
              version: experiment.route_capture.model_version ?? 0,
            })}
          </small>
        ))}
      {experiment.optimization && (
        <small className="muted">
          {t(labels.optimization, { id: experiment.optimization.search_space_id })} ·{" "}
          {t(labels.candidateCount, {
            count: experiment.optimization.candidate_count,
            size: experiment.optimization.space_size,
          })}
          {experiment.optimization.truncated ? " · " + t(labels.truncated) : ""}
        </small>
      )}
      {winners.length > 0 && (
        <p className="benchmarks-winners">
          {t(labels.winnerLabel)}
          {": "}
          {winners
            .map(([benchmarkID, armKey]) => `${benchmarkNames.get(benchmarkID) ?? benchmarkID} → ${armKey}`)
            .join(" · ")}
        </p>
      )}
      <details>
        <summary>{t(labels.arms, { count: experiment.arms.length })}</summary>
        <div className="benchmarks-arms">
          {experiment.arms.map((arm) => (
            <div className="benchmarks-arm" key={arm.benchmark_id + "/" + (arm.controller.id ?? arm.controller.kind)}>
              <strong>{controllerName(arm)}</strong>{" "}
              <small className="muted">({arm.controller.kind})</small>{" "}
              <span className="benchmarks-pill" data-status={arm.status}>
                {arm.status}
              </span>
              <small className="muted">
                {t(labels.trials, { count: arm.trials_run })}
                {arm.metric_median != null &&
                  " · " +
                    t(labels.median, {
                      value: formatValue(arm.metric_median),
                      unit: unitFor(arm.benchmark_id),
                    })}
                {arm.success_rate != null &&
                  " · " + t(labels.successRate, { value: Math.round(arm.success_rate * 100) })}
                {arm.actions_per_second != null &&
                  " · " + t(labels.actionsPerSecond, { value: formatValue(arm.actions_per_second) })}
                {arm.trials_run > 0 &&
                  " · " + t(labels.wallTime, { value: formatValue(arm.wall_ms / Math.max(1, arm.trials_run)) })}
                {(arm.inference_calls ?? 0) > 0 &&
                  " · " + t(labels.inferenceCalls, { value: arm.inference_calls })}
              </small>
              {arm.stop_reason && (
                <small className="muted">
                  {t(labels.stopReason)}
                  {": "}
                  {arm.stop_reason}
                  {arm.stop_detail ? ` — ${arm.stop_detail}` : ""}
                </small>
              )}
            </div>
          ))}
        </div>
      </details>
    </article>
  );
}
