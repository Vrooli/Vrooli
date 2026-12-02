import { useState } from "react";
import { Ban, BookOpen, Bot, FileDiff, FileText, GitCommitHorizontal, List, Lock, Pencil, RefreshCw, Star, Undo2 } from "lucide-react";
import type { ReleaseArea, ReleaseFactSheet, ReleaseSource } from "@vrooli/proto-types/git-control-tower/v1/release/release_pb";
import { AreaNetDiff } from "./AreaNetDiff";
import type { DeskController } from "./useReleaseDesk";
import { useAreaDetail } from "./useReleaseDesk";
import { markArea, startAreaSummaries } from "./api";
import { areaName, byImpact, changeLabel, duration, formatCount, percent, shortDate } from "./model";
import { buttonClass, Card, Chip, Ref, SectionLabel, StatusBadge, SummaryStateIcon } from "./parts";

const SOURCE_ICON: Record<string, JSX.Element> = {
  doc: <FileText className="h-3.5 w-3.5" />,
  readme: <FileText className="h-3.5 w-3.5" />,
  prd: <FileText className="h-3.5 w-3.5" />,
  facts: <List className="h-3.5 w-3.5" />,
  commits: <GitCommitHorizontal className="h-3.5 w-3.5" />,
  commit: <GitCommitHorizontal className="h-3.5 w-3.5" />,
  session: <Bot className="h-3.5 w-3.5" />,
  plan: <BookOpen className="h-3.5 w-3.5" />,
  journal: <BookOpen className="h-3.5 w-3.5" />,
};

export function sourceIcon(kind: string) {
  return SOURCE_ICON[kind] ?? <FileText className="h-3.5 w-3.5" />;
}

function Stat({ value, label, detail }: { value: string; label: string; detail?: string }) {
  return (
    <Card className="min-w-0">
      <div className="text-xl font-semibold tabular-nums text-slate-100">{value}</div>
      <div className="text-[11px] text-slate-500">{label}</div>
      {detail && <div className="mt-2 text-[11px] text-slate-400">{detail}</div>}
    </Card>
  );
}

/** Area tab with no area selected: the no-AI snapshot. */
export function SnapshotOverview({ controller, onSelect }: { controller: DeskController; onSelect: (key: string) => void }) {
  const desk = controller.desk;
  if (!desk) return null;
  const t = desk.totals;
  const largest = [...desk.areas].sort(byImpact).slice(0, 6);
  const summarized = desk.areas.some((a) => a.summaryState === "summarized");
  return (
    <div className="mx-auto max-w-4xl space-y-4 p-4 sm:p-6" data-testid="release-snapshot">
      <div>
        <h2 className="text-lg font-semibold text-slate-100">{summarized ? "Snapshot" : "Snapshot ready"}</h2>
        <p className="mt-1 text-sm leading-relaxed text-slate-400">
          Both commits are pinned and every changed file is grouped into an area. Each area has a fact sheet built without AI.{!summarized && " Start the summaries when you are ready."}
        </p>
      </div>
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Stat value={formatCount(t?.commits)} label={`commits on ${desk.head?.ref}, not on ${desk.base?.ref}`} />
        <Stat value={formatCount(t?.areas)} label="areas changed" detail={`${t?.newAreas ?? 0} new · ${t?.changedAreas ?? 0} changed · ${t?.removedAreas ?? 0} removed`} />
        <Stat value={formatCount(t?.filesChanged)} label="files changed" detail={`+${formatCount(t?.linesAdded)} −${formatCount(t?.linesRemoved)} lines`} />
        <Stat value={percent(t?.commitsWithoutDescription ?? 0, t?.commits ?? 0)} label="commits with no description" detail="so areas are read, not commits" />
      </div>
      <div className="grid gap-3 lg:grid-cols-2">
        <Card>
          <SectionLabel>Each area summary reads</SectionLabel>
          <ul className="space-y-1.5 text-sm text-slate-300">
            <li className="flex items-center gap-2"><FileText className="h-3.5 w-3.5 text-slate-500" />README and PRD changes between the two commits</li>
            <li className="flex items-center gap-2"><List className="h-3.5 w-3.5 text-slate-500" />New and removed commands, API methods and UI pages</li>
            <li className="flex items-center gap-2"><Bot className="h-3.5 w-3.5 text-slate-500" />Agent Manager sessions that touched the area</li>
            <li className="flex items-center gap-2"><BookOpen className="h-3.5 w-3.5 text-slate-500" />Journal work-records and plans that name it</li>
            <li className="flex items-center gap-2"><GitCommitHorizontal className="h-3.5 w-3.5 text-slate-500" />Commit titles, grouped into series</li>
          </ul>
        </Card>
        <Card>
          <SectionLabel>Style learned from</SectionLabel>
          <div className="flex flex-wrap gap-2">
            {desk.styleExamples.map((s) => <Ref key={s.version + s.source}>{s.version}{s.source ? ` · ${s.source}` : ""}</Ref>)}
            {desk.styleExamples.length === 0 && <span className="text-xs text-slate-500">Built-in examples</span>}
          </div>
          <p className="mt-2 text-sm leading-relaxed text-slate-400">{desk.styleExamples[0]?.description || "Themed sections with a tagline, bold-label bullets, then Getting started, Road ahead and Contributors."}</p>
          <p className="mt-3 flex items-center gap-1.5 text-[11px] text-slate-500"><Lock className="h-3 w-3" />Saved release files in docs/releases become examples next time.</p>
        </Card>
      </div>
      <Card className="p-0">
        <div className="flex items-center justify-between border-b border-slate-800 px-4 py-2.5"><SectionLabel right="by changed lines">Largest areas</SectionLabel></div>
        <ul>
          {largest.map((row) => {
            const { prefix, name } = areaName(row);
            return (
              <li key={row.key} className="border-b border-slate-800/60 last:border-0">
                <button type="button" onClick={() => onSelect(row.key)} className="grid w-full grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-3 px-4 py-2 text-left hover:bg-slate-800/40 sm:grid-cols-[auto_minmax(0,14rem)_minmax(0,1fr)_auto]">
                  <StatusBadge change={row.change} />
                  <span className="truncate font-mono text-xs text-slate-200"><span className="text-slate-500">{prefix}</span>{name}</span>
                  <span className="hidden truncate text-sm text-slate-300 sm:block">{row.tagline || ""}</span>
                  <span className="text-[11px] text-slate-500">{row.summaryState === "summarized" ? "summarized" : "fact sheet ready"}</span>
                </button>
              </li>
            );
          })}
        </ul>
      </Card>
    </div>
  );
}

