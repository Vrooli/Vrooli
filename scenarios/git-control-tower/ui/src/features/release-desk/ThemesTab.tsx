import { useMemo, useState, type DragEvent } from "react";
import { FilePlus2, GripVertical, MoreVertical, Star, WandSparkles } from "lucide-react";
import type { ReleaseTheme } from "@vrooli/proto-types/git-control-tower/v1/release/release_pb";
import type { DeskController } from "./useReleaseDesk";
import { proposeThemes, updateThemes } from "./api";
import { areaName } from "./model";
import { buttonClass, SectionLabel } from "./parts";

type ThemeDraft = Pick<ReleaseTheme, "id" | "name" | "tagline" | "areaKeys">;
const UNASSIGNED = "__unassigned__";

function toDraft(themes: ReleaseTheme[]): ThemeDraft[] {
  return themes.map((t) => ({ id: t.id, name: t.name, tagline: t.tagline, areaKeys: [...t.areaKeys] }));
}

/** Moves one area to a theme (or out of every theme) and returns the new list. */
export function moveArea(themes: ThemeDraft[], areaKey: string, target: string): ThemeDraft[] {
  return themes.map((t) => {
    const without = t.areaKeys.filter((k) => k !== areaKey);
    return { ...t, areaKeys: t.id === target ? [...without, areaKey] : without };
  });
}

/** Moves the theme at `from` to `to`, keeping every other position. */
export function reorder<T>(list: T[], from: number, to: number): T[] {
  if (to < 0 || to >= list.length || from === to) return list;
  const next = [...list];
  const [item] = next.splice(from, 1);
  if (item !== undefined) next.splice(to, 0, item);
  return next;
}

/** Merges `from` into `into`, keeping `into`'s name and order position. */
export function mergeThemes(themes: ThemeDraft[], from: string, into: string): ThemeDraft[] {
  const source = themes.find((t) => t.id === from);
  if (!source || from === into) return themes;
  return themes.filter((t) => t.id !== from).map((t) => (t.id === into ? { ...t, areaKeys: [...t.areaKeys, ...source.areaKeys.filter((k) => !t.areaKeys.includes(k))] } : t));
}

function AreaChip({ areaKey, label, star, onDragStart, onMove, themes, current }: { areaKey: string; label: string; star?: boolean; onDragStart: (e: DragEvent, key: string) => void; onMove: (key: string, target: string) => void; themes: ThemeDraft[]; current: string }) {
  const [open, setOpen] = useState(false);
  return (
    <span className="relative inline-flex">
      <button
        type="button"
        draggable
        onDragStart={(e) => onDragStart(e, areaKey)}
        onClick={() => setOpen((v) => !v)}
        aria-haspopup="menu"
        aria-expanded={open}
        title="Drag to another section, or click to move"
        className="inline-flex items-center gap-1 rounded border border-slate-700 bg-slate-800/80 px-1.5 py-0.5 font-mono text-[11px] text-slate-300 hover:border-slate-500"
        data-testid={`theme-chip-${areaKey}`}
      >
        {star && <Star className="h-2.5 w-2.5 text-amber-400" />}
        {label}
      </button>
      {open && (
        <span role="menu" className="absolute left-0 top-full z-20 mt-1 w-56 rounded-md border border-slate-700 bg-slate-900 p-1 shadow-xl">
          <span className="block px-2 py-1 text-[10px] uppercase tracking-wider text-slate-500">Move to</span>
          {themes.filter((t) => t.id !== current).map((t) => (
            <button key={t.id} type="button" role="menuitem" className="block w-full truncate rounded px-2 py-1 text-left text-xs text-slate-200 hover:bg-slate-800" onClick={() => { setOpen(false); onMove(areaKey, t.id); }}>{t.name}</button>
          ))}
          {current !== UNASSIGNED && <button type="button" role="menuitem" className="block w-full rounded px-2 py-1 text-left text-xs text-slate-400 hover:bg-slate-800" onClick={() => { setOpen(false); onMove(areaKey, UNASSIGNED); }}>Not in a section</button>}
        </span>
      )}
    </span>
  );
}

