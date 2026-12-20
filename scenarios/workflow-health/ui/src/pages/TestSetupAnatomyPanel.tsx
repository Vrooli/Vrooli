import { useState, type FormEvent } from "react";
import type { SearchTestSetupResponse } from "@vrooli/proto-types/workflow-health/v1/workflows/workflows_pb";

import { searchTestSetup } from "../api/testSetup";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";

export function TestSetupAnatomyPanel() {
  const [scenario, setScenario] = useState("web-console");
  const [query, setQuery] = useState("restore display mode fixture");
  const [data, setData] = useState<SearchTestSetupResponse>();
  const [error, setError] = useState<string>();
  const [pending, setPending] = useState(false);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setPending(true);
    setData(undefined);
    setError(undefined);
    try {
      setData(await searchTestSetup(scenario, query, 10));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Setup search failed.");
    } finally {
      setPending(false);
    }
  }

  return (
    <section className="rounded-panel border border-app-border bg-app-surface p-4" aria-labelledby="setup-anatomy-title">
      <h3 id="setup-anatomy-title" className="text-xl font-semibold">Test setup anatomy</h3>
      <p className="mt-1 text-sm text-app-muted-foreground">Inspect browser workflow declarations and source files. Validation runs report execution results separately.</p>
      <form className="mt-4 grid gap-3 md:grid-cols-[220px_1fr_auto]" onSubmit={submit}>
        <label className="flex flex-col gap-1 text-sm font-medium text-app-muted-foreground">
          Scenario
          <RclInput aria-label="Scenario slug" value={scenario} onChange={(event) => setScenario(event.target.value)} className="rounded-md border border-app-border bg-app-background px-3 py-2 text-app-foreground" />
        </label>
        <label className="flex flex-col gap-1 text-sm font-medium text-app-muted-foreground">
          Fixture or setup query
          <RclInput aria-label="Fixture or setup query" value={query} onChange={(event) => setQuery(event.target.value)} className="rounded-md border border-app-border bg-app-background px-3 py-2 text-app-foreground" />
        </label>
        <RclButton type="submit" disabled={pending} className="rounded-md bg-app-primary px-4 py-2 text-sm font-semibold text-app-primary-foreground md:self-end">{pending ? "Searching…" : "Search setup"}</RclButton>
      </form>
      {error && <p role="alert" className="mt-3 text-sm text-app-danger">{error}</p>}
      {data && <div className="mt-4 space-y-4">
        <p data-testid="setup-query-scope" className="text-xs text-app-muted-foreground">Response for scenario {data.scenario}; query “{data.query}”. {data.scope}</p>
        <p className="rounded-md border border-app-border p-3 text-sm">Source declarations and inventory are static evidence only. They do not show that setup ran, a fixture was consumed, or a test passed. Test health remains UNKNOWN unless a separate execution result says otherwise.</p>
        {data.results.length === 0 && <p data-testid="setup-empty">No matching test setup declarations in this bounded source response.</p>}
        {data.results.map((result) => <article key={result.id} className="rounded-md border border-app-border p-3">
          <h4 className="font-semibold">{result.title}</h4>
          <p className="mt-1 text-sm">{result.summary}</p>
          <p className="mt-2 text-xs text-app-muted-foreground">{result.path} · attestation {result.attestation} · order {result.order || "UNKNOWN"} · phase {result.phase} · test health {result.testHealth} · runtime {result.runtimeObserved} · mocks/fakes {result.mockFakeStatus}</p>
          <h5 className="mt-3 text-sm font-semibold">Declared setup links</h5>
          <p data-testid="setup-declarations" className="mt-1 text-xs text-app-muted-foreground">Fixture references: {result.fixtureRefs.length ? result.fixtureRefs.join(", ") : "UNKNOWN"} · setup dependencies: {result.setupDependencies.length ? result.setupDependencies.join(", ") : "none declared"}</p>
          <ul className="mt-2 space-y-1 text-xs text-app-muted-foreground">{result.evidence.map((item) => <li key={`${result.id}:${item.path}:${item.role}`}>{item.role}: {item.path} · sha256:{item.sha256} · relationship: {item.relationship}</li>)}</ul>
        </article>)}
        <section aria-label="Static setup inventory" className="rounded-md border border-app-border p-3">
          <h4 className="font-semibold">Static inventory · not proof of case use</h4>
          <p className="mt-1 text-xs text-app-muted-foreground">Inventory is scenario-scoped. A fixture or seed is linked to a case only when a declaration relationship above says so.</p>
          <div className="mt-2 flex flex-wrap gap-2 text-xs">{data.inventoryStatus.map((item) => <span key={item.category} className="rounded-full bg-app-muted px-2.5 py-1">{item.category}: {item.status} ({item.count})</span>)}</div>
          <ul aria-label="Setup inventory provenance" className="mt-2 space-y-1 text-xs text-app-muted-foreground">{data.inventory.map((item) => <li key={item.path}>{item.role}: {item.path} · sha256:{item.sha256} · relationship: {item.relationship}</li>)}</ul>
        </section>
        {data.degradations.map((item) => <p key={item.code} role="status" data-testid="setup-degradation" className="text-sm text-app-muted-foreground">Limited evidence ({item.code}): {item.message}</p>)}
      </div>}
    </section>
  );
}
