import type { Assessor, ConceptVersion } from "../../api/studio";

/** What an aspect scored on an earlier version of the same book, and who scored it. */
export interface ReferenceRating {
  value: number;
  assessor: Assessor;
  /** The version that was scored, as stored ("0.3.0-generated-proof"), or null when it has none. */
  version: string | null;
}

/**
 * The score each aspect carries from the nearest earlier version that has one,
 * so a new score is given in relation to something. Versions arrive newest
 * first. Only versions of the same kind of book count: a board book is not
 * scored against the picture book it was made from.
 */
export function referenceRatings(versions: readonly ConceptVersion[], editionId: string): Record<string, ReferenceRating> {
  const index = versions.findIndex((version) => version.edition_id === editionId);
  const current = versions[index];
  if (!current) return {};
  const reference: Record<string, ReferenceRating> = {};
  for (const earlier of versions.slice(index + 1)) {
    if (earlier.book_type !== current.book_type) continue;
    for (const [aspect, rating] of Object.entries(earlier.ratings ?? {})) {
      reference[aspect] ??= { value: rating.value, assessor: rating.assessor, version: earlier.version };
    }
  }
  return reference;
}
