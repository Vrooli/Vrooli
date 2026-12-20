// Uptime statistics display component with sparkline
// [REQ:PERSIST-HISTORY-001] [REQ:UI-EVENTS-001] [REQ:FAIL-SAFE-001]
import { useQuery } from "@tanstack/react-query";
import { TrendingUp, Clock, ChevronRight } from "lucide-react";
import { fetchUptimeStats, fetchTimeline, HealthStatus, normalizeHealthStatus } from "../../../lib/api";
import { ErrorDisplay } from "../../../shared/components";
import { selectors } from "../../../consts/selectors";
import { Panel, PanelHeader, PanelTitle } from "../../../shared/ui/composites";

function getUptimeColor(percentage: number): string {
  if (percentage >= 95) return "text-accent-success";
  if (percentage >= 80) return "text-accent-warning";
  return "text-accent-danger";
}

function getUptimeBarClass(status: HealthStatus): string {
  if (status === "ok") return "h-full bg-accent-success";
  if (status === "warning") return "h-4 bg-accent-warning";
  if (status === "not-applicable") return "h-3 bg-text-muted/50";
  return "h-5 bg-accent-danger";
}

function getUptimeProgressColor(percentage: number): string {
  if (percentage >= 95) return "bg-accent-success";
  if (percentage >= 80) return "bg-accent-warning";
  return "bg-accent-danger";
}

function getUptimeLabel(percentage: number): string {
  if (percentage >= 99) return "Excellent";
  if (percentage >= 95) return "Good";
  if (percentage >= 90) return "Fair";
  if (percentage >= 80) return "Poor";
  return "Critical";
}

// Sparkline component showing recent status history
function StatusSparkline({ statuses }: { statuses: HealthStatus[] }) {
  // Show last 20 statuses as small bars
  const displayStatuses = statuses.slice(0, 20);

  if (displayStatuses.length === 0) {
    return <span className="text-xs text-text-muted/80">No data</span>;
  }

  return (
    <div className="flex h-6 items-end gap-px">
      {displayStatuses.map((status, idx) => (
        <div
          key={idx}
          className={`w-1 rounded-t-sm transition-all ${getUptimeBarClass(status)}`}
          style={{
            opacity: 0.5 + (idx / displayStatuses.length) * 0.5,
          }}
        />
      ))}
    </div>
  );
}

interface UptimeStatsProps {
  onShowTrends?: () => void;
}

export function UptimeStats({ onShowTrends }: UptimeStatsProps) {
  const { data, isLoading, error, refetch } = useQuery({
    queryKey: ["uptime"],
    queryFn: fetchUptimeStats,
    refetchInterval: 60000, // Refresh every minute
    staleTime: 30000, // Consider stale after 30s
    retry: 2, // Retry failed requests twice
    retryDelay: (attemptIndex) => Math.min(1000 * 2 ** attemptIndex, 10000),
  });

  // Fetch timeline for sparkline
  const { data: timelineData } = useQuery({
    queryKey: ["timeline"],
    queryFn: fetchTimeline,
    refetchInterval: 30000,
  });

  // Extract recent statuses for sparkline (newest first)
  const recentStatuses: HealthStatus[] = (timelineData?.events ?? [])
    .slice(0, 20)
    .map((e) => normalizeHealthStatus(e.status, "ok"));

  if (isLoading) {
    return (
      <Panel>
        <PanelHeader className="justify-start">
          <TrendingUp size={18} className="text-accent-primary" />
          <PanelTitle>Uptime (24h)</PanelTitle>
        </PanelHeader>
        <p className="text-sm text-text-muted/80">Loading...</p>
      </Panel>
    );
  }

  if (error || !data) {
    return (
      <Panel>
        <PanelHeader className="justify-start">
          <TrendingUp size={18} className="text-accent-primary" />
          <PanelTitle>Uptime (24h)</PanelTitle>
        </PanelHeader>
        <ErrorDisplay
          error={error}
          onRetry={() => refetch()}
          compact
        />
      </Panel>
    );
  }

  const uptimeColor = getUptimeColor(data.uptimePercentage);
  const uptimeLabel = getUptimeLabel(data.uptimePercentage);

  const isClickable = !!onShowTrends;

  return (
    <Panel
      variant={isClickable ? "interactive" : "default"}
      className={isClickable ? "cursor-pointer" : ""}
      data-testid={selectors.uptimeStats}
      onClick={onShowTrends}
      role={isClickable ? "button" : undefined}
      tabIndex={isClickable ? 0 : undefined}
      onKeyDown={isClickable ? (e) => { if (e.key === "Enter" || e.key === " ") onShowTrends?.(); } : undefined}
    >
      {/* Header */}
      <PanelHeader>
        <div className="flex items-center gap-2">
          <TrendingUp size={18} className="text-accent-primary" />
          <PanelTitle>Uptime ({data.windowHours}h)</PanelTitle>
        </div>
        {isClickable && (
          <ChevronRight size={16} className="text-text-muted/80" />
        )}
      </PanelHeader>

      {/* Main percentage and sparkline row */}
      <div className="flex items-center justify-between gap-4 py-2">
        <div>
          <div className={`text-3xl font-bold ${uptimeColor}`}>
            {data.uptimePercentage.toFixed(1)}%
          </div>
          <div className={`text-xs ${uptimeColor} opacity-80 mt-1`}>{uptimeLabel}</div>
        </div>
        <div className="flex-1">
          <StatusSparkline statuses={recentStatuses} />
        </div>
      </div>

      {/* Progress bar */}
      <div className="mt-3 h-2 overflow-hidden rounded-full bg-surface-overlay">
        <div
          className={`h-full transition-all duration-500 ${getUptimeProgressColor(data.uptimePercentage)}`}
          style={{
            width: `${Math.min(100, data.uptimePercentage)}%`,
          }}
        />
      </div>

      {/* Breakdown */}
      <div className="mt-3 grid grid-cols-3 gap-2 text-center text-xs">
        <div>
          <div className="font-medium text-accent-success">{data.okEvents}</div>
          <div className="text-text-muted/80">OK</div>
        </div>
        <div>
          <div className="font-medium text-accent-warning">{data.warningEvents}</div>
          <div className="text-text-muted/80">Warn</div>
        </div>
        <div>
          <div className="font-medium text-accent-danger">{data.criticalEvents}</div>
          <div className="text-text-muted/80">Crit</div>
        </div>
      </div>

      {/* Total events and hint */}
      <div className="mt-3 flex items-center justify-between border-t border-border-default/60 pt-3 text-xs text-text-muted/80">
        <div className="flex items-center gap-1.5">
          <Clock size={12} />
          <span>{data.totalEvents} checks in {data.windowHours}h</span>
        </div>
        {isClickable && (
          <span className="text-accent-primary">View trends →</span>
        )}
      </div>
    </Panel>
  );
}
