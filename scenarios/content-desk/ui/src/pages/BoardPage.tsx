import { Link } from "react-router-dom";
import { useCallback, useEffect, useMemo, useState } from "react";

import { Button } from "@vrooli/react-component-library/Button/2";
import {
  DataTable,
  type DataTableColumn,
  type DataTableFilter,
  type DataTableStatus,
} from "@vrooli/react-component-library/DataTable/1";
import { StatusBadge, type StatusTone } from "@vrooli/react-component-library/StatusBadge/1";
import type { Capability } from "@vrooli/proto-types/content-desk/v1/capabilities/capabilities_pb";

import { readBoard, type BoardEnvelope, type BoardLaunchTarget } from "../api/board";
import { capabilitiesClient } from "../api/capabilities";
import { Card, CardContent, CardHeader, CardTitle } from "@vrooli/react-component-library/Card/1";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { capabilityGaps, draftNextActionKey, type CapabilityGap, type NextActionKey } from "../features/board/boardModel";
import { useTranslation } from "../i18n";

type BoardState = "loading" | "ready";

interface WorkRow {
  id: string;
  campaignId: string;
  campaignName: string;
  channel: string;
  status: string;
  nextActionKey: NextActionKey;
}

function statusTone(status: string): StatusTone {
  switch (status) {
    case "published":
    case "approved":
      return "success";
    case "reviewed":
      return "info";
    case "blocked":
      return "danger";
    case "abandoned":
      return "neutral";
    default:
      return "warning";
  }
}

