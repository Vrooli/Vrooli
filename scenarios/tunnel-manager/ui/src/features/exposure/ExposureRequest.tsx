import type { ExposureAdmin } from "./useExposureAdmin";
import { Button } from "@vrooli/react-component-library/Button/2";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { StatusBadge } from "@vrooli/react-component-library/StatusBadge/1";
import { Select } from "@vrooli/react-component-library/Select/2";
import { ReviewField } from "./ReviewField";
import { Tier } from "../../api/routes";
import { useState } from "react";
export function ExposureRequest({
  scenario,
  setScenario,
  routes,
  routesQuery,
  routeCatalogReady,
  selectedRoute,
  exposeMutation,
  expiredLeases,
  setSelectedExpiredLease,
  openReview,
}: ExposureAdmin["exposureRequest"]) {
  const { t } = useTranslation();
  const [showAllExpired, setShowAllExpired] = useState(false);
  return (
    <>
      <form
        data-testid={selectors.exposure.exposeForm}
        onSubmit={(event) => {
          event.preventDefault();
          if (selectedRoute) openReview(selectedRoute.scenario);
        }}
        className="flex flex-col gap-2 rounded-panel border border-app-border bg-app-surface p-4 sm:flex-row sm:items-end"
      >
        <label className="flex min-w-0 flex-1 flex-col gap-1 text-sm">
          <span className="font-medium">{t(strings.exposure.exposeHeading)}</span>
          <Select
            data-testid={selectors.exposure.exposeInput}
            value={scenario}
            onChange={(e) => setScenario(e.target.value)}
            aria-label={t(strings.exposure.exposeHeading)}
            aria-describedby="exposure-route-selection-hint"
            disabled={!routeCatalogReady}
            className="min-h-11 min-w-0 w-full max-w-full rounded-control border border-app-border bg-app-surface px-3 py-2 text-app-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-app-primary/50"
            options={[
              {
                value: "",
                label: routesQuery.isLoading
                  ? t(strings.exposure.routeCatalogLoading)
                  : t(strings.exposure.exposePlaceholder),
              },
              ...routes
                .filter((route) => route.scenario)
                .map((route) => ({
                  value: route.scenario,
                  label: `${route.scenario} · ${route.publicUrl}`,
                })),
            ]}
          />
          <span id="exposure-route-selection-hint" className="text-xs text-app-muted-foreground">
            {routesQuery.isLoading
              ? t(strings.exposure.routeCatalogLoading)
              : routesQuery.error
                ? t(strings.exposure.routeCatalogError)
                : scenario.trim() && !selectedRoute
                  ? t(strings.exposure.chooseKnownRoute)
                  : t(strings.exposure.reviewDescription)}
          </span>
          {routes.length > 0 ? (
            <div className="mt-2" aria-label={t(strings.exposure.knownRoutesLabel)}>
              <span className="text-xs font-semibold uppercase tracking-wide text-app-muted-foreground">
                {t(strings.exposure.knownRoutesLabel)}
              </span>
              <div className="mt-1 flex flex-wrap gap-1.5">
                {routes
                  .filter((route) => route.scenario)
                  .slice(0, 6)
                  .map((route) => (
                    <Button
                      key={route.scenario}
                      type="button"
                      onClick={() => setScenario(route.scenario)}
                      className={`min-h-11 max-w-full whitespace-normal rounded-pill border px-2.5 py-1 text-xs font-medium transition-colors ${route.scenario === scenario.trim() ? "border-app-primary bg-app-primary/10 text-app-primary" : "border-app-border bg-app-surface-muted text-app-muted-foreground hover:border-app-primary hover:text-app-primary"}`}
                    >
                      {route.scenario}
                    </Button>
                  ))}
              </div>
            </div>
          ) : null}
          {routesQuery.error ? (
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="self-start"
              onClick={() => void routesQuery.refetch()}
              shape="square"
            >
              {t(strings.common.refresh)}
            </Button>
          ) : null}
        </label>
        <Button
          type="submit"
          data-testid={selectors.exposure.exposeButton}
          disabled={exposeMutation.isPending || scenario.trim() === "" || !selectedRoute || !routeCatalogReady}
          shape="square"
          size="lg"
        >
          {t(strings.exposure.exposeButton)}
        </Button>
      </form>
      {scenario.trim() && selectedRoute ? (
        <div className="grid gap-3 rounded-panel border border-app-primary/25 bg-app-primary/5 p-4 sm:grid-cols-[minmax(0,1fr)_auto_auto] sm:items-center">
          <div className="min-w-0">
            <p className="text-xs font-semibold uppercase tracking-[0.16em] text-app-primary">
              {t(strings.exposure.exposeHeading)}
            </p>
            <p className="mt-1 truncate text-base font-semibold text-app-foreground">{selectedRoute.scenario}</p>
            <p className="mt-1 truncate text-sm text-app-muted-foreground">{selectedRoute.publicUrl}</p>
          </div>
          <ReviewField label={t(strings.exposure.colPort)} value={String(selectedRoute.localPort)} />
          <ReviewField
            label={t(strings.exposure.colTier)}
            value={t(selectedRoute.tier === Tier.CORE ? strings.exposure.tier.core : strings.exposure.tier.leased)}
          />
        </div>
      ) : null}
      {expiredLeases.length > 0 ? (
        <section
          data-testid={selectors.exposure.expiredPanel}
          className="rounded-panel border border-app-warning/30 bg-app-warning/5 p-4"
        >
          <div className="flex flex-wrap items-start justify-between gap-3">
            <div>
              <p className="text-xs font-semibold uppercase tracking-[0.16em] text-app-warning">
                {t(strings.exposure.expiredHeading)}
              </p>
              <p className="mt-1 text-sm text-app-muted-foreground">{t(strings.exposure.expiredDescription)}</p>
            </div>
            <StatusBadge tone="warning">{expiredLeases.length}</StatusBadge>
          </div>
          <div className="mt-3 grid gap-2 sm:grid-cols-2">
            {expiredLeases.slice(0, showAllExpired ? expiredLeases.length : 6).map((lease) => (
              <div
                key={lease.scenario}
                className="flex flex-wrap items-center justify-between gap-3 rounded-control border border-app-warning/20 bg-app-surface p-3"
              >
                <Button
                  type="button"
                  className="min-w-0 truncate text-left text-sm font-medium text-app-primary hover:underline"
                  onClick={() => setSelectedExpiredLease(lease)}
                >
                  {lease.scenario}
                </Button>
                <Button
                  variant="outline"
                  size="sm"
                  className="min-h-11"
                  data-testid={selectors.exposure.reExposeButton}
                  onClick={() => openReview(lease.scenario)}
                  shape="square"
                >
                  {t(strings.exposure.reExposeButton)}
                </Button>
              </div>
            ))}
          </div>
          {expiredLeases.length > 6 ? (
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="mt-3"
              onClick={() => setShowAllExpired((current) => !current)}
              shape="square"
            >
              {showAllExpired
                ? t(strings.exposure.showFewerExpired)
                : t(strings.exposure.showAllExpired, { count: expiredLeases.length })}
            </Button>
          ) : null}
        </section>
      ) : null}
    </>
  );
}
