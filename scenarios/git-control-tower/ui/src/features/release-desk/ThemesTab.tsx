import { useLayoutEffect, useMemo, useRef, useState, type DragEvent, type FormEvent, type ReactNode, type ButtonHTMLAttributes } from "react";
import { FilePlus2, MoreVertical, Star, WandSparkles } from "lucide-react";
import type { ReleaseTheme } from "@vrooli/proto-types/git-control-tower/v1/release/release_pb";
import type { DeskController } from "./useReleaseDesk";
import { proposeThemes, updateThemes } from "./api";
import { areaName, jobIsActive } from "./model";
import { buttonClass, SectionLabel } from "./parts";

type ThemeDraft = Pick<ReleaseTheme, "id" | "name" | "tagline" | "areaKeys">;
const UNASSIGNED = "__unassigned__";

function toDraft(themes: ReleaseTheme[]): ThemeDraft[] {
  return themes.map((t) => ({ id: t.id, name: t.name, tagline: t.tagline, areaKeys: [...t.areaKeys] }));
}

/** Moves one area to a theme (or out of every theme) and returns the new list. */
export function moveArea(themes: ThemeDraft[], areaKey: string, target: string): ThemeDraft[] {
  const destination = themes.find((t) => t.id === target);
  if (target !== UNASSIGNED && !destination) return themes;
  if (destination?.areaKeys.includes(areaKey)) return themes;
  if (!destination && !themes.some((t) => t.areaKeys.includes(areaKey))) return themes;
  return themes.map((t) => {
    const without = t.areaKeys.filter((k) => k !== areaKey);
    return { ...t, areaKeys: t.id === target ? [...without, areaKey] : without };
  });
}

/** Moves the theme at `from` to `to`, keeping every other position. */
export function reorder<T>(list: T[], from: number, to: number): T[] {
  if (!Number.isInteger(from) || !Number.isInteger(to) || from < 0 || from >= list.length || to < 0 || to >= list.length || from === to) return list;
  const next = [...list];
  const [item] = next.splice(from, 1);
  if (item !== undefined) next.splice(to, 0, item);
  return next;
}

/** Merges `from` into `into`, keeping `into`'s name and order position. */
export function mergeThemes(themes: ThemeDraft[], from: string, into: string): ThemeDraft[] {
  const source = themes.find((t) => t.id === from);
  if (!source || from === into || !themes.some((t) => t.id === into)) return themes;
  return themes.filter((t) => t.id !== from).map((t) => (t.id === into ? { ...t, areaKeys: [...t.areaKeys, ...source.areaKeys.filter((k) => !t.areaKeys.includes(k))] } : t));
}

const areaDragType = "application/x-release-desk-area";
const menuItem = "block w-full truncate rounded px-2 py-1 text-left text-xs text-slate-200 hover:bg-app-surface-muted focus:bg-app-surface-muted";

