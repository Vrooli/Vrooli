import { useQuery } from "@tanstack/react-query";
import { CheckCircle2, ShieldAlert } from "lucide-react";

import { fetchHealth } from "../../api/health";
import { useTargetStatus } from "../../hooks/useTargetStatus";
import { queryKeys } from "../../hooks/keys";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { summarizePosture } from "./posture";

/**
 * The Overview's headline band. Composes liveness (the REST /health readiness)
 * with backup posture derived from the owner-scoped status rollup: how many
 * targets are overdue/failed, and — the metric this product is built around —
 * how many are backed up but not (recently) verified. Calm when all-clear;
 * amber, never alarmist red, when attention is needed.
 *
 * Overdue is read from the server's `overdue` field (computed against
 * DBM_OVERDUE_AFTER) so the banner, `runs status`, and /health share one rule
 * rather than each re-deriving a threshold client-side.
 */
export function PostureBanner() {
  const { t } = useTranslation();
  const health = useQuery({ queryKey: queryKeys.health, queryFn: fetchHealth });
  const status = useTargetStatus();

  const statuses = status.data ?? [];
  const { attention, overdue, unverified, allClear: allTargetsClear } = summarizePosture(statuses);
  // An app that writes to a database nobody saves has no target to be late.
  const databases = health.data?.dependencies["live_databases"];
  const unsavedDatabases = databases && !databases.connected ? databases.error : undefined;
  const allClear = allTargetsClear && !unsavedDatabases;
  const Icon = allClear ? CheckCircle2 : ShieldAlert;
  const tone = allClear ? "text-app-success" : "text-app-warning";

  const loading = status.isLoading;
  const program = health.data?.dependencies["backup_program"];

  return (
    <section
      data-testid={selectors.overview.posture}
      aria-label={t(strings.posture.title)}
      className="flex flex-col gap-3 rounded-panel border border-app-border bg-app-surface p-4 sm:flex-row sm:items-center sm:justify-between"
    >
      <div className="flex items-center gap-3">
        <Icon aria-hidden="true" className={`h-6 w-6 shrink-0 ${tone}`} />
        <div className="flex flex-col">
          <p data-testid={selectors.overview.postureHeadline} className="text-sm font-semibold text-app-foreground">
            {loading
              ? t(strings.posture.loading)
              : allTargetsClear
                ? (unsavedDatabases ?? t(strings.posture.allClear))
                : t(strings.posture.attention, { count: attention })}
          </p>
          {!loading && attention > 0 && (
            <p className="flex flex-wrap gap-x-3 text-xs text-app-muted-foreground">
              <span>{t(strings.posture.overdue, { count: overdue })}</span>
              <span>{t(strings.posture.unverified, { count: unverified })}</span>
            </p>
          )}
          {unsavedDatabases && !allTargetsClear && (
            <p data-testid={selectors.overview.liveDatabases} className="mt-1 text-xs text-app-warning">
              {unsavedDatabases}
            </p>
          )}
          {program && !program.connected && (
            <p data-testid={selectors.overview.backupProgram} className="mt-1 text-xs text-app-warning">
              {program.error}
            </p>
          )}
        </div>
      </div>

      <dl className="flex items-center gap-4 text-xs">
        <div className="flex flex-col">
          <dt className="text-app-muted-foreground">{t(strings.posture.readinessLabel)}</dt>
          <dd className="font-medium text-app-foreground">
            {health.isError ? t(strings.posture.error) : (health.data?.status || "—")}
          </dd>
        </div>
        <div className="flex flex-col">
          <dt className="text-app-muted-foreground">{t(strings.posture.serviceLabel)}</dt>
          <dd className="font-medium text-app-foreground">{health.data?.service ?? "—"}</dd>
        </div>
      </dl>
    </section>
  );
}
