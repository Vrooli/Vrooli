import { useState } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { partCoverage, resolveReference, sourceKey } from "./evidence";
import type {
  CorrectionCandidate,
  ProviderResultGroup,
  QueryResponse,
  SearchHit,
} from "@vrooli/proto-types/search-hub/v1/routing/routing_pb";
import {
  CorrectionCandidate_StrengthBand,
  QueryPartEvidence_Source,
  QueryPartEvidence_Status,
  SearchHitReference_RetrievalSource,
} from "@vrooli/proto-types/search-hub/v1/routing/routing_pb";
import type { TFunction } from "i18next";

import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";

const visibleHitBudget = 4;

/** SearchResults keeps human views evidence-selected while the parent owns machine serialization. */
export function SearchResults({ data, query = "" }: { data: QueryResponse; query?: string }) {
  const { t } = useTranslation();
  const queryParts = data.queryParts;
  const correctionCandidates = data.correctionCandidates;
  const taskView = queryParts.length > 0;
  const correctionView = !taskView && correctionCandidates.length > 0;
  const directHit = !taskView && !correctionView ? exactEntityMatch(data, query) : undefined;
  const rankedView = !taskView && !correctionView && !directHit && data.reranked && data.ranked.length > 0;
  const heading = taskView
    ? t(strings.search.taskHeading)
    : correctionView
      ? t(strings.search.correctionHeading)
      : directHit
        ? t(strings.search.directHeading)
        : rankedView
          ? t(strings.search.rankedHeading)
          : t(strings.search.groupedHeading);

  return (
    <div data-testid={selectors.search.results} className="flex flex-col gap-4">
      <h2 className="text-sm font-semibold uppercase tracking-wide text-app-muted-foreground">{heading}</h2>
      <ResponseCoverage data={data} includeGroups={taskView || correctionView || Boolean(directHit) || rankedView} />
      {taskView || correctionView ? (
        <TaskEvidence data={data} corrections={correctionView} />
      ) : directHit ? (
        <LimitedHitList hits={directEntityHits(data, directHit)} groups={data.groups} />
      ) : rankedView ? (
        <LimitedHitList hits={data.ranked} groups={data.groups} />
      ) : (
        <GroupedResults groups={data.groups} />
      )}
    </div>
  );
}

function ResponseCoverage({ data, includeGroups }: { data: QueryResponse; includeGroups: boolean }) {
  const { t } = useTranslation();
  // Group-only failures still matter when ranking, task evidence or an
  // exact match has replaced the provider cards.
  const affected = data.groups.filter((group) => group.degraded || group.degradations.length > 0);
  const degradations = data.degradations.filter((item) =>
    item.fallbackActive || !affected.some((group) => group.providerId === item.providerId &&
      group.degradations.some((cause) => cause.reason === item.reason && cause.leg === item.leg && cause.detail === item.detail)),
  );
  const warnings = includeGroups ? affected : [];
  if (!data.degraded && !data.partial && degradations.length === 0 && warnings.length === 0) return null;
  return (
    <aside role="status" className="rounded border border-app-warning/40 bg-app-surface-muted p-2 text-sm">
      {data.degraded || data.partial ? (
        <p className="font-medium text-app-foreground">
          {data.partial ? t(strings.search.responsePartial, { pending: data.pendingProviders }) : t(strings.search.degraded)}
        </p>
      ) : null}
      {warnings.map((group) => (
        <p key={group.providerId} className="mt-1 text-xs [overflow-wrap:anywhere]">
          <bdi>{group.providerId}</bdi> · <span>{t(strings.search.providerCoverageDegraded, {
            note: group.note || group.degradations.map((item) => item.detail || item.reason).filter(Boolean).join(", ") || t(strings.search.notReported),
          })}</span>
        </p>
      ))}
      {degradations.slice(0, 3).map((item, index) => (
        <p key={`${item.component}-${item.providerId}-${index}`} className="mt-1 text-xs text-app-muted-foreground">
          {[item.component, item.providerId, item.reason, item.detail].filter(Boolean).join(": ")}
          {item.fallbackActive ? ` (${t(strings.search.fallbackActive)})` : ""}
        </p>
      ))}
    </aside>
  );
}

function GroupedResults({ groups }: { groups: ProviderResultGroup[] }) {
  const disclosure = useDisclosure(groups);
  const plan = limitedGroupedHits(groups, disclosure.limit);
  return (
    <div className="flex flex-col gap-4">
      {groups.map((group) => (
        <GroupBlock key={group.providerId} group={group} hits={plan.byProvider.get(group.providerId) ?? []} />
      ))}
      <Disclosure {...disclosure} count={plan.omitted} />
    </div>
  );
}

