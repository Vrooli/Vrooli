// REQ-UI-011: Compliance & audit view
// DOC: docs/reference/api-endpoints.md#policy-violations
// DOC: docs/guides/managing-policies.md
import { useQuery } from "@tanstack/react-query";
import { ClipboardCheck, RefreshCw } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { ErrorAlert } from "../components/ErrorAlert";
import { EventLoadingIndicator } from "../components/EventLoadingIndicator";
import { PageHeader } from "@vrooli/react-component-library/PageHeader/2";
import { Panel } from "../components/Panel";
import { fetchViolations } from "../lib/api";
import { HEALTH_POLL_INTERVAL_MS } from "../lib/constants";
import { formatTimestamp } from "../lib/utils";
import { Table } from "@vrooli/react-component-library/Table/1";

export function CompliancePage() {
  const { data, isLoading, error, refetch } = useQuery({
    queryKey: ["violations"],
    queryFn: fetchViolations,
    refetchInterval: HEALTH_POLL_INTERVAL_MS,
  });

  return (
    <div className="space-y-4" data-testid="compliance-page">
      <PageHeader
        leading={<ClipboardCheck className="h-5 w-5 text-[var(--color-primary)]" />} level={2}
        title="Compliance & Audit"
        actions={
          <Button size="sm" variant="outline" onClick={() => refetch()} shape="pill">
            <RefreshCw className="mr-1.5 h-3.5 w-3.5" />
            Refresh
          </Button>
        }
      />

      {isLoading && <EventLoadingIndicator label="Loading violations..." />}
      {error && <ErrorAlert error={error} onRetry={() => refetch()} compact />}

      {data && data.length > 0 && (
        <Panel>
          <div className="overflow-x-auto">
            <Table mode="semantic" className="w-full text-sm" data-testid="compliance-table">
              <thead>
                <tr className="border-b border-[var(--color-border)] text-left text-xs text-[var(--color-muted-foreground)]">
                  <th className="px-3 py-2">Timestamp</th>
                  <th className="px-3 py-2">Source</th>
                  <th className="px-3 py-2">Target</th>
                  <th className="px-3 py-2">Endpoint</th>
                  <th className="px-3 py-2">Rule Type</th>
                  <th className="px-3 py-2">Reason</th>
                </tr>
              </thead>
              <tbody>
                {data.map((v) => (
                  <tr
                    key={v.id}
                    className="border-b border-[var(--color-border)] hover:bg-white/5"
                  >
                    <td className="whitespace-nowrap px-3 py-2 text-xs text-[var(--color-muted-foreground)]">
                      {formatTimestamp(v.timestamp)}
                    </td>
                    <td className="px-3 py-2 text-[var(--color-muted-foreground)]">{v.source_scenario}</td>
                    <td className="px-3 py-2 text-[var(--color-muted-foreground)]">{v.target_scenario}</td>
                    <td className="px-3 py-2 font-mono text-xs text-[var(--color-muted-foreground)]">
                      {v.endpoint}
                    </td>
                    <td className="px-3 py-2">
                      <span className="rounded bg-[var(--color-surface-sunken)] px-2 py-0.5 text-xs text-[var(--color-primary)]">
                        {v.rule_type}
                      </span>
                    </td>
                    <td className="max-w-[300px] truncate px-3 py-2 text-xs text-[var(--color-danger)]">
                      {v.reason}
                    </td>
                  </tr>
                ))}
              </tbody>
            </Table>
          </div>
        </Panel>
      )}

      {data && data.length === 0 && (
        <Panel>
          <div className="py-8 text-center text-sm text-[var(--color-muted-foreground)]">
            <ClipboardCheck className="mx-auto mb-3 h-8 w-8 text-[var(--color-muted-foreground)]" />
            <p>No policy violations recorded.</p>
            <p className="mt-1 text-xs text-[var(--color-muted-foreground)]">
              Violations appear here when events are blocked or rate-limited by policy rules.
            </p>
          </div>
        </Panel>
      )}
    </div>
  );
}
