import { strings } from "../../consts/strings";
import { partCoverage, resolveReference, sourceKey } from "./evidence";
import { useState, type FormEvent } from "react";
import { useSubmittedSearch } from "./useSubmittedSearch";
import { useTranslation } from "../../i18n";
import type { JsonObject, JsonValue } from "@bufbuild/protobuf";
import type {
  ProviderResultGroup,
  QueryPartEvidence,
  QueryResponse,
  SearchHit,
  SearchHitReference,
} from "@vrooli/proto-types/search-hub/v1/routing/routing_pb";
import {
  QueryPartEvidence_Status,
} from "@vrooli/proto-types/search-hub/v1/routing/routing_pb";

import { Button } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";


const copy = strings.scenarioEvidence;
const scenarioSlug = /^[a-z0-9]+(?:[-_][a-z0-9]+)*$/;
const maturityProvider = "scenario-completeness-scoring.requirements";
const requirementsProvider = "test-genie.requirements";
const visibleHitBudget = 4;
const evidenceOwners = [
  { providerId: maturityProvider, title: copy.maturity },
  { providerId: requirementsProvider, title: copy.requirements },
] as const;

/** A narrow two-owner composition for one scenario, routed through Search Hub. */
export function ScenarioEvidencePanel() {
  const [scenarioInput, setScenarioInput] = useState("");
  const { t } = useTranslation();
  const { state, clear, submit } = useSubmittedSearch();
  const scenario = scenarioInput.trim();

  function load(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!scenarioSlug.test(scenario)) return;
    void submit({
      query: `cached maturity score and requirement status for ${scenario}`,
      types: ["requirements"],
      all: false,
      limit: 5,
      scope: `scenario:${scenario}`,
    });
  }

  return (
    <section className="rounded-panel border border-app-border bg-app-surface p-4" aria-labelledby="scenario-evidence-title">
      <h2 id="scenario-evidence-title" className="text-lg font-semibold">{t(copy.heading)}</h2>
      <p className="mt-1 text-sm text-app-muted-foreground">
        {t(copy.description)}
      </p>
      <form className="mt-3 flex flex-wrap gap-2" onSubmit={load}>
        <label className="sr-only" htmlFor="scenario-evidence-slug">{t(copy.name)}</label>
        <Input id="scenario-evidence-slug" value={scenarioInput} onChange={(event) => { clear(); setScenarioInput(event.target.value); }} placeholder={t(copy.slug)} className="min-w-0 flex-1" />
        <Button type="submit" disabled={!scenarioSlug.test(scenarioInput.trim())}>{t(copy.load)}</Button>
      </form>
      {state.phase === "loading" ? <p role="status" className="mt-3 text-sm text-app-muted-foreground">{t(copy.loading)}</p> : null}
      {state.phase === "failed" ? <p role="alert" className="mt-3 text-sm text-app-destructive">{t(state.message)}</p> : null}
      {state.phase === "ready" ? <EvidenceResults data={state.data} scenario={scenario} /> : null}
    </section>
  );
}

function EvidenceResults({ data, scenario }: { data: QueryResponse; scenario: string }) {
  const { t } = useTranslation();
  const plan = planOwnerEvidence(data);
  const visibleKeys = new Set(plan.flatMap((owner) => owner.hits.map(sourceKey)));
  const omitted = plan.reduce((sum, owner) => sum + owner.omitted, 0);
  return <div className="mt-4" aria-label={t(copy.results, { scenario })}>
    <ResponseCoverage data={data} visibleKeys={visibleKeys} />
    <p className="mb-2 text-xs text-app-muted-foreground">
      {t(copy.budget, { limit: visibleHitBudget })} {omitted > 0 ? t(copy.additional, { count: omitted }) : null}
    </p>
    <div className="grid gap-3 lg:grid-cols-2">
      {plan.map((owner) => <ProviderEvidence key={owner.providerId} data={data} scenario={scenario} owner={owner} />)}
    </div>
  </div>;
}

type OwnerTitle = (typeof evidenceOwners)[number]["title"];

