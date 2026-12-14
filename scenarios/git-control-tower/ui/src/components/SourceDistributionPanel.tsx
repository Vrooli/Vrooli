import { FullPageDrawer } from "@vrooli/react-component-library/FullPageDrawer/1";
import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { ExternalLink, RefreshCw } from "lucide-react";
import { fetchSourceDistribution, fetchSourceDistributions } from "../lib/api-source-distribution";
import type { SourceDistribution, SourceDistributionDetailResponse } from "../lib/api-types-source-distribution";
import { queryKeys } from "../lib/hooks-query-keys";
import { SourceMirrorAction } from "./SourceMirrorAction";

interface Props { repoId?: string | null; initialDistributionId?: string | null; onClose: () => void; onSelectDistribution?: (id: string | null) => void; }
const short = (value: string) => value ? `${value.slice(0, 12)}…` : "—";
const statusLabel = (value: string) => value.replace(/_/g, " ") || "unknown";

export function SourceDistributionPanel({ repoId, initialDistributionId, onClose, onSelectDistribution }: Props) {
  const [selected, setSelected] = useState<SourceDistribution | null>(null);
  const list = useQuery({ queryKey: queryKeys.sourceDistributions(repoId), queryFn: () => fetchSourceDistributions(repoId ?? undefined), staleTime: 15_000 });
  const detail = useQuery({ queryKey: ["source-distribution", selected?.distribution_id], queryFn: () => { if (!selected) throw new Error("Select a source distribution"); return fetchSourceDistribution(selected.distribution_id); }, enabled: Boolean(selected) });

  useEffect(() => {
    if (!initialDistributionId || !list.data) return;
    const match = list.data.distributions.find((item) => item.distribution_id === initialDistributionId);
    if (match) setSelected(match);
  }, [initialDistributionId, list.data]);

  return <FullPageDrawer
    open
    onClose={onClose}
    title="Scenario source"
    ariaLabel="Source distributions"
    closeLabel="Close source distributions"
    headerExtra={<p className="text-sm text-app-muted-foreground">Verified exports from the repository workspace. GCT applies one only after your confirmation.</p>}
    contentClassName="min-h-0 p-0"
    testId="source-distributions-panel"
  >
      <div className="grid min-h-0 md:grid-cols-[19rem_1fr]">
        <aside className="min-h-0 overflow-y-auto border-b border-slate-800 p-3 md:border-b-0 md:border-r"><div className="mb-3 flex items-center justify-between"><span className="text-xs font-medium uppercase tracking-wide text-slate-500">Candidates</span><button onClick={() => list.refetch()} className="rounded p-1 text-app-muted-foreground hover:bg-app-surface-muted" aria-label="Refresh distributions"><RefreshCw className={`h-4 w-4 ${list.isFetching ? "animate-spin" : ""}`} /></button></div>
          {list.isLoading && <p className="p-3 text-sm text-app-muted-foreground">Loading authoritative records…</p>}
          {list.isError && <div className="rounded-lg border border-amber-800 bg-amber-950/40 p-3 text-sm text-amber-200">Source-ramp unavailable. Try again when the owner is online.</div>}
          {!list.isLoading && !list.isError && (list.data?.distributions.length ?? 0) === 0 && <div className="rounded-lg border border-slate-800 p-4 text-sm text-app-muted-foreground"><p className="font-medium text-slate-200">No distribution exists</p><p className="mt-1">Start Share source in the authoritative source-ramp workflow.</p></div>}
          <div className="space-y-2">{list.data?.distributions.map((item) => <button key={item.distribution_id} onClick={() => { setSelected(item); onSelectDistribution?.(item.distribution_id); }} className={`w-full rounded-lg border p-3 text-left transition ${selected?.distribution_id === item.distribution_id ? "border-cyan-500 bg-cyan-950/30" : "border-slate-800 bg-app-background/40 hover:border-slate-600"}`}><div className="flex items-center justify-between gap-2"><span className="truncate font-medium text-slate-100">{item.target_id || item.scenario || "Unnamed source"}</span><span className="text-[10px] uppercase text-app-muted-foreground">{statusLabel(item.publication_status)}</span></div><p className="mt-1 text-xs text-slate-500">{statusLabel(item.target_kind || "scenario")}</p><p className="mt-2 font-mono text-xs text-slate-500">{item.distribution_id}</p><p className="mt-1 text-xs text-app-muted-foreground">artifact {short(item.artifact_digest)} · {statusLabel(item.drift_state)}</p></button>)}</div>
        </aside>
        <main className="min-h-0 overflow-y-auto p-5">{!selected && <div className="flex h-full min-h-56 items-center justify-center text-center text-sm text-app-muted-foreground"><div><p className="text-base text-slate-200">Select an exact candidate</p><p className="mt-1">Approval, publication, and destination read-back remain separate.</p></div></div>}
          {selected && detail.isLoading && <p className="text-sm text-app-muted-foreground">Reading evidence…</p>}
          {selected && detail.isError && <div className="rounded-lg border border-amber-800 bg-amber-950/40 p-4 text-sm text-amber-200">This distribution is temporarily unavailable. The list record is not treated as current.</div>}
          {detail.data && <DistributionDetail data={detail.data} activeRepositoryId={repoId} />}
        </main>
      </div>
  </FullPageDrawer>;
}

