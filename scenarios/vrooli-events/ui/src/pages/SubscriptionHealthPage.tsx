// REQ-UI-010: Subscription health detail
// DOC: docs/reference/api-endpoints.md#subscriptions
// DOC: docs/guides/creating-subscriptions.md
import { useParams, useNavigate } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { HeartPulse, ArrowLeft, Send, AlertTriangle, CheckCircle, XCircle } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { ErrorAlert } from "../components/ErrorAlert";
import { EventLoadingIndicator } from "../components/EventLoadingIndicator";
import { PageHeader } from "@vrooli/react-component-library/PageHeader/2";
import { StatCard } from "@vrooli/react-component-library/StatCard/1";
import { Panel } from "../components/Panel";
import { fetchSubscription, fetchSubscriptionHealth, type SubscriptionData } from "../lib/api";
import { HEALTH_POLL_INTERVAL_MS } from "../lib/constants";
import { formatTimestamp } from "../lib/utils";

export function SubscriptionHealthPage() {
  const { id } = useParams<{ id: string }>();
  const navigate = useNavigate();
  const subId = Number(id);

  const { data: sub, isLoading: subLoading, error: subError } = useQuery({
    queryKey: ["subscription", subId],
    queryFn: () => fetchSubscription(subId),
    enabled: !Number.isNaN(subId),
  });

  const { data: health, isLoading: healthLoading, error: healthError, refetch } = useQuery({
    queryKey: ["subscription-health", subId],
    queryFn: () => fetchSubscriptionHealth(subId),
    enabled: !Number.isNaN(subId),
    refetchInterval: HEALTH_POLL_INTERVAL_MS,
  });

  const isLoading = subLoading || healthLoading;
  const error = subError ?? healthError;

  const statusColor = health?.status === "active"
    ? "text-[var(--color-success)]"
    : health?.status === "circuit_broken"
      ? "text-[var(--color-danger-foreground)]"
      : "text-[var(--color-muted-foreground)]";

  return (
    <div className="space-y-4">
      <PageHeader
        leading={<HeartPulse className="h-5 w-5 text-[var(--color-primary)]" />} level={2}
        title={sub ? `Health: ${sub.name}` : `Subscription #${id} Health`}
        actions={
          <Button size="sm" variant="outline" onClick={() => navigate("/subscriptions")} shape="pill">
            <ArrowLeft className="mr-1.5 h-3.5 w-3.5" />
            Back
          </Button>
        }
      />

      {isLoading && <EventLoadingIndicator label="Loading health data..." />}
      {error && <ErrorAlert error={error} onRetry={() => refetch()} compact />}

      {sub && (
        <Panel>
          <div className="grid grid-cols-2 gap-4 text-sm">
            <div>
              <span className="text-xs text-[var(--color-muted-foreground)]">Owner</span>
              <p className="text-[var(--color-muted-foreground)]">{sub.owner_scenario}</p>
            </div>
            <div>
              <span className="text-xs text-[var(--color-muted-foreground)]">Event Pattern</span>
              <p className="font-mono text-xs text-[var(--color-primary)]">{sub.event_pattern}</p>
            </div>
            <div>
              <span className="text-xs text-[var(--color-muted-foreground)]">Delivery Type</span>
              <p className="text-[var(--color-muted-foreground)]">{sub.delivery_type}</p>
            </div>
            <div>
              <span className="text-xs text-[var(--color-muted-foreground)]">Delivery Target</span>
              <p className="truncate font-mono text-xs text-[var(--color-muted-foreground)]">{sub.delivery_target}</p>
            </div>
          </div>
        </Panel>
      )}

      {health && (
        <>
          <div className="grid grid-cols-2 gap-4 sm:grid-cols-4">
            <StatCard
              label="Total Delivered"
              value={String(health.total_delivered)}
              trend={<Send aria-hidden="true" className="h-4 w-4 text-[var(--color-muted-foreground)]" />}
            />
            <StatCard
              label="Total Failed"
              value={String(health.total_failed)}
              tone={health.total_failed > 0 ? "warning" : "neutral"}
              trend={<span className="flex items-center gap-2"><XCircle aria-hidden="true" className="h-4 w-4 text-[var(--color-muted-foreground)]" />{health.total_failed > 0 && <span className="text-xs font-normal text-[var(--color-muted-foreground)]">Check delivery target</span>}</span>}
            />
            <StatCard
              label="Consecutive Failures"
              value={String(health.consecutive_failures)}
              tone={health.consecutive_failures > 0 ? "warning" : "neutral"}
              trend={<AlertTriangle aria-hidden="true" className="h-4 w-4 text-[var(--color-muted-foreground)]" />}
            />
            <StatCard
              label="Status"
              value={health.status}
              tone={health.status === "circuit_broken" ? "danger" : "success"}
              trend={<span className="flex items-center gap-2"><CheckCircle aria-hidden="true" className="h-4 w-4 text-[var(--color-muted-foreground)]" /><span className="text-xs font-normal text-[var(--color-muted-foreground)]">{health.status === "circuit_broken" ? "Delivery suspended" : "Delivery active"}</span></span>}
            />
          </div>

          <Panel>
            <h3 className="mb-3 text-sm font-medium text-[var(--color-muted-foreground)]">Details</h3>
            <div className="space-y-2 text-sm">
              <div className="flex justify-between">
                <span className="text-[var(--color-muted-foreground)]">Status</span>
                <span className={statusColor}>{health.status}</span>
              </div>
              <div className="flex justify-between">
                <span className="text-[var(--color-muted-foreground)]">Last Delivered</span>
                <span className="text-[var(--color-muted-foreground)]">
                  {health.last_delivered_at
                    ? formatTimestamp(health.last_delivered_at)
                    : "Never"}
                </span>
              </div>
              <div className="flex justify-between">
                <span className="text-[var(--color-muted-foreground)]">Last Failed</span>
                <span className="text-[var(--color-muted-foreground)]">
                  {health.last_failed_at
                    ? formatTimestamp(health.last_failed_at)
                    : "Never"}
                </span>
              </div>
              <div className="flex justify-between">
                <span className="text-[var(--color-muted-foreground)]">Success Rate</span>
                <span className="text-[var(--color-muted-foreground)]">
                  {health.total_delivered + health.total_failed > 0
                    ? `${((health.total_delivered / (health.total_delivered + health.total_failed)) * 100).toFixed(1)}%`
                    : "N/A"}
                </span>
              </div>
            </div>
          </Panel>
        </>
      )}
    </div>
  );
}
