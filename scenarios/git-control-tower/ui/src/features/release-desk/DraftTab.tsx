import { useEffect, useMemo, useRef, useState } from "react";
import { AlertTriangle, Check, Clock, List, Loader2, Pencil, Sparkles, X } from "lucide-react";
import type { ReleaseDraftBlock, ReleaseDraftSection } from "@vrooli/proto-types/git-control-tower/v1/release/release_pb";
import type { DeskController } from "./useReleaseDesk";
import { useAreaDetail } from "./useReleaseDesk";
import { editSection, editTitle, regenerateSection, resolveSectionProposal, writeDraft } from "./api";
import { areaName, citedAreas, clockTime, sectionLabel, splitHeading } from "./model";
import { buttonClass, SectionLabel } from "./parts";
import { sourceIcon } from "./AreaTab";

type Selection = { sectionId: string; blockId: string | null };

function inline(text: string) {
  // The draft carries inline Markdown for `code` and **bold** only.
  const parts = text.split(/(`[^`]+`|\*\*[^*]+\*\*)/g);
  return parts.map((p, i) => (p.startsWith("`") && p.endsWith("`") ? <code key={i} className="rounded bg-slate-800 px-1 font-mono text-[0.85em] text-slate-200">{p.slice(1, -1)}</code> : p.startsWith("**") && p.endsWith("**") ? <b key={i} className="font-semibold">{p.slice(2, -2)}</b> : p));
}

function Block({ block, selected, onSelect, onInspect }: { block: ReleaseDraftBlock; selected: boolean; onSelect: () => void; onInspect?: () => void }) {
  const cited = block.sourceIds.length > 0;
  const text = (
    <button
      type="button"
      onClick={onSelect}
      onMouseEnter={onInspect}
      onFocus={onInspect}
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
      <textarea className="min-h-14 w-full rounded border border-slate-700 bg-slate-950 p-2 text-sm text-slate-100" value={note} onChange={(e) => setNote(e.target.value)} placeholder="What should change? For example: shorter, lead with the phone." aria-label="Note for regeneration" autoFocus />
      <div className="flex items-center gap-2">
        <button type="button" className={buttonClass.ai} disabled={busy} onClick={() => onRun(note)}><Sparkles className="h-3.5 w-3.5" />Regenerate</button>
        <button type="button" className={buttonClass.ghost} onClick={onClose}>Cancel</button>
        <span className="text-[11px] text-slate-500">You compare before anything replaces your text.</span>
      </div>
    </div>
  );
}

function ProposalCompare({ section, onResolve, busy }: { section: ReleaseDraftSection; onResolve: (accept: boolean) => void; busy: boolean }) {
  const proposal = section.proposal;
  if (!proposal) return null;
  return (
    <div className="mt-3 rounded-lg border border-cyan-800/60 bg-slate-950/60 p-3" data-testid="release-proposal-compare">
      <div className="mb-2 flex items-center justify-between gap-2">
        <span className="text-xs font-semibold text-cyan-200">New version ready{proposal.note ? ` · "${proposal.note}"` : ""}</span>
        <span className="flex gap-2">
          <button type="button" className={buttonClass.primary} disabled={busy} onClick={() => onResolve(true)}>Use new version</button>
          <button type="button" className={buttonClass.secondary} disabled={busy} onClick={() => onResolve(false)}>Keep current</button>
        </span>
      </div>
      <div className="grid gap-3 md:grid-cols-2">
        <div><SectionLabel>Current{section.editedByOperator ? " · your edit" : ""}</SectionLabel><pre className="whitespace-pre-wrap rounded bg-slate-900 p-2 text-xs leading-relaxed text-slate-300">{`## ${section.heading}\n\n${section.markdown}`}</pre></div>
        <div><SectionLabel>New</SectionLabel><pre className="whitespace-pre-wrap rounded bg-slate-900 p-2 text-xs leading-relaxed text-cyan-100">{`## ${proposal.heading}\n\n${proposal.markdown}`}</pre></div>
      </div>
    </div>
  );
}