type OwnerEvidence = (typeof evidenceOwners)[number] & {
  group: ProviderResultGroup | undefined;
  allHits: SearchHit[];
  hits: SearchHit[];
  omitted: number;
  duplicateOwners: OwnerTitle[];
  duplicateOmitted: number;
};

function planOwnerEvidence(data: QueryResponse): OwnerEvidence[] {
  const seen = new Map<string, { shown: boolean; ownerTitle: OwnerTitle }>();
  let shownCount = 0;
  return evidenceOwners.map((owner) => {
    const group = data.groups.find((item) => item.providerId === owner.providerId);
    const allHits = uniqueHits([
      ...data.ranked.filter((hit) => hit.providerId === owner.providerId),
      ...(group?.hits ?? []),
    ]);
    const hits: SearchHit[] = [];
    const duplicateOwners = new Set<OwnerTitle>();
    let omitted = 0;
    let duplicateOmitted = 0;
    for (const hit of allHits) {
      const key = sourceKey(hit);
      const prior = seen.get(key);
      if (prior) {
        if (prior.shown) duplicateOwners.add(prior.ownerTitle);
        else duplicateOmitted++;
        continue;
      }
      if (shownCount < visibleHitBudget) {
        seen.set(key, { shown: true, ownerTitle: owner.title });
        hits.push(hit);
        shownCount++;
      } else {
        seen.set(key, { shown: false, ownerTitle: owner.title });
        omitted++;
      }
    }
    return { ...owner, group, allHits, hits, omitted, duplicateOwners: [...duplicateOwners], duplicateOmitted };
  });
}

function ProviderEvidence({ data, scenario, owner }: { data: QueryResponse; scenario: string; owner: OwnerEvidence }) {
  const { t } = useTranslation();
  const { providerId, title, group, allHits, hits } = owner;
  const providerDegradations = data.degradations.filter((item) => item.providerId === providerId);
  const groupDegradations = group?.degradations ?? [];
  const degraded = group?.degraded || groupDegradations.length > 0 || providerDegradations.length > 0;
  return <article className="rounded-md border border-app-border p-3">
    <h3 className="font-semibold">{t(title)}</h3>
    {degraded ? <p role="status" className="mt-1 text-sm text-app-foreground">{t(copy.degraded, { reason: group?.note || t(copy.noReason) })}</p> : null}
    {!group && allHits.length === 0 && providerDegradations.length === 0 ? <p className="mt-1 text-sm text-app-muted-foreground">{t(copy.missing)}</p> : null}
    {[...groupDegradations, ...providerDegradations].map((item, index) => <p role="status" key={`${item.leg}-${item.reason}-${index}`} className="mt-1 text-xs text-app-foreground">{item.leg}: {item.detail || item.reason}</p>)}
    {allHits.length === 0 && group && !degraded ? <p className="mt-1 text-sm text-app-muted-foreground">{t(copy.empty)}</p> : null}
    {owner.duplicateOwners.map((name) => <p key={name} className="mt-1 text-xs text-app-muted-foreground">{t(copy.duplicate, { owner: t(name) })}</p>)}
    {owner.duplicateOmitted > 0 ? <p className="mt-1 text-xs text-app-muted-foreground">{t(copy.duplicatesOmitted, { count: owner.duplicateOmitted })}</p> : null}
    {owner.omitted > 0 ? <p className="mt-1 text-xs text-app-muted-foreground">{t(copy.omitted, { count: owner.omitted })}</p> : null}
    {hits.map((hit) => <EvidenceHit key={hit.id} hit={hit} scenario={scenario} providerId={providerId} />)}
  </article>;
}

function ResponseCoverage({ data, visibleKeys }: { data: QueryResponse; visibleKeys: Set<string> }) {
  const { t } = useTranslation();
  const degradations = data.degradations;
  const parts = data.queryParts;
  if (!data.degraded && !data.partial && degradations.length === 0 && parts.length === 0) return null;
  return <aside role="status" className="mb-3 rounded border border-app-warning/40 bg-app-surface-muted p-2 text-sm">
    {data.degraded || data.partial ? <p className="font-medium text-app-foreground">{data.partial ? t(strings.search.responsePartial, { pending: data.pendingProviders }) : t(copy.responseDegraded)}</p> : null}
    {degradations.map((item, index) => <p key={`${item.component}-${item.providerId}-${index}`} className="mt-1 text-xs text-app-muted-foreground">{[item.component, item.providerId, item.reason, item.detail].filter(Boolean).join(": ")}{item.fallbackActive ? ` (${t(copy.fallback)})` : ""}</p>)}
    {parts.map((part, index) => <PartCoverage key={part.partId || index} part={part} data={data} visibleKeys={visibleKeys} />)}
  </aside>;
}

