import { useState, type FormEvent } from "react";
import type { SearchTestSetupResponse } from "@vrooli/proto-types/workflow-health/v1/workflows/workflows_pb";

import { searchTestSetup } from "../api/testSetup";
import { searchScenarioPhaseEvidence, type ScenarioPhaseEvidenceResponse } from "../api/phaseEvidence";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";

type RequestState<T> = { value: T; error?: never } | { value?: never; error: string };

/** Presents static test anatomy and durable phase evidence for the same scenario/query. */
export function ScenarioTestEvidencePanel() {
  const [scenario, setScenario] = useState("web-console");
  const [query, setQuery] = useState("restore display mode fixture failures");
  const [setup, setSetup] = useState<RequestState<SearchTestSetupResponse>>();
  const [phases, setPhases] = useState<RequestState<ScenarioPhaseEvidenceResponse>>();
  const [pending, setPending] = useState(false);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const selectedScenario = scenario.trim();
    const selectedQuery = query.trim();
    setPending(true);
    setSetup(undefined);
    setPhases(undefined);
    const [setupResult, phaseResult] = await Promise.allSettled([
      searchTestSetup(selectedScenario, selectedQuery, 10),
      searchScenarioPhaseEvidence(selectedScenario, selectedQuery, 5),
    ]);
    setSetup(setupResult.status === "fulfilled"
      ? { value: setupResult.value }
      : { error: setupResult.reason instanceof Error ? setupResult.reason.message : "Static test setup request failed." });
    setPhases(phaseResult.status === "fulfilled"
      ? { value: phaseResult.value }
      : { error: phaseResult.reason instanceof Error ? phaseResult.reason.message : "Durable phase evidence request failed." });
    setPending(false);
  }

  return <section className="rounded-panel border border-app-border bg-app-surface p-4" aria-labelledby="scenario-test-evidence-title">
    <h3 id="scenario-test-evidence-title" className="text-xl font-semibold">Scenario test evidence</h3>
    <p className="mt-1 text-sm text-app-muted-foreground">One query and scenario are sent to two owners: static test setup declarations and the latest durable validation phase. Their evidence bases remain separate; neither alone proves current test health.</p>
    <form className="mt-4 grid gap-3 md:grid-cols-[220px_1fr_auto]" onSubmit={submit}>
      <label className="flex flex-col gap-1 text-sm font-medium text-app-muted-foreground">Scenario slug<RclInput aria-label="Scenario slug" value={scenario} onChange={(event) => setScenario(event.target.value)} className="rounded-md border border-app-border bg-app-background px-3 py-2 text-app-foreground" /></label>
      <label className="flex flex-col gap-1 text-sm font-medium text-app-muted-foreground">Test setup, phase, or finding query<RclInput aria-label="Test evidence query" value={query} onChange={(event) => setQuery(event.target.value)} className="rounded-md border border-app-border bg-app-background px-3 py-2 text-app-foreground" /></label>
      <RclButton type="submit" disabled={pending} className="rounded-md bg-app-primary px-4 py-2 text-sm font-semibold text-app-primary-foreground md:self-end">{pending ? "Searching…" : "Search test evidence"}</RclButton>
    </form>
    {(setup || phases) && <div className="mt-4 grid gap-4 xl:grid-cols-2" data-testid="scenario-test-evidence-results">
      <section className="rounded-md border border-app-border p-3" aria-label="Static test setup evidence">
        <h4 className="font-semibold">Static test setup</h4>
        {setup?.error && <p role="status" className="mt-2 text-sm text-app-danger">Unavailable: {setup.error}</p>}
        {setup?.value && <>
          <p className="mt-1 text-xs text-app-muted-foreground">{setup.value.scope} · declarations and file inventory; execution NOT_OBSERVED</p>
          {setup.value.results.length === 0 && <p className="mt-2 text-sm">No matching setup declaration.</p>}
          {setup.value.results.map((item) => <article key={item.id} className="mt-2 rounded border border-app-border p-2">
            <h5 className="font-medium">{item.title}</h5>
            <p className="mt-1 text-sm">{item.summary}</p>
            <p className="mt-1 text-xs text-app-muted-foreground">{item.path} · phase {item.phase} · test health {item.testHealth} · runtime {item.runtimeObserved}</p>
            <p className="mt-1 text-xs text-app-muted-foreground">Fixtures: {item.fixtureRefs.length ? item.fixtureRefs.join(", ") : "UNKNOWN"} · setup dependencies: {item.setupDependencies.length ? item.setupDependencies.join(", ") : "none declared"}</p>
            <ul className="mt-1 space-y-1 text-xs text-app-muted-foreground">{item.evidence.map((evidence) => <li key={`${item.id}:${evidence.path}:${evidence.role}`}>{evidence.role}: {evidence.path} · sha256:{evidence.sha256} · {evidence.relationship}</li>)}</ul>
          </article>)}
          {setup.value.degradations.map((item) => <p key={item.code} role="status" className="mt-2 text-xs text-app-muted-foreground">{item.code}: {item.message}</p>)}
        </>}
      </section>
      <section className="rounded-md border border-app-border p-3" aria-label="Latest durable phase evidence">
        <h4 className="font-semibold">Latest durable phase and findings</h4>
        {phases?.error && <p role="status" className="mt-2 text-sm text-app-danger">Unavailable: {phases.error}</p>}
        {phases?.value && <>
          <p className="mt-1 text-xs text-app-muted-foreground">{phases.value.scope} · {phases.value.source}</p>
          <p role="status" className="mt-2 rounded border border-app-border p-2 text-sm">Current test health: {phases.value.currentTestHealth}. This endpoint reports durable historical evidence, not a current test result.</p>
          {phases.value.results.length === 0 && <p className="mt-2 text-sm">No matching latest-run evidence. Older results are not substituted.</p>}
          {phases.value.results.map((item) => <article key={item.id} className="mt-2 rounded border border-app-border p-2">
            <div className="flex flex-wrap items-center gap-2"><h5 className="font-medium">{item.title}</h5><span className="rounded-full bg-app-muted px-2 py-1 text-xs">{item.freshness.state}</span></div>
            <p className="mt-1 text-sm">Phase {item.phase || "UNKNOWN"} · {item.phaseStatus || "UNKNOWN"} · run {item.runState} · completed {item.completedAt || "UNKNOWN"}</p>
            <p className="mt-1 text-xs text-app-muted-foreground">Run {item.runId} · spec {item.specVersion || "UNKNOWN"} · {item.freshness.reason}</p>
            <ul className="mt-1 space-y-1 text-xs text-app-muted-foreground">{item.findings.map((finding) => <li key={`${finding.code}:${finding.location}`}><strong>{finding.red ? "RED" : finding.severity}: {finding.title}</strong> — {finding.message} · {finding.location || "location UNKNOWN"} · {finding.remediation || "remediation UNKNOWN"}</li>)}</ul>
          </article>)}
          {phases.value.degradations.map((item) => <p key={item.code} role="status" className="mt-2 text-xs text-app-muted-foreground">{item.code}: {item.reason}</p>)}
        </>}
      </section>
    </div>}
  </section>;
}