function FactSheet({ facts }: { facts: ReleaseFactSheet }) {
  const rows: Array<[string, string]> = [];
  const files = [facts.filesAdded && `${formatCount(facts.filesAdded)} added`, facts.filesModified && `${formatCount(facts.filesModified)} changed`, facts.filesDeleted && `${formatCount(facts.filesDeleted)} removed`].filter(Boolean).join(" · ");
  rows.push(["Files", files || "—"]);
  rows.push(["Lines", `+${formatCount(facts.linesAdded)} −${formatCount(facts.linesRemoved)}`]);
  rows.push(["Commits", `${formatCount(facts.commits)}${facts.commitsWithoutDescription ? ` · ${facts.commitsWithoutDescription} without description` : ""}`]);
  const delta = (d?: { before: number; after: number }) => (d && (d.before || d.after) ? (d.before === 0 ? `+${d.after}` : `${d.before} → ${d.after}`) : "");
  if (delta(facts.cliCommands)) rows.push(["CLI commands", delta(facts.cliCommands)]);
  if (delta(facts.apiMethods)) rows.push(["API methods", delta(facts.apiMethods)]);
  if (delta(facts.uiPages)) rows.push(["UI pages", delta(facts.uiPages)]);
  if (delta(facts.tests)) rows.push(["Tests", delta(facts.tests)]);
  const max = Math.max(1, ...facts.activity.map((b) => b.commits));
  return (
    <Card>
      <SectionLabel>Fact sheet · no AI</SectionLabel>
      <dl className="space-y-1.5 text-sm">
        {rows.map(([k, v]) => <div key={k} className="flex justify-between gap-3"><dt className="text-slate-500">{k}</dt><dd className="text-right tabular-nums text-slate-200">{v}</dd></div>)}
      </dl>
      {facts.series.length > 0 && (
        <div className="mt-3 space-y-1">
          <SectionLabel>Commit series</SectionLabel>
          {facts.series.slice(0, 4).map((s) => <div key={s.firstCommit} className="flex justify-between gap-2 text-xs"><span className="truncate text-slate-300">{s.title}</span><span className="text-slate-500">{s.count} commits</span></div>)}
        </div>
      )}
      {facts.activity.length > 1 && (
        <div className="mt-3">
          <SectionLabel>Commit activity</SectionLabel>
          <div className="flex h-10 items-end gap-0.5" aria-label="Commits per week">
            {facts.activity.map((b) => <span key={b.weekStart} title={`${b.weekStart}: ${b.commits}`} className="w-2 rounded-sm bg-cyan-700" style={{ height: `${Math.max(8, (b.commits / max) * 100)}%` }} />)}
          </div>
          <div className="mt-1 flex justify-between text-[10px] text-slate-500"><span>{shortDate(facts.firstCommitAt)}</span><span>{shortDate(facts.lastCommitAt)}</span></div>
        </div>
      )}
    </Card>
  );
}