function PartCoverage({ part, data, visibleKeys }: { part: QueryPartEvidence; data: QueryResponse; visibleKeys: Set<string> }) {
  const { t } = useTranslation();
  const refs = part.evidence.map((ref) => resolveReference(data, ref));
  const resolved = refs.filter((hit): hit is SearchHit => hit !== undefined);
  const uniqueResolved = uniqueHits(resolved);
  const shown = uniqueResolved.filter((hit) => visibleKeys.has(sourceKey(hit))).length;
  const omitted = uniqueResolved.length - shown;
  const unresolved = uniqueReferenceCount(part.evidence.filter((_, index) => refs[index] === undefined));
  const details = partCoverage(part, data.groups, t);
  if (shown) details.push(t(copy.shown, { count: shown }));
  if (omitted) details.push(t(strings.search.evidenceOmitted, { count: omitted }));
  if (unresolved) details.push(t(copy.unresolved, { count: unresolved }));
  if (!part.evidence.length && part.status === QueryPartEvidence_Status.CANDIDATES_RETURNED) details.push(t(copy.noRef));
  return <p data-testid="scenario-evidence-query-part" className="mt-1 text-xs text-app-muted-foreground"><span className="font-medium">{part.label || part.partId}:</span> {details.join(" · ")}
  </p>;
}

function uniqueReferenceCount(references: SearchHitReference[]) {
  return new Set(references.map(referenceKey)).size;
}

function referenceKey(ref: SearchHitReference) {
  const provider = ref.providerId.trim();
  const type = ref.type.trim();
  if (ref.hitId.trim()) return `hit:${provider}:${type}:${ref.hitId.trim()}:${ref.path.trim()}`;
  if (ref.path.trim()) return `path:${provider}:${type}:${ref.path.trim().split("#", 1)[0]}`;
  if (ref.rankedIndex !== undefined) return `ranked:${ref.rankedIndex}:${provider}:${type}`;
  if (ref.groupIndex !== undefined && ref.hitIndex !== undefined) return `group:${ref.groupIndex}:${ref.hitIndex}:${provider}:${type}`;
  return `fallback:${provider}:${type}`;
}

function EvidenceHit({ hit, scenario, providerId }: { hit: SearchHit; scenario: string; providerId: string }) {
  const { t } = useTranslation();
  const fields = hit.metadata ?? {};
  const source = objectField(fields.source);
  const get = (name: string) => jsonText(fields[name]);
  const sourceGet = (name: string) => jsonText(source?.[name]) || jsonText(source?.[camelCase(name)]);
  const evidenceScenario = scenarioFromEvidence(hit, source);
  const scenarioIdentity = evidenceScenario === undefined
    ? t(copy.unidentified)
    : evidenceScenario === scenario
      ? t(copy.match, { actual: evidenceScenario })
      : t(copy.mismatch, { actual: evidenceScenario, scenario });
  const isMaturity = providerId === maturityProvider;
  const runFlag = sourceGet("current_run_verified");
  const runEvidence = runFlag === "true"
    ? t(copy.flagTrue)
    : runFlag === "false"
      ? t(copy.flagFalse)
      : t(copy.flagUnknown);
  return <div className="mt-2 rounded border border-app-border bg-app-surface-muted p-2">
    <h4 className="font-medium">{hit.title || hit.id}</h4>
    {hit.snippet ? <p className="mt-1 text-sm text-app-muted-foreground">{hit.snippet}</p> : null}
    <dl className="mt-2 grid gap-1 text-xs sm:grid-cols-2">
      <EvidenceField label={t(copy.identity)} value={scenarioIdentity} />
      <EvidenceField label={t(copy.source)} value={isMaturity ? get("source") : sourceGet("owner")} />
      <EvidenceField label={isMaturity ? t(copy.calculated) : t(copy.snapshot)} value={isMaturity ? get("calculated_at") : sourceGet("generated_at")} />
      {isMaturity ? <EvidenceField label={t(copy.digest)} value={get("tree_digest")} /> : <EvidenceField label={t(copy.path)} value={sourceGet("path")} />}
      {isMaturity ? <EvidenceField label={t(copy.basis)} value={get("basis")} /> : <EvidenceField label={t(copy.module)} value={get("module") || sourceGet("module")} />}
      {isMaturity ? <EvidenceField label={t(copy.maturity)} value={get("maturity")} /> : <EvidenceField label={t(copy.status)} value={`${get("status") || t(copy.unknown)} / ${get("live_status") || t(copy.unknown)}`} />}
      {isMaturity ? <EvidenceField label={t(copy.approximate)} value={get("approximate") || t(copy.unknown)} /> : <EvidenceField label={t(copy.run)} value={runEvidence} />}
    </dl>
    {isMaturity ? <FreshnessEvidence value={fields.freshness ?? source?.freshness} /> : <p className="mt-1 text-xs text-app-muted-foreground">{t(copy.snapshotFreshness)}</p>}
    {get("calculated_at") === "" && get("source") === "" ? <p className="mt-1 text-xs text-app-muted-foreground">{t(copy.noMetadata)}</p> : null}
  </div>;
}

