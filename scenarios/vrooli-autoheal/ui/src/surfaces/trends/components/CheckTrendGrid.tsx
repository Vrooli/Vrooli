// Per-check trend grid showing individual check health over time
// [REQ:UI-EVENTS-001] [REQ:PERSIST-HISTORY-001]
import { useMemo, useState, useCallback } from "react";
import { TimelineEvent, HealthStatus, CheckTrend as APICheckTrend, normalizeHealthStatus } from "../../../lib/api";
import { StatusIcon, StatusSparkline } from "../../../shared/components";
import { useCheckMetadata } from "../../../shared/contexts/CheckMetadataContext";

import { Button } from "@vrooli/react-component-library/Button/2";
import { DataTable, type DataTableColumn } from "@vrooli/react-component-library/DataTable/1";
interface CheckTrendGridProps {
  /** Backend trends data (preferred) */
  trends?: APICheckTrend[];
  /** Timeline events for fallback client-side aggregation */
  events?: TimelineEvent[];
  /** Called when a check row is clicked */
  onCheckClick?: (checkId: string) => void;
}

interface LocalCheckTrend {
  checkId: string;
  total: number;
  ok: number;
  warning: number;
  critical: number;
  uptimePercent: number;
  currentStatus: HealthStatus;
  recentStatuses: HealthStatus[];
}

const EMPTY_STATUSES: HealthStatus[] = [];
const TREND_VISIBLE_STEP = 100;

function getUptimeTextClass(uptimePercent: number) {
  if (uptimePercent >= 99) return "text-accent-success";
  if (uptimePercent >= 90) return "text-accent-warning";
  return "text-accent-danger";
}

export function CheckTrendGrid({ trends: backendTrends, events = [], onCheckClick }: CheckTrendGridProps) {
  const { getTitle } = useCheckMetadata();
  const [visibleCount, setVisibleCount] = useState(TREND_VISIBLE_STEP);

  // Use backend trends if available, otherwise fall back to client-side aggregation
  const baseTrends = useMemo<LocalCheckTrend[]>(() => {
    // If we have backend trends, convert them to local format
    if (backendTrends && backendTrends.length > 0) {
      return backendTrends.map((t) => ({
        checkId: t.checkId,
        total: t.total,
        ok: t.ok,
        warning: t.warning,
        critical: t.critical,
        uptimePercent: t.uptimePercent,
        currentStatus: normalizeHealthStatus(t.currentStatus, "ok"),
        recentStatuses: Array.isArray(t.recentStatuses)
          ? t.recentStatuses.map((status) => normalizeHealthStatus(status, "ok"))
          : EMPTY_STATUSES,
      }));
    }

    // Fallback: Group events by checkId
    const byCheck = new Map<string, TimelineEvent[]>();
    for (const event of events) {
      const list = byCheck.get(event.checkId) || [];
      list.push(event);
      byCheck.set(event.checkId, list);
    }

    // Calculate trends for each check
    const checkTrends: LocalCheckTrend[] = [];
    byCheck.forEach((checkEvents, checkId) => {
      // Sort by time (newest first)
      const sorted = [...checkEvents].sort(
        (a, b) => new Date(b.timestamp).getTime() - new Date(a.timestamp).getTime()
      );

      let ok = 0;
      let warning = 0;
      let critical = 0;
      const applicable = sorted.filter((event) => event.status !== "not-applicable");
      for (const event of applicable) {
        if (event.status === "ok") ok += 1;
        else if (event.status === "warning") warning += 1;
        else if (event.status === "critical") critical += 1;
      }
      const total = applicable.length;

      checkTrends.push({
        checkId,
        total,
        ok,
        warning,
        critical,
        uptimePercent: total > 0 ? (ok / total) * 100 : 100,
        currentStatus: normalizeHealthStatus(sorted[0]?.status, "not-applicable"),
        recentStatuses: sorted.length > 0
          ? sorted.slice(0, 12).map((e) => normalizeHealthStatus(e.status, "ok"))
          : EMPTY_STATUSES,
      });
    });

    return checkTrends;
  }, [backendTrends, events]);

  const visibleTrends = useMemo(() => baseTrends.slice(0, visibleCount), [baseTrends, visibleCount]);
  const hiddenTrendCount = Math.max(0, baseTrends.length - visibleTrends.length);

  const showMore = useCallback(() => {
    setVisibleCount((count) => Math.min(count + TREND_VISIBLE_STEP, baseTrends.length));
  }, [baseTrends.length]);

  if (baseTrends.length === 0) {
    return (
      <div className="py-8 text-center text-text-muted">
        <p>No check data available yet</p>
        <p className="text-xs mt-1">Run a health check tick to see trends</p>
      </div>
    );
  }

  return (
    <div className="overflow-x-auto" data-testid="autoheal-trends-check-grid">
      <DataTable
        rows={visibleTrends}
        columns={[
          {
            id: "check",
            header: "Check",
          accessor: (trend) => {
            const title = getTitle(trend.checkId);
            const label = <>{title}{title !== trend.checkId && <span className="font-mono text-xs text-text-muted">{trend.checkId}</span>}</>;
            return (
              <div className="flex items-center gap-2">
                <StatusIcon status={trend.currentStatus} size={14} />
                {onCheckClick
                  ? <Button type="button" variant="ghost" size="sm" shape="square" onClick={() => onCheckClick(trend.checkId)}><span title={trend.checkId}>{label}</span></Button>
                  : <span title={trend.checkId}>{label}</span>}
              </div>
            );
          },
            searchValue: (trend) => `${getTitle(trend.checkId)} ${trend.checkId}`
          },
          { id: "trend", header: "Trend", accessor: (trend) => <StatusSparkline statuses={trend.recentStatuses} /> },
          { id: "uptime", header: "Uptime", accessor: (trend) => <span className={getUptimeTextClass(trend.uptimePercent)}>{trend.uptimePercent.toFixed(0)}%</span>, sortValue: (trend) => trend.uptimePercent },
          { id: "ok", header: "OK", accessor: (trend) => trend.ok, sortValue: (trend) => trend.ok },
          { id: "warning", header: "Warn", accessor: (trend) => trend.warning, sortValue: (trend) => trend.warning },
          { id: "critical", header: "Crit", accessor: (trend) => trend.critical, sortValue: (trend) => trend.critical },
          { id: "total", header: "Total", accessor: (trend) => trend.total, sortValue: (trend) => trend.total }
        ] satisfies DataTableColumn<LocalCheckTrend>[]}
        getRowKey={(trend) => trend.checkId}
        caption="Check health trends"
        tableTestId="autoheal-trends-check-grid-table"
        hideQueryControls
        hideDensityControl
        defaultDensity="compact"
      />
      {hiddenTrendCount > 0 && (
        <div className="border-t border-border-default/40 pt-3 text-center">
          <Button
            type="button"
            onClick={showMore}
            className="rounded border border-border-default/70 px-3 py-1.5 text-sm text-text-secondary transition-colors hover:border-accent-primary/70 hover:text-text-primary"
          >
            Show more ({hiddenTrendCount} remaining)
          </Button>
        </div>
      )}
    </div>
  );
}
