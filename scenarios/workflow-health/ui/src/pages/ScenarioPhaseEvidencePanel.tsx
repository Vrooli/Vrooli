import { useState, type FormEvent } from "react";

import { searchScenarioPhaseEvidence, type ScenarioPhaseEvidenceResponse } from "../api/phaseEvidence";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";

export function ScenarioPhaseEvidencePanel() {
  const [scenario, setScenario] = useState("workflow-health");
  const [query, setQuery] = useState("latest validation phase errors");
  const [data, setData] = useState<ScenarioPhaseEvidenceResponse>();
  const [error, setError] = useState<string>();
  const [pending, setPending] = useState(false);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setPending(true);
    setData(undefined);
    setError(undefined);
    try { setData(await searchScenarioPhaseEvidence(scenario, query)); }
    catch (cause) { setError(cause instanceof Error ? cause.message : "Phase evidence request failed."); }
    finally { setPending(false); }
  }

  return <section className="rounded-panel border border-app-border bg-app-surface p-4" aria-labelledby="phase-evidence-title">
    <h3 id="phase-evidence-title" className="text-xl font-semibold">Latest durable validation evidence</h3>
    <p className="mt-1 text-sm text-app-muted-foreground">One scenario only. A cached test inventory or an older passing phase is not current test health; current status requires matching source identity evidence.</p>
    <form className="mt-4 grid gap-3 md:grid-cols-[220px_1fr_auto]" onSubmit={submit}>
      <label className="flex flex-col gap-1 text-sm font-medium text-app-muted-foreground">Scenario slug<RclInput aria-label="Scenario slug" value={scenario} onChange={(event) => setScenario(event.target.value)} className="rounded-md border border-app-border bg-app-background px-3 py-2 text-app-foreground" /></label>
      <label className="flex flex-col gap-1 text-sm font-medium text-app-muted-foreground">Phase or finding query<RclInput aria-label="Phase or finding query" value={query} onChange={(event) => setQuery(event.target.value)} className="rounded-md border border-app-border bg-app-background px-3 py-2 text-app-foreground" /></label>
      <RclButton type="submit" disabled={pending} className="rounded-md bg-app-primary px-4 py-2 text-sm font-semibold text-app-primary-foreground md:self-end">{pending ? "Searching…" : "Search latest evidence"}</RclButton>
    </form>
    {error && <p role="alert" className="mt-3 text-sm text-app-danger">{error}</p>}
    {data && <div className="mt-4 space-y-3" data-testid="scenario-phase-evidence-results">
      <p className="text-xs text-app-muted-foreground">{data.scope} · {data.source}</p>
      <p data-testid="current-test-health" role="status" className="rounded-md border border-app-border p-2 text-sm">Current test health: {data.currentTestHealth}. This historical evidence does not report a current test result.</p>
      {data.results.length === 0 && <p role="status">No matching latest-run evidence. Older results are not substituted.</p>}
      {data.results.map((item) => <article key={item.id} className="rounded-md border border-app-border p-3">
        <div className="flex flex-wrap items-center gap-2"><h4 className="font-semibold">{item.title}</h4><span data-testid="phase-freshness" className="rounded-full bg-app-muted px-2 py-1 text-xs">{item.freshness.state}</span></div>
        <p className="mt-1 text-sm">Phase {item.phase || "UNKNOWN"} · {item.phaseStatus || "UNKNOWN"} · run {item.runState} · completed {item.completedAt || "UNKNOWN"}</p>
        <p className="mt-1 text-xs text-app-muted-foreground">Run {item.runId} · spec {item.specVersion || "UNKNOWN"} · {item.freshness.reason}</p>
        <ul className="mt-2 space-y-1 text-xs text-app-muted-foreground">{item.freshness.scopes.map((scope) => <li key={scope.scope}>{scope.scope}: {scope.state} · captured {scope.capturedIdentity || "UNKNOWN"} · current {scope.currentIdentity || "UNKNOWN"}</li>)}</ul>
        <ul className="mt-3 space-y-2">{item.findings.map((finding) => <li key={`${finding.code}:${finding.location}`} className="rounded border border-app-border p-2"><strong>{finding.red ? "RED finding" : finding.severity || "Finding"}: {finding.title}</strong><p className="text-sm">{finding.message}</p><p className="text-xs text-app-muted-foreground">{finding.location || "location UNKNOWN"} · {finding.remediation || "remediation UNKNOWN"}</p></li>)}</ul>
      </article>)}
      {data.degradations.map((item) => <p key={item.code} className="text-sm text-app-muted-foreground" role="status">{item.code}: {item.reason}</p>)}
    </div>}
  </section>;
}
