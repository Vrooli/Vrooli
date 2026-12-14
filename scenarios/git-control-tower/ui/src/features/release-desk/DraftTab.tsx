import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { AlertTriangle, Check, ChevronDown, Clock, List, Loader2, Pencil, Sparkles, X } from "lucide-react";
import type { ReleaseDraftBlock, ReleaseDraftSection, ReleaseStage } from "@vrooli/proto-types/git-control-tower/v1/release/release_pb";
import type { DeskController } from "./useReleaseDesk";
import { useAreaDetail } from "./useReleaseDesk";
import { errorMessage, editSection, editTitle, regenerateSection, resolveSectionProposal, writeDraft } from "./api";
import { areaName, jobIsActive, citedAreas, clockTime, sectionLabel, splitHeading } from "./model";
import { buttonClass, ReadError, SectionLabel } from "./parts";
import { useSessionState } from "../../hooks/useSessionState";
import { SourceEvidence } from "./SourceEvidence";
import { useDeskTabs } from "./useDeskTabs";

const draftModes = ["preview", "markdown"] as const;

type Selection = { sectionId: string; blockId: string | null };

type SectionText = { heading: string; markdown: string };
type SectionEdit = SectionText & { base?: SectionText };

function StageFailure({ stage }: { stage?: ReleaseStage }) {
  if (!stage?.error) return null;
  return (
    <div role="alert" className="mx-3 mt-2 rounded-md border border-rose-800/60 bg-rose-950/30 px-3 py-2 text-sm text-rose-200 sm:mx-4">
      <p>{stage.error}</p>
      {stage.errorCode && <p className="mt-1 text-xs text-rose-200/70">Failure: <code>{stage.errorCode}</code>{stage.retryable ? " · GCT will keep checking this execution." : " · This failure is not marked retryable."}</p>}
    </div>
  );
}