function SourceList({ sources }: { sources: ReleaseSource[] }) {
  return (
    <Card>
      <SectionLabel>Sources</SectionLabel>
      <ol className="space-y-2.5">
        {sources.map((s, i) => (
          <li key={s.id} className="flex gap-2">
            <span className="w-4 shrink-0 text-right text-[11px] text-cyan-400">{i + 1}</span>
            <span className="mt-0.5 shrink-0 text-slate-500">{sourceIcon(s.kind)}</span>
            <span className="min-w-0">
              <span className="block break-all font-mono text-xs text-slate-200">{s.title || s.reference}</span>
              {s.detail && <span className="block text-[11px] text-slate-500">{s.detail}</span>}
            </span>
          </li>
        ))}
        {sources.length === 0 && <li className="text-xs text-slate-500">No sources yet.</li>}
      </ol>
    </Card>
  );
}

function SummaryCard({ area, onEdit }: { area: ReleaseArea; onEdit: () => void }) {
  const summary = area.summary;
  const index = new Map(area.sources.map((s, i) => [s.id, i + 1]));
  if (!summary || (!summary.tagline && summary.claims.length === 0)) {
    return (
      <Card>
        <div className="flex items-center justify-between"><SectionLabel>Summary</SectionLabel><button type="button" className={buttonClass.ghost} onClick={onEdit}><Pencil className="h-3 w-3" />Write one</button></div>
        <p className="text-sm text-slate-400">{summary?.state === "running" || summary?.state === "queued" ? "Summarizing…" : "No summary yet. The fact sheet is ready."}</p>
      </Card>
    );
  }
  return (
    <Card>
      <div className="flex items-center justify-between"><SectionLabel>{summary.manual ? "Your summary" : "Summary"}</SectionLabel><button type="button" className={buttonClass.ghost} onClick={onEdit}><Pencil className="h-3 w-3" />Edit</button></div>
      {summary.tagline && <p className="text-sm font-medium text-slate-200">{summary.tagline}</p>}
      <p className="mt-1 text-[15px] leading-relaxed text-slate-200">
        {summary.claims.map((c, i) => (
          <span key={i}>
            {c.text}
            {c.sourceIds.length > 0 && <sup className="ml-0.5 text-[10px] text-cyan-400">{c.sourceIds.map((id) => index.get(id) ?? id).join(",")}</sup>}{" "}
          </span>
        ))}
      </p>
      {summary.unknowns.length > 0 && (
        <div className="mt-3 border-t border-slate-800 pt-2 text-xs text-slate-500">Not clear from the evidence: {summary.unknowns.join(" · ")}</div>
      )}
    </Card>
  );
}

