// Release Desk mode. Like History mode, it keeps the familiar layout and points
// every slot at a different subject: the header turns blue, Changes becomes
// Areas, Commit becomes Release run, and the Diff slot becomes the Release
// draft pane. The desk only reads local branches and drafts text.
import { useCallback, useEffect, useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { ChevronLeft, FileText, GitCompareArrows, Layers, ListTree, Loader2, Send } from "lucide-react";
import { BottomNav, type BottomNavItem } from "@vrooli/react-component-library/BottomNav/1";
import type { ReleaseDraftBlock } from "@vrooli/proto-types/git-control-tower/v1/release/release_pb";
import { TopSafeArea } from "../../components/TopSafeArea";
import { useBranches } from "../../lib/hooks";
import { errorMessage, listDesks, openDesk, type DeskRef } from "./api";
import { useReleaseDesk } from "./useReleaseDesk";
import { type AreaFilter, type DeskTab, formatCount } from "./model";
import { buttonClass } from "./parts";
import { ReleaseDeskHeader, MovedBanner } from "./ReleaseDeskHeader";
import { AreaFilterTabs, AreaList, AreasPanel } from "./AreasPanel";
import { ReleaseRunPanel } from "./ReleaseRunPanel";
import { AreaDetail, SnapshotOverview } from "./AreaTab";
import { ThemesTab } from "./ThemesTab";
import { DraftTab, evidenceKeysFor } from "./DraftTab";
import { HandoffTab } from "./HandoffTab";

/** URL value meaning "choose branches" rather than a desk ID. */
export const CHOOSE_DESK = "choose";

interface WorkspaceProps {
  repoId: string | null;
  /** Desk ID from the URL, or CHOOSE_DESK. */
  deskParam: string;
  onDeskChange: (deskParam: string) => void;
  onExit: () => void;
  isMobile: boolean;
  sidebarWidth?: number;
  stackSide?: "left" | "right";
}

const TABS: Array<{ id: DeskTab; label: string }> = [
  { id: "area", label: "Area" },
  { id: "themes", label: "Themes" },
  { id: "draft", label: "Draft" },
  { id: "handoff", label: "Handoff" },
];

function defaultBase(locals: string[], current: string): string {
  for (const name of ["master", "main", "trunk", "develop"]) if (locals.includes(name) && name !== current) return name;
  return locals.find((name) => name !== current) ?? "";
}

/** Picks the two local branches. Opening pins them; nothing is fetched. */
function DeskChooser({ repoId, onOpened, onExit, isMobile }: { repoId: string | null; onOpened: (id: string) => void; onExit: () => void; isMobile: boolean }) {
  const branches = useBranches(repoId, true);
  const desks = useQuery({ queryKey: ["release-desks", repoId ?? ""], queryFn: () => listDesks(repoId ?? "") });
  const locals = useMemo(() => (branches.data?.locals ?? []).map((b) => b.name), [branches.data]);
  const current = branches.data?.current ?? "";
  const [base, setBase] = useState("");
  const [head, setHead] = useState("");
  const [opening, setOpening] = useState(false);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => { if (!base && locals.length) setBase(defaultBase(locals, current)); }, [base, locals, current]);
  useEffect(() => { if (!head && current) setHead(current); }, [head, current]);
  const open = async () => {
    setOpening(true);
    setError(null);
    try {
      const desk = await openDesk(repoId ?? "", base, head);
      onOpened(desk.id);
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setOpening(false);
    }
  };
  const header = <ReleaseDeskHeader baseRef={base || "base"} headRef={head || "head"} onExit={onExit} compact={isMobile} />;
  const body = (
    <div className="mx-auto w-full max-w-lg space-y-5 p-4 sm:p-8" data-testid="release-chooser">
      <div>
        <h2 className="flex items-center gap-2 text-lg font-semibold text-slate-100"><GitCompareArrows className="h-5 w-5 text-sky-400" />Compare two branches</h2>
        <p className="mt-1 text-sm leading-relaxed text-slate-400">The desk pins both branches as they are on this machine, groups every changed file into areas and builds fact sheets without AI. It never fetches, checks out, merges, commits, pushes or publishes.</p>
      </div>
      <div className="grid grid-cols-[1fr_auto_1fr] items-end gap-2">
        <label className="text-xs text-slate-400">Release into
          <select className="mt-1 w-full rounded-md border border-slate-700 bg-slate-950 px-2 py-2 font-mono text-sm text-slate-100" value={base} onChange={(e) => setBase(e.target.value)} aria-label="Base branch">
            {locals.map((name) => <option key={name} value={name}>{name}</option>)}
          </select>
        </label>
        <span className="pb-2 text-slate-500">←</span>
        <label className="text-xs text-slate-400">New work from
          <select className="mt-1 w-full rounded-md border border-slate-700 bg-slate-950 px-2 py-2 font-mono text-sm text-slate-100" value={head} onChange={(e) => setHead(e.target.value)} aria-label="Head branch">
            {locals.map((name) => <option key={name} value={name}>{name}</option>)}
          </select>
        </label>
      </div>
      <button type="button" className={`${buttonClass.primary} w-full py-2 text-sm`} disabled={!base || !head || base === head || opening} onClick={() => void open()} data-testid="release-open">
        {opening ? <Loader2 className="h-4 w-4 animate-spin" /> : <GitCompareArrows className="h-4 w-4" />}{opening ? "Building the snapshot…" : "Open Release Desk"}
      </button>
      {error && <p className="text-sm text-rose-300" role="alert">{error}</p>}
      {desks.data && desks.data.length > 0 && (
        <div>
          <div className="mb-1 text-[11px] font-semibold uppercase tracking-[0.09em] text-slate-400">Earlier desks</div>
          <ul className="divide-y divide-slate-800 rounded-md border border-slate-800">
            {desks.data.map((d) => (
              <li key={d.id}><button type="button" className="flex w-full items-center justify-between gap-2 px-3 py-2 text-left text-sm hover:bg-slate-800/50" onClick={() => onOpened(d.id)}>
                <span className="font-mono text-slate-200">{d.baseRef} ← {d.headRef}</span><span className="text-xs text-slate-500">{new Date(d.updatedAt).toLocaleString()}</span>
              </button></li>
            ))}
          </ul>
        </div>
      )}
    </div>
  );
  if (isMobile) {
    return <div className="gct-mobile-shell text-slate-50" data-testid="git-control-tower" role="application"><TopSafeArea>{header}</TopSafeArea><div className="gct-mobile-content overflow-auto">{body}</div></div>;
  }
  return <div className="flex h-full flex-col bg-slate-950 text-slate-50" data-testid="git-control-tower" role="application">{header}<div className="flex-1 overflow-auto">{body}</div></div>;
}