function GroupBlock({ group, hits }: { group: ProviderResultGroup; hits: SearchHit[] }) {
  const { t } = useTranslation();
  const degradations = group.degradations;
  const hasDegradation = group.degraded || degradations.length > 0;
  return (
    <section className="rounded-panel border border-app-border bg-app-surface p-3">
      <header className="mb-2 flex flex-wrap items-center gap-2 [overflow-wrap:anywhere]">
        <span className="font-medium">{group.providerId}</span>
        {hasDegradation ? (
          <span className="rounded-full border border-app-destructive/40 px-2 py-0.5 text-xs text-app-destructive">
            {t(strings.search.degraded)} ({group.count})
          </span>
        ) : (
          <span className="text-xs text-app-muted-foreground">({group.count})</span>
        )}
      </header>
      {hasDegradation && group.note ? <p className="mb-2 text-xs text-app-destructive">{group.note}</p> : null}
      {degradations.slice(0, 2).map((item, index) => (
        <p key={`${item.leg}-${index}`} className="mb-2 text-xs font-medium text-app-foreground">
          {[item.leg, item.reason, item.detail].filter(Boolean).join(": ")}
        </p>
      ))}
      {group.hits.length === 0 && group.count === 0 && !hasDegradation ? (
        <p className="text-xs text-app-muted-foreground">{t(strings.search.groupEmpty)}</p>
      ) : null}
      {hits.length > 0 && (
        <>
          {hits.every((hit) => hit.confidence?.weak) ? (
            <p className="mb-2 text-xs font-medium text-app-muted-foreground">{t(strings.search.noConfidentMatch)}</p>
          ) : null}
          <HitList hits={hits} />
        </>
      )}
    </section>
  );
}

function LimitedHitList({ hits, groups }: { hits: SearchHit[]; groups: ProviderResultGroup[] }) {
  const disclosure = useDisclosure(groups);
  const limited = uniqueLimited(hits, disclosure.limit);
  return (
    <>
      <HitList hits={limited.shown} />
      <Disclosure {...disclosure} count={limited.omitted} />
    </>
  );
}

function HitList({ hits }: { hits: SearchHit[] }) {
  return (
    <ol className="flex flex-col gap-2">
      {hits.map((hit, index) => (
        <li key={`${hit.providerId}-${hit.id}-${index}`}>
          <HitRow hit={hit} />
        </li>
      ))}
    </ol>
  );
}

