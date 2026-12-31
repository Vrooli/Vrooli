import { WorkspaceInspector } from "./layout/WorkspaceInspector";
import { usePendingWorkspaceChanges } from "./lib/hooks-core";
import { useAppViewport } from "./hooks/useAppViewport";
import { PushSafetyProvider } from "./components/PushSafetyIndicators";
import type { PendingCommitAuthorization } from "./components/CommitAuthorizationDialog";
import { readSkipPrecommitPreference, writeSkipPrecommitPreference } from "./lib/commitAuthorizationPreference";
// DOC: docs/concepts/ARCHITECTURE.md
// App orchestrates the 3-pane git-control-tower UI. See the Architecture
// doc for component boundaries and the operational targets (OT-P1-002 etc.)
// driving future work; performance characteristics are tracked in
// docs/perf/.
import { lazy, Suspense, useState, useCallback, useEffect, useLayoutEffect, useRef, useMemo } from "react";
import { create } from "@bufbuild/protobuf";
import { AuthorityStatusSchema } from "@vrooli/proto-types/git-control-tower/v1/human_control/human_control_pb";
import { StagedMessageMode, WorktreeSelectionSource } from "@vrooli/proto-types/git-control-tower/v1/advisory/advisory_pb";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { emitShortcutIntent, HOST_SHORTCUT_ACTION_OPEN_GLOBAL_SWITCHER } from "@vrooli/iframe-bridge";
import { StatusHeader } from "./components/StatusHeader";
import { MobileHeader } from "./components/MobileHeader";
import TopSafeArea from "./components/TopSafeArea";
import { chromeTheme } from "@vrooli/react-component-library/ChromeTheme";
import { MobileNav } from "./components/MobileNav";
import { FileList } from "./components/FileList";
import { HistoryFileList } from "./components/HistoryFileList";
import { DiffViewer } from "./components/DiffViewer";
import { CommitPanel } from "./components/CommitPanel";
import { mergeContinuationMessage } from "./features/commit-message/message";
import { commitAttemptFeedback, recoverCommittedQueueSelection } from "./features/commit-message/commitRecovery";
import { DiscardConfirmationModal, type DiscardFile } from "./components/DiscardConfirmationModal";
import { DeleteConfirmationModal } from "./components/DeleteConfirmationModal";
import { StageSameNameConfirmationModal } from "./components/StageSameNameConfirmationModal";
import { StageDuringSuggestionModal } from "./components/StageDuringSuggestionModal";
import { inspectQueueCommitReadiness, queueCommitBlockMessage, toQueuedStageSelection, withStageQueueDispatchLock, type QueuedCommitTarget, type QueuedStageSelection } from "./features/commit-message/stageQueue";
import { listWorktreeSuggestionQueue } from "./features/commit-message/api";
import { useWorktreeSuggestionQueue, type PendingSuggestionStage } from "./features/commit-message/useWorktreeSuggestionQueue";
import { RelatedFilesPanel } from "./components/RelatedFilesPanel";
import { ModalLoading } from "./components/ModalLoading";
import { type LayoutPreset, type LayoutSection } from "./components/LayoutSettingsModal";
import { DeferredSettingsModal as SettingsModal } from "./components/DeferredSettingsModal";

import { useGlobalKeydown, useUrlState, parseUrlState, useScenarioReviewState } from "./hooks";
import { useMediaQuery } from "@vrooli/react-component-library/useMediaQuery/1";
import type { UrlState, ReviewTab } from "./hooks";
import type { GroupingRule } from "./components/FileList";
import { fetchAuthorityStatus, fetchMutationPreview, fetchRepoStatus, getCommitAttempt, issueMutationIntent, RemoteOperationError } from "./lib/api";
import type { AuthorityStatus, CommitResponse, RepoHistoryEntry, ViewMode, FileViewMode, GroupingRulesConfig, PrecommitRunResult, CommitRequest, StageResponse } from "./lib/api";
import { createStageBatcher, type StageBatcher } from "./lib/stage-batcher";
import { commitPreviewMatchesCurrent } from "./lib/commit-authorization";
import { getFileTypeInfo } from "./lib/fileTypes";
import { GCT_CHROME_COLOR } from "./lib/chrome";
import { experienceSignal } from "./lib/experience";
import type { ViewingCommit } from "./components/HistoryModeHeader";
import { computeNextSelection, moveDesktopPane, normalizeDesktopPaneOrder, selectStackSlots, type DesktopPane, type DesktopPaneOrder, type SelectionEntry } from "./AppSelection";
import { ProposalInboxShortcut, ProposalsSection } from "./features/proposals/ProposalsSection";
import { GripVertical } from "lucide-react";

import type { SyncActivity } from "./App.types";
import {
  useMutationErrorToasts,
  useNotifications,
  STICKY,
  TRANSIENT_MS
} from "./lib/notifications";
import {
  useRepoStatus,
  useRepoHistory,
  useDiff,
  useSyncStatus,
  useStageFiles,
  useUnstageFiles,
  useCommit,
  usePrecommitConfig,
  useSavePrecommitConfig,
  useDiscardFiles,
  useIgnoreFile,
  usePush,
  usePull,
  useSaveFileContent,
  useDeletePath,
  useRepos,
  useOpenRepo,
  useCloneRepo,
  useSetActiveRepo,
  useRemoveRepo,
  useCreateBranch,
  useSwitchBranch,
  usePublishBranch,
  useRepoSelection,
  useGroupingRules,
  useRepoGroups,
  useSaveGroupingRules,
  queryKeys,
} from "./lib/hooks";
import { invalidateFileDiffVariants, invalidateManualRefresh } from "./lib/hooks-query-invalidations";

const ScenarioReviewPanel = lazy(() => import("./components/ScenarioReviewPanel").then(module => ({ default: module.ScenarioReviewPanel })));
const ProposalWorkspace = lazy(() => import("./features/proposals/ProposalWorkspace").then(module => ({ default: module.ProposalWorkspace })));
const ReleaseDeskWorkspace = lazy(() => import("./features/release-desk/ReleaseDeskWorkspace").then(module => ({ default: module.ReleaseDeskWorkspace })));
const RepositoryStats = lazy(() => import("./features/stats/RepositoryStats"));
const SourceDistributionPanel = lazy(() => import("./components/SourceDistributionPanel").then(module => ({ default: module.SourceDistributionPanel })));
const GitHistory = lazy(() => import("./components/GitHistory").then(module => ({ default: module.GitHistory })));
const UpstreamInfoModal = lazy(() => import("./components/UpstreamInfoModal").then(module => ({ default: module.UpstreamInfoModal })));
const FileSearchModal = lazy(() => import("./components/FileSearchModal").then(module => ({ default: module.FileSearchModal })));
const MobileFileSearch = lazy(() => import("./components/MobileFileSearch").then(module => ({ default: module.MobileFileSearch })));
const PushSafetyDialog = lazy(() => import("./components/PushSafetyDialog").then(module => ({ default: module.PushSafetyDialog })));
const CommitAuthorizationDialog = lazy(() => import("./components/CommitAuthorizationDialog").then(module => ({ default: module.CommitAuthorizationDialog })));
const InlineCommitReview = lazy(() => import("./components/CommitAuthorizationDialog").then(module => ({ default: module.InlineCommitReview })));
const panelLoading = <div role="status" className="p-4 text-sm text-app-muted-foreground">Loading workspace…</div>;
const historyLoading = <div role="status" className="flex h-full items-center justify-center text-sm text-app-muted-foreground">Loading history…</div>;
const sourceDistributionLoading = <ModalLoading label="Loading source distributions…" />;
const searchLoading = <ModalLoading label="Loading file search…" />;
const upstreamInfoLoading = <ModalLoading label="Loading upstream details…" />;
const pushSafetyLoading = <ModalLoading label="Loading push safety review…" />;
const commitAuthorizationLoading = <ModalLoading label="Loading commit authorization…" />;
const layoutRestoreState = (
  <div className="h-full w-full p-4" role="status" aria-label="Restoring workspace layout" aria-busy="true">
    <div className="mb-3 h-8 w-40 animate-pulse rounded-md bg-app-surface-muted/70" />
    <div className="grid h-[calc(100%-2.75rem)] grid-cols-1 gap-3 sm:grid-cols-[minmax(0,1fr)_minmax(16rem,30%)]">
      <div className="animate-pulse rounded-lg border border-slate-800 bg-app-surface/40" />
      <div className="hidden grid-rows-3 gap-3 sm:grid">
        <div className="animate-pulse rounded-lg border border-slate-800 bg-app-surface/40" />
        <div className="animate-pulse rounded-lg border border-slate-800 bg-app-surface/40" />
        <div className="animate-pulse rounded-lg border border-slate-800 bg-app-surface/40" />
      </div>
    </div>
  </div>
);

type GroupingRuleLike = Partial<GroupingRule> & { prefix?: string };

function precommitResultForPanel(result: NonNullable<CommitResponse["precommit"]>): PrecommitRunResult {
  return {
    status: result.status,
    command: result.command,
    exit_code: result.exitCode,
    summary: result.summary,
    stdout: result.stdout,
    stderr: result.stderr,
    duration_ms: Number(result.durationMs),
    override_allowed: result.overrideAllowed,
    timestamp: result.timestamp,
  };
}

function isLayoutSection(value: string): value is LayoutSection {
  return value === "changes" || value === "diff" || value === "commit" || value === "history" || value === "review";
}

function isLayoutPreset(value: string): value is LayoutPreset {
  return value === "classic" || value === "split" || value === "bottom";
}

function isGroupingRuleLike(value: unknown): value is GroupingRuleLike {
  return typeof value === "object" && value !== null;
}

function isPresent<T>(value: T | null): value is T {
  return value !== null;
}

/** Elapsed time for an in-flight remote operation, e.g. "8s" or "2m 04s". */
function formatElapsed(elapsedMs: number): string {
  const totalSeconds = Math.max(0, Math.floor(elapsedMs / 1000));
  const minutes = Math.floor(totalSeconds / 60);
  const seconds = totalSeconds % 60;
  if (minutes === 0) return `${seconds}s`;
  return `${minutes}m ${String(seconds).padStart(2, "0")}s`;
}

const commitConfirmationPreferenceKey = "gct.commitConfirmation.skip";

function readCommitConfirmationPreference(): boolean {
  try {
    return window.localStorage.getItem(commitConfirmationPreferenceKey) === "true";
  } catch {
    return false;
  }
}

function writeCommitConfirmationPreference(skip: boolean): void {
  try {
    if (skip) {
      window.localStorage.setItem(commitConfirmationPreferenceKey, "true");
    } else {
      window.localStorage.removeItem(commitConfirmationPreferenceKey);
    }
  } catch {
    // A restricted browser storage context should not block a commit.
  }
}

const initialSidebarWidth = 400;

