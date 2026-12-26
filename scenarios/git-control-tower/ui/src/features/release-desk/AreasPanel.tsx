import { useLayoutEffect, useMemo, useRef, useState } from "react";
import { ChevronDown, ChevronRight, Folder, Layers, Loader2, Package, Search, Star, X } from "lucide-react";
import { Tabs } from "@vrooli/react-component-library/Tabs/1";
import type { ReleaseAreaRow } from "@vrooli/proto-types/git-control-tower/v1/release/release_pb";
import type { ReleaseDesk } from "./api";
import { areaName, filterAreas, groupAreas, type AreaFilter } from "./model";
import { Panel, PanelTitle, SummaryStateIcon } from "./parts";

const GROUP_META = {
  new: { label: "New", tone: "bg-emerald-400" },
  changed: { label: "Changed", tone: "bg-amber-400" },
  removed: { label: "Removed", tone: "bg-rose-400" },
} as const;

interface AreasPanelProps {
  browser: ReturnType<typeof useAreaBrowser>;
  onExitFailures?: () => void;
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
  const bar = selected ? "bg-app-primary" : marked ? "bg-violet-400" : "";
  return (
    <li>
      <button
        type="button"
        onClick={() => onSelect(row.key)}
        title={row.key}
        aria-current={selected ? "true" : undefined}
        data-testid={`release-area-${row.key}`}
        className={`group flex w-full min-w-0 select-none items-center gap-2 overflow-hidden rounded text-left transition-colors ${compact ? "min-h-11 px-3 py-2" : "px-2 py-1.5"} ${selected ? "bg-app-surface-muted/70 text-slate-100" : "text-slate-300 hover:bg-app-surface-muted/50"}`}
      >
        <span className={`w-[3px] shrink-0 self-stretch rounded ${bar}`} aria-hidden="true" />
        {row.kind === "package" ? <Package className="h-3.5 w-3.5 shrink-0 text-app-muted-foreground" /> : <Folder className="h-3.5 w-3.5 shrink-0 text-app-muted-foreground" />}
        <span className="min-w-0 flex-1 overflow-hidden">
          <span className={`block w-full truncate text-[13px] font-medium ${excluded ? "text-app-muted-foreground line-through" : ""}`}>
            <span className="text-app-muted-foreground">{prefix}</span>{name}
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

export function AreaFilterTabs({ filter, onChange }: { filter: AreaFilter; onChange: (f: AreaFilter) => void }) {
  return (
    <Tabs
      density="compact"
      items={[
        { id: "all", label: "All" },
        { id: "new", label: "New" },
        { id: "changed", label: "Changed" },
        { id: "removed", label: "Removed" },
      ]}
      active={filter}
      onChange={(next) => onChange(next as AreaFilter)}
      ariaLabel="Area filters"
      itemTestId={(item) => `release-filter-${item}`}
    />
  );
}

export function useAreaBrowser() {
  const [filter, setFilter] = useState<AreaFilter>("all");
  const [query, setQuery] = useState("");
  const [closed, setClosed] = useState<Set<string>>(new Set());
  const [closedMatches, setClosedMatches] = useState<Set<string>>(new Set());
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});
  const scrollTop = useRef(0);
  function updateQuery(value: string) {
    scrollTop.current = 0;
    setQuery(value);
    setClosedMatches(new Set());
  }
  return { scrollTop, filter, setFilter, query, updateQuery, closed, setClosed, closedMatches, setClosedMatches, expanded, setExpanded };
}

