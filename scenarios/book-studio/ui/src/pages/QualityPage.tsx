import { PageHeader } from "@vrooli/react-component-library/PageHeader/2";

import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { QualityReview } from "../features/quality/QualityReview";
import { useTranslation } from "../i18n";

export function QualityPage() {
  const { t } = useTranslation();
  return (
    <section data-testid={selectors.pages.review} aria-labelledby="quality-heading" className="flex min-w-0 flex-col gap-space-md">
      <PageHeader
        headingId="quality-heading"
        title={t(strings.layout.nav.review)}
        description={t(strings.quality.snapshotNote)}
        testId={selectors.pages.reviewHeader}
      />
      <QualityReview />
    </section>
  );
}