/** Area tab with an area selected. */
export function AreaDetail({ controller, areaKey, compact = false }: { controller: DeskController; areaKey: string; compact?: boolean }) {
  const { desk, ref, run, busy } = controller;
  const detail = useAreaDetail(ref, areaKey, desk?.revision);
  const [netDiffArea, setNetDiffArea] = useState<string | null>(null);
  const [editing, setEditing] = useState(false);
  const [text, setText] = useState("");
  const area = detail.data;
  const row = area?.row ?? desk?.areas.find((a) => a.key === areaKey);
  if (!row) return <p className="p-6 text-sm text-slate-500">{detail.isLoading ? "Loading area…" : "This area is not in the comparison."}</p>;
  const { prefix, name } = areaName(row);
  const summary = area?.summary;
  const failed = summary?.state === "failed";
  const mark = (change: Parameters<typeof markArea>[2], label: string) => run(label, (revision) => markArea(ref, row.key, change, revision));
  const redo = (tier: "fast" | "strong") => run("redo", () => startAreaSummaries(ref, tier, [row.key]));
  const actions = (
    <div className={compact ? "sticky bottom-0 z-10 mt-auto flex w-full shrink-0 flex-wrap items-center justify-around border-t border-slate-800 bg-slate-950 px-1 py-2" : "flex flex-wrap items-center gap-2"}>
          <button type="button" className={buttonClass.ghost} onClick={() => mark({ highlighted: !row.highlighted }, "mark")} disabled={Boolean(busy)} aria-pressed={row.highlighted}><Star className="h-3.5 w-3.5" />{row.highlighted ? "Unstar" : "Highlight"}</button>
          <button type="button" className={buttonClass.ghost} onClick={() => mark({ excluded: !row.excluded }, "mark")} disabled={Boolean(busy)} aria-pressed={row.excluded}>{row.excluded ? <Undo2 className="h-3.5 w-3.5" /> : <Ban className="h-3.5 w-3.5" />}{row.excluded ? "Include" : "Exclude"}</button>
          <button type="button" className={buttonClass.ghost} onClick={() => setNetDiffArea(netDiffArea === row.key ? null : row.key)} aria-expanded={netDiffArea === row.key}><FileDiff className="h-3.5 w-3.5" />Net diff</button>
          <button type="button" className={buttonClass.ai} onClick={() => redo("fast")} disabled={Boolean(busy) || row.summaryState === "running"} data-testid="release-area-redo"><RefreshCw className="h-3.5 w-3.5" />Redo</button>
        </div>
  );
  return (
    <>
    <div className="space-y-4 p-4 sm:p-6" data-testid="release-area-detail">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-2">
            <StatusBadge change={row.change} size="md" />
            <h2 className="break-all font-mono text-base font-semibold text-slate-100"><span className="text-slate-500">{prefix}</span>{name}</h2>
            <Chip tone={row.change === "new" ? "emerald" : row.change === "removed" ? "rose" : "amber"}>{changeLabel(row.change)}</Chip>
            {row.highlighted && <Chip tone="amber"><Star className="h-2.5 w-2.5" />Highlighted</Chip>}
            {row.excluded && <Chip><Ban className="h-2.5 w-2.5" />Excluded</Chip>}
          </div>
          <p className="mt-1 flex items-center gap-1.5 text-xs text-slate-500">
            <SummaryStateIcon state={row.summaryState} />
            {summary?.manual ? "Your summary" : summary?.completedAt ? `Summary on the ${summary.tier || "fast"} model · ${duration(summary.durationMs)} · ${area?.sources.length ?? 0} sources${summary.cached ? " · reused" : ""}` : `${formatCount(row.filesChanged)} files · ${formatCount(row.commits)} commits`}
          </p>
        </div>
        {!compact && actions}
      </div>
      {netDiffArea === row.key && desk && <AreaNetDiff key={[desk.id, row.key, desk.mergeBase, desk.head?.commit].join("/")} deskRef={ref} areaKey={row.key} pins={{ expectedMergeBase: desk.mergeBase, expectedHead: desk.head?.commit ?? "" }} />}
      {failed && (
        <div className="rounded-lg border border-rose-800/60 bg-rose-950/30 p-3 text-sm text-rose-100" role="alert">
          <p className="font-medium">{summary?.error || "The summary was not used."}</p>
          <p className="mt-1 text-xs text-rose-200/80">Nothing from the rejected result reaches the draft. Retry on the strong model, or write the summary yourself.</p>
          <div className="mt-2 flex gap-2">
            {(summary?.retryable ?? true) && <button type="button" className={buttonClass.ai} onClick={() => redo("strong")} disabled={Boolean(busy)}>Retry on strong model</button>}
            <button type="button" className={buttonClass.secondary} onClick={() => { setText(""); setEditing(true); }}>Write it myself</button>
          </div>
        </div>
      )}
      {editing ? (
        <Card>
          <SectionLabel>Your summary</SectionLabel>
          <textarea className="min-h-28 w-full rounded-md border border-slate-700 bg-slate-950 p-2 text-sm text-slate-100 focus:border-cyan-600 focus:outline-none" value={text} onChange={(e) => setText(e.target.value)} aria-label="Your summary" placeholder="What changed in this area, for a reader of the release notes." />
          <p className="mt-1 text-[11px] text-slate-500">Your text replaces the AI summary for this area and is never overwritten by a rerun.</p>
          <div className="mt-2 flex gap-2">
            <button type="button" className={buttonClass.primary} disabled={!text.trim() || Boolean(busy)} onClick={async () => { if (await mark({ manualSummary: text.trim() }, "mark")) setEditing(false); }}>Save summary</button>
            {summary?.manual && <button type="button" className={buttonClass.secondary} onClick={async () => { if (await mark({ clearManualSummary: true }, "mark")) setEditing(false); }}>Use the AI summary</button>}
            <button type="button" className={buttonClass.ghost} onClick={() => setEditing(false)}>Cancel</button>
          </div>
        </Card>
      ) : area ? (
        <SummaryCard area={area} onEdit={() => { setText(area.manualSummary || [summary?.tagline, ...(summary?.claims.map((c) => c.text) ?? [])].filter(Boolean).join(" ")); setEditing(true); }} />
      ) : null}
      {area && (
        <div className="grid gap-4 lg:grid-cols-2">
          {area.facts && <FactSheet facts={area.facts} />}
          <SourceList sources={area.sources} />
        </div>
      )}
      {area && area.omissions.length > 0 && (
        <p className="text-[11px] text-slate-500">Left out of the packet: {area.omissions.map((o) => `${o.path} (${o.reason})`).join(" · ")}</p>
      )}
    </div>
    {compact && actions}
    </>
  );
}
