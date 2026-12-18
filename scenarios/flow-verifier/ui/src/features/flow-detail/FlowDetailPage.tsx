import { useMemo, useState, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { Link, useParams, useSearchParams } from "react-router-dom";
import { DataTable } from "@vrooli/react-component-library/DataTable/1";

import {
  fetchFlowDetail,
  fetchNavigationStudio,
  fetchRuns,
  type RunRow,
} from "../../api/inventory";
import { errorMessage } from "../../lib/errorMessage";
import { useTranslation } from "../../i18n";
import { InspectorPanel } from "../../components/InspectorPanel";
import { Tabs, type TabsItem } from "@vrooli/react-component-library/Tabs/1";
import { ROUTES } from "../../routes.generated";

import { ArtifactsPanel } from "../artifacts/ArtifactsPanel";

import { CounterexampleDiff } from "./CounterexampleDiff";
import { NavigationGraph } from "./NavigationGraph";
import { OverviewTab } from "./OverviewTab";
import { StateGraph } from "./StateGraph";
import { TracePlayer } from "./TracePlayer";

import { Button } from "@vrooli/react-component-library/Button/2";
type TabKey = "overview" | "graph" | "traces" | "artifacts" | "history";

const TAB_KEYS: readonly TabKey[] = ["overview", "graph", "traces", "artifacts", "history"];
function parseTab(raw: string | null): TabKey {
  return raw && (TAB_KEYS as readonly string[]).includes(raw) ? (raw as TabKey) : "overview";
}

const FLOW_DETAIL_KEY = (scenarioId: string, flowId: string) =>
  ["flow-detail", scenarioId, flowId] as const;
const FLOW_RUNS_KEY = (flowId: string) => ["runs", "flow", flowId] as const;

/**
 * FlowDetailPage — the per-flow visual debugger.
 *
 * Reads `:flowId` from the route + an optional `?scenario=<id>` hint
 * (skips the cross-scenario lookup on the server). Tabs: Graph
 * (StateGraph), Traces (TracePlayer), History (run list +
 * CounterexampleDiff on failing-run selection).
 */
export function FlowDetailPage() {
  const { t } = useTranslation();
  const { flowId } = useParams<{ flowId: string }>();
  const [searchParams, setSearchParams] = useSearchParams();
  const scenarioId = searchParams.get("scenario") ?? "";
  const [tab, setTabState] = useState<TabKey>(() => parseTab(searchParams.get("tab")));
  const setTab = (next: TabKey) => {
    setTabState(next);
    const params = new URLSearchParams(searchParams);
    if (next === "overview") params.delete("tab");
    else params.set("tab", next);
    setSearchParams(params, { replace: true });
  };

  if (!flowId) {
    return (
      <section
        data-testid="flow-detail-missing"
        className="rounded-panel border border-app-border bg-app-surface p-4 text-app-danger"
      >
        {t("flowDetail.missingId", { defaultValue: "No flowId in route." })}
      </section>
    );
  }

  return (
    <FlowDetailBody
      flowId={flowId}
      scenarioId={scenarioId}
      tab={tab}
      onTabChange={setTab}
      t={t}
    />
  );
}

interface BodyProps {
  flowId: string;
  scenarioId: string;
  tab: TabKey;
  onTabChange: (tab: TabKey) => void;
  t: ReturnType<typeof useTranslation>["t"];
}

function FlowDetailBody({ flowId, scenarioId, tab, onTabChange, t }: BodyProps) {
  const detailQuery = useQuery({
    queryKey: FLOW_DETAIL_KEY(scenarioId, flowId),
    queryFn: () => fetchFlowDetail(flowId, { scenarioId: scenarioId || undefined }),
  });
  const [inspectedRun, setInspectedRun] = useState<RunRow | null>(null);

  if (detailQuery.isLoading) {
    return (
      <section
        data-testid="flow-detail-loading"
        className="rounded-panel border border-app-border bg-app-surface p-4 text-app-foreground"
      >
        {t("flowDetail.loading", { defaultValue: "Loading flow…" })}
      </section>
    );
  }

  if (detailQuery.error || !detailQuery.data) {
    return (
      <section
        data-testid="flow-detail-error"
        className="rounded-panel border border-app-border bg-app-surface p-4 text-app-danger"
      >
        {errorMessage(detailQuery.error, t)}
        <div className="mt-3">
          <Link
            data-testid="flow-detail-back"
            to={ROUTES.flowsInventory}
            className="text-sm text-app-primary underline"
          >
            {t("flowDetail.back", { defaultValue: "Back to inventory" })}
          </Link>
        </div>
      </section>
    );
  }

  const detail = detailQuery.data;
  const tabItems: Array<string | TabsItem> = TAB_KEYS.map((id) => ({
    id,
    label: tabLabel(id, t),
  }));
  const panel = (content: ReactNode) => <div className="mt-4">{content}</div>;

  if (detail.kind === "navigation") {
    return (
      <NavigationFlowDetail
        flowId={detail.flowId}
        contractPath={detail.contractPath}
        schemaVersion={detail.schemaVersion}
        t={t}
      />
    );
  }

  return (
    <div data-testid="flow-detail-page" className="flex min-h-0 gap-4">
      <section
        aria-label={t("flowDetail.title", { defaultValue: "Flow detail" })}
        className="min-w-0 flex-1 rounded-panel border border-app-border bg-app-surface p-4"
      >
        <header className="flex flex-wrap items-baseline justify-between gap-3">
        <div>
          <h2 className="text-sm font-medium text-app-muted-foreground">
            {t("flowDetail.title", { defaultValue: "Flow detail" })}
          </h2>
          <p data-testid="flow-detail-id" className="mt-1 font-mono text-base text-app-foreground">
            {detail.flowId}
          </p>
          <p className="mt-1 text-xs text-app-muted-foreground">
            <span data-testid="flow-detail-lang">{detail.language}</span>
            {" · "}
            <span>{t("flowDetail.statesCount", { defaultValue: `${detail.states.length} states` })}</span>
            {" · "}
            <span>{t("flowDetail.eventsCount", { defaultValue: `${detail.events.length} events` })}</span>
          </p>
        </div>
        <Link
          data-testid="flow-detail-back"
          to={ROUTES.flowsInventory}
          className="text-sm text-app-primary underline"
        >
          {t("flowDetail.back", { defaultValue: "Back to inventory" })}
        </Link>
      </header>

      <div className="mt-4">
        <Tabs
          items={tabItems}
          active={tab}
          onChange={(next) => {
            const id = typeof next === "string" ? next : next.id;
            if ((TAB_KEYS as readonly string[]).includes(id)) onTabChange(id as TabKey);
          }}
          panels={{
            overview: panel(<OverviewTab detail={detail} />),
            graph: panel(
              <StateGraph
                states={detail.states}
                events={detail.events}
                transitions={detail.transitions}
                initialState={detail.initialState}
              />
            ),
            traces: panel(
              <TracePlayer
                traces={detail.traces}
                graphProps={{
                  states: detail.states,
                  events: detail.events,
                  transitions: detail.transitions,
                  initialState: detail.initialState,
                }}
              />
            ),
            artifacts: panel(
              <ArtifactsPanel flowId={detail.flowId} scenarioId={scenarioId || undefined} />,
            ),
            history: panel(
              <HistoryTab
                flowId={detail.flowId}
                inspectedRunId={inspectedRun?.id}
                onInspect={setInspectedRun}
                t={t}
              />
            ),
          }}
          ariaLabel={t("flowDetail.tabsAria", { defaultValue: "Flow detail sections" })}
          testId="flow-detail-tabs"
          itemTestId={(id) => `flow-detail-tab-${id}`}
        />
      </div>
      </section>

      <InspectorPanel
        open={inspectedRun !== null}
        onClose={() => setInspectedRun(null)}
        title={
          inspectedRun
            ? t("flowDetail.inspectorTitle", {
                defaultValue: `Counterexample · ${inspectedRun.id.slice(0, 8)}`,
              })
            : ""
        }
      >
        {inspectedRun && (
          <CounterexampleDiff
            counterexampleJson={inspectedRun.counterexample ?? ""}
            expectedTransitions={detail.transitions}
          />
        )}
      </InspectorPanel>
    </div>
  );
}

interface NavigationFlowDetailProps {
  flowId: string;
  contractPath: string;
  schemaVersion: number;
  t: BodyProps["t"];
}

const NAVIGATION_STUDIO_KEY = (flowId: string) => ["navigation-studio", flowId] as const;

function NavigationFlowDetail({ flowId, contractPath, schemaVersion, t }: NavigationFlowDetailProps) {
  const studio = useQuery({
    queryKey: NAVIGATION_STUDIO_KEY(flowId),
    queryFn: () => fetchNavigationStudio(flowId),
  });

  return (
    <section
      data-testid="navigation-flow-detail"
      aria-label={t("flowDetail.navigationTitle", { defaultValue: "Navigation flow" })}
      className="min-w-0 flex-1 rounded-panel border border-app-border bg-app-surface p-4"
    >
      <header className="flex flex-wrap items-baseline justify-between gap-3">
        <div>
          <h2 className="text-sm font-medium text-app-muted-foreground">
            {t("flowDetail.navigationTitle", { defaultValue: "Navigation flow" })}
          </h2>
          <p data-testid="flow-detail-id" className="mt-1 font-mono text-base text-app-foreground">
            {flowId}
          </p>
          <p className="mt-1 text-xs text-app-muted-foreground">
            <span data-testid="flow-detail-kind">navigation</span>
            {" · "}
            <span data-testid="flow-detail-contract">{contractPath}</span>
            {" · "}
            <span>schema v{schemaVersion}</span>
          </p>
        </div>
        <Link
          data-testid="flow-detail-back"
          to={ROUTES.flowsInventory}
          className="text-sm text-app-primary underline"
        >
          {t("flowDetail.back", { defaultValue: "Back to inventory" })}
        </Link>
      </header>

      <div className="mt-4">
        {studio.isLoading && (
          <p data-testid="navigation-studio-loading" className="text-app-foreground">
            {t("flowDetail.navigationLoading", { defaultValue: "Loading navigation graph…" })}
          </p>
        )}
        {studio.error && (
          <p data-testid="navigation-studio-error" className="text-app-danger">
            {errorMessage(studio.error, t)}
          </p>
        )}
        {studio.data && <NavigationGraph descriptor={studio.data} />}
      </div>
    </section>
  );
}

function tabLabel(key: TabKey, t: BodyProps["t"]): string {
  switch (key) {
    case "overview":
      return t("flowDetail.tabOverview", { defaultValue: "Overview" });
    case "graph":
      return t("flowDetail.tabGraph", { defaultValue: "Graph" });
    case "traces":
      return t("flowDetail.tabTraces", { defaultValue: "Traces" });
    case "artifacts":
      return t("flowDetail.tabArtifacts", { defaultValue: "Artifacts" });
    case "history":
      return t("flowDetail.tabHistory", { defaultValue: "History" });
  }
}

interface HistoryTabProps {
  flowId: string;
  inspectedRunId: string | undefined;
  onInspect: (run: RunRow) => void;
  t: BodyProps["t"];
}

function HistoryTab({ flowId, inspectedRunId, onInspect, t }: HistoryTabProps) {
  const runsQuery = useQuery({
    queryKey: FLOW_RUNS_KEY(flowId),
    queryFn: () => fetchRuns({ flowId, limit: 50 }),
  });

  const runs = useMemo(() => runsQuery.data ?? [], [runsQuery.data]);

  if (runsQuery.isLoading) {
    return (
      <p data-testid="flow-history-loading" className="text-app-foreground">
        {t("flowDetail.historyLoading", { defaultValue: "Loading run history…" })}
      </p>
    );
  }

  if (runs.length === 0) {
    return (
      <p data-testid="flow-history-empty" className="text-app-foreground">
        {t("flowDetail.historyEmpty", {
          defaultValue: "No verification runs yet for this flow.",
        })}
      </p>
    );
  }

  return (
    <div data-testid="flow-history" className="space-y-4">
      <DataTable
        rows={runs}
        columns={[
          { id: "when", header: t("flowDetail.colWhen", { defaultValue: "When" }), accessor: (run) => <span className={run.id === inspectedRunId ? "bg-app-surface-muted" : ""}>{new Date(run.finishedAt).toLocaleString()}</span> },
          { id: "status", header: t("flowDetail.colStatus", { defaultValue: "Status" }), accessor: (run) => <span className={run.id === inspectedRunId ? "bg-app-surface-muted" : ""}>{run.status}</span> },
          { id: "duration", header: t("flowDetail.colDuration", { defaultValue: "Duration" }), accessor: (run) => t("flowDetail.historyDurationMs", { defaultValue: "{{ms}} ms", ms: run.durationMs }) },
          { id: "run", header: t("flowDetail.colRun", { defaultValue: "Run" }), accessor: (run) => <div data-testid={`flow-history-row-${run.id}`}><Link data-testid={`flow-history-link-${run.id}`} to={ROUTES.runDetail(run.id)} className="text-app-primary underline">{run.id.slice(0, 8)}</Link></div> },
          { id: "inspect", header: t("flowDetail.inspect", { defaultValue: "Inspect" }), accessor: (run) => run.status !== "passed" ? (
            <Button type="button" data-testid={`flow-history-inspect-${run.id}`} onClick={() => onInspect(run)} variant="ghost" size="sm">{t("flowDetail.inspect", { defaultValue: "Inspect" })}</Button>
          ) : null },
        ]}
        getRowKey={(run) => run.id}
        caption={t("flowDetail.historyCaption", { defaultValue: "Verification runs" })}
        hideQueryControls
        hideDensityControl
      />
    </div>
  );
}
