import { useMemo, useState } from "react";
import { Ban, FilePlus2, Folder, Layers, Loader2, Package, PenLine, Star } from "lucide-react";
import { Tabs } from "@vrooli/react-component-library/Tabs/1";
import type { ReleaseAreaRow } from "@vrooli/proto-types/git-control-tower/v1/release/release_pb";
import type { ReleaseDesk } from "./api";
import { areaName, filterAreas, groupAreas, type AreaFilter } from "./model";
import { Panel, PanelTitle, StatusBadge, SummaryStateIcon } from "./parts";

const GROUP_META = {
  new: { label: "New", icon: <FilePlus2 className="h-3.5 w-3.5 text-emerald-400" /> },
  changed: { label: "Changed", icon: <PenLine className="h-3.5 w-3.5 text-amber-500" /> },
  removed: { label: "Removed", icon: <Ban className="h-3.5 w-3.5 text-rose-400" /> },
} as const;

interface AreasPanelProps {
  desk: ReleaseDesk;
  selected: string | null;
  onSelect: (key: string) => void;
  collapsed?: boolean;
  onToggle?: () => void;
  /** Phone presentation: no panel chrome, larger rows. */
  compact?: boolean;
  /** Keys of areas behind the evidence the operator is looking at. */
  evidenceKeys?: Set<string>;
}

export function AreaRow({ row, selected, onSelect, marked, compact }: { row: ReleaseAreaRow; selected: boolean; onSelect: (key: string) => void; marked?: boolean; compact?: boolean }) {
  const { prefix, name } = areaName(row);
  const excluded = row.excluded;
  const bar = selected ? "bg-cyan-400" : marked ? "bg-violet-400" : "";
  return (
    <li>
      <button
        type="button"
        onClick={() => onSelect(row.key)}
        aria-current={selected ? "true" : undefined}
        data-testid={`release-area-${row.key}`}
        className={`group flex w-full min-w-0 select-none items-center gap-2 overflow-hidden rounded text-left transition-colors ${compact ? "px-3 py-3" : "px-2 py-1"} ${selected ? "bg-slate-800/70 text-slate-100" : "text-slate-300 hover:bg-slate-800/50"}`}
      >
        <span className={`w-[3px] shrink-0 self-stretch rounded ${bar}`} aria-hidden="true" />
        <StatusBadge change={row.change} />
        {row.kind === "package" ? <Package className="h-3.5 w-3.5 shrink-0 text-slate-500" /> : <Folder className="h-3.5 w-3.5 shrink-0 text-slate-500" />}
        <span className="min-w-0 flex-1 overflow-hidden">
          <span className={`block w-full truncate font-mono text-xs ${excluded ? "text-slate-500 line-through" : ""}`}>
            <span className="text-slate-500">{prefix}</span>{name}
          </span>
        </span>
        <span className="flex items-center gap-1.5 pr-1">
          {row.highlighted && <Star className="h-3 w-3 text-amber-400" aria-label="Highlighted" />}
          <SummaryStateIcon state={row.summaryState} />
        </span>
      </button>
    </li>
  );
}

export function AreaFilterTabs({ desk, filter, onChange, counts }: { desk: ReleaseDesk; filter: AreaFilter; onChange: (f: AreaFilter) => void; counts?: boolean }) {
  const t = desk.totals;
  return (
    <Tabs
      density="compact"
      items={[
        { id: "all", label: "All" },
        { id: "new", label: counts ? `New ${t?.newAreas ?? 0}` : "New" },
        { id: "changed", label: counts ? `Changed ${t?.changedAreas ?? 0}` : "Changed" },
        { id: "removed", label: counts ? `Removed ${t?.removedAreas ?? 0}` : "Removed" },
      ]}
      active={filter}
      onChange={(next) => onChange(next as AreaFilter)}
      ariaLabel="Area filters"
      itemTestId={(item) => `release-filter-${item}`}
    />
  );
}

