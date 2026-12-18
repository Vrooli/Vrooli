import { Link } from "react-router-dom";

import type { ConceptSummary } from "../../api/studio";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useConcepts } from "../../hooks/useStudioData";
import { useTranslation } from "../../i18n";
import { coverSrc, humanizeId, initialOf } from "../../lib/bookFormat";
import type { ConceptListMode } from "./ConceptList";
import { ReviewStateLine } from "./ReviewStateLine";
import "./concepts.css";

/**
 * What the working surface shows before a concept is chosen: every cover at
 * a size worth looking at. The sidebar is the index; this is the table the
 * proofs are laid out on.
 */
export function ConceptWall({ mode }: { mode: ConceptListMode }) {
  const { t } = useTranslation();
  const concepts = useConcepts();
  const all = concepts.data?.concepts ?? [];
  const rows: ConceptSummary[] = mode === "review"
    ? all.filter((concept) => concept.review.state === "awaiting" || concept.review.state === "attention")
        .sort((a, b) => b.review.priority - a.review.priority || a.title.localeCompare(b.title))
    : all.filter((concept) => concept.reviewable).sort((a, b) => a.title.localeCompare(b.title));
  const counts = concepts.data?.counts;

  return (
    <div className="studio-page wall" data-testid={selectors.concepts.wall}>
      <header className="concept-head">
        {counts && (
          <p className="slug">
            {mode === "review"
              ? <><span>{t(strings.concepts.countAwaiting, { count: counts.awaiting })}</span><span>{t(strings.concepts.countAttention, { count: counts.attention })}</span></>
              : <><span>{t(strings.concepts.countConcepts, { count: counts.concepts })}</span><span>{t(strings.concepts.countBooks, { count: counts.books })}</span></>}
          </p>
        )}
        <div className="concept-head-row">
          <h1 className="concept-title">{t(mode === "review" ? strings.concepts.reviewTitle : strings.concepts.title)}</h1>
          {mode === "review" && <Link className="studio-text-link" to="/review/ledger">{t(strings.feedback.openLedger)}</Link>}
        </div>
        <p className="concept-subtitle">{t(mode === "review" ? strings.concepts.reviewSubtitle : strings.concepts.subtitle)}</p>
      </header>
      {concepts.isError && <p className="studio-notice" data-tone="error" role="alert">{t(strings.concepts.loadError)}</p>}
      {concepts.isSuccess && rows.length === 0 && (
        <p className="studio-muted">{t(mode === "review" ? strings.concepts.reviewEmptyBody : strings.concepts.emptyBody)}</p>
      )}
      <ul className="wall-grid">
        {rows.map((concept) => {
          const src = coverSrc(concept.thumbnail);
          return (
            <li key={concept.key}>
              <Link className="wall-item" to={`/${mode}/${concept.key}`}>
                {src
                  ? <img className="cover-object" src={src} alt="" loading="lazy" decoding="async" />
                  : <span className="cover-blank" aria-hidden="true">{initialOf(concept.title)}</span>}
                <span className="wall-title">{concept.title}</span>
                <span className="concept-row-meta">{humanizeId(concept.book_type ?? concept.template_id)}</span>
                <ReviewStateLine concept={concept} />
              </Link>
            </li>
          );
        })}
      </ul>
    </div>
  );
}