function TaskEvidence({ data, corrections }: { data: QueryResponse; corrections: boolean }) {
  const { t } = useTranslation();
  const disclosure = useDisclosure(data);
  const plan = taskEvidencePlan(data, disclosure.limit);
  return (
    <div className="flex flex-col gap-3">
      {data.queryParts.map((part, index) => {
        const evidence = plan.parts[index];
        return (
          <section key={part.partId || index} className="rounded-panel border border-app-border p-3">
            <h3 className="font-medium">{part.label || part.partId || t(strings.search.partStatusUnknown)}</h3>
            <p className="mt-1 text-sm text-app-muted-foreground [overflow-wrap:anywhere]">{partCoverage(part, data.groups, t).join(" · ")}</p>
            {evidence?.hits.map(({ hit, alsoFoundForFullQuery, unknownRetrievalSources }, hitIndex) => (
              <div key={`${hit.providerId}-${hit.id}-${hitIndex}`}>
                <div className="flex items-start gap-2">
                  <bdi className="mt-1 text-xs font-medium text-app-muted-foreground">#{plan.ordinals.get(sourceKey(hit))}</bdi>
                  <div className="min-w-0 flex-1"><HitRow hit={hit} compact /></div>
                </div>
                {alsoFoundForFullQuery ? <p className="mt-1 text-xs text-app-muted-foreground">{t(strings.search.alsoFoundForFullQuery)}</p> : null}
                {unknownRetrievalSources.map((source) => (
                  <p key={source} className="mt-1 text-xs font-medium text-app-foreground">
                    {t(strings.search.unknownRetrievalSource, { source })}
                  </p>
                ))}
              </div>
            ))}
            {evidence?.duplicates.length ? (
              <p className="mt-2 text-xs text-app-muted-foreground">
                {t(strings.search.duplicateEvidence)} <bdi>{evidence.duplicates.map((value) => `#${value}`).join(", ")}</bdi>
                {evidence.duplicateAlsoFoundForFullQuery ? ` ${t(strings.search.duplicateAlsoFoundForFullQuery)}` : ""}
              </p>
            ) : null}
            {evidence?.duplicateUnknownRetrievalSources.map((source) => (
              <p key={source} className="mt-1 text-xs font-medium text-app-foreground">
                {t(strings.search.unknownRetrievalSource, { source })}
              </p>
            ))}
            {evidence?.omitted ? <p data-omitted-count={evidence.omitted} className="mt-2 text-xs text-app-muted-foreground">{t(strings.search.evidenceOmitted, { count: evidence.omitted })}</p> : null}
            {evidence?.missingReference ? <p className="mt-2 text-xs font-medium text-app-foreground">{t(strings.search.supportUnavailable)}</p> : null}
          </section>
        );
      })}
      {plan.corrections.length > 0 ? (
        <section aria-label={t(strings.search.possibleCorrections)} className="rounded-panel border border-app-border p-3">
          <h3 className="mb-2 font-medium">{t(strings.search.possibleCorrections)}</h3>
          <ul className="flex flex-col gap-2">
            {plan.corrections.map(({ candidate, hit, duplicate }, index) => (
              <li key={`${candidate.submittedValue}-${candidate.candidateValue}-${index}`} className="text-sm">
                <bdi className="me-2 text-xs text-app-muted-foreground">#{plan.ordinals.get(sourceKey(hit))}</bdi>
                <span>{candidate.submittedValue} → {candidate.candidateValue}</span>
                <span className="ms-2 text-xs font-medium text-app-foreground">
                  {t(strings.search.unverified)} · {correctionStrength(candidate, t)}
                </span>
                {duplicate ? (
                  <p className="mt-1 text-xs text-app-muted-foreground">{t(strings.search.duplicateEvidence)}</p>
                ) : (
                  <p className="mt-1 text-xs text-app-muted-foreground">{hit.title || hit.id} · {hit.providerId}</p>
                )}
              </li>
            ))}
          </ul>
        </section>
      ) : null}
      {plan.omittedCorrections > 0 ? (
        <p className="text-xs text-app-muted-foreground">{t(strings.search.omittedCorrections, { count: plan.omittedCorrections })}</p>
      ) : null}
      <Disclosure {...disclosure} count={plan.omittedHits} more={plan.moreCorrections} />
      {corrections && plan.corrections.length === 0 && plan.omittedCorrections === 0 ? (
        <p className="text-sm text-app-muted-foreground">{t(strings.search.noGroundedCorrections)}</p>
      ) : null}
    </div>
  );
}

function HitRow({ hit, compact = false }: { hit: SearchHit; compact?: boolean }) {
  const { t } = useTranslation();
  const title = hit.title.trim() || hit.id;
  const status = hit.metadata?.knowledge_status;
  const replacements = hit.metadata?.superseded_by;
  const successors = Array.isArray(replacements)
    ? replacements.filter((value): value is string => typeof value === "string" && Boolean(value.trim()))
    : [];
  const locations = hit.locations.map((location) => location.trim()).filter(Boolean);
  const provenancePath = locations[0] ?? (hit.path.trim() || hit.id);
  const confidenceText = confidenceLabel(hit);

  return (
    <div className={`rounded-md border border-app-border bg-app-surface-muted [overflow-wrap:anywhere] ${compact ? "mt-2 p-2" : "p-2"}`}>
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          <span className="font-medium">{title}</span>
          {hit.confidence?.weak ? (
            <span className="rounded-full border border-app-warning/40 px-2 py-0.5 text-xs font-medium text-app-foreground">{t(strings.search.weak)}</span>
          ) : null}
        </div>
        <span className="min-w-0 text-xs text-app-foreground">{confidenceText}</span>
      </div>
      {typeof status === "string" && status.trim() ? (
        <p className="mt-1 text-sm font-medium">{t(strings.search.documentStatus, { status })}</p>
      ) : null}
      {successors.length > 0 ? (
        <p className="mt-1 text-sm">{t(strings.search.replacedBy, { paths: successors.join(", ") })}</p>
      ) : null}
      {hit.metadata?.truncated === true ? <p className="mt-1 text-sm">{t(strings.search.partialFile)}</p> : null}
      {hit.snippet.trim() ? <p className="mt-1 line-clamp-2 text-sm text-app-foreground">{hit.snippet}</p> : null}
      <p className="mt-1 text-xs text-app-foreground">
        {t(strings.search.provenance, { group: hit.providerGroup || hit.providerId, path: provenancePath })}
      </p>
      {locations.length > 0 ? (
        <p className="mt-1 text-xs text-app-foreground">{t(strings.search.locations, { value: locationSummary(locations, t) })}</p>
      ) : null}
    </div>
  );

  function confidenceLabel(value: SearchHit) {
    const confidence = value.confidence;
    if (!confidence) return t(strings.search.confidenceUnknown);
    const regime = confidence.regime.trim();
    return t(confidence.weak ? strings.search.confidenceWeak : strings.search.confidenceStrong, { regime: regime ? `/${regime}` : "" });
  }
}