export function AreaList({ desk, selected, onSelect, filter, compact, evidenceKeys }: { desk: ReleaseDesk; selected: string | null; onSelect: (key: string) => void; filter: AreaFilter; compact?: boolean; evidenceKeys?: Set<string> }) {
  const [closed, setClosed] = useState<Set<string>>(new Set());
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});
  const groups = useMemo(() => groupAreas(filterAreas(desk.areas, filter)), [desk.areas, filter]);
  if (desk.areas.length === 0) {
    return <p className="px-3 py-6 text-center text-xs text-slate-500">These branches have no differences.</p>;
  }
  return (
    <div className={compact ? "pb-4" : "px-2 pb-3 pt-2"}>
      {groups.map((group) => {
        const meta = GROUP_META[group.change];
        const isClosed = closed.has(group.change);
        const limit = 8;
        const showAll = expanded[group.change] || filter !== "all";
        const visible = showAll ? group.rows : group.rows.slice(0, limit);
        return (
          <div key={group.change}>
            {!compact && (
              <button
                type="button"
                className="flex w-full items-center gap-2 rounded px-2 py-1.5 hover:bg-slate-800/40"
                aria-expanded={!isClosed}
                onClick={() => setClosed((prev) => { const next = new Set(prev); if (next.has(group.change)) next.delete(group.change); else next.add(group.change); return next; })}
              >
                {meta.icon}
                <span className="truncate text-[11px] font-semibold uppercase tracking-[0.09em] text-slate-400">{meta.label}</span>
                <span className="ml-auto text-[10px] tabular-nums text-slate-500">{group.rows.length} {group.rows.length === 1 ? "area" : "areas"}</span>
              </button>
            )}
            {!isClosed && (
              <ul className={compact ? "divide-y divide-slate-900" : ""}>
                {visible.map((row) => (
                  <AreaRow key={row.key} row={row} selected={row.key === selected} onSelect={onSelect} marked={evidenceKeys?.has(row.key)} compact={compact} />
                ))}
                {group.rows.length > limit && filter === "all" && (
                  <li>
                    <button type="button" className="rounded px-3 py-2 text-xs text-sky-300 hover:bg-slate-800/50" aria-expanded={showAll}
                      onClick={() => setExpanded(prev => ({ ...prev, [group.change]: !prev[group.change] }))}>
                      {showAll ? "Show fewer" : `+${group.rows.length - limit} more`} {meta.label.toLowerCase()} areas
                    </button>
                  </li>
                )}
              </ul>
            )}
          </div>
        );
      })}
    </div>
  );
}

/** Takes the Changes panel's slot: the same list, grouped by area instead of file. */
export function AreasPanel({ desk, selected, onSelect, collapsed, onToggle, evidenceKeys }: AreasPanelProps) {
  const [filter, setFilter] = useState<AreaFilter>("all");
  const progress = desk.run?.areas;
  const running = progress && ["running", "cancelling"].includes(progress.state);
  return (
    <Panel
      testId="release-areas-panel"
      header={<>
        <PanelTitle icon={<Layers className="h-3.5 w-3.5 text-slate-500" />} title="Areas" count={desk.areas.length} collapsed={collapsed} onToggle={onToggle} />
        {running && <span className="flex items-center gap-1 text-[11px] text-cyan-300"><Loader2 className="h-3 w-3 animate-spin" />{progress.succeeded} of {progress.total}</span>}
      </>}
      bodyClassName={collapsed ? "hidden" : "flex min-h-0 flex-1 flex-col overflow-hidden"}
    >
      <div className="border-b border-slate-800 bg-slate-950 px-2">
        <AreaFilterTabs desk={desk} filter={filter} onChange={setFilter} />
      </div>
      <div className="min-h-0 flex-1 overflow-auto scrollbar-thin scrollbar-thumb-slate-700">
        <AreaList desk={desk} selected={selected} onSelect={onSelect} filter={filter} evidenceKeys={evidenceKeys} />
      </div>
    </Panel>
  );
}
