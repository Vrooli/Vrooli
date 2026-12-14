import { useId, useLayoutEffect, useRef, useState } from "react";
import { Ban, BookOpen, Bot, FileDiff, FileText, GitCommitHorizontal, List, Lock, Pencil, RefreshCw, Star, Undo2 } from "lucide-react";
import type { ReleaseArea, ReleaseAreaRow, ReleaseFactSheet, ReleaseSource } from "@vrooli/proto-types/git-control-tower/v1/release/release_pb";
import { useSessionState } from "../../hooks/useSessionState";
import { AreaNetDiff } from "./AreaNetDiff";
import type { DeskController } from "./useReleaseDesk";
import { useAreaDetail } from "./useReleaseDesk";
import { errorMessage, markArea, startAreaSummaries } from "./api";
import { areaName, jobIsActive, changeLabel, duration, formatCount, percent, shortDate } from "./model";
import { buttonClass, Card, Chip, ReadError, Ref, SectionLabel, StatusBadge, SummaryStateIcon } from "./parts";

import { SourceEvidence } from "./SourceEvidence";

function Stat({ value, label, detail }: { value: string; label: string; detail?: string }) {
  return (
    <div className="min-w-0 bg-app-background px-4 py-3">
      <div className="text-xl font-semibold tabular-nums text-slate-100">{value}</div>
      <div className="text-[11px] text-app-muted-foreground">{label}</div>
      {detail && <div className="mt-2 text-[11px] text-app-muted-foreground">{detail}</div>}
    </div>
  );
}

/** Area tab with no area selected: the no-AI snapshot. */
export function SnapshotOverview({ controller, onSelect }: { controller: DeskController; onSelect: (key: string) => void }) {
  const desk = controller.desk;
  if (!desk) return null;
  const t = desk.totals;
  const changedLines = (row: ReleaseAreaRow) => row.linesAdded + row.linesRemoved;
  const largest = [...desk.areas].sort((a, b) => Number(changedLines(b) - changedLines(a)) || a.key.localeCompare(b.key)).slice(0, 6);
  const summarized = desk.areas.some((a) => a.summaryState === "summarized");
  return (
    <div className="mx-auto max-w-4xl space-y-4 p-4 sm:p-6" data-testid="release-snapshot">
      <div>
        <h2 className="text-lg font-semibold text-slate-100">{summarized ? "Snapshot" : "Snapshot ready"}</h2>
        <p className="mt-1 text-sm leading-relaxed text-app-muted-foreground">
          Inspect the changes between the pinned commits. Select an area to review its fact sheet and sources.
        </p>
      </div>
      <div className="grid grid-cols-2 gap-px overflow-hidden rounded-lg border border-slate-800 bg-app-surface-muted lg:grid-cols-4">
        <Stat value={formatCount(t?.commits)} label={`commits on ${desk.head?.ref}, not on ${desk.base?.ref}`} />
        <Stat value={formatCount(t?.areas)} label="areas changed" detail={`${t?.newAreas ?? 0} new · ${t?.changedAreas ?? 0} changed · ${t?.removedAreas ?? 0} removed`} />
        <Stat value={formatCount(t?.filesChanged)} label="files changed" detail={`+${formatCount(t?.linesAdded)} −${formatCount(t?.linesRemoved)} lines`} />
        <Stat value={percent(t?.commitsWithoutDescription ?? 0, t?.commits ?? 0)} label="commits with no description" />
      </div>
      <div className="overflow-hidden rounded-lg border border-slate-800">
        <div className="flex items-baseline justify-between border-b border-slate-800 px-4 py-3"><h3 className="font-semibold text-slate-200">Largest areas</h3><span className="text-xs text-app-muted-foreground">Changed lines</span></div>
        <ul>
          {largest.map((row) => {
            const { prefix, name } = areaName(row);
            return (
              <li key={row.key} className="border-b border-slate-800/60 last:border-0">
                <button type="button" onClick={() => onSelect(row.key)} className="grid w-full grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-3 px-4 py-2 text-left hover:bg-app-surface-muted/40 sm:grid-cols-[auto_minmax(0,14rem)_minmax(0,1fr)_auto]">
                  <StatusBadge change={row.change} />
                  <span className="truncate font-mono text-xs text-slate-200"><span className="text-app-muted-foreground">{prefix}</span>{name}</span>
                  <span className="hidden truncate text-sm text-slate-300 sm:block">{row.tagline || ""}</span>
                  <span className="text-xs tabular-nums text-app-muted-foreground">{formatCount(changedLines(row))}</span>
                </button>
              </li>
            );
          })}
        </ul>
      </div>
      <details className="rounded-lg border border-slate-800">
        <summary className="cursor-pointer px-4 py-3 text-sm text-slate-300">Summary sources and writing style</summary>
        <div className="grid gap-4 border-t border-slate-800 p-4 lg:grid-cols-2">
        <div>
          <SectionLabel>Each area summary reads</SectionLabel>
          <ul className="space-y-1.5 text-sm text-slate-300">
            <li className="flex items-center gap-2"><FileText className="h-3.5 w-3.5 text-app-muted-foreground" />README and PRD changes between the two commits</li>
            <li className="flex items-center gap-2"><List className="h-3.5 w-3.5 text-app-muted-foreground" />New and removed commands, API methods and UI pages</li>
            <li className="flex items-center gap-2"><Bot className="h-3.5 w-3.5 text-app-muted-foreground" />Agent Manager sessions that touched the area</li>
            <li className="flex items-center gap-2"><BookOpen className="h-3.5 w-3.5 text-app-muted-foreground" />Journal work-records and plans that name it</li>
            <li className="flex items-center gap-2"><GitCommitHorizontal className="h-3.5 w-3.5 text-app-muted-foreground" />Commit titles, grouped into series</li>
          </ul>
        </div>
        <div>
          <SectionLabel>Style learned from</SectionLabel>
          <div className="flex flex-wrap gap-2">
            {desk.styleExamples.map((s) => <Ref key={s.version + s.source}>{s.version}{s.source ? ` · ${s.source}` : ""}</Ref>)}
            {desk.styleExamples.length === 0 && <span className="text-xs text-app-muted-foreground">Built-in examples</span>}
          </div>
          <p className="mt-2 text-sm leading-relaxed text-app-muted-foreground">{desk.styleExamples[0]?.description || "Themed sections with a tagline, bold-label bullets, then Getting started, Road ahead and Contributors."}</p>
          <p className="mt-3 flex items-center gap-1.5 text-[11px] text-app-muted-foreground"><Lock className="h-3 w-3" />Saved release files in docs/releases become examples next time.</p>
        </div>
      </div>
      </details>
    </div>
  );
}

