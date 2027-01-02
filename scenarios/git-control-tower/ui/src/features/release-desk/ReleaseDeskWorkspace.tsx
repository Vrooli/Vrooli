// Release Desk mode. Like History mode, it keeps the familiar layout and points
// every slot at a different subject: the header turns blue, Changes becomes
// Areas, Commit becomes Release run, and the Diff slot becomes the Release
// draft pane. The desk only reads local branches and drafts text.
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ChartNoAxesColumn, ChevronLeft, FileText, GitCompareArrows, Layers, ListTree, Loader2, Send } from "lucide-react";
import { BottomNav, type BottomNavItem } from "@vrooli/react-component-library/BottomNav/1";
import type { ReleaseDraftBlock } from "@vrooli/proto-types/git-control-tower/v1/release/release_pb";
import { TopSafeArea } from "../../components/TopSafeArea";
import { useBranches } from "../../lib/hooks";
import { errorMessage, listDesks, openDesk, type DeskRef } from "./api";
import { useDeskTabs } from "./useDeskTabs";
import { useReleaseDesk } from "./useReleaseDesk";
import { type DeskTab } from "./model";
import { buttonClass } from "./parts";
import { ReleaseDeskHeader, MovedBanner } from "./ReleaseDeskHeader";
import { AreaBrowser, AreasPanel, useAreaBrowser } from "./AreasPanel";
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
  const [chosenBase, setBase] = useState("");
  const [chosenHead, setHead] = useState("");
  const preferredBase = defaultBase(locals, "");
  const defaultHead = locals.includes(current) ? current : locals.find(name => name !== preferredBase) ?? locals[0] ?? "";
  const head = locals.includes(chosenHead) ? chosenHead : defaultHead;
  const base = locals.includes(chosenBase) ? chosenBase : defaultBase(locals, head) || locals[0] || "";
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => { heading.current?.focus(); }, []);
  const client = useQueryClient();
  const opening = useMutation({
    mutationFn: () => openDesk(repoId ?? "", base, head),
    onSuccess: () => { void client.invalidateQueries({ queryKey: ["release-desks", repoId ?? ""] }); },
  });
  const header = <ReleaseDeskHeader baseRef={base || "base"} headRef={head || "head"} onExit={onExit} compact={isMobile} />;
  const body = (
    <div className="mx-auto w-full max-w-lg space-y-5 p-4 sm:p-8" data-testid="release-chooser">
      <div>
        <h2 ref={heading} tabIndex={-1} className="flex items-center gap-2 text-lg font-semibold text-slate-100"><GitCompareArrows className="h-5 w-5 text-app-info" />Compare two branches</h2>
        <p className="mt-1 text-sm leading-relaxed text-app-muted-foreground">The desk pins both branches as they are on this machine, groups every changed file into areas and builds fact sheets without AI. It never fetches, checks out, merges, commits, pushes or publishes.</p>
      </div>
      {branches.isError ? <p role="alert" className="text-sm text-rose-300">Couldn’t load local branches. {errorMessage(branches.error)} <button type="button" className="underline" onClick={() => void branches.refetch()}>Retry branches</button></p>
        : branches.isLoading ? <p role="status" className="text-sm text-app-muted-foreground">Loading local branches…</p>
        : locals.length < 2 ? <p role="status" className="text-sm text-app-muted-foreground">This comparison needs two local branches. {locals.length === 1 ? "This repository has one." : "This repository has none."}</p>
        : base === head && <p role="status" className="text-sm text-amber-300">Choose two different branches.</p>}
      <div className="grid grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] items-end gap-2">
        <label className="text-xs text-app-muted-foreground">Release into
          <select disabled={opening.isPending || locals.length < 2} className="mt-1 w-full rounded-md border border-app-border bg-app-background px-2 py-2 font-mono text-sm text-slate-100" value={base} onChange={(e) => setBase(e.target.value)} aria-label="Base branch">
            {locals.map((name) => <option key={name} value={name}>{name}</option>)}
          </select>
        </label>
        <span className="pb-2 text-app-muted-foreground">←</span>
        <label className="text-xs text-app-muted-foreground">New work from
          <select disabled={opening.isPending || locals.length < 2} className="mt-1 w-full rounded-md border border-app-border bg-app-background px-2 py-2 font-mono text-sm text-slate-100" value={head} onChange={(e) => setHead(e.target.value)} aria-label="Head branch">
            {locals.map((name) => <option key={name} value={name}>{name}</option>)}
          </select>
        </label>
      </div>
      <button type="button" className={`${buttonClass.primary} w-full py-2 text-sm`} disabled={!base || !head || base === head || opening.isPending} onClick={() => opening.mutate(undefined, { onSuccess: (desk) => onOpened(desk.id) })} data-testid="release-open">
        {opening.isPending ? <Loader2 className="h-4 w-4 animate-spin" /> : <GitCompareArrows className="h-4 w-4" />}{opening.isPending ? "Building the snapshot…" : "Open Release Desk"}
      </button>
      {opening.error && <p className="text-sm text-rose-300" role="alert">{errorMessage(opening.error)}</p>}
      {desks.isError && <p role="alert" className="text-sm text-rose-300">Couldn’t load earlier desks. {errorMessage(desks.error)} <button type="button" className="underline" onClick={() => void desks.refetch()}>Retry earlier desks</button></p>}
      {desks.data && desks.data.length > 0 && (
        <div>
          <div className="mb-1 text-[11px] font-semibold uppercase tracking-[0.09em] text-app-muted-foreground">Earlier desks</div>
          <ul className="divide-y divide-slate-800 rounded-md border border-slate-800">
            {desks.data.map((d) => (
              <li key={d.id}><button type="button" className="flex w-full items-center justify-between gap-2 px-3 py-2 text-left text-sm hover:bg-app-surface-muted/50" onClick={() => onOpened(d.id)}>
                <span className="min-w-0 truncate font-mono text-slate-200">{d.baseRef} ← {d.headRef}</span><span className="text-xs text-app-muted-foreground">{new Date(d.updatedAt).toLocaleString()}</span>
              </button></li>
            ))}
          </ul>
        </div>
      )}
    </div>
  );
  if (isMobile) {
    return <div className="gct-mobile-shell text-app-foreground" data-testid="git-control-tower" role="application"><TopSafeArea>{header}</TopSafeArea><div className="gct-mobile-content"><div className="h-full overflow-auto">{body}</div></div></div>;
  }
  return <div className="flex h-full flex-col bg-app-background text-app-foreground" data-testid="git-control-tower" role="application">{header}<div className="flex-1 overflow-auto">{body}</div></div>;
}

