import type { ExposureAdmin } from "./useExposureAdmin";
import { Button } from "@vrooli/react-component-library/Button/2";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { Code, ConnectError } from "@connectrpc/connect";
import type { TFunction } from "i18next";
import { Input } from "@vrooli/react-component-library/Input/1";
import { StatusBadge } from "@vrooli/react-component-library/StatusBadge/1";
import { formatDate } from "../../i18n/format";
import { errorMessage } from "../../lib/errorMessage";
import { ApiError } from "../../api/client";
import { Select } from "@vrooli/react-component-library/Select/2";
import { Checkbox } from "@vrooli/react-component-library/Checkbox/1";
import { ReviewField } from "./ReviewField";
import { hostnameFor } from "./labels";
function provisioningRemediation(error: unknown, t: TFunction): string {
  const code = error instanceof ConnectError ? error.code : error instanceof ApiError ? error.code : "";
  if (code === Code.FailedPrecondition || code === "failed_precondition")
    return t(strings.exposure.provisioningRemediationPrecondition);
  if (
    code === Code.PermissionDenied ||
    code === Code.Unauthenticated ||
    code === "permission_denied" ||
    code === "unauthenticated"
  )
    return t(strings.exposure.provisioningRemediationPermission);
  if (
    code === Code.Unavailable ||
    code === Code.DeadlineExceeded ||
    code === "unavailable" ||
    code === "deadline_exceeded"
  )
    return t(strings.exposure.provisioningRemediationUnavailable);
  return t(strings.exposure.provisioningRemediationUnknown);
}
export function ExposureReview({
  scenario,
  selectedRoute,
  reviewRef,
  setReviewOpen,
  accessStatus,
  policyAcknowledged,
  setPolicyAcknowledged,
  exposeMutation,
  duration,
  setDuration,
  customHours,
  setCustomHours,
}: ExposureAdmin["exposureReview"]) {
  const { t } = useTranslation();
  const selectedAccessHost = selectedRoute
    ? accessStatus?.hosts.find((host) => host.host === hostnameFor(selectedRoute.publicUrl))
    : undefined;
  const durationSeconds = duration === "custom" ? Math.round(Number(customHours) * 60 * 60) : Number(duration);
  const durationValid =
    Number.isInteger(durationSeconds) && durationSeconds >= 60 * 60 && durationSeconds <= 168 * 60 * 60;
  const projectedExpiry = durationValid
    ? formatDate(new Date(Date.now() + durationSeconds * 1000), { dateStyle: "medium", timeStyle: "short" })
    : t(strings.exposure.healthUnknown);
  return (
    <div
      className="fixed inset-0 z-50 flex items-end justify-center bg-slate-950/60 p-0 backdrop-blur-sm sm:items-center sm:p-6"
      role="presentation"
    >
      <section
        ref={reviewRef}
        data-testid={selectors.exposure.reviewDialog}
        role="dialog"
        aria-modal="true"
        aria-labelledby="exposure-review-title"
        className="max-h-[95dvh] w-full max-w-2xl overflow-y-auto rounded-t-[1.25rem] border border-app-border bg-app-surface p-5 shadow-2xl sm:rounded-[1.25rem] sm:p-7"
      >
        <div className="flex items-start justify-between gap-4">
          <div>
            <p className="text-xs font-semibold uppercase tracking-[0.18em] text-app-primary">
              {t(strings.exposure.reviewTitle)}
            </p>
            <h2 id="exposure-review-title" className="mt-1 text-2xl font-semibold">
              {scenario.trim()}
            </h2>
            <p className="mt-2 text-sm text-app-muted-foreground">{t(strings.exposure.reviewDescription)}</p>
          </div>
          <Button
            type="button"
            aria-label={t(strings.common.close)}
            onClick={() => setReviewOpen(false)}
            className="touch-target rounded-full text-2xl text-app-muted-foreground hover:bg-app-surface-muted"
          >
            ×
          </Button>
        </div>
        <div className="mt-6 grid gap-3 sm:grid-cols-2">
          <ReviewField
            label={t(strings.exposure.targetLabel)}
            value={selectedRoute?.scenario || scenario.trim()}
          />
          <ReviewField
            label={t(strings.exposure.hostnameLabel)}
            value={selectedRoute ? hostnameFor(selectedRoute.publicUrl) : t(strings.exposure.healthUnknown)}
          />
          <ReviewField
            label={t(strings.exposure.colPort)}
            value={selectedRoute ? String(selectedRoute.localPort) : t(strings.exposure.healthUnknown)}
          />
          <ReviewField
            label={t(strings.exposure.routeLabel)}
            value={selectedRoute?.healthPath || t(strings.exposure.healthUnknown)}
          />
          <ReviewField
            label={t(strings.exposure.colUrl)}
            value={selectedRoute?.publicUrl || t(strings.exposure.healthUnknown)}
          />
          <ReviewField
            label={t(strings.exposure.colTier)}
            value={selectedRoute ? t(strings.exposure.tier.leased) : t(strings.exposure.healthUnknown)}
          />
          <label className="rounded-control border border-app-border bg-app-surface-muted p-3 text-sm">
            <span className="block text-xs font-semibold uppercase tracking-wide text-app-muted-foreground">
              {t(strings.exposure.colLease)}
            </span>
            <Select
              options={[
                { value: "3600", label: t(strings.exposure.durationHour) },
                { value: "86400", label: t(strings.exposure.durationDay) },
                { value: "604800", label: t(strings.exposure.durationWeek) },
                { value: "custom", label: t(strings.exposure.durationCustom) },
              ]}
              data-testid={selectors.exposure.durationSelect}
              value={duration}
              onValueChange={(selectedValue) => setDuration(selectedValue)}
              className="mt-2 w-full bg-transparent font-semibold text-app-foreground"
            ></Select>
            {duration === "custom" ? (
              <>
                <span className="mt-2 block text-xs text-app-muted-foreground">
                  {t(strings.exposure.durationCustomHelp)}
                </span>
                <Input
                  data-testid={selectors.exposure.customDurationInput}
                  type="number"
                  min="1"
                  max="168"
                  step="1"
                  value={customHours}
                  onChange={(event) => setCustomHours(event.target.value)}
                  placeholder={t(strings.exposure.durationCustomPlaceholder)}
                  className="mt-2 min-h-11 w-full rounded-control border border-app-border bg-app-surface px-3 text-app-foreground"
                  aria-label={t(strings.exposure.durationCustomHours)}
                />
              </>
            ) : null}
          </label>
          <ReviewField label={t(strings.exposure.projectedExpiry)} value={projectedExpiry} />
        </div>
        <div className="mt-4 rounded-control border border-app-primary/30 bg-app-primary/5 p-4 text-sm">
          <p className="font-semibold">{t(strings.exposure.authLabel)}</p>
          <p className="mt-1 font-medium text-app-foreground">
            {!accessStatus
              ? t(strings.exposure.authUnavailable)
              : selectedAccessHost?.effectiveBypass
                ? t(strings.config.publicExposureOn)
                : t(strings.exposure.authProtected)}
          </p>
          <p className="mt-2 text-app-muted-foreground">{t(strings.config.publicExposureBody)}</p>
          <Checkbox
            className="mt-4 flex cursor-pointer items-start gap-3 rounded-control border border-app-primary/20 bg-app-surface/70 p-3"
            label={
              <>
                <span className="text-sm font-medium">{t(strings.exposure.policyAcknowledgement)}</span>
              </>
            }
            data-testid={selectors.exposure.policyAcknowledgement}
            checked={policyAcknowledged}
            onChange={(event) => setPolicyAcknowledged(event.target.checked)}
          />
        </div>
        <div className="mt-4 rounded-control border border-app-border bg-app-surface-muted/60 p-4">
          <p className="text-xs font-semibold uppercase tracking-[0.16em] text-app-muted-foreground">
            {t(strings.exposure.verificationHeading)}
          </p>
          <div className="mt-3 grid gap-2 sm:grid-cols-2">
            {[
              strings.exposure.verificationLocal,
              strings.exposure.verificationTunnel,
              strings.exposure.verificationPublic,
              strings.exposure.verificationPolicy,
            ].map((label) => (
              <div
                key={label}
                className="flex flex-wrap items-center justify-between gap-2 rounded-control border border-app-border bg-app-surface p-3 text-sm"
              >
                <span>{t(label)}</span>
                <StatusBadge tone="neutral">{t(strings.exposure.verificationPending)}</StatusBadge>
              </div>
            ))}
          </div>
          <p className="mt-3 text-xs text-app-muted-foreground">{t(strings.exposure.verificationHint)}</p>
        </div>
        {exposeMutation.isPending ? (
          <div
            className="mt-4 rounded-control border border-app-primary/30 bg-app-primary/5 p-4"
            role="status"
            aria-live="polite"
          >
            <p className="text-sm font-semibold text-app-primary">{t(strings.exposure.provisioningTitle)}</p>
            <div className="mt-3 grid gap-2 sm:grid-cols-2">
              <div className="rounded-control border border-app-primary/30 bg-app-surface p-3 text-sm">
                <span className="block font-medium">{t(strings.exposure.provisioningStageRequest)}</span>
                <span className="mt-1 block text-xs text-app-primary">
                  {t(strings.exposure.provisioningInProgress)}
                </span>
              </div>
              <div className="rounded-control border border-app-border bg-app-surface p-3 text-sm">
                <span className="block font-medium">{t(strings.exposure.provisioningStageVerification)}</span>
                <span className="mt-1 block text-xs text-app-muted-foreground">
                  {t(strings.exposure.provisioningPending)}
                </span>
              </div>
            </div>
          </div>
        ) : null}
        {exposeMutation.error ? (
          <div
            data-testid={selectors.exposure.exposeError}
            className="mt-4 rounded-control border border-app-danger/30 bg-app-danger/5 p-4"
            role="alert"
          >
            <p className="text-sm font-semibold text-app-danger">{t(strings.exposure.provisioningFailure)}</p>
            <p className="mt-1 text-sm text-app-danger">{errorMessage(exposeMutation.error, t)}</p>
            <p className="mt-2 text-xs text-app-muted-foreground">
              {provisioningRemediation(exposeMutation.error, t)}
            </p>
          </div>
        ) : null}
        <div className="mt-6 flex flex-col-reverse justify-end gap-2 sm:flex-row">
          <Button
            variant="outline"
            data-testid={selectors.exposure.cancelExposeButton}
            onClick={() => setReviewOpen(false)}
            shape="square"
            size="lg"
          >
            {t(strings.common.close)}
          </Button>
          <Button
            data-testid={selectors.exposure.confirmExposeButton}
            disabled={exposeMutation.isPending || !durationValid || !policyAcknowledged}
            onClick={() =>
              exposeMutation.mutate({ scenario: scenario.trim(), ttlSeconds: BigInt(durationSeconds) })
            }
            shape="square"
            size="lg"
          >
            {exposeMutation.isPending
              ? t(strings.common.loading)
              : exposeMutation.error
                ? t(strings.exposure.provisioningRetry)
                : t(strings.exposure.exposeButton)}
          </Button>
        </div>
      </section>
    </div>
  );
}
