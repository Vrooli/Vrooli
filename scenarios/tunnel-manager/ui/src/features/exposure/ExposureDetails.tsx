import { classificationFor, type ExposureAdmin } from "./useExposureAdmin";
import { Button } from "@vrooli/react-component-library/Button/2";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { QueryState } from "../../components/ui/QueryState";
import { StatusBadge } from "@vrooli/react-component-library/StatusBadge/1";
import { formatDate } from "../../i18n/format";
import { failureClassLabel, probeKindLabel, probeStatusLabel, probeStatusTone } from "../metrics/labels";
import { ReviewField } from "./ReviewField";
import { hostnameFor, tierLabel } from "./labels";

import { useState } from "react";
export function ExposureDetails({
  selectedExposure,
  setSelectedExposure,
  selectedExpiredLease,
  setSelectedExpiredLease,
  selectedExpiredRoute,
  routes,
  accessStatus,
  classifications,
  detailFocusRef,
  actionError,
  leaseNotice,
  extendMutation,
  revokeMutation,
  setRevokeLeaseId,
  runDetailProbesMutation,
  detailProbesQuery,
  openReview,
}: ExposureAdmin["exposureDetails"]) {
  const { t } = useTranslation();
  const [copied, setCopied] = useState(false);
  const [copyError, setCopyError] = useState(false);
  const copySelectedUrl = async () => {
    setCopyError(false);
    try {
      await navigator.clipboard.writeText(selectedExposure?.publicUrl ?? "");
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1800);
    } catch {
      setCopyError(true);
    }
  };
  const selectedExposureRoute = selectedExposure
    ? routes.find((route) => route.scenario === selectedExposure.scenario)
    : undefined;
  const selectedExposureClassification = selectedExposure
    ? classificationFor(selectedExposure, classifications)
    : undefined;
  const selectedExposureAccessHost = selectedExposureRoute
    ? accessStatus?.hosts.find((host) => host.host === hostnameFor(selectedExposureRoute.publicUrl))
    : undefined;
  const selectedExposureLease = selectedExposure?.lease;
  return (
    <>
      {selectedExposure && (
        <div
          className="fixed inset-0 z-50 flex items-stretch justify-end bg-slate-950/60 backdrop-blur-sm"
          role="presentation"
        >
          <aside
            data-testid={selectors.exposure.detailDialog}
            role="dialog"
            aria-modal="true"
            aria-labelledby="exposure-detail-title"
            className="h-full min-w-0 w-full max-w-xl [overflow-wrap:anywhere] overflow-y-auto border-l border-app-border bg-app-surface p-6 shadow-2xl sm:p-8"
          >
            <div className="flex items-start justify-between gap-4 [&>div]:min-w-0">
              <div>
                <p className="text-xs font-semibold uppercase tracking-[0.18em] text-app-primary">
                  {t(strings.exposure.heading)}
                </p>
                <h2 id="exposure-detail-title" className="mt-1 text-2xl font-semibold">
                  {selectedExposure.scenario}
                </h2>
                <p className="mt-1 text-sm text-app-muted-foreground">{selectedExposure.publicUrl}</p>
              </div>
              <Button
                ref={detailFocusRef}
                type="button"
                data-testid={selectors.exposure.detailCloseButton}
                aria-label={t(strings.common.close)}
                onClick={() => setSelectedExposure(null)}
                className="touch-target rounded-full text-2xl text-app-muted-foreground"
              >
                ×
              </Button>
            </div>
            <div className="mt-6 grid gap-3 sm:grid-cols-2">
              <ReviewField label={t(strings.exposure.colPort)} value={String(selectedExposure.localPort)} />
              <ReviewField
                label={t(strings.exposure.hostnameLabel)}
                value={hostnameFor(selectedExposure.publicUrl)}
              />
              <ReviewField label={t(strings.exposure.colTier)} value={t(tierLabel(selectedExposure.tier))} />
              <ReviewField
                label={t(strings.exposure.routeLabel)}
                value={selectedExposureRoute?.healthPath ?? t(strings.exposure.healthUnknown)}
              />
              <ReviewField
                label={t(strings.exposure.colHealth)}
                value={
                  selectedExposureClassification
                    ? t(failureClassLabel(selectedExposureClassification.classification))
                    : t(strings.exposure.healthUnknown)
                }
              />
              <ReviewField
                label={t(strings.exposure.colLease)}
                value={
                  selectedExposure.lease?.expiresAt
                    ? formatDate(timestampDate(selectedExposure.lease.expiresAt), {
                        dateStyle: "medium",
                        timeStyle: "short",
                      })
                    : t(strings.exposure.leaseNone)
                }
              />
              <ReviewField
                label={t(strings.exposure.authLabel)}
                value={
                  selectedExposureAccessHost
                    ? selectedExposureAccessHost.effectiveBypass
                      ? t(strings.config.publicExposureOn)
                      : t(strings.exposure.authProtected)
                    : t(strings.exposure.authUnavailable)
                }
              />
            </div>
            <div className="mt-5 flex flex-wrap gap-2">
              <Button
                variant="outline"
                data-testid={selectors.exposure.detailCopyButton}
                onClick={() => void copySelectedUrl()}
                shape="square"
                size="lg"
              >
                {copied ? t(strings.common.copied) : t(strings.common.copyUrl)}
              </Button>
              <Button
                data-testid={selectors.exposure.detailProbeButton}
                disabled={detailProbesQuery.isFetching || runDetailProbesMutation.isPending}
                onClick={() => runDetailProbesMutation.mutate()}
                shape="square"
                size="lg"
              >
                {runDetailProbesMutation.isPending
                  ? t(strings.common.loading)
                  : t(strings.metrics.runProbesButton)}
              </Button>
              {selectedExposureLease ? (
                <>
                  <Button
                    variant="outline"
                    data-testid={selectors.exposure.detailExtendButton}
                    disabled={extendMutation.isPending}
                    onClick={() => extendMutation.mutate(selectedExposureLease.id)}
                    shape="square"
                    size="lg"
                  >
                    {t(strings.exposure.extendButton)}
                  </Button>
                  <Button
                    variant="outline"
                    data-testid={selectors.exposure.detailRevokeButton}
                    disabled={revokeMutation.isPending}
                    onClick={() => setRevokeLeaseId(selectedExposureLease.id)}
                    shape="square"
                    size="lg"
                  >
                    {t(strings.exposure.revokeButton)}
                  </Button>
                </>
              ) : null}
              <a
                href={selectedExposure.publicUrl}
                target="_blank"
                rel="noreferrer"
                className="inline-flex h-11 items-center rounded-control border border-app-border px-5 text-sm font-medium text-app-foreground hover:bg-app-surface-muted"
              >
                {t(strings.common.openUrl)}
              </a>
            </div>
            {actionError || leaseNotice || copyError ? (
              <div className="mt-4" role={actionError || copyError ? "alert" : "status"}>
                {copyError ? (
                  <p className="text-sm text-app-danger">{t(strings.exposure.copyError)}</p>
                ) : actionError ? (
                  <p className="text-sm text-app-danger">{t(strings.exposure.actionError)}</p>
                ) : (
                  <p className="text-sm text-app-success">
                    {leaseNotice?.kind === "extend"
                      ? t(strings.exposure.extendResult, { when: leaseNotice.when ?? t(strings.common.never) })
                      : t(strings.exposure.revokeResult, { state: leaseNotice?.state ?? "" })}
                  </p>
                )}
              </div>
            ) : null}
            <section className="mt-8">
              <h3 className="text-sm font-semibold uppercase tracking-wide text-app-muted-foreground">
                {t(strings.metrics.probesHeading)}
              </h3>
              <div className="mt-3">
                <QueryState
                  isLoading={detailProbesQuery.isLoading}
                  error={detailProbesQuery.error}
                  onRetry={() => void detailProbesQuery.refetch()}
                  isEmpty={detailProbesQuery.data?.results.length === 0}
                  emptyLabel={t(strings.metrics.probesEmpty)}
                >
                  {detailProbesQuery.data?.results.length ? (
                    <ul className="flex flex-col gap-2">
                      {detailProbesQuery.data.results.map((probe) => (
                        <li
                          key={probe.id}
                          className="flex flex-wrap items-center justify-between rounded-control border border-app-border bg-app-surface-muted p-3 text-sm"
                        >
                          <span>{t(probeKindLabel(probe.kind))}</span>
                          <StatusBadge tone={probeStatusTone(probe.status)}>
                            {t(probeStatusLabel(probe.status))}
                          </StatusBadge>
                        </li>
                      ))}
                    </ul>
                  ) : null}
                </QueryState>
              </div>
            </section>
            <div className="mt-8 rounded-control border border-app-primary/30 bg-app-primary/5 p-4 text-sm">
              <p className="font-semibold">{t(strings.config.publicExposureHeading)}</p>
              <p className="mt-1 text-app-muted-foreground">{t(strings.config.publicExposureBody)}</p>
            </div>
          </aside>
        </div>
      )}
      {selectedExpiredLease && (
        <div
          className="fixed inset-0 z-50 flex items-stretch justify-end bg-slate-950/60 backdrop-blur-sm"
          role="presentation"
        >
          <aside
            data-testid={selectors.exposure.detailDialog}
            role="dialog"
            aria-modal="true"
            aria-labelledby="expired-exposure-detail-title"
            className="h-full min-w-0 w-full max-w-xl [overflow-wrap:anywhere] overflow-y-auto border-l border-app-border bg-app-surface p-6 shadow-2xl sm:p-8"
          >
            <div className="flex items-start justify-between gap-4 [&>div]:min-w-0">
              <div>
                <p className="text-xs font-semibold uppercase tracking-[0.18em] text-app-warning">
                  {t(strings.exposure.expiredHeading)}
                </p>
                <h2 id="expired-exposure-detail-title" className="mt-1 text-2xl font-semibold">
                  {selectedExpiredLease.scenario}
                </h2>
                <p className="mt-1 text-sm text-app-muted-foreground">{t(strings.exposure.expiredDescription)}</p>
              </div>
              <Button
                ref={detailFocusRef}
                type="button"
                data-testid={selectors.exposure.detailCloseButton}
                aria-label={t(strings.common.close)}
                onClick={() => setSelectedExpiredLease(null)}
                className="touch-target rounded-full text-2xl text-app-muted-foreground"
              >
                ×
              </Button>
            </div>
            <div className="mt-6 grid gap-3 sm:grid-cols-2">
              <ReviewField label={t(strings.exposure.colScenario)} value={selectedExpiredLease.scenario} />
              <ReviewField label={t(strings.exposure.colTier)} value={t(strings.exposure.tier.leased)} />
              <ReviewField
                label={t(strings.exposure.colLease)}
                value={
                  selectedExpiredLease.expiresAt
                    ? formatDate(timestampDate(selectedExpiredLease.expiresAt), {
                        dateStyle: "medium",
                        timeStyle: "short",
                      })
                    : t(strings.exposure.leaseNone)
                }
              />
              <ReviewField
                label={t(strings.exposure.hostnameLabel)}
                value={
                  selectedExpiredRoute
                    ? hostnameFor(selectedExpiredRoute.publicUrl)
                    : t(strings.exposure.healthUnknown)
                }
              />
            </div>
            <div className="mt-5 rounded-control border border-app-warning/30 bg-app-warning/5 p-4 text-sm">
              <p className="font-semibold text-app-warning">{t(strings.exposure.expiredHeading)}</p>
              <p className="mt-1 text-app-muted-foreground">{t(strings.exposure.expiredDescription)}</p>
            </div>
            <div className="mt-6 flex flex-wrap justify-end gap-2">
              <Button variant="outline" onClick={() => setSelectedExpiredLease(null)} shape="square" size="lg">
                {t(strings.common.close)}
              </Button>
              <Button
                data-testid={selectors.exposure.reExposeButton}
                onClick={() => openReview(selectedExpiredLease.scenario)}
                shape="square"
                size="lg"
              >
                {t(strings.exposure.reExposeButton)}
              </Button>
            </div>
          </aside>
        </div>
      )}
    </>
  );
}