export function ThemesTab({ controller, compact }: { controller: DeskController; compact?: boolean }) {
  const { desk, run, ref, busy } = controller;
  const [note, setNote] = useState("");
  const [editing, setEditing] = useState<string | null>(null);
  const [menu, setMenu] = useState<string | null>(null);
  const [dragOver, setDragOver] = useState<string | null>(null);
  const [form, setForm] = useState({ name: "", tagline: "" });
  const rows = useMemo(() => new Map((desk?.areas ?? []).map((a) => [a.key, a])), [desk?.areas]);
  if (!desk) return null;
  const themes = toDraft(desk.themes?.themes ?? []);
  const save = (next: ThemeDraft[]) => run("themes-edit", (revision) => updateThemes(ref, next, revision));
  const label = (key: string) => { const row = rows.get(key); return row ? areaName(row).name : key; };
  const onDragStart = (e: DragEvent, key: string) => { e.dataTransfer.setData("text/plain", key); e.dataTransfer.effectAllowed = "move"; };
  const dropOn = (target: string) => ({
    onDragOver: (e: DragEvent) => { e.preventDefault(); setDragOver(target); },
    onDragLeave: () => setDragOver(null),
    onDrop: (e: DragEvent) => { e.preventDefault(); setDragOver(null); const key = e.dataTransfer.getData("text/plain"); if (key) void save(moveArea(themes, key, target)); },
  });
  const move = (key: string, target: string) => void save(moveArea(themes, key, target));
  const excluded = desk.areas.filter((a) => a.excluded).map((a) => a.key);
  const unassigned = (desk.themes?.unassignedAreaKeys ?? []).filter((k) => !excluded.includes(k));
  const proposing = desk.run?.themes && ["queued", "running"].includes(desk.run.themes.state);

  if (themes.length === 0) {
    return (
      <div className="mx-auto max-w-xl p-6 text-center" data-testid="release-themes-empty">
        <WandSparkles className="mx-auto h-6 w-6 text-slate-500" />
        <h2 className="mt-2 text-base font-semibold text-slate-200">{proposing ? "Grouping areas into sections…" : "No sections yet"}</h2>
        <p className="mt-1 text-sm text-slate-400">One call on the strong model groups the area summaries into 8–12 sections like earlier releases. You can then drag, rename and merge them.</p>
        {!proposing && (
          <div className="mt-4 space-y-2 text-left">
            <textarea className="min-h-16 w-full rounded-md border border-slate-700 bg-slate-950 p-2 text-sm text-slate-100" placeholder="Optional note, for example: put the business bundle first." value={note} onChange={(e) => setNote(e.target.value)} aria-label="Note for grouping" />
            <button type="button" className={`${buttonClass.primary} w-full`} disabled={Boolean(busy)} onClick={() => void run("themes", () => proposeThemes(ref, note))}><WandSparkles className="h-3.5 w-3.5" />Propose themes</button>
          </div>
        )}
      </div>
    );
  }

  return (
    <div className={compact ? "min-h-full" : "flex h-full min-h-0"} data-testid="release-themes">
      <div className="min-h-0 flex-1 overflow-auto p-4">
        <div className="mb-3 flex items-center justify-between text-xs text-slate-400">
          <span>{themes.length} sections · order is the order in the draft</span>
          <button type="button" className={buttonClass.ghost} onClick={() => void save([...themes, { id: "", name: "New section", tagline: "", areaKeys: [] }])}><FilePlus2 className="h-3.5 w-3.5" />Add section</button>
        </div>
        <div className={`grid gap-3 ${compact ? "" : "xl:grid-cols-2"}`}>
          {themes.map((theme, i) => (
            <div key={theme.id} {...dropOn(theme.id)} className={`rounded-lg border bg-slate-950/40 p-3 ${dragOver === theme.id ? "border-cyan-500 bg-cyan-950/20" : "border-slate-800"}`} data-testid={`theme-card-${theme.id}`}>
              <div className="flex items-start gap-2">
                <GripVertical className="mt-1 h-3.5 w-3.5 shrink-0 text-slate-600" aria-hidden="true" />
                {editing === theme.id ? (
                  <form className="min-w-0 flex-1 space-y-1.5" onSubmit={(e) => { e.preventDefault(); setEditing(null); void save(themes.map((t) => (t.id === theme.id ? { ...t, name: form.name, tagline: form.tagline } : t))); }}>
                    <input className="w-full rounded border border-slate-700 bg-slate-950 px-2 py-1 text-sm text-slate-100" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} aria-label="Section name" maxLength={80} autoFocus />
                    <input className="w-full rounded border border-slate-700 bg-slate-950 px-2 py-1 text-sm text-slate-300" value={form.tagline} onChange={(e) => setForm({ ...form, tagline: e.target.value })} aria-label="Tagline" maxLength={160} placeholder="Tagline" />
                    <div className="flex gap-2"><button type="submit" className={buttonClass.primary}>Save</button><button type="button" className={buttonClass.ghost} onClick={() => setEditing(null)}>Cancel</button></div>
                  </form>
                ) : (
                  <button type="button" className="min-w-0 flex-1 text-left text-sm text-slate-300" onClick={() => { setForm({ name: theme.name, tagline: theme.tagline }); setEditing(theme.id); }} title="Rename">
                    <b className="font-semibold text-slate-100">{theme.name}</b>{theme.tagline && <>: {theme.tagline}</>}
                  </button>
                )}
                <span className="relative">
                  <button type="button" className="grid h-6 w-6 place-items-center rounded text-slate-400 hover:bg-slate-800" aria-label={`${theme.name} options`} aria-haspopup="menu" onClick={() => setMenu(menu === theme.id ? null : theme.id)}><MoreVertical className="h-3.5 w-3.5" /></button>
                  {menu === theme.id && (
                    <span role="menu" className="absolute right-0 top-full z-20 mt-1 w-56 rounded-md border border-slate-700 bg-slate-900 p-1 shadow-xl">
                      <button type="button" role="menuitem" className="block w-full rounded px-2 py-1 text-left text-xs text-slate-200 hover:bg-slate-800" onClick={() => { setMenu(null); setForm({ name: theme.name, tagline: theme.tagline }); setEditing(theme.id); }}>Rename</button>
                      {i > 0 && <button type="button" role="menuitem" className="block w-full rounded px-2 py-1 text-left text-xs text-slate-200 hover:bg-slate-800" onClick={() => { setMenu(null); void save(reorder(themes, i, i - 1)); }}>Move up</button>}
                      {i < themes.length - 1 && <button type="button" role="menuitem" className="block w-full rounded px-2 py-1 text-left text-xs text-slate-200 hover:bg-slate-800" onClick={() => { setMenu(null); void save(reorder(themes, i, i + 1)); }}>Move down</button>}
                      <span className="block px-2 pb-0.5 pt-1.5 text-[10px] uppercase tracking-wider text-slate-500">Merge into</span>
                      {themes.filter((t) => t.id !== theme.id).map((t) => <button key={t.id} type="button" role="menuitem" className="block w-full truncate rounded px-2 py-1 text-left text-xs text-slate-200 hover:bg-slate-800" onClick={() => { setMenu(null); void save(mergeThemes(themes, theme.id, t.id)); }}>{t.name}</button>)}
                      <button type="button" role="menuitem" className="mt-1 block w-full rounded border-t border-slate-800 px-2 py-1 text-left text-xs text-rose-300 hover:bg-slate-800" onClick={() => { setMenu(null); void save(themes.filter((t) => t.id !== theme.id)); }}>Remove section (areas stay)</button>
                    </span>
                  )}
                </span>
              </div>
              <div className="mt-2 flex flex-wrap gap-1.5 pl-5">
                {theme.areaKeys.map((key) => <AreaChip key={key} areaKey={key} label={label(key)} star={rows.get(key)?.highlighted} onDragStart={onDragStart} onMove={move} themes={themes} current={theme.id} />)}
                {theme.areaKeys.length === 0 && <span className="text-[11px] text-slate-500">Drop areas here</span>}
              </div>
            </div>
          ))}
        </div>
      </div>
      <aside className={`${compact ? "border-t" : "w-72 shrink-0 border-l"} space-y-5 overflow-auto border-slate-800 p-4`}>
        <div>
          <h3 className="text-sm font-semibold text-slate-200">Proposed in one call</h3>
          <p className="mt-1 text-xs leading-relaxed text-slate-500">Drag areas between sections, or click one to move it. Rename or merge from a section's menu. Starred areas are always mentioned.</p>
        </div>
        <div className="space-y-2">
          <label className="block text-sm text-slate-300" htmlFor="release-regroup-note">Regroup with a note</label>
          <textarea id="release-regroup-note" className="min-h-20 w-full rounded-md border border-slate-700 bg-slate-950 p-2 text-sm text-slate-100" value={note} onChange={(e) => setNote(e.target.value)} placeholder="Put the business bundle first. Fold quality gates into platform." />
          <button type="button" className={buttonClass.ai} disabled={Boolean(busy) || proposing} onClick={() => void run("themes", () => proposeThemes(ref, note))}><WandSparkles className="h-3.5 w-3.5" />{proposing ? "Regrouping…" : "Regroup"}</button>
          <p className="text-[11px] text-slate-500">Regrouping replaces these sections. Your draft text is kept.</p>
        </div>
        <div {...dropOn(UNASSIGNED)} className={`rounded p-1 ${dragOver === UNASSIGNED ? "bg-cyan-950/20 ring-1 ring-cyan-600" : ""}`}>
          <SectionLabel>Not in a section · {unassigned.length}</SectionLabel>
          <div className="flex flex-wrap gap-1.5">
            {unassigned.map((key) => <AreaChip key={key} areaKey={key} label={label(key)} star={rows.get(key)?.highlighted} onDragStart={onDragStart} onMove={move} themes={themes} current={UNASSIGNED} />)}
            {unassigned.length === 0 && <span className="text-[11px] text-slate-500">Every included area is in a section.</span>}
          </div>
        </div>
        {excluded.length > 0 && (
          <div>
            <SectionLabel>Excluded by you · {excluded.length}</SectionLabel>
            <div className="flex flex-wrap gap-1.5">{excluded.map((key) => <span key={key} className="rounded border border-slate-800 px-1.5 py-0.5 font-mono text-[11px] text-slate-500 line-through">{label(key)}</span>)}</div>
          </div>
        )}
      </aside>
    </div>
  );
}
