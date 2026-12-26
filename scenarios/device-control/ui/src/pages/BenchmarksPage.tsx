import { useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ExternalLink, Gauge, Play, RefreshCw, Square, Trophy } from "lucide-react";
import { buildApiUrl } from "@vrooli/api-base";

import { API_BASE } from "../api/client";
import {
  benchmarkKeys,
  cancelBenchmarkExperiment,
  createBenchmarkExperiment,
  createBenchmarkRouteRun,
  getBenchmarks,
  listBenchmarkExperiments,
  listReplays,
  listRouteDecisions,
  listRouteFeedback,
  listRouterState,
  listSimulations,
  type ArmState,
  type Benchmark,
  type BenchmarkExperiment,
  type Recommendation,
  type ReplayEvaluation,
  type RouteDecision,
  type RouteFeedback,
  type RouterState,
  type SimulationEvaluation,
} from "../api/benchmarks";
import { Failure, Loading } from "../components/Feedback";
import { strings } from "../consts/strings";
import { selectors } from "../consts/selectors";
import { useTranslation } from "../i18n";
import "./benchmarks.css";

function formatValue(value: number): string {
  if (!Number.isFinite(value)) return "—";
  if (Number.isInteger(value)) return String(value);
  return value.toFixed(value < 10 ? 2 : 1);
}

function controllerName(arm: ArmState): string {
  return arm.controller.name || arm.controller.id || arm.controller.kind;
}

function metricUnit(benchmarks: Benchmark[], id: string): string {
  return benchmarks.find((item) => item.id === id)?.metric.unit ?? "";
}

export default function BenchmarksPage() {
  const { t, i18n } = useTranslation();
  const labels = strings.pages.benchmarks;
  const queryClient = useQueryClient();
  const [selectedGameID, setSelectedGameID] = useState("");
  const [startingBenchmark, setStartingBenchmark] = useState<string | null>(null);
  const [startingDecision, setStartingDecision] = useState<string | null>(null);
  const [cancellingExperiment, setCancellingExperiment] = useState<string | null>(null);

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

  const catalogData = catalog.data;
  const data = catalogData;
  const playgroundFixtures = useMemo(
    () => (data?.benchmarks ?? []).filter((item) => item.family === "playground" && item.fixture),
    [data],
  );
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
  cancelling,
  cancelDisabled,
  onCancel,
}: {
  experiment: BenchmarkExperiment;
  benchmarkNames: Map<string, string>;
  unitFor: (id: string) => string;
  stamp: Intl.DateTimeFormat;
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
      {experiment.status === "running" && (
        <div className="row wrap">
          <button type="button" className="ghost" disabled={cancelDisabled} onClick={onCancel}>
            <Square size={14} aria-hidden />
            {cancelling ? t(labels.cancellingExperiment) : t(labels.cancelExperiment)}
          </button>
        </div>
      )}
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