function FactSheet({ facts }: { facts: ReleaseFactSheet }) {
  const rows: Array<[string, string]> = [];
  const files = [facts.filesAdded && `${formatCount(facts.filesAdded)} added`, facts.filesModified && `${formatCount(facts.filesModified)} changed`, facts.filesRenamed && `${formatCount(facts.filesRenamed)} renamed`, facts.filesDeleted && `${formatCount(facts.filesDeleted)} removed`].filter(Boolean).join(" · ");
  rows.push(["Files", files || "—"]);
  rows.push(["Lines", `+${formatCount(facts.linesAdded)} −${formatCount(facts.linesRemoved)}`]);
  rows.push(["Commits", `${formatCount(facts.commits)}${facts.commitsWithoutDescription ? ` · ${facts.commitsWithoutDescription} without description` : ""}`]);
  const delta = (d?: { before: number; after: number }) => (d && (d.before || d.after) ? (d.before === 0 ? `+${d.after}` : `${d.before} → ${d.after}`) : "");
  for (const [label, counts] of [["CLI commands", facts.cliCommands], ["API methods", facts.apiMethods], ["UI pages", facts.uiPages], ["Tests", facts.tests]] as const) {
    const change = delta(counts);
    if (change) rows.push([label, change]);
  }
  const max = Math.max(1, ...facts.activity.map((b) => b.commits));
  return (
    <Card>
      <SectionLabel>Fact sheet · no AI</SectionLabel>
      <dl className="space-y-1.5 text-sm">
        {rows.map(([k, v]) => <div key={k} className="flex justify-between gap-3"><dt className="text-app-muted-foreground">{k}</dt><dd className="text-right tabular-nums text-slate-200">{v}</dd></div>)}
      </dl>
      {facts.series.length > 0 && (
        <div className="mt-3 space-y-1">
          <SectionLabel>Commit series</SectionLabel>
          {facts.series.slice(0, 4).map((s) => <div key={s.firstCommit} className="flex justify-between gap-2 text-xs"><span className="truncate text-slate-300">{s.title}</span><span className="text-app-muted-foreground">{s.count} commits</span></div>)}
        </div>
      )}
      {facts.activity.length > 1 && (
        <div className="mt-3">
          <SectionLabel>Commit activity</SectionLabel>
          <div className="flex h-10 items-end gap-0.5" aria-label="Commits per week">
            {facts.activity.map((b) => { const height = Math.max(8, (b.commits / max) * 100); return <span key={b.weekStart} title={`${b.weekStart}: ${b.commits}`} className="flex h-full w-2 items-end"><svg aria-hidden="true" className="h-full w-full" viewBox="0 0 1 100" preserveAspectRatio="none"><rect className="fill-cyan-700" y={100 - height} width="1" height={height} /></svg></span>; })}
          </div>
          <div className="mt-1 flex justify-between text-[10px] text-app-muted-foreground"><span>{shortDate(facts.firstCommitAt)}</span><span>{shortDate(facts.lastCommitAt)}</span></div>
        </div>
      )}
    </Card>
  );
}