const deskTabIds = TABS.map((item) => item.id);

function DraftPaneTabs({ tab, onTab, desk }: { tab: DeskTab; onTab: (t: DeskTab) => void; desk?: { draft?: { title: string }; themes?: { themes: unknown[] } } }) {
  const tabs = useDeskTabs(deskTabIds, tab, onTab, "release-workspace-panel");
  return (
    <div className="flex flex-wrap items-center gap-x-4 border-b border-slate-800 bg-app-surface/70 px-4">
      <span className="flex items-center gap-1.5 pr-2 text-sm font-semibold text-slate-200"><GitCompareArrows className="h-3.5 w-3.5 text-app-muted-foreground" />Release draft</span>
      <div role="tablist" aria-label="Release draft" onKeyDown={tabs.onKeyDown} className="flex items-center gap-1">
        {TABS.map((t) => (
          <button key={t.id} type="button" {...tabs.tabProps(t.id)} data-testid={`release-tab-${t.id}`}
            className={`border-b-2 px-2.5 py-3 text-sm font-medium transition-colors ${tab === t.id ? "border-app-info text-sky-300" : "border-transparent text-app-muted-foreground hover:text-slate-200"}`}>
            {t.label}
            {t.id === "handoff" && desk?.draft?.title ? <span className="ml-1 inline-block h-1.5 w-1.5 rounded-full bg-app-primary align-middle" aria-hidden="true" /> : null}
          </button>
        ))}
      </div>
    </div>
  );
}

