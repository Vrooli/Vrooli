import { PageHeader } from "@vrooli/react-component-library/PageHeader/2";

import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { ProofLibrary } from "../features/proofs/ProofLibrary";
import { useTranslation } from "../i18n";

export function ProofsPage() {
  const { t } = useTranslation();
  return (
    <section data-testid={selectors.pages.proofs} aria-labelledby="proofs-heading" className="flex min-w-0 flex-col gap-space-md">
      <PageHeader
        headingId="proofs-heading"
        title={t(strings.pages.proofs.title)}
        description={t(strings.pages.proofs.description)}
        testId={selectors.pages.proofsHeader}
      />
      <ProofLibrary />
    </section>
  );
}