function inline(text: string) {
  // The draft carries inline Markdown for `code` and **bold** only.
  const parts = text.split(/(`[^`]+`|\*\*[^*]+\*\*)/g);
  return parts.map((p, i) => (p.startsWith("`") && p.endsWith("`") ? <code key={i} className="rounded bg-app-surface-muted px-1 font-mono text-[0.85em] text-slate-200">{p.slice(1, -1)}</code> : p.startsWith("**") && p.endsWith("**") ? <b key={i} className="font-semibold">{p.slice(2, -2)}</b> : p));
}

function Block({ block, selected, onSelect, onInspect }: { block: ReleaseDraftBlock; selected: boolean; onSelect: () => void; onInspect?: (inspect: boolean) => void }) {
  const cited = block.sourceIds.length > 0;
  const text = (
    <button
      type="button"
      onClick={(event) => { event.stopPropagation(); onSelect(); }}
      onMouseEnter={() => onInspect?.(true)}
      onMouseLeave={() => onInspect?.(false)}
      onFocus={() => onInspect?.(true)}
      onBlur={() => onInspect?.(false)}
      className={`text-left ${cited ? "underline decoration-slate-500 decoration-dashed underline-offset-4 hover:decoration-cyan-400" : "decoration-rose-400"} ${selected ? "bg-cyan-500/10 decoration-cyan-400 decoration-solid" : ""}`}
      title={cited ? "Show the evidence for this sentence" : "No source: flagged at handoff"}
      aria-pressed={selected}
    >
      {inline(block.text)}
    </button>
  );
  if (block.kind === "bullet") {
    return <li className="ml-5 list-disc leading-relaxed text-slate-200">{block.label && <b className="font-semibold text-slate-100">{block.label}: </b>}{text}</li>;
  }
  return <p className="leading-relaxed text-slate-200">{text}</p>;
}

function RegenerateBox({ onRun, busy, onClose }: { onRun: (note: string) => void; busy: boolean; onClose: () => void }) {
  const [note, setNote] = useState("");
  return (
    <div className="mt-2 space-y-2 rounded-md border border-cyan-900/60 bg-cyan-950/20 p-2">
      <textarea className="min-h-14 w-full rounded border border-app-border bg-app-background p-2 text-sm text-slate-100" value={note} onChange={(e) => setNote(e.target.value)} placeholder="What should change? For example: shorter, lead with the phone." aria-label="Note for regeneration" autoFocus />
      <div className="flex items-center gap-2">
        <button type="button" className={buttonClass.ai} disabled={busy} onClick={() => onRun(note)}><Sparkles className="h-3.5 w-3.5" />Regenerate</button>
        <button type="button" className={buttonClass.ghost} onClick={onClose}>Cancel</button>
        <span className="text-[11px] text-app-muted-foreground">You compare before anything replaces your text.</span>
      </div>
    </div>
  );
}

const proposalVersions = ["current", "proposed"] as const;

function MobileProposal({ section, busy, onClose, onResolve }: {
  section: ReleaseDraftSection; busy: boolean; onClose: () => void; onResolve: (accept: boolean) => void;
}) {
  const [version, setVersion] = useState<typeof proposalVersions[number]>("proposed");
  const content = version === "current" ? section : section.proposal;
  const panel = useRef<HTMLDivElement>(null);
  const offsets = useRef({ current: 0, proposed: 0 });
  const tabs = useDeskTabs(proposalVersions, version, (next) => {
    if (panel.current) offsets.current[version] = panel.current.scrollTop;
    setVersion(next);
  }, "release-proposal-version");
  const back = useRef<HTMLButtonElement>(null);
  useEffect(() => { back.current?.focus(); }, []);
  useLayoutEffect(() => { if (panel.current) panel.current.scrollTop = offsets.current[version]; }, [version]);
  if (!content) return null;
  return (
    <div className="flex h-full min-h-0 flex-col" data-testid="release-proposal-compare">
      <header className="border-b border-slate-800 px-3 py-2">
        <div className="flex items-center justify-between gap-2">
          <h2 className="font-semibold text-slate-100">Compare versions</h2>
          <button ref={back} type="button" className={buttonClass.ghost} onClick={onClose}>Back to draft</button>
        </div>
        <div role="tablist" aria-label="Section version" onKeyDown={tabs.onKeyDown} className="mt-1 grid grid-cols-2 rounded-lg bg-app-background p-1">
          {proposalVersions.map((item) => <button key={item} type="button" {...tabs.tabProps(item)} className={`min-h-10 rounded-md text-sm font-medium ${version === item ? "bg-app-surface-muted text-cyan-200" : "text-app-muted-foreground"}`}>{item === "current" ? "Current" : "Proposed"}</button>)}
        </div>
      </header>
      <div ref={panel} id="release-proposal-version" role="tabpanel" aria-labelledby={`release-proposal-version-tab-${version}`} tabIndex={0} className="min-h-0 flex-1 overflow-auto p-4 [overflow-wrap:anywhere]">
        {section.proposal?.note && <details className="mb-4 rounded-md border border-app-border px-3 text-sm text-slate-300"><summary className="cursor-pointer py-2">Regeneration note</summary><p className="whitespace-pre-wrap pb-3">{section.proposal.note}</p></details>}
        {version === "current" && section.editedByOperator && <p className="mb-1 text-xs text-amber-200">Edited by you</p>}
        <h3 className="mb-3 text-lg font-semibold text-slate-100">{content.heading}</h3>
        <div className="whitespace-pre-wrap text-sm leading-relaxed text-slate-200">{inline(content.markdown)}</div>
      </div>
      <footer className="grid grid-cols-2 gap-2 border-t border-app-border bg-app-surface p-3">
        <button type="button" className={`${buttonClass.secondary} min-h-11`} disabled={busy} onClick={() => onResolve(false)}>Keep current</button>
        <button type="button" className={`${buttonClass.primary} min-h-11`} disabled={busy} onClick={() => onResolve(true)}>Use new version</button>
      </footer>
    </div>
  );
}

function ProposalCompare({ section, onResolve, busy }: { section: ReleaseDraftSection; onResolve: (accept: boolean) => void; busy: boolean }) {
  const proposal = section.proposal;
  if (!proposal) return null;
  return (
    <div className="mt-3 rounded-lg border border-cyan-800/60 bg-app-background/60 p-3" data-testid="release-proposal-compare">
      <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
        <span className="text-xs font-semibold text-cyan-200">New version ready{proposal.note ? ` · "${proposal.note}"` : ""}</span>
        <span className="flex gap-2">
          <button type="button" className={buttonClass.primary} disabled={busy} onClick={() => onResolve(true)}>Use new version</button>
          <button type="button" className={buttonClass.secondary} disabled={busy} onClick={() => onResolve(false)}>Keep current</button>
        </span>
      </div>
      <div className="grid gap-3 md:grid-cols-2">
        <div><SectionLabel>Current{section.editedByOperator ? " · your edit" : ""}</SectionLabel><pre className="whitespace-pre-wrap rounded bg-app-surface p-2 text-xs leading-relaxed text-slate-300">{`## ${section.heading}\n\n${section.markdown}`}</pre></div>
        <div><SectionLabel>New</SectionLabel><pre className="whitespace-pre-wrap rounded bg-app-surface p-2 text-xs leading-relaxed text-cyan-100">{`## ${proposal.heading}\n\n${proposal.markdown}`}</pre></div>
      </div>
    </div>
  );
}