function ActionMenu({ trigger, children, align = "left", ...button }: ButtonHTMLAttributes<HTMLButtonElement> & {
  trigger: ReactNode;
  align?: "left" | "right";
}) {
  const [open, setOpen] = useState(false);
  const wrapper = useRef<HTMLSpanElement>(null);
  const [position, setPosition] = useState({ left: 0, top: 0, maxHeight: 0 });
  const toggle = useRef<HTMLButtonElement>(null);
  useLayoutEffect(() => {
    if (!open) return;
    const place = () => {
      const rect = toggle.current?.getBoundingClientRect();
      if (!rect) return;
      const below = window.innerHeight - rect.bottom - 8;
      const above = rect.top - 8;
      const height = wrapper.current?.querySelector<HTMLElement>('[role="menu"]')?.scrollHeight ?? 0;
      const flip = below < height && above > below;
      setPosition({
        left: Math.max(4, Math.min(align === "right" ? rect.right - 224 : rect.left, window.innerWidth - 228)),
        top: flip ? rect.top - Math.min(height + 2, above) - 4 : rect.bottom + 4,
        maxHeight: Math.max(0, flip ? above : below),
      });
    };
    place();
    window.addEventListener("resize", place);
    window.addEventListener("scroll", place, true);
    wrapper.current?.querySelector<HTMLButtonElement>('[role="menuitem"]')?.focus();
    const dismiss = (event: PointerEvent) => {
      if (!wrapper.current?.contains(event.target as Node)) setOpen(false);
    };
    document.addEventListener("pointerdown", dismiss);
    return () => {
      document.removeEventListener("pointerdown", dismiss);
      window.removeEventListener("resize", place);
      window.removeEventListener("scroll", place, true);
    };
  }, [open, align]);
  return (
    <span ref={wrapper} className="relative inline-flex min-w-0 max-w-full" onBlur={(e) => {
      if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setOpen(false);
    }}>
      <button {...button} ref={toggle} type="button" aria-haspopup="menu" aria-expanded={open}
        onClick={() => setOpen(!open)} onKeyDown={(e) => {
          if (e.key === "ArrowDown") { e.preventDefault(); setOpen(true); }
        }}>{trigger}</button>
      {open && <span role="menu" aria-label={button["aria-label"]} style={position} className={`fixed z-20 w-56 max-w-[calc(100vw-8px)] overflow-auto rounded-md border border-app-border bg-app-surface p-1 shadow-xl`}
        onClick={(e) => {
          if ((e.target as HTMLElement).closest('[role="menuitem"]')) { setOpen(false); toggle.current?.focus(); }
        }}
        onKeyDown={(e) => {
          if (e.key === "Escape") { e.preventDefault(); setOpen(false); toggle.current?.focus(); return; }
          const items = Array.from(e.currentTarget.querySelectorAll<HTMLButtonElement>('[role="menuitem"]'));
          const index = items.indexOf(document.activeElement as HTMLButtonElement);
          const next = { ArrowDown: index + 1, ArrowUp: index - 1, Home: 0, End: items.length - 1 }[e.key];
          if (next !== undefined && items.length) { e.preventDefault(); items[(next + items.length) % items.length]?.focus(); }
        }}>{children}</span>}
    </span>
  );
}

function AreaChip({ areaKey, label, star, onDragStart, onMove, themes, current, disabled }: { areaKey: string; label: string; star?: boolean; onDragStart: (e: DragEvent, key: string) => void; onMove: (key: string, target: string) => void; themes: ThemeDraft[]; current: string; disabled: boolean }) {
  return (
    <ActionMenu draggable={!disabled} disabled={disabled} onDragStart={(e) => onDragStart(e, areaKey)}
      title="Drag to another section, or click to move" aria-label={`Move ${label}`}
      className="inline-flex items-center gap-1 rounded border border-app-border bg-app-surface-muted/80 px-1.5 py-0.5 min-w-0 font-mono text-[11px] text-slate-300 hover:border-slate-500"
      data-testid={`theme-chip-${areaKey}`} trigger={<>{star && <Star className="h-2.5 w-2.5 text-amber-400" />}<span className="truncate">{label}</span></>}>
      <span className="block px-2 py-1 text-[10px] uppercase tracking-wider text-app-muted-foreground">Move to</span>
      {themes.filter((t) => t.id !== current).map((t) => (
        <button key={t.id} type="button" role="menuitem" tabIndex={-1} className={menuItem} onClick={() => onMove(areaKey, t.id)}>{t.name}</button>
      ))}
      {current !== UNASSIGNED && <button type="button" role="menuitem" tabIndex={-1} className={menuItem} onClick={() => onMove(areaKey, UNASSIGNED)}>Not in a section</button>}
    </ActionMenu>
  );
}

function AreaList({ keys, renderArea }: { keys: string[]; renderArea: (key: string) => ReactNode }) {
  const [expanded, setExpanded] = useState(false);
  const preview = 12;
  return <div className="flex min-w-0 max-w-full flex-wrap items-center gap-1.5">
    {(expanded ? keys : keys.slice(0, preview)).map(renderArea)}
    {keys.length > preview && <button type="button" aria-expanded={expanded}
      className="rounded px-2 py-1 text-xs text-sky-300 hover:underline" onClick={() => setExpanded(!expanded)}>
      {expanded ? "Show fewer areas" : `Show ${keys.length - preview} more areas`}
    </button>}
  </div>;
}