function scenarioFromEvidence(hit: SearchHit, source: JsonObject | undefined): string | undefined {
  const fields = hit.metadata ?? {};
  const candidate = jsonText(fields.scenario) || jsonText(fields.scenario_slug)
    || jsonText(source?.scenario) || jsonText(source?.scenarioSlug);
  return candidate || undefined;
}

function FreshnessEvidence({ value }: { value: JsonValue | undefined }) {
  const { t } = useTranslation();
  if (value === undefined || value === null) return <p className="mt-1 text-xs text-app-muted-foreground">{t(copy.noFreshness)}</p>;
  const freshness = objectField(value);
  if (!freshness) return <p className="mt-1 text-xs">{t(copy.freshness, { value: jsonText(value) })}</p>;
  const phases = Array.isArray(freshness.phases) ? freshness.phases : [];
  const current = jsonText(freshness.current_digest) || jsonText(freshness.currentDigest);
  return <div className="mt-1 text-xs"><p>{t(copy.current, { digest: current || t(copy.unknown) })}</p>
    {phases.length ? phases.map((phase, index) => {
      const row = objectField(phase);
      return <p key={index}>{t(copy.phaseDetails, {
        phase: jsonText(row?.phase) || t(copy.phase),
        verdict: jsonText(row?.verdict) || t(copy.unknown),
        digest: jsonText(row?.last_digest) || jsonText(row?.lastDigest) || t(copy.unknown),
      })}</p>;
    }) : <p>{t(copy.noPhases)}</p>}
  </div>;
}

function EvidenceField({ label, value }: { label: string; value: string }) {
  const { t } = useTranslation();
  return <div><dt className="text-app-muted-foreground">{label}</dt><dd className="break-words">{value || t(copy.unknown)}</dd></div>;
}

function objectField(value: JsonValue | undefined): JsonObject | undefined {
  return typeof value === "object" && value !== null && !Array.isArray(value) ? value : undefined;
}

function jsonText(value: JsonValue | undefined): string {
  if (value === undefined || value === null) return "";
  if (typeof value === "string") return value;
  if (typeof value === "boolean" || typeof value === "number") return String(value);
  if (Array.isArray(value)) return JSON.stringify(value);
  if (typeof value === "object") return JSON.stringify(value);
  return "";
}

function camelCase(value: string): string {
  return value.replace(/_([a-z])/g, (_, letter: string) => letter.toUpperCase());
}

function uniqueHits(hits: SearchHit[]): SearchHit[] {
  const seen = new Set<string>();
  return hits.filter((hit) => {
    const key = sourceKey(hit);
    if (seen.has(key)) return false;
    seen.add(key);
    return true;
  });
}