function DistributionDetail({ data, activeRepositoryId }: { data: SourceDistributionDetailResponse; activeRepositoryId?: string | null }) {
  const d = data;
  const item = d.distribution;
  const fields = [["source", item.source_digest], ["closure", item.closure_digest], ["layout profile", item.layout_profile || "legacy Vrooli workspace slice"], ["recipe", item.recipe_digest], ["policy", item.policy_digest], ["artifact", item.artifact_digest], ["verification receipt", item.verification_receipt], ["Deployment Manager decision", item.deployment_manager_decision]];
  const targetKind = item.target_kind || "scenario";
  const targetId = item.target_id || item.scenario;
  return <div className="space-y-5">{d.unavailable_reason && <div role="status" className="rounded-lg border border-amber-800 bg-amber-950/40 p-3 text-sm text-amber-200">Some source evidence is unavailable: {d.unavailable_reason}</div>}<div className="flex flex-wrap items-start justify-between gap-3"><div><h3 className="text-lg font-semibold text-slate-100">{targetId}</h3><p className="mt-1 text-xs text-slate-500">{statusLabel(targetKind)} source target</p><p className="font-mono text-xs text-slate-500">{item.distribution_id}</p></div><div className="flex gap-2 text-xs"><span className="rounded-full bg-emerald-950 px-3 py-1 text-emerald-300">verification: {statusLabel(item.verification_status)}</span><span className="rounded-full bg-amber-950 px-3 py-1 text-amber-300">publication: {statusLabel(item.publication_status)}</span></div></div>
    <section><h4 className="mb-2 text-xs font-medium uppercase tracking-wide text-slate-500">Exact candidate tuple</h4><div className="grid gap-2 sm:grid-cols-2">{fields.map(([label, value]) => <div key={label} className="rounded-lg border border-slate-800 bg-app-background/40 p-3"><p className="text-xs text-slate-500">{label}</p><p className="mt-1 break-all font-mono text-xs text-slate-200">{value || "not recorded"}</p></div>)}</div></section>
    <section><h4 className="mb-2 text-xs font-medium uppercase tracking-wide text-slate-500">Contents & obligations</h4><div className="space-y-2 text-sm text-slate-300"><p>{d.contents?.length ?? 0} admitted items · {d.exclusions?.length ?? 0} excluded items</p>{d.contents?.length > 0 && <div className="grid gap-1 sm:grid-cols-2">{d.contents.slice(0, 40).map((x) => <div key={x.path} className="rounded border border-slate-800 px-2 py-1 text-xs"><span className="text-cyan-300">{x.category}</span> <span className="text-app-muted-foreground">{x.path}</span></div>)}</div>}{d.exclusions?.map((x) => <div key={x.path} className="rounded border border-amber-900/60 bg-amber-950/20 px-2 py-1 text-xs text-amber-200">excluded · {x.category} · {x.path} · {x.safe_reason}</div>)}{d.runtime_requirements?.length > 0 && <p className="text-xs text-app-muted-foreground">Runtime requirements: {d.runtime_requirements.join(", ")}</p>}{d.unresolved_obligations?.length > 0 && <p className="text-xs text-amber-300">Unresolved: {d.unresolved_obligations.join(", ")}</p>}</div></section>
    <section className="grid gap-3 sm:grid-cols-2"><div className="rounded-lg border border-slate-800 p-4"><h4 className="text-sm font-medium text-slate-200">Publication handoff</h4><p className="mt-2 text-xs text-app-muted-foreground">{d.handoff?.human_action ?? "Handoff unavailable"}</p><p className="mt-2 text-xs text-app-muted-foreground">Status: {statusLabel(d.handoff?.status ?? item.publication_status)}</p><p className="mt-1 text-xs text-app-muted-foreground">Read-back: {d.handoff?.readback_oracle ?? "Exact destination evidence required"}</p><p className="mt-2 text-xs font-medium text-amber-300">Approval is not publication.</p></div><div className="rounded-lg border border-slate-800 p-4"><h4 className="text-sm font-medium text-slate-200">Drift</h4><p className="mt-2 text-sm text-slate-300">{statusLabel(d.drift?.state ?? item.drift_state)}</p><p className="mt-1 text-xs text-app-muted-foreground">Source changed: {d.drift?.source_changed ? "yes" : "no"} · Destination changed: {d.drift?.destination_changed ? "yes" : "no"}</p>{d.drift?.actions?.map((a: string) => <p key={a} className="mt-1 text-xs text-amber-300">{a}</p>)}</div></section>
    <SourceMirrorAction key={item.distribution_id} distributionId={item.distribution_id} targetLabel={`${targetKind}: ${targetId}`} layoutProfile={item.layout_profile} verificationStatus={item.verification_status} activeRepositoryId={activeRepositoryId} />
    <footer className="flex flex-wrap items-center gap-3 border-t border-slate-800 pt-4 text-xs text-slate-500"><span>authority: {item.source_of_truth || "scenario-to-repository"}</span><span>freshness: {item.freshness || "unknown"}</span>{item.workflow_url && <a href={item.workflow_url} target="_blank" rel="noreferrer" className="inline-flex items-center gap-1 text-cyan-300 hover:text-cyan-200">Open authoritative workflow <ExternalLink className="h-3 w-3" /></a>}</footer>
  </div>;
}
