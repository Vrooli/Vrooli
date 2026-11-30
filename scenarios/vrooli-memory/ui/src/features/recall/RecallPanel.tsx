import { useState } from "react";
import { useQuery } from "@tanstack/react-query";

import { recallMemory } from "../../api/recall";
import { currentEvidence, evidenceQueryOptions } from "../../api/evidence";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Card, CardContent, CardHeader, CardTitle } from "@vrooli/react-component-library/Card/1.3.1";
import { EmptyState } from "@vrooli/react-component-library/EmptyState/1";
import { ExperienceSurface, type ExperienceSurfaceState } from "@vrooli/react-component-library/ExperienceSurface/1";
import { Input } from "@vrooli/react-component-library/Input/1.3.6";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { errorMessage } from "../../lib/errorMessage";

export function RecallPanel() {
  const { t } = useTranslation();
  const [input, setInput] = useState("");
  const [query, setQuery] = useState("");
  const result = useQuery({ ...evidenceQueryOptions, queryKey: ["recall", query], queryFn: () => recallMemory(query, 10), enabled: query.length > 0 });
  const response = currentEvidence(result);
  const hits = response?.hits;
  const experienceState: ExperienceSurfaceState = result.isFetching ? "loading" : result.error ? "error" : query && hits?.length === 0 ? "empty" : "ready";
  const search = () => {
    const selected = input.trim();
    if (selected === query) void result.refetch();
    else setQuery(selected);
  };
  return <ExperienceSurface surfaceId="results" state={experienceState} data-testid={selectors.recall.surface} aria-label={t(strings.recall.title)}>
    <Card>
    <CardHeader><CardTitle>{t(strings.recall.title)}</CardTitle></CardHeader>
    <CardContent className="space-y-4">
      <form className="flex gap-2" onSubmit={(event) => { event.preventDefault(); search(); }}>
        <Input value={input} onChange={(event) => setInput(event.target.value)} aria-label={t(strings.recall.queryLabel)} placeholder={t(strings.recall.queryPlaceholder)} />
        <Button type="submit" disabled={!input.trim() || result.isFetching}>{t(strings.recall.submit)}</Button>
      </form>
      {result.isFetching && <p data-testid={selectors.recall.loading}>{t(strings.recall.loading)}</p>}
      {result.error && !result.isFetching && <p data-testid={selectors.recall.error} className="text-app-danger">{errorMessage(result.error, t)}</p>}
      {!!response?.degradations.length && <div role="status" className="text-sm text-app-muted-foreground"><ul className="space-y-1">
        {response.degradations.map((degradation) => <li key={`${degradation.leg}/${degradation.reason}`}>{degradation.detail}</li>)}
      </ul></div>}
      {query && hits?.length === 0 && <div data-testid={selectors.recall.empty}><EmptyState title={t(strings.recall.empty)} /></div>}
      {hits && hits.length > 0 && <ol data-testid={selectors.recall.list} className="space-y-3">
        {hits.map((hit) => <li key={hit.nodeId} className="rounded-control border border-app-border p-3"><p className="whitespace-pre-wrap">{hit.text}</p><p className="mt-2 text-sm text-app-muted-foreground">{hit.facetId} · {t(strings.recall.score, { score: hit.score.toFixed(2) })}{hit.summary ? ` · ${t(strings.recall.summary, { count: hit.span })}` : ""}</p></li>)}
      </ol>}
    </CardContent>
    </Card>
  </ExperienceSurface>;
}