function DraftPaneTabs({ tab, onTab, desk }: { tab: DeskTab; onTab: (t: DeskTab) => void; desk?: { draft?: { title: string }; themes?: { themes: unknown[] } } }) {
  return (
    <div className="flex items-center gap-3 border-b border-slate-800 bg-slate-900/90 px-3 py-1.5">
      <span className="flex items-center gap-1.5 pr-2 text-sm font-semibold text-slate-200"><GitCompareArrows className="h-3.5 w-3.5 text-slate-500" />Release draft</span>
      <div role="tablist" aria-label="Release draft" className="flex items-center gap-1">
        {TABS.map((t) => (
          <button key={t.id} type="button" role="tab" aria-selected={tab === t.id} onClick={() => onTab(t.id)} data-testid={`release-tab-${t.id}`}
            className={`rounded-md px-3 py-1.5 text-sm font-medium transition-colors ${tab === t.id ? "bg-sky-500/10 text-sky-300" : "text-slate-400 hover:text-slate-200"}`}>
            {t.label}
            {t.id === "handoff" && desk?.draft?.title ? <span className="ml-1 inline-block h-1.5 w-1.5 rounded-full bg-cyan-400 align-middle" aria-hidden="true" /> : null}
          </button>
        ))}
      </div>
    </div>
  );
}

