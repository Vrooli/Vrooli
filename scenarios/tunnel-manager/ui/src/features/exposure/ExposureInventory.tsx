import { InventoryPage } from "../../components/ui/InventoryPage";
import { classificationFor, type ExposureAdmin } from "./useExposureAdmin";
import { Button } from "@vrooli/react-component-library/Button/2";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { Input } from "@vrooli/react-component-library/Input/1";
import { QueryState } from "../../components/ui/QueryState";
import {
  RouteInventoryTable,
  type RouteInventoryRow,
} from "../../components/ui/RouteInventoryTable";
import { Select } from "@vrooli/react-component-library/Select/2";
import { useMemo, useState } from "react";
import { PublicExposure } from "../../api/routes";
import { FailureClass } from "@vrooli/proto-types/tunnel-manager/v1/probes/probes_pb";

import { hostnameFor } from "./labels";
type TierFilter = "all" | "core" | "leased";
type HealthFilter = "all" | "healthy" | "attention" | "unknown";
type LeaseFilter = "all" | "active" | "none";
type PolicyFilter = "all" | "protected" | "public" | "unknown";
type ReadinessFilter = "all" | "ready" | "attention" | "unknown";
export function ExposureInventory({
  exposures,
  exposuresQuery,
  routes,
  accessStatus,
  classifications,
  classifyQuery,
  reconcileMutation,
  reconcileResult,
  actionError,
  leaseNotice,
  setSelectedExposure,
  setRevokeLeaseId,
  extendMutation,
  revokeMutation,
}: ExposureAdmin["exposureInventory"]) {
  const { t } = useTranslation();
  const [search, setSearch] = useState("");
  const [tierFilter, setTierFilter] = useState<TierFilter>("all");
  const [healthFilter, setHealthFilter] = useState<HealthFilter>("all");
  const [leaseFilter, setLeaseFilter] = useState<LeaseFilter>("all");
  const [policyFilter, setPolicyFilter] = useState<PolicyFilter>("all");
  const [readinessFilter, setReadinessFilter] =
    useState<ReadinessFilter>("all");
  const routeByScenario = useMemo(
    () => new Map(routes.map((route) => [route.scenario, route])),
    [routes],
  );
  const normalizedSearch = search.trim().toLowerCase();
  const filteredExposures = exposures.filter((exposure) => {
    const matchesTier = tierFilter === "all" || exposure.tier === tierFilter;
    if (!matchesTier) return false;
    const classification = classificationFor(exposure, classifications);
    const matchesHealth =
      healthFilter === "all" ||
      (healthFilter === "unknown" && !classification) ||
      (healthFilter === "healthy" &&
        classification?.classification === FailureClass.HEALTHY) ||
      (healthFilter === "attention" &&
        classification &&
        classification.classification !== FailureClass.HEALTHY);
    if (!matchesHealth) return false;
    const matchesLease =
      leaseFilter === "all" ||
      (leaseFilter === "active" && Boolean(exposure.lease)) ||
      (leaseFilter === "none" && !exposure.lease);
    if (!matchesLease) return false;
    const route = routeByScenario.get(exposure.scenario);
    const accessHost = route
      ? accessStatus?.hosts.find(
          (host) => host.host === hostnameFor(route.publicUrl),
        )
      : undefined;
    const policy = !route
      ? "unknown"
      : route.publicExposure === PublicExposure.ENABLED
        ? "public"
        : route.publicExposure === PublicExposure.DISABLED
          ? "protected"
          : !accessStatus
            ? "unknown"
            : accessHost?.effectiveBypass
              ? "public"
              : "protected";
    const readiness =
      !route || !classification
        ? "unknown"
        : route.enabled &&
            classification.classification === FailureClass.HEALTHY
          ? "ready"
          : "attention";
    if (policyFilter !== "all" && policy !== policyFilter) return false;
    if (readinessFilter !== "all" && readiness !== readinessFilter)
      return false;
    if (!normalizedSearch) return true;
    return [exposure.scenario, exposure.subdomain, exposure.publicUrl].some(
      (value) => value.toLowerCase().includes(normalizedSearch),
    );
  });
  const inventoryRows: RouteInventoryRow[] = filteredExposures.map(
    (exposure) => ({
      exposure,
      classification: classificationFor(exposure, classifications),
    }),
  );
  return (
    <>
      <div className="flex flex-col gap-3 ">
        <div className="grid min-w-0 flex-1 grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-3 [&_label]:min-w-0 [&_select]:max-w-full">
          <label className="flex flex-col gap-1 text-sm">
            <span className="font-medium">
              {t(strings.exposure.searchLabel)}
            </span>
            <Input
              data-testid={selectors.exposure.searchInput}
              className="min-h-11"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder={t(strings.exposure.searchPlaceholder)}
            />
          </label>
          <label className="flex flex-col gap-1 text-sm">
            <span className="font-medium">
              {t(strings.exposure.tierFilterLabel)}
            </span>
            <Select
              options={[
                { value: "all", label: t(strings.exposure.tierFilterAll) },
                { value: "core", label: t(strings.exposure.tierFilterCore) },
                {
                  value: "leased",
                  label: t(strings.exposure.tierFilterLeased),
                },
              ]}
              data-testid={selectors.exposure.tierFilter}
              value={tierFilter}
              onValueChange={(selectedValue) =>
                setTierFilter(selectedValue as TierFilter)
              }
              className="h-11 rounded-control border border-app-border bg-app-surface px-3 text-sm text-app-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-app-primary/50"
            ></Select>
          </label>
          <label className="flex flex-col gap-1 text-sm">
            <span className="font-medium">{t(strings.exposure.colHealth)}</span>
            <Select
              options={[
                { value: "all", label: t(strings.exposure.tierFilterAll) },
                { value: "healthy", label: t(strings.overview.readinessReady) },
                {
                  value: "attention",
                  label: t(strings.overview.readinessSetupRequired),
                },
                { value: "unknown", label: t(strings.exposure.healthUnknown) },
              ]}
              data-testid={selectors.exposure.healthFilter}
              value={healthFilter}
              onValueChange={(selectedValue) =>
                setHealthFilter(selectedValue as HealthFilter)
              }
              className="h-11 rounded-control border border-app-border bg-app-surface px-3 text-sm text-app-foreground"
            ></Select>
          </label>
          <label className="flex flex-col gap-1 text-sm">
            <span className="font-medium">{t(strings.exposure.colLease)}</span>
            <Select
              options={[
                { value: "all", label: t(strings.exposure.tierFilterAll) },
                {
                  value: "active",
                  label: t(strings.exposure.leaseActive, {
                    when: t(strings.common.never),
                  }),
                },
                { value: "none", label: t(strings.exposure.leaseNone) },
              ]}
              data-testid={selectors.exposure.leaseFilter}
              value={leaseFilter}
              onValueChange={(selectedValue) =>
                setLeaseFilter(selectedValue as LeaseFilter)
              }
              className="h-11 rounded-control border border-app-border bg-app-surface px-3 text-sm text-app-foreground"
            ></Select>
          </label>
          <label className="flex flex-col gap-1 text-sm">
            <span className="font-medium">
              {t(strings.exposure.policyFilterLabel)}
            </span>
            <Select
              options={[
                { value: "all", label: t(strings.exposure.policyFilterAll) },
                {
                  value: "protected",
                  label: t(strings.exposure.policyFilterProtected),
                },
                {
                  value: "public",
                  label: t(strings.exposure.policyFilterPublic),
                },
                {
                  value: "unknown",
                  label: t(strings.exposure.policyFilterUnknown),
                },
              ]}
              data-testid={selectors.exposure.policyFilter}
              value={policyFilter}
              onValueChange={(selectedValue) =>
                setPolicyFilter(selectedValue as PolicyFilter)
              }
              className="h-11 rounded-control border border-app-border bg-app-surface px-3 text-sm text-app-foreground"
            ></Select>
          </label>
          <label className="flex flex-col gap-1 text-sm">
            <span className="font-medium">
              {t(strings.exposure.readinessFilterLabel)}
            </span>
            <Select
              options={[
                { value: "all", label: t(strings.exposure.readinessFilterAll) },
                {
                  value: "ready",
                  label: t(strings.exposure.readinessFilterReady),
                },
                {
                  value: "attention",
                  label: t(strings.exposure.readinessFilterAttention),
                },
                {
                  value: "unknown",
                  label: t(strings.exposure.readinessFilterUnknown),
                },
              ]}
              data-testid={selectors.exposure.readinessFilter}
              value={readinessFilter}
              onValueChange={(selectedValue) =>
                setReadinessFilter(selectedValue as ReadinessFilter)
              }
              className="h-11 rounded-control border border-app-border bg-app-surface px-3 text-sm text-app-foreground"
            ></Select>
          </label>
        </div>
        <div className="flex flex-wrap gap-2">
          <Button
            variant="outline"
            data-testid={selectors.exposure.refreshButton}
            onClick={() => {
              void exposuresQuery.refetch();
              void classifyQuery.refetch();
            }}
            shape="square"
            size="lg"
          >
            {t(strings.common.refresh)}
          </Button>
          <Button
            data-testid={selectors.exposure.reconcileButton}
            disabled={reconcileMutation.isPending}
            onClick={() => reconcileMutation.mutate()}
            shape="square"
            size="lg"
          >
            {t(strings.exposure.reconcileButton)}
          </Button>
        </div>
      </div>

      {reconcileResult && (
        <p
          data-testid={selectors.exposure.reconcileResult}
          className="text-sm text-app-muted-foreground"
        >
          {t(strings.exposure.reconcileResult, {
            leases: reconcileResult.leasesReaped,
          })}
        </p>
      )}

      {actionError && (
        <p
          data-testid={selectors.exposure.actionError}
          role="alert"
          className="text-sm text-app-danger"
        >
          {t(strings.exposure.actionError)}
        </p>
      )}

      {leaseNotice ? (
        <p
          className="rounded-control border border-app-success/30 bg-app-success/5 p-3 text-sm text-app-success"
          role="status"
        >
          {leaseNotice.kind === "extend"
            ? t(strings.exposure.extendResult, {
                when: leaseNotice.when ?? t(strings.common.never),
              })
            : t(strings.exposure.revokeResult, {
                state: leaseNotice.state ?? "",
              })}
        </p>
      ) : null}

      {classifyQuery.error && (
        <div
          className="flex flex-wrap items-center justify-between gap-3 rounded-control border border-app-warning/30 bg-app-warning/5 p-3 text-sm"
          role="status"
        >
          <span className="text-app-warning">{t(strings.exposure.error)}</span>
          <Button
            variant="outline"
            onClick={() => void classifyQuery.refetch()}
            shape="square"
            size="lg"
          >
            {t(strings.common.refresh)}
          </Button>
        </div>
      )}

      <QueryState
        isLoading={exposuresQuery.isLoading}
        error={exposuresQuery.error}
        onRetry={() => void exposuresQuery.refetch()}
        isEmpty={exposures.length === 0 || filteredExposures.length === 0}
        loadingLabel={t(strings.exposure.loading)}
        errorLabel={t(strings.exposure.error)}
        emptyLabel={
          exposures.length === 0
            ? t(strings.exposure.empty)
            : t(strings.exposure.filteredEmpty)
        }
      >
        <InventoryPage
          rows={inventoryRows}
          key={JSON.stringify([
            normalizedSearch,
            tierFilter,
            healthFilter,
            leaseFilter,
            policyFilter,
            readinessFilter,
          ])}
        >
          {(visible) => (
            <RouteInventoryTable
              rows={visible}
              t={t}
              onSelect={setSelectedExposure}
              onExtend={(leaseId) => extendMutation.mutate(leaseId)}
              onRevoke={setRevokeLeaseId}
              extendPending={extendMutation.isPending}
              revokePending={revokeMutation.isPending}
            />
          )}
        </InventoryPage>
      </QueryState>
    </>
  );
}