function DeskView({ deskRef, onExit, onChoose, isMobile, sidebarWidth = 320, stackSide = "left" }: { deskRef: DeskRef; onExit: () => void; onChoose: () => void; isMobile: boolean; sidebarWidth?: number; stackSide?: "left" | "right" }) {
  const controller = useReleaseDesk(deskRef);
  const { desk } = controller;
  const [tab, changeTab] = useState<DeskTab>("area");
  const [draftSection, setDraftSection] = useState<string | null>(null);
  const setTab = (next: DeskTab) => {
    setDraftSection(null);
    changeTab(next);
  };
  const openDraftSection = (sectionId: string) => {
    setDraftSection(sectionId);
    changeTab("draft");
  };
  const [area, setArea] = useState<string | null>(null);
  const [showSnapshot, setShowSnapshot] = useState(false);
  const snapshotControl = useRef<HTMLButtonElement>(null);
  const focusAfterNavigation = useRef(false);
  useEffect(() => {
    if (focusAfterNavigation.current) snapshotControl.current?.focus();
    focusAfterNavigation.current = false;
  }, [area, showSnapshot, tab, isMobile]);
  function navigateSnapshot(show: boolean, key: string | null = null) {
    focusAfterNavigation.current = true;
    setShowSnapshot(show);
    setArea(key);
  }
  const allAreas = useAreaBrowser();
  const failedAreas = useAreaBrowser();
  const [reviewOrigin, setReviewOrigin] = useState<{ tab: DeskTab; area: string | null; collapsed: boolean } | null>(null);
  const browser = reviewOrigin ? failedAreas : allAreas;
  const paneRef = useRef<HTMLElement>(null);
  const [narrowPane, setNarrowPane] = useState(false);
  const hasDesk = Boolean(desk);
  useEffect(() => {
    const pane = paneRef.current;
    if (!pane || typeof ResizeObserver === "undefined") return;
    // The section index and evidence panel take 480px before the editor.
    const observer = new ResizeObserver(([entry]) => {
      if (entry) setNarrowPane(entry.contentRect.width < 800);
    });
    observer.observe(pane);
    return () => observer.disconnect();
  }, [hasDesk, isMobile]);
  const [areasCollapsed, setAreasCollapsed] = useState(false);
  const [evidenceKeys, setEvidenceKeys] = useState<Set<string>>(new Set());
  const onEvidence = useCallback((block: ReleaseDraftBlock | null) => setEvidenceKeys(evidenceKeysFor(block)), []);
  const selectArea = (key: string) => { setShowSnapshot(false); setArea(key); setTab("area"); };

  function reviewFailures() {
    setReviewOrigin({ tab, area, collapsed: areasCollapsed });
    failedAreas.updateQuery("");
    failedAreas.setFilter("all");
    failedAreas.setClosed(new Set());
    setAreasCollapsed(false);
    setArea(null);
    setTab("area");
  }
  function exitReview() {
    if (!reviewOrigin) return;
    setTab(reviewOrigin.tab);
    setArea(reviewOrigin.area);
    setAreasCollapsed(reviewOrigin.collapsed);
    setReviewOrigin(null);
  }

  if (!desk) {
    const header = <ReleaseDeskHeader baseRef="" headRef="" onExit={onExit} onChangeBranches={onChoose} compact={isMobile} />;
    const state = controller.loadError
      ? <div className="p-6 text-sm text-rose-300" role="alert">{controller.loadError} <button type="button" className="ml-2 underline" onClick={onChoose}>Choose branches</button></div>
      : <div className="flex items-center gap-2 p-6 text-sm text-app-muted-foreground"><Loader2 className="h-4 w-4 animate-spin" />Opening the desk…</div>;
    return isMobile
      ? <div className="gct-mobile-shell text-app-foreground" data-testid="git-control-tower" role="application"><TopSafeArea>{header}</TopSafeArea><div className="gct-mobile-content">{state}</div></div>
      : <div className="flex h-full flex-col bg-app-background text-app-foreground" data-testid="git-control-tower" role="application">{header}{state}</div>;
  }

  const actionError = controller.actionError && <div role="alert" className="flex items-center justify-between gap-3 bg-rose-950 px-3 py-2 text-sm text-rose-200">{controller.actionError}<button type="button" className="underline" onClick={controller.clearError}>Dismiss</button></div>;
  const baseRef = desk.base?.ref ?? "";
  const headRef = desk.head?.ref ?? "";

  if (isMobile) {
    const items: BottomNavItem[] = [
      { id: "area", label: "Areas", icon: <Layers aria-hidden="true" />, active: tab === "area", testId: "release-nav-areas" },
      { id: "themes", label: "Themes", icon: <ListTree aria-hidden="true" />, active: tab === "themes", testId: "release-nav-themes" },
      { id: "draft", label: "Draft", icon: <FileText aria-hidden="true" />, active: tab === "draft", testId: "release-nav-draft" },
      { id: "handoff", label: "Handoff", icon: <Send aria-hidden="true" />, active: tab === "handoff", testId: "release-nav-handoff" },
    ];
    let content: JSX.Element;
    if (tab === "area" && area) {
      content = <div className="flex h-full flex-col overflow-auto"><button type="button" ref={snapshotControl} className="flex min-h-11 items-center gap-1 self-start px-3 text-sm text-sky-300" onClick={() => showSnapshot && !reviewOrigin ? navigateSnapshot(true) : setArea(null)}><ChevronLeft className="h-4 w-4" />{reviewOrigin ? "Failed summaries" : showSnapshot ? "Snapshot" : "Areas"}</button><AreaDetail key={area} controller={controller} areaKey={area} compact /></div>;
    } else if (tab === "area" && showSnapshot && !reviewOrigin) {
      content = <div className="h-full overflow-auto">
        <button ref={snapshotControl} type="button" className="flex min-h-11 items-center gap-1 px-3 text-sm text-sky-300" onClick={() => navigateSnapshot(false)}><ChevronLeft className="h-4 w-4" />Areas</button>
        <SnapshotOverview controller={controller} onSelect={key => navigateSnapshot(true, key)} />
      </div>;
    } else if (tab === "area") {
      content = (
        <div className="flex h-full min-h-0 flex-col">
          {!reviewOrigin && <div className="flex items-center justify-between px-3">
            <span className="flex items-center gap-2 text-base font-semibold text-slate-100">Areas <span className="rounded bg-app-surface-muted/80 px-1.5 py-0.5 font-mono text-[10px] text-app-muted-foreground">{desk.areas.length}</span></span>
            <button ref={snapshotControl} type="button" className="flex min-h-11 items-center gap-1.5 px-1 text-sm text-sky-300" onClick={() => navigateSnapshot(true)}><ChartNoAxesColumn className="h-4 w-4" />Snapshot</button>
          </div>}
          <AreaBrowser onExitFailures={reviewOrigin ? exitReview : undefined} desk={desk} selected={area} onSelect={setArea} browser={browser} compact />
          {!reviewOrigin && <ReleaseRunPanel onReviewFailures={reviewFailures} controller={controller} tab="area" onTab={setTab} bar />}
        </div>
      );
    } else if (tab === "themes") {
      content = <div className="h-full overflow-auto"><ThemesTab controller={controller} compact /></div>;
    } else if (tab === "draft") {
      content = <DraftTab draftSection={draftSection} controller={controller} compact />;
    } else {
      content = <HandoffTab onOpenSection={openDraftSection} controller={controller} compact />;
    }
    return (
      <div className="gct-mobile-shell text-app-foreground" data-testid="git-control-tower" data-mobile-shell="true" role="application">
        <TopSafeArea><ReleaseDeskHeader desk={desk} baseRef={baseRef} headRef={headRef} onExit={onExit} onChangeBranches={onChoose} compact /></TopSafeArea>
        {actionError}
        <MovedBanner desk={desk} deskRef={deskRef} headRef={headRef} busy={controller.busy} run={controller.run} compact />
        <div className="gct-mobile-content" data-testid="gct-mobile-content">{content}</div>
        <BottomNav items={items} label="Release Desk navigation" testId="release-mobile-nav" className="gct-mobile-tabbar" presentation="flow" safeArea="inset" activeIndicator="slide" onItemSelect={(item) => {
          if (item.id === "area" && tab === "area" && (area || showSnapshot)) navigateSnapshot(false);
          setTab(item.id as DeskTab);
        }} />
      </div>
    );
  }

  const sidebar = (
    <div className="grid min-h-0 shrink-0 gap-1.5 p-1.5" style={{ width: sidebarWidth, maxWidth: "38%", gridTemplateRows: areasCollapsed ? "auto minmax(0,1fr)" : "minmax(0,1fr) minmax(0,min(25rem,51%))" }}>
      <AreasPanel onExitFailures={reviewOrigin ? exitReview : undefined} browser={browser} desk={desk} selected={tab === "area" ? area : null} onSelect={selectArea} collapsed={areasCollapsed} onToggle={() => setAreasCollapsed((v) => !v)} evidenceKeys={tab === "draft" ? evidenceKeys : undefined} />
      <div className="min-h-0"><ReleaseRunPanel onReviewFailures={reviewOrigin ? undefined : reviewFailures} controller={controller} tab={tab} onTab={setTab} /></div>
    </div>
  );
  let pane: JSX.Element;
  if (tab === "area") {
    pane = area ? (
      <div className="h-full overflow-auto">
        <button type="button" className="flex items-center gap-1 px-6 pt-4 text-xs text-app-muted-foreground hover:text-slate-200" onClick={() => setArea(null)}><ChevronLeft className="h-3.5 w-3.5" />Snapshot</button>
        <AreaDetail key={area} controller={controller} areaKey={area} />
      </div>
    ) : <div className="h-full overflow-auto"><SnapshotOverview controller={controller} onSelect={selectArea} /></div>;
  } else if (tab === "themes") {
    pane = <div className="h-full overflow-auto"><ThemesTab controller={controller} compact={narrowPane} /></div>;
  } else if (tab === "draft") {
    pane = <DraftTab draftSection={draftSection} controller={controller} compact={narrowPane} onEvidence={onEvidence} />;
  } else {
    pane = <HandoffTab onOpenSection={openDraftSection} controller={controller} compact={narrowPane} />;
  }
  const main = (
    <section ref={paneRef} className="flex min-w-0 flex-1 flex-col overflow-hidden border-slate-800 bg-app-background" data-testid="release-draft-pane">
      <DraftPaneTabs tab={tab} onTab={setTab} desk={desk} />
      <div role="tabpanel" id="release-workspace-panel" aria-labelledby={`release-workspace-panel-tab-${tab}`} tabIndex={0} className="min-h-0 flex-1 overflow-hidden">{pane}</div>
    </section>
  );
  return (
    <div className="flex h-full flex-col bg-app-background text-app-foreground" data-testid="git-control-tower" role="application">
      <ReleaseDeskHeader desk={desk} baseRef={baseRef} headRef={headRef} onExit={onExit} onChangeBranches={onChoose} />
      {actionError}
      <MovedBanner desk={desk} deskRef={deskRef} headRef={headRef} busy={controller.busy} run={controller.run} />
      <div className="flex min-h-0 flex-1 overflow-hidden">
        {stackSide === "left" && <>{sidebar}<div className="w-px bg-app-surface-muted" /></>}
        {main}
        {stackSide === "right" && <><div className="w-px bg-app-surface-muted" />{sidebar}</>}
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
  if (deskParam === "" && desks.isError && !desks.data) {
    return <div className="p-4" role="alert">{errorMessage(desks.error)} <button className={buttonClass.secondary} onClick={() => void desks.refetch()}>Retry</button> <button className={buttonClass.ghost} onClick={() => onDeskChange(CHOOSE_DESK)}>Choose branches</button></div>;
  }
  if (deskParam === "") {
    return <div className="flex h-full items-center justify-center bg-app-background text-sm text-app-muted-foreground" data-testid="git-control-tower"><Loader2 className="mr-2 h-4 w-4 animate-spin" />Opening the Release Desk…</div>;
  }
  if (deskParam === CHOOSE_DESK) {
    return <DeskChooser key={repoId ?? ""} repoId={repoId} onOpened={onDeskChange} onExit={onExit} isMobile={isMobile} />;
  }
  return <DeskView key={JSON.stringify([repoId, deskParam])} deskRef={deskRef} onExit={onExit} onChoose={() => onDeskChange(CHOOSE_DESK)} isMobile={isMobile} sidebarWidth={sidebarWidth} stackSide={stackSide} />;
}

export default ReleaseDeskWorkspace;