function EvidenceArea({ controller, areaKey, claims, citesArea }: { controller: DeskController; areaKey: string; claims: number[]; citesArea: boolean }) {
  const detail = useAreaDetail(controller.ref, areaKey, controller.desk?.revision);
  const area = detail.data;
  const row = area?.row ?? controller.desk?.areas.find((a) => a.key === areaKey);
  const name = row ? areaName(row) : { prefix: "", name: areaKey };
  const tagline = area?.manualSummary || area?.summary?.tagline || area?.facts?.readme?.tagline;
  return (
    <div className="rounded-lg border border-slate-800 bg-app-background/40 p-3">
      <div className="flex items-center gap-1.5 font-mono text-xs text-cyan-200"><Sparkles className="h-3 w-3" />Area · <span className="text-app-muted-foreground">{name.prefix}</span>{name.name}</div>
      {detail.isLoading && <p className="mt-1 text-[11px] text-app-muted-foreground">Loading…</p>}
      {detail.error && <ReadError message={errorMessage(detail.error)} label="Retry evidence" retrying={detail.isFetching} retry={() => void detail.refetch()} />}
      {area && citesArea && <p className="mt-2 text-xs text-slate-300">Cites the area as a whole.{tagline && ` ${tagline}`}</p>}
      {area && claims.map((number) => {
        const claim = area.manualSummary ? undefined : area.summary?.claims[number - 1];
        if (number === 1 && area.manualSummary) {
          return <p key={number} className="mt-2 text-xs text-slate-300">Operator summary · {area.manualSummary}</p>;
        }
        if (!claim) return <p key={number} className="mt-2 text-xs text-amber-300">Claim {number} is unavailable in the current area summary.</p>;
        return (
          <div key={number} className="mt-2 space-y-1.5">
            <p className="text-xs leading-relaxed text-slate-300">Claim {number} · {claim.text}</p>
            {claim.sourceIds.length === 0 && <p className="text-[11px] text-amber-300">This claim has no linked sources.</p>}
            {claim.sourceIds.length > 0 && <ul className="space-y-1.5">
              {claim.sourceIds.map((id) => {
                const source = area.sources.find((s) => s.id === id);
                return source ? (
                  <li key={id}><SourceEvidence source={source} /></li>
                ) : <li key={id} className="text-[11px] text-amber-300">Source {id} is unavailable.</li>;
              })}
            </ul>}
          </div>
        );
      })}
    </div>
  );
}

export function Evidence({ controller, block }: { controller: DeskController; block: ReleaseDraftBlock | null }) {
  if (!block) {
    return <p className="text-xs leading-relaxed text-app-muted-foreground">Select an underlined sentence to see the claims and sources it rests on.</p>;
  }
  const cited = citedAreas(block.sourceIds);
  return (
    <div className="space-y-2" data-testid="release-evidence">
      <blockquote className="border-l-2 border-cyan-500 pl-2 text-xs italic leading-relaxed text-slate-300">{block.text.length > 160 ? `${block.text.slice(0, 160)}…` : block.text}</blockquote>
      {cited.length > 0 && <p className="text-[11px] text-app-muted-foreground">These citations show current area evidence. The summary may have changed since this sentence was written.</p>}
      {cited.map((c) => <EvidenceArea key={c.areaKey} controller={controller} areaKey={c.areaKey} claims={c.claims} citesArea={block.sourceIds.includes(c.areaKey)} />)}
      {cited.length === 0 && <p className="rounded border border-rose-900/60 bg-rose-950/20 p-2 text-xs text-rose-200">No source. This sentence is flagged at handoff; keep it only if you can vouch for it.</p>}
    </div>
  );
}