type CitationOrigin = { source: string; buttonId: string };
function SourceList({ sources, listId, origin }: { sources: ReleaseSource[]; listId: string; origin: CitationOrigin | null }) {
  return (
    <Card>
      <SectionLabel>Sources</SectionLabel>
      <ol className="space-y-2.5">
        {sources.map((s, i) => (
          <li key={s.id} id={`${listId}-${i + 1}`} tabIndex={-1} className="flex scroll-my-4 gap-2 rounded focus:outline focus:outline-2 focus:outline-cyan-500">
            <span className="w-4 shrink-0 text-right text-[11px] text-app-primary">{i + 1}</span>
            <div className="min-w-0 flex-1">
              <SourceEvidence source={s} />
              {origin?.source === s.id && <button type="button" className="mt-1 rounded px-1 py-1 text-xs text-sky-300 hover:underline" onClick={() => document.getElementById(origin.buttonId)?.focus()}>Return to claim</button>}
            </div>
          </li>
        ))}
        {sources.length === 0 && <li className="text-xs text-app-muted-foreground">No sources yet.</li>}
      </ol>
    </Card>
  );
}

function SummaryCard({ area, onEdit, listId, onCite }: { area: ReleaseArea; onEdit: () => void; listId: string; onCite: (origin: CitationOrigin) => void }) {
  const summary = area.summary;
  const index = new Map(area.sources.map((s, i) => [s.id, i + 1]));
  if (area.manualSummary) return (
    <Card>
      <div className="flex items-center justify-between"><SectionLabel>Your summary</SectionLabel><button type="button" className={buttonClass.ghost} onClick={onEdit}><Pencil className="h-3 w-3" />Edit</button></div>
      <p className="whitespace-pre-wrap [overflow-wrap:anywhere] text-sm leading-relaxed text-slate-200">{area.manualSummary}</p>
    </Card>
  );
  if (!summary || (!summary.tagline && summary.claims.length === 0)) {
    return (
      <Card>
        <div className="flex items-center justify-between"><SectionLabel>Summary</SectionLabel><button type="button" className={buttonClass.ghost} onClick={onEdit}><Pencil className="h-3 w-3" />Write one</button></div>
        <p className="text-sm text-app-muted-foreground">{jobIsActive(summary?.state) ? "Summarizing…" : "No summary yet. The fact sheet is ready."}</p>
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
            {c.sourceIds.length > 0 && <sup className="ml-1 inline-flex gap-0.5 text-[11px] text-cyan-300">{c.sourceIds.map(id => {
              const number = index.get(id);
              if (!number) return <span key={id} className="text-amber-300" title="Source unavailable">{id}</span>;
              const target = `${listId}-${number}`;
              const buttonId = `${listId}-claim-${i}-source-${number}`;
              return <button key={id} id={buttonId} type="button" aria-label={`Show source ${number}`} aria-controls={target} onClick={() => { onCite({ source: id, buttonId }); document.getElementById(target)?.focus(); }} className="min-h-6 min-w-6 rounded text-center leading-6 underline hover:bg-app-surface-muted">{number}</button>;
            })}</sup>}{" "}
          </span>
        ))}
      </p>
      {summary.unknowns.length > 0 && (
        <div className="mt-3 border-t border-slate-800 pt-2 text-xs text-app-muted-foreground">Not clear from the evidence: {summary.unknowns.join(" · ")}</div>
      )}
    </Card>
  );
}

