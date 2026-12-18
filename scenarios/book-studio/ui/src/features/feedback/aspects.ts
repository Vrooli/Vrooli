import { OVERALL_ASPECT, type QualityConfig, type QualityOption, type Ratings } from "../../api/studio";

export interface Aspect { id: string; label: string }

const UNFILED = "other";

function shortLabel(option: QualityOption): string { return option.short_label ?? option.label; }

/** What can be rated: the book as a whole, then each facet the config names. */
export function ratingAspects(config: QualityConfig, overallFallback: string): Aspect[] {
  const overall = config.rating_aspects?.overall;
  return [
    { id: OVERALL_ASPECT, label: overall ? shortLabel(overall) : overallFallback },
    ...config.facets.filter((facet) => facet.id !== UNFILED).map((facet) => ({ id: facet.id, label: shortLabel(facet) })),
  ];
}

export function aspectLabel(aspects: readonly Aspect[], id: string): string {
  return aspects.find((aspect) => aspect.id === id)?.label ?? id;
}

/** Ratings in the order the aspects are listed, so every view reads them the same way. */
export function orderedRatings(aspects: readonly Aspect[], ratings: Ratings): { aspect: Aspect; value: number }[] {
  return aspects.flatMap((aspect) => {
    const value = ratings[aspect.id];
    return value === undefined ? [] : [{ aspect, value }];
  });
}

export function facetLabels(config: QualityConfig, ids: readonly string[]): string[] {
  return ids.map((id) => {
    const facet = config.facets.find((item) => item.id === id);
    return facet ? shortLabel(facet) : id;
  });
}