function DeskView({ deskRef, onExit, onChoose, isMobile, sidebarWidth = 320, stackSide = "left" }: { deskRef: DeskRef; onExit: () => void; onChoose: () => void; isMobile: boolean; sidebarWidth?: number; stackSide?: "left" | "right" }) {
  const controller = useReleaseDesk(deskRef);
  const { desk } = controller;
  const [tab, setTab] = useState<DeskTab>("area");
  const [area, setArea] = useState<string | null>(null);
  const [mobilePage, setMobilePage] = useState<"areas" | "themes" | "draft" | "handoff">("areas");
  const [filter, setFilter] = useState<AreaFilter>("all");
  const [areasCollapsed, setAreasCollapsed] = useState(false);
  const [evidenceKeys, setEvidenceKeys] = useState<Set<string>>(new Set());
  const onEvidence = useCallback((block: ReleaseDraftBlock | null) => setEvidenceKeys(evidenceKeysFor(block)), []);
  const selectArea = (key: string) => { setArea(key); setTab("area"); };

  if (!desk) {
    const header = <ReleaseDeskHeader baseRef="" headRef="" onExit={onExit} onChangeBranches={onChoose} compact={isMobile} />;
    const state = controller.loadError
      ? <div className="p-6 text-sm text-rose-300" role="alert">{controller.loadError} <button type="button" className="ml-2 underline" onClick={onChoose}>Choose branches</button></div>
      : <div className="flex items-center gap-2 p-6 text-sm text-slate-400"><Loader2 className="h-4 w-4 animate-spin" />Opening the desk…</div>;
    return isMobile
      ? <div className="gct-mobile-shell text-slate-50" data-testid="git-control-tower" role="application"><TopSafeArea>{header}</TopSafeArea><div className="gct-mobile-content">{state}</div></div>
      : <div className="flex h-full flex-col bg-slate-950 text-slate-50" data-testid="git-control-tower" role="application">{header}{state}</div>;
  }

  const baseRef = desk.base?.ref ?? "";
  const headRef = desk.head?.ref ?? "";

  if (isMobile) {
    const progress = desk.run?.areas;
    const running = progress && ["running", "cancelling"].includes(progress.state);
    const items: BottomNavItem[] = [
      { id: "areas", label: "Areas", icon: <Layers aria-hidden="true" />, active: mobilePage === "areas", testId: "release-nav-areas", badge: running ? { value: progress.total - progress.succeeded, max: 999, tone: "info" as const, label: "summaries running" } : undefined },
      { id: "themes", label: "Themes", icon: <ListTree aria-hidden="true" />, active: mobilePage === "themes", testId: "release-nav-themes" },
      { id: "draft", label: "Draft", icon: <FileText aria-hidden="true" />, active: mobilePage === "draft", testId: "release-nav-draft" },
      { id: "handoff", label: "Handoff", icon: <Send aria-hidden="true" />, active: mobilePage === "handoff", testId: "release-nav-handoff" },
    ];
    let content: JSX.Element;
    if (mobilePage === "areas" && area) {
      content = <div className="flex h-full flex-col overflow-auto"><button type="button" className="flex items-center gap-1 px-3 pt-3 text-sm text-sky-300" onClick={() => setArea(null)}><ChevronLeft className="h-4 w-4" />Areas</button><AreaDetail controller={controller} areaKey={area} compact /></div>;
    } else if (mobilePage === "areas") {
      content = (
        <div className="flex h-full min-h-0 flex-col">
          <div className="flex items-center justify-between px-3 py-2">
            <span className="flex items-center gap-2 text-base font-semibold text-slate-100">Areas <span className="rounded bg-slate-800/80 px-1.5 py-0.5 font-mono text-[10px] text-slate-400">{desk.areas.length}</span></span>
            <span className="text-xs text-slate-500">{formatCount(desk.totals?.commits)} commits</span>
          </div>
          <div className="border-b border-slate-800 px-2"><AreaFilterTabs desk={desk} filter={filter} onChange={setFilter} counts /></div>
          {running && (
            <div className="border-b border-slate-800 px-3 py-2 text-xs text-slate-300">
              <div className="flex justify-between"><span className="flex items-center gap-1.5"><Loader2 className="h-3 w-3 animate-spin text-cyan-300" />Summarizing {progress.succeeded + progress.cached} of {progress.total}</span></div>
              <div className="mt-1.5 h-1 overflow-hidden rounded bg-slate-800"><div className="h-full bg-cyan-400" style={{ width: `${progress.total ? ((progress.succeeded + progress.cached) / progress.total) * 100 : 0}%` }} /></div>
            </div>
          )}
          <div className="min-h-0 flex-1 overflow-auto"><AreaList desk={desk} selected={area} onSelect={setArea} filter={filter} compact /></div>
          <ReleaseRunPanel controller={controller} tab="area" onTab={(t) => setMobilePage(t === "area" ? "areas" : t)} bar />
        </div>
      );
    } else if (mobilePage === "themes") {
      content = <div className="h-full overflow-auto"><ThemesTab controller={controller} compact /></div>;
    } else if (mobilePage === "draft") {
      content = <DraftTab controller={controller} compact />;
    } else {
      content = <HandoffTab controller={controller} compact />;
    }
    return (
      <div className="gct-mobile-shell text-slate-50" data-testid="git-control-tower" data-mobile-shell="true" role="application">
        <TopSafeArea><ReleaseDeskHeader desk={desk} baseRef={baseRef} headRef={headRef} onExit={onExit} onChangeBranches={onChoose} compact /></TopSafeArea>
        <MovedBanner desk={desk} deskRef={deskRef} headRef={headRef} busy={controller.busy} run={controller.run} compact />
        <div className="gct-mobile-content" data-testid="gct-mobile-content">{content}</div>
        <BottomNav items={items} label="Release Desk navigation" testId="release-mobile-nav" className="gct-mobile-tabbar" presentation="flow" safeArea="inset" activeIndicator="slide" onItemSelect={(item) => setMobilePage(item.id as typeof mobilePage)} />
      </div>
    );
  }

  const sidebar = (
    <div className="grid min-h-0 shrink-0 gap-1.5 p-1.5" style={{ width: sidebarWidth, gridTemplateRows: areasCollapsed ? "auto minmax(0,1fr)" : "minmax(0,1fr) minmax(0,min(25rem,51%))" }}>
      <AreasPanel desk={desk} selected={tab === "area" ? area : null} onSelect={selectArea} collapsed={areasCollapsed} onToggle={() => setAreasCollapsed((v) => !v)} evidenceKeys={tab === "draft" ? evidenceKeys : undefined} />
      <div className="min-h-0"><ReleaseRunPanel controller={controller} tab={tab} onTab={setTab} /></div>
    </div>
  );
  let pane: JSX.Element;
  if (tab === "area") {
    pane = area ? (
      <div className="h-full overflow-auto">
        <button type="button" className="flex items-center gap-1 px-6 pt-4 text-xs text-slate-400 hover:text-slate-200" onClick={() => setArea(null)}><ChevronLeft className="h-3.5 w-3.5" />Snapshot</button>
        <AreaDetail controller={controller} areaKey={area} />
      </div>
    ) : <div className="h-full overflow-auto"><SnapshotOverview controller={controller} onSelect={selectArea} /></div>;
  } else if (tab === "themes") {
    pane = <ThemesTab controller={controller} />;
  } else if (tab === "draft") {
    pane = <DraftTab controller={controller} onEvidence={onEvidence} />;
  } else {
    pane = <HandoffTab controller={controller} />;
  }
  const main = (
    <section className="flex min-w-0 flex-1 flex-col overflow-hidden border-slate-800 bg-slate-950" data-testid="release-draft-pane">
      <DraftPaneTabs tab={tab} onTab={setTab} desk={desk} />
      <div className="min-h-0 flex-1 overflow-hidden">{pane}</div>
    </section>
  );
  return (
    <div className="flex h-full flex-col bg-slate-950 text-slate-50" data-testid="git-control-tower" role="application">
      <ReleaseDeskHeader desk={desk} baseRef={baseRef} headRef={headRef} onExit={onExit} onChangeBranches={onChoose} />
      <MovedBanner desk={desk} deskRef={deskRef} headRef={headRef} busy={controller.busy} run={controller.run} />
      <div className="flex min-h-0 flex-1 overflow-hidden">
        {stackSide === "left" && <>{sidebar}<div className="w-px bg-slate-800" /></>}
        {main}
        {stackSide === "right" && <><div className="w-px bg-slate-800" />{sidebar}</>}
      </div>
    </div>
  );
}

