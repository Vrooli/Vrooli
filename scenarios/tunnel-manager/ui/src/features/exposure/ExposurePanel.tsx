import { Button } from "@vrooli/react-component-library/Button/2";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { FailureClass } from "@vrooli/proto-types/tunnel-manager/v1/probes/probes_pb";
import { classificationFor, useExposureAdmin } from "./useExposureAdmin";
import { ExposureReview } from "./ExposureReview";
import { ExposureDetails } from "./ExposureDetails";
import { ExposureInventory } from "./ExposureInventory";
import { ExposureResult } from "./ExposureResult";
import { ExposureRequest } from "./ExposureRequest";
// The operator view keeps route inspection and explicit grant operations
// available independently of the guided remote access flow.
export function ExposurePanel() {
  const { t } = useTranslation();
  const admin = useExposureAdmin();
  const {
    experienceState,
    exposures,
    classifications,
    reviewOpen,
    revokeLeaseId,
    setRevokeLeaseId,
    revokeFocusRef,
    revokeMutation,
  } = admin;
  // Count enabled routes separately from the outside checks.
  const enabledRoutes = exposures.filter((exposure) => exposure.enabled);
  const coreCount = enabledRoutes.filter((exposure) => exposure.tier === "core").length;
  const leasedCount = enabledRoutes.filter((exposure) => exposure.tier === "leased").length;
  const unhealthyCount = exposures.filter((exposure) => {
    const classification = classificationFor(exposure, classifications);
    return classification && classification.classification !== FailureClass.HEALTHY;
  }).length;
  return (
    <section
      data-testid={selectors.exposure.panel}
      data-experience-surface="exposure-results"
      data-experience-state={experienceState}
      className="flex min-w-0 flex-col gap-6 [overflow-wrap:anywhere] [&_button]:max-w-full [&_button]:whitespace-normal"
    >
      <div
        data-testid={selectors.exposure.summary}
        className="grid grid-cols-2 gap-3 rounded-panel border border-app-border bg-app-surface p-4 sm:grid-cols-4"
      >
        <div className="col-span-2 sm:col-span-1">
          <p className="text-xs font-semibold uppercase text-app-muted-foreground">
            {t(strings.exposure.heading)}
          </p>
          <p className="mt-1 text-sm text-app-muted-foreground">
            {t(strings.exposure.summary, {
              total: enabledRoutes.length,
              core: coreCount,
              leased: leasedCount,
            })}
          </p>
        </div>
        <div>
          <p className="text-xs font-semibold uppercase text-app-muted-foreground">
            {t(strings.exposure.tier.core)}
          </p>
          <p data-testid={selectors.exposure.coreCount} className="mt-1 text-2xl font-semibold tabular-nums">
            {coreCount}
          </p>
        </div>
        <div>
          <p className="text-xs font-semibold uppercase text-app-muted-foreground">
            {t(strings.exposure.tier.leased)}
          </p>
          <p className="mt-1 text-2xl font-semibold tabular-nums">{leasedCount}</p>
        </div>
        <div>
          <p className="text-xs font-semibold uppercase text-app-muted-foreground">
            {t(strings.exposure.unhealthySummary, { count: unhealthyCount })}
          </p>
          <p data-testid={selectors.exposure.unhealthyCount} className="mt-1 text-2xl font-semibold tabular-nums">
            {unhealthyCount}
          </p>
        </div>
      </div>

      <ExposureRequest {...admin.exposureRequest} />
      <ExposureResult {...admin.exposureResult} />
      {reviewOpen && <ExposureReview {...admin.exposureReview} />}
      <ExposureInventory {...admin.exposureInventory} />
      <ExposureDetails {...admin.exposureDetails} />
      {revokeLeaseId && (
        <div
          className="fixed inset-0 z-[60] flex items-center justify-center bg-slate-950/60 p-6 backdrop-blur-sm"
          role="presentation"
        >
          <section
            role="alertdialog"
            aria-modal="true"
            aria-labelledby="revoke-title"
            className="max-h-[90dvh] w-full max-w-md overflow-y-auto rounded-[1.25rem] border border-app-border bg-app-surface p-6 shadow-2xl"
          >
            <h2 id="revoke-title" className="text-xl font-semibold">
              {t(strings.exposure.revokeButton)}
            </h2>
            <p className="mt-2 text-sm text-app-muted-foreground">
              {t(strings.exposure.revokeConfirmDescription)}
            </p>
            <div className="mt-6 flex flex-wrap justify-end gap-2">
              <Button
                ref={revokeFocusRef}
                variant="outline"
                onClick={() => setRevokeLeaseId(null)}
                shape="square"
                size="lg"
              >
                {t(strings.common.close)}
              </Button>
              <Button
                variant="outline"
                data-testid={selectors.exposure.revokeConfirmButton}
                className="border-app-danger text-app-danger hover:bg-app-danger/10"
                disabled={revokeMutation.isPending}
                onClick={() => {
                  revokeMutation.mutate(revokeLeaseId);
                  setRevokeLeaseId(null);
                }}
                shape="square"
                size="lg"
              >
                {t(strings.exposure.revokeButton)}
              </Button>
            </div>
          </section>
        </div>
      )}
    </section>
  );
}