export function BoardPage() {
  const { t } = useTranslation();
  const [state, setState] = useState<BoardState>("loading");
  const [capabilities, setCapabilities] = useState<Capability[] | null>(null);
  const [signals, setSignals] = useState<BoardEnvelope["signals"]>();
  const [boardError, setBoardError] = useState("");

  const refresh = useCallback(async () => {
    setState("loading");
    const [board, capability] = await Promise.allSettled([
      readBoard(),
      capabilitiesClient.listCapabilities({}),
    ]);
    setSignals(board.status === "fulfilled" ? board.value.signals : undefined);
    setBoardError(board.status === "rejected" && board.reason instanceof Error ? board.reason.message : "");
    setCapabilities(capability.status === "fulfilled" ? capability.value.capabilities : null);
    setState("ready");
  }, []);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  const workRows = useMemo<WorkRow[]>(() => (signals?.current_work ?? []).map((draft) => ({
    id: draft.draft_id,
    campaignId: draft.campaign_id,
    campaignName: draft.campaign_name || draft.campaign_id,
    channel: draft.channel,
    status: draft.status,
    nextActionKey: draftNextActionKey(draft.status),
  })), [signals]);

  const gaps = useMemo<CapabilityGap[]>(() => capabilityGaps(capabilities ?? []), [capabilities]);
  const activeCampaigns = signals?.active_campaigns?.length;
  const offerTargets = signals?.offer_read_status === "read" ? signals.offer_readiness?.launch_targets : undefined;
  const outreach = signals?.outreach_read_status === "read" ? signals.outreach : null;
  const labels = strings.board.outreach;

  const workColumns = useMemo<Array<DataTableColumn<WorkRow>>>(
    () => [
      {
        id: "draft",
        header: t(strings.board.columns.draft),
        accessor: (row) => <span className="font-mono text-sm">{row.id}</span>,
        sortValue: (row) => row.id,
      },
      {
        id: "campaign",
        header: t(strings.board.columns.campaign),
        accessor: (row) => row.campaignName,
        sortValue: (row) => row.campaignName,
      },
      {
        id: "channel",
        header: t(strings.board.columns.channel),
        accessor: (row) => row.channel,
        sortValue: (row) => row.channel,
      },
      {
        id: "status",
        header: t(strings.board.columns.status),
        accessor: (row) => <StatusBadge tone={statusTone(row.status)}>{row.status}</StatusBadge>,
        sortValue: (row) => row.status,
      },
      {
        id: "nextAction",
        header: t(strings.board.columns.nextAction),
        accessor: (row) => t(row.nextActionKey),
        sortValue: (row) => row.nextActionKey,
      },
    ],
    [t],
  );

  const workFilters = useMemo<Array<DataTableFilter<WorkRow>>>(() => {
    const statuses = Array.from(new Set(workRows.map((row) => row.status))).sort();
    return statuses.map((status) => ({
      id: `status:${status}`,
      label: status,
      predicate: (row: WorkRow) => row.status === status,
    }));
  }, [workRows]);

  const gapColumns = useMemo<Array<DataTableColumn<CapabilityGap>>>(
    () => [
      {
        id: "capability",
        header: t(strings.board.columns.capability),
        accessor: (row) => <span className="font-medium">{row.name}</span>,
        sortValue: (row) => row.name,
      },
      {
        id: "readiness",
        header: t(strings.board.columns.readiness),
        accessor: (row) => (
          <span className="flex flex-wrap gap-1">
            {row.dimensions.map((dimension) => (
              <StatusBadge key={dimension.key} tone="warning">
                {`${t(dimension.label)}: ${dimension.value}`}
              </StatusBadge>
            ))}
          </span>
        ),
        sortValue: (row) => row.dimensions.map((dimension) => dimension.key).join(","),
      },
      {
        id: "owner",
        header: t(strings.board.columns.owner),
        accessor: (row) => row.owner,
        sortValue: (row) => row.owner,
      },
      {
        id: "nextCapabilityAction",
        header: t(strings.board.columns.nextCapabilityAction),
        accessor: (row) => row.nextAction,
        sortValue: (row) => row.nextAction,
      },
    ],
    [t],
  );

  const offerColumns = useMemo<Array<DataTableColumn<BoardLaunchTarget>>>(
    () => [
      {
        id: "offerScenario",
        header: t(strings.board.columns.offerScenario),
        accessor: (row) => <span className="font-medium">{row.scenario}</span>,
        sortValue: (row) => row.scenario,
      },
      {
        id: "offerStatus",
        header: t(strings.board.columns.offerStatus),
        accessor: (row) => (
          <StatusBadge tone={row.status === "TRIGGER_MET" || row.status === "RETIRED" ? "success" : "warning"}>
            {row.status}
          </StatusBadge>
        ),
        sortValue: (row) => row.status,
      },
      {
        id: "offerRank",
        header: t(strings.board.columns.offerRank),
        accessor: (row) => row.release_rank,
        sortValue: (row) => row.release_rank,
      },
      {
        id: "offerBlockedBy",
        header: t(strings.board.columns.offerBlockedBy),
        accessor: (row) => row.blocked_by.map((entry) => `${entry.name} (${entry.status})`).join(", "),
        sortValue: (row) => row.blocked_by.length,
      },
      {
        id: "offerNextAction",
        header: t(strings.board.columns.nextAction),
        accessor: (row) => row.next_action,
        sortValue: (row) => row.next_action,
      },
    ],
    [t],
  );

  function tableStatus(count?: number): DataTableStatus {
    if (state === "loading") return "loading";
    if (count == null) return "request-error";
    return count === 0 ? "empty" : "success";
  }

  return (
    <section data-testid={selectors.pages.board} aria-labelledby="board-heading" className="mx-auto flex w-full max-w-7xl flex-col gap-4 px-4 py-6 sm:px-6 lg:px-8">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 id="board-heading" className="font-serif text-4xl font-medium tracking-tight">{t(strings.board.title)}</h1>
          <p className="text-app-muted-foreground">{t(strings.board.subtitle)}</p>
        </div>
        <Button variant="secondary" data-testid={selectors.pages.boardRefresh} onClick={() => void refresh()} disabled={state === "loading"}>
          {t(strings.board.refresh)}
        </Button>
      </div>

      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <Card><CardHeader><CardTitle>{t(strings.board.summary.currentWork)}</CardTitle></CardHeader><CardContent><p className="text-3xl font-semibold">{signals?.current_work?.length ?? "—"}</p></CardContent></Card>
        <Card><CardHeader><CardTitle>{t(strings.board.summary.activeCampaigns)}</CardTitle></CardHeader><CardContent><p className="text-3xl font-semibold">{activeCampaigns ?? "—"}</p></CardContent></Card>
        <Card><CardHeader><CardTitle>{t(strings.board.summary.capabilities)}</CardTitle></CardHeader><CardContent><p className="text-3xl font-semibold">{capabilities?.length ?? "—"}</p></CardContent></Card>
        <Card><CardHeader><CardTitle>{t(strings.board.summary.gaps)}</CardTitle></CardHeader><CardContent><p className="text-3xl font-semibold">{capabilities ? gaps.length : "—"}</p></CardContent></Card>
      </div>

      {state === "ready" && (
        <div className="space-y-1 text-sm">
          <p className="text-app-muted-foreground">
            {t(strings.board.excludedCampaigns)} {signals?.excluded_campaign_count ?? "—"} · {t(strings.board.excludedDrafts)} {signals?.excluded_draft_count ?? "—"}
          </p>
          {signals?.truncated && <p role="alert">{t(strings.board.truncated)}</p>}
          {signals?.blockers?.map((blocker) => <p key={blocker}>{blocker}</p>)}
        </div>
      )}

      <Card>
        <CardHeader>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <CardTitle>{t(labels.title)}</CardTitle>
            <Link className="text-sm underline" to="/outreach">{t(labels.open)}</Link>
          </div>
        </CardHeader>
        <CardContent className="space-y-3">
          {state === "loading" ? <p>{t(strings.board.loading)}</p> : outreach ? (
            <>
              <dl className="grid grid-cols-2 gap-3 sm:grid-cols-4 lg:grid-cols-6">
                {(Object.keys(labels.metrics) as Array<keyof typeof labels.metrics>).map((metric) => (
                  <div key={metric}>
                    <dt className="text-sm text-app-muted-foreground">{t(labels.metrics[metric])}</dt>
                    <dd className="text-xl font-semibold">{outreach[metric] ?? "—"}</dd>
                  </div>
                ))}
              </dl>
              {outreach.next_actions && outreach.next_actions.length > 0 && (
                <ul className="list-disc space-y-1 ps-5">
                  {outreach.next_actions.map((action) => <li key={action}>{action}</li>)}
                </ul>
              )}
              <p className="text-sm text-app-muted-foreground">{outreach.approval_boundary}</p>
            </>
          ) : <p role="status">{t(labels.unavailable)}</p>}
        </CardContent>
      </Card>

      <Card>
        <CardHeader><CardTitle>{t(strings.board.currentWorkTitle)}</CardTitle></CardHeader>
        <CardContent>
          <DataTable
            rows={workRows}
            columns={workColumns}
            getRowKey={(row) => row.id}
            caption={t(strings.board.currentWorkCaption)}
            filters={workFilters}
            filterLabel={t(strings.board.filterLabel)}
            status={tableStatus(signals?.current_work?.length)}
            statusMessage={t(strings.board.loading)}
            errorMessage={boardError || t(strings.board.error)}
            emptyMessage={t(strings.board.emptyTitle)}
            emptyDetail={t(strings.board.emptyDetail)}
            onRetry={() => void refresh()}
            defaultDensity="compact"
          />
        </CardContent>
      </Card>

      <Card>
        <CardHeader><CardTitle>{t(strings.board.capabilityTitle)}</CardTitle></CardHeader>
        <CardContent>
          <DataTable
            rows={gaps}
            columns={gapColumns}
            getRowKey={(row) => row.id}
            caption={t(strings.board.capabilityCaption)}
            status={tableStatus(capabilities ? gaps.length : undefined)}
            statusMessage={t(strings.board.loading)}
            errorMessage={t(strings.board.error)}
            emptyMessage={t(strings.board.emptyTitle)}
            emptyDetail={t(strings.board.capabilityCaption)}
            onRetry={() => void refresh()}
            defaultDensity="compact"
          />
        </CardContent>
      </Card>

      <Card>
        <CardHeader><CardTitle>{t(strings.board.offerTitle)}</CardTitle></CardHeader>
        <CardContent>
          <DataTable
            rows={offerTargets ?? []}
            columns={offerColumns}
            getRowKey={(row) => row.node_id || row.scenario}
            caption={t(strings.board.offerCaption)}
            status={tableStatus(offerTargets?.length)}
            statusMessage={t(strings.board.loading)}
            errorMessage={t(strings.board.offerUnavailable)}
            emptyMessage={t(strings.board.offerEmpty)}
            emptyDetail={t(strings.board.offerCaption)}
            onRetry={() => void refresh()}
            defaultDensity="compact"
          />
        </CardContent>
      </Card>
    </section>
  );
}
