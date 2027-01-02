// DOC: docs/reference/api-endpoints.md#health
import { useQuery } from "@tanstack/react-query";
import { BarChart3, Database, HardDrive, Users, Clock } from "lucide-react";
import { fetchHealth } from "../lib/api";
import { METRICS_POLL_INTERVAL_MS } from "../lib/constants";
import { formatBytes } from "../lib/utils";
import { StatCard } from "@vrooli/react-component-library/StatCard/1";
import { ErrorAlert } from "../components/ErrorAlert";
import { EventLoadingIndicator } from "../components/EventLoadingIndicator";
import { PageHeader } from "@vrooli/react-component-library/PageHeader/2";
import { Panel } from "../components/Panel";

export function AnalyticsPage() {
  const { data, isLoading, error, refetch } = useQuery({
    queryKey: ["health"],
    queryFn: fetchHealth,
    refetchInterval: METRICS_POLL_INTERVAL_MS,
  });

  return (
    <div className="space-y-6">
      <PageHeader leading={<BarChart3 className="h-5 w-5 text-[var(--color-primary)]" />} level={2} title="Analytics Overview" />

      {isLoading && <EventLoadingIndicator label="Loading metrics…" />}
      {error && <ErrorAlert error={error} onRetry={() => refetch()} />}

      {data && (
        <>
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4">
            <StatCard
              label="Total Events"
              value={data.store?.totalEvents?.toLocaleString() ?? "—"}
              trend={<Database aria-hidden="true" className="h-4 w-4 text-[var(--color-muted-foreground)]" />}
            />
            <StatCard
              label="Store Size"
              value={data.store ? formatBytes(data.store.totalPayloadBytes) : "—"}
              trend={<span className="flex items-center gap-2"><HardDrive aria-hidden="true" className="h-4 w-4 text-[var(--color-muted-foreground)]" /><span className="text-xs font-normal">Payload bytes stored</span></span>}
            />
            <StatCard
              label="Active Subscribers"
              value={String(data.subscribers ?? 0)}
              trend={<span className="flex items-center gap-2"><Users aria-hidden="true" className="h-4 w-4 text-[var(--color-muted-foreground)]" /><span className="text-xs font-normal">SSE connections</span></span>}
            />
            <StatCard
              label="System Status"
              value={data.status ?? "unknown"}
              tone={data.status === "healthy" ? "success" : "warning"}
              trend={<span className="flex items-center gap-2"><Clock aria-hidden="true" className="h-4 w-4 text-[var(--color-muted-foreground)]" /><span className="text-xs font-normal">Last check: {data.timestamp ? new Date(data.timestamp).toLocaleTimeString() : "—"}</span></span>}
            />
          </div>

          <Panel>
            <h3 className="mb-4 text-sm font-medium text-[var(--color-muted-foreground)]">System Information</h3>
            <dl className="grid grid-cols-2 gap-x-8 gap-y-3 text-sm">
              <div>
                <dt className="text-[var(--color-muted-foreground)]">Service</dt>
                <dd className="text-[var(--color-muted-foreground)]">{data.service}</dd>
              </div>
              <div>
                <dt className="text-[var(--color-muted-foreground)]">Status</dt>
                <dd className={data.status === "healthy" ? "text-[var(--color-success)]" : "text-[var(--color-warning)]"}>
                  {data.status}
                </dd>
              </div>
              <div>
                <dt className="text-[var(--color-muted-foreground)]">Readiness</dt>
                <dd className={data.readiness ? "text-[var(--color-success)]" : "text-[var(--color-danger)]"}>
                  {data.readiness ? "Ready" : "Not Ready"}
                </dd>
              </div>
              <div>
                <dt className="text-[var(--color-muted-foreground)]">Retention Policy</dt>
                <dd className="text-[var(--color-muted-foreground)]">30 days / 2 GB cap</dd>
              </div>
            </dl>
          </Panel>
        </>
      )}
    </div>
  );
}
