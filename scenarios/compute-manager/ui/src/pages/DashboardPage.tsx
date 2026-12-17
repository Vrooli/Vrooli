import { FindingDetail, FindingTarget, findingLabel, useOpenFindings } from "../components/ProviderFindings";
import { PageHeader } from "@vrooli/react-component-library/PageHeader/2";
import { useQuery } from "@tanstack/react-query";

import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { HealthCard } from "../components/HealthCard";
import { InventoryTable } from "../components/InventoryTable";
import { useTranslation } from "../i18n";
import { fetchInstances } from "../api/compute";

export function DashboardPage() {
  const { t } = useTranslation();
  const inventory = useQuery({ queryKey: ["instances"], queryFn: fetchInstances, retry: false, gcTime: 0 });
  const findings = useOpenFindings();
  return (
    <section data-testid={selectors.pages.dashboard} aria-labelledby="dashboard-heading" className="flex flex-col gap-space-md">
      <PageHeader
        headingId="dashboard-heading"
        title={t(strings.pages.dashboard.title)}
        description={t(strings.pages.dashboard.description)}
        testId={selectors.pages.dashboardHeader}
      />
      <div className="grid gap-space-sm lg:grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)]">
        <HealthCard />
        <InventoryTable instances={inventory.data?.instances ?? []} loading={inventory.isPending} error={inventory.isError ? t(strings.pages.dashboard.error) : undefined} />
        <div className="rounded-card border border-border bg-surface p-space-md">
          <h2 className="mt-space-lg text-lg font-semibold">{t(strings.pages.dashboard.openFindings)}</h2>
          {findings.isError ? <p role="alert">{t(strings.pages.findings.error)}</p> :
            findings.isPending ? <p role="status">{t(strings.pages.dashboard.loading)}</p> :
            findings.data.findings.length === 0 ? <p className="mt-space-sm text-muted">{t(strings.pages.dashboard.noFindings)}</p> : <ul className="mt-space-sm divide-y divide-border [overflow-wrap:anywhere]">
              {findings.data.findings.map((row) => <li key={row.id} className="grid gap-1 py-space-sm">
                <strong>{t(findingLabel(row.kind))}</strong>
                <FindingTarget row={row} />
                <FindingDetail row={row} />
              </li>)}
            </ul>}
        </div>
      </div>
    </section>
  );
}
