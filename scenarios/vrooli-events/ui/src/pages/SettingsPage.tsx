// DOC: docs/reference/configuration.md
import { useQuery } from "@tanstack/react-query";
import { Settings, Info } from "lucide-react";
import { fetchHealth } from "../lib/api";
import { HEALTH_POLL_INTERVAL_MS } from "../lib/constants";
import { formatBytes } from "../lib/utils";
import { ErrorAlert } from "../components/ErrorAlert";
import { PageHeader } from "@vrooli/react-component-library/PageHeader/2";
import { Panel } from "../components/Panel";

export function SettingsPage() {
  const { data, error, refetch } = useQuery({
    queryKey: ["health"],
    queryFn: fetchHealth,
    refetchInterval: HEALTH_POLL_INTERVAL_MS,
  });

  return (
    <div className="space-y-6">
      <PageHeader leading={<Settings className="h-5 w-5 text-[var(--color-primary)]" />} level={2} title="Settings" />

      <Panel>
        <h3 className="mb-4 text-sm font-medium text-[var(--color-muted-foreground)]">Retention Configuration</h3>
        <div className="space-y-4 text-sm">
          <div className="flex items-center justify-between rounded-lg border border-[var(--color-border)] bg-[var(--color-surface-sunken)] px-4 py-3">
            <div>
              <p className="text-[var(--color-muted-foreground)]">Time-based retention</p>
              <p className="text-xs text-[var(--color-muted-foreground)]">Events older than this are pruned</p>
            </div>
            <span className="font-mono text-[var(--color-muted-foreground)]">30 days</span>
          </div>
          <div className="flex items-center justify-between rounded-lg border border-[var(--color-border)] bg-[var(--color-surface-sunken)] px-4 py-3">
            <div>
              <p className="text-[var(--color-muted-foreground)]">Size-based retention</p>
              <p className="text-xs text-[var(--color-muted-foreground)]">Oldest events pruned when exceeded</p>
            </div>
            <span className="font-mono text-[var(--color-muted-foreground)]">2 GB</span>
          </div>
          <div className="flex items-center justify-between rounded-lg border border-[var(--color-border)] bg-[var(--color-surface-sunken)] px-4 py-3">
            <div>
              <p className="text-[var(--color-muted-foreground)]">Pruning interval</p>
              <p className="text-xs text-[var(--color-muted-foreground)]">Background cleanup frequency</p>
            </div>
            <span className="font-mono text-[var(--color-muted-foreground)]">6 hours</span>
          </div>
        </div>
        <div className="mt-4 flex items-start gap-2 rounded-lg bg-indigo-500/10 p-3 text-xs text-[var(--color-primary-text)]">
          <Info className="mt-0.5 h-3.5 w-3.5 shrink-0" />
          <span>Retention settings are currently configured at the server level. API-configurable retention (REQ-ES-004) is planned for a future release.</span>
        </div>
      </Panel>

      {error && <ErrorAlert error={error} onRetry={() => refetch()} compact />}

      {data && (
        <Panel>
          <h3 className="mb-4 text-sm font-medium text-[var(--color-muted-foreground)]">Current Store Status</h3>
          <dl className="grid grid-cols-2 gap-4 text-sm">
            <div>
              <dt className="text-[var(--color-muted-foreground)]">Total Events</dt>
              <dd className="text-[var(--color-muted-foreground)]">{data.store?.totalEvents?.toLocaleString() ?? "—"}</dd>
            </div>
            <div>
              <dt className="text-[var(--color-muted-foreground)]">Payload Size</dt>
              <dd className="text-[var(--color-muted-foreground)]">
                {data.store ? formatBytes(data.store.totalPayloadBytes) : "0 B"}
              </dd>
            </div>
            <div>
              <dt className="text-[var(--color-muted-foreground)]">Active Subscribers</dt>
              <dd className="text-[var(--color-muted-foreground)]">{data.subscribers ?? 0}</dd>
            </div>
            <div>
              <dt className="text-[var(--color-muted-foreground)]">System Status</dt>
              <dd className={data.status === "healthy" ? "text-[var(--color-success)]" : "text-[var(--color-warning)]"}>
                {data.status ?? "unknown"}
              </dd>
            </div>
          </dl>
        </Panel>
      )}
    </div>
  );
}
