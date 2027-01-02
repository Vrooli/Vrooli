import { OVERALL_ASPECT, type Assessor, type Finding, type Flag } from "../../api/studio";

export interface AspectScore {
  /** `overall` or a facet id. */
  id: string;
  /** The operator's newest score out of ten, else an AI's newest, or null when never rated. */
  rating: number | null;
  /** Who gave that score. */
  assessor: Assessor | null;
  /** Open messages filed under this facet. */
  open: number;
  /** Open flags from other books' feedback on this facet. */
  flagged: number;
}

/**
 * Where one exact edition stands, aspect by aspect: the newest rating each
 * aspect was given (the operator's outranks an AI's), how many open messages are filed under it, and how many
 * flags other books' feedback raised on it. Only aspects with something to
 * say are returned, the overall rating first.
 */
export function scorecard(
  findings: readonly Finding[],
  flags: readonly Flag[],
  closedStatuses: ReadonlySet<string>,
  closedFlagStatuses: ReadonlySet<string>,
  /** A facet a message rated at or above this is filed under but is not open work (`auto_flag.clear_rating`). */
  clearRating: number | null = null,
): AspectScore[] {
  const scores = new Map<string, AspectScore>();
  const at = (id: string): AspectScore => {
    let score = scores.get(id);
    if (!score) { score = { id, rating: null, assessor: null, open: 0, flagged: 0 }; scores.set(id, score); }
    return score;
  };
  const oldestFirst = [...findings].sort((a, b) => a.created_at.localeCompare(b.created_at));
  for (const finding of oldestFirst) {
    const assessor = finding.assessor ?? "operator";
    for (const [aspect, value] of Object.entries(finding.ratings)) {
      const score = at(aspect);
      if (score.assessor === "operator" && assessor === "ai") continue;
      score.rating = value;
      score.assessor = assessor;
    }
    if (closedStatuses.has(finding.status)) continue;
    for (const facet of finding.facets) {
      const rated = finding.ratings[facet];
      if (clearRating !== null && rated !== undefined && rated >= clearRating) continue;
      at(facet).open += 1;
    }
  }
  for (const flag of flags) {
    if (closedFlagStatuses.has(flag.status)) continue;
    const facets = flag.finding_facets ?? (flag.finding_facet ? [flag.finding_facet] : []);
    for (const facet of facets) at(facet).flagged += 1;
  }
  const rows = [...scores.values()].filter((score) => score.rating !== null || score.open > 0 || score.flagged > 0);
  return rows.sort((a, b) => Number(b.id === OVERALL_ASPECT) - Number(a.id === OVERALL_ASPECT));
}
