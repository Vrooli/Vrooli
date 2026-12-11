import { PageHeader } from "@vrooli/react-component-library/PageHeader/2";

import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { ReviewWorkspace } from "../features/review/ReviewWorkspace";
import { useTranslation } from "../i18n";

export function DashboardPage() {
  const { t } = useTranslation();

  return (
    <section data-testid={selectors.pages.dashboard} aria-labelledby="dashboard-heading" className="flex min-w-0 flex-col gap-space-md">
      <PageHeader
        headingId="dashboard-heading"
        title={t(strings.pages.review.title)}
        testId={selectors.pages.dashboardHeader}
      />
      <ReviewWorkspace />
    </section>
  );
}