/** Area tab with an area selected. */
export function AreaDetail({ controller, areaKey, compact = false }: { controller: DeskController; areaKey: string; compact?: boolean }) {
  const { desk, ref, run, busy } = controller;
  const detail = useAreaDetail(ref, areaKey, desk?.revision);
  const sourceListId = useId();
  const [origin, setOrigin] = useState<CitationOrigin | null>(null);
  const [diffOpen, setDiffOpen] = useState(false);
  const draftKey = "gct.release-desk.summary." + JSON.stringify([ref.repositoryId, ref.deskId, areaKey]);
  const [edit, setEdit] = useSessionState<{ text: string; base: string; manual: boolean } | null>(draftKey, null);
  const visibleEdit = useRef(edit);
  useLayoutEffect(() => {
    visibleEdit.current = edit;
    return () => { visibleEdit.current = null; };
  }, [draftKey, edit]);
  const area = detail.data;
  const row = desk?.areas.find((a) => a.key === areaKey) ?? (detail.isPlaceholderData ? undefined : area?.row);
  const detailStatus = detail.error
    ? <ReadError message={errorMessage(detail.error)} label="Retry area details" retry={() => void detail.refetch()} />
    : detail.isLoading && <p role="status" className="text-sm text-app-muted-foreground">Loading area details…</p>;
  if (!row) return <div className="p-6 text-sm text-app-muted-foreground">{detailStatus || "This area is not in the comparison."}</div>;
  const { prefix, name } = areaName(row);
  const summary = area?.summary;
  const currentSummary = area?.manualSummary || [summary?.tagline, ...(summary?.claims.map((claim) => claim.text) ?? [])].filter(Boolean).join(" ");
  const manual = Boolean(area?.manualSummary);
  const beginEdit = () => setEdit({ text: currentSummary, base: currentSummary, manual });
  const changed = Boolean(area && edit && (edit.base !== currentSummary || edit.manual !== manual));
  const overLimit = Boolean(edit && new TextEncoder().encode(edit.text.trim()).length > 4000);
  const cannotSave = !area || !desk || Boolean(detail.isPlaceholderData || detail.error || busy || changed);
  const saveEdit = async (change: Parameters<typeof markArea>[2]) => {
    if (cannotSave || !desk) return;
    const saved = await run("mark", () => markArea(ref, areaKey, change, desk.revision));
    if (saved && edit && visibleEdit.current === edit) setEdit(null);
  };
  const failed = summary?.state === "failed";
  const admissionFailed = summary?.errorCode === "admission_failed";
  const mark = (change: Parameters<typeof markArea>[2], label: string) => run(label, (revision) => markArea(ref, row.key, change, revision));
  const redo = (tier: "fast" | "strong") => run("redo", () => startAreaSummaries(ref, tier, [row.key]));
  const actions = (
    <div className={compact ? "sticky bottom-0 z-10 mt-auto grid w-full shrink-0 grid-cols-4 gap-1 border-t border-slate-800 bg-app-background p-1 [&>button]:min-h-11 [&>button]:flex-col [&>button]:justify-center [&>button]:gap-1 [&>button]:px-0" : "flex flex-wrap items-center gap-2"}>
          <button type="button" className={buttonClass.ghost} onClick={() => mark({ highlighted: !row.highlighted }, "mark")} disabled={Boolean(busy)} aria-pressed={row.highlighted}><Star className="h-3.5 w-3.5" />{row.highlighted ? "Unhighlight" : "Highlight"}</button>
          <button type="button" className={buttonClass.ghost} onClick={() => mark({ excluded: !row.excluded }, "mark")} disabled={Boolean(busy)} aria-pressed={row.excluded}>{row.excluded ? <Undo2 className="h-3.5 w-3.5" /> : <Ban className="h-3.5 w-3.5" />}{row.excluded ? "Include" : "Exclude"}</button>
          <button type="button" className={buttonClass.ghost} onClick={() => setDiffOpen(!diffOpen)} aria-expanded={diffOpen}><FileDiff className="h-3.5 w-3.5" />Net diff</button>
          <button type="button" className={buttonClass.ai} onClick={() => redo("fast")} disabled={Boolean(busy) || jobIsActive(row.summaryState)} data-testid="release-area-redo"><RefreshCw className="h-3.5 w-3.5" />Redo</button>
        </div>
  );
  return (
    <>
    <div className="space-y-4 p-4 sm:p-6" data-testid="release-area-detail">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-2">
            <h2 className="break-all font-mono text-base font-semibold text-slate-100"><span className="text-app-muted-foreground">{prefix}</span>{name}</h2>
            <Chip tone={row.change === "new" ? "emerald" : row.change === "removed" ? "rose" : "amber"}>{changeLabel(row.change)}</Chip>
            {row.highlighted && <Chip tone="amber"><Star className="h-2.5 w-2.5" />Highlighted</Chip>}
            {row.excluded && <Chip><Ban className="h-2.5 w-2.5" />Excluded</Chip>}
          </div>
          <p className="mt-1 flex items-center gap-1.5 text-xs text-app-muted-foreground">
            <SummaryStateIcon state={row.summaryState} />
            {summary?.manual ? "Your summary" : summary?.completedAt ? `Summary on the ${summary.tier || "fast"} model · ${duration(summary.durationMs)} · ${area?.sources.length ?? 0} sources${summary.cached ? " · reused" : ""}` : `${formatCount(row.filesChanged)} files · ${formatCount(row.commits)} commits`}
          </p>
        </div>
        {!compact && actions}
      </div>
      {diffOpen && desk && <AreaNetDiff key={[desk.id, row.key, desk.mergeBase, desk.head?.commit].join("/")} deskRef={ref} areaKey={row.key} pins={{ expectedMergeBase: desk.mergeBase, expectedHead: desk.head?.commit ?? "" }} />}
      {detailStatus}
      {failed && (
        <div className="rounded-lg border border-rose-800/60 bg-rose-950/30 p-3 text-sm text-rose-100" role="alert">
          <p className="font-medium">{admissionFailed ? "The summary job could not start." : "The summary job failed."}</p>
          {summary?.error && <p className="mt-1 text-xs leading-relaxed text-rose-200/90 [overflow-wrap:anywhere]">{summary.error}</p>}
          <div className="mt-2 flex gap-2">
            {(summary?.retryable ?? true) && <button type="button" className={buttonClass.ai} onClick={() => redo(admissionFailed && summary?.tier !== "strong" ? "fast" : "strong")} disabled={Boolean(busy)}>{admissionFailed ? "Retry summary" : "Retry on strong model"}</button>}
            <button type="button" className={buttonClass.secondary} disabled={Boolean(edit)} onClick={beginEdit}>Write it myself</button>
          </div>
        </div>
      )}
      {edit ? (
        <Card>
          <SectionLabel>Your summary</SectionLabel>
          <textarea className="min-h-28 w-full rounded-md border border-app-border bg-app-background p-2 text-sm text-slate-100 focus:border-cyan-600 focus:outline-none" value={edit.text} disabled={Boolean(busy)} onChange={(e) => setEdit({ ...edit, text: e.target.value })} aria-label="Your summary" placeholder="What changed in this area, for a reader of the release notes." />
          <p className="mt-1 text-[11px] text-app-muted-foreground">Your text replaces the AI summary for this area and is never overwritten by a rerun.</p>
          {changed && <div role="alert" className="mt-2 space-y-2 text-sm text-amber-200">
            <p>The saved summary changed while you were editing.</p>
            <p className="whitespace-pre-wrap [overflow-wrap:anywhere]">{currentSummary || "There is no saved summary."}</p>
            <button type="button" className={buttonClass.secondary} onClick={() => setEdit({ ...edit, base: currentSummary, manual })}>Keep my edit</button>
          </div>}
          {overLimit && <p role="alert" className="mt-2 text-xs text-amber-200">Shorten your summary to 4,000 UTF-8 bytes or fewer.</p>}
          <div className="mt-2 flex flex-wrap gap-2">
            <button type="button" className={buttonClass.primary} disabled={!edit.text.trim() || overLimit || cannotSave} onClick={() => saveEdit({ manualSummary: edit.text.trim() })}>Save summary</button>
            {manual && <button type="button" className={buttonClass.secondary} disabled={cannotSave} onClick={() => saveEdit({ clearManualSummary: true })}>Remove manual summary</button>}
            <button type="button" className={buttonClass.ghost} disabled={Boolean(busy)} onClick={() => setEdit(null)}>Cancel</button>
          </div>
        </Card>
      ) : area && (!failed || summary?.claims.length || summary?.tagline || manual) ? (
        <SummaryCard area={area} listId={sourceListId} onCite={setOrigin} onEdit={beginEdit} />
      ) : null}
      {area && (
        <div className="grid gap-4 lg:grid-cols-2">
          {area.facts && <FactSheet facts={area.facts} />}
          <SourceList sources={area.sources} listId={sourceListId} origin={edit ? null : origin} />
        </div>
      )}
      {area && area.omissions.length > 0 && (
        <p className="text-[11px] text-app-muted-foreground">Left out of the packet: {area.omissions.map((o) => `${o.path} (${o.reason})`).join(" · ")}</p>
      )}
    </div>
    {compact && actions}
    </>
  );
}
