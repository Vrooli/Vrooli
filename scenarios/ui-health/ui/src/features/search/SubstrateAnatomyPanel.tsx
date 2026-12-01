import { useState } from "react";
import { useMutation } from "@tanstack/react-query";

import { Button } from "@vrooli/react-component-library/Button/2";
import { Card, CardContent } from "@vrooli/react-component-library/Card/1.3.1";
import { Input } from "@vrooli/react-component-library/Input/1.3.6";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { searchUISubstrate } from "../../api/substrate";

export function SubstrateAnatomyPanel() {
  const { t } = useTranslation();
  const [query, setQuery] = useState("");
  const [scenario, setScenario] = useState("ui-health");
  const mutation = useMutation({
    mutationFn: ({ submittedQuery, submittedScenario }: { submittedQuery: string; submittedScenario: string }) =>
      searchUISubstrate(submittedQuery, submittedScenario, 10),
  });
  const submit = (event: React.FormEvent) => {
    event.preventDefault();
    const submittedQuery = query.trim();
    const submittedScenario = scenario.trim();
    if (submittedQuery && submittedScenario) mutation.mutate({ submittedQuery, submittedScenario });
  };

  return (
    <section data-testid={selectors.search.substrate.card} className="flex flex-col gap-4">
      <header>
        <h2 className="text-xl font-semibold">{t(strings.pages.search.substrate.title)}</h2>
        <p className="text-sm text-app-muted-foreground">{t(strings.pages.search.substrate.description)}</p>
      </header>
      <Card><CardContent>
        <form onSubmit={submit} className="flex flex-col gap-3">
          <label htmlFor="substrate-query" className="text-sm">{t(strings.pages.search.substrate.queryLabel)}</label>
          <Input id="substrate-query" data-testid={selectors.search.substrate.query} value={query} onChange={(event) => setQuery(event.target.value)} placeholder={t(strings.pages.search.substrate.queryPlaceholder)} />
          <label htmlFor="substrate-scenario" className="text-sm">{t(strings.pages.search.substrate.scenarioLabel)}</label>
          <Input id="substrate-scenario" data-testid={selectors.search.substrate.scenario} value={scenario} onChange={(event) => setScenario(event.target.value)} placeholder={t(strings.pages.search.substrate.scenarioPlaceholder)} />
          <Button data-testid={selectors.search.substrate.submit} type="submit" disabled={!query.trim() || !scenario.trim()}>{t(strings.pages.search.substrate.submit)}</Button>
        </form>
      </CardContent></Card>
      {mutation.isPending && <p role="status" data-testid={selectors.search.substrate.loading}>{t(strings.pages.search.substrate.loading)}</p>}
      {mutation.error && <p role="alert" data-testid={selectors.search.substrate.error}>{t(strings.pages.search.substrate.error, { message: mutation.error.message })}</p>}
      {mutation.data && <div className="flex flex-col gap-3">
        {mutation.variables && <p data-testid="substrate-request-scope" className="text-xs text-app-muted-foreground">Submitted query “{mutation.variables.submittedQuery}” for scenario {mutation.variables.submittedScenario}.</p>}
        <p className="text-xs text-app-muted-foreground">{mutation.data.scope}</p>
        {mutation.data.results.length===0&&<p data-testid={selectors.search.substrate.empty}>{t(strings.pages.search.substrate.empty)}</p>}
        {mutation.data.results.map((hit)=><Card key={hit.id} data-testid={selectors.search.substrate.result}><CardContent className="flex flex-col gap-2">
          <h3 className="font-semibold">{hit.title}</h3><p className="text-sm">{hit.text}</p>
          <p className="text-xs text-app-muted-foreground">{t(strings.pages.search.substrate.attestation,{value:hit.attestation})} · {t(strings.pages.search.substrate.score,{score:hit.score.toFixed(2)})}</p>
          <ul className="text-xs font-mono text-app-muted-foreground">{hit.evidence.map((e)=><li key={`${e.role}:${e.path}:${e.line}`}>{e.role} · {e.path}:{e.line} · sha256:{e.sha256}</li>)}</ul>
        </CardContent></Card>)}
        {mutation.data.degradations.map((d)=><p key={d.code} data-testid={selectors.search.substrate.degradation} className="text-sm text-app-muted-foreground">{t(strings.pages.search.substrate.degraded,{code:d.code,message:d.message})}</p>)}
      </div>}
    </section>
  );
}