// Keep this selection aligned with the CLI through query-part-budget.json.
// A shared full-query candidate is a fallback for a part with no segment hit.
function taskHitBudget(data: QueryResponse) {
  const selected = new Set<string>();
  const parts = data.queryParts;
  if (parts.length < 2) return undefined;
  for (const part of parts) {
    let first: SearchHit | undefined;
    for (const ref of part.evidence) {
      const hit = resolveReference(data, ref);
      if (!hit) continue;
      first ??= hit;
      if (ref.retrievalSources.includes(SearchHitReference_RetrievalSource.DERIVED_SEGMENT)) {
        first = hit;
        break;
      }
    }
    if (first) selected.add(sourceKey(first));
    if (selected.size === visibleHitBudget) return selected;
  }
  for (const part of parts) {
    for (const ref of part.evidence) {
      const hit = resolveReference(data, ref);
      if (hit) selected.add(sourceKey(hit));
      if (selected.size === visibleHitBudget) return selected;
    }
  }
  return selected;
}

function taskEvidencePlan(data: QueryResponse, limit: number) {
  const ordinals = new Map<string, number>();
  if (limit !== visibleHitBudget) collectTaskEvidence(data, visibleHitBudget, ordinals);
  return collectTaskEvidence(data, limit, ordinals);
}

function collectTaskEvidence(data: QueryResponse, limit: number, ordinals: Map<string, number>) {
  const budget = limit === visibleHitBudget ? taskHitBudget(data) : undefined;
  const displayed = new Set<string>();
  const omittedHitKeys = new Set<string>();
  const add = (hit: SearchHit): "shown" | "duplicate" | "omitted" => {
    const key = sourceKey(hit);
    if (displayed.has(key)) return "duplicate";
    if (ordinals.size >= limit) {
      omittedHitKeys.add(key);
      return "omitted";
    }
    displayed.add(key);
    if (!ordinals.has(key)) ordinals.set(key, ordinals.size + 1);
    return "shown";
  };

  const parts = data.queryParts.map((part) => {
    const hits: { hit: SearchHit; alsoFoundForFullQuery: boolean; unknownRetrievalSources: number[] }[] = [];
    const omittedKeys = new Set<string>();
    const duplicates = new Set<number>();
    let duplicateAlsoFoundForFullQuery = false;
    const duplicateUnknownRetrievalSources = new Set<number>();
    let resolved = 0;
    for (const reference of part.evidence) {
      const hit = resolveReference(data, reference);
      if (!hit) continue;
      resolved++;
      const key = sourceKey(hit);
      if (budget && !budget.has(key)) {
        omittedKeys.add(key);
        omittedHitKeys.add(key);
        continue;
      }
      const result = add(hit);
      const alsoFoundForFullQuery = part.source === QueryPartEvidence_Source.DERIVED_SEGMENT
        && reference.retrievalSources.includes(SearchHitReference_RetrievalSource.USER_QUERY);
      const unknownRetrievalSources = [...new Set(reference.retrievalSources.filter((source) => ![
        SearchHitReference_RetrievalSource.UNSPECIFIED,
        SearchHitReference_RetrievalSource.USER_QUERY,
        SearchHitReference_RetrievalSource.DERIVED_SEGMENT,
      ].includes(source)))].sort((a, b) => a - b);
      if (result === "shown") hits.push({ hit, alsoFoundForFullQuery, unknownRetrievalSources });
      else if (result === "duplicate") {
        const ordinal = ordinals.get(key);
        if (ordinal !== undefined) duplicates.add(ordinal);
        duplicateAlsoFoundForFullQuery ||= alsoFoundForFullQuery;
        unknownRetrievalSources.forEach((source) => duplicateUnknownRetrievalSources.add(source));
      }
      else omittedKeys.add(sourceKey(hit));
    }
    return {
      hits,
      duplicates: [...duplicates],
      duplicateAlsoFoundForFullQuery,
      duplicateUnknownRetrievalSources: [...duplicateUnknownRetrievalSources].sort((a, b) => a - b),
      omitted: omittedKeys.size,
      missingReference: resolved === 0 && part.status === QueryPartEvidence_Status.CANDIDATES_RETURNED,
    };
  });
  const corrections: { candidate: CorrectionCandidate; hit: SearchHit; duplicate: boolean }[] = [];
  let omittedCorrections = 0;
  let correctionRows = 0;
  let moreCorrections = false;
  for (const candidate of data.correctionCandidates) {
    const hit = candidate.evidence ? resolveReference(data, candidate.evidence) : undefined;
    if (!hit || !candidate.submittedValue.trim() || !candidate.candidateValue.trim()) {
      omittedCorrections++;
      continue;
    }
    if (correctionRows >= limit) {
      moreCorrections = true;
      omittedCorrections++;
      continue;
    }
    const result = add(hit);
    if (result === "omitted") {
      omittedCorrections++;
      continue;
    }
    correctionRows++;
    corrections.push({ candidate, hit, duplicate: result === "duplicate" });
  }
  return { corrections, parts, ordinals, moreCorrections, omittedCorrections, omittedHits: omittedHitKeys.size };
}