export function ReleaseDeskWorkspace({ repoId, deskParam, onDeskChange, onExit, isMobile, sidebarWidth, stackSide }: WorkspaceProps) {
  const deskRef = useMemo<DeskRef>(() => ({ repositoryId: repoId ?? "", deskId: deskParam }), [repoId, deskParam]);
  const desks = useQuery({ queryKey: ["release-desks", repoId ?? ""], queryFn: () => listDesks(repoId ?? ""), enabled: deskParam === "" });
  // Opening the mode with no desk resumes the most recent one.
  useEffect(() => {
    if (deskParam === "" && desks.data) onDeskChange(desks.data[0]?.id ?? CHOOSE_DESK);
  }, [deskParam, desks.data, onDeskChange]);
  if (deskParam === "" ) {
    return <div className="flex h-full items-center justify-center bg-slate-950 text-sm text-slate-400" data-testid="git-control-tower"><Loader2 className="mr-2 h-4 w-4 animate-spin" />Opening the Release Desk…</div>;
  }
  if (deskParam === CHOOSE_DESK) {
    return <DeskChooser repoId={repoId} onOpened={onDeskChange} onExit={onExit} isMobile={isMobile} />;
  }
  return <DeskView key={deskParam} deskRef={deskRef} onExit={onExit} onChoose={() => onDeskChange(CHOOSE_DESK)} isMobile={isMobile} sidebarWidth={sidebarWidth} stackSide={stackSide} />;
}

export default ReleaseDeskWorkspace;
