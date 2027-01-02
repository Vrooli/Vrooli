import { useState } from "react";
import { Link } from "react-router-dom";

import { SearchInput } from "@vrooli/react-component-library/SearchInput/1";

import { Collections } from "../../Studio";
import { exampleGroups, matches } from "./exampleGroups";

import type { ConceptSummary } from "../../api/studio";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useConcepts } from "../../hooks/useStudioData";
import { useTranslation } from "../../i18n";
import { humanizeId } from "../../lib/bookFormat";
import type { ConceptListMode } from "./ConceptList";
import { BookPreview } from "./BookPreview";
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
  const [query, setQuery] = useState("");
  const needle = query.trim().toLowerCase();
  const rows: ConceptSummary[] = mode === "review"
    ? all.filter((concept) => concept.review.state === "awaiting" || concept.review.state === "attention")
        .sort((a, b) => b.review.priority - a.review.priority || a.title.localeCompare(b.title))
    : mode === "library"
      ? all.filter((concept) => concept.stage === "showcase" && matches(concept, needle))
      : all.filter((concept) => concept.stage !== "showcase" && concept.reviewable)
          .sort((a, b) => a.title.localeCompare(b.title));
  const counts = concepts.data?.counts;

  const notice = (
    <>
      {concepts.isError && <p className="studio-notice" data-tone="error" role="alert">{t(strings.concepts.loadError)}</p>}
      {concepts.isSuccess && rows.length === 0 && (
        <p className="studio-muted">{t(needle ? strings.concepts.noMatches : mode === "review" ? strings.concepts.reviewEmptyBody : strings.concepts.emptyBody)}</p>
      )}
    </>
  );

  return (
    <div className="studio-page wall" data-testid={selectors.concepts.wall}>
      <header className="concept-head">
        {counts && mode !== "library" && (
          <p className="slug">
            {mode === "review"
              ? <><span>{t(strings.concepts.countAwaiting, { count: counts.awaiting })}</span><span>{t(strings.concepts.countAttention, { count: counts.attention })}</span></>
              : <><span>{t(strings.concepts.countConcepts, { count: counts.concepts })}</span><span>{t(strings.concepts.countBooks, { count: counts.books })}</span></>}
          </p>
        )}
        <div className="concept-head-row">
          <h1 className="concept-title">{t(mode === "library" ? strings.studio.sections.library : mode === "review" ? strings.concepts.reviewTitle : strings.concepts.title)}</h1>
          {mode === "review" && <Link className="studio-text-link" to="/review/ledger">{t(strings.feedback.openLedger)}</Link>}
        </div>
        <p className="concept-subtitle">{t(mode === "library" ? strings.concepts.librarySubtitle : mode === "review" ? strings.concepts.reviewSubtitle : strings.concepts.subtitle)}</p>
      </header>
      {mode === "library" ? (
        <Collections>
          <div className="example-search">
            <SearchInput label={t(strings.concepts.searchExamples)} placeholder={t(strings.concepts.searchExamples)}
              labelVisibility="hidden" value={query} onValueChange={setQuery} />
          </div>
          {notice}
          {exampleGroups(rows, t(strings.concepts.groupEarlier)).map((group) => (
            <section key={group.id} className="example-group">
              <h2>{group.label}<span className="studio-tab-count">{group.rows.length}</span></h2>
              <CoverGrid rows={group.rows} mode={mode} />
            </section>
          ))}
        </Collections>
      ) : <>{notice}<CoverGrid rows={rows} mode={mode} /></>}
    </div>
  );
}

function CoverGrid({ rows, mode }: { rows: ConceptSummary[]; mode: ConceptListMode }) {
  const { t } = useTranslation();
  return (
    <ul className="wall-grid">
      {rows.map((concept) => (
        <li key={concept.key}>
          <Link className="wall-item" to={`/${mode}/${concept.key}`}>
            <BookPreview title={concept.title} thumbnail={concept.thumbnail} editionId={concept.preview_edition_id ?? concept.featured_edition_id} />
            <span className="wall-title">{concept.title}</span>
            {mode !== "library" && <span className="concept-row-meta">{concept.stage === "showcase" && mode === "review" && t(strings.concepts.library) + " · "}{humanizeId(concept.book_type ?? concept.template_id)}</span>}
            {mode === "library" ? <span className="concept-row-meta">{concept.subtitle}</span> : <ReviewStateLine concept={concept} />}
          </Link>
        </li>
      ))}
    </ul>
  );
}
