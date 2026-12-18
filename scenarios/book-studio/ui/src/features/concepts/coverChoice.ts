import type { ConceptDetail, ProofCover } from "../../api/studio";

export function coverLabel(cover: ProofCover): string {
  return cover.style_name ?? cover.style_id;
}

/**
 * A style's name for use inside a phrase such as "the … cover". Style names
 * in the library usually end in "Cover" already; saying it twice reads badly.
 */
export function coverStyleName(label: string): string {
  return label.replace(/\s+cover$/i, "") || label;
}

type PreferenceHolder = Pick<ConceptDetail, "preferred_cover">;

export function isPreferredCover(concept: PreferenceHolder, cover: ProofCover): boolean {
  const preferred = concept.preferred_cover;
  if (!preferred) return false;
  return preferred.style_id !== null ? cover.style_id === preferred.style_id : cover.slug === preferred.cover_slug;
}

/**
 * The cover a concept is represented by for one edition: the preferred one
 * when this edition has it, else the second direction, else the first. The
 * server applies the same rule to list thumbnails.
 */
export function representativeCover(concept: PreferenceHolder, covers: readonly ProofCover[]): ProofCover | undefined {
  const preferred = concept.preferred_cover;
  if (preferred) {
    const match = covers.find((cover) => preferred.style_id !== null && cover.style_id === preferred.style_id)
      ?? covers.find((cover) => cover.slug === preferred.cover_slug);
    if (match) return match;
  }
  return covers[1] ?? covers[0];
}