export default function App() {
  const queryClient = useQueryClient();
  useAppViewport();
  const { repoId, setRepoId } = useRepoSelection();
  const isMobile = useMediaQuery("(max-width: 639px), (max-width: 939px) and (max-height: 480px)");
  const mainRef = useRef<HTMLDivElement | null>(null);
  const stackRef = useRef<HTMLDivElement | null>(null);
  // Refs for inner grid containers driven by changesHeight / historyHeight.
  // During panel drag we write style.gridTemplateRows imperatively on these
  // refs so App's React state isn't updated on every mousemove. The state is
  // committed once on mouseup so it still persists to localStorage.
  const sidebarGridRef = useRef<HTMLDivElement | null>(null);
  const topStackGridRef = useRef<HTMLDivElement | null>(null);

  const [sidebarWidth, setSidebarWidth] = useState(initialSidebarWidth);
  const [changesHeight, setChangesHeight] = useState(420);
  const [historyHeight, setHistoryHeight] = useState(200);
  const [changesCollapsed, setChangesCollapsed] = useState(false);
  const [historyCollapsed, setHistoryCollapsed] = useState(true);
  const [commitCollapsed, setCommitCollapsed] = useState(true);
  const [isResizingStack, setIsResizingStack] = useState(false);
  const [isResizingSplit, setIsResizingSplit] = useState(false);
  const [isResizingHistory, setIsResizingHistory] = useState(false);
  const [historyLimit, setHistoryLimit] = useState(50);
  const historyMaxLimit = 200;
  const [historySearch, setHistorySearch] = useState("");
  const [historyScopeFilter, setHistoryScopeFilter] = useState<string | null>(null);
  const [historyWorkingSetOnly, setHistoryWorkingSetOnly] = useState(false);
  const [historyGrepPrefix, setHistoryGrepPrefix] = useState<string | null>(null);
  const [isHistoryFiltersOpen, setIsHistoryFiltersOpen] = useState(false);
  const stackResize = useRef<
    | { mode: "left" | "right"; start: number; max: number }
    | { mode: "bottom"; top: number; height: number }
    | null
  >(null);
  const splitResize = useRef<{ top: number; height: number } | null>(null);
  const historyResize = useRef<{ bottom: number } | null>(null);
  const sidebarMinWidth = 200;
  const diffMinWidth = 320;
  const [fileViewMode, setFileViewMode] = useState<FileViewMode>("flat");
  const viewModeTouchedRef = useRef(false);
  const viewModeReportedRef = useRef(false);
  const fileViewModeRef = useRef(fileViewMode);
  fileViewModeRef.current = fileViewMode;
  const [groupingRules, setGroupingRules] = useState<GroupingRule[]>([]);
  const [groupingRulesDirty, setGroupingRulesDirty] = useState(false);
  const [groupingLoadedKey, setGroupingLoadedKey] = useState<string | null>(null);
  const [layoutPreset, setLayoutPreset] = useState<LayoutPreset>("classic");
  const [primaryPanel, setPrimaryPanel] = useState<LayoutSection>("diff");
  const [desktopPaneOrder, setDesktopPaneOrder] = useState<DesktopPaneOrder>(["diff", "changes", "history", "commit"]);
  const [draggingPane, setDraggingPane] = useState<DesktopPane | null>(null);
  const [dropTargetPane, setDropTargetPane] = useState<DesktopPane | null>(null);
  const layoutRatiosRef = useRef({ sidebarWidth: 0.32, stackHeight: 0.4, changesHeight: 0.52, historyHeight: 0.25 });
  const lastLayoutViewportRef = useRef<{ width: number; height: number } | null>(null);
  const [layoutLoadedKey, setLayoutLoadedKey] = useState<string | null>(null);
  const [stackHeight, setStackHeight] = useState(320);
  const [statsOpen, setStatsOpen] = useState(false);
  const [isSettingsOpen, setIsSettingsOpen] = useState(false);
  const [paneDragEnabled, setPaneDragEnabled] = useState(false);
  useEffect(() => {
    if (!paneDragEnabled) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") setPaneDragEnabled(false);
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [paneDragEnabled]);
  const [isSourceDistributionOpen, setIsSourceDistributionOpen] = useState(false);
  const [sourceDistributionId, setSourceDistributionId] = useState<string | null>(null);
  const [reviewScenarioSlug, setReviewScenarioSlug] = useState("");
  // URL overrides are captured once on mount so the hook can prioritize URL params
  const urlInitOverridesRef = useRef<{ activeTab?: ReviewTab; agentRunId?: string | null } | undefined>(undefined);
  const scenarioReview = useScenarioReviewState(reviewScenarioSlug, {
    urlOverrides: urlInitOverridesRef.current,
  });
  // Mobile-specific state: which panel is currently active on mobile
  const [mobileActivePanel, setMobileActivePanel] = useState<LayoutSection>(() => {
    if (typeof window === "undefined") return "changes";
    const stored = localStorage.getItem("gct.mobileActivePanel");
    if (stored && isLayoutSection(stored)) {
      return stored;
    }
    return "changes";
  });
  // A remote operation in flight. Tracked separately from the mutation's isPending so the
  // preflight fetch, which runs before the mutation starts, is also visibly in progress.
  const [syncActivity, setSyncActivity] = useState<SyncActivity | null>(null);
  const [syncElapsedMs, setSyncElapsedMs] = useState(0);
  const { notify, notifySync, updateSync } = useNotifications();
  const [isUpstreamInfoOpen, setIsUpstreamInfoOpen] = useState(false);
  // File search state
  const [isFileSearchOpen, setIsFileSearchOpen] = useState(false);
  const [hasOpenedFileSearch, setHasOpenedFileSearch] = useState(false);
  const openFileSearch = useCallback(() => {
    setHasOpenedFileSearch(true);
    setIsFileSearchOpen(true);
  }, []);
  // Track if viewing a non-changed file (any file from search)
  const [isViewingAnyFile, setIsViewingAnyFile] = useState(false);
  // Related files panel state
  const [showRelatedFiles, setShowRelatedFiles] = useState(false);
  const [relatedFilesForPath, setRelatedFilesForPath] = useState<string | undefined>();
  const [scrollToFile, setScrollToFile] = useState<string | undefined>();
  // File blame mode (viewing history for a specific file)
  const [viewingFileBlame, setViewingFileBlame] = useState<{
    path: string;
    filename: string;
  } | null>(null);
  // Pending file/folder delete confirmation
  const [pendingDeletePath, setPendingDeletePath] = useState<{
    path: string;
    isDir: boolean;
  } | null>(null);
  // Track whether URL initialization is complete (state variable, not ref, for proper batching)
  const [urlInitComplete, setUrlInitComplete] = useState(false);

  useEffect(() => {
    chromeTheme.setBase({ statusColor: GCT_CHROME_COLOR, fillColor: GCT_CHROME_COLOR });
  }, []);

	useEffect(() => {
    if (fileViewMode !== "grouped" || groupingRules.length === 0) {
      setHistoryScopeFilter(null);
    }
  }, [fileViewMode, groupingRules.length]);

  useEffect(() => {
    if (!syncActivity) {
      setSyncElapsedMs(0);
      return;
    }
    const tick = () => setSyncElapsedMs(Date.now() - syncActivity.startedAt);
    tick();
    const interval = window.setInterval(tick, 1000);
    return () => window.clearInterval(interval);
  }, [syncActivity]);

  // Selected file state
  const selectionKey = useCallback(
    (entry: { path: string; staged: boolean }) => `${entry.staged ? "1" : "0"}:${entry.path}`,
    []
  );
  const [selectedFile, setSelectedFile] = useState<string | undefined>();
  const [selectedIsStaged, setSelectedIsStaged] = useState(false);
  const [selectedIsUntracked, setSelectedIsUntracked] = useState(false);
  const [selectedFiles, setSelectedFiles] = useState<Array<{ path: string; staged: boolean }>>([]);
  const lastSelectedKeyRef = useRef<string | null>(null);
  const [confirmingDiscard, setConfirmingDiscard] = useState<string | null>(null);
  const [pendingDiscardFiles, setPendingDiscardFiles] = useState<DiscardFile[] | null>(null);
  const [pendingStageSameNameFiles, setPendingStageSameNameFiles] = useState<string[] | null>(null);
  const [confirmingIgnore, setConfirmingIgnore] = useState<string | null>(null);
  const [_lastCommitHash, setLastCommitHash] = useState<string | undefined>();
  const [commitError, setCommitError] = useState<string | undefined>();
  const [precommitFailure, setPrecommitFailure] = useState<PrecommitRunResult | null>(null);
  const [pendingPrecommitCommit, setPendingPrecommitCommit] = useState<{ request: CommitRequest; repositoryId: string } | null>(null);
  const pendingPrecommitCommitRef = useRef<{ request: CommitRequest; repositoryId: string } | null>(null);
  const [pendingCommitAuthorization, setPendingCommitAuthorization] = useState<PendingCommitAuthorization | null>(null);
  const [isAuthorizingCommit, setIsAuthorizingCommit] = useState(false);
  const commitPreviewPending = useRef(false);
  const [dontAskAgain, setDontAskAgain] = useState(false);
  const [skipPrecommitInDialog, setSkipPrecommitInDialogState] = useState(readSkipPrecommitPreference);
  const setSkipPrecommitInDialog = useCallback((value: boolean) => {
    setSkipPrecommitInDialogState(value);
    writeSkipPrecommitPreference(value);
  }, []);
  const [skipCommitConfirmation, setSkipCommitConfirmation] = useState(readCommitConfirmationPreference);
  // Survives the mobile Changes-panel unmount so its scroll position is restored
  // when the operator switches away and back (desktop keeps panels mounted).
  const changesScrollTopRef = useRef(0);
  const [commitMessage, setCommitMessage] = useState(
    () => localStorage.getItem("gct.commitMessage") ?? ""
  );
  // History mode: when viewing a previous commit
  const [viewingCommit, setViewingCommit] = useState<ViewingCommit | null>(null);
  const [proposalView, setProposalView] = useState<string | null>(() => parseUrlState(window.location.search).proposal ?? null);
  // Release Desk mode: null when closed, otherwise a desk ID, "choose" or "" (resume the latest desk).
  const [releaseView, setReleaseView] = useState<string | null>(() => parseUrlState(window.location.search).release ?? null);
  const [proposalFile, setProposalFile] = useState<string | undefined>(() => parseUrlState(window.location.search).proposalFile);
  const [proposalRevision, setProposalRevision] = useState<number | undefined>(() => parseUrlState(window.location.search).proposalRevision);
  const handleOpenProposal = useCallback((id: string, revision?: number) => {
    setProposalView(id); setProposalFile(undefined); setProposalRevision(revision);
  }, []);
  // View mode for diff viewer
  const [viewMode, setViewMode] = useState<ViewMode>("diff");

  // Track whether we've initialized from URL (prevents clearing URL on first render)
  const initializedFromUrlRef = useRef(false);
  // Track whether URL specified a primary panel (prevents localStorage from overriding it)
  const urlSetPrimaryRef = useRef(false);

  // URL state management - handle browser back/forward and initial state
  const handleUrlStateChange = useCallback((state: UrlState) => {
    setProposalView(state.proposal ?? null);
    setReleaseView(state.release ?? null);
    setProposalFile(state.proposalFile);
    setProposalRevision(state.proposalRevision);
    setIsSourceDistributionOpen(Boolean(state.sourceDistributionId));
    setSourceDistributionId(state.sourceDistributionId ?? null);
    if (state.file) {
      const isAnyFile = state.anyFile === true;
      setSelectedFile(state.file);
      setSelectedIsStaged(state.staged ?? false);
      setSelectedIsUntracked(false);
      setSelectedFiles([]);
      setIsViewingAnyFile(isAnyFile);
      setViewingCommit(null);
      // Default mode: "source" for anyFile, "diff" for changed files
      if (!state.mode) {
        setViewMode(isAnyFile ? "source" : "diff");
      }
    }
    if (state.mode) {
      setViewMode(state.mode);
    }
    if (state.panel === "related" && state.file) {
      setShowRelatedFiles(true);
      setRelatedFilesForPath(state.file);
    } else if (state.panel === "changes") {
      setShowRelatedFiles(false);
      setRelatedFilesForPath(undefined);
    }
    if (state.commit) {
      // Note: Full history mode restoration would require fetching commit details
      // For now, we just store the hash - user can click on the commit in history to fully restore
    }
    if (state.primary) {
      if (isLayoutSection(state.primary)) {
        setPrimaryPanel(state.primary);
        setMobileActivePanel(state.primary);
      }
    } else {
      setPrimaryPanel("diff");
    }
    if (state.reviewScenario) {
      setReviewScenarioSlug(state.reviewScenario);
    }
    if (state.reviewTab) {
      scenarioReview.update({ activeTab: state.reviewTab });
    }
    if (state.agentRunId) {
      scenarioReview.update({ agentRunId: state.agentRunId });
    }
  }, [scenarioReview]);

  const { updateState: updateUrlState } = useUrlState({
    onStateChange: handleUrlStateChange
  });

  // Initialize state from URL on mount
  useEffect(() => {
    const initialState = parseUrlState(window.location.search);
    if (initialState.primary) {
      urlSetPrimaryRef.current = true;
    }
    // Capture URL overrides for the scenario review hook
    if (initialState.reviewTab || initialState.agentRunId) {
      urlInitOverridesRef.current = {
        activeTab: initialState.reviewTab,
        agentRunId: initialState.agentRunId ?? null,
      };
    }
    if (initialState.proposal || initialState.release !== undefined || initialState.file || initialState.commit || initialState.primary || initialState.reviewScenario || initialState.agentRunId || initialState.sourceDistributionId) {
      handleUrlStateChange(initialState);
    }
    // Mark as initialized so URL update effect can run
    initializedFromUrlRef.current = true;
    // Mark URL init complete (batched with other state updates from handleUrlStateChange)
    setUrlInitComplete(true);
    // Only run on mount
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // Update URL when relevant state changes (skip until initialized from URL)
  useEffect(() => {
    // Don't update URL until we've processed initial URL state
    if (!initializedFromUrlRef.current) return;

    const urlState: UrlState = {};
    if (proposalView) { urlState.proposal = proposalView; urlState.proposalFile = proposalFile; urlState.proposalRevision = proposalRevision; }
    if (releaseView !== null) urlState.release = releaseView;

    if (selectedFile) {
      urlState.file = selectedFile;
    }
    if (selectedIsStaged) {
      urlState.staged = true;
    }
    if (viewMode && viewMode !== "diff") {
      urlState.mode = viewMode;
    }
    if (showRelatedFiles) {
      urlState.panel = "related";
    }
    if (viewingCommit?.hash) {
      urlState.commit = viewingCommit.hash;
    }

    if (primaryPanel !== "diff") {
      urlState.primary = primaryPanel;
    }
    if (reviewScenarioSlug) {
      urlState.reviewScenario = reviewScenarioSlug;
    }
    if (scenarioReview.state.activeTab && scenarioReview.state.activeTab !== "overview") {
      urlState.reviewTab = scenarioReview.state.activeTab;
    }
    if (isViewingAnyFile) {
      urlState.anyFile = true;
    }
    if (scenarioReview.state.agentRunId) {
      urlState.agentRunId = scenarioReview.state.agentRunId;
    }
    if (isSourceDistributionOpen && sourceDistributionId) {
      urlState.sourceDistributionId = sourceDistributionId;
    }

    updateUrlState(urlState);
  }, [selectedFile, selectedIsStaged, viewMode, showRelatedFiles, viewingCommit?.hash, primaryPanel, reviewScenarioSlug, scenarioReview.state.activeTab, isViewingAnyFile, scenarioReview.state.agentRunId, isSourceDistributionOpen, sourceDistributionId, proposalView, proposalFile, proposalRevision, releaseView, updateUrlState]);

  const stackPosition: "left" | "right" | "bottom" =
    layoutPreset === "bottom" ? "bottom" : layoutPreset === "split" ? "right" : "left";
  const stackSlots = useMemo(() => selectStackSlots(primaryPanel, desktopPaneOrder), [primaryPanel, desktopPaneOrder]);
  const collapsedBySection = useMemo(
    () => ({
      changes: changesCollapsed,
      history: historyCollapsed,
      commit: commitCollapsed,
      diff: false,
      review: false
    }),
    [changesCollapsed, historyCollapsed, commitCollapsed]
  );
  const topPanel = stackSlots.top;
  const middlePanel = stackSlots.middle;
  const bottomPanel = stackSlots.bottom;
  const topCollapsed = collapsedBySection[topPanel];
  const middleCollapsed = collapsedBySection[middlePanel];
  const bottomCollapsed = collapsedBySection[bottomPanel];
  const topStackCollapsed = topCollapsed && middleCollapsed;

  // Queries
  const authorityQuery = useQuery<AuthorityStatus>({
    queryKey: ["authority-status"],
    queryFn: fetchAuthorityStatus,
    staleTime: 30_000,
    retry: false,
  });
  const authorityStatus: AuthorityStatus | undefined = authorityQuery.data ?? (authorityQuery.isError ? create(AuthorityStatusSchema, {
    authenticated: false,
    principalId: "",
    email: "",
    realm: "",
    callerKind: "unknown",
    canMutate: false,
    reason: "Authorization status is unavailable; sign in again before mutating a repository.",
    capabilities: [],
  }) : undefined);
  const statusQuery = useRepoStatus(repoId);
  const refreshRepoStatus = useCallback(async (targetRepo: string) => {
    try {
      const data = await queryClient.fetchQuery({
        queryKey: queryKeys.repoStatus(targetRepo),
        queryFn: ({ signal }) => fetchRepoStatus(targetRepo, false, signal),
        staleTime: 0,
      });
      return { data };
    } catch {
      return { data: undefined };
    }
  }, [queryClient]);
  // Detailed history includes per-commit file lists and checks. Keep that
  // expensive read and its polling tied to a visible History surface; blame
  // mode also consumes the detailed entries while it is active.
  const historyNeedsDetails = isMobile
    ? mobileActivePanel === "history" || Boolean(viewingFileBlame)
    : primaryPanel === "history" || !historyCollapsed || Boolean(viewingFileBlame);
  const historyGrepPattern = historyGrepPrefix ? `${historyGrepPrefix} p` : undefined;
  const historyEffectiveLimit = historyGrepPrefix ? 1000 : historyLimit;
  const historyQuery = useRepoHistory(historyEffectiveLimit, true, repoId, historyGrepPattern, true, historyNeedsDetails || Boolean(historyGrepPattern));
  const syncStatusQuery = useSyncStatus(repoId);
  const diffQuery = useDiff(
    selectedFile,
    viewingCommit || isViewingAnyFile ? false : selectedIsStaged,
    viewingCommit || isViewingAnyFile ? false : selectedIsUntracked,
    viewingCommit?.hash,
    isViewingAnyFile || viewMode === "preview" ? "source" : viewMode,
    isViewingAnyFile,
    repoId
  );
  const pushTargetRef =
    syncStatusQuery.data?.upstream ?? statusQuery.data?.branch.upstream;
  const pushSourceBranch = statusQuery.data?.branch.head;
  const upstreamAhead = syncStatusQuery.data?.ahead ?? statusQuery.data?.branch.ahead ?? 0;
  const upstreamBehind = syncStatusQuery.data?.behind ?? statusQuery.data?.branch.behind ?? 0;
  const hasUpstream =
    syncStatusQuery.data?.has_upstream ?? Boolean(statusQuery.data?.branch.upstream);
  const canAmend = hasUpstream && upstreamAhead > 0;
  const amendDisabledReason = hasUpstream
    ? upstreamAhead > 0
      ? undefined
      : "Last commit already on upstream"
    : "Set upstream before amending";

  // Mutations
  const stageMutation = useStageFiles(repoId);
  const unstageMutation = useUnstageFiles(repoId);
  const commitMutation = useCommit(repoId);
  const precommitConfigQuery = usePrecommitConfig(repoId);
  const savePrecommitConfigMutation = useSavePrecommitConfig(repoId);
  const discardMutation = useDiscardFiles(repoId);
  const ignoreMutation = useIgnoreFile(repoId);
  const pushMutation = usePush(repoId);
  const pullMutation = usePull(repoId);
  const saveFileContentMutation = useSaveFileContent(repoId);
  const deletePathMutation = useDeletePath(repoId);
  const createBranchMutation = useCreateBranch(repoId);
  const switchBranchMutation = useSwitchBranch(repoId);
  const publishBranchMutation = usePublishBranch(repoId);
  const reposQuery = useRepos();
  const openRepoMutation = useOpenRepo();
  const cloneRepoMutation = useCloneRepo();
  const setActiveRepoMutation = useSetActiveRepo();
  const removeRepoMutation = useRemoveRepo();
  const groupingRulesQuery = useGroupingRules(repoId);
  const repoGroupsQuery = useRepoGroups(repoId, statusQuery.data?.status_snapshot_id);
  const saveGroupingRulesMutation = useSaveGroupingRules(repoId);

  // Branch data polling is owned by the visible header; App retains the
  // mutation callbacks and error toasts, which change only after user actions.
  const branchActions = useMemo(() => ({
    createBranch: createBranchMutation.mutateAsync,
    switchBranch: switchBranchMutation.mutateAsync,
    publishBranch: publishBranchMutation.mutateAsync,
    isCreating: createBranchMutation.isPending,
    isSwitching: switchBranchMutation.isPending,
    isPublishing: publishBranchMutation.isPending,
    isLoading: false,
  }), [
    createBranchMutation.mutateAsync,
    createBranchMutation.isPending,
    switchBranchMutation.mutateAsync,
    switchBranchMutation.isPending,
    publishBranchMutation.mutateAsync,
    publishBranchMutation.isPending,
  ]);

  // Mutation result objects change on every render; their mutate functions
  // are stable and keep file-action callbacks from invalidating the list.
  const discardMutate = discardMutation.mutate;
  const ignoreMutate = ignoreMutation.mutate;

  const workspaceChanges = usePendingWorkspaceChanges(repoId);
  const [queuedStagePaths, setQueuedStagePaths] = useState<string[]>([]);
  const stageMutateAsync = stageMutation.mutateAsync;
  const stagePaths = useCallback((paths: string[], targetRepo: string) => stageMutateAsync({ paths, repositoryId: targetRepo || null }), [stageMutateAsync]);
  const unstageMutateAsync = unstageMutation.mutateAsync;
  const unstagePaths = useCallback(
    (paths: string[]) => withStageQueueDispatchLock(repoId ?? "", () => unstageMutateAsync({ paths, repositoryId: repoId ?? null })),
    [repoId, unstageMutateAsync],
  );
  const stageBatcher = useMemo<StageBatcher<StageResponse>>(
    () => createStageBatcher<StageResponse>(
      (paths, { onSuccess, onError, onSettled }) => {
        void withStageQueueDispatchLock(repoId ?? "", () => stagePaths(paths, repoId ?? ""))
          .then(onSuccess, onError)
          .finally(onSettled);
      },
      setQueuedStagePaths,
      { scopeKey: repoId ?? "default" },
    ),
    [repoId, stagePaths],
  );
  useEffect(() => () => stageBatcher.dispose(), [stageBatcher]);
  const [pendingSuggestionStage, setPendingSuggestionStage] = useState<PendingSuggestionStage>(null);
  const queueController = useWorktreeSuggestionQueue({ repoId: repoId ?? undefined, notify, stageBatcher, stagePaths, pendingSuggestionStage, setPendingSuggestionStage, statusQuery, refreshRepoStatus });
  const { stageQueueRepo, stageQueueReady, suggestionStageQueue, queueRecoveryPendingId, startingSuggestionIds, pendingCommitQueueSelectionId, completeQueuedStageSelection, resolveQueuedCommit, stageNextQueuedSelection, retryQueuedSuggestion, refreshQueuedSuggestion, queueSelection, queueWorkAheadAndStartQuick, finalizeQueuedSelection, markQueuedSelectionStale, startQueuedSuggestion, startAllQueuedSuggestions, requestStage, stageQueuedSelectionNow, handleConfirmSuggestionStage, handleQueueSuggestionStage, handleQueueSuggestionStageAndStartQuick, markQueuedCommitPending, restoreQueuedCommitAfterFailure, stageQueueAfterCommit } = queueController;
  const stagedPaths = statusQuery.data?.files.staged;
  const worktreeChangedPaths = useMemo(() => [...new Set([...(statusQuery.data?.files.unstaged ?? []), ...(statusQuery.data?.files.untracked ?? [])])], [statusQuery.data?.files.unstaged, statusQuery.data?.files.untracked]);
  const queueCommitReadiness = useMemo(() => inspectQueueCommitReadiness(suggestionStageQueue, stagedPaths), [stagedPaths, suggestionStageQueue]);
  const queueCommitBlockReason = !stageQueueReady
    ? "Queue status is still loading. Wait for it to load before committing."
    : queueCommitReadiness.ready ? undefined : queueCommitBlockMessage(queueCommitReadiness.reason);
  const isStaging = workspaceChanges.count > 0 || queuedStagePaths.length > 0;
  const pendingPaths = useMemo(
    () => new Set([...workspaceChanges.paths, ...queuedStagePaths]),
    [queuedStagePaths, workspaceChanges.paths],
  );
  const pushSafetyRevision = useMemo(
    () => statusQuery.data?.status_snapshot_id ?? JSON.stringify([statusQuery.data?.branch, statusQuery.data?.files]),
    [statusQuery.data?.status_snapshot_id, statusQuery.data?.branch, statusQuery.data?.files],
  );
  const isDeleting = deletePathMutation.isPending;
  const isDiscarding = discardMutation.isPending;
  const isIgnoring = ignoreMutation.isPending;
  const isPushing = syncActivity?.kind === "push" || pushMutation.isPending;
  const isPulling = syncActivity?.kind === "pull" || pullMutation.isPending;
  // A push can run for minutes. Naming the phase and counting the seconds is what tells
  // the operator the transfer is alive rather than wedged.
  const syncProgressLabel = useMemo(() => {
    if (!syncActivity) return undefined;
    const verb =
      syncActivity.phase === "preflight"
        ? "Checking remote"
        : syncActivity.kind === "push"
          ? "Pushing"
          : "Pulling";
    return syncElapsedMs >= 2000 ? `${verb} ${formatElapsed(syncElapsedMs)}` : `${verb}…`;
  }, [syncActivity, syncElapsedMs]);

  // The sync toast carries progress too, so the transfer stays legible from anywhere in
  // the app — not only from the button that started it. One notice per activity+phase is
  // pushed; the per-second elapsed changes only `update` it. That way dismissing the toast
  // sticks (update is a no-op once it's gone) instead of it reopening on every tick, while
  // a genuine phase change or result still surfaces a fresh notice.
  const syncToastKeyRef = useRef<string | null>(null);
  useEffect(() => {
    if (!syncActivity || !syncProgressLabel) {
      syncToastKeyRef.current = null;
      return;
    }
    const key = `${syncActivity.kind}:${syncActivity.phase}:${syncActivity.startedAt}`;
    if (syncToastKeyRef.current === key) {
      updateSync({ message: syncProgressLabel });
      return;
    }
    syncToastKeyRef.current = key;
    notifySync({
      tone: "info",
      title: syncActivity.kind === "push" ? "Pushing to remote" : "Pulling from remote",
      message: syncProgressLabel,
      durationMs: STICKY
    });
  }, [notifySync, updateSync, syncActivity, syncProgressLabel]);

  useMutationErrorToasts([
    { label: "Stage files", error: stageMutation.error, reset: stageMutation.reset },
    { label: "Unstage files", error: unstageMutation.error, reset: unstageMutation.reset },
    { label: "Discard changes", error: discardMutation.error, reset: discardMutation.reset },
    { label: "Ignore path", error: ignoreMutation.error, reset: ignoreMutation.reset },
    { label: "Create branch", error: createBranchMutation.error, reset: createBranchMutation.reset },
    { label: "Switch branch", error: switchBranchMutation.error, reset: switchBranchMutation.reset },
    { label: "Publish branch", error: publishBranchMutation.error, reset: publishBranchMutation.reset }
  ]);
  // The repository registry knows this path before the full status (and its
  // paginated file list) returns. Use it to restore the saved pane layout
  // without making the whole workspace wait on Git status.
  const repoDir = statusQuery.data?.repo_dir ?? reposQuery.data?.repos.find((repo) => String(repo.id) === repoId)?.path;
  const repoKey = useMemo(
    () => (repoDir ? encodeURIComponent(repoDir) : "unknown"),
    [repoDir]
  );
  const isWorkspaceLayoutRestoring = Boolean(
    (!repoId && (reposQuery.isLoading || reposQuery.data?.active_id)) ||
    (repoId && !statusQuery.isError && (!repoDir || layoutLoadedKey !== repoKey))
  );

  // Handlers
  const handleRefresh = useCallback(() => {
    invalidateManualRefresh(queryClient, repoId, selectedFile);
  }, [queryClient, repoId, selectedFile]);

  const repoActions = useMemo(
    () => ({
      repos: reposQuery.data,
      openStats: repoId ? () => setStatsOpen(true) : undefined,
      isLoading: reposQuery.isLoading,
      openRepo: openRepoMutation.mutateAsync,
      cloneRepo: cloneRepoMutation.mutateAsync,
      setActiveRepo: setActiveRepoMutation.mutateAsync,
      removeRepo: removeRepoMutation.mutateAsync,
      isOpening: openRepoMutation.isPending,
      isCloning: cloneRepoMutation.isPending,
      isSettingActive: setActiveRepoMutation.isPending,
      isRemoving: removeRepoMutation.isPending
    }),
    [
      repoId,
      reposQuery.data,
      reposQuery.isLoading,
      openRepoMutation.isPending,
      openRepoMutation.mutateAsync,
      cloneRepoMutation.isPending,
      cloneRepoMutation.mutateAsync,
      setActiveRepoMutation.isPending,
      setActiveRepoMutation.mutateAsync,
      removeRepoMutation.isPending,
      removeRepoMutation.mutateAsync
    ]
  );

  useEffect(() => {
    if (repoId || !reposQuery.data?.active_id) return;
    setRepoId(String(reposQuery.data.active_id));
  }, [repoId, reposQuery.data?.active_id, setRepoId]);

  useEffect(() => {
    setSelectedFile(undefined);
    setSelectedFiles([]);
    setSelectedIsStaged(false);
    setSelectedIsUntracked(false);
    setViewingCommit(null);
    setIsViewingAnyFile(false);
    setShowRelatedFiles(false);
  }, [repoId]);

  const handleRepoChange = useCallback(
    (nextRepoId: string | null) => {
      setProposalView(null);
      setProposalFile(undefined);
      setProposalRevision(undefined);
      setRepoId(nextRepoId);
    },
    [setRepoId]
  );

  const orderedFiles = useMemo<Array<{ path: string; staged: boolean }>>(() => {
    const files = statusQuery.data?.files;
    if (!files) return [];

    return [
      ...(files.conflicts ?? []).map((path) => ({ path, staged: false })),
      ...(files.staged ?? []).map((path) => ({ path, staged: true })),
      ...(files.unstaged ?? []).map((path) => ({ path, staged: false })),
      ...(files.untracked ?? []).map((path) => ({ path, staged: false }))
    ];
  }, [statusQuery.data?.files]);
  const untrackedSet = useMemo(
    () => new Set(statusQuery.data?.files?.untracked ?? []),
    [statusQuery.data?.files?.untracked]
  );

  const workingSetPaths = useMemo<string[]>(() => {
    const files = statusQuery.data?.files;
    if (!files) return [];
    return [
      ...(files.staged ?? []),
      ...(files.unstaged ?? []),
      ...(files.untracked ?? []),
      ...(files.conflicts ?? [])
    ];
  }, [statusQuery.data?.files]);

  const normalizeGroupingRules = useCallback(
    (rawRules: GroupingRuleLike[]): GroupingRule[] => {
      return rawRules
        .map((rule, index) => {
          const rawPrefixes = Array.isArray(rule?.prefixes)
            ? rule.prefixes
            : typeof rule?.prefix === "string"
              ? [rule.prefix]
              : [];
          const prefixes = rawPrefixes.map((prefix) => prefix.trim()).filter((prefix) => prefix);
          if (prefixes.length === 0) return null;
          const label =
            typeof rule?.label === "string" && rule.label.trim()
              ? rule.label.trim()
              : prefixes[0] ?? `Group ${index + 1}`;
          const mode: GroupingRule["mode"] = rule?.mode === "segment" ? "segment" : "prefix";
          const id =
            typeof rule?.id === "string" && rule.id.trim()
              ? rule.id.trim()
              : `group-${prefixes[0] ?? index}`;
          return { id, label, prefixes, mode };
        })
        .filter(isPresent);
    },
    []
  );

  const handleGroupingRulesChange = useCallback((rules: GroupingRule[]) => {
    setGroupingRules(rules);
    setGroupingRulesDirty(true);
  }, []);

  // Grouped view is available for stored manual rules or server-derived groups.
  const groupingAvailable = useMemo(() => {
    const hasManualRules = groupingRules.some((rule) => {
      const rawPrefixes = Array.isArray(rule?.prefixes)
        ? rule.prefixes
        : typeof rule?.prefix === "string"
          ? [rule.prefix]
          : [];
      return rawPrefixes.some((prefix) => prefix.trim());
    });
    return hasManualRules || (repoGroupsQuery.data?.groups.length ?? 0) > 0;
  }, [groupingRules, repoGroupsQuery.data?.groups.length]);

  const handleCycleViewMode = useCallback(() => {
    viewModeTouchedRef.current = true;
    setFileViewMode((prev) => {
      if (prev === "flat") return groupingAvailable ? "grouped" : "tree";
      if (prev === "grouped") return "tree";
      return "flat";
    });
  }, [groupingAvailable]);

  const orderedKeys = useMemo(() => orderedFiles.map((entry) => selectionKey(entry)), [orderedFiles, selectionKey]);
  const orderedKeyToEntry = useMemo(
    () => new Map(orderedFiles.map((entry) => [selectionKey(entry), entry])),
    [orderedFiles, selectionKey]
  );
  const orderedIndexMap = useMemo(
    () => new Map(orderedKeys.map((key, index) => [key, index])),
    [orderedKeys]
  );
  const selectedKeySet = useMemo(
    () => new Set(selectedFiles.map((entry) => selectionKey(entry))),
    [selectedFiles, selectionKey]
  );

  /** Apply a computed selection and update primary-file state */
  const applySelection = useCallback(
    (nextSelection: SelectionEntry[], nextKey: string) => {
      setSelectedFiles(nextSelection);
      lastSelectedKeyRef.current = nextKey;

      if (nextSelection.length === 0) {
        setSelectedFile(undefined);
        setSelectedIsStaged(false);
        setSelectedIsUntracked(false);
        return;
      }

      const clickedEntry = orderedKeyToEntry.get(nextKey) ?? { path: nextKey.slice(2), staged: nextKey.startsWith("1:") };
      const clickedStillSelected = nextSelection.some((entry) => selectionKey(entry) === nextKey);
      const primary = clickedStillSelected
        ? clickedEntry
        : nextSelection[nextSelection.length - 1] ?? clickedEntry;
      setSelectedFile(primary.path);
      setSelectedIsStaged(primary.staged);
      setSelectedIsUntracked(!primary.staged && untrackedSet.has(primary.path));
      setIsViewingAnyFile(false);
      if (showRelatedFiles) {
        setRelatedFilesForPath(primary.path);
      } else {
        setRelatedFilesForPath(undefined);
      }
    },
    [orderedKeyToEntry, selectionKey, untrackedSet, showRelatedFiles],
  );

  const handleSelectFile = useCallback(
    (path: string, staged: boolean, event: React.MouseEvent<HTMLLIElement>) => {
      const nextKey = selectionKey({ path, staged });
      const lastKey = lastSelectedKeyRef.current;
      const isToggle = event.metaKey || event.ctrlKey;
      const isRange = event.shiftKey && lastKey && orderedIndexMap.has(lastKey);
      const mode: "single" | "toggle" | "range" = isRange ? "range" : isToggle ? "toggle" : "single";

      const nextSelection = computeNextSelection(
        nextKey, lastKey, mode, selectedFiles,
        orderedIndexMap, orderedKeys, orderedKeyToEntry, selectionKey,
      );
      applySelection(nextSelection, nextKey);
    },
    [
      orderedIndexMap,
      orderedKeyToEntry,
      orderedKeys,
      selectionKey,
      selectedFiles,
      applySelection,
    ]
  );

  // --- Mobile multi-select ---
  const [mobileSelectionMode, setMobileSelectionMode] = useState(false);

  const handleMobileSelectFile = useCallback(
    (path: string, staged: boolean, mode: "toggle" | "range") => {
      const nextKey = selectionKey({ path, staged });
      const lastKey = lastSelectedKeyRef.current;
      const nextSelection = computeNextSelection(
        nextKey, lastKey, mode, selectedFiles,
        orderedIndexMap, orderedKeys, orderedKeyToEntry, selectionKey,
      );
      applySelection(nextSelection, nextKey);
    },
    [orderedIndexMap, orderedKeyToEntry, orderedKeys, selectionKey, selectedFiles, applySelection],
  );

  const handleEnterSelectionMode = useCallback(
    (path: string, staged: boolean) => {
      setMobileSelectionMode(true);
      const nextKey = selectionKey({ path, staged });
      const entry = orderedKeyToEntry.get(nextKey) ?? { path, staged };
      setSelectedFiles([entry]);
      lastSelectedKeyRef.current = nextKey;
      setSelectedFile(path);
      setSelectedIsStaged(staged);
      setSelectedIsUntracked(!staged && untrackedSet.has(path));
    },
    [selectionKey, orderedKeyToEntry, untrackedSet],
  );

  const handleExitSelectionMode = useCallback(() => {
    setMobileSelectionMode(false);
    setSelectedFiles([]);
    setSelectedFile(undefined);
    setSelectedIsStaged(false);
    setSelectedIsUntracked(false);
    lastSelectedKeyRef.current = null;
  }, []);

  // Auto-exit mobile selection mode when entering history or tree view
  useEffect(() => {
    if (mobileSelectionMode && (viewingCommit || fileViewMode === "tree")) {
      setMobileSelectionMode(false);
    }
  }, [mobileSelectionMode, viewingCommit, fileViewMode]);

  const handleStagePaths = useCallback(
    (paths: string[]) => {
      if (!paths.length) return;
      requestStage(paths, (data) => {
        invalidateFileDiffVariants(queryClient, repoId, paths);
        if (data.warnings?.length) {
          notify({
            tone: "warning",
            title: "Some files were skipped",
            message: data.warnings.join("\n"),
            dedupeKey: "gct.stage.warnings"
          });
        }
      });
    },
    [notify, queryClient, repoId, requestStage]
  );

  const handleUnstagePaths = useCallback(
    (paths: string[]) => {
      if (paths.length === 0) return;
      void unstagePaths(paths).then(() => {
        invalidateFileDiffVariants(queryClient, repoId, paths);
      }).catch(() => undefined);
    },
    [unstagePaths, queryClient, repoId],
  );

  const handleClearFileSelection = useCallback(() => {
    const primary = selectedFiles[selectedFiles.length - 1];
    if (!primary) return;
    applySelection([primary], selectionKey(primary));
  }, [applySelection, selectedFiles, selectionKey]);

  // Explicit per-file controls must never stage the rest of a selection.
  const handleStageFile = useCallback((path: string) => handleStagePaths([path]), [handleStagePaths]);
  const handleUnstageFile = useCallback((path: string) => handleUnstagePaths([path]), [handleUnstagePaths]);

  const handleStageAll = useCallback(() => {
    const files = statusQuery.data?.files;
    if (files) handleStagePaths([...files.unstaged, ...files.untracked, ...files.conflicts]);
  }, [handleStagePaths, statusQuery.data?.files]);

  const handleRequestStageFilesWithSameName = useCallback((path: string) => {
    const files = statusQuery.data?.files;
    if (!files) return;
    const basename = path.split("/").pop() || path;
    const matches = Array.from(new Set([
      ...(files.staged ?? []),
      ...(files.unstaged ?? []),
      ...(files.untracked ?? []),
      ...(files.conflicts ?? []),
    ].filter((candidate) => (candidate.split("/").pop() || candidate) === basename))).sort();
    if (matches.length > 1) setPendingStageSameNameFiles(matches);
  }, [statusQuery.data?.files]);

  const handleConfirmStageFilesWithSameName = useCallback(() => {
    if (!pendingStageSameNameFiles) return;
    handleStagePaths(pendingStageSameNameFiles);
    setPendingStageSameNameFiles(null);
  }, [handleStagePaths, pendingStageSameNameFiles]);

  const handleUnstagePathsAsync = useCallback(
    async (paths: string[]) => {
      if (paths.length === 0) return;
      await unstagePaths(paths);
    },
    [unstagePaths]
  );

  const handleQueueStagedExtras = useCallback(async (paths: string[], activeCommitHeadPaths: string[] = []): Promise<boolean> => {
    const targetRepo = repoId ?? "";
    let savedSelection: Awaited<ReturnType<typeof queueSelection>> | undefined;
    const activeCommitHead = activeCommitHeadPaths.length > 0
      ? { selectionId: `active-head:${crypto.randomUUID()}`, paths: [...new Set(activeCommitHeadPaths)] }
      : undefined;
    try {
      if (stageQueueRepo !== targetRepo) {
        notify({ tone: "warning", title: "Repository changed", message: "Review the staged files in the current repository before queueing them." });
        return false;
      }
      if ((repoId ?? "") !== targetRepo || stageQueueRepo !== targetRepo) {
        notify({ tone: "warning", title: "Repository changed", message: "The staged selection belongs to a different repository now. Review it before queueing." });
        return false;
      }
      const saved = await queueSelection(paths, WorktreeSelectionSource.HEAD_TO_INDEX, activeCommitHead);
      if (!saved || typeof saved === "string") return false;
      savedSelection = saved;
      if ((repoId ?? "") !== targetRepo || stageQueueRepo !== targetRepo) {
        notify({ tone: "warning", title: "Selection saved; review queue", message: "The files were saved, but the active repository changed before they could be unstaged. Review the saved selection before continuing." });
        return false;
      }
      await handleUnstagePathsAsync(paths);
      if ((repoId ?? "") !== targetRepo || stageQueueRepo !== targetRepo) {
        notify({ tone: "warning", title: "Repository changed", message: "The files were unstaged, but the repository changed before they could be queued. Review them in the file list." });
        return false;
      }
      const finalized = await finalizeQueuedSelection(saved.selectionId, saved.snapshotDigest, targetRepo);
      if (!finalized) notify({ tone: "warning", title: "Selection saved; finish queueing", message: "The files are saved in the queue, but their staged state changed before handoff completed. Use Finish queueing on that selection to recover." });
      else if (activeCommitHead) stageNextQueuedSelection();
      return finalized;
    } catch (error) {
      notify({ tone: savedSelection ? "warning" : "error", title: savedSelection ? "Selection saved; finish queueing" : "Could not queue staged files", message: savedSelection ? `The files are saved in the queue, but unstage did not finish. Use Finish queueing on that selection. ${error instanceof Error ? error.message : ""}` : error instanceof Error ? error.message : "The files could not be saved for a follow-up selection." });
      return false;
    }
  }, [finalizeQueuedSelection, handleUnstagePathsAsync, notify, queueSelection, repoId, stageNextQueuedSelection, stageQueueRepo]);

  const handleFinishQueuedUnstage = useCallback(async (selection: QueuedStageSelection) => {
    const targetRepo = repoId ?? "";
    if (stageQueueRepo !== targetRepo || !selection.selectionId || !selection.snapshotDigest) return;
    try {
      const latest = await fetchRepoStatus(targetRepo);
      if ((repoId ?? "") !== targetRepo || stageQueueRepo !== targetRepo) return;
      const staged = new Set(latest.files.staged ?? []);
      const stillStaged = selection.paths.filter(path => staged.has(path));
      if (stillStaged.length) await handleUnstagePathsAsync(stillStaged);
      const finalized = await finalizeQueuedSelection(selection.selectionId, selection.snapshotDigest, targetRepo);
      if (!finalized) throw new Error("The saved files changed before queue handoff finished. Review them and try again.");
    } catch (error) {
      const message = error instanceof Error ? error.message : String(error);
      if (/selected content does not match saved snapshot/i.test(message)) {
        try {
          await markQueuedSelectionStale(selection, "The saved staged version no longer matches the current file contents.");
          notify({ tone: "warning", title: "Saved version changed", message: "The selection was unstaged, but its files changed since capture. Review the current files, then use “Stage current files into this commit” to stage those versions." });
          return;
        } catch (queueError) {
          notify({ tone: "error", title: "Could not finish queueing", message: `${message} The queue could not save its recovery state: ${queueError instanceof Error ? queueError.message : String(queueError)}` });
          return;
        }
      }
      notify({ tone: "error", title: "Could not finish queueing", message });
    }
  }, [finalizeQueuedSelection, handleUnstagePathsAsync, markQueuedSelectionStale, notify, repoId, stageQueueRepo]);

  const handleStartQueuedSuggestion = useCallback((selection: QueuedStageSelection, mode: StagedMessageMode) => {
    void startQueuedSuggestion(selection, mode);
  }, [startQueuedSuggestion]);
  const handleStartAllQueuedSuggestions = useCallback((mode: StagedMessageMode) => {
    startAllQueuedSuggestions(mode);
  }, [startAllQueuedSuggestions]);

  const handleUnstageAll = useCallback(() => {
    const files = statusQuery.data?.files;
    if (!files || (files.staged?.length ?? 0) === 0) return;

    void unstagePaths(files.staged ?? []).catch(() => undefined);
  }, [unstagePaths, statusQuery.data?.files]);

  const handleDiscardPaths = useCallback(
    (paths: string[], untracked: boolean) => {
      if (paths.length === 0) return;
      discardMutate(
        { paths, untracked },
        {
          onSuccess: () => {
            if (selectedFile && paths.includes(selectedFile)) {
              setSelectedFile(undefined);
            }
            setSelectedFiles((prev) =>
              prev.filter((entry) => entry.staged || !paths.includes(entry.path))
            );
            queryClient.invalidateQueries({ queryKey: queryKeys.repoStatus(repoId) });
          }
        }
      );
    },
    [discardMutate, queryClient, selectedFile, repoId]
  );

  const handleDiscardFile = useCallback(
    (path: string, untracked: boolean) => {
      discardMutate(
        { paths: [path], untracked },
        {
          onSuccess: () => {
            // If we were viewing this file's diff, clear selection
            if (selectedFile === path) {
              setSelectedFile(undefined);
            }
            setSelectedFiles((prev) =>
              prev.filter((entry) => !(entry.path === path && !entry.staged))
            );
            queryClient.invalidateQueries({ queryKey: queryKeys.repoStatus(repoId) });
          }
        }
      );
    },
    [discardMutate, queryClient, selectedFile, repoId]
  );

  const handleDiscardMultiple = useCallback(() => {
    if (!pendingDiscardFiles || pendingDiscardFiles.length === 0) return;

    const trackedPaths = pendingDiscardFiles.filter((f) => !f.untracked).map((f) => f.path);
    const untrackedPaths = pendingDiscardFiles.filter((f) => f.untracked).map((f) => f.path);
    const allPaths = pendingDiscardFiles.map((f) => f.path);

    const cleanup = () => {
      // Clear selection for discarded files
      if (selectedFile && allPaths.includes(selectedFile)) {
        setSelectedFile(undefined);
      }
      setSelectedFiles((prev) => prev.filter((entry) => entry.staged || !allPaths.includes(entry.path)));
      setPendingDiscardFiles(null);
      queryClient.invalidateQueries({ queryKey: queryKeys.repoStatus(repoId) });
    };

    // Handle tracked and untracked separately since API requires specific untracked flag
    if (trackedPaths.length > 0 && untrackedPaths.length > 0) {
      // Both types - chain the mutations
      discardMutate(
        { paths: trackedPaths, untracked: false },
        {
          onSuccess: () => {
            discardMutate(
              { paths: untrackedPaths, untracked: true },
              { onSuccess: cleanup }
            );
          }
        }
      );
    } else if (trackedPaths.length > 0) {
      discardMutate({ paths: trackedPaths, untracked: false }, { onSuccess: cleanup });
    } else if (untrackedPaths.length > 0) {
      discardMutate({ paths: untrackedPaths, untracked: true }, { onSuccess: cleanup });
    }
  }, [pendingDiscardFiles, discardMutate, queryClient, selectedFile, repoId]);

  const handleIgnoreFile = useCallback(
    (path: string, level?: "project" | "group", groupDir?: string) => {
      ignoreMutate(
        { path, level, group_dir: groupDir },
        {
          onSuccess: () => {
            if (selectedFile === path) {
              setSelectedFile(undefined);
            }
            setSelectedFiles((prev) => prev.filter((entry) => entry.path !== path));
            queryClient.invalidateQueries({ queryKey: queryKeys.repoStatus(repoId) });
          }
        }
      );
    },
    [ignoreMutate, queryClient, selectedFile, repoId]
  );

  const handleConfirmDiscard = useCallback(
    (path: string | null) => {
      if (!path) {
        setConfirmingDiscard(null);
        return;
      }

      // Check if this file is part of a multi-selection
      const selectedDiscardable = selectedFiles
        .filter((entry) => !entry.staged)
        .map((entry) => entry.path);
      const isInMultiSelection =
        selectedDiscardable.length > 1 && selectedDiscardable.includes(path);

      if (isInMultiSelection) {
        // Show modal with all selected files
        const filesToDiscard: DiscardFile[] = selectedDiscardable.map((p) => ({
          path: p,
          untracked: untrackedSet.has(p)
        }));
        setPendingDiscardFiles(filesToDiscard);
        setConfirmingIgnore(null);
      } else {
        // Single file - use inline confirmation
        setConfirmingDiscard(path);
        setConfirmingIgnore(null);
      }
    },
    [selectedFiles, untrackedSet]
  );

  const handleConfirmIgnore = useCallback((path: string | null) => {
    setConfirmingIgnore(path);
    if (path) {
      setConfirmingDiscard(null);
    }
  }, []);

  const executeCommit = useCallback(
    async (
      message: string,
      options: { conventional: boolean; amend: boolean; skipHooks?: boolean; authorName?: string; authorEmail?: string },
      intentID: string,
      queuedSelection: QueuedCommitTarget | null,
      stagedPaths: readonly string[],
    ) => {
      setCommitError(undefined);
      setLastCommitHash(undefined);
      const request: CommitRequest = {
        message,
        intent_id: intentID,
        validate_conventional: options.conventional,
        amend: options.amend,
        author_name: options.authorName,
        author_email: options.authorEmail
      };

      pendingCommitQueueSelectionId.current = queuedSelection;
      if (queuedSelection) {
        try { await markQueuedCommitPending(stageQueueRepo, queuedSelection, stagedPaths); }
        catch (error) {
          pendingCommitQueueSelectionId.current = null;
          setCommitError(error instanceof Error ? error.message : "Could not reserve the queued selection for this commit.");
          return;
        }
      }
      const restoreQueueAfterFailure = () => {
        if (queuedSelection) {
          if (pendingCommitQueueSelectionId.current?.entryId === queuedSelection.entryId && pendingCommitQueueSelectionId.current.snapshotDigest === queuedSelection.snapshotDigest) pendingCommitQueueSelectionId.current = null;
          void restoreQueuedCommitAfterFailure(stageQueueRepo, queuedSelection).catch(error => notify({ tone: "error", title: "Could not restore queued commit state", message: error instanceof Error ? error.message : String(error) }));
        }
      };
      const skipHooks = Boolean(options.skipHooks);
      const reconcileCommitAttempt = () => {
        if (!queuedSelection) return;
        void recoverCommittedQueueSelection(getCommitAttempt, intentID, repoId ?? "", queuedSelection, (hash, target) => {
          setLastCommitHash(hash);
          setCommitMessage("");
          pendingCommitQueueSelectionId.current = null;
          stageQueueAfterCommit(target);
          notify({ tone: "success", title: "Commit confirmed", message: `Recovered commit ${hash} from its durable attempt record.` });
        }, (attempt) => {
          const feedback = commitAttemptFeedback(attempt);
          if (feedback) setCommitError(feedback);
        });
      };
      commitMutation.mutate(
        { ...request, skip_precommit_once: skipHooks || undefined },
        {
          onSuccess: (result) => {
            if (result.success && result.hash) {
              setLastCommitHash(result.hash);
              setCommitMessage("");
              stageQueueAfterCommit(queuedSelection);
              pendingCommitQueueSelectionId.current = null;
              setPrecommitFailure(null);
              pendingPrecommitCommitRef.current = null;
              setPendingPrecommitCommit(null);
              // Clear selection if viewing staged diff
              if (selectedIsStaged) {
                setSelectedFile(undefined);
              }
            } else if (result.precommit) {
              restoreQueueAfterFailure();
              setPrecommitFailure(precommitResultForPanel(result.precommit));
              const pending = { request, repositoryId: repoId ?? "" };
              pendingPrecommitCommitRef.current = pending;
              setPendingPrecommitCommit(pending);
              setCommitError(undefined);
            } else {
              restoreQueueAfterFailure();
              // Post-pass failure (e.g. index lock): keep the passed pre-commit reusable
              // so the retry affordance commits without re-streaming.
              setCommitError(
                result.error ||
                  result.validationErrors?.join("; ") ||
                  "Commit failed"
              );
            }
          },
          onError: (error) => {
            // A transport failure cannot prove whether Git created the commit.
            // Keep the durable queue head reserved so the operator can inspect
            // history and use its explicit committed/not-committed recovery.
            if (queuedSelection) pendingCommitQueueSelectionId.current = null;
            setCommitError(queuedSelection
              ? `Commit outcome is uncertain. Inspect repository history, then resolve the queued selection below. ${error.message}`
              : `Commit outcome is uncertain. Inspect repository history before retrying. ${error.message}`);
            reconcileCommitAttempt();
          }
        }
      );
    },
    [commitMutation, markQueuedCommitPending, notify, pendingCommitQueueSelectionId, repoId, restoreQueuedCommitAfterFailure, selectedIsStaged, stageQueueAfterCommit, stageQueueRepo]
  );

  const handleCommit = useCallback(
    async (
      message: string,
      options: { conventional: boolean; amend: boolean; skipHooks?: boolean; authorName?: string; authorEmail?: string },
    ) => {
      if (commitPreviewPending.current) return;
      if (isStaging) { setCommitError("Wait for pending file changes before committing."); return; }
      setCommitError(undefined);
      if (authorityQuery.isError) {
        setCommitError("Authorization status is unavailable; sign in again before committing.");
        return;
      }
      if (authorityQuery.data && !authorityQuery.data.canMutate) {
        setCommitError(authorityQuery.data.reason || "human authorization is required before committing");
        return;
      }
      commitPreviewPending.current = true;
      setIsAuthorizingCommit(true);
      try {
        const latestQueue = await listWorktreeSuggestionQueue(repoId ?? "");
        const preview = await fetchMutationPreview({ repositoryId: repoId ?? "", operation: "repo.commit" }, repoId ?? undefined);
        const queueEntries = latestQueue.entries.map(toQueuedStageSelection);
        const queueReadiness = inspectQueueCommitReadiness(queueEntries, preview.stagedFiles);
        if (!queueReadiness.ready) {
          setCommitError(queueCommitBlockMessage(queueReadiness.reason));
          return;
        }
        const queuedSelection = queueReadiness.target;
        const pending = {
          message,
          options,
          preview,
        };
        if (skipCommitConfirmation) {
          setIsAuthorizingCommit(true);
          try {
            const intent = await issueMutationIntent({
              repositoryId: preview.repositoryId,
              operation: preview.operation,
              expectedRevision: preview.expectedRevision,
              subjectDigest: preview.subjectDigest,
            }, repoId ?? undefined);
            await executeCommit(message, { ...options, skipHooks: Boolean(options.skipHooks) }, intent.intentId, queuedSelection, preview.stagedFiles);
          } finally {
            setIsAuthorizingCommit(false);
          }
          return;
        }
        setSkipPrecommitInDialog(Boolean(options.skipHooks));
        setDontAskAgain(false);
        setPendingCommitAuthorization(pending);
      } catch (error) {
        setCommitError(error instanceof Error ? error.message : String(error));
      } finally {
        commitPreviewPending.current = false;
        setIsAuthorizingCommit(false);
      }
    },
    [isStaging, authorityQuery.data, authorityQuery.isError, executeCommit, repoId, setSkipPrecommitInDialog, skipCommitConfirmation]
  );

  const handleConfirmCommit = useCallback(async () => {
    const pending = pendingCommitAuthorization;
    if (!pending || commitPreviewPending.current) return;
    const activeRepositoryId = repoId ?? "";
    if (pending.preview.repositoryId !== activeRepositoryId) {
      setPendingCommitAuthorization(null);
      setCommitError("The selected repository changed after this preview. Review the commit again before authorizing it.");
      return;
    }
    commitPreviewPending.current = true;
    setIsAuthorizingCommit(true);
    try {
      const latestQueue = await listWorktreeSuggestionQueue(activeRepositoryId);
      const currentPreview = await fetchMutationPreview({ repositoryId: activeRepositoryId, operation: "repo.commit" }, activeRepositoryId || undefined);
      if (!commitPreviewMatchesCurrent(pending.preview, currentPreview)) {
        setPendingCommitAuthorization(null);
        setCommitError("The repository changed after this preview. Review the updated commit before authorizing it.");
        return;
      }
      const queueReadiness = inspectQueueCommitReadiness(latestQueue.entries.map(toQueuedStageSelection), currentPreview.stagedFiles);
      if (!queueReadiness.ready) {
        setPendingCommitAuthorization(null);
        setCommitError(queueCommitBlockMessage(queueReadiness.reason));
        return;
      }
      const queuedSelection = queueReadiness.target;
      if (dontAskAgain) {
        writeCommitConfirmationPreference(true);
        setSkipCommitConfirmation(true);
      }
      const intent = await issueMutationIntent({
        repositoryId: currentPreview.repositoryId,
        operation: currentPreview.operation,
        expectedRevision: currentPreview.expectedRevision,
        subjectDigest: currentPreview.subjectDigest,
      }, activeRepositoryId || undefined);
      setPendingCommitAuthorization(null);
      await executeCommit(pending.message, { ...pending.options, skipHooks: skipPrecommitInDialog }, intent.intentId, queuedSelection, currentPreview.stagedFiles);
    } catch (error) {
      setCommitError(error instanceof Error ? error.message : String(error));
    } finally {
      commitPreviewPending.current = false;
      setIsAuthorizingCommit(false);
    }
  }, [dontAskAgain, executeCommit, pendingCommitAuthorization, repoId, skipPrecommitInDialog]);

  const handleCommitSkipPrecommit = useCallback(async () => {
    const pending = pendingPrecommitCommitRef.current ?? pendingPrecommitCommit;
    if (pending && pending.repositoryId !== (repoId ?? "")) {
      pendingPrecommitCommitRef.current = null;
      setPendingPrecommitCommit(null);
      setPrecommitFailure(null);
      setCommitError("The selected repository changed after this precommit check. Review the commit again before overriding the check.");
      return;
    }
    const pendingRequest = pending?.request ?? { message: commitMessage.trim() };
    let request = { ...pendingRequest };
    let commitStagedPaths: readonly string[] = [];
    setPrecommitFailure(null);
    try {
      const preview = await fetchMutationPreview({ repositoryId: repoId ?? "", operation: "repo.commit" }, repoId ?? undefined);
      commitStagedPaths = preview.stagedFiles;
      const latestQueue = await listWorktreeSuggestionQueue(stageQueueRepo);
      const queueReadiness = inspectQueueCommitReadiness(latestQueue.entries.map(toQueuedStageSelection), commitStagedPaths);
      if (!queueReadiness.ready) {
        setCommitError(queueCommitBlockMessage(queueReadiness.reason));
        return;
      }
      pendingCommitQueueSelectionId.current = queueReadiness.target;
      const intent = await issueMutationIntent({
        repositoryId: preview.repositoryId,
        operation: preview.operation,
        expectedRevision: preview.expectedRevision,
        subjectDigest: preview.subjectDigest,
      }, repoId ?? undefined);
      request = { ...pendingRequest, intent_id: intent.intentId };
    } catch (error) {
      setCommitError(error instanceof Error ? error.message : "Could not refresh repository status before committing.");
      return;
    }
    if (pendingCommitQueueSelectionId.current) {
      try { await markQueuedCommitPending(stageQueueRepo, pendingCommitQueueSelectionId.current, commitStagedPaths, true); }
      catch (error) {
        setCommitError(error instanceof Error ? error.message : "Could not reserve the queued selection for this commit.");
        return;
      }
    }
    commitMutation.mutate(
      {
        ...request,
        skip_precommit_once: true,
      },
      {
        onSuccess: (result) => {
          if (result.success && result.hash) {
            setLastCommitHash(result.hash);
            setCommitMessage("");
            stageQueueAfterCommit(pendingCommitQueueSelectionId.current);
            pendingCommitQueueSelectionId.current = null;
            pendingPrecommitCommitRef.current = null;
            setPendingPrecommitCommit(null);
            if (selectedIsStaged) {
              setSelectedFile(undefined);
            }
          } else {
            const failedQueueTarget = pendingCommitQueueSelectionId.current;
            pendingCommitQueueSelectionId.current = null;
            if (failedQueueTarget) void restoreQueuedCommitAfterFailure(stageQueueRepo, failedQueueTarget).catch(error => notify({ tone: "error", title: "Could not restore queued commit state", message: error instanceof Error ? error.message : String(error) }));
            setCommitError(result.error || result.validationErrors?.join("; ") || "Commit failed");
          }
        },
        onError: (error) => {
          const queuedTarget = pendingCommitQueueSelectionId.current;
          const hadQueuedSelection = queuedTarget !== null;
          pendingCommitQueueSelectionId.current = null;
          // Preserve commit_pending on a lost response. The Git mutation may
          // have completed; the queue row exposes explicit reconciliation.
          setCommitError(hadQueuedSelection
            ? `Commit outcome is uncertain. Inspect repository history, then resolve the queued selection below. ${error.message}`
            : `Commit outcome is uncertain. Inspect repository history before retrying. ${error.message}`);
          if (hadQueuedSelection && request.intent_id) {
            void recoverCommittedQueueSelection(getCommitAttempt, request.intent_id, repoId ?? "", queuedTarget, (hash, target) => {
              setLastCommitHash(hash);
              setCommitMessage("");
              stageQueueAfterCommit(target);
            }, (attempt) => {
              const feedback = commitAttemptFeedback(attempt);
              if (feedback) setCommitError(feedback);
            });
          }
        },
      },
    );
  }, [commitMessage, commitMutation, markQueuedCommitPending, notify, pendingCommitQueueSelectionId, pendingPrecommitCommit, repoId, restoreQueuedCommitAfterFailure, selectedIsStaged, stageQueueAfterCommit, stageQueueRepo]);

  // This is the explicit one-time precommit override offered after a failed check.
  // It cancels any manual run before sending the operator's chosen override.
  const handleCommitAnyway = useCallback(() => {
    handleCommitSkipPrecommit();
  }, [handleCommitSkipPrecommit]);

  const handleDisablePrecommit = useCallback(() => {
    const config = precommitConfigQuery.data;
    if (!config) return;
    savePrecommitConfigMutation.mutate(
      { ...config, enabled: false },
      {
        onSuccess: () => {
          setPrecommitFailure(null);
        },
      },
    );
  }, [precommitConfigQuery.data, savePrecommitConfigMutation]);

  const dismissPrecommitFailure = useCallback(() => {
    setPrecommitFailure(null);
    pendingPrecommitCommitRef.current = null;
    setPendingPrecommitCommit(null);
  }, []);

  const precommitNoticeProps = useMemo(() => ({
    failedResult: precommitFailure,
    onDismissFailure: dismissPrecommitFailure,
    onCommitAnyway: handleCommitAnyway,
    onDisable: handleDisablePrecommit,
    isCommittingAnyway: commitMutation.isPending,
    isDisablingChecks: savePrecommitConfigMutation.isPending,
  }), [
    precommitFailure,
    dismissPrecommitFailure,
    handleCommitAnyway,
    handleDisablePrecommit,
    commitMutation.isPending,
    savePrecommitConfigMutation.isPending,
  ]);

  const [pushSafetyOpen, setPushSafetyOpen] = useState(false);
  const [pushSafetyFocus, setPushSafetyFocus] = useState<"staged" | "outgoing">("outgoing");
  // Reason-aware entry: the staged-file review links pass "staged"; the Push
  // button and outgoing-history links open on the default outgoing view. A DOM
  // event (when wired directly as a button handler) is not the string "staged".
  const handlePush = useCallback((focus?: unknown) => {
    setPushSafetyFocus(focus === "staged" ? "staged" : "outgoing");
    setPushSafetyOpen(true);
  }, []);
  const runPushAfterSafety = useCallback(() => {
    if (syncActivity) return;
    setSyncActivity({ kind: "push", phase: "preflight", startedAt: Date.now() });

    const localBranch = statusQuery.data?.branch.head;
    const describeTarget = (remote: string, branch: string) => {
      const targetRef = remote && branch ? `${remote}/${branch}` : pushTargetRef ?? "the remote";
      const sourceSuffix = localBranch && localBranch !== branch ? ` (from ${localBranch})` : "";
      return `${targetRef}${sourceSuffix}`;
    };

    const runPush = () => {
      setSyncActivity({ kind: "push", phase: "transfer", startedAt: Date.now() });
      pushMutation.mutate(
        {},
        {
          onSuccess: (result) => {
            const target = describeTarget(result.remote, result.branch);
            if (result.verification_error) {
              notifySync({
                tone: "warning",
                title: `Pushed to ${target}, but unverified`,
                message: result.verification_error,
                durationMs: STICKY
              });
              return;
            }
            if (result.up_to_date) {
              notifySync({
                tone: "info",
                title: `Already up to date with ${target}`,
                durationMs: TRANSIENT_MS
              });
              return;
            }
            if (result.pushed) {
              notifySync({
                tone: "success",
                title: `Pushed to ${target}`,
                durationMs: TRANSIENT_MS
              });
              return;
            }
            // Verified, yet neither pushed nor already up to date: say so plainly rather
            // than presenting an unexplained state as a completed push.
            notifySync({
              tone: "warning",
              title: `Push to ${target} did not confirm the remote ref moved`,
              durationMs: STICKY
            });
          },
          onError: (error) => {
            const target =
              error instanceof RemoteOperationError
                ? describeTarget(error.result.remote, error.result.branch)
                : pushTargetRef ?? "the remote";
            notifySync({
              tone: "error",
              title: `Push to ${target} failed`,
              message: error.message,
              durationMs: STICKY,
              action: { label: "Try again", onSelect: () => handlePushRef.current() }
            });
          },
          onSettled: () => setSyncActivity(null)
        }
      );
    };

    // The review and server-side push inspection already check the live
    // destination. A full fetch here adds a redundant network round trip;
    // the server still refuses unsafe history and Git enforces fast-forward.
    runPush();
  }, [notifySync, pushMutation, pushTargetRef, statusQuery.data?.branch.head, syncActivity]);

  const handlePull = useCallback(() => {
    if (syncActivity) return;
    setSyncActivity({ kind: "pull", phase: "transfer", startedAt: Date.now() });
    pullMutation.mutate(
      {},
      {
        onSuccess: (result) => {
          const target =
            result.remote && result.branch
              ? `${result.remote}/${result.branch}`
              : pushTargetRef ?? "the remote";
          notifySync({
            tone: "success",
            title: `Pulled from ${target}`,
            durationMs: TRANSIENT_MS
          });
        },
        onError: (error) => {
          const conflicted =
            error instanceof RemoteOperationError &&
            "has_conflicts" in error.result &&
            error.result.has_conflicts;
          notifySync({
            tone: "error",
            title: conflicted
              ? "Pull stopped on merge conflicts"
              : `Pull from ${pushTargetRef ?? "the remote"} failed`,
            message: error.message,
            durationMs: STICKY
          });
        },
        onSettled: () => setSyncActivity(null)
      }
    );
  }, [notifySync, pullMutation, pushTargetRef, syncActivity]);

  // The retry actions on a failed sync toast outlive the handler that created them, so
  // they go through a ref rather than capturing a stale closure.
  const handlePushRef = useRef(handlePush);
  const handlePullRef = useRef(handlePull);
  handlePushRef.current = handlePush;
  handlePullRef.current = handlePull;

  const handleSaveFileContent = useCallback(
    async (path: string, content: string, expectedHash?: string) => {
      return saveFileContentMutation.mutateAsync({
        path,
        content,
        expected_hash: expectedHash
      });
    },
    [saveFileContentMutation]
  );

  const handleLoadMoreHistory = useCallback(() => {
    setHistoryLimit((prev) => Math.min(historyMaxLimit, prev + 50));
  }, []);

  // Handle clicking a commit in the history panel to enter history mode
  const handleSelectCommit = useCallback(
    (entry: RepoHistoryEntry | null) => {
      if (!entry) {
        // Exit history mode
        setViewingCommit(null);
        setSelectedFile(undefined);
        setSelectedFiles([]);
        return;
      }

      // Enter history mode
      setViewingCommit({
        hash: entry.hash,
        subject: entry.subject,
        files: entry.files,
        author: entry.author,
        date: entry.date,
        checks: entry.checks
      });

      // Clear current file selection - user will select from commit files
      setSelectedFile(undefined);
      setSelectedFiles([]);
      setSelectedIsStaged(false);
      setSelectedIsUntracked(false);
    },
    []
  );

  // Add history references while preserving a message already being composed.
  const handleContinueCommit = useCallback((message: string) => {
    setCommitMessage(current => mergeContinuationMessage(current, message));
    setViewingCommit(null);
    setSelectedFile(undefined);
    setSelectedFiles([]);
    if (isMobile) setMobileActivePanel("commit");
  }, [isMobile]);

  // Computed group filter info for the active grep prefix
  const activeGroupFilter = useMemo(() => {
    if (!historyGrepPrefix) return null;
    const count = historyQuery.data?.entries?.length ?? historyQuery.data?.lines?.length ?? 0;
    return { prefix: historyGrepPrefix, count };
  }, [historyGrepPrefix, historyQuery.data]);

  // Handle selecting a file when in history mode
  const handleSelectHistoryFile = useCallback(
    (path: string) => {
      setSelectedFile(path);
      setSelectedIsStaged(false);
      setSelectedIsUntracked(false);
      setShowRelatedFiles(false);
      setRelatedFilesForPath(undefined);
    },
    []
  );

  // Exit history mode and return to working directory
  const handleExitHistoryMode = useCallback(() => {
    setViewingCommit(null);
    setSelectedFile(undefined);
    setSelectedFiles([]);
    setSelectedIsStaged(false);
    setSelectedIsUntracked(false);
    setIsViewingAnyFile(false);
    setShowRelatedFiles(false);
    setRelatedFilesForPath(undefined);
  }, []);

  // Handle selecting a file from file search (view any file in source mode)
  // Optional lineNumber for content search results - can be used to scroll to that line
  const handleSelectAnyFile = useCallback((path: string, _lineNumber?: number) => {
    setSelectedFile(path);
    setSelectedIsStaged(false);
    setSelectedIsUntracked(false);
    setSelectedFiles([]);
    setIsViewingAnyFile(true);
    setViewingCommit(null);
    setViewMode("source"); // Force source mode for any file
    // If related files panel is open, update it to show relations for the new file
    if (showRelatedFiles) {
      setRelatedFilesForPath(path);
    } else {
      setRelatedFilesForPath(undefined);
    }
    if (isMobile) {
      setMobileActivePanel("diff");
    } else {
      setPrimaryPanel("diff");
    }
    // Scrolling to a specific lineNumber would require adding state and passing it to DiffViewer
  }, [isMobile, showRelatedFiles]);

  // Handle showing related files panel
  const handleShowRelatedFiles = useCallback((path: string) => {
    setRelatedFilesForPath(path);
    setShowRelatedFiles(true);
  }, []);

  // Handle back from related files panel
  const handleBackFromRelatedFiles = useCallback(() => {
    // Set scrollToFile before hiding related files so we scroll to the current selection
    if (selectedFile) {
      setScrollToFile(selectedFile);
    }
    setShowRelatedFiles(false);
    setRelatedFilesForPath(undefined);
  }, [selectedFile]);

  // Clear scrollToFile after scroll completes
  const handleScrollComplete = useCallback(() => {
    setScrollToFile(undefined);
  }, []);

  // Handle selecting a file from the related files panel
  const handleSelectRelatedFile = useCallback((path: string) => {
    setSelectedFile(path);
    setSelectedIsStaged(false);
    setSelectedIsUntracked(false);
    setSelectedFiles([]);
    setIsViewingAnyFile(true);
    setViewingCommit(null);
    setViewMode("source");
    // Keep related files panel open so user can explore related files of the new selection
    setRelatedFilesForPath(path);
    if (isMobile) {
      setMobileActivePanel("diff");
    }
  }, [isMobile]);

  // Handle request to delete file/folder (shows confirmation modal)
  const handleRequestDeletePath = useCallback((path: string, isDir: boolean) => {
    setPendingDeletePath({ path, isDir });
  }, []);

  // Handle confirmed delete
  const handleConfirmDelete = useCallback(() => {
    if (!pendingDeletePath) return;
    deletePathMutation.mutate(
      { path: pendingDeletePath.path },
      {
        onSuccess: () => {
          setPendingDeletePath(null);
          // Clear selection if we deleted the selected file
          if (selectedFile === pendingDeletePath.path) {
            setSelectedFile(undefined);
          }
        }
      }
    );
  }, [pendingDeletePath, deletePathMutation, selectedFile]);

  // Handle cancel delete
  const handleCancelDelete = useCallback(() => {
    setPendingDeletePath(null);
  }, []);

  // Handle blame file (view file history)
  const handleBlameFile = useCallback((path: string) => {
    const filename = path.split("/").pop() || path;
    setViewingFileBlame({ path, filename });
    if (isMobile) {
      setMobileActivePanel("history");
    }
  }, [isMobile]);

  // Handle exit blame mode
  const handleExitBlameMode = useCallback(() => {
    setViewingFileBlame(null);
  }, []);

  // Keyboard shortcut for file search (Cmd+K / Ctrl+K)
  useGlobalKeydown((event) => {
    if ((event.metaKey || event.ctrlKey) && event.key === "k") {
      event.preventDefault();
      if (isFileSearchOpen) {
        emitShortcutIntent({
          action: HOST_SHORTCUT_ACTION_OPEN_GLOBAL_SWITCHER,
          outcome: "noop",
          chord: "mod+k",
          source: "keyboard",
        });
        return;
      }
        openFileSearch();
      }
  });

  // View mode fallback: when selectedFile changes, ensure viewMode is valid for the new file
  useEffect(() => {
    if (!selectedFile) return;

    const fileType = getFileTypeInfo(selectedFile);
    const availableModes: ViewMode[] = ["diff", "full_diff", "source"];
    if (fileType.canPreview) {
      availableModes.push("preview");
    }

    // Check if this file has any git changes
    const hasGitChanges = orderedFiles.some((entry) => entry.path === selectedFile);

    // If current mode is not available for this file, fallback
    if (!availableModes.includes(viewMode)) {
      // For files from search (isViewingAnyFile) or without changes, prefer "source"
      // For git changes, prefer "diff"
      const fallbackMode = isViewingAnyFile || !hasGitChanges ? "source" : "diff";
      setViewMode(fallbackMode);
    }
    // If viewing a file without changes in diff mode, switch to source
    else if (!hasGitChanges && (viewMode === "diff" || viewMode === "full_diff")) {
      setViewMode("source");
    }
  }, [selectedFile, viewMode, isViewingAnyFile, orderedFiles]);

  useEffect(() => {
    if (typeof window === "undefined") return;
    localStorage.setItem("gct.mobileActivePanel", mobileActivePanel);
  }, [mobileActivePanel]);

  useEffect(() => {
    if (commitMessage) {
      localStorage.setItem("gct.commitMessage", commitMessage);
    } else {
      localStorage.removeItem("gct.commitMessage");
    }
  }, [commitMessage]);

  useEffect(() => {
    if (!repoDir) return;
    if (groupingLoadedKey === repoKey) return;

    // View mode still from localStorage (it's a UI-only preference)
    const viewModeKey = `gct.viewMode.${repoKey}`;
    const storedViewMode = localStorage.getItem(viewModeKey);
    const legacyEnabledKey = `gct.grouping.${repoKey}.enabled`;
    const legacyEnabled = localStorage.getItem(legacyEnabledKey);
    if (!viewModeTouchedRef.current) {
      if (storedViewMode === "flat" || storedViewMode === "grouped" || storedViewMode === "tree") {
        setFileViewMode(storedViewMode);
      } else if (legacyEnabled === "true") {
        setFileViewMode("grouped");
      } else {
        setFileViewMode("flat");
      }
    }

    // Load grouping rules from API
    if (groupingRulesQuery.data) {
      const apiRules = groupingRulesQuery.data.rules ?? [];
      // Convert API format to UI format
      const uiRules: GroupingRule[] = apiRules.map(r => ({
        id: r.id,
        label: r.label,
        prefixes: r.prefixes,
        mode: r.mode as "prefix" | "segment",
      }));
      setGroupingRules(normalizeGroupingRules(uiRules));
      setGroupingRulesDirty(false);
      setGroupingLoadedKey(repoKey);
    } else if (!groupingRulesQuery.isLoading) {
      // API returned no data and isn't loading - check localStorage for migration
      const rulesKey = `gct.grouping.${repoKey}.rules`;
      const storedRules = localStorage.getItem(rulesKey);
      if (storedRules) {
        try {
          const parsed: unknown = JSON.parse(storedRules);
          const normalized = Array.isArray(parsed)
            ? normalizeGroupingRules(parsed.filter(isGroupingRuleLike))
            : [];
          setGroupingRules(normalized);
          setGroupingRulesDirty(false);
          // Migrate to API
          if (normalized.length > 0) {
            const apiConfig: GroupingRulesConfig = {
              enabled: true,
              rules: normalized.map(r => ({
                id: r.id,
                label: r.label,
                prefixes: r.prefixes ?? (r.prefix ? [r.prefix] : []),
                mode: r.mode ?? "prefix",
              })),
            };
            saveGroupingRulesMutation.mutate(apiConfig, {
              onSuccess: () => {
                // Clear localStorage after successful migration
                localStorage.removeItem(rulesKey);
              },
            });
          }
        } catch {
          setGroupingRules([]);
          setGroupingRulesDirty(false);
        }
      } else {
        setGroupingRules([]);
        setGroupingRulesDirty(false);
      }
      setGroupingLoadedKey(repoKey);
    }
    // When groupingRulesQuery is still loading (data=undefined, isLoading=true),
    // we intentionally do NOT set groupingLoadedKey. This allows the effect to
    // re-run when the data arrives, preventing a race condition where slow API
    // responses (e.g. cold proxy cache) would cause grouping rules to be missed.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [repoDir, repoKey, groupingLoadedKey, normalizeGroupingRules, groupingRulesQuery.data, groupingRulesQuery.isLoading]);

  useLayoutEffect(() => {
    if (!repoDir) return;
    if (layoutLoadedKey === repoKey) return;
    const presetKey = `gct.layout.${repoKey}.preset`;
    const primaryKey = `gct.layout.${repoKey}.primary`;
    const stackKey = `gct.layout.${repoKey}.stackHeight`;
    let storedPreset: string | null = null;
    let storedPrimary: string | null = null;
    let storedStackHeight = 0;
    let storedGeometry: Partial<{ sidebarWidth: number; stackHeight: number; changesHeight: number; historyHeight: number; order: unknown; collapsed: unknown; preset: unknown; primary: unknown }> = {};
    let legacySizes = { sidebarWidth: initialSidebarWidth, changesHeight: 420, historyHeight: 200 };
    try {
      storedPreset = localStorage.getItem(presetKey);
      storedPrimary = localStorage.getItem(primaryKey);
      storedStackHeight = Number(localStorage.getItem(stackKey));
      legacySizes = {
        sidebarWidth: Number(localStorage.getItem("gct.sidebarWidth")) || initialSidebarWidth,
        changesHeight: Number(localStorage.getItem("gct.changesHeight")) || 420,
        historyHeight: Number(localStorage.getItem("gct.historyHeight")) || 200,
      };
      const rawGeometry = localStorage.getItem(`gct.layout.${repoKey}.workspace`);
      if (rawGeometry) storedGeometry = JSON.parse(rawGeometry) as typeof storedGeometry;
      if (typeof storedGeometry.preset === "string") storedPreset = storedGeometry.preset;
      if (typeof storedGeometry.primary === "string") storedPrimary = storedGeometry.primary;
    } catch {
      // Layout preferences are optional; malformed or blocked storage uses safe defaults.
    }
    const width = Math.max(1, mainRef.current?.clientWidth || window.innerWidth);
    const height = Math.max(1, mainRef.current?.clientHeight || window.innerHeight);
    const validRatio = (value: unknown, fallback: number) => typeof value === "number" && Number.isFinite(value) && value > 0 && value <= 1 ? value : fallback;
    const ratios = {
      sidebarWidth: validRatio(storedGeometry.sidebarWidth, legacySizes.sidebarWidth / width),
      stackHeight: validRatio(storedGeometry.stackHeight, Number.isFinite(storedStackHeight) && storedStackHeight > 0 ? storedStackHeight / height : 320 / height),
      changesHeight: validRatio(storedGeometry.changesHeight, legacySizes.changesHeight / height),
      historyHeight: validRatio(storedGeometry.historyHeight, legacySizes.historyHeight / height),
    };
    layoutRatiosRef.current = ratios;
    lastLayoutViewportRef.current = { width, height };
    setSidebarWidth(Math.max(sidebarMinWidth, Math.min(width - diffMinWidth, ratios.sidebarWidth * width)));
    setStackHeight(Math.max(220, Math.min(height - 240, ratios.stackHeight * height)));
    setChangesHeight(Math.max(200, Math.min(height - 180, ratios.changesHeight * height)));
    setHistoryHeight(Math.max(140, Math.min(height - 200, ratios.historyHeight * height)));
    if (typeof storedGeometry.collapsed === "object" && storedGeometry.collapsed !== null) {
      const collapsed = storedGeometry.collapsed as { changes?: unknown; history?: unknown; commit?: unknown };
      setChangesCollapsed(collapsed.changes === true);
      setHistoryCollapsed(collapsed.history === true);
      setCommitCollapsed(collapsed.commit === true);
    } else {
      setChangesCollapsed(false);
      setHistoryCollapsed(true);
      setCommitCollapsed(true);
    }
    setLayoutPreset(
      storedPreset && isLayoutPreset(storedPreset)
        ? storedPreset
        : "classic"
    );
    const primary = storedPrimary === "changes" || storedPrimary === "history" || storedPrimary === "commit" || storedPrimary === "diff" || storedPrimary === "review" ? storedPrimary : "diff";
    setDesktopPaneOrder(normalizeDesktopPaneOrder(storedGeometry.order, primary === "review" ? ["diff", "changes", "history", "commit"] : [primary, ...(["changes", "history", "diff", "commit"] as DesktopPane[]).filter((pane) => pane !== primary)] as DesktopPaneOrder));
    if (!urlSetPrimaryRef.current) {
      setPrimaryPanel(primary);
    }
    // Clear the URL override flag — localStorage can take over for future repo switches
    urlSetPrimaryRef.current = false;
    if (!(typeof storedGeometry.stackHeight === "number" && Number.isFinite(storedGeometry.stackHeight) && storedGeometry.stackHeight > 0 && storedGeometry.stackHeight <= 1) && Number.isFinite(storedStackHeight) && storedStackHeight > 0) {
      setStackHeight(storedStackHeight);
    }
    setLayoutLoadedKey(repoKey);
  }, [repoDir, repoKey, layoutLoadedKey]);

  useEffect(() => {
    if (!repoDir || groupingLoadedKey !== repoKey) return;
    const viewModeKey = `gct.viewMode.${repoKey}`;
    localStorage.setItem(viewModeKey, fileViewMode);
  }, [repoDir, repoKey, groupingLoadedKey, fileViewMode]);

  // Report the settled mode after the stored value has been applied. A zero
  // delay lets the load effect's state update commit first, so a reload of a
  // saved "grouped" choice does not emit a transient "flat" signal.
  useEffect(() => {
    if (!repoDir || groupingLoadedKey !== repoKey) return;
    const timer = window.setTimeout(() => {
      experienceSignal("changes.view_mode", {
        mode: fileViewModeRef.current,
        initial: !viewModeReportedRef.current,
      });
      viewModeReportedRef.current = true;
    }, 0);
    return () => window.clearTimeout(timer);
  }, [repoDir, repoKey, groupingLoadedKey, fileViewMode]);

  useEffect(() => {
    if (!repoDir || groupingLoadedKey !== repoKey || !groupingRulesDirty) return;
    // Save grouping rules to API (instead of localStorage)
    saveGroupingRulesMutation.mutate({
      enabled: groupingRules.length > 0,
      rules: groupingRules.map(r => ({
        id: r.id,
        label: r.label,
        prefixes: r.prefixes ?? (r.prefix ? [r.prefix] : []),
        mode: r.mode ?? "prefix",
      })),
    });
    setGroupingRulesDirty(false);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [repoDir, repoKey, groupingLoadedKey, groupingRulesDirty, groupingRules]);

  useEffect(() => {
    if (!repoDir || layoutLoadedKey !== repoKey) return;
    const workspace = {
      version: 1,
      order: desktopPaneOrder,
      collapsed: { changes: changesCollapsed, history: historyCollapsed, commit: commitCollapsed },
      sidebarWidth: mainRef.current ? sidebarWidth / Math.max(1, mainRef.current.clientWidth) : layoutRatiosRef.current.sidebarWidth,
      stackHeight: mainRef.current ? stackHeight / Math.max(1, mainRef.current.clientHeight) : layoutRatiosRef.current.stackHeight,
      changesHeight: mainRef.current ? changesHeight / Math.max(1, mainRef.current.clientHeight) : layoutRatiosRef.current.changesHeight,
      historyHeight: mainRef.current ? historyHeight / Math.max(1, mainRef.current.clientHeight) : layoutRatiosRef.current.historyHeight,
      preset: layoutPreset,
      primary: primaryPanel,
    };
    layoutRatiosRef.current = workspace;
    try {
      localStorage.setItem(`gct.layout.${repoKey}.workspace`, JSON.stringify(workspace));
    } catch {
      // Keep the workspace usable when browser storage is unavailable or full.
    }
  }, [repoDir, repoKey, layoutLoadedKey, layoutPreset, primaryPanel, stackHeight, sidebarWidth, changesHeight, historyHeight, desktopPaneOrder, changesCollapsed, historyCollapsed, commitCollapsed]);

  useEffect(() => {
    if (isMobile || !repoDir || layoutLoadedKey !== repoKey || !mainRef.current || typeof ResizeObserver === "undefined") return;
    const applyViewport = () => {
      const host = mainRef.current;
      if (!host || isResizingStack || isResizingSplit || isResizingHistory) return;
      const width = host.clientWidth;
      const height = host.clientHeight;
      if (width < 1 || height < 1) return;
      const previous = lastLayoutViewportRef.current;
      if (previous && previous.width === width && previous.height === height) return;
      lastLayoutViewportRef.current = { width, height };
      const ratios = layoutRatiosRef.current;
      setSidebarWidth(Math.max(sidebarMinWidth, Math.min(width - diffMinWidth, ratios.sidebarWidth * width)));
      setStackHeight(Math.max(220, Math.min(height - 240, ratios.stackHeight * height)));
      setChangesHeight(Math.max(200, Math.min(height - 180, ratios.changesHeight * height)));
      setHistoryHeight(Math.max(140, Math.min(height - 200, ratios.historyHeight * height)));
    };
    applyViewport();
    const observer = new ResizeObserver(applyViewport);
    observer.observe(mainRef.current);
    return () => observer.disconnect();
  }, [isMobile, repoDir, repoKey, layoutLoadedKey, isResizingStack, isResizingSplit, isResizingHistory]);

  useEffect(() => {
    if (!repoDir || layoutLoadedKey !== repoKey || primaryPanel === "review" || desktopPaneOrder[0] === primaryPanel) return;
    setDesktopPaneOrder((current) => [primaryPanel, ...current.filter((pane) => pane !== primaryPanel)] as DesktopPaneOrder);
  }, [repoDir, repoKey, layoutLoadedKey, primaryPanel, desktopPaneOrder]);

  useEffect(() => {
    // If grouped mode was persisted but no manual or server-derived groups are
    // available, fall back to flat. Wait for both grouping sources to settle:
    // resetting while they are still loading discards the persisted mode and
    // then writes "flat" back, which is why the choice did not survive reload.
    if (
      !groupingAvailable
      && fileViewMode === "grouped"
      && groupingLoadedKey === repoKey
      && !groupingRulesQuery.isLoading
      && !repoGroupsQuery.isLoading
    ) {
      setFileViewMode("flat");
    }
  }, [fileViewMode, groupingAvailable, groupingLoadedKey, repoKey, groupingRulesQuery.isLoading, repoGroupsQuery.isLoading]);

  // Follow the open diff through optimistic stage, unstage and rollback.
  // Reconcile against current status so a late response cannot move a new selection.
  useEffect(() => {
    if (!urlInitComplete || !statusQuery.data || viewingCommit || isViewingAnyFile) return;
    const retained = selectedFiles.filter(entry => orderedKeyToEntry.has(selectionKey(entry)));
    if (selectedFile && !orderedKeyToEntry.has(selectionKey({ path: selectedFile, staged: selectedIsStaged }))) {
      const oppositeKey = selectionKey({ path: selectedFile, staged: !selectedIsStaged });
      const moved = orderedKeyToEntry.get(oppositeKey);
      if (moved && !retained.some(entry => selectionKey(entry) === oppositeKey)) retained.push(moved);
      const primary = moved ?? retained.at(-1);
      applySelection(retained, primary ? selectionKey(primary) : "");
    } else if (retained.length !== selectedFiles.length) {
      setSelectedFiles(retained);
    }
  }, [urlInitComplete, statusQuery.data, viewingCommit, isViewingAnyFile, selectedFiles,
    selectedFile, selectedIsStaged, orderedKeyToEntry, selectionKey, applySelection]);

  useEffect(() => {
    if (!stackRef.current || typeof ResizeObserver === "undefined") return;

    const minChanges = 200;
    const minHistory = 140;
    const dividerHeight = 6;
    const minBottom = 180;
    const clamp = () => {
      if (!stackRef.current || bottomCollapsed) return;
      const height = stackRef.current.clientHeight;
      const minTop =
        topCollapsed && middleCollapsed
          ? minChanges
          : topCollapsed
            ? minHistory
            : middleCollapsed
              ? minChanges
              : minChanges + minHistory + dividerHeight;
      const maxHeight = Math.max(minTop, height - minBottom);
      if (changesHeight > maxHeight) {
        setChangesHeight(maxHeight);
      } else if (changesHeight < minTop) {
        setChangesHeight(Math.min(minTop, maxHeight));
      }
    };

    clamp();
    const observer = new ResizeObserver(clamp);
    observer.observe(stackRef.current);
    return () => observer.disconnect();
  }, [changesHeight, topCollapsed, middleCollapsed, bottomCollapsed]);

  useEffect(() => {
    if (topCollapsed || middleCollapsed) return;
    const minChanges = 200;
    const minHistory = 140;
    const maxHistory = Math.max(minHistory, changesHeight - minChanges);
    if (historyHeight > maxHistory) {
      setHistoryHeight(maxHistory);
    } else if (historyHeight < minHistory) {
      setHistoryHeight(Math.min(minHistory, maxHistory));
    }
  }, [changesHeight, historyHeight, topCollapsed, middleCollapsed]);

  useEffect(() => {
    if (stackPosition !== "bottom" || !mainRef.current || typeof ResizeObserver === "undefined") {
      return;
    }
    const minStack = 220;
    const minMain = 240;
    const clamp = () => {
      if (!mainRef.current) return;
      const height = mainRef.current.clientHeight;
      const maxStack = height - minMain;
      if (stackHeight > maxStack) {
        setStackHeight(Math.max(minStack, maxStack));
      }
    };
    clamp();
    const observer = new ResizeObserver(clamp);
    observer.observe(mainRef.current);
    return () => observer.disconnect();
  }, [stackHeight, stackPosition]);

  useEffect(() => {
    if (!isResizingStack) return;

    // Track the latest clamped value during drag so handleUp can commit it
    // to React state once. handleMove writes to the DOM imperatively to
    // avoid one App re-render per mouse event.
    let latestHeight: number | null = null;
    let latestWidth: number | null = null;

    const handleMove = (event: MouseEvent) => {
      if (!stackResize.current) return;
      if (stackResize.current.mode === "bottom") {
        const minStack = 220;
        const minMain = 240;
        const nextHeight =
          stackResize.current.height - (event.clientY - stackResize.current.top);
        const maxHeight = stackResize.current.height - minMain;
        const clampedHeight = Math.max(minStack, Math.min(maxHeight, nextHeight));
        latestHeight = clampedHeight;
        if (stackRef.current) stackRef.current.style.height = `${clampedHeight}px`;
        return;
      }

      const minWidth = sidebarMinWidth;
      const nextWidth =
        stackResize.current.mode === "left"
          ? event.clientX - stackResize.current.start
          : stackResize.current.start - event.clientX;
      const clampedWidth = Math.max(minWidth, Math.min(stackResize.current.max, nextWidth));
      latestWidth = clampedWidth;
      if (stackRef.current) stackRef.current.style.width = `${clampedWidth}px`;
    };

    const handleUp = () => {
      const host = mainRef.current;
      if (host) {
        const ratios = layoutRatiosRef.current;
        if (latestHeight !== null) ratios.stackHeight = latestHeight / Math.max(1, host.clientHeight);
        if (latestWidth !== null) ratios.sidebarWidth = latestWidth / Math.max(1, host.clientWidth);
      }
      if (latestHeight !== null) setStackHeight(latestHeight);
      if (latestWidth !== null) setSidebarWidth(latestWidth);
      setIsResizingStack(false);
      stackResize.current = null;
      document.body.style.cursor = "";
      document.body.style.userSelect = "";
    };

    document.body.style.cursor = stackPosition === "bottom" ? "row-resize" : "col-resize";
    document.body.style.userSelect = "none";
    window.addEventListener("mousemove", handleMove);
    window.addEventListener("mouseup", handleUp);

    return () => {
      window.removeEventListener("mousemove", handleMove);
      window.removeEventListener("mouseup", handleUp);
      document.body.style.cursor = "";
      document.body.style.userSelect = "";
    };
  }, [isResizingStack, stackPosition]);

  useEffect(() => {
    if (!isResizingSplit) return;

    let latestHeight: number | null = null;

    const handleMove = (event: MouseEvent) => {
      if (!splitResize.current) return;
      const minTop = 200;
      const minBottom = 180;
      const nextHeight = event.clientY - splitResize.current.top;
      const maxHeight = splitResize.current.height - minBottom;
      const clampedHeight = Math.max(minTop, Math.min(maxHeight, nextHeight));
      latestHeight = clampedHeight;
      // Imperatively rewrite the inner grid's row template; the React render
      // path computes the same string from sidebarRows on commit (handleUp).
      if (sidebarGridRef.current) {
        sidebarGridRef.current.style.gridTemplateRows = `minmax(0, ${clampedHeight}px) 6px minmax(0, 1fr)`;
      }
    };

    const handleUp = () => {
      if (latestHeight !== null && mainRef.current) {
        layoutRatiosRef.current.changesHeight = latestHeight / Math.max(1, mainRef.current.clientHeight);
      }
      if (latestHeight !== null) setChangesHeight(latestHeight);
      setIsResizingSplit(false);
      splitResize.current = null;
      document.body.style.cursor = "";
      document.body.style.userSelect = "";
    };

    document.body.style.cursor = "row-resize";
    document.body.style.userSelect = "none";
    window.addEventListener("mousemove", handleMove);
    window.addEventListener("mouseup", handleUp);

    return () => {
      window.removeEventListener("mousemove", handleMove);
      window.removeEventListener("mouseup", handleUp);
      document.body.style.cursor = "";
      document.body.style.userSelect = "";
    };
  }, [isResizingSplit]);

  useEffect(() => {
    if (!isResizingHistory) return;

    let latestHeight: number | null = null;

    const handleMove = (event: MouseEvent) => {
      if (!historyResize.current) return;
      const minHistory = 140;
      const minChanges = 200;
      const nextHeight = historyResize.current.bottom - event.clientY;
      const maxHeight = Math.max(minHistory, changesHeight - minChanges);
      const clampedHeight = Math.max(minHistory, Math.min(maxHeight, nextHeight));
      latestHeight = clampedHeight;
      if (topStackGridRef.current) {
        topStackGridRef.current.style.gridTemplateRows = `minmax(0, 1fr) 6px minmax(0, ${clampedHeight}px)`;
      }
    };

    const handleUp = () => {
      if (latestHeight !== null && mainRef.current) {
        layoutRatiosRef.current.historyHeight = latestHeight / Math.max(1, mainRef.current.clientHeight);
      }
      if (latestHeight !== null) setHistoryHeight(latestHeight);
      setIsResizingHistory(false);
      historyResize.current = null;
      document.body.style.cursor = "";
      document.body.style.userSelect = "";
    };

    document.body.style.cursor = "row-resize";
    document.body.style.userSelect = "none";
    window.addEventListener("mousemove", handleMove);
    window.addEventListener("mouseup", handleUp);

    return () => {
      window.removeEventListener("mousemove", handleMove);
      window.removeEventListener("mouseup", handleUp);
      document.body.style.cursor = "";
      document.body.style.userSelect = "";
    };
  }, [isResizingHistory, changesHeight]);

  const handleStackResizeStart = (event: React.MouseEvent<HTMLDivElement>) => {
    event.preventDefault();
    if (!mainRef.current) return;
    const rect = mainRef.current.getBoundingClientRect();
    if (stackPosition === "bottom") {
      stackResize.current = { mode: "bottom", top: rect.top, height: rect.height };
    } else {
      const minWidth = sidebarMinWidth;
      stackResize.current = {
        mode: stackPosition,
        start: stackPosition === "left" ? rect.left : rect.right,
        max: Math.max(minWidth, rect.width - diffMinWidth)
      };
    }
    setIsResizingStack(true);
  };

  const handleSplitResizeStart = (event: React.MouseEvent<HTMLDivElement>) => {
    event.preventDefault();
    if (!stackRef.current || bottomCollapsed || topStackCollapsed) return;
    const rect = stackRef.current.getBoundingClientRect();
    splitResize.current = { top: rect.top, height: rect.height };
    setIsResizingSplit(true);
  };

  const handleHistoryResizeStart = (event: React.MouseEvent<HTMLDivElement>) => {
    event.preventDefault();
    if (!stackRef.current || topCollapsed || middleCollapsed) return;
    const rect = stackRef.current.getBoundingClientRect();
    historyResize.current = { bottom: rect.top + changesHeight };
    setIsResizingHistory(true);
  };

  const handleDesktopPaneDrop = (from: DesktopPane, to: DesktopPane) => {
    if (from === to) return;
    setDesktopPaneOrder((current) => {
      const next = moveDesktopPane(current, from, to);
      if (primaryPanel !== "review") setPrimaryPanel(next[0]);
      return next;
    });
  };

  const handlePrimaryPanelChange = (panel: LayoutSection) => {
    setPrimaryPanel(panel);
    if (panel !== "review") {
      setDesktopPaneOrder((current) => [panel, ...current.filter((pane) => pane !== panel)] as DesktopPaneOrder);
    }
  };

  const statsOverlay = statsOpen && repoId && (
    <Suspense fallback={panelLoading}>
      <RepositoryStats
        key={repoId}
        repoId={repoId}
        name={reposQuery.data?.repos.find(repo => String(repo.id) === repoId)?.name || "Repository"}
        revision={statusQuery.data?.branch.oid}
        onClose={() => setStatsOpen(false)}
      />
    </Suspense>
  );
  const sourceDistributionOverlay = isSourceDistributionOpen ? (
    <Suspense fallback={sourceDistributionLoading}>
      <SourceDistributionPanel
        repoId={repoId}
        initialDistributionId={sourceDistributionId}
        onSelectDistribution={setSourceDistributionId}
        onClose={() => {
          setSourceDistributionId(null);
          setIsSourceDistributionOpen(false);
        }}
      />
    </Suspense>
  ) : null;

  const handleResetLayout = () => {
    const width = Math.max(1, mainRef.current?.clientWidth || window.innerWidth);
    const height = Math.max(1, mainRef.current?.clientHeight || window.innerHeight);
    layoutRatiosRef.current = { sidebarWidth: initialSidebarWidth / width, stackHeight: 320 / height, changesHeight: 420 / height, historyHeight: 200 / height };
    setLayoutPreset("classic");
    setPrimaryPanel("diff");
    setDesktopPaneOrder(["diff", "changes", "history", "commit"]);
    setChangesCollapsed(false);
    setHistoryCollapsed(true);
    setCommitCollapsed(true);
    setSidebarWidth(Math.min(initialSidebarWidth, Math.max(sidebarMinWidth, width - diffMinWidth)));
    setChangesHeight(420);
    setHistoryHeight(200);
    setStackHeight(320);
  };

  const handleRevealChangeInTree = useCallback((path: string) => {
    setFileViewMode("tree");
    setScrollToFile(path);
  }, []);
  const handleSelectChangeFile = useCallback((path: string, staged: boolean, event: React.MouseEvent<HTMLLIElement>) => {
    handleSelectFile(path, staged, event);
    if (isMobile) setMobileActivePanel("diff");
    else if (primaryPanel === "review") setPrimaryPanel("diff");
  }, [handleSelectFile, isMobile, primaryPanel]);
  const toggleChangesCollapsed = useCallback(() => setChangesCollapsed(prev => !prev), []);
  const switchReviewScenario = scenarioReview.switchScenario;
  const handleOpenChangesReview = useCallback((slug: string) => {
    if (isMobile) {
      setReviewScenarioSlug(slug);
      setMobileActivePanel("review");
    } else {
      if (reviewScenarioSlug && slug !== reviewScenarioSlug) switchReviewScenario(reviewScenarioSlug, slug);
      setReviewScenarioSlug(slug);
      setPrimaryPanel("review");
    }
  }, [isMobile, reviewScenarioSlug, switchReviewScenario]);

  // A compact desktop rail and any other active pane keep the dialog fallback.
  const inlineCommitReview = !isWorkspaceLayoutRestoring && !viewingCommit &&
    (isMobile ? mobileActivePanel === "commit" : primaryPanel === "commit" && !commitCollapsed);
  const renderCommitAuthorization = (inline: boolean) => {
    if (!pendingCommitAuthorization) return null;
    const Review = inline ? InlineCommitReview : CommitAuthorizationDialog;
    return (
      <Suspense fallback={inline ? panelLoading : commitAuthorizationLoading}>
        <Review
          pending={pendingCommitAuthorization}
          activeRepositoryId={repoId ?? ""}
          isAuthorizing={isAuthorizingCommit}
          error={inline ? commitError : undefined}
          skipPrecommit={skipPrecommitInDialog}
          dontAskAgain={dontAskAgain}
          showPrecommitOption={Boolean(precommitConfigQuery.data?.enabled && precommitConfigQuery.data.run_before_commit)}
          onSkipPrecommitChange={setSkipPrecommitInDialog}
          onDontAskAgainChange={setDontAskAgain}
          onConfirm={() => void handleConfirmCommit()}
          onClose={() => {
            if (commitPreviewPending.current) return;
            setPendingCommitAuthorization(null);
            if (inline) requestAnimationFrame(() => document.querySelector<HTMLButtonElement>('[data-testid="commit-button"]')?.focus());
          }}
        />
      </Suspense>
    );
  };
  const renderPanel = (panel: LayoutSection, slot: "top" | "middle" | "bottom" | "main") => {
    const isMain = slot === "main";
    const isHistoryMode = Boolean(viewingCommit);

    switch (panel) {
      case "changes":
        // Show related files panel when active
        if (showRelatedFiles && relatedFilesForPath) {
          return (
            <RelatedFilesPanel
              forPath={relatedFilesForPath}
              onBack={handleBackFromRelatedFiles}
              onSelectFile={handleSelectRelatedFile}
              repoId={repoId}
            />
          );
        }
        // In history mode, show HistoryFileList instead of FileList
        if (isHistoryMode && viewingCommit) {
          return (
            <HistoryFileList
              viewingCommit={viewingCommit}
              selectedFile={selectedFile}
              onSelectFile={handleSelectHistoryFile}
              collapsed={!isMain && changesCollapsed}
              onToggleCollapse={isMain ? undefined : toggleChangesCollapsed}
              fillHeight={isMain || !changesCollapsed}
              onDeletePath={handleRequestDeletePath}
            />
          );
        }
        return (
          <FileList
            files={statusQuery.data?.files}
            loading={statusQuery.isLoading && !statusQuery.data}
            loadError={statusQuery.error?.message ?? null}
            onRetryLoad={() => { void statusQuery.refetch(); }}
            onRevealInTree={handleRevealChangeInTree}
            fileStats={statusQuery.data?.file_stats}
            previewFileStats={statusQuery.data?.file_stats_preview}
            fileStatsState={statusQuery.data?.file_stats_state}
            onRetryFileStats={() => { void statusQuery.retryFileStats(); }}
            selectedFiles={selectedFiles}
            selectedKeySet={selectedKeySet}
            selectionKey={selectionKey}
            onSelectFile={handleSelectChangeFile}
            onStageFile={handleStageFile}
            onUnstageFile={handleUnstageFile}
            onDiscardFile={handleDiscardFile}
            onIgnoreFile={handleIgnoreFile}
            onStageAll={handleStageAll}
            onUnstageAll={handleUnstageAll}
            isStaging={isStaging}
            pendingPaths={pendingPaths}
            isDiscarding={isDiscarding}
            isIgnoring={isIgnoring}
            confirmingDiscard={confirmingDiscard}
            onConfirmDiscard={handleConfirmDiscard}
            confirmingIgnore={confirmingIgnore}
            onConfirmIgnore={handleConfirmIgnore}
            collapsed={!isMain && changesCollapsed}
            onToggleCollapse={isMain ? undefined : toggleChangesCollapsed}
            fillHeight={isMain || !changesCollapsed}
            fileViewMode={fileViewMode}
            groupingRules={groupingRules}
            resolvedGroups={repoGroupsQuery.data?.groups}
            groupingAvailable={groupingAvailable}
            onCycleViewMode={handleCycleViewMode}

            onStagePaths={handleStagePaths}
            onQueueWorkAhead={queueWorkAheadAndStartQuick}
            onUnstagePaths={handleUnstagePaths}
            onDiscardPaths={handleDiscardPaths}
            onClearSelection={handleClearFileSelection}
            scrollToFile={scrollToFile}
            onScrollComplete={handleScrollComplete}
            onDeletePath={handleRequestDeletePath}
            onBlameFile={handleBlameFile}
            onStageFilesWithSameName={handleRequestStageFilesWithSameName}
            repoId={repoId}
            onOpenReview={handleOpenChangesReview}
            mobileSelectionMode={mobileSelectionMode}
            onEnterSelectionMode={handleEnterSelectionMode}
            onExitSelectionMode={handleExitSelectionMode}
            onMobileSelectFile={handleMobileSelectFile}
            fileHotspots={statusQuery.data?.file_hotspots}
          />
        );
      case "history":
        return (
          <Suspense fallback={historyLoading}>
            <GitHistory
            lines={historyQuery.data?.lines}
            entries={historyQuery.data?.entries}
            isLoading={historyQuery.isLoading}
            error={historyQuery.error}
            collapsed={!isMain && historyCollapsed}
            onToggleCollapse={isMain ? undefined : () => setHistoryCollapsed((prev) => !prev)}
            height={slot === "middle" ? historyHeight : undefined}
            fillHeight={isMain}
            onLoadMore={handleLoadMoreHistory}
            isFetching={historyQuery.isFetching}
            hasMore={
              !historyGrepPrefix &&
              (historyQuery.data?.lines?.length ?? 0) >= historyLimit &&
              historyLimit < historyMaxLimit
            }
            searchQuery={historySearch}
            onSearchQueryChange={setHistorySearch}
            scopeFilter={historyScopeFilter}
            onScopeFilterChange={setHistoryScopeFilter}
            groupingEnabled={fileViewMode === "grouped"}
            groupingRules={groupingRules}
            workingSetPaths={workingSetPaths}
            workingSetOnly={historyWorkingSetOnly}
            onWorkingSetOnlyChange={setHistoryWorkingSetOnly}
            filtersOpen={isHistoryFiltersOpen}
            onOpenFilters={() => setIsHistoryFiltersOpen(true)}
            onCloseFilters={() => setIsHistoryFiltersOpen(false)}
            selectedCommitHash={viewingCommit?.hash}
            onSelectCommit={(entry) => {
              handleSelectCommit(entry);
              if (entry && primaryPanel === "review") setPrimaryPanel("diff");
            }}
            blameFilePath={viewingFileBlame?.path}
            blameFileName={viewingFileBlame?.filename}
            onExitBlameMode={handleExitBlameMode}
            onContinueCommit={handleContinueCommit}
            onOpenProposal={handleOpenProposal}
            activeGroupFilter={activeGroupFilter}
            onFilterGroup={setHistoryGrepPrefix}
            onClearGroupFilter={() => setHistoryGrepPrefix(null)}
            />
          </Suspense>
        );
      case "commit":
        return (
            <CommitPanel
              repoId={repoId}
              statusVersion={statusQuery.dataUpdatedAt}
              stagedCount={statusQuery.data?.summary.staged ?? 0}
              commitMessage={commitMessage}
              onCommitMessageChange={setCommitMessage}
              onCommit={handleCommit}
              commitReviewFooter={inlineCommitReview && slot === "main" ? renderCommitAuthorization(true) : undefined}
              isCommitting={isAuthorizingCommit || commitMutation.isPending || Boolean(pendingCommitAuthorization)}
              isUpdatingIndex={isStaging}
              skipPrecommit={skipPrecommitInDialog}
              onSkipPrecommitChange={setSkipPrecommitInDialog}
              stagedPaths={stagedPaths}
              worktreeChangedPaths={worktreeChangedPaths}
              onUnstagePaths={handleUnstagePathsAsync}
              onQueueStagedExtras={handleQueueStagedExtras}
              commitProgressLabel={isAuthorizingCommit ? "Preparing commit…" : undefined}
              candidateVersion={statusQuery.data?.status_snapshot_id}
              queueCommitBlockReason={queueCommitBlockReason}
              queueCommitBlocker={queueCommitReadiness.ready ? undefined : queueCommitReadiness}
              queueRecoveryPendingId={queueRecoveryPendingId}
              precommitNotice={precommitNoticeProps}
              commitError={inlineCommitReview && pendingCommitAuthorization ? undefined : commitError}
              onRetryWithoutPrecommit={handleCommitSkipPrecommit}
              canRetryWithoutPrecommit={Boolean(commitError && pendingPrecommitCommit)}
              defaultAuthorName={statusQuery.data?.author?.name}
              defaultAuthorEmail={statusQuery.data?.author?.email}
              canAmend={canAmend}
              amendDisabledReason={amendDisabledReason}
              collapsed={!isMain && commitCollapsed}
              onToggleCollapse={isMain ? undefined : () => setCommitCollapsed((prev) => !prev)}
              fillHeight={isMain || !commitCollapsed}
              onPush={handlePush}
              isPushing={isPushing}
              pushProgressLabel={syncProgressLabel}
              canPush={syncStatusQuery.data?.can_push ?? false}
              aheadCount={syncStatusQuery.data?.ahead ?? 0}
              pushTarget={pushTargetRef}
              sourceBranch={pushSourceBranch}
              isHistoryMode={isHistoryMode}
              historyCommit={viewingCommit}
              authorityStatus={authorityStatus}
              onAuthoritySignedIn={() => void authorityQuery.refetch()}
              queuedStageSelections={suggestionStageQueue}
              startingQueuedSuggestionIds={startingSuggestionIds}
              onRemoveQueuedStageSelection={completeQueuedStageSelection}
              onResolveQueuedCommit={resolveQueuedCommit}
              onStageQueuedSelection={stageNextQueuedSelection}
              onRetryQueuedSuggestion={retryQueuedSuggestion}
              onRefreshQueuedSuggestion={refreshQueuedSuggestion}
              onStartQueuedSuggestion={handleStartQueuedSuggestion}
              onStartAllQueuedSuggestions={handleStartAllQueuedSuggestions}
              onStageQueuedSelectionNow={stageQueuedSelectionNow}
              onFinishQueuedUnstage={selection => void handleFinishQueuedUnstage(selection)}
            />
        );
      case "review":
        return (
          <Suspense fallback={panelLoading}><ScenarioReviewPanel
            scenarioSlug={reviewScenarioSlug}
            repoId={repoId}
            fileStats={statusQuery.data?.file_stats}
            onChangeScenario={(slug) => { if (reviewScenarioSlug && slug !== reviewScenarioSlug) { scenarioReview.switchScenario(reviewScenarioSlug, slug); } setReviewScenarioSlug(slug); }}
            activeTab={scenarioReview.state.activeTab}
            onActiveTabChange={(tab) => scenarioReview.update({ activeTab: tab })}
            agentRunId={scenarioReview.state.agentRunId}
            onAgentRunIdChange={(id) => scenarioReview.update({ agentRunId: id })}
            scenarioState={scenarioReview.state}
            onScenarioStateChange={scenarioReview.update}
          /></Suspense>
        );
      case "diff":
      default:
        return (
          <div className="h-full min-h-0">
            <DiffViewer
              diff={diffQuery.data}
              selectedFile={selectedFile}
              isStaged={selectedIsStaged}
              isUntracked={selectedIsUntracked}
              isLoading={diffQuery.isLoading}
              error={diffQuery.error}
              repoDir={statusQuery.data?.repo_dir}
              viewMode={viewMode}
              onViewModeChange={setViewMode}
              onStage={handleStageFile}
              onUnstage={handleUnstageFile}
              isStaging={isStaging}
              isHistoryMode={isHistoryMode}
              commitHash={viewingCommit?.hash}
              onShowRelatedFiles={handleShowRelatedFiles}
              onOpenSearch={openFileSearch}
              onOpenReview={() => setPrimaryPanel("review")}
              isReadOnly={isViewingAnyFile}
              onSaveFileContent={handleSaveFileContent}
              isSavingFile={saveFileContentMutation.isPending}
              onDeletePath={handleRequestDeletePath}
              isDeleting={isDeleting}
            />
          </div>
        );
    }
  };

  const renderDesktopPane = (panel: LayoutSection, slot: "top" | "middle" | "bottom" | "main") => {
    const corePanel = panel === "review" ? null : panel as DesktopPane;
    const canReorder = corePanel !== null;
    return (
      <div
        className={`group/pane relative h-full min-h-0 min-w-0 overflow-hidden ${dropTargetPane === corePanel && draggingPane !== corePanel ? "ring-2 ring-inset ring-app-info/80" : ""}`}
        data-layout-pane={panel}
        data-layout-slot={slot}
        onDragOver={canReorder && draggingPane && draggingPane !== corePanel ? (event) => { event.preventDefault(); event.dataTransfer.dropEffect = "move"; setDropTargetPane(corePanel); } : undefined}
        onDragLeave={canReorder ? (event) => { if (!event.currentTarget.contains(event.relatedTarget as Node | null)) setDropTargetPane(null); } : undefined}
        onDrop={canReorder && corePanel ? (event) => { event.preventDefault(); if (draggingPane) handleDesktopPaneDrop(draggingPane, corePanel); setDraggingPane(null); setDropTargetPane(null); } : undefined}
      >
        {renderPanel(panel, slot)}
        {canReorder && paneDragEnabled && (
          // The grip only exists in the explicit rearrange mode. Its position
          // and size match the original affordance, but it is always visible in
          // mode and never present during normal use.
          <button
            type="button"
            draggable
            aria-label={`Drag ${panel} pane to rearrange`}
            title="Drag to move pane"
            data-testid={`drag-pane-${panel}`}
            onDragStart={(event) => {
              if (!corePanel) return;
              event.dataTransfer.effectAllowed = "move";
              event.dataTransfer.setData("text/plain", corePanel);
              setDraggingPane(corePanel);
            }}
            onDragEnd={() => { setDraggingPane(null); setDropTargetPane(null); }}
            className={`absolute right-2 top-2 z-40 flex h-8 w-8 items-center justify-center rounded-md border border-app-border/80 bg-app-background/90 text-app-muted-foreground shadow-sm transition-colors hover:border-sky-500 hover:text-sky-300 focus:outline-none focus:ring-2 focus:ring-sky-500 ${draggingPane === corePanel ? "cursor-grabbing" : "cursor-grab"}`}
          >
            <GripVertical size={16} aria-hidden="true" />
          </button>
        )}
      </div>
    );
  };

  const showSplitHandle = !bottomCollapsed && !topStackCollapsed;
  const sidebarRows = (() => {
    if (topStackCollapsed && bottomCollapsed) return "auto 0px auto";
    if (topStackCollapsed) return "auto 0px minmax(0, 1fr)";
    if (bottomCollapsed) return "minmax(0, 1fr) 0px auto";
    return `minmax(0, ${changesHeight}px) 6px minmax(0, 1fr)`;
  })();
  const topStackRows =
    !topCollapsed && !middleCollapsed
      ? `minmax(0, 1fr) 6px minmax(0, ${historyHeight}px)`
      : `${topCollapsed ? "auto" : "minmax(0, 1fr)"} 0px ${middleCollapsed ? "auto" : "minmax(0, 1fr)"}`;
  const isBottomLayout = stackPosition === "bottom";
  const stackBorderClass =
    stackPosition === "bottom"
      ? "border-t"
      : stackPosition === "left"
        ? "border-r"
        : "border-l";
  const stackPanel = (
    <div
      className={`flex flex-shrink-0 flex-col overflow-hidden min-w-0 ${stackBorderClass} border-slate-800`}
      style={
        isBottomLayout
          ? { height: stackHeight }
          : { width: sidebarWidth, minWidth: sidebarMinWidth }
      }
      ref={stackRef}
    >
      <ProposalInboxShortcut repoId={repoId} hidden={Boolean(viewingCommit)} onOpen={handleOpenProposal} />
      <div ref={sidebarGridRef} className="min-h-0 min-w-0 flex-1 grid overflow-hidden" style={{ gridTemplateRows: sidebarRows }}>
        <div className="min-h-0 min-w-0 overflow-hidden">
          <div ref={topStackGridRef} className="h-full min-h-0 min-w-0 grid" style={{ gridTemplateRows: topStackRows }}>
            <div className="min-h-0 min-w-0">{renderDesktopPane(topPanel, "top")}</div>
            <div
              className={`${
                !topCollapsed && !middleCollapsed
                  ? "cursor-row-resize bg-app-surface hover:bg-app-surface-muted"
                  : "bg-transparent"
              }`}
              onMouseDown={!topCollapsed && !middleCollapsed ? handleHistoryResizeStart : undefined}
              aria-hidden="true"
            />
            <div className="min-h-0 min-w-0">{renderDesktopPane(middlePanel, "middle")}</div>
          </div>
        </div>
        <div
          className={`${
            showSplitHandle ? "cursor-row-resize bg-app-surface hover:bg-app-surface-muted" : "bg-transparent"
          }`}
          onMouseDown={showSplitHandle ? handleSplitResizeStart : undefined}
          aria-hidden="true"
        />
        <div className="min-h-0 min-w-0 border-t border-slate-800 overflow-hidden">
          {renderDesktopPane(bottomPanel, "bottom")}
        </div>
      </div>
    </div>
  );

  // Helper to render panel content for mobile (simplified, fill height)
  const renderMobilePanel = (panel: LayoutSection) => {
    const isHistoryMode = Boolean(viewingCommit);

    switch (panel) {
      case "changes":
        // Show related files panel when active
        if (showRelatedFiles && relatedFilesForPath) {
          return (
            <RelatedFilesPanel
              forPath={relatedFilesForPath}
              onBack={handleBackFromRelatedFiles}
              onSelectFile={(path) => {
                handleSelectRelatedFile(path);
                // On mobile, switch to diff view after selecting a file
                setMobileActivePanel("diff");
              }}
              repoId={repoId}
            />
          );
        }
        // In history mode, show HistoryFileList instead of FileList
        if (isHistoryMode && viewingCommit) {
          return (
            <HistoryFileList
              viewingCommit={viewingCommit}
              selectedFile={selectedFile}
              onSelectFile={(path) => {
                handleSelectHistoryFile(path);
                // On mobile, switch to diff view after selecting a file
                setMobileActivePanel("diff");
              }}
              collapsed={false}
              fillHeight={true}
              onDeletePath={handleRequestDeletePath}
            />
          );
        }
        return (
          <FileList
            files={statusQuery.data?.files}
            loading={statusQuery.isLoading && !statusQuery.data}
            loadError={statusQuery.error?.message ?? null}
            onRetryLoad={() => { void statusQuery.refetch(); }}
            onRevealInTree={handleRevealChangeInTree}
            fileStats={statusQuery.data?.file_stats}
            previewFileStats={statusQuery.data?.file_stats_preview}
            fileStatsState={statusQuery.data?.file_stats_state}
            onRetryFileStats={() => { void statusQuery.retryFileStats(); }}
            selectedFiles={selectedFiles}
            selectedKeySet={selectedKeySet}
            selectionKey={selectionKey}
            onSelectFile={handleSelectChangeFile}
            onStageFile={handleStageFile}
            onUnstageFile={handleUnstageFile}
            onDiscardFile={handleDiscardFile}
            onIgnoreFile={handleIgnoreFile}
            onStageAll={handleStageAll}
            onUnstageAll={handleUnstageAll}
            isStaging={isStaging}
            pendingPaths={pendingPaths}
            isDiscarding={isDiscarding}
            isIgnoring={isIgnoring}
            confirmingDiscard={confirmingDiscard}
            onConfirmDiscard={handleConfirmDiscard}
            confirmingIgnore={confirmingIgnore}
            onConfirmIgnore={handleConfirmIgnore}
            collapsed={false}
            fillHeight={true}
            fileViewMode={fileViewMode}
            groupingRules={groupingRules}
            resolvedGroups={repoGroupsQuery.data?.groups}
            groupingAvailable={groupingAvailable}
            onCycleViewMode={handleCycleViewMode}

            onStagePaths={handleStagePaths}
            onQueueWorkAhead={queueWorkAheadAndStartQuick}
            onUnstagePaths={handleUnstagePaths}
            onDiscardPaths={handleDiscardPaths}
            onClearSelection={handleClearFileSelection}
            scrollToFile={scrollToFile}
            onScrollComplete={handleScrollComplete}
            scrollTopStore={changesScrollTopRef}
            onDeletePath={handleRequestDeletePath}
            onBlameFile={handleBlameFile}
            onStageFilesWithSameName={handleRequestStageFilesWithSameName}
            repoId={repoId}
            onOpenReview={handleOpenChangesReview}
            mobileSelectionMode={mobileSelectionMode}
            onEnterSelectionMode={handleEnterSelectionMode}
            onExitSelectionMode={handleExitSelectionMode}
            onMobileSelectFile={handleMobileSelectFile}
            fileHotspots={statusQuery.data?.file_hotspots}
          />
        );
      case "diff":
        return (
          <DiffViewer
            diff={diffQuery.data}
            selectedFile={selectedFile}
            isStaged={selectedIsStaged}
            isUntracked={selectedIsUntracked}
            isLoading={diffQuery.isLoading}
            error={diffQuery.error}
            repoDir={statusQuery.data?.repo_dir}
            viewMode={viewMode}
            onViewModeChange={setViewMode}
            onStage={handleStageFile}
            onUnstage={handleUnstageFile}
            onDiscard={handleDiscardFile}
            isStaging={isStaging}
            isDiscarding={isDiscarding}
            isHistoryMode={isHistoryMode}
            commitHash={viewingCommit?.hash}
            onShowRelatedFiles={(path) => {
              handleShowRelatedFiles(path);
              // On mobile, switch to changes view to see the related files panel
              setMobileActivePanel("changes");
            }}
            onOpenSearch={openFileSearch}
            onOpenReview={() => setMobileActivePanel("review")}
            isReadOnly={isViewingAnyFile}
            onSaveFileContent={handleSaveFileContent}
            isSavingFile={saveFileContentMutation.isPending}
            onDeletePath={handleRequestDeletePath}
            isDeleting={isDeleting}
          />
        );
      case "commit":
        return (
          <ProposalsSection
            repoId={repoId}
            hidden={isHistoryMode}
            onOpen={handleOpenProposal}
          >
            <CommitPanel
              repoId={repoId}
              statusVersion={statusQuery.dataUpdatedAt}
              stagedCount={statusQuery.data?.summary.staged ?? 0}
              commitMessage={commitMessage}
              onCommitMessageChange={setCommitMessage}
              onCommit={handleCommit}
              commitReviewFooter={inlineCommitReview ? renderCommitAuthorization(true) : undefined}
              isCommitting={isAuthorizingCommit || commitMutation.isPending || Boolean(pendingCommitAuthorization)}
              isUpdatingIndex={isStaging}
              skipPrecommit={skipPrecommitInDialog}
              onSkipPrecommitChange={setSkipPrecommitInDialog}
              stagedPaths={stagedPaths}
              worktreeChangedPaths={worktreeChangedPaths}
              onUnstagePaths={handleUnstagePathsAsync}
              onQueueStagedExtras={handleQueueStagedExtras}
              commitProgressLabel={isAuthorizingCommit ? "Preparing commit…" : undefined}
              candidateVersion={statusQuery.data?.status_snapshot_id}
              queueCommitBlockReason={queueCommitBlockReason}
              queueCommitBlocker={queueCommitReadiness.ready ? undefined : queueCommitReadiness}
              queueRecoveryPendingId={queueRecoveryPendingId}
              precommitNotice={precommitNoticeProps}
              commitError={inlineCommitReview && pendingCommitAuthorization ? undefined : commitError}
              onRetryWithoutPrecommit={handleCommitSkipPrecommit}
              canRetryWithoutPrecommit={Boolean(commitError && pendingPrecommitCommit)}
              defaultAuthorName={statusQuery.data?.author?.name}
              defaultAuthorEmail={statusQuery.data?.author?.email}
              canAmend={canAmend}
              amendDisabledReason={amendDisabledReason}
              collapsed={false}
              /* Size to content on mobile: the commit form is short, so h-full
                 stretched the bordered card into a large empty void above the nav
                 (the "extra padding at the bottom" seen on every device). */
              fillHeight={inlineCommitReview && Boolean(pendingCommitAuthorization)}
              onPush={handlePush}
              isPushing={isPushing}
              pushProgressLabel={syncProgressLabel}
              canPush={syncStatusQuery.data?.can_push ?? false}
              aheadCount={syncStatusQuery.data?.ahead ?? 0}
              pushTarget={pushTargetRef}
              sourceBranch={pushSourceBranch}
              isHistoryMode={isHistoryMode}
              historyCommit={viewingCommit}
              authorityStatus={authorityStatus}
              onAuthoritySignedIn={() => void authorityQuery.refetch()}
              queuedStageSelections={suggestionStageQueue}
              startingQueuedSuggestionIds={startingSuggestionIds}
              onRemoveQueuedStageSelection={completeQueuedStageSelection}
              onResolveQueuedCommit={resolveQueuedCommit}
              onStageQueuedSelection={stageNextQueuedSelection}
              onRetryQueuedSuggestion={retryQueuedSuggestion}
              onRefreshQueuedSuggestion={refreshQueuedSuggestion}
              onStartQueuedSuggestion={handleStartQueuedSuggestion}
              onStartAllQueuedSuggestions={handleStartAllQueuedSuggestions}
              onStageQueuedSelectionNow={stageQueuedSelectionNow}
              onFinishQueuedUnstage={selection => void handleFinishQueuedUnstage(selection)}
            />
          </ProposalsSection>
        );
      case "history":
        return (
          <Suspense fallback={historyLoading}>
            <GitHistory
            lines={historyQuery.data?.lines}
            entries={historyQuery.data?.entries}
            isLoading={historyQuery.isLoading}
            error={historyQuery.error}
            collapsed={false}
            fillHeight={true}
            onLoadMore={handleLoadMoreHistory}
            isFetching={historyQuery.isFetching}
            hasMore={
              !historyGrepPrefix &&
              (historyQuery.data?.lines?.length ?? 0) >= historyLimit &&
              historyLimit < historyMaxLimit
            }
            searchQuery={historySearch}
            onSearchQueryChange={setHistorySearch}
            scopeFilter={historyScopeFilter}
            onScopeFilterChange={setHistoryScopeFilter}
            groupingEnabled={fileViewMode === "grouped"}
            groupingRules={groupingRules}
            workingSetPaths={workingSetPaths}
            workingSetOnly={historyWorkingSetOnly}
            onWorkingSetOnlyChange={setHistoryWorkingSetOnly}
            filtersOpen={isHistoryFiltersOpen}
            onOpenFilters={() => setIsHistoryFiltersOpen(true)}
            onCloseFilters={() => setIsHistoryFiltersOpen(false)}
            selectedCommitHash={viewingCommit?.hash}
            onSelectCommit={(entry) => {
              handleSelectCommit(entry);
              // On mobile, switch to changes view after selecting a commit to see files
              if (entry) {
                setMobileActivePanel("changes");
              }
            }}
            blameFilePath={viewingFileBlame?.path}
            blameFileName={viewingFileBlame?.filename}
            onExitBlameMode={handleExitBlameMode}
            onContinueCommit={handleContinueCommit}
            onOpenProposal={handleOpenProposal}
            activeGroupFilter={activeGroupFilter}
            onFilterGroup={setHistoryGrepPrefix}
            onClearGroupFilter={() => setHistoryGrepPrefix(null)}
            />
          </Suspense>
        );
      case "review":
        return (
          <Suspense fallback={panelLoading}><ScenarioReviewPanel
            scenarioSlug={reviewScenarioSlug}
            repoId={repoId}
            fileStats={statusQuery.data?.file_stats}
            onChangeScenario={(slug) => { if (reviewScenarioSlug && slug !== reviewScenarioSlug) { scenarioReview.switchScenario(reviewScenarioSlug, slug); } setReviewScenarioSlug(slug); }}
            activeTab={scenarioReview.state.activeTab}
            onActiveTabChange={(tab) => scenarioReview.update({ activeTab: tab })}
            agentRunId={scenarioReview.state.agentRunId}
            onAgentRunIdChange={(id) => scenarioReview.update({ agentRunId: id })}
            scenarioState={scenarioReview.state}
            onScenarioStateChange={scenarioReview.update}
            isMobile
          /></Suspense>
        );
    }
  };

  if (releaseView !== null) {
    // Release Desk takes over the workspace the way History mode does. It only
    // reads local branches and drafts text; see features/release-desk.
    return <div className="h-full">
      <Suspense fallback={panelLoading}><ReleaseDeskWorkspace repoId={repoId} deskParam={releaseView} onDeskChange={setReleaseView}
        onExit={() => setReleaseView(null)} isMobile={isMobile} sidebarWidth={sidebarWidth} stackSide={stackPosition === "right" ? "right" : "left"} /></Suspense>
    </div>;
  }

  if (proposalView) {
    return <div className="h-full" data-testid="git-control-tower" role="application">
      <Suspense fallback={panelLoading}><ProposalWorkspace repoId={repoId} proposalId={proposalView} selectedPath={proposalFile} revision={proposalRevision}
        canApprove={authorityStatus?.canMutate ?? false} approveDisabledReason={authorityStatus?.reason}
        skipConfirmation={skipCommitConfirmation} operator={authorityStatus?.principalId}
        onOpen={handleOpenProposal} onSelectPath={setProposalFile} onExit={() => { setProposalView(null); setProposalFile(undefined); setProposalRevision(undefined); }} /></Suspense>
    </div>;
  }

  // Mobile Layout
  if (isMobile) {
    const stagedCount = statusQuery.data?.summary.staged ?? 0;
    const unstagedCount =
      (statusQuery.data?.summary.unstaged ?? 0) +
      (statusQuery.data?.summary.untracked ?? 0) +
      (statusQuery.data?.summary.conflicts ?? 0);

    return (
      <PushSafetyProvider repoId={repoId ?? undefined} revision={pushSafetyRevision} paused={isStaging || isAuthorizingCommit || commitMutation.isPending || isPushing || isPulling} review={handlePush}>
      <div
        className="gct-mobile-shell text-app-foreground"
        data-testid="git-control-tower"
        data-mobile-shell="true"
        role="application"
      >
        {/* Mobile Header */}
        <TopSafeArea testId="mobile-chrome">
        <MobileHeader
          status={statusQuery.data}
          syncStatus={syncStatusQuery.data}
          branchActions={branchActions}
          repoId={repoId}
          repoActions={repoActions}
          onRepoChange={handleRepoChange}
          isLoading={statusQuery.isLoading}
          onRefresh={handleRefresh}
          onOpenSettings={() => setIsSettingsOpen(true)}
          onOpenSourceDistributions={() => { setSourceDistributionId(null); setIsSourceDistributionOpen(true); }}
          onOpenReleaseDesk={() => setReleaseView("")}
          onOpenUpstreamInfo={() => setIsUpstreamInfoOpen(true)}
          onOpenFileSearch={openFileSearch}
          viewingCommit={viewingCommit}
          onExitHistoryMode={handleExitHistoryMode}
          viewingFileBlame={viewingFileBlame}
          onExitBlameMode={handleExitBlameMode}
          onPush={handlePush}
          onPull={handlePull}
          isPushing={isPushing}
          isPulling={isPulling}
          syncProgressLabel={syncProgressLabel}
        />
        </TopSafeArea>

        {/* Main Content - Single Panel at a time */}
        <div className="gct-mobile-content" data-testid="gct-mobile-content">
          {isWorkspaceLayoutRestoring ? layoutRestoreState : renderMobilePanel(mobileActivePanel)}
        </div>

        {/* Mobile Navigation */}
        <MobileNav
          activePanel={mobileActivePanel}
          onPanelChange={setMobileActivePanel}
          stagedCount={stagedCount}
          unstagedCount={unstagedCount}
        />

        {/* Modals */}
        {!inlineCommitReview && renderCommitAuthorization(false)}
        <SettingsModal
          isOpen={isSettingsOpen}
          repoDir={repoDir}
          repoId={repoId}
          syncStatus={syncStatusQuery.data}
          preset={layoutPreset}
          primaryPanel={primaryPanel}
          onChangePreset={setLayoutPreset}
          onChangePrimary={handlePrimaryPanelChange}
          onResetLayout={handleResetLayout}
          groupingEnabled={fileViewMode === "grouped"}
          onToggleGrouping={() => setFileViewMode((prev) => prev === "grouped" ? "flat" : "grouped")}
          groupingRules={groupingRules}
          contractGroups={repoGroupsQuery.data?.groups}
          onChangeGroupingRules={handleGroupingRulesChange}
          onClose={() => setIsSettingsOpen(false)}
        />
        {pushSafetyOpen && (
          <Suspense fallback={pushSafetyLoading}>
            <PushSafetyDialog key={repoId ?? "active"} repoId={repoId ?? undefined} focus={pushSafetyFocus} onClose={() => setPushSafetyOpen(false)} onPush={() => { setPushSafetyOpen(false); runPushAfterSafety(); }} />
          </Suspense>
        )}
        {isUpstreamInfoOpen && <Suspense fallback={upstreamInfoLoading}><UpstreamInfoModal
          isOpen
          localBranch={pushSourceBranch}
          upstreamRef={pushTargetRef}
          ahead={upstreamAhead}
          behind={upstreamBehind}
          repoId={repoId}
          onClose={() => setIsUpstreamInfoOpen(false)}
        /></Suspense>}
        <DiscardConfirmationModal
          isOpen={pendingDiscardFiles !== null}
          files={pendingDiscardFiles ?? []}
          isLoading={discardMutation.isPending}
          onConfirm={handleDiscardMultiple}
          onCancel={() => setPendingDiscardFiles(null)}
        />
        <DeleteConfirmationModal
          isOpen={pendingDeletePath !== null}
          path={pendingDeletePath?.path ?? ""}
          isDirectory={pendingDeletePath?.isDir ?? false}
          isLoading={isDeleting}
          onConfirm={handleConfirmDelete}
          onCancel={handleCancelDelete}
        />
        <StageSameNameConfirmationModal
          isOpen={pendingStageSameNameFiles !== null}
          files={pendingStageSameNameFiles ?? []}
          isLoading={isStaging}
          onConfirm={handleConfirmStageFilesWithSameName}
          onCancel={() => setPendingStageSameNameFiles(null)}
        />
        <StageDuringSuggestionModal
          hold={pendingSuggestionStage?.hold ?? null}
          paths={pendingSuggestionStage?.paths ?? []}
          queuedConflicts={pendingSuggestionStage?.queuedConflicts ?? []}
          onConfirm={handleConfirmSuggestionStage}
          isQueueRecovery={Boolean(pendingSuggestionStage?.retireSelection)}
          onQueue={pendingSuggestionStage?.hold && pendingSuggestionStage.allowQueueInstead !== false ? handleQueueSuggestionStage : undefined}
          onQueueAndStartQuick={pendingSuggestionStage?.hold && pendingSuggestionStage.allowQueueInstead !== false ? handleQueueSuggestionStageAndStartQuick : undefined}
          queuedSelections={suggestionStageQueue.length}
          onCancel={() => setPendingSuggestionStage(null)}
        />
        {hasOpenedFileSearch && <Suspense fallback={isFileSearchOpen ? searchLoading : null}><MobileFileSearch
          isOpen={isFileSearchOpen}
          onClose={() => setIsFileSearchOpen(false)}
          onSelectFile={handleSelectAnyFile}
          repoId={repoId}
        /></Suspense>}
        {statsOverlay}
        {sourceDistributionOverlay}
      </div>
      </PushSafetyProvider>
    );
  }

  // Desktop Layout (original)
  return (
    <PushSafetyProvider repoId={repoId ?? undefined} revision={pushSafetyRevision} paused={isStaging || isAuthorizingCommit || commitMutation.isPending || isPushing || isPulling} review={handlePush}>
    <div
      className="h-full flex flex-col bg-app-background text-app-foreground"
      data-testid="git-control-tower"
      role="application"
    >
      {/* Status Header */}
      <StatusHeader
        status={statusQuery.data}
        syncStatus={syncStatusQuery.data}
        branchActions={branchActions}
        repoActions={repoActions}
        onRepoChange={handleRepoChange}
        repoId={repoId}
        isLoading={statusQuery.isLoading}
        onRefresh={handleRefresh}
        onOpenSettings={() => setIsSettingsOpen(true)}
        paneDragEnabled={paneDragEnabled}
        onTogglePaneDrag={() => setPaneDragEnabled(value => !value)}
        onOpenSourceDistributions={() => { setSourceDistributionId(null); setIsSourceDistributionOpen(true); }}
        onOpenUpstreamInfo={() => setIsUpstreamInfoOpen(true)}
        onOpenFileSearch={openFileSearch}
        onOpenReview={() => setPrimaryPanel("review")}
        onOpenReleaseDesk={() => setReleaseView("")}
        viewingCommit={viewingCommit}
        onExitHistoryMode={handleExitHistoryMode}
        viewingFileBlame={viewingFileBlame}
        onExitBlameMode={handleExitBlameMode}
        onPush={handlePush}
        onPull={handlePull}
        isPushing={isPushing}
        isPulling={isPulling}
        syncProgressLabel={syncProgressLabel}
      />
      {paneDragEnabled && (
        <div className="pointer-events-none fixed left-1/2 top-16 z-50 -translate-x-1/2 rounded-md border border-cyan-700/70 bg-app-surface/95 px-3 py-1.5 text-xs text-cyan-100 shadow-lg" role="status">
          Drag a pane grip to move it · Esc to finish
        </div>
      )}

      {/* Main Content - Layout */}
      <div
        className="min-h-0 flex-1 overflow-hidden"
        ref={mainRef}
      >
        {isWorkspaceLayoutRestoring ? layoutRestoreState : <WorkspaceInspector
          position={stackPosition}
          primary={renderDesktopPane(primaryPanel, "main")}
          stack={stackPanel}
          onResize={handleStackResizeStart}
        />}
      </div>

      {!inlineCommitReview && renderCommitAuthorization(false)}
      <SettingsModal
        isOpen={isSettingsOpen}
        repoDir={repoDir}
        repoId={repoId}
        syncStatus={syncStatusQuery.data}
        preset={layoutPreset}
        primaryPanel={primaryPanel}
        onChangePreset={setLayoutPreset}
        onChangePrimary={handlePrimaryPanelChange}
        onResetLayout={handleResetLayout}
        groupingEnabled={fileViewMode === "grouped"}
        onToggleGrouping={() => setFileViewMode((prev) => prev === "grouped" ? "flat" : "grouped")}
        groupingRules={groupingRules}
        contractGroups={repoGroupsQuery.data?.groups}
        onChangeGroupingRules={handleGroupingRulesChange}
        onClose={() => setIsSettingsOpen(false)}
      />
      {statsOverlay}
      {sourceDistributionOverlay}
      {pushSafetyOpen && (
        <Suspense fallback={pushSafetyLoading}>
          <PushSafetyDialog key={repoId ?? "active"} repoId={repoId ?? undefined} focus={pushSafetyFocus} onClose={() => setPushSafetyOpen(false)} onPush={() => { setPushSafetyOpen(false); runPushAfterSafety(); }} />
        </Suspense>
      )}
      {isUpstreamInfoOpen && <Suspense fallback={upstreamInfoLoading}><UpstreamInfoModal
        isOpen
        localBranch={pushSourceBranch}
        upstreamRef={pushTargetRef}
        ahead={upstreamAhead}
        behind={upstreamBehind}
        repoId={repoId}
        onClose={() => setIsUpstreamInfoOpen(false)}
      /></Suspense>}
      <DiscardConfirmationModal
        isOpen={pendingDiscardFiles !== null}
        files={pendingDiscardFiles ?? []}
        isLoading={discardMutation.isPending}
        onConfirm={handleDiscardMultiple}
        onCancel={() => setPendingDiscardFiles(null)}
      />
      <DeleteConfirmationModal
        isOpen={pendingDeletePath !== null}
        path={pendingDeletePath?.path ?? ""}
        isDirectory={pendingDeletePath?.isDir ?? false}
        isLoading={isDeleting}
        onConfirm={handleConfirmDelete}
        onCancel={handleCancelDelete}
      />
      <StageSameNameConfirmationModal
        isOpen={pendingStageSameNameFiles !== null}
        files={pendingStageSameNameFiles ?? []}
        isLoading={isStaging}
        onConfirm={handleConfirmStageFilesWithSameName}
        onCancel={() => setPendingStageSameNameFiles(null)}
      />
      <StageDuringSuggestionModal
        hold={pendingSuggestionStage?.hold ?? null}
        paths={pendingSuggestionStage?.paths ?? []}
        queuedConflicts={pendingSuggestionStage?.queuedConflicts ?? []}
        onConfirm={handleConfirmSuggestionStage}
        isQueueRecovery={Boolean(pendingSuggestionStage?.retireSelection)}
        onQueue={pendingSuggestionStage?.hold && pendingSuggestionStage.allowQueueInstead !== false ? handleQueueSuggestionStage : undefined}
        onQueueAndStartQuick={pendingSuggestionStage?.hold && pendingSuggestionStage.allowQueueInstead !== false ? handleQueueSuggestionStageAndStartQuick : undefined}
        queuedSelections={suggestionStageQueue.length}
        onCancel={() => setPendingSuggestionStage(null)}
      />
      {hasOpenedFileSearch && <Suspense fallback={isFileSearchOpen ? searchLoading : null}><FileSearchModal
        isOpen={isFileSearchOpen}
        onClose={() => setIsFileSearchOpen(false)}
        onSelectFile={handleSelectAnyFile}
        repoId={repoId}
      /></Suspense>}
    </div>
    </PushSafetyProvider>
  );
}