export function AreaBrowser({ desk, selected, onSelect, browser, compact, evidenceKeys, onExitFailures }: AreasPanelProps) {
  const { filter, setFilter, query, updateQuery, expanded, setExpanded } = browser;
  const input = useRef<HTMLInputElement>(null);
  const term = query.trim().toLowerCase();
  const closed = term ? browser.closedMatches : browser.closed;
  const setClosed = term ? browser.setClosedMatches : browser.setClosed;
  const matches = useMemo(() => filterAreas(desk.areas, filter).filter(row =>
    (!onExitFailures || row.summaryState === "failed") && (!term || [row.key, row.label, row.path].some(value => value.toLowerCase().includes(term)))
  ), [desk.areas, filter, term, onExitFailures]);
  const groups = useMemo(() => groupAreas(matches), [matches]);
  function clear() {
    updateQuery("");
    input.current?.focus();
  }
  const list = useRef<HTMLDivElement>(null);
  const scrollTop = browser.scrollTop;
  useLayoutEffect(() => {
    if (list.current) list.current.scrollTop = scrollTop.current;
  }, [scrollTop, filter, term]);
  if (desk.areas.length === 0) {
    return <p className="px-3 py-6 text-center text-xs text-app-muted-foreground">These branches have no differences.</p>;
  }
  return (<>
    <div className="shrink-0 border-b border-slate-800 px-2 pt-2">
      {onExitFailures && <div className="mb-1 flex items-center justify-between gap-2 text-xs">
        <strong className="text-rose-200">Failed summaries</strong>
        <button type="button" className="rounded px-2 py-2 text-sky-300" onClick={onExitFailures}>Exit review</button>
      </div>}
      <div className="flex items-center rounded-md border border-app-border bg-app-background px-2 focus-within:border-app-info">
        <Search aria-hidden="true" className="h-3.5 w-3.5 shrink-0 text-app-muted-foreground" />
        <input type="text" role="searchbox" aria-label="Find an area by name or path" placeholder="Find area by name or path"
          ref={input} value={query} onChange={event => updateQuery(event.target.value)}
          onKeyDown={event => { if (event.key === "Escape" && query) { event.stopPropagation(); clear(); } }}
          className={`min-w-0 flex-1 bg-transparent px-2 text-sm text-slate-100 outline-none placeholder:text-app-muted-foreground ${compact ? "h-11" : "h-8"}`} />
        {query && <button type="button" onClick={clear} aria-label="Clear area search" className={`grid place-items-center rounded text-app-muted-foreground hover:text-white ${compact ? "h-11 w-11" : "h-8 w-8"}`}><X className="h-4 w-4" /></button>}
      </div>
      <AreaFilterTabs filter={filter} onChange={value => { scrollTop.current = 0; setFilter(value); }} />
    </div>
    <div ref={list} onScroll={event => { scrollTop.current = event.currentTarget.scrollTop; }} className="min-h-0 flex-1 overflow-auto scrollbar-thin scrollbar-thumb-slate-700">
      <p role="status" className={term || onExitFailures || !groups.length ? "px-4 py-2 text-xs text-app-muted-foreground" : "sr-only"}>
        {term || onExitFailures ? matches.length ? `${matches.length} matching ${matches.length === 1 ? "area" : "areas"}` : onExitFailures ? "No failed summaries match these filters." : "No areas match your search." : !groups.length ? `No ${filter} areas in this snapshot.` : ""}
      </p>
      <div className={compact ? "pb-4" : "px-2 pb-3 pt-2"}>
        {groups.map((group) => {
          const meta = GROUP_META[group.change];
          const isClosed = closed.has(group.change);
          const limit = 8;
          const showAll = Boolean(term || onExitFailures) || expanded[group.change] || filter !== "all";
          const visible = showAll ? group.rows : group.rows.slice(0, limit);
          return (
            <div key={group.change}>
              <button
                type="button"
                className={`flex w-full items-center gap-2 rounded hover:bg-app-surface-muted/40 ${compact ? "min-h-11 bg-app-surface/60 px-4" : "px-2 py-1.5"}`}
                aria-label={`${meta.label} ${group.rows.length} ${group.rows.length === 1 ? "area" : "areas"}`}
                aria-expanded={!isClosed}
                onClick={() => setClosed((prev) => { const next = new Set(prev); if (next.has(group.change)) next.delete(group.change); else next.add(group.change); return next; })}
              >
                <span className={`h-1.5 w-1.5 rounded-full ${meta.tone}`} aria-hidden="true" />
                <span className="truncate text-[11px] font-semibold uppercase tracking-[0.09em] text-app-muted-foreground">{meta.label}</span>
                <span className="ml-auto text-[10px] tabular-nums text-app-muted-foreground">{group.rows.length} {group.rows.length === 1 ? "area" : "areas"}</span>
                {isClosed ? <ChevronRight className="h-3 w-3 text-app-muted-foreground" /> : <ChevronDown className="h-3 w-3 text-app-muted-foreground" />}
              </button>
              {!isClosed && (
                <ul className={compact ? "divide-y divide-slate-900" : ""}>
                  {visible.map((row) => (
                    <AreaRow key={row.key} row={row} selected={row.key === selected} onSelect={onSelect} marked={evidenceKeys?.has(row.key)} compact={compact} />
                  ))}
                  {!term && !onExitFailures && group.rows.length > limit && filter === "all" && (
                    <li>
                      <button type="button" className="rounded px-4 py-2.5 text-xs font-medium text-sky-300 hover:bg-app-surface-muted/50" aria-expanded={showAll}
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
    </div>
  </>);
}

/** Takes the Changes panel's slot: the same list, grouped by area instead of file. */
export function AreasPanel({ desk, selected, onSelect, collapsed, onToggle, evidenceKeys, browser, onExitFailures }: AreasPanelProps) {
  const progress = desk.run?.areas;
  const running = progress && ["running", "cancelling"].includes(progress.state);
  return (
    <Panel
      testId="release-areas-panel"
      header={<>
        <PanelTitle icon={<Layers className="h-3.5 w-3.5 text-app-muted-foreground" />} title="Areas" count={desk.areas.length} collapsed={collapsed} onToggle={onToggle} />
        {running && <span className="flex items-center gap-1 text-[11px] text-cyan-300"><Loader2 className="h-3 w-3 animate-spin" />{progress.succeeded} of {progress.total}</span>}
      </>}
      bodyClassName={collapsed ? "hidden" : "flex min-h-0 flex-1 flex-col overflow-hidden"}
    >
      <AreaBrowser onExitFailures={onExitFailures} desk={desk} selected={selected} onSelect={onSelect} browser={browser} evidenceKeys={evidenceKeys} />
    </Panel>
  );
}