export function ThemesTab({ controller, compact }: { controller: DeskController; compact?: boolean }) {
  const { desk, run, ref, busy } = controller;
  const [query, setQuery] = useState("");
  const [note, setNote] = useState("");
  const [form, setForm] = useState<Pick<ThemeDraft, "id" | "name" | "tagline"> | null>(null);
  const [dragOver, setDragOver] = useState<string | null>(null);
  const rows = useMemo(() => new Map((desk?.areas ?? []).map((a) => [a.key, a])), [desk?.areas]);
  if (!desk) return null;
  const themes = toDraft(desk.themes?.themes ?? []);
  const save = (next: ThemeDraft[]) => run("themes-edit", (revision) => updateThemes(ref, next, revision));
  const label = (key: string) => { const row = rows.get(key); return row ? areaName(row).name : key; };
  const onDragStart = (e: DragEvent, key: string) => { e.dataTransfer.setData(areaDragType, key); e.dataTransfer.effectAllowed = "move"; };
  const move = (key: string, target: string) => {
    const row = rows.get(key);
    if (locked || !row || row.excluded) return;
    const next = moveArea(themes, key, target);
    if (next !== themes) void save(next);
  };
  const dropOn = (target: string) => ({
    onDragOver: (e: DragEvent) => {
      if (!locked && e.dataTransfer.types.includes(areaDragType)) { e.preventDefault(); setDragOver(target); }
    },
    onDragLeave: () => setDragOver(null),
    onDrop: (e: DragEvent) => { e.preventDefault(); setDragOver(null); move(e.dataTransfer.getData(areaDragType), target); },
  });
  const excluded = desk.areas.filter((a) => a.excluded).map((a) => a.key);
  const unassigned = (desk.themes?.unassignedAreaKeys ?? []).filter((k) => !excluded.includes(k));
  const canPropose = desk.areas.length > excluded.length;
  const groupingHint = desk.areas.length ? "Include an area to propose themes." : "Choose a comparison with changed areas to propose themes.";
  const search = query.trim().toLowerCase();
  const matches = (key: string) => !search || key.toLowerCase().includes(search) || label(key).toLowerCase().includes(search);
  const groups = themes.map((theme, i) => ({ theme, i, keys: theme.areaKeys.filter(matches) }))
    .filter(({ keys }) => !search || keys.length);
  const remaining = unassigned.filter(matches);
  const omitted = excluded.filter(matches);
  const matchCount = groups.reduce((n, group) => n + group.keys.length, remaining.length + omitted.length);
  const proposing = jobIsActive(desk.run?.themes?.state);

  const locked = Boolean(busy || proposing);
  const rename = (theme: ThemeDraft) => setForm({ id: theme.id, name: theme.name, tagline: theme.tagline });
  const saveName = async (event: FormEvent) => {
    event.preventDefault();
    if (locked || !form?.name.trim()) return;
    const saved = await save(themes.map((t) => t.id === form.id ? { ...t, ...form } : t));
    if (saved) setForm(null);
  };
  const addSection = (
    <button type="button" disabled={locked || themes.length >= 30} title={themes.length >= 30 ? "A release can have up to 30 sections" : undefined}
      className={buttonClass.ghost} onClick={() => void save([...themes, { id: "", name: "New section", tagline: "", areaKeys: [] }])}>
      <FilePlus2 className="h-3.5 w-3.5" />Add section
    </button>
  );

  if (themes.length === 0) {
    return (
      <div className="mx-auto max-w-xl p-6 text-center" data-testid="release-themes-empty">
        <WandSparkles className="mx-auto h-6 w-6 text-app-muted-foreground" />
        <h2 className="mt-2 text-base font-semibold text-slate-200">{proposing ? "Grouping areas into sections…" : "No sections yet"}</h2>
        <p className="mt-1 text-sm text-app-muted-foreground">{canPropose ? "Propose themes from the included areas or add a section yourself." : groupingHint + " You can also add a section yourself."}</p>
        {!proposing && (
          <div className="mt-4 space-y-2 text-left">
            <textarea className="min-h-16 w-full rounded-md border border-app-border bg-app-background p-2 text-sm text-slate-100" placeholder="Optional note, for example: put the business bundle first." value={note} onChange={(e) => setNote(e.target.value)} aria-label="Note for grouping" />
            <button type="button" className={`${buttonClass.primary} w-full`} disabled={Boolean(busy) || !canPropose} onClick={() => void run("themes", () => proposeThemes(ref, note))}><WandSparkles className="h-3.5 w-3.5" />Propose themes</button>
            {addSection}
          </div>
        )}
      </div>
    );
  }

  return (
    <div className={compact ? "min-h-full" : "flex h-full min-h-0"} data-testid="release-themes">
      <div className="min-h-0 min-w-0 flex-1 overflow-auto p-4">
        <input type="search" aria-label="Find an area" placeholder="Find an area by name or key" value={query}
          onChange={(e) => setQuery(e.target.value)} className="mb-2 w-full rounded border border-app-border bg-app-background px-3 py-2 text-sm text-slate-100" />
        {search && <p role="status" className="mb-2 text-xs text-app-muted-foreground">{matchCount} matching {matchCount === 1 ? "area" : "areas"}</p>}
        <div className="mb-3 flex items-center justify-between text-xs text-app-muted-foreground">
          <span>{themes.length} sections · order is the order in the draft</span>
          {addSection}
        </div>
        <div className={`grid gap-3 ${compact ? "" : "xl:grid-cols-2"}`}>
          {groups.map(({ theme, i, keys }) => (
            <div key={theme.id} {...dropOn(theme.id)} className={`min-w-0 rounded-lg border bg-app-background/40 p-3 ${dragOver === theme.id ? "border-cyan-500 bg-cyan-950/20" : "border-slate-800"}`} data-testid={`theme-card-${theme.id}`}>
              <div className="flex items-start gap-2">
                {form?.id === theme.id ? (
                  <form className="min-w-0 flex-1 space-y-1.5" onSubmit={saveName}>
                    <input disabled={locked} className="w-full rounded border border-app-border bg-app-background px-2 py-1 text-sm text-slate-100" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} aria-label="Section name" maxLength={80} autoFocus />
                    <input disabled={locked} className="w-full rounded border border-app-border bg-app-background px-2 py-1 text-sm text-slate-300" value={form.tagline} onChange={(e) => setForm({ ...form, tagline: e.target.value })} aria-label="Tagline" maxLength={160} placeholder="Tagline" />
                    <div className="flex gap-2"><button type="submit" disabled={locked || !form.name.trim()} className={buttonClass.primary}>Save</button><button type="button" disabled={locked} className={buttonClass.ghost} onClick={() => setForm(null)}>Cancel</button></div>
                  </form>
                ) : (
                  <button type="button" disabled={locked} className="min-w-0 flex-1 text-left text-sm text-slate-300" onClick={() => rename(theme)} title="Rename">
                    <b className="break-all font-semibold text-slate-100">{theme.name}</b>{theme.tagline && <>: {theme.tagline}</>}
                  </button>
                )}
                <ActionMenu align="right" disabled={locked} className="grid h-7 w-7 place-items-center rounded text-app-muted-foreground hover:bg-app-surface-muted" aria-label={`${theme.name} options`} trigger={<MoreVertical className="h-3.5 w-3.5" />}>
                  <button type="button" role="menuitem" tabIndex={-1} className={menuItem} onClick={() => rename(theme)}>Rename</button>
                  {i > 0 && <button type="button" role="menuitem" tabIndex={-1} className={menuItem} onClick={() => { void save(reorder(themes, i, i - 1)); }}>Move up</button>}
                  {i < themes.length - 1 && <button type="button" role="menuitem" tabIndex={-1} className={menuItem} onClick={() => { void save(reorder(themes, i, i + 1)); }}>Move down</button>}
                  {themes.length > 1 && <span className="block px-2 pb-0.5 pt-1.5 text-[10px] uppercase tracking-wider text-app-muted-foreground">Merge into</span>}
                  {themes.filter((t) => t.id !== theme.id).map((t) => <button key={t.id} type="button" role="menuitem" tabIndex={-1} className={menuItem} onClick={() => { void save(mergeThemes(themes, theme.id, t.id)); }}>{t.name}</button>)}
                  <button type="button" role="menuitem" tabIndex={-1} className="mt-1 block w-full rounded border-t border-slate-800 px-2 py-1 text-left text-xs text-rose-300 hover:bg-app-surface-muted" onClick={() => { void save(themes.filter((t) => t.id !== theme.id)); }}>Remove section (areas stay)</button>
                </ActionMenu>
              </div>
              <div className="mt-2 flex flex-wrap gap-1.5">
                <AreaList keys={keys} renderArea={(key) => <AreaChip disabled={locked} key={key} areaKey={key} label={label(key)} star={rows.get(key)?.highlighted} onDragStart={onDragStart} onMove={move} themes={themes} current={theme.id} />} />
                {theme.areaKeys.length === 0 && <span className="text-[11px] text-app-muted-foreground">Drop areas here</span>}
              </div>
            </div>
          ))}
        </div>
      </div>
      <aside className={`${compact ? "border-t" : "w-72 shrink-0 border-l"} space-y-5 overflow-auto border-slate-800 p-4`}>
        <div {...dropOn(UNASSIGNED)} className={`rounded p-1 ${dragOver === UNASSIGNED ? "bg-cyan-950/20 ring-1 ring-cyan-600" : ""}`}>
          <SectionLabel>Not in a section · {unassigned.length}</SectionLabel>
          <div className="flex flex-wrap gap-1.5">
            <AreaList keys={remaining} renderArea={(key) => <AreaChip disabled={locked} key={key} areaKey={key} label={label(key)} star={rows.get(key)?.highlighted} onDragStart={onDragStart} onMove={move} themes={themes} current={UNASSIGNED} />} />
            {unassigned.length === 0 && <span className="text-[11px] text-app-muted-foreground">Every included area is in a section.</span>}
          </div>
        </div>
        {omitted.length > 0 && (
          <div>
            <SectionLabel>Excluded by you · {excluded.length}</SectionLabel>
            <div className="flex flex-wrap gap-1.5"><AreaList keys={omitted} renderArea={(key) => <span key={key} className="rounded border border-slate-800 px-1.5 py-0.5 font-mono text-[11px] text-app-muted-foreground break-all line-through">{label(key)}</span>} /></div>
          </div>
        )}
        <div>
          <h3 className="text-sm font-semibold text-slate-200">Organize sections</h3>
          <p className="mt-1 text-xs leading-relaxed text-app-muted-foreground">Drag areas between sections, or click one to move it. Rename or merge from a section's menu. Starred areas are always mentioned.</p>
        </div>
        <div className="space-y-2">
          <label className="block text-sm text-slate-300" htmlFor="release-regroup-note">Regroup with a note</label>
          <textarea id="release-regroup-note" className="min-h-20 w-full rounded-md border border-app-border bg-app-background p-2 text-sm text-slate-100" value={note} onChange={(e) => setNote(e.target.value)} placeholder="Put the business bundle first. Fold quality gates into platform." />
          <button type="button" className={buttonClass.ai} disabled={locked || !canPropose} onClick={() => void run("themes", () => proposeThemes(ref, note))}><WandSparkles className="h-3.5 w-3.5" />{proposing ? "Regrouping…" : "Regroup"}</button>
          <p className="text-[11px] text-app-muted-foreground">{canPropose ? "Regrouping replaces these sections. Your draft text is kept." : groupingHint}</p>
        </div>
      </aside>
    </div>
  );
}
