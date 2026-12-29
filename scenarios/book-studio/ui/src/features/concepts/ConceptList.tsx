import { useMemo, useState } from "react";
import { Link } from "react-router-dom";

import { Button } from "@vrooli/react-component-library/Button/2";
import { SearchInput } from "@vrooli/react-component-library/SearchInput/1";
import { Skeleton } from "@vrooli/react-component-library/Skeleton/1";

import type { ConceptSummary } from "../../api/studio";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useConcepts } from "../../hooks/useStudioData";
import { useTranslation } from "../../i18n";
import { humanizeId, versionNumber } from "../../lib/bookFormat";
import { exampleGroups, matches } from "./exampleGroups";
import { BookPreview } from "./BookPreview";
import { ReviewStateLine } from "./ReviewStateLine";
import "./concepts.css";

export type ConceptListMode = "concepts" | "review" | "library";

interface ConceptListProps {
  mode: ConceptListMode;
  selectedKey?: string;
}

/**
 * The sidebar collection for Concepts and for Review. Both list the same
 * object and open the same detail view; they differ only in which concepts
 * they include and how they are ordered.
 */
export function ConceptList({ mode, selectedKey }: ConceptListProps) {
  const { t } = useTranslation();
  const concepts = useConcepts();
  const [query, setQuery] = useState("");
  const needle = query.trim().toLowerCase();

  const groups = useMemo(() => {
    const all = (concepts.data?.concepts ?? []).filter((concept) => matches(concept, needle));
    if (mode === "review") {
      const queue = all
        .filter((concept) => concept.review.state === "awaiting" || concept.review.state === "attention")
        .sort((a, b) => b.review.priority - a.review.priority || a.title.localeCompare(b.title));
      return [{ id: "queue", label: null, rows: queue, collapsed: false }];
    }
    const byTitle = (a: ConceptSummary, b: ConceptSummary) => a.title.localeCompare(b.title);
    if (mode === "library") {
      return exampleGroups(all, t(strings.concepts.groupEarlier));
    }
    return [
      { id: "proof", label: t(strings.concepts.groupInProof), rows: all.filter((c) => c.stage === "concept" && c.reviewable).sort(byTitle), collapsed: false },
      { id: "books", label: t(strings.concepts.groupOnShelf), rows: all.filter((c) => c.stage === "book").sort(byTitle), collapsed: false },
      { id: "earlier", label: t(strings.concepts.groupEarlier), rows: all.filter((c) => c.stage === "concept" && !c.reviewable).sort(byTitle), collapsed: true },
    ].filter((group) => group.rows.length > 0);
  }, [concepts.data, mode, needle, t]);

  const total = groups.reduce((sum, group) => sum + group.rows.length, 0);

  return (
    <div className="concept-list" data-testid={selectors.concepts.list} data-mode={mode}>
      <div className="concept-list-search">
        <SearchInput
          appearance="toolbar"
          size="md"
          shape="rounded"
          label={t(mode === "library" ? strings.concepts.searchExamples : strings.concepts.searchLabel)}
          labelVisibility="hidden"
          placeholder={t(mode === "review" ? strings.concepts.searchReview : mode === "library" ? strings.concepts.searchExamples : strings.concepts.searchConcepts)}
          value={query}
          onValueChange={setQuery}
        />
      </div>
      <div className="concept-list-scroll">
        {concepts.isPending && (
          <div className="concept-list-loading" role="status" aria-label={t(strings.concepts.loading)}>
            {[0, 1, 2, 3, 4].map((row) => <Skeleton key={row} className="concept-row-skeleton" />)}
          </div>
        )}
        {concepts.isError && (
          <div className="concept-list-empty" role="alert">
            <p>{t(strings.concepts.loadError)}</p>
            <Button shape="square" variant="secondary" size="sm" onClick={() => { void concepts.refetch(); }}>{t(strings.studio.retry)}</Button>
          </div>
        )}
        {concepts.isSuccess && total === 0 && (
          <div className="concept-list-empty" role="status">
            <p className="concept-list-empty-title">
              {needle ? t(strings.concepts.noMatches) : t(mode === "review" ? strings.concepts.reviewEmptyTitle : strings.concepts.emptyTitle)}
            </p>
            {!needle && <p className="studio-muted">{t(mode === "review" ? strings.concepts.reviewEmptyBody : strings.concepts.emptyBody)}</p>}
          </div>
        )}
        {groups.map((group) => {
          const holdsSelection = group.rows.some((concept) => concept.key === selectedKey);
          const rows = (
            <ul className="concept-rows">
              {group.rows.map((concept) => (
                <li key={concept.key}>
                  <ConceptRow concept={concept} mode={mode} selected={concept.key === selectedKey} />
                </li>
              ))}
            </ul>
          );
          if (group.label === null) return <div key={group.id}>{rows}</div>;
          if (group.collapsed) {
            return (
              <details key={group.id} className="concept-group" open={holdsSelection || Boolean(needle)}>
                <summary className="concept-group-label">{group.label}<span className="studio-tab-count">{group.rows.length}</span></summary>
                {rows}
              </details>
            );
          }
          return (
            <section key={group.id} className="concept-group" aria-label={group.label}>
              <h2 className="concept-group-label">{group.label}<span className="studio-tab-count">{group.rows.length}</span></h2>
              {rows}
            </section>
          );
        })}
      </div>
    </div>
  );
}

function ConceptRow({ concept, mode, selected }: { concept: ConceptSummary; mode: ConceptListMode; selected: boolean }) {
  const { t } = useTranslation();
  const meta = [
    mode !== "library" && humanizeId(concept.book_type ?? concept.template_id),
    concept.featured_version ? t(strings.concepts.versionShort, { version: versionNumber(concept.featured_version) }) : null,
    concept.version_count > 1 ? t(strings.concepts.versionCount, { count: concept.version_count }) : null,
  ].filter(Boolean).join(" · ");
  // The state line already says a review was requested; show the reason that adds something.
  const reasons = concept.review.requested ? concept.review.reasons.slice(1) : concept.review.reasons;
  const reason = mode === "review" ? reasons[0] : undefined;

  return (
    <Link
      to={`/${mode}/${concept.key}`}
      className="concept-row"
      aria-current={selected ? "page" : undefined}
      data-testid={selectors.concepts.row}
    >
      <span className="concept-row-cover">
        <BookPreview title={concept.title} thumbnail={concept.thumbnail} editionId={concept.featured_edition_id} />
      </span>
      <span className="concept-row-copy">
        <span className="concept-row-title">{concept.title}</span>
        {meta && <span className="concept-row-meta">{meta}</span>}
        <ReviewStateLine concept={concept} />
        {reason && <span className="concept-row-reason">{reason}</span>}
      </span>
    </Link>
  );
}
