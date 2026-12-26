import { PageHeader } from "@vrooli/react-component-library/PageHeader/2";

import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { HealthCard } from "../features/health/HealthCard";
import { SourceExportFlow } from "../features/source/SourceExportFlow";
import { useTranslation } from "../i18n";

/**
 * Home. The first thing an operator sees, and the one page the template
 * refuses to decide for you.
 *
 * The first surface answers the operator's source question: what is the
 * current readiness standing, and what action is safe next?
 */
export function DashboardPage() {
  const { t } = useTranslation();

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
        <div data-testid="source-readiness-summary" className="flex flex-col gap-space-sm rounded-panel border border-app-border bg-app-surface p-space-md">
          <div className="flex items-center justify-between gap-space-sm">
            <h2 className="text-lg font-semibold">Scenario and resource exports</h2>
            <span className="rounded-full bg-app-info/15 px-space-sm py-1 text-sm text-app-info">Source-ramp</span>
          </div>
          <p className="text-sm text-app-muted-foreground">Choose a canonical target below to inspect its dependency closure and create a verified source archive. Git Control Tower applies it to a destination only after you review and confirm.</p>
          <div className="grid gap-space-sm sm:grid-cols-3" aria-label="Source export gates">
            <div className="rounded-panel bg-app-surface-muted p-space-sm"><strong className="block">Closure</strong><span className="text-sm text-app-muted-foreground">Review included files</span></div>
            <div className="rounded-panel bg-app-surface-muted p-space-sm"><strong className="block">Export</strong><span className="text-sm text-app-muted-foreground">Deterministic archive</span></div>
            <div className="rounded-panel bg-app-surface-muted p-space-sm"><strong className="block">Destination</strong><span className="text-sm text-app-muted-foreground">Explicit confirmation</span></div>
          </div>
        </div>
      </div>
      <SourceExportFlow />
    </section>
  );
}