function EvidenceArea({ controller, areaKey, claims }: { controller: DeskController; areaKey: string; claims: number[] }) {
  const detail = useAreaDetail(controller.ref, areaKey, controller.desk?.revision);
  const area = detail.data;
  const row = area?.row ?? controller.desk?.areas.find((a) => a.key === areaKey);
  const name = row ? areaName(row) : { prefix: "", name: areaKey };
  const picked = claims.length ? claims.map((n) => area?.summary?.claims[n - 1]).filter(Boolean) : area?.summary?.claims.slice(0, 2) ?? [];
  const sourceIds = new Set(picked.flatMap((c) => c?.sourceIds ?? []));
  const sources = (area?.sources ?? []).filter((s) => sourceIds.size === 0 || sourceIds.has(s.id)).slice(0, 4);
  return (
    <div className="rounded-lg border border-slate-800 bg-slate-950/40 p-3">
      <div className="flex items-center gap-1.5 font-mono text-xs text-cyan-200"><Sparkles className="h-3 w-3" />Area summary · <span className="text-slate-500">{name.prefix}</span>{name.name}</div>
      {detail.isLoading && <p className="mt-1 text-[11px] text-slate-500">Loading…</p>}
      {picked.map((c, i) => <p key={i} className="mt-1.5 text-xs leading-relaxed text-slate-300">{c?.text}</p>)}
      {sources.length > 0 && (
        <ul className="mt-2 space-y-1.5 border-t border-slate-800 pt-2">
          {sources.map((s) => (
            <li key={s.id} className="flex gap-1.5 text-[11px]">
              <span className="mt-px text-slate-500">{sourceIcon(s.kind)}</span>
              <span className="min-w-0"><span className="block break-all font-mono text-slate-300">{s.title || s.reference}</span>{s.detail && <span className="text-slate-500">{s.detail}</span>}</span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

export function Evidence({ controller, block }: { controller: DeskController; block: ReleaseDraftBlock | null }) {
  if (!block) {
    return <p className="text-xs leading-relaxed text-slate-500">Select an underlined sentence to see the claims and sources it rests on.</p>;
  }
  const cited = citedAreas(block.sourceIds);
  return (
    <div className="space-y-2" data-testid="release-evidence">
      <blockquote className="border-l-2 border-cyan-500 pl-2 text-xs italic leading-relaxed text-slate-300">{block.text.length > 160 ? `${block.text.slice(0, 160)}…` : block.text}</blockquote>
      {cited.map((c) => <EvidenceArea key={c.areaKey} controller={controller} areaKey={c.areaKey} claims={c.claims} />)}
      {cited.length === 0 && <p className="rounded border border-rose-900/60 bg-rose-950/20 p-2 text-xs text-rose-200">No source. This sentence is flagged at handoff; keep it only if you can vouch for it.</p>}
      <p className="rounded border border-slate-800 p-2 text-[11px] leading-relaxed text-slate-500">Areas behind this sentence are marked in the Areas list. A sentence with no source is flagged at handoff.</p>
    </div>
  );
}

function SectionStatus({ section }: { section: ReleaseDraftSection }) {
  if (["queued", "running"].includes(section.regenerateState)) return <Loader2 className="h-3 w-3 animate-spin text-cyan-300" aria-label="Regenerating" />;
  if (section.proposal) return <span className="h-1.5 w-1.5 rounded-full bg-cyan-400" title="New version to compare" />;
  if (section.stale) return <Clock className="h-3 w-3 text-amber-400" aria-label="Areas changed since this was written" />;
  if (section.editedByOperator) return <span className="h-1.5 w-1.5 rounded-full bg-amber-400" title="Edited by you" />;
  return null;
}

/** Evidence keys for the block, so the Areas list can mark them. */
export function evidenceKeysFor(block: ReleaseDraftBlock | null): Set<string> {
  return new Set(citedAreas(block?.sourceIds ?? []).map((c) => c.areaKey));
}

export function DraftTab({ controller, compact, onEvidence }: { controller: DeskController; compact?: boolean; onEvidence?: (block: ReleaseDraftBlock | null) => void }) {
  const { desk, run, ref, busy } = controller;
  const sections = useMemo(() => desk?.draft?.sections ?? [], [desk?.draft?.sections]);
  const draftViewport = useRef<HTMLDivElement>(null);
  const [selection, setSelection] = useState<Selection | null>(null);
  const [mode, setMode] = useState<"preview" | "markdown">("preview");
  const [regenFor, setRegenFor] = useState<string | null>(null);
  const [heading, setHeading] = useState("");
  const [markdown, setMarkdown] = useState("");
  const [title, setTitle] = useState("");
  const [editingTitle, setEditingTitle] = useState(false);
  const [note, setNote] = useState("");
  const [sheetOpen, setSheetOpen] = useState(false);
  const current = sections.find((s) => s.id === selection?.sectionId) ?? sections[0];
  const block = current?.blocks.find((b) => b.id === selection?.blockId) ?? null;
  useEffect(() => { onEvidence?.(block); }, [block, onEvidence]);
  useEffect(() => { if (current) { setHeading(current.heading); setMarkdown(current.markdown); } }, [current?.id, current?.markdown, current?.heading]); // eslint-disable-line react-hooks/exhaustive-deps

  if (!desk) return null;
  const draft = desk.draft;
  const writing = desk.run?.draft && ["queued", "running"].includes(desk.run.draft.state);
  if (!draft?.title) {
    return (
      <div className="mx-auto max-w-xl p-6 text-center" data-testid="release-draft-empty">
        <Pencil className="mx-auto h-6 w-6 text-slate-500" />
        <h2 className="mt-2 text-base font-semibold text-slate-200">{writing ? "Writing the draft…" : "No draft yet"}</h2>
        <p className="mt-1 text-sm text-slate-400">{desk.themes?.themes.length ? "One strong-model call writes the notes in the style of your earlier releases. Every sentence cites the area claims it rests on." : "Propose themes first; the draft follows their order."}</p>
        {desk.run?.draft?.error && <p className="mt-2 text-sm text-rose-300" role="alert">{desk.run.draft.error}</p>}
        {!writing && Boolean(desk.themes?.themes.length) && (
          <div className="mt-4 space-y-2 text-left">
            <textarea className="min-h-16 w-full rounded-md border border-slate-700 bg-slate-950 p-2 text-sm text-slate-100" placeholder="Optional note for the writer." value={note} onChange={(e) => setNote(e.target.value)} aria-label="Note for the draft" />
            <button type="button" className={`${buttonClass.primary} w-full`} disabled={Boolean(busy)} onClick={() => void run("draft", () => writeDraft(ref, note))}><Pencil className="h-3.5 w-3.5" />Write draft</button>
          </div>
        )}
      </div>
    );
  }

  const select = (sectionId: string, blockId: string | null = null) => { setSelection({ sectionId, blockId }); if (compact && blockId) setSheetOpen(true); };
  const saveSection = () => current && run("edit", (revision) => editSection(ref, current.id, heading, markdown, revision));
  const saveTitle = async () => { if (await run("edit", (revision) => editTitle(ref, title, revision))) setEditingTitle(false); };
  const regenerate = (sectionId: string, n: string) => { setRegenFor(null); void run("regenerate", () => regenerateSection(ref, sectionId, n)); };
  const resolve = (sectionId: string, accept: boolean) => void run("resolve", (revision) => resolveSectionProposal(ref, sectionId, accept, revision));
  const editable = (s: ReleaseDraftSection) => s.kind !== "contributors";
  const regenerable = (s: ReleaseDraftSection) => s.kind !== "retired" && s.kind !== "contributors";
  const visible = compact ? (current ? [current] : []) : sections;

  const renderSection = (s: ReleaseDraftSection) => {
    const active = s.id === current?.id;
    const { name, tagline } = splitHeading(s.heading);
    const running = ["queued", "running"].includes(s.regenerateState);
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
            const flush = () => { if (bullets.length) { out.push(<ul key={`ul-${out.length}`} className="space-y-1.5">{bullets.map((b) => <Block key={b.id} block={b} selected={selection?.blockId === b.id} onInspect={compact ? undefined : () => select(s.id, b.id)} onSelect={() => select(s.id, b.id)} />)}</ul>); bullets = []; } };
            for (const b of s.blocks) {
              if (b.kind === "bullet") bullets.push(b);
              else { flush(); out.push(<Block key={b.id} block={b} selected={selection?.blockId === b.id} onInspect={compact ? undefined : () => select(s.id, b.id)} onSelect={() => select(s.id, b.id)} />); }
            }
            flush();
            return out;
          })()}
        </div>
        {regenFor === s.id && <RegenerateBox busy={Boolean(busy)} onRun={(n) => regenerate(s.id, n)} onClose={() => setRegenFor(null)} />}
        <ProposalCompare section={s} busy={Boolean(busy)} onResolve={(accept) => resolve(s.id, accept)} />
      </section>
    );
  };

  const navigateToSection = (sectionId: string) => {
    setSelection({ sectionId, blockId: null });
    const viewport = draftViewport.current;
    const section = document.getElementById(`release-section-${sectionId}`);
    if (viewport && section && viewport.contains(section)) {
      viewport.scrollTo({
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
          <li><button type="button" className="w-full rounded px-2 py-1 text-left text-sm text-slate-300 hover:bg-slate-800" onClick={() => { setTitle(draft.title); setEditingTitle(true); }}>Title</button></li>
          {sections.map((s) => (
            <li key={s.id}>
              <button type="button" onClick={() => navigateToSection(s.id)} className={`flex w-full items-center justify-between gap-2 rounded px-2 py-1 text-left text-sm ${s.id === current?.id ? "bg-slate-800 text-slate-100" : "text-slate-300 hover:bg-slate-800/60"}`}>
                <span className="truncate">{sectionLabel(s)}</span><SectionStatus section={s} />
              </button>
            </li>
          ))}
        </ul>
      </div>
      {draft.versions.length > 0 && (
        <div>
          <SectionLabel>Versions</SectionLabel>
          <ul className="space-y-0.5 text-sm text-slate-400">
            {[...draft.versions].reverse().slice(0, 8).map((v) => <li key={v.number} className="px-2 py-0.5">{v.author === "you" ? "You" : v.author === "system" ? "Update" : v.author === "agent" ? "Agent" : "AI"} · {clockTime(v.createdAt)}{v.label ? ` · ${v.label}` : ""}</li>)}
          </ul>
        </div>
      )}
    </nav>
  );

  const toolbar = (
    <div className="flex items-center justify-between gap-2 border-b border-slate-800 px-3 py-2">
      <div className="flex items-center gap-1" role="tablist" aria-label="Draft view">
        {compact && current && (
          <label className="mr-2 flex min-w-0 items-center gap-1.5 text-sm text-slate-300">
            <List className="h-3.5 w-3.5 shrink-0" />
            <select className="min-w-0 max-w-[10rem] truncate bg-transparent text-sm text-slate-200" value={current.id} onChange={(e) => setSelection({ sectionId: e.target.value, blockId: null })} aria-label="Section">
              {sections.map((s) => <option key={s.id} value={s.id}>{sectionLabel(s)}</option>)}
            </select>
          </label>
        )}
        {(["preview", "markdown"] as const).map((m) => (
          <button key={m} type="button" role="tab" aria-selected={mode === m} onClick={() => setMode(m)} className={`rounded-md px-3 py-1.5 text-sm font-medium ${mode === m ? "bg-sky-500/10 text-sky-300" : "text-slate-400 hover:text-slate-200"}`}>{m === "preview" ? "Preview" : "Markdown"}</button>
        ))}
        {!compact && <span className="ml-2 text-[11px] text-slate-500">{draft.wordCount.toLocaleString("en-US")} words · style {draft.styleVersion || "built-in"}</span>}
      </div>
      {!compact && <span className="flex items-center gap-1 text-[11px] text-emerald-400">{busy === "edit" ? <><Loader2 className="h-3 w-3 animate-spin" />Saving</> : <><Check className="h-3 w-3" />Saved</>}</span>}
    </div>
  );

  const body = mode === "markdown" && current ? (
    <div className="space-y-2 p-4" data-testid="release-markdown-editor">
      <label className="block text-xs text-slate-400" htmlFor="release-section-heading">Heading</label>
      <input id="release-section-heading" className="w-full rounded border border-slate-700 bg-slate-950 px-2 py-1.5 text-sm text-slate-100" value={heading} onChange={(e) => setHeading(e.target.value)} disabled={!editable(current) || current.kind === "overview"} />
      <label className="block text-xs text-slate-400" htmlFor="release-section-markdown">Text</label>
      <textarea id="release-section-markdown" className="min-h-64 w-full rounded border border-slate-700 bg-slate-950 p-2 font-mono text-xs leading-relaxed text-slate-100" value={markdown} onChange={(e) => setMarkdown(e.target.value)} disabled={!editable(current)} />
      <div className="flex items-center gap-2">
        <button type="button" className={buttonClass.primary} disabled={!editable(current) || Boolean(busy) || (heading === current.heading && markdown === current.markdown)} onClick={() => void saveSection()}>Save section</button>
        <span className="text-[11px] text-slate-500">Your text is kept when the draft is rewritten; new versions arrive as a comparison.</span>
      </div>
    </div>
  ) : (
    <article className="mx-auto max-w-3xl space-y-2 p-4 sm:p-6" data-testid="release-draft-preview">
      {editingTitle ? (
        <form className="flex gap-2" onSubmit={(e) => { e.preventDefault(); void saveTitle(); }}>
          <input className="min-w-0 flex-1 rounded border border-slate-700 bg-slate-950 px-2 py-1 text-lg font-semibold text-slate-100" value={title} onChange={(e) => setTitle(e.target.value)} aria-label="Release title" autoFocus />
          <button type="submit" className={buttonClass.primary} disabled={Boolean(busy)}>Save</button>
          <button type="button" className={buttonClass.ghost} onClick={() => setEditingTitle(false)} aria-label="Cancel"><X className="h-3.5 w-3.5" /></button>
        </form>
      ) : (
        <h2 className="px-3 text-xl font-semibold text-slate-100"><button type="button" className="text-left hover:text-cyan-100" onClick={() => { setTitle(draft.title); setEditingTitle(true); }} title="Edit title">{draft.title}</button></h2>
      )}
      {visible.map(renderSection)}
    </article>
  );

  if (compact) {
    return (
      <div className="flex h-full min-h-0 flex-col" data-testid="release-draft">
        {toolbar}
        <div className="min-h-0 flex-1 overflow-auto">{body}</div>
        {current && (
          <div className="rounded-t-xl border-t border-slate-700 bg-slate-900 px-4 pb-3 pt-2">
            <button type="button" className="mx-auto flex h-6 w-full items-center justify-center before:h-1 before:w-10 before:rounded before:bg-slate-600" aria-label={sheetOpen ? "Hide evidence" : "Show evidence"} onClick={() => setSheetOpen((v) => !v)} />
            <div className="mb-2 text-sm font-semibold text-slate-200">Evidence{block ? ` · ${citedAreas(block.sourceIds).length} areas` : ""}</div>
            {sheetOpen && <div className="mb-3 max-h-64 overflow-auto"><Evidence controller={controller} block={block} /></div>}
            {regenFor === current.id && <RegenerateBox busy={Boolean(busy)} onRun={(n) => regenerate(current.id, n)} onClose={() => setRegenFor(null)} />}
            <div className="grid grid-cols-2 gap-2">
              <button type="button" className={`${buttonClass.ai} min-h-10`} disabled={!regenerable(current) || Boolean(busy)} onClick={() => setRegenFor(current.id)}><Sparkles className="h-3.5 w-3.5" />Regenerate section</button>
              <button type="button" className={`${buttonClass.secondary} min-h-10`} disabled={!editable(current)} onClick={() => setMode("markdown")}><Pencil className="h-3.5 w-3.5" />Edit</button>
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
        {toolbar}
        <div ref={draftViewport} className="min-h-0 flex-1 overflow-auto">{body}</div>
      </div>
      <aside className="w-72 shrink-0 overflow-auto border-l border-slate-800 p-4">
        <h3 className="mb-2 text-sm font-semibold text-slate-200">Evidence for the selected sentence</h3>
        <Evidence controller={controller} block={block} />
      </aside>
    </div>
  );
}

