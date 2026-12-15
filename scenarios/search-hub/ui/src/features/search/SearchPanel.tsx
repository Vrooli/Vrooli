import { useId, useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";

import type { QueryResponse } from "@vrooli/proto-types/search-hub/v1/routing/routing_pb";

import { Button } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { useSubmittedSearch, type Submission } from "./useSubmittedSearch";
import { listActiveProviders } from "../../api/search";
import { FederationStatusBar } from "./FederationStatusBar";
import { SearchResults } from "./SearchResults";
import { Checkbox as RclCheckbox } from "@vrooli/react-component-library/Checkbox/1";

/**
 * SearchPanel is the federated-search surface: a query box, type facets built
 * from the live registry, an "expand search" affordance (fan out to every
 * active provider), and the result area (unified ranked list when the reranker
 * runs, honest by-provider grouping otherwise). It wires to RoutingService.Query
 * + the registry's ListProviders; FederationStatusBar loads fleet health on demand.
 */
export function SearchPanel() {
  const { t } = useTranslation();

  const [queryText, setQueryText] = useState("");
  const [selectedTypes, setSelectedTypes] = useState<readonly string[]>([]);
  const expandId = useId();
  const [expandAll, setExpandAll] = useState(false);
  const { state, clear, submit } = useSubmittedSearch();

  const providersQuery = useQuery({
    queryKey: ["active-providers"],
    queryFn: listActiveProviders,
  });

  const availableTypes = useMemo(() => {
    const set = new Set<string>();
    for (const p of providersQuery.data ?? []) {
      if (p.type) set.add(p.type);
    }
    return [...set].sort();
  }, [providersQuery.data]);

  const toggleType = (type: string) => {
    clear();
    setSelectedTypes((prev) =>
      prev.includes(type) ? prev.filter((x) => x !== type) : [...prev, type],
    );
  };

  const onSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    const trimmed = queryText.trim();
    if (!trimmed) return;
    void submit({ query: trimmed, types: expandAll ? [] : [...selectedTypes], all: expandAll });
  };

  return (
    <div data-testid={selectors.search.panel} className="flex flex-col gap-4">
      <form onSubmit={onSubmit} className="flex flex-col gap-3">
        <div className="flex flex-col gap-2 sm:flex-row">
          <Input
            data-testid={selectors.search.input}
            value={queryText}
            onChange={(e) => { clear(); setQueryText(e.target.value); }}
            placeholder={t(strings.search.queryPlaceholder)}
            aria-label={t(strings.search.queryLabel)}
            className="flex-1"
          />
          <Button type="submit" data-testid={selectors.search.submit}>
            {state.phase === "loading" ? t(strings.search.searching) : t(strings.search.submit)}
          </Button>
        </div>

        {availableTypes.length > 0 ? (
          <fieldset
            data-testid={selectors.search.typeFacets}
            className="flex flex-wrap items-center gap-2"
            disabled={expandAll}
          >
            <legend className="me-2 text-xs uppercase text-app-muted-foreground">
              {t(strings.search.typesLabel)}
            </legend>
            {availableTypes.map((type) => {
              const active = !expandAll && selectedTypes.includes(type);
              return (
                <Button
                  key={type}
                  type="button"
                  data-testid={selectors.search.typeFacet({ type })}
                  aria-pressed={active}
                  onClick={() => toggleType(type)}
                  variant={active ? "primary" : "secondary"}
                  size="sm"
                >
                  {type}
                </Button>
              );
            })}
          </fieldset>
        ) : null}

        <div className="flex items-center gap-2">
          <RclCheckbox
            id={expandId}
            aria-labelledby={`${expandId}-label`}
            data-testid={selectors.search.expandToggle}
            checked={expandAll}
            onChange={(event) => { clear(); setExpandAll(event.target.checked); }}
          />
          <label id={`${expandId}-label`} htmlFor={expandId} className="min-w-0 cursor-pointer text-sm">
            {t(strings.search.expandLabel)}
          </label>
        </div>
      </form>

      <FederationStatusBar />

      <ResultsArea state={state} query={queryText.trim()} types={selectedTypes} all={expandAll} />
    </div>
  );
}

function ResultsArea({ state, query, types, all }: {
  state: Submission;
  query: string;
  types: readonly string[];
  all: boolean;
}) {
  const { t } = useTranslation();

  const data = state.phase === "ready" ? state.data : undefined;
  const totalHits = data ? responseHitCount(data) : 0;
  const empty = data && totalHits === 0 && !hasCoverageEvidence(data);

  return (
    <div className="flex flex-col gap-3">
      <div role="status" aria-atomic="true" className="flex flex-col gap-2">
        {state.phase === "idle" ? (
          <p data-testid={selectors.search.empty} className="text-sm text-app-muted-foreground">
            {t(strings.search.emptyState)}
          </p>
        ) : null}
        {state.phase === "loading" ? (
          <p data-testid={selectors.search.loading} className="text-sm text-app-muted-foreground">
            {t(strings.search.searching)}
          </p>
        ) : null}
        {data ? (
          <div data-testid={selectors.search.summary} className="flex flex-wrap items-center gap-2 text-sm">
            <span className="text-app-muted-foreground">
              {t(strings.search.summary, {
                corpora: new Set(data.corporaSearched.map((id) => id.trim()).filter(Boolean)).size || "—",
                hits: totalHits,
                latency: Number(data.latencyMs),
              })}
            </span>
            <span className="rounded-full border border-app-border px-2 py-0.5 text-xs text-app-muted-foreground">
              {data.reranked ? t(strings.search.reranked) : t(strings.search.grouped)}
            </span>
          </div>
        ) : null}
        {empty ? (
          <p data-testid={selectors.search.noResults} className="break-words text-sm text-app-muted-foreground">
            {all ? t(strings.search.noResultsAll)
              : types.length ? t(strings.search.noResultsTypes, { types: types.join(", ") })
              : t(strings.search.noResults)}
          </p>
        ) : null}
      </div>
      {state.phase === "failed" ? (
        <p role="alert" data-testid={selectors.search.error} className="text-sm text-app-destructive">
          {t(state.message)}
        </p>
      ) : null}
      {data && data.routingExplanation.length > 0 ? (
        <details data-testid={selectors.search.routing} className="text-xs text-app-muted-foreground">
          <summary className="cursor-pointer">{t(strings.search.routingHeading)}</summary>
          <ul className="mt-1 list-disc ps-5">
            {data.routingExplanation.map((line, i) => (
              <li key={i}>{line}</li>
            ))}
          </ul>
        </details>
      ) : null}

      {data && !empty ? <SearchResults data={data} query={query} /> : null}
    </div>
  );
}

function responseHitCount(data: QueryResponse) {
  if (data.ranked.length > 0) return data.ranked.length;
  return data.groups.reduce((sum, group) => sum + group.hits.length, 0);
}

function hasCoverageEvidence(data: QueryResponse) {
  return data.queryParts.length > 0
    || data.correctionCandidates.length > 0
    || data.degradations.length > 0
    || data.groups.some((group) => group.degraded || group.degradations.length > 0)
    || data.degraded
    || data.partial;
}
