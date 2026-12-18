import type { TFunction } from "i18next";
import { strings } from "../../consts/strings";
import { QueryPartEvidence_Source, QueryPartEvidence_Status } from "@vrooli/proto-types/search-hub/v1/routing/routing_pb";
import type { ProviderResultGroup, QueryPartEvidence, QueryResponse, SearchHit, SearchHitReference } from "@vrooli/proto-types/search-hub/v1/routing/routing_pb";

// A position locates a candidate. Every supplied identity field must still agree.
export function resolveReference(data: QueryResponse, ref: SearchHitReference): SearchHit | undefined {
  let hit: SearchHit | undefined;
  if (ref.rankedIndex !== undefined) hit = data.ranked[ref.rankedIndex];
  else if (ref.groupIndex !== undefined && ref.hitIndex !== undefined) hit = data.groups[ref.groupIndex]?.hits[ref.hitIndex];
  if (!hit) return undefined;
  if (ref.hitId && ref.hitId !== hit.id) return undefined;
  if (ref.providerId && ref.providerId !== hit.providerId) return undefined;
  if (ref.type && ref.type !== hit.type) return undefined;
  if (ref.path && ref.path !== hit.path) return undefined;
  return hit;
}

export function sourceKey(hit: SearchHit) {
  const path = hit.path.trim().split("#", 1)[0];
  if (path) return `path:${path}`;
  if (hit.id) return `id:${hit.providerId}:${hit.type}:${hit.id}`;
  return `fallback:${hit.providerId}:${hit.title}:${hit.snippet}`;
}

export function partCoverage(part: QueryPartEvidence, groups: ProviderResultGroup[], t: TFunction) {
  const labels: Record<number, string> = {
    [QueryPartEvidence_Status.CANDIDATES_RETURNED]: t(strings.search.partCandidates),
    [QueryPartEvidence_Status.SEARCHED_EMPTY]: t(strings.search.partEmpty),
    [QueryPartEvidence_Status.PROVIDER_DEGRADED]: t(strings.search.partDegraded),
    [QueryPartEvidence_Status.NOT_ROUTED]: t(strings.search.partNotRouted),
  };
  const knownStatus = labels[part.status];
  const statusLabel = knownStatus
    || (part.status === QueryPartEvidence_Status.UNSPECIFIED
      ? t(strings.search.partStatusUnknown)
      : t(strings.search.partStatusUnknownValue, { status: part.status }));
  const details = [statusLabel];
  const source = part.source;
  if (source === QueryPartEvidence_Source.DERIVED_SEGMENT) {
    details.push(t(strings.search.derivedSegment));
  } else if (![QueryPartEvidence_Source.USER_QUERY, QueryPartEvidence_Source.UNSPECIFIED].includes(source)) {
    details.push(t(strings.search.partSourceUnknownValue, { source: part.source }));
  }
  if (part.degraded && part.status !== QueryPartEvidence_Status.PROVIDER_DEGRADED) details.push(t(strings.search.partCoverageDegraded));
  if (part.partial) details.push(t(strings.search.partCoveragePartial));
  const searchedProviderIds = part.searchedProviderIds;
  if (searchedProviderIds.length > 0) details.push(t(strings.search.searchedProviders, { providers: searchedProviderIds.join(", ") }));
  const searched = new Set(searchedProviderIds);
  const degradedProviders = groups
    .filter((group) => searched.has(group.providerId) && (group.degraded || group.degradations.length > 0))
    .slice(0, 2)
    .map((group) => `${group.providerId}: ${group.note || t(strings.search.notReported)}`);
  if (degradedProviders.length > 0) details.push(`${t(strings.search.partCoverageDegraded)} (${degradedProviders.join("; ")})`);
  const reason = partReason(part.reason, t);
  if (reason) details.push(reason);
  return details;
}

function partReason(reason: string, t: TFunction) {
  switch (reason) {
    case "ambiguous_provider_evidence": return t(strings.search.reasonAmbiguousOwners);
    case "no_live_state_owner": return t(strings.search.reasonNoLiveOwner);
    case "no_positive_provider_evidence": return t(strings.search.reasonNoPositive);
    case "ambiguous_lexical_boundary": return t(strings.search.reasonAmbiguousBoundary);
    default: return reason;
  }
}
