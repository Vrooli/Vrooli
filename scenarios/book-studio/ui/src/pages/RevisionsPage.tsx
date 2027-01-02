import { ChevronLeft } from "lucide-react";
import { Link } from "react-router-dom";

import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { ConceptList } from "../features/concepts/ConceptList";
import { ReviewWorkspace } from "../features/review/ReviewWorkspace";
import { useTranslation } from "../i18n";
import { StudioFrame } from "../layout/StudioFrame";

/**
 * Page-anchored notes and revision builds for one exact edition. This is the
 * editing bench behind the concept view: a note pinned to a page becomes a
 * drafted, rebuilt and promoted edition.
 */
export function RevisionsPage() {
  const { t } = useTranslation();
  return (
    <div data-testid={selectors.pages.revisions} className="studio-route">
      <StudioFrame section={null} listLabel={t(strings.concepts.listLabel)} hasDetail list={<ConceptList mode="concepts" />}>
        <section className="studio-page" aria-labelledby="revisions-heading">
          <Link className="studio-back" to="/concepts"><ChevronLeft aria-hidden="true" />{t(strings.studio.sections.concepts)}</Link>
          <header className="concept-head">
            <h1 id="revisions-heading" className="concept-title">{t(strings.studio.revisionsTitle)}</h1>
            <p className="concept-subtitle">{t(strings.studio.revisionsSubtitle)}</p>
          </header>
          <ReviewWorkspace />
        </section>
      </StudioFrame>
    </div>
  );
}