function exactEntityMatch(data: QueryResponse, query: string): SearchHit | undefined {
  const exact = query.trim().replace(/^["'`]|["'`]$/g, "").toLocaleLowerCase();
  if (!exact) return undefined;
  const hits = data.reranked && data.ranked.length > 0 ? data.ranked : data.groups.flatMap((group) => group.hits);
  return hits.find((hit) => [hit.id, hit.title, hit.path].some((value) => value.trim().toLocaleLowerCase() === exact));
}

function directEntityHits(data: QueryResponse, exact: SearchHit) {
  const hits = data.reranked && data.ranked.length > 0 ? data.ranked : data.groups.flatMap((group) => group.hits);
  return [exact, ...hits];
}

function limitedGroupedHits(groups: ProviderResultGroup[], limit: number) {
  const seen = new Set<string>();
  const byProvider = new Map<string, SearchHit[]>();
  let shown = 0;
  let total = 0;
  for (const group of groups) {
    const selected: SearchHit[] = [];
    for (const hit of group.hits) {
      const key = sourceKey(hit);
      if (seen.has(key)) continue;
      seen.add(key);
      total++;
      if (shown < limit) {
        selected.push(hit);
        shown++;
      }
    }
    byProvider.set(group.providerId, selected);
  }
  return { byProvider, omitted: Math.max(total - shown, 0) };
}

function uniqueLimited(hits: SearchHit[], limit: number) {
  const unique = new Map<string, SearchHit>();
  for (const hit of hits) {
    const key = sourceKey(hit);
    if (!unique.has(key)) unique.set(key, hit);
  }
  const all = [...unique.values()];
  return { shown: all.slice(0, limit), omitted: Math.max(all.length - limit, 0) };
}

function correctionStrength(candidate: CorrectionCandidate, t: TFunction) {
  switch (candidate.strength) {
    case CorrectionCandidate_StrengthBand.STRONG: return t(strings.search.candidateStrong);
    case CorrectionCandidate_StrengthBand.POSSIBLE: return t(strings.search.candidatePossible);
    default: return t(strings.search.candidateUnknown);
  }
}

// Expansion is local to the returned payload and cannot change query scope.
function useDisclosure(payload: object) {
  // Avoid retaining a previous response after a query or permission change.
  const [opened, setOpened] = useState<WeakSet<object>>(() => new WeakSet());
  const expanded = opened.has(payload);
  return {
    expanded,
    limit: expanded ? Infinity : visibleHitBudget,
    toggle: () => setOpened(new WeakSet(expanded ? [] : [payload])),
  };
}

function Disclosure({ count, more, expanded, toggle }: ReturnType<typeof useDisclosure> & { count: number; more?: boolean }) {
  const { t } = useTranslation();
  if (!expanded && !count && !more) return null;
  return (
    <div className="flex flex-wrap items-center gap-2">
      {count > 0 ? <p data-omitted-count={count} className="text-xs text-app-muted-foreground">{t(strings.search.omittedHits, { count })}</p> : null}
      <Button type="button" variant="secondary" aria-expanded={expanded} onClick={toggle}>
        {expanded ? t(strings.search.collapseReturned) : t(strings.search.expandReturned)}
      </Button>
    </div>
  );
}

function locationSummary(locations: string[], t: TFunction) {
  if (locations.length <= 2) return locations.join(", ");
  return t(strings.search.additionalLocations, { locations: locations.slice(0, 2).join(", "), count: locations.length - 2 });
}
