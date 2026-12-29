import type { ExposureAdmin } from "./useExposureAdmin";
import { probeStatusTone, probeStatusLabel } from "../metrics/labels";

import { Button } from "@vrooli/react-component-library/Button/2";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { StatusBadge } from "@vrooli/react-component-library/StatusBadge/1";
import { formatDate } from "../../i18n/format";
import { hostnameFor, routeKey } from "./labels";
import { ProbeStatus } from "@vrooli/proto-types/tunnel-manager/v1/probes/probes_pb";
export function ExposureResult({
  exposeResult,
  verificationRequested,
  setVerificationRequested,
  routes,
  classifications,
  accessStatus,
  accessQuery,
  routesQuery,
  classifyQuery,
}: ExposureAdmin["exposureResult"]) {
  const { t } = useTranslation();
  const resultClassification = exposeResult
    ? classifications.find(
        (classification) => routeKey(classification.subdomain) === routeKey(exposeResult.scenario),
      )
    : undefined;
  const resultRoute = exposeResult ? routes.find((route) => route.scenario === exposeResult.scenario) : undefined;
  const resultAccessHost = resultRoute
    ? accessStatus?.hosts.find((host) => host.host === hostnameFor(resultRoute.publicUrl))
    : undefined;
  const resultPolicyConfigured = Boolean(
    verificationRequested && accessStatus && (!accessStatus.enabled || resultAccessHost?.effectiveBypass),
  );
  return (
    <>
      {exposeResult && (
        <div className="rounded-panel border border-app-success/40 bg-app-success/5 p-4" role="status">
          <div className="flex flex-wrap items-start justify-between gap-3">
            <div>
              <p className="text-sm font-semibold text-app-success">{t(strings.exposure.exposeButton)}</p>
              <a
                href={exposeResult.publicUrl}
                target="_blank"
                rel="noreferrer"
                className="mt-1 block break-all text-sm text-app-primary underline-offset-2 hover:underline"
              >
                {exposeResult.publicUrl}
              </a>
              <p className="mt-2 text-xs text-app-muted-foreground">
                {t(strings.exposure.leaseActive, {
                  when: exposeResult.expiresAt
                    ? formatDate(exposeResult.expiresAt, { dateStyle: "medium", timeStyle: "short" })
                    : t(strings.common.never),
                })}{" "}
                · {exposeResult.localPort}
              </p>
            </div>
            {exposeResult.portAssigned && <StatusBadge tone="warning">{t(strings.exposure.colPort)}</StatusBadge>}
          </div>
          <div className="mt-4 border-t border-app-success/20 pt-4">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <p className="text-xs font-semibold uppercase tracking-[0.16em] text-app-success">
                {t(strings.exposure.verificationHeading)}
              </p>
              <Button
                type="button"
                variant="outline"
                size="sm"
                data-testid={selectors.exposure.verifyResultButton}
                disabled={classifyQuery.isFetching || accessQuery.isFetching}
                onClick={() => {
                  setVerificationRequested(true);
                  void Promise.all([classifyQuery.refetch(), accessQuery.refetch(), routesQuery.refetch()]);
                }}
                shape="square"
              >
                {classifyQuery.isFetching || accessQuery.isFetching
                  ? t(strings.exposure.verificationRunning)
                  : t(strings.exposure.verificationRun)}
              </Button>
            </div>
            <div className="mt-3 grid gap-2 sm:grid-cols-2 lg:grid-cols-4">
              {[
                {
                  label: strings.exposure.verificationLocal,
                  status: verificationRequested ? resultClassification?.internal : undefined,
                  configured: undefined,
                  notApplicable: false,
                },
                {
                  label: strings.exposure.verificationTunnel,
                  status: undefined,
                  configured: verificationRequested && resultRoute?.enabled,
                  notApplicable: false,
                },
                {
                  label: strings.exposure.verificationPublic,
                  status: verificationRequested ? resultClassification?.external : undefined,
                  configured: undefined,
                  notApplicable: false,
                },
                {
                  label: strings.exposure.verificationPolicy,
                  status: undefined,
                  configured: resultPolicyConfigured,
                  notApplicable: Boolean(verificationRequested && accessStatus && !accessStatus.enabled),
                },
              ].map((stage) => {
                const statusLabel = stage.notApplicable
                  ? t(strings.exposure.verificationNotRequired)
                  : stage.configured
                    ? t(strings.exposure.verificationConfigured)
                    : stage.status === undefined
                      ? t(strings.exposure.verificationUnknown)
                      : stage.status === ProbeStatus.UP
                        ? t(strings.exposure.verificationPassed)
                        : t(strings.exposure.verificationNeedsAttention);
                const tone = stage.notApplicable
                  ? "neutral"
                  : stage.configured
                    ? "info"
                    : stage.status === undefined
                      ? "neutral"
                      : probeStatusTone(stage.status);
                return (
                  <div
                    key={stage.label}
                    className="rounded-control border border-app-success/20 bg-app-surface/60 p-3"
                  >
                    <p className="text-sm font-medium">{t(stage.label)}</p>
                    <StatusBadge tone={tone}>
                      {classifyQuery.isFetching || accessQuery.isFetching
                        ? t(strings.exposure.verificationPending)
                        : statusLabel}
                    </StatusBadge>
                    {stage.status !== undefined && stage.status !== ProbeStatus.UP ? (
                      <p className="mt-1 text-xs text-app-muted-foreground">{t(probeStatusLabel(stage.status))}</p>
                    ) : null}
                  </div>
                );
              })}
            </div>
            <p className="mt-3 text-xs text-app-muted-foreground">
              {t(strings.exposure.verificationHint)}
              {classifyQuery.error ? ` ${t(strings.exposure.error)}` : ""}
            </p>
          </div>
        </div>
      )}
    </>
  );
}