function SectionStatus({ section }: { section: ReleaseDraftSection }) {
  if (jobIsActive(section.regenerateState)) return <Loader2 className="h-3 w-3 animate-spin text-cyan-300" aria-label="Regenerating" />;
  if (section.proposal) return <span className="h-1.5 w-1.5 rounded-full bg-app-primary" title="New version to compare" />;
  if (section.stale) return <Clock className="h-3 w-3 text-amber-400" aria-label="Areas changed since this was written" />;
  if (section.editedByOperator) return <span className="h-1.5 w-1.5 rounded-full bg-amber-400" title="Edited by you" />;
  return null;
}

/** Evidence keys for the block, so the Areas list can mark them. */
export function evidenceKeysFor(block: ReleaseDraftBlock | null): Set<string> {
  return new Set(citedAreas(block?.sourceIds ?? []).map((c) => c.areaKey));
}

export function DraftTab({ controller, compact, onEvidence, draftSection }: { draftSection?: string | null; controller: DeskController; compact?: boolean; onEvidence?: (block: ReleaseDraftBlock | null) => void }) {
  const { desk, run, ref, busy } = controller;
  const sections = useMemo(() => desk?.draft?.sections ?? [], [desk?.draft?.sections]);
  const mounted = useRef(false);
  useEffect(() => {
    mounted.current = true;
    return () => { mounted.current = false; };
  }, []);
  const draftViewport = useRef<HTMLDivElement>(null);
  const editor = useRef<HTMLDivElement>(null);
  const focusOpenedSection = useRef(Boolean(draftSection && draftSection !== "title"));
  const [selection, setSelection] = useState<Selection | null>(draftSection && draftSection !== "title" ? { sectionId: draftSection, blockId: null } : null);
  const [mode, setMode] = useState<"preview" | "markdown">(draftSection && draftSection !== "title" ? "markdown" : "preview");
  const viewTabs = useDeskTabs(draftModes, mode, setMode, "release-draft-view-panel");
  const [regenFor, setRegenFor] = useState<string | null>(null);
  const [inspected, setInspected] = useState<Selection | null>(null);
  const storageKey = "gct.release-desk." + JSON.stringify([ref.repositoryId, ref.deskId]);
  const [titleEdit, setTitle] = useSessionState<string | { value: string; base: string } | null>(storageKey + ".title", draftSection === "title" && desk?.draft ? { value: desk.draft.title, base: desk.draft.title } : null);
  const titlePristine = titleEdit !== null && typeof titleEdit === "object" && titleEdit.value === titleEdit.base;
  const title = titlePristine ? desk?.draft?.title ?? null : typeof titleEdit === "string" ? titleEdit : titleEdit?.value ?? null;
  const titleBase = typeof titleEdit === "object" ? titleEdit?.base : undefined;
  const [note, setNote] = useState("");
  const [reviewFor, setReviewFor] = useState<string | null>(null);
  const reviewButton = useRef<HTMLButtonElement>(null);
  const [sheetOpen, setSheetOpen] = useState(false);
  const current = sections.find((s) => s.id === selection?.sectionId) ?? sections[0];
  const [edit, setEdit] = useSessionState<SectionEdit | null>(
    storageKey + ".section." + (current?.id ?? ""), null,
  );
  const heading = edit?.heading ?? current?.heading ?? "";
  const markdown = edit?.markdown ?? current?.markdown ?? "";
  useEffect(() => {
    if (focusOpenedSection.current && editor.current) {
      editor.current.focus();
      focusOpenedSection.current = false;
    }
  }, [current?.id, mode]);
  const sectionDirty = Boolean(edit && (heading !== current?.heading || markdown !== current?.markdown));
  const sectionConflict = sectionDirty && (edit?.base?.heading !== current?.heading || edit?.base?.markdown !== current?.markdown);
  useEffect(() => {
    if (edit && current && !sectionDirty) setEdit(null);
  }, [current, edit, sectionDirty, setEdit]);
  useEffect(() => {
    if (title !== null && !titlePristine && title === desk?.draft?.title) setTitle(null);
  }, [desk?.draft?.title, setTitle, title, titlePristine]);
  const evidenceSelection = inspected ?? selection;
  const block = sections.find((s) => s.id === evidenceSelection?.sectionId)?.blocks.find((b) => b.id === evidenceSelection?.blockId) ?? null;
  useEffect(() => { onEvidence?.(block); }, [block, onEvidence]);

  if (!desk) return null;
  const draft = desk.draft;
  const writing = jobIsActive(desk.run?.draft?.state);
  if (!draft?.title) {
    return (
      <div className="mx-auto max-w-xl p-6 text-center" data-testid="release-draft-empty">
        <Pencil className="mx-auto h-6 w-6 text-app-muted-foreground" />
        <h2 className="mt-2 text-base font-semibold text-slate-200">{writing ? "Writing the draft…" : "No draft yet"}</h2>
        <p className="mt-1 text-sm text-app-muted-foreground">{desk.themes?.themes.length ? "Write release notes using the sections and available area evidence." : "Open Themes and propose or add a section. The draft follows the section order."}</p>
        <StageFailure stage={desk.run?.draft} />
        {!writing && Boolean(desk.themes?.themes.length) && (
          <div className="mt-4 space-y-2 text-left">
            <textarea className="min-h-16 w-full rounded-md border border-app-border bg-app-background p-2 text-sm text-slate-100" placeholder="Optional note for the writer." value={note} onChange={(e) => setNote(e.target.value)} aria-label="Note for the draft" />
            <button type="button" className={`${buttonClass.primary} w-full`} disabled={Boolean(busy)} onClick={() => void run("draft", () => writeDraft(ref, note))}><Pencil className="h-3.5 w-3.5" />Write draft</button>
          </div>
        )}
      </div>
    );
  }

  const titleConflict = title !== null && title !== draft.title && titleBase !== draft.title;
  const select = (sectionId: string, blockId: string | null = null) => { setSelection({ sectionId, blockId }); if (compact && blockId) setSheetOpen(true); };
  const changeSection = (heading: string, markdown: string) => {
    if (!current) return;
    setEdit(heading === current.heading && markdown === current.markdown ? null : { heading, markdown, base: edit ? edit.base : { heading: current.heading, markdown: current.markdown } });
  };
  const saveSection = async () => {
    if (current && !sectionConflict && await run("edit", () => editSection(ref, current.id, heading, markdown, desk.revision)) && mounted.current) setEdit(null);
  };
  const openTitle = () => {
    setMode("preview");
    if (title === null) setTitle({ value: draft.title, base: draft.title });
    draftViewport.current?.scrollTo?.({ top: 0 });
  };
  const saveTitle = async () => { if (title !== null && !titleConflict && title !== draft.title && await run("edit", () => editTitle(ref, title, desk.revision)) && mounted.current) setTitle(null); };
  const regenerate = async (sectionId: string, note: string) => {
    if (await run("regenerate", () => regenerateSection(ref, sectionId, note))) setRegenFor(null);
  };
  const resolve = async (sectionId: string, accept: boolean) => {
    if (await run("resolve", (revision) => resolveSectionProposal(ref, sectionId, accept, revision))) setReviewFor(null);
  };
  const editable = (s: ReleaseDraftSection) => s.kind !== "contributors";
  const regenerable = (s: ReleaseDraftSection) => s.kind !== "retired" && s.kind !== "contributors";
  const visible = compact ? (current ? [current] : []) : sections;

  const renderSection = (s: ReleaseDraftSection) => {
    const active = s.id === current?.id;
    const { name, tagline } = splitHeading(s.heading);
    const running = jobIsActive(s.regenerateState);
    const renderBlock = (b: ReleaseDraftBlock) => (
      <Block key={b.id} block={b} selected={evidenceSelection?.sectionId === s.id && evidenceSelection.blockId === b.id}
        onInspect={compact ? undefined : (inspect) => setInspected(inspect ? { sectionId: s.id, blockId: b.id } : null)}
        onSelect={() => select(s.id, b.id)} />
    );
    return (
      <section key={s.id} id={`release-section-${s.id}`} className={`group relative rounded-lg border p-3 ${active && !compact ? "border-cyan-900/70 bg-cyan-950/10" : "border-transparent"}`} onClick={() => !active && setSelection({ sectionId: s.id, blockId: null })} data-testid={`release-section-${s.id}`}>
        <div className="flex items-start justify-between gap-2">
          {s.kind === "overview" ? <span /> : (
            <h3 className="text-lg font-semibold text-slate-100">{name}{tagline && <span className="font-normal text-slate-300">: {tagline}</span>}</h3>
          )}
          <span className="flex shrink-0 items-center gap-1.5">
            {s.editedByOperator && <span className="rounded border border-amber-600/50 bg-amber-950/40 px-1.5 py-0.5 text-[10px] text-amber-200">Edited by you · kept</span>}
            {s.stale && <span className="rounded border border-amber-700/50 px-1.5 py-0.5 text-[10px] text-amber-300" title="Areas behind this section changed after it was written">Areas changed</span>}
            {running && <span className="flex items-center gap-1 text-[11px] text-cyan-300"><Loader2 className="h-3 w-3 animate-spin" />Regenerating</span>}
            {regenerable(s) && !running && !compact && (
              <button type="button" className={`${buttonClass.ai} min-h-7 ${active ? "" : "opacity-0 group-hover:opacity-100 focus:opacity-100"}`} onClick={(e) => { e.stopPropagation(); setRegenFor(s.id); }}><Sparkles className="h-3.5 w-3.5" />Regenerate</button>
            )}
          </span>
        </div>
        {s.regenerateError && <p className="mt-1 flex items-center gap-1 text-xs text-rose-300"><AlertTriangle className="h-3 w-3" />{s.regenerateError}</p>}
        <div className="mt-1.5 space-y-2">
          {(() => {
            const out: JSX.Element[] = [];
            let bullets: ReleaseDraftBlock[] = [];
            const flush = () => { if (bullets.length) { out.push(<ul key={`ul-${out.length}`} className="space-y-1.5">{bullets.map(renderBlock)}</ul>); bullets = []; } };
            for (const b of s.blocks) {
              if (b.kind === "bullet") bullets.push(b);
              else { flush(); out.push(renderBlock(b)); }
            }
            flush();
            return out;
          })()}
        </div>
        {!compact && regenFor === s.id && <RegenerateBox busy={Boolean(busy)} onRun={(n) => regenerate(s.id, n)} onClose={() => setRegenFor(null)} />}
        {!compact && <ProposalCompare section={s} busy={Boolean(busy)} onResolve={(accept) => resolve(s.id, accept)} />}
      </section>
    );
  };

  const navigateToSection = (sectionId: string) => {
    setSelection({ sectionId, blockId: null });
    const viewport = draftViewport.current;
    const section = document.getElementById(`release-section-${sectionId}`);
    if (viewport && section && viewport.contains(section)) {
      viewport.scrollTo?.({
        top: viewport.scrollTop + section.getBoundingClientRect().top - viewport.getBoundingClientRect().top,
        behavior: "smooth",
      });
    }
  };

  const nav = (
    <nav aria-label="Draft sections" className="space-y-4">
      <div>
        <SectionLabel>Sections</SectionLabel>
        <ul className="space-y-0.5">
          <li><button type="button" className="w-full rounded px-2 py-1 text-left text-sm text-slate-300 hover:bg-app-surface-muted" onClick={openTitle}>Title</button></li>
          {sections.map((s) => (
            <li key={s.id}>
              <button type="button" onClick={() => navigateToSection(s.id)} className={`flex w-full items-center justify-between gap-2 rounded px-2 py-1 text-left text-sm ${s.id === current?.id ? "bg-app-surface-muted text-slate-100" : "text-slate-300 hover:bg-app-surface-muted/60"}`}>
                <span className="truncate">{sectionLabel(s)}</span><SectionStatus section={s} />
              </button>
            </li>
          ))}
        </ul>
      </div>
      {draft.versions.length > 0 && (
        <div>
          <SectionLabel>Versions</SectionLabel>
          <ul className="space-y-0.5 text-sm text-app-muted-foreground">
            {[...draft.versions].reverse().slice(0, 8).map((v) => <li key={v.number} className="px-2 py-0.5">{v.author === "you" ? "You" : v.author === "system" ? "Update" : v.author === "agent" ? "Agent" : "AI"} · {clockTime(v.createdAt)}{v.label ? ` · ${v.label}` : ""}</li>)}
          </ul>
        </div>
      )}
    </nav>
  );

  const toolbar = (
    <div className="flex flex-wrap items-center justify-between gap-2 border-b border-slate-800 px-3 py-2">
      <div className="flex items-center gap-1">
        {compact && current && (
          <label className="mr-2 flex min-w-0 items-center gap-1.5 text-sm text-slate-300">
            <List className="h-3.5 w-3.5 shrink-0" />
            <select className="min-w-0 max-w-[10rem] truncate bg-transparent text-sm text-slate-200" value={current.id} onChange={(e) => setSelection({ sectionId: e.target.value, blockId: null })} aria-label="Section">
              {sections.map((s) => <option key={s.id} value={s.id}>{sectionLabel(s)}{s.proposal ? " · New version" : ""}</option>)}
            </select>
          </label>
        )}
        <div className="flex items-center gap-1" role="tablist" aria-label="Draft view" onKeyDown={viewTabs.onKeyDown}>
          {draftModes.map((m) => (
            <button key={m} type="button" {...viewTabs.tabProps(m)} className={`rounded-md px-3 py-1.5 text-sm font-medium ${mode === m ? "bg-sky-500/10 text-sky-300" : "text-app-muted-foreground hover:text-slate-200"}`}>{m === "preview" ? "Preview" : "Markdown"}</button>
          ))}
        </div>
        {!compact && <span className="ml-2 text-[11px] text-app-muted-foreground">{draft.wordCount.toLocaleString("en-US")} words · style {draft.styleVersion || "built-in"}</span>}
      </div>
      {(!compact || sectionDirty || title !== null) && <span role="status" className="flex items-center gap-1 text-[11px] text-app-muted-foreground">{busy === "edit" ? <><Loader2 className="h-3 w-3 animate-spin" />Saving</> : sectionDirty || (title !== null && title !== draft.title) ? "Unsaved changes" : <><Check className="h-3 w-3" />Section saved</>}</span>}
    </div>
  );

  const body = mode === "markdown" && current ? (
    <div ref={editor} tabIndex={-1} role="region" aria-label={current.heading} className="space-y-2 p-4" data-testid="release-markdown-editor">
      <label className="block text-xs text-app-muted-foreground" htmlFor="release-section-heading">Heading</label>
      <input id="release-section-heading" className="w-full rounded border border-app-border bg-app-background px-2 py-1.5 text-sm text-slate-100" value={heading} onChange={(e) => changeSection(e.target.value, markdown)} disabled={Boolean(busy) || !editable(current) || current.kind === "overview"} />
      <label className="block text-xs text-app-muted-foreground" htmlFor="release-section-markdown">Text</label>
      <textarea id="release-section-markdown" className="min-h-64 w-full rounded border border-app-border bg-app-background p-2 font-mono text-xs leading-relaxed text-slate-100" value={markdown} onChange={(e) => changeSection(heading, e.target.value)} disabled={Boolean(busy) || !editable(current)} />
      {sectionConflict && (
        <div role="alert" className="space-y-2 rounded border border-amber-800 p-3 text-sm text-amber-200">
          <p>Compare your edits with the current saved section before saving.</p>
          <pre className="whitespace-pre-wrap">{current.heading}{"\n\n"}{current.markdown}</pre>
          <button type="button" className={buttonClass.secondary} disabled={Boolean(busy)} onClick={() => setEdit({ heading, markdown, base: { heading: current.heading, markdown: current.markdown } })}>Keep my section edits</button>
        </div>
      )}
      <div className="flex items-center gap-2">
        <button type="button" className={buttonClass.primary} disabled={sectionConflict || !editable(current) || Boolean(busy) || !sectionDirty} onClick={() => void saveSection()}>Save section</button>
        {sectionDirty && <button type="button" className={buttonClass.ghost} disabled={Boolean(busy)} onClick={() => setEdit(null)}>Discard changes</button>}
        <span className="text-[11px] text-app-muted-foreground">Your text is kept when the draft is rewritten; new versions arrive as a comparison.</span>
      </div>
    </div>
  ) : (
    <article className="mx-auto max-w-3xl space-y-2 p-4 sm:p-6" data-testid="release-draft-preview">
      {title !== null ? (
        <form className="flex flex-wrap gap-2" onSubmit={(e) => { e.preventDefault(); void saveTitle(); }}>
          <input className="min-w-0 flex-1 rounded border border-app-border bg-app-background px-2 py-1 text-lg font-semibold text-slate-100" value={title} onChange={(e) => setTitle({ value: e.target.value, base: titlePristine ? draft.title : titleBase ?? "" })} disabled={Boolean(busy)} aria-label="Release title" autoFocus />
          <button type="submit" className={buttonClass.primary} disabled={Boolean(busy) || titleConflict || title === draft.title}>Save</button>
          <button type="button" className={buttonClass.ghost} disabled={Boolean(busy)} onClick={() => setTitle(null)} aria-label="Cancel"><X className="h-3.5 w-3.5" /></button>
          {titleConflict && <div role="alert" className="w-full space-y-2 text-sm text-amber-200">
            <p>Current saved title: {draft.title}</p>
            <button type="button" className={buttonClass.secondary} disabled={Boolean(busy)} onClick={() => setTitle({ value: title, base: draft.title })}>Keep my title edit</button>
          </div>}
        </form>
      ) : (
        <h2 className="px-3 text-xl font-semibold text-slate-100"><button type="button" className="text-left hover:text-cyan-100" onClick={openTitle} title="Edit title">{draft.title}</button></h2>
      )}
      {visible.map(renderSection)}
    </article>
  );

  if (compact) {
    if (current?.proposal && reviewFor === current.id) {
      return <MobileProposal section={current} busy={Boolean(busy)} onResolve={(accept) => void resolve(current.id, accept)} onClose={() => {
        setReviewFor(null);
        requestAnimationFrame(() => reviewButton.current?.focus());
      }} />;
    }
    const citedCount = citedAreas(block?.sourceIds ?? []).length;
    return (
      <div className="flex h-full min-h-0 flex-col" data-testid="release-draft">
        <StageFailure stage={desk.run?.draft} />
        {toolbar}
        <div role="tabpanel" id="release-draft-view-panel" aria-labelledby={`release-draft-view-panel-tab-${mode}`} tabIndex={0} className="min-h-0 flex-1 overflow-auto">{body}</div>
        {current && (
          <div className="rounded-t-xl border-t border-app-border bg-app-surface px-4 pb-3 pt-2">
            {current.proposal && <button ref={reviewButton} type="button" className={`${buttonClass.ai} min-h-10 w-full`} onClick={() => setReviewFor(current.id)}>Compare new version</button>}
            <button type="button" className="flex min-h-10 w-full items-center justify-between text-sm font-semibold text-slate-200" aria-expanded={sheetOpen} aria-label={sheetOpen ? "Hide evidence" : "Show evidence"} onClick={() => setSheetOpen((v) => !v)}>
              <span>Evidence{block && ` · ${citedCount} ${citedCount === 1 ? "area" : "areas"}`}</span>
              <ChevronDown className={`h-4 w-4 text-app-muted-foreground ${sheetOpen ? "" : "rotate-180"}`} />
            </button>
            {sheetOpen && <div tabIndex={0} role="region" aria-label="Selected evidence" className="mb-3 max-h-[min(16rem,30dvh)] overflow-auto"><Evidence controller={controller} block={block} /></div>}
            {regenFor === current.id && <RegenerateBox busy={Boolean(busy)} onRun={(n) => regenerate(current.id, n)} onClose={() => setRegenFor(null)} />}
            <div className="grid grid-cols-2 gap-2">
              <button type="button" className={`${buttonClass.ai} min-h-10`} disabled={!regenerable(current) || jobIsActive(current.regenerateState) || Boolean(busy)} onClick={() => setRegenFor(current.id)}><Sparkles className="h-3.5 w-3.5" />Regenerate section</button>
              <button type="button" className={`${buttonClass.secondary} min-h-10`} disabled={!editable(current)} onClick={() => { setSheetOpen(false); setMode("markdown"); }}><Pencil className="h-3.5 w-3.5" />Edit</button>
            </div>
          </div>
        )}
      </div>
    );
  }

  return (
    <div className="flex h-full min-h-0" data-testid="release-draft">
      <div className="w-48 shrink-0 overflow-auto border-r border-slate-800 p-3">{nav}</div>
      <div className="flex min-w-0 flex-1 flex-col">
        <StageFailure stage={desk.run?.draft} />
        {toolbar}
        <div ref={draftViewport} role="tabpanel" id="release-draft-view-panel" aria-labelledby={`release-draft-view-panel-tab-${mode}`} tabIndex={0} className="min-h-0 flex-1 overflow-auto">{body}</div>
      </div>
      <aside className="w-72 shrink-0 overflow-auto border-l border-slate-800 p-4">
        <h3 className="mb-2 text-sm font-semibold text-slate-200">Evidence for the selected sentence</h3>
        <Evidence controller={controller} block={block} />
      </aside>
    </div>
  );
}

