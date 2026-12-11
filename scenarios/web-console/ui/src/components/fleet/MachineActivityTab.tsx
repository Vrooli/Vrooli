import { useActionQuery } from "../../lib/actionQueries";
import { useTranslation } from "react-i18next";
import { AuditTrail } from "@vrooli/react-component-library/AuditTrail/1";
import { EmptyState } from "@vrooli/react-component-library/EmptyState/1";
import { Spinner } from "@vrooli/react-component-library/Spinner";
import { strings } from "../../consts/strings";
import { getConfiguration, type Machine, type MachineConfigurationDetail } from "../../api/machines";
import ErrorBanner from "../ErrorBanner";
import { toQueryErrorInfo } from "../../lib/errors";
import { SessionAttentionRollup } from "../SessionAttentionRollup";

/**
 * What has happened to this machine.
 *
 * The audit trail was previously the fourth block down inside the Configure
 * panel, under two collapsed JSON dumps, which is where evidence goes to be
 * ignored. It reads better as its own tab, and separating it also means the
 * Configuration tab is only ever about desired state.
 */
export function MachineActivityTab({ machine, attentionSessions = [] }: {
  machine: Machine;
  attentionSessions?: Array<{ sessionId: string; manuallyUnread: boolean }>;
}) {
  const { t } = useTranslation();
  const configuration = useActionQuery({
    queryKey: ["machines", "configuration", machine.target.id],
    queryFn: () => getConfiguration(machine.target.id),
    meta: { operation: "machines.activity.configuration.get", context: { target_id: machine.target.id } },
  });

  const detail: MachineConfigurationDetail | null | undefined = configuration.data?.detail;
  const configurationError = configuration.isError ? toQueryErrorInfo(configuration.error) : null;
  const events = detail?.auditEvents ?? [];

  return (
    <div className="space-y-4">
      <section className="rounded-xl border border-wc-default p-3" data-testid="machine-session-attention">
        <h3 className="mb-2 text-[11px] font-semibold uppercase tracking-[0.14em] text-wc-text-faint">
          {t(strings.sessionAttention.machineSessionsTitle)}
        </h3>
        {attentionSessions.length > 0
          ? <SessionAttentionRollup sessions={attentionSessions} />
          : <p className="m-0 text-sm text-wc-text-muted">{t(strings.sessionAttention.machineSessionsEmpty)}</p>}
      </section>
      {configuration.isPending ? (
        <div className="flex justify-center p-6"><Spinner label={t(strings.machines.loading)} /></div>
      ) : configurationError ? (
        <ErrorBanner
          error={configurationError}
          onRetry={configurationError.retry ? () => { void configuration.refetch(); } : undefined}
        />
      ) : events.length === 0 ? (
        <EmptyState
          title={t(strings.machines.activityHeading)}
          description={t(strings.machines.activityEmpty)}
        />
      ) : (
        <section className="rounded-xl border border-wc-default p-3" data-testid="machine-activity">
          <h3 className="mb-2 text-[11px] font-semibold uppercase tracking-[0.14em] text-wc-text-faint">
            {t(strings.machines.activityHeading)}
          </h3>
          <AuditTrail
            entries={events.map((event) => ({
              actor: event.actor || "system",
              action: [event.action, event.detail].filter(Boolean).join(": "),
            }))}
          />
        </section>
      )}
    </div>
  );
}

export default MachineActivityTab;
