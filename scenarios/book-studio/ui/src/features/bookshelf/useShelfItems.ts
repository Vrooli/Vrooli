import { useEffect, useMemo, useState } from "react";

import type { BookSummary, ConceptSummary, ShelfGrouping } from "../../api/studio";
import { coverSrc, humanizeId, pagePreviewSrc } from "../../lib/bookFormat";
import { depthForPages, type ShelfGroup, type ShelfItem } from "./shelfLayout";

/** One object standing on the shelf: a finished book, or a concept still in proof. */
export interface ShelfEntry extends ShelfItem {
  title: string;
  kind: "book" | "proof";
  href: string;
  cover: string | null;
  spine: string | null;
}

export const IN_PROOF_GROUP = "in-proof";
export const UNSORTED_GROUP = "unsorted";
const DEFAULT_ASPECT = 0.72;

function groupValue(book: BookSummary, grouping: ShelfGrouping): string | null {
  switch (grouping.field) {
    case "lifecycle": return book.lifecycle;
    case "book_type": return book.book_type;
    case "category": return book.category;
    case "completed_year": return book.completed_year === null ? null : String(book.completed_year);
    default: return null;
  }
}

/** A concept in proof has no lifecycle, category or completion year; it joins a type group, else its own. */
function proofGroupValue(concept: ConceptSummary, grouping: ShelfGrouping): string {
  return grouping.field === "book_type" && concept.book_type ? concept.book_type : IN_PROOF_GROUP;
}

/**
 * Cover proportions are not in the catalogue, so they are read from the
 * images once and remembered; the shelf lays out with a typical proportion
 * until each one is known.
 */
export function useCoverAspects(urls: readonly string[]): Record<string, number> {
  const [aspects, setAspects] = useState<Record<string, number>>({});
  const wanted = urls.join("\n");
  useEffect(() => {
    let cancelled = false;
    for (const url of wanted ? wanted.split("\n") : []) {
      const image = new Image();
      image.onload = () => {
        if (cancelled || image.naturalHeight === 0) return;
        const aspect = image.naturalWidth / image.naturalHeight;
        setAspects((current) => (current[url] === aspect ? current : { ...current, [url]: aspect }));
      };
      image.src = url;
    }
    return () => { cancelled = true; };
  }, [wanted]);
  return aspects;
}

interface ShelfLabels { inProof: string; unsorted: string }

export function useShelfItems(
  books: readonly BookSummary[],
  concepts: readonly ConceptSummary[],
  grouping: ShelfGrouping | undefined,
  includeProofs: boolean,
  labels: ShelfLabels,
): { entries: ShelfEntry[]; groups: ShelfGroup[] } {
  const drafts = useMemo(() => {
    if (!grouping) return [];
    const finished = books.map((book) => ({
      key: book.key,
      title: book.title,
      kind: "book" as const,
      href: `/bookshelf/${book.key}`,
      cover: coverSrc(book.cover) ?? pagePreviewSrc(book.edition_id),
      spine: book.cover?.palette?.accent ?? book.cover?.palette?.ink ?? null,
      group: groupValue(book, grouping) ?? UNSORTED_GROUP,
      depth: depthForPages(book.page_count),
    }));
    const onShelf = new Set(books.map((book) => book.key));
    const proofs = includeProofs
      ? concepts.filter((concept) => concept.stage === "concept" && concept.reviewable && !onShelf.has(concept.key)).map((concept) => ({
          key: concept.key,
          title: concept.title,
          kind: "proof" as const,
          href: `/concepts/${concept.key}`,
          cover: coverSrc(concept.thumbnail) ?? pagePreviewSrc(concept.featured_edition_id),
          spine: concept.thumbnail?.palette?.accent ?? concept.thumbnail?.palette?.ink ?? null,
          group: proofGroupValue(concept, grouping),
          depth: depthForPages(concept.page_count),
        }))
      : [];
    return [...finished, ...proofs].sort((a, b) => a.title.localeCompare(b.title));
  }, [books, concepts, grouping, includeProofs]);

  const aspects = useCoverAspects(useMemo(() => drafts.flatMap((draft) => (draft.cover ? [draft.cover] : [])), [drafts]));

  return useMemo(() => {
    const entries: ShelfEntry[] = drafts.map((draft) => ({ ...draft, aspect: (draft.cover ? aspects[draft.cover] : undefined) ?? DEFAULT_ASPECT }));
    if (!grouping) return { entries, groups: [] };
    const present = new Set(entries.map((entry) => entry.group));
    const known = (grouping.order ?? []).filter((id) => present.has(id));
    const extra = [...present].filter((id) => !known.includes(id) && id !== IN_PROOF_GROUP && id !== UNSORTED_GROUP).sort();
    const tail = [UNSORTED_GROUP, IN_PROOF_GROUP].filter((id) => present.has(id));
    const groups: ShelfGroup[] = [...known, ...extra, ...tail].map((id) => ({
      id,
      label: id === IN_PROOF_GROUP ? labels.inProof : id === UNSORTED_GROUP ? labels.unsorted : grouping.labels?.[id] ?? humanizeId(id),
    }));
    return { entries, groups };
  }, [drafts, aspects, grouping, labels.inProof, labels.unsorted]);
}
