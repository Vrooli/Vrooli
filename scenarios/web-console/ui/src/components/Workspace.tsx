// DOC: docs/concepts/ARCHITECTURE.md#system-layers
// DOC: docs/internal/SEAMS.md#1-entry-presentation
import { lazy, Profiler, Suspense, useState, useCallback, useEffect, useMemo, useRef } from "react";
import type { ComponentProps, PointerEvent as ReactPointerEvent } from "react";
import { Globe, Loader2, Menu, MessageSquareText, Plus, Settings, TerminalSquare } from "lucide-react";
import { useShallow } from "zustand/react/shallow";
import { useTranslation } from "react-i18next";
import { useQueryClient } from "@tanstack/react-query";
import { strings } from "../consts/strings";
import { SPLITTER_SIZE_PX, MIN_COLUMN_PX, MIN_ROW_PX, TERMINAL_THEMES, DEFAULT_THEME_ID } from "../consts/config";
import { chromeTheme } from "../lib/chromeTheme";
import { onProfilerRender } from "../lib/profiler";
import { ARCHIVE_UNDO_WINDOW_MS, useSessionManager } from "../hooks/useSessionManager";
import { useGlobalEventStream } from "../hooks/useGlobalEventStream";
import { useConversationHydration } from "../hooks/useConversationHydration";
import { useRoutedVoiceInput as useVoiceInput } from "../hooks/useRoutedVoiceInput";
import { VOICE_COMMANDS } from "../hooks/voice/commands";
import LaunchScreen from "./LaunchScreen";
import { useTouchControls } from "../hooks/useTouchControls";
import { useWakeLock } from "../hooks/useWakeLock";
import { useWorkspaceSync } from "../hooks/useWorkspaceSync";
import { usePressGesture } from "../hooks/usePressGesture";
import { useWakeLockStatus } from "../stores/useWakeLockStatus";
import { useHandoffRequestStore } from "../stores/useHandoffRequestStore";
import { useWorkspaceStore, type PaneMetadata } from "../stores/useWorkspaceStore";
import {
  resolveWorkspaceLayout,
  reconcileTrackFractions,
  buildGridTrackTemplate,
  updateAdjacentFractions,
  fractionsMatch,
} from "../lib/gridLayout";
import { cn } from "../lib/classnames";
import { ACTION_FAILURE_NOTICE_EVENT, errorReference, logActionFailure, type ActionFailureNotice, type ErrorInfo } from "../lib/errors";
import { Button } from "@vrooli/react-component-library/Button/2.2.17";
import type { GateResult, InputIntent } from "./terminal/inputGate";
import { uploadFile } from "../api/uploads";
import { fetchCapabilities, installStatusOf, runCapabilityAction } from "../api/capabilities";
import type { InstallOutcome } from "../api/capabilities";
import { getSessionDefaults } from "../api/settings";
import { getSession, newSessionIdempotencyKey, type BackendOption, type BackendID, type ExpirationPolicy, type RecoverResult, type SessionOriginName } from "../api/sessions";
import { listTargetCatalog, type TargetCatalog, type TerminalTarget } from "../api/targets";
import type { LaunchOptions } from "./TerminalLauncher";
import ErrorBanner from "./ErrorBanner";
import ActivationSetupCard from "./ActivationSetupCard";
import GridSplitter from "./GridSplitter";
import TerminalLauncher from "./TerminalLauncher";
import MobileToolbar from "./MobileToolbar";
import type { MobileToolbarHandle } from "./MobileToolbar";
import AiInput from "./AiInput";
import FloatingToolbar from "./FloatingToolbar";
import FullScreenComposer from "./FullScreenComposer";
import AttachSourceMenu from "./composer/AttachSourceMenu";
import VoiceMicButton from "./VoiceMicButton";
import { useComposerDraft } from "../hooks/useComposerDraft";
import { resolveStagedAttachmentPaths, useComposerAttachments, type HostAttachmentPick } from "../hooks/useComposerAttachments";
import { useComposerHotkey } from "../hooks/useComposerHotkey";
import { useWindowKeyDown } from "../hooks/useKeyboardListeners";
import BannerRegion from "./banners/BannerRegion";
import VoiceModeMenu, { type VoiceInputMode } from "./VoiceModeMenu";
import type { MaybeBanner } from "./banners/types";
import {
  approvalsBanner,
  closeErrorBanner,
  createErrorBanner,
  enableAudioBanner,
  filePreviewDeepLinkErrorBanner,
  roleActionFailureBanner,
  summarizeErrorBanner,
  trackingDegradedBanner,
  ttsSpeakingBanner,
  reportedActionFailureBanner,
  voiceErrorBanner,
  voiceFallbackBanner,
  voiceRejectionBanner,
  voiceStaleMicBanner,
  voiceTranscribingBanner,
} from "./banners/descriptors";
import { useApprovalsBadgePoll } from "../hooks/useApprovals";
import { useApprovalsStore } from "../stores/useApprovalsStore";
import { useFilePreviewDeepLink } from "../hooks/useFilePreviewDeepLink";
import {
  useCrashRecoveryBanner,
  useSessionRecoveryBanner,
} from "./banners/useRecoveryBanners";
import WorkspaceMinimap from "./WorkspaceMinimap";
import DeferredSurface from "./DeferredSurface";
import ManageGroupsDrawer from "./ManageGroupsDrawer";
import CloseGroupDialog from "./CloseGroupDialog";
import { WorkspaceHandoffComposer } from "./handoff/HandoffComposer";
import type { RoleMeta } from "../stores/useWorkspaceStore";
import GroupUndoBanner from "./GroupUndoBanner";
import RoleMenu from "./RoleMenu";
import { useGroupActions } from "../hooks/useGroupActions";
import { useRoleActions } from "../hooks/useRoleActions";
import { sendHandoff, type HandoffTarget } from "../hooks/useHandoff";
import { PendingHandoffQueue } from "../hooks/pendingHandoffQueue";
import type { GroupCreationRequest } from "./launcher/GroupModePanel";
import { upsertGroupTemplate, type GroupTemplateDTO } from "../api/grouptemplates";
import { GROUP_TEMPLATES_QUERY, GROUP_TEMPLATES_QUERY_KEY } from "../hooks/useGroupTemplates";
import { IconButton } from "@vrooli/react-component-library/IconButton";
import { AlertDialog } from "@vrooli/react-component-library/AlertDialog/2.0.14";
import { Input } from "@vrooli/react-component-library/Input/1";
import WorkspacePaneShell from "./WorkspacePaneShell";
import TabBar from "./TabBar";
import { WorkspaceSessionSidebar, WorkspaceUnreadBadge } from "./SessionSidebar";
import type { BrowserWorkspaceDestination } from "../features/desktop/ManagedBrowserWorkspace";
import { PlaybackPill, type PillState } from "./tts/PlaybackPill";
import type { SummarizeErrorState } from "../types/summarize";
import TopSafeArea from "./TopSafeArea";
import { getFirstUnreadReply, getSessionUnreadCount, useConversationStore } from "../stores/useConversationStore";
import { useMessagesViewStore, type PaneViewMode } from "../stores/useMessagesViewStore";
import RunScriptDialog from "./file-preview/RunScriptDialog";
import RunCommandDialog from "./file-preview/RunCommandDialog";
import { FILE_PREVIEW_MAX_WIDTH, fitFilePreviewWidth, useFilePreviewStore } from "../stores/useFilePreviewStore";
import type { PreviewSourceContext } from "@vrooli/file-viewer";
import { resolveSessionPath } from "../api/filePreview";
import { ARTIFACT_VIEWER_MIN_WIDTH, ARTIFACT_WORKSPACE_MIN_WIDTH } from "@vrooli/file-viewer";
import { getTransport, usePlaybackPaused } from "../domains/tts-playback/transport";
import { useTtsPlaybackController } from "../domains/tts-playback/useTtsPlaybackController";
import { setupMediaSession } from "../domains/tts-playback/mediaSession";
import { isTabLikeDisplayMode } from "../lib/workspaceDisplayMode";
import { useTabLikeNavigationShortcuts } from "../hooks/useTabLikeNavigationShortcuts";
import { AttentionInboxButton } from "./AttentionInboxButton";

const FleetDrawer = lazy(() => import("./fleet/FleetDrawer"));
const SettingsModal = lazy(() => import("./SettingsModal"));
const AppearanceModal = lazy(() => import("./AppearanceModal"));
const ArchiveDrawer = lazy(() => import("./ArchiveDrawer"));
const ApprovalsDrawer = lazy(() => import("./approvals/ApprovalsDrawer"));
const ManagedBrowserWorkspace = lazy(() => import("../features/desktop/ManagedBrowserWorkspace").then(({ ManagedBrowserWorkspace: Surface }) => ({ default: Surface })));
const WorkspaceFilePreview = lazy(() => import("./file-preview/WorkspaceFilePreview"));

function DeferredFilePreview(props: ComponentProps<typeof WorkspaceFilePreview>) {
  const { t } = useTranslation();
  const { mobile, width, focusMode, onClose } = props;
  const expanded = mobile || focusMode;
  return <Suspense fallback={<section aria-label={t(strings.workspace.filePreviewLabel)}
    className={cn("flex min-h-0 flex-col bg-wc-surface-base", expanded
      ? cn(mobile ? "fixed" : "absolute", "inset-0 z-wc-chrome-raised")
      : "h-full shrink-0 border-s border-wc-default")}
    style={expanded ? undefined : { width }}>
    <div className="flex min-h-11 shrink-0 items-center justify-between gap-3 border-b border-wc-default px-3">
      <p role="status" className="text-sm text-wc-text-secondary">{t(strings.workspace.filePreviewLoading)}</p>
      <Button type="button" variant="secondary" size="sm" onClick={onClose}>{t(strings.fileViewerActions.closePreview)}</Button>
    </div>
  </section>}><WorkspaceFilePreview {...props} /></Suspense>;
}

type ActiveResize = {
  axis: "column" | "row";
  index: number;
  startPointer: number;
  containerSize: number;
  startValues: number[];
};

type ActiveArrangeDrag = { paneId: string; dropIndex: number };

const SIDEBAR_HEADER_LONG_PRESS_MS = 500;
const SIDEBAR_HEADER_PRESS_MOVE_THRESHOLD = 8;

interface WorkspaceProps {
  /**
   * Notices raised by App (connection health, audio-tools reachability).
   * They are arbitrated together with Workspace's own in a single
   * `BannerRegion`, so there is exactly one top-chrome owner and one
   * safe-area owner.
   */
  appBanners?: readonly MaybeBanner[];
}

/**
 * ── STABLE CORE: Pane layout and control wiring. ──
 * This component owns ONLY visual layout (grid, header, empty state)
 * and wires child components to the session lifecycle hook.
 *
 * Session orchestration lives in useSessionManager.
 * Error display lives in ErrorBanner.
 * Shortcut data lives in consts/shortcuts.ts.
 *
 * [REQ:P0-001a] Responsive Pane Grid Layout
 * [REQ:P0-001b] Independent Pane Session Lifecycle
 */
export default function Workspace({ appBanners = [] }: WorkspaceProps = {}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const handoffRequest = useHandoffRequestStore((state) => state.request);
  const consumeHandoffRequest = useHandoffRequestStore((state) => state.consume);
  const [targetCatalog, setTargetCatalog] = useState<TargetCatalog>({
    status: "ready",
    targets: [],
  });
  const [targetsLoading, setTargetsLoading] = useState(true);
  const refreshTargetCatalog = useCallback(async () => {
    setTargetsLoading(true);
    try {
      setTargetCatalog(await listTargetCatalog());
    } catch (error) {
      logActionFailure("targets.catalog.load", error);
      setTargetCatalog({
        status: "registry-error",
        targets: [],
        message: "The target catalog could not be loaded.",
        recovery_action: "Check Aquila and Bridge health, then try again.",
      });
    } finally {
      setTargetsLoading(false);
    }
  }, []);
  useEffect(() => {
    void refreshTargetCatalog();
  }, [refreshTargetCatalog]);
  const availableTargets: TerminalTarget[] = targetCatalog.targets;
  // Installing a capability reports the machine's verdict, not the installer's.
  //
  // This used to swallow every failure and resolve anyway, and then to throw on
  // success=false — both of which collapse three different answers into two.
  // The server now distinguishes them: the installer failed, the installer
  // finished and the machine confirms the agent, or the installer finished and
  // the machine has not confirmed anything. Only the middle one is a completed
  // install, and the caller renders all three differently, so the outcome is
  // returned rather than thrown.
  const installCapability = useCallback(async (capabilityID: string, target: TerminalTarget): Promise<InstallOutcome> => {
    const result = await runCapabilityAction(capabilityID, "operator_command", target.id).catch((cause: unknown) => {
      logActionFailure("capabilities.install", cause, { target_id: target.id, agent_id: capabilityID });
      throw cause;
    });
    await refreshTargetCatalog();
    const outcome: InstallOutcome = { status: installStatusOf(result.status, result.success) };
    if (result.message) outcome.message = result.message;
    return outcome;
  }, [refreshTargetCatalog]);
  const {
    panes: sessionPanes,
    isHydrated,
    isCreating,
    createError,
    hydrationError,
    closeError,
    archiveUndoFailure,
    clearError,
    clearHydrationError,
    clearCloseError,
    launchSession,
    removePane: removeSessionPane,
    undoArchive,
    discardUndoArchive,
    deletePanePermanently,
    mergeExternalSession,
    endExternalSession,
    handleExit: sessionHandleExit,
    submitToActiveTerminal,
    subscribeActiveInputSettled,
    awaitActiveInputOffset,
    subscribeActivePendingInput,
    getActivePendingInputSnapshot,
    discardActivePendingInput,
    discardAllActivePendingInput,
    flushActivePendingInputNow,
    copySelectionOnPane,
    pasteFromClipboardOnPane,
    scrollTerminalOnPane,
    focusActiveTerminal,
    registerTerminalRef,
    stopActiveTts,
    speakTextOnPane,
    pauseTtsOnPane,
    resumeTtsOnPane,
    seekTtsOnPane,
    setTtsPlaybackRateOnPane,
    setTtsVolumeOnPane,
    setTtsMutedOnPane,
  } = useSessionManager();
  // Keep the exact launch request that produced the current creation error.
  // Recovery must retry the same destination and command; falling back to an
  // empty launch silently moved failed remote launches back to this machine.
  const lastLaunchOptionsRef = useRef<{ options?: LaunchOptions; idempotencyKey: string } | null>(null);

  const workspace = useWorkspaceStore(useShallow((state) => ({
    panes: state.panes,
    columnFractions: state.columnFractions,
    rowFractions: state.rowFractions,
    activePane: state.activePane,
    appearanceModalPane: state.appearanceModalPane,
    isMinimapVisible: state.isMinimapVisible,
    displayMode: state.displayMode,
    settingsModalOpen: state.settingsModalOpen,
    aiModalOpen: state.aiModalOpen,
    aiSuggestActive: state.aiSuggestActive,
    autoTtsEnabled: state.autoTtsEnabled,
    startMutedOnLoad: state.startMutedOnLoad,
    keepScreenAwake: state.keepScreenAwake,
    vadAutoStop: state.vadAutoStop,
    persistentMode: state.persistentMode,
    groups: state.groups,
    roles: state.roles,
    sidebarSortMode: state.sidebarSortMode,
    adaptiveChrome: state.adaptiveChrome,
    plusButtonBehavior: state.plusButtonBehavior,
    defaultHeaderColor: state.defaultHeaderColor,
    defaultThemeId: state.defaultThemeId,
    defaultFontSize: state.defaultFontSize,
    addPane: state.addPane,
    setPaneEphemeral: state.setPaneEphemeral,
    setPaneGroup: state.setPaneGroup,
    removePane: state.removePane,
    setActivePane: state.setActivePane,
    movePaneToIndex: state.movePaneToIndex,
    setColumnFractions: state.setColumnFractions,
    setRowFractions: state.setRowFractions,
    setSettingsModalOpen: state.setSettingsModalOpen,
    setAiModalOpen: state.setAiModalOpen,
    setAiSuggestActive: state.setAiSuggestActive,
    setTabContextMenu: state.setTabContextMenu,
  })));
  const workspacePanes = workspace.panes;
  const workspaceGroups = workspace.groups;
  const activeWorkspacePane = workspace.activePane;
  const activeSessionTrackingDegraded = sessionPanes.find((pane) => pane.session.id === workspace.activePane)?.session.tracking_degraded;
  const addWorkspacePane = workspace.addPane;
  const setWorkspacePaneEphemeral = workspace.setPaneEphemeral;
  const setWorkspacePaneGroup = workspace.setPaneGroup;
  const removeWorkspacePane = workspace.removePane;
  const setActiveWorkspacePane = workspace.setActivePane;
  const vadAutoStop = workspace.vadAutoStop;
  const { syncActivePane, syncPaneUpdate, syncPaneOrder, syncPaneMove } = useWorkspaceSync();
  const { createNamedGroup, closeGroup, closeGroupIfFinished, restoreClosedGroup, dismissClosedGroupUndo } = useGroupActions();
  const { createRole, updateRole, removeRole, setRoleSession, failure: roleActionFailure, clearFailure: clearRoleActionFailure } = useRoleActions();
  const updateWorkspaceGroup = useWorkspaceStore((s) => s.updateGroup);
  const { syncUpdateGroup } = useWorkspaceSync();

  // Text waiting for a session that does not have a mounted terminal yet.
  // Mirrors pendingGroupBySessionRef exactly, and is drained by the same
  // session-reconcile effect — a second draining mechanism would be a second
  // place for a handoff to go missing.
  const pendingHandoffBySessionRef = useRef(new PendingHandoffQueue());
  // The role a just-started session belongs to, attached when its pane lands.
  const pendingRoleBySessionRef = useRef<Map<string, string>>(new Map());
  const clearConversationSession = useConversationStore(state => state.clearSession);
  // Per-session view mode is persisted (useMessagesViewStore) so a reload
  // returns each pane to the view it was in.
  const conversationViewModes = useMessagesViewStore((state) => state.viewModes);
  const setConversationViewMode = useMessagesViewStore((state) => state.setViewMode);
  const activeViewMode = workspace.activePane ? (conversationViewModes[workspace.activePane] ?? "terminal") : "terminal";

  // Fetch available backends once on mount (they don't change at runtime)
  const [availableBackends, setAvailableBackends] = useState<BackendOption[]>();
  useEffect(() => {
    let cancelled = false;
    fetchCapabilities().then((caps) => {
      if (cancelled) return;
      if (caps.session_backends) setAvailableBackends(caps.session_backends);
    }).catch((cause: unknown) => {
      if (!cancelled) logActionFailure("sessions.capabilities.load", cause);
    });
    return () => { cancelled = true; };
  }, []);

  const [toolbarTopInset, setToolbarTopInset] = useState(48);
  const chromeObserver = useRef<ResizeObserver | null>(null);
  const measureTopChrome = useCallback((element: HTMLDivElement | null) => {
    chromeObserver.current?.disconnect();
    chromeObserver.current = null;
    if (!element) return;
    const measure = () => { setToolbarTopInset(element.getBoundingClientRect().bottom + 48); };
    measure();
    if (typeof ResizeObserver !== "undefined") {
      chromeObserver.current = new ResizeObserver(measure);
      chromeObserver.current.observe(element);
    }
  }, []);
  useEffect(() => () => chromeObserver.current?.disconnect(), []);

  const gridRef = useRef<HTMLDivElement>(null);
  const sidebarLayoutRef = useRef<HTMLDivElement>(null);
  const scrollContainerRef = useRef<HTMLDivElement>(null);
  const activeResizeRef = useRef<ActiveResize | null>(null);
  /**
   * Latched by every entry point that reaches for audio. It is what
   * lets the audio-unavailable notice stay quiet until the reader
   * has actually asked for the feature that is down.
   */
  const markAudioIntent = useWorkspaceStore((state) => state.markAudioIntent);
  const needsTouchControls = useTouchControls();
  const wakeLockStatus = useWakeLock(workspace.keepScreenAwake);
  const setWakeLockStatus = useWakeLockStatus((s) => s.setStatus);
  useEffect(() => { setWakeLockStatus(wakeLockStatus); }, [wakeLockStatus, setWakeLockStatus]);
  const mobileToolbarRef = useRef<MobileToolbarHandle>(null);
  // Messages is a conversation, so its composer bar shows on every device; the
  // terminal keeps it for touch only, where there is no hardware keyboard.
  const composerBarVisible = needsTouchControls || activeViewMode === "messages";
  const composerBarVisibleRef = useRef(composerBarVisible);
  composerBarVisibleRef.current = composerBarVisible;
  // The playback pill floats over the pane's foot, where an open reader keeps
  // its footer (hidden while a phone keyboard is up).
  const activeReaderOpen = useMessagesViewStore((state) => workspace.activePane != null && state.readers[workspace.activePane] != null);
  const keyboardOpen = useWorkspaceStore((state) => state.keyboardOpen);
  const liftPillOverReader = activeViewMode === "messages" && activeReaderOpen && !(needsTouchControls && keyboardOpen);

  // Single shared per-session draft: the collapsed toolbar input and the
  // full-screen composer read/write ONE value that cannot diverge.
  const composerDraft = useComposerDraft(workspace.activePane);
  const composerAttachments = useComposerAttachments();
  const [composerOpen, setComposerOpen] = useState(false);
  // Viewport coords for the toolbar's attach source menu (null = closed).
  const [toolbarAttachPosition, setToolbarAttachPosition] = useState<{ x: number; y: number } | null>(null);
  const [archiveDrawerOpen, setArchiveDrawerOpen] = useState(false);
  const [archivePreferOrphans, setArchivePreferOrphans] = useState(false);
  const [archiveInitialSessionId, setArchiveInitialSessionId] = useState<string | null>(null);
  const openCrashArchive = useCallback(() => {
    setArchiveInitialSessionId(null);
    setArchivePreferOrphans(true);
    setArchiveDrawerOpen(true);
  }, []);
  const closeArchiveDrawer = useCallback(() => {
    setArchiveDrawerOpen(false);
    setArchivePreferOrphans(false);
    setArchiveInitialSessionId(null);
  }, []);
  // Approvals inbox. A light always-on poll keeps the pending count (the badge
  // and mobile banner source) honest even while the drawer is closed. A deep
  // link recorded at boot opens the drawer and selects its decision.
  const [approvalsOpen, setApprovalsOpen] = useState(false);
  useApprovalsBadgePoll(true);
  const approvalsPendingCount = useApprovalsStore((state) => state.pendingCount);
  const approvalsShouldOpen = useApprovalsStore((state) => state.shouldOpenDrawer);
  const openApprovals = useCallback(() => { setApprovalsOpen(true); }, []);
  const closeApprovals = useCallback(() => { setApprovalsOpen(false); }, []);
  // Honor a deep-link intent: open the drawer (the drawer itself selects the
  // decision and clears the intent — the deferred-intent discipline).
  useEffect(() => { if (approvalsShouldOpen) setApprovalsOpen(true); }, [approvalsShouldOpen]);
  const openComposer = useCallback(() => { setComposerOpen(true); }, []);
  const closeComposer = useCallback(() => { setComposerOpen(false); }, []);
  // Desktop keyboard shortcut (Ctrl/Cmd+Shift+K) opens the composer.
  useComposerHotkey(openComposer);
  useWindowKeyDown(true, useCallback((event: KeyboardEvent) => {
    if ((event.ctrlKey || event.metaKey) && event.shiftKey && event.key.toLocaleLowerCase() === "h") {
      event.preventDefault();
      setArchiveDrawerOpen(true);
    }
  }, []));

  const stageMessageInComposer = useCallback((text: string) => {
    const target = composerDraft.getSessionId();
    if (!target || target !== useWorkspaceStore.getState().activePane) return;
    composerDraft.appendAtCaret(text);
    // With the bar on screen the text waits there and the operator keeps
    // reading; focusing it inside the tap is what raises a phone's keyboard.
    if (composerBarVisibleRef.current) mobileToolbarRef.current?.focusInput();
    else setComposerOpen(true);
  }, [composerDraft]);

  const sendArchivedMessageToComposer = useCallback((text: string) => {
    stageMessageInComposer(text);
    setArchiveDrawerOpen(false);
  }, [stageMessageInComposer]);

  /**
   * Re-runs the reconciliation when a launch intent is registered.
   *
   * The launch intents below are recorded AFTER the create request resolves, but the
   * pane can arrive before that: the server emits session.created onto the SSE
   * stream before it writes the create response, so this client regularly
   * merges its own brand-new session through the external-session path first.
   * When that happened the pane was added un-activated and un-grouped, and the
   * intents — only ever read at the moment a pane was added — were stranded
   * with nothing left to apply them. That is the whole of "it started the
   * session but left me on the old tab", and it is a race, so it happened on
   * some launches and not others.
   *
   * Bumping this tick makes the intent itself a reason to reconcile, so the
   * pane and its intent meet whichever of the two arrives second.
   */
  const [pendingIntentTick, setPendingIntentTick] = useState(0);
  const markPendingIntents = useCallback(() => { setPendingIntentTick((tick) => tick + 1); }, []);

  const handleCreatedSession = useCallback((sessionId: string) => {
    pendingActivePaneRef.current = sessionId;
    markPendingIntents();
    void getSession(sessionId).then((session) => {
      mergeExternalSession(session, true);
    }).catch((cause: unknown) => {
      // The session.created event is the authoritative fallback. Keeping the
      // pending target makes that later merge focus the reopened pane.
      logActionFailure("sessions.created.load_session", cause, { session_id: sessionId });
    });
  }, [markPendingIntents, mergeExternalSession]);
  const handleArchiveReopened = useCallback((result: RecoverResult) => { handleCreatedSession(result.new_session_id); }, [handleCreatedSession]);

  const [launcherOpen, setLauncherOpen] = useState(false);
  const [launcherInitialTarget, setLauncherInitialTarget] = useState<TerminalTarget>();
  const [machineDrawer, setMachineDrawer] = useState<{ desktopMachineId?: string }>();
  const machineDrawerReturnFocus = useRef<HTMLElement | null>(null);
  const [mobileSidebarOpen, setMobileSidebarOpen] = useState(false);
  const [browserSidebarCollapsed, setBrowserSidebarCollapsed] = useState(false);
  const [browserWorkspaceEntry, setBrowserWorkspaceEntry] = useState<{ sessionID?: string }>();
  const browserWorkspaceActive = Boolean(browserWorkspaceEntry);
  const browserUnderlayStyle = browserWorkspaceActive ? { visibility: "hidden" as const, opacity: 0 } : undefined;
  const maskBrowserUnderlay = useCallback((node: HTMLDivElement | null) => {
    if (node) node.inert = browserWorkspaceActive;
  }, [browserWorkspaceActive]);
  const mobileSidebarToggle = useRef<HTMLButtonElement>(null);
  const browserWorkspaceOpener = useRef<HTMLElement | null>(null);
  const openConversationBrowser = useCallback((sessionID?: string, opener?: HTMLElement) => {
    const active = document.activeElement;
    browserWorkspaceOpener.current = mobileSidebarOpen
      ? mobileSidebarToggle.current
      : opener ?? (active instanceof HTMLElement ? active : null);
    setMobileSidebarOpen(false);
    setBrowserWorkspaceEntry({ sessionID });
  }, [mobileSidebarOpen]);
  const openBrowserWorkspace = useCallback(() => { openConversationBrowser(); }, [openConversationBrowser]);
  const closeBrowserWorkspace = useCallback(() => { setBrowserWorkspaceEntry(undefined); }, []);
  useEffect(() => {
    if (browserWorkspaceActive) return;
    const opener = browserWorkspaceOpener.current;
    if (!opener) return;
    // Restoring focus while the workspace is still hidden leaves it on BODY.
    const deadline = performance.now() + 1_000;
    let frame: number;
    const restore = () => {
      if (opener.isConnected && document.activeElement === document.body) {
        const visible = typeof opener.checkVisibility === "function"
          ? opener.checkVisibility({ checkVisibilityCSS: true })
          : window.getComputedStyle(opener).visibility !== "hidden";
        if (visible) {
          opener.focus({ preventScroll: true });
        }
        if (document.activeElement === document.body && performance.now() < deadline) {
          frame = requestAnimationFrame(restore);
          return;
        }
      }
      browserWorkspaceOpener.current = null;
    };
    frame = requestAnimationFrame(restore);
    return () => { cancelAnimationFrame(frame); };
  }, [browserWorkspaceActive]);
  const [lastVisitedBySession, setLastVisitedBySession] = useState<Record<string, string>>({});

  // Fetch session defaults on mount AND each time the launcher opens so
  // the dropdown shows the correct server default immediately.
  const [defaultBackend, setDefaultBackend] = useState<BackendID>("standard");
  const [defaultPolicy, setDefaultPolicy] = useState<ExpirationPolicy>();
  const fetchDefaults = useCallback(() => {
    getSessionDefaults().then((d) => {
      if (d.default_backend) setDefaultBackend(d.default_backend as BackendID);
      setDefaultPolicy(d.default_policy);
    }).catch((cause: unknown) => {
      logActionFailure("sessions.defaults.load", cause);
    });
  }, []);
  // Fetch on mount to avoid the "standard" initial state persisting.
  useEffect(() => { fetchDefaults(); }, [fetchDefaults]);
  // Re-fetch when launcher opens so Settings changes are reflected.
  useEffect(() => {
    if (launcherOpen) fetchDefaults();
  }, [launcherOpen, fetchDefaults]);
  // The launch intents. Registered after a create resolves and applied by the
  // reconciliation effect; markPendingIntents (above) is what makes a late
  // registration reach a pane that already landed.
  const pendingActivePaneRef = useRef<string | null>(null);
  const pendingGroupBySessionRef = useRef<Map<string, string>>(new Map());
  // The launcher's destination lives in STATE, not a ref. As a ref it could
  // never reach the dialog, which is why the dialog could not state where the
  // session it was about to create would go.
  const [launcherGroupId, setLauncherGroupId] = useState<string | null>(null);
  // handleLaunch is a stable callback, so it cannot read launcherGroupId
  // directly without going stale. The ref mirrors the state for that one read.
  const launcherGroupRef = useRef<string | null>(null);
  useEffect(() => { launcherGroupRef.current = launcherGroupId; }, [launcherGroupId]);
  const [pendingDelete, setPendingDelete] = useState<string | null>(null);
  const [pendingDeleteFailure, setPendingDeleteFailure] = useState<ErrorInfo | null>(null);
  const [archiveUndo, setArchiveUndo] = useState<{
    sessionId: string;
    pane: PaneMetadata;
    index: number;
  } | null>(null);
  const [archiveUndoPending, setArchiveUndoPending] = useState(false);
  const [actionFailureNotice, setActionFailureNotice] = useState<ActionFailureNotice | null>(null);
  const exitedSessionsRef = useRef<Set<string>>(new Set());

  useEffect(() => {
    const receiveFailure = (event: Event) => {
      setActionFailureNotice((event as CustomEvent<ActionFailureNotice>).detail);
    };
    window.addEventListener(ACTION_FAILURE_NOTICE_EVENT, receiveFailure);
    return () => { window.removeEventListener(ACTION_FAILURE_NOTICE_EVENT, receiveFailure); };
  }, []);

  const activatePane = useCallback((sessionId: string) => {
    const messages = useMessagesViewStore.getState();
    if (messages.attentionTarget && messages.attentionTarget.sessionId !== sessionId) messages.setAttentionTarget(null);
    // Activation clears a manual unread flag — but only on a real transition,
    // so flagging the session you are looking at survives until you leave and
    // come back. See the store's setActivePane.
    const clearedUnread = setActiveWorkspacePane(sessionId);
    syncActivePane(workspacePanes.map((pane) => pane.sessionId), sessionId);
    if (clearedUnread) syncPaneUpdate(sessionId, { manually_unread: false });
  }, [setActiveWorkspacePane, syncActivePane, syncPaneUpdate, workspacePanes]);
  const openAttentionSession = useCallback((sessionId: string, intent?: "prompt") => {
    const pane = useWorkspaceStore.getState().panes.find((item) => item.sessionId === sessionId);
    if (!pane) return;
    const messages = useMessagesViewStore.getState();
    const reply = pane.supportsMessagesView && intent !== "prompt" ? getFirstUnreadReply(useConversationStore.getState().sessions[sessionId]) : undefined;
    messages.setAttentionTarget(pane.supportsMessagesView && intent === "prompt" ? { sessionId, kind: "prompt" }
      : reply ? { sessionId, kind: "reply", eventId: reply.id, sequence: reply.sequence } : null);
    if (pane.supportsMessagesView) {
      if ((intent === "prompt" || reply || getSessionUnreadCount(useConversationStore.getState(), sessionId) > 0) && messages.readers[sessionId]) messages.setReader(sessionId, null);
      setConversationViewMode(sessionId, "messages");
    }
    activatePane(sessionId);
  }, [activatePane, setConversationViewMode]);
  const activateSidebarPane = useCallback((sessionId: string) => {
    const pane = workspacePanes.find((item) => item.sessionId === sessionId);
    if (pane?.supportsMessagesView && getSessionUnreadCount(useConversationStore.getState(), sessionId) > 0) {
      openAttentionSession(sessionId);
      return;
    }
    activatePane(sessionId);
  }, [activatePane, openAttentionSession, workspacePanes]);

  const isTabLikeMode = isTabLikeDisplayMode(workspace.displayMode);

  const [filePreviewFocus, setFilePreviewFocus] = useState(false);
  const filePreviewRequest = useFilePreviewStore((state) => state.request);
  const filePreviewWidth = useFilePreviewStore((state) => state.width);
  const setFilePreviewRequest = useFilePreviewStore((state) => state.setRequest);
  const setFilePreviewWidth = useFilePreviewStore((state) => state.setWidth);
  const clearFilePreview = useFilePreviewStore((state) => state.clear);
  const filePreviewRecent = useFilePreviewStore((state) => state.recent);
  const [runScriptRequest, setRunScriptRequest] = useState<{ sessionId: string; path: string; text: string } | null>(null);
  const [runCommandRequest, setRunCommandRequest] = useState<{ sessionId: string; command: string; workingDir: string } | null>(null);
  const filePreviewAreaRef = useRef<HTMLDivElement | null>(null);
  const openFilePreview = useCallback((sessionId: string, path: string, source: PreviewSourceContext) => {
    activatePane(sessionId);
    setFilePreviewFocus(false);
    setFilePreviewRequest({ sessionId, path, source });
  }, [activatePane, setFilePreviewRequest]);
  const openDeepLinkedFile = useCallback((sessionId: string, path: string) => {
    openFilePreview(sessionId, path, "message_link");
  }, [openFilePreview]);
  const openRecentFile = useCallback((sessionId: string, path: string) => {
    openFilePreview(sessionId, path, "message_link");
  }, [openFilePreview]);
  const filePreviewDeepLink = useFilePreviewDeepLink({
    hydrated: isHydrated,
    activeSessionId: workspace.activePane,
    hasActiveSession: Boolean(workspace.activePane && workspacePanes.some((pane) => pane.sessionId === workspace.activePane)),
    open: openDeepLinkedFile,
  });

  useEffect(() => {
    // Only a non-empty list is evidence a pane is really gone.
    if (!isHydrated || !filePreviewRequest || workspacePanes.length === 0) return;
    if (!workspacePanes.some((pane) => pane.sessionId === filePreviewRequest.sessionId)) {
      clearFilePreview();
      setFilePreviewFocus(false);
    }
  }, [filePreviewRequest, isHydrated, workspacePanes, clearFilePreview]);
  // No preview means no focus mode; otherwise closing the owning session while
  // in focus mode leaves the workspace invisible with nothing to restore it.
  useEffect(() => {
    if (!filePreviewRequest) setFilePreviewFocus(false);
  }, [filePreviewRequest]);
  const closeFilePreview = useCallback(() => {
    clearFilePreview();
    setFilePreviewFocus(false);
  }, [clearFilePreview]);
  const openRunScript = useCallback((sessionId: string, path: string, text: string) => {
    setRunScriptRequest({ sessionId, path, text });
  }, []);
  const runScript = useCallback(async (command: string, workingDir: string) => {
    if (!runScriptRequest) return;
    const session = await launchSession({ command, workingDir, ephemeral: true });
    if (session) {
      pendingActivePaneRef.current = session.id;
      setRunScriptRequest(null);
      markPendingIntents();
    }
  }, [launchSession, markPendingIntents, runScriptRequest]);
  const openRunCommand = useCallback((sessionId: string, command: string) => {
    setRunCommandRequest({ sessionId, command, workingDir: "." });
    void resolveSessionPath(sessionId, ".").then((resolvedPath) => {
      if (!resolvedPath) return;
      setRunCommandRequest((current) => (
        current && current.sessionId === sessionId && current.command === command && current.workingDir === "."
          ? { ...current, workingDir: resolvedPath }
          : current
      ));
    }).catch((cause: unknown) => {
      logActionFailure("sessions.command.resolve_path", cause, { session_id: sessionId });
    });
  }, []);
  const runCommand = useCallback(async (command: string, workingDir: string) => {
    if (!runCommandRequest) return;
    const session = await launchSession({ command, workingDir, ephemeral: true });
    if (session) {
      pendingActivePaneRef.current = session.id;
      setRunCommandRequest(null);
      markPendingIntents();
    }
  }, [launchSession, markPendingIntents, runCommandRequest]);
  const promoteScratchRun = useCallback((sessionId: string) => {
    try { sessionStorage.removeItem(`web-console:scratch:${sessionId}`); } catch { /* storage is optional */ }
    setWorkspacePaneEphemeral(sessionId, false);
  }, [setWorkspacePaneEphemeral]);
  // Adaptive app-chrome: tell the imperative chrome controller which pane owns
  // the chrome (the focused pane in single-focus modes), whether tinting is
  // active, and the owner's configured theme background (the detection
  // fallback). The per-pane detector feeds detected colors straight to the
  // controller; this effect only carries the low-frequency config, so it never
  // re-renders on color changes. See lib/chromeTheme.ts.
  const activeChromeThemeId = workspace.panes.find(
    (p) => p.sessionId === workspace.activePane,
  )?.themeId;
  useEffect(() => {
    const enabled = workspace.adaptiveChrome && isTabLikeMode && !!workspace.activePane;
    const fallbackColor = enabled
      ? (TERMINAL_THEMES[activeChromeThemeId ?? DEFAULT_THEME_ID]?.colors.background
        ?? TERMINAL_THEMES[DEFAULT_THEME_ID]?.colors.background
        ?? null)
      : null;
    chromeTheme.setConfig({
      enabled,
      ownerSessionId: enabled ? workspace.activePane : null,
      fallbackColor,
    });
  }, [workspace.adaptiveChrome, isTabLikeMode, workspace.activePane, activeChromeThemeId]);

  // --- Mobile single-column layout ---
  const [isMobile, setIsMobile] = useState(
    () => typeof window !== "undefined" && window.innerWidth < 768,
  );
  const [viewportWidth, setViewportWidth] = useState(
    () => typeof window !== "undefined" ? window.innerWidth : 1280,
  );
  const [filePreviewAreaWidth, setFilePreviewAreaWidth] = useState(0);
  useEffect(() => {
    const onResize = () => { setIsMobile(window.innerWidth < 768); setViewportWidth(window.innerWidth); };
    window.addEventListener("resize", onResize);
    return () => { window.removeEventListener("resize", onResize); };
  }, []);
  useEffect(() => {
    const element = filePreviewAreaRef.current;
    if (!element) return;
    const update = () => { setFilePreviewAreaWidth(element.clientWidth); };
    update();
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(update);
    observer.observe(element);
    return () => { observer.disconnect(); };
  }, [isTabLikeMode, workspace.displayMode]);
  const availableFilePreviewWidth = filePreviewAreaWidth > 0 ? filePreviewAreaWidth : viewportWidth;
  const effectiveFilePreviewWidth = fitFilePreviewWidth(filePreviewWidth, availableFilePreviewWidth);
  const maxFilePreviewWidth = Math.min(
    FILE_PREVIEW_MAX_WIDTH,
    Math.max(ARTIFACT_VIEWER_MIN_WIDTH, availableFilePreviewWidth - ARTIFACT_WORKSPACE_MIN_WIDTH),
  );


  // --- Pane drag-and-drop reordering ---
  const [activeArrangeDrag, setActiveArrangeDrag] =
    useState<ActiveArrangeDrag | null>(null);

  const startArrangeDrag = useCallback(
    (paneId: string, e: ReactPointerEvent) => {
      const idx = workspacePanes.findIndex((p) => p.sessionId === paneId);
      if (idx === -1) return;
      e.preventDefault();
      e.stopPropagation();
      (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
      setActiveArrangeDrag({ paneId, dropIndex: idx });
    },
    [workspacePanes],
  );

  useEffect(() => {
    if (activeArrangeDrag === null) return;

    const handleMove = (e: PointerEvent) => {
      const el = document.elementFromPoint(e.clientX, e.clientY);
      const paneEl = el?.closest("[data-pane-index]");
      if (paneEl) {
        const idx = Number(paneEl.getAttribute("data-pane-index"));
        if (Number.isFinite(idx)) {
          setActiveArrangeDrag((prev) =>
            prev ? { ...prev, dropIndex: idx } : null,
          );
        }
      }
    };

    const handleUp = () => {
      setActiveArrangeDrag((prev) => {
        if (prev) {
          workspace.movePaneToIndex(prev.paneId, prev.dropIndex);
          // Grid arrange-drag used to mutate the local order and never persist
          // it, so a rearranged grid reverted on reload while every other
          // reorder surface stuck.
          syncPaneMove(prev.paneId);
        }
        return null;
      });
    };

    window.addEventListener("pointermove", handleMove);
    window.addEventListener("pointerup", handleUp);
    window.addEventListener("pointercancel", handleUp);
    return () => {
      window.removeEventListener("pointermove", handleMove);
      window.removeEventListener("pointerup", handleUp);
      window.removeEventListener("pointercancel", handleUp);
    };
  }, [activeArrangeDrag, syncPaneMove, workspace]);

  // Reconcile session manager panes with workspace store.
  // Only remove stale store panes after session hydration completes —
  // otherwise the initial empty sessionPanes would nuke persisted metadata.
  useEffect(() => {
    const sessionIds = new Set(sessionPanes.map((p) => p.session.id));
    const storeIds = new Set(workspacePanes.map((p) => p.sessionId));

    // Add new sessions to store (auto-activate if user just created it)
    for (const sp of sessionPanes) {
      if (!storeIds.has(sp.session.id)) {
        const shouldActivate = pendingActivePaneRef.current === sp.session.id;
        if (shouldActivate) pendingActivePaneRef.current = null;
        const pendingGroupId = pendingGroupBySessionRef.current.get(sp.session.id) ?? null;
        if (pendingGroupId) pendingGroupBySessionRef.current.delete(sp.session.id);
        addWorkspacePane(sp.session.id, sp.session.shell, shouldActivate, sp.supportsMessagesView, sp.ephemeral);
        if (pendingGroupId) {
          setWorkspacePaneGroup(sp.session.id, pendingGroupId);
        }
        // Persist new pane metadata (including supportsMessagesView) to the
        // backend. Read the color and position back out of the store rather
        // than assuming the defaults: joining a group seeds the color from
        // the group, and the pane's index is its sort_order.
        //
        // sort_order is load-bearing. Omitting it left every new pane at the
        // server's zero value, so on the next reload it sorted to the TOP of
        // the list (the query is `ORDER BY sort_order, created_at`) — landing
        // inside whichever group happened to be up there and splitting it.
        const { panes: afterAdd, activePane: activeAfterAdd } = useWorkspaceStore.getState();
        const created = afterAdd.find((pane) => pane.sessionId === sp.session.id);
        syncPaneUpdate(sp.session.id, {
          name: sp.session.shell.split("/").pop() ?? "terminal",
          header_color: created?.headerColor ?? workspace.defaultHeaderColor,
          theme_id: workspace.defaultThemeId,
          font_size: workspace.defaultFontSize,
          sort_order: Math.max(0, afterAdd.findIndex((pane) => pane.sessionId === sp.session.id)),
          supports_messages_view: sp.supportsMessagesView,
          ...(pendingGroupId ? { group_id: pendingGroupId } : {}),
        });
        if (pendingGroupId) {
          syncPaneOrder(afterAdd.map((pane) => pane.sessionId), activeAfterAdd);
        }

        // A role that was just started now has its session. Attaching here
        // rather than at launch time is what makes the role running only once
        // the process actually exists.
        const pendingRoleId = pendingRoleBySessionRef.current.get(sp.session.id);
        if (pendingRoleId) {
          pendingRoleBySessionRef.current.delete(sp.session.id);
          void setRoleSession(pendingRoleId, sp.session.id).catch(() => {});
        }

        // Deliver any handoff text held for this session. The terminal is
        // still mounting, so this goes through the same pending-input queue
        // the operator can see, discard, and flush — never dropped silently.
        pendingHandoffBySessionRef.current.flush(
          sp.session.id,
          (pendingText) => submitToActiveTerminal(pendingText, "bulk_text", sp.session.id),
        );
      } else {
        // The pane arrived before its launch intent did (see
        // pendingIntentTick). Everything the add path does with an intent is
        // done here too, against the pane that is already in the store.
        if (pendingActivePaneRef.current === sp.session.id) {
          pendingActivePaneRef.current = null;
          activatePane(sp.session.id);
        }
        const lateGroupId = pendingGroupBySessionRef.current.get(sp.session.id) ?? null;
        if (lateGroupId) {
          pendingGroupBySessionRef.current.delete(sp.session.id);
          setWorkspacePaneGroup(sp.session.id, lateGroupId);
          const { panes: afterGroup, activePane: activeAfterGroup } = useWorkspaceStore.getState();
          syncPaneUpdate(sp.session.id, { group_id: lateGroupId });
          syncPaneOrder(afterGroup.map((pane) => pane.sessionId), activeAfterGroup);
        }
        const lateRoleId = pendingRoleBySessionRef.current.get(sp.session.id);
        if (lateRoleId) {
          pendingRoleBySessionRef.current.delete(sp.session.id);
          void setRoleSession(lateRoleId, sp.session.id).catch(() => {});
        }
        pendingHandoffBySessionRef.current.flush(
          sp.session.id,
          (pendingText) => submitToActiveTerminal(pendingText, "bulk_text", sp.session.id),
        );
      }
    }
    // Remove deleted sessions from store (only after hydration)
    if (isHydrated) {
      for (const sid of storeIds) {
        if (!sessionIds.has(sid)) {
          pendingHandoffBySessionRef.current.removeSession(sid);
          // Remember the group BEFORE the pane goes, so the auto-close check
          // below knows which group to reconsider. Reading it afterwards
          // would always find nothing.
          const departingGroupId = workspacePanes.find((p) => p.sessionId === sid)?.groupId ?? null;
          removeWorkspacePane(sid);
          // A role pointing at a session that no longer exists would be a
          // handoff target aimed at nothing, so it returns to waiting.
          const orphaned = useWorkspaceStore.getState().roles.find((r) => r.sessionId === sid);
          if (orphaned) void setRoleSession(orphaned.id, null).catch(() => {});
          // Scoped to the one group the pane left: a scan across every group
          // would cost on every session change.
          closeGroupIfFinished(departingGroupId);
        }
      }
    }
  }, [
    activatePane,
    addWorkspacePane,
    setWorkspacePaneGroup,
    isHydrated,
    pendingIntentTick,
    removeWorkspacePane,
    sessionPanes,
    syncPaneOrder,
    syncPaneUpdate,
    setRoleSession,
    submitToActiveTerminal,
    closeGroupIfFinished,
    workspace.defaultFontSize,
    workspace.defaultHeaderColor,
    workspace.defaultThemeId,
    workspacePanes,
  ]);

  // Auto-set active pane if none is set or the persisted value is stale
  useEffect(() => {
    if (workspacePanes.length === 0) return;
    const activePaneExists = workspace.activePane !== null && workspacePanes.some((p) => p.sessionId === workspace.activePane);
    if (!activePaneExists) {
      const lastPane = workspacePanes[workspacePanes.length - 1];
      if (lastPane) activatePane(lastPane.sessionId);
    }
  }, [workspace.activePane, workspacePanes, activatePane]);

  // ---------------------------------------------------------------------
  // Roles and handoffs
  // ---------------------------------------------------------------------

  const [handoffState, setHandoffState] = useState<{
    sourceSessionId: string;
    sourceLabel: string;
    payload: string;
    initialSelection?: string[];
  } | null>(null);
  const [roleMenu, setRoleMenu] = useState<{ role: RoleMeta; position: { x: number; y: number } } | null>(null);
  const [roleEditor, setRoleEditor] = useState<{ role: RoleMeta; field: "label" | "incomingPrompt"; value: string } | null>(null);

  /** Start a waiting role's command, and remember which role to attach. */
  const handleStartRole = useCallback(async (role: RoleMeta): Promise<string | null> => {
    const session = await launchSession({
      command: role.command || undefined,
      workingDir: role.workingDir || undefined,
      backend: role.backend ? (role.backend as BackendID) : undefined,
      target: role.targetId ? availableTargets.find((candidate) => candidate.id === role.targetId) : undefined,
    });
    if (!session) return null;
    pendingActivePaneRef.current = session.id;
    // The role's group is the pane's group: a started role stays where it was.
    pendingGroupBySessionRef.current.set(session.id, role.groupId);
    pendingRoleBySessionRef.current.set(session.id, role.id);
    markPendingIntents();
    return session.id;
  }, [availableTargets, launchSession, markPendingIntents]);

  const openHandoff = useCallback((sourceSessionId: string, payload: string, initialSelection?: string[]) => {
    const pane = useWorkspaceStore.getState().panes.find((p) => p.sessionId === sourceSessionId);
    setHandoffState({
      sourceSessionId,
      sourceLabel: pane?.name ?? sourceSessionId,
      payload,
      initialSelection,
    });
  }, []);

  useEffect(() => {
    if (!handoffRequest) return;
    openHandoff(handoffRequest.sourceSessionId, handoffRequest.payload);
    consumeHandoffRequest(handoffRequest.id);
  }, [consumeHandoffRequest, handoffRequest, openHandoff]);

  /**
   * Deliver a handoff.
   *
   * Every seam this needs already exists: submitToActiveTerminal reaches a
   * named pane, launchSession creates the process, and the pending map carries
   * text a not-yet-mounted terminal cannot take. Nothing here polls for
   * readiness, and nothing here knows what a payload is.
   */
  const runHandoff = useCallback(
    (targets: readonly HandoffTarget[], textFor: (target: HandoffTarget) => string) =>
      sendHandoff(targets, textFor, {
        submit: (data, intent, targetId) => submitToActiveTerminal(data, intent, targetId),
        launch: async (options) => {
          const session = await launchSession({
            command: options.command,
            workingDir: options.workingDir,
            backend: options.backend ? (options.backend as BackendID) : undefined,
            target: options.targetId ? availableTargets.find((c) => c.id === options.targetId) : undefined,
          });
          if (!session) return null;
          if (options.groupId) pendingGroupBySessionRef.current.set(session.id, options.groupId);
          markPendingIntents();
          return session.id;
        },
        queueForSession: (sessionId, text) => {
          // If a terminal is already mounted, hand it over now; otherwise the
          // reconcile effect delivers it the moment the pane appears.
          const immediate = submitToActiveTerminal(text, "bulk_text", sessionId);
          if (immediate.status === "rejected") {
            pendingHandoffBySessionRef.current.enqueue(sessionId, text);
            markPendingIntents();
          }
        },
        attachRole: (roleId, sessionId) => {
          pendingRoleBySessionRef.current.set(sessionId, roleId);
          markPendingIntents();
        },
      }),
    [availableTargets, launchSession, markPendingIntents, submitToActiveTerminal],
  );

  // Creating a group from inside the launcher is server-first, like every
  // other group creation: the backend mints the id and the dialog adopts it.
  const createLauncherGroup = useCallback(async (name: string): Promise<string | null> => {
    try {
      const group = await createNamedGroup(name);
      return group.id;
    } catch {
      return null;
    }
  }, [createNamedGroup]);

  // What a new session will actually look like. The reconcile effect applies
  // these after the session exists; naming them here is what removes the
  // surprise.
  const launcherAppearance = useMemo(() => ({
    headerColor: workspace.defaultHeaderColor,
    themeId: workspace.defaultThemeId,
    fontSize: workspace.defaultFontSize,
  }), [workspace.defaultFontSize, workspace.defaultHeaderColor, workspace.defaultThemeId]);

  const startRoleFromSurface = useCallback((role: RoleMeta) => {
    void handleStartRole(role);
  }, [handleStartRole]);

  const handoffToRole = useCallback((role: RoleMeta) => {
    // Hand off FROM the group's active session TO this role. Falling back to
    // any member keeps the control working when the active pane is elsewhere.
    const { panes, activePane } = useWorkspaceStore.getState();
    const source = panes.find((p) => p.sessionId === activePane && p.groupId === role.groupId)
      ?? panes.find((p) => p.groupId === role.groupId);
    if (!source) return;
    openHandoff(source.sessionId, "", [role.id]);
  }, [openHandoff]);

  const openRoleMenu = useCallback((role: RoleMeta, position: { x: number; y: number }) => {
    setRoleMenu({ role, position });
  }, []);

  /**
   * Create a group, its roles, and its eager sessions in one action.
   *
   * The launches are SEQUENCED, not fired together. launchSession guards
   * against concurrent creation with an in-flight flag and returns null on the
   * second overlapping call, so a template with three eager roles would
   * silently start one. Awaiting each in turn is the whole fix, and it is why
   * this cannot be a Promise.all.
   */
  const createGroupFromRoles = useCallback(async (request: GroupCreationRequest) => {
    try {
      const group = await createNamedGroup(request.name);
      if (request.color) {
        updateWorkspaceGroup(group.id, { color: request.color });
        syncUpdateGroup(group.id);
      }

      // Roles are created before anything starts, so a failure part-way
      // through leaves a group the operator can see and finish by hand
      // rather than a half-started set of processes with no home.
      const created: RoleMeta[] = [];
      for (const [index, role] of request.roles.entries()) {
        created.push(await createRole({
          groupId: group.id,
          label: role.label || `Role ${String(index + 1)}`,
          command: role.command,
          workingDir: role.working_dir,
          incomingPrompt: role.incoming_prompt,
          backend: role.backend,
          targetId: role.target_id,
        }));
      }

      // Only eager roles cost a process.
      for (const [index, role] of request.roles.entries()) {
        if (role.start_mode !== "eager") continue;
        const meta = created[index];
        if (!meta) throw new Error("Created group role is missing");
        await handleStartRole(meta);
      }

      // The counter moves only after the group actually exists, so a failed
      // create does not inflate how often a template looks used.
      if (request.templateId) {
        let templates: GroupTemplateDTO[] = [];
        try {
          templates = await queryClient.fetchQuery(GROUP_TEMPLATES_QUERY);
        } catch {
          // The query cache already records the list failure. Usage counts are
          // ancillary, so a committed group remains a success.
        }
        const template = templates.find((tpl) => tpl.id === request.templateId);
        if (template) {
          try {
            const updated = await upsertGroupTemplate({
              id: template.id,
              name: template.name,
              color: template.color,
              roles: template.roles,
              use_count: template.use_count + 1,
            });
            queryClient.setQueryData(GROUP_TEMPLATES_QUERY_KEY, (current: typeof templates | undefined) =>
              current?.map((item) => item.id === updated.id ? updated : item),
            );
          } catch (error) {
            logActionFailure("workspace.group_templates.increment_use_count", error, { template_id: request.templateId });
          }
        }
      }

      setLauncherOpen(false);
    } catch {
      // Group, role, and session actions report failures at their owning boundary.
    }
  }, [createNamedGroup, createRole, handleStartRole, queryClient, syncUpdateGroup, updateWorkspaceGroup]);

  const openLauncher = useCallback(() => { setLauncherInitialTarget(undefined); setLauncherOpen(true); }, []);
  const openLauncherForMachine = useCallback((machine: { target: TerminalTarget }) => {
    setMachineDrawer(undefined);
    setLauncherInitialTarget(machine.target);
    setLauncherOpen(true);
  }, []);
  // Opening machines from the launcher replaces it rather than stacking two
  // overlays: one surface on screen at a time.
  const openMachines = useCallback(() => {
    setLauncherOpen(false);
    machineDrawerReturnFocus.current = null;
    setMachineDrawer({});
  }, []);
  /**
   * Hand the launcher off to the settings surface that OWNS the list it is
   * rendering. The launcher shows agents and templates; neither is editable
   * there, and leaving the operator to find the right settings tab is the
   * kind of gap that makes a dialog feel unfinished.
   */
  const openSettingsTab = useCallback((tab: string) => {
    setLauncherOpen(false);
    const state = useWorkspaceStore.getState();
    state.setSettingsInitialTab(tab);
    state.setSettingsModalOpen(true);
  }, []);
  const openShortcutSettings = useCallback(() => { openSettingsTab("shortcuts"); }, [openSettingsTab]);
  const openTemplateSettings = useCallback(() => { openSettingsTab("templates"); }, [openSettingsTab]);
  const closeLauncher = useCallback(() => {
    setLauncherGroupId(null);
    setLauncherInitialTarget(undefined);
    setLauncherOpen(false);
  }, []);

  const handleLaunch = useCallback(
    async (opts?: LaunchOptions, retryKey?: string) => {
      const idempotencyKey = retryKey ?? newSessionIdempotencyKey();
      lastLaunchOptionsRef.current = { options: opts, idempotencyKey };
      try {
        const session = await launchSession({ ...opts, idempotencyKey });
        if (session) {
          setLauncherOpen(false);
          // Mark session for auto-activation. The reconciliation effect
          // will add the pane and activate it atomically in a single
          // zustand set(), avoiding cross-system state races.
          pendingActivePaneRef.current = session.id;
          // Read the destination from the ref mirror rather than the state,
          // because this callback may be holding a render-old closure and the
          // operator can change the destination inside the dialog.
          const pendingGroupId = launcherGroupRef.current;
          if (pendingGroupId) {
            pendingGroupBySessionRef.current.set(session.id, pendingGroupId);
          }
          markPendingIntents();
          setLauncherGroupId(null);
        } else {
          setLauncherGroupId(null);
        }
      } catch (error) {
        setLauncherGroupId(null);
        throw error;
      }
    },
    [launchSession, markPendingIntents],
  );

  const handleNewSessionInGroup = useCallback((groupId: string) => {
    setLauncherGroupId(groupId);
    setMobileSidebarOpen(false);
    setLauncherOpen(true);
  }, []);

  const handleRetry = useCallback(() => {
    const pending = lastLaunchOptionsRef.current;
    clearError();
    if (pending) void handleLaunch(pending.options, pending.idempotencyKey);
  }, [clearError, handleLaunch]);

  // Stable callback for the (memoized) TabBar so a conversation event landing
  // in the store doesn't re-render the whole tab strip via an inline arrow.
  const handleNewTerminal = useCallback(() => { void handleLaunch(); }, [handleLaunch]);

  const releaseWorkspacePane = useCallback(
    (sessionId: string) => {
      removeWorkspacePane(sessionId);
      clearConversationSession(sessionId);
      useMessagesViewStore.getState().forget(sessionId);
      exitedSessionsRef.current.delete(sessionId);
      try { localStorage.removeItem(`wc-mobile-draft-${sessionId}`); } catch { /* ignore */ }
    },
    [clearConversationSession, removeWorkspacePane],
  );

  // The session the last close attempt was refused for, so the banner's Retry
  // aims at that session rather than at whatever is focused when it is pressed.
  const lastCloseTargetRef = useRef<string | null>(null);

  const handleRequestClose = useCallback(
    async (sessionId: string) => {
      const index = workspace.panes.findIndex((pane) => pane.sessionId === sessionId);
      const pane = workspace.panes[index];
      lastCloseTargetRef.current = sessionId;
      const outcome = await removeSessionPane(sessionId);
      // A refusal leaves the pane where it is — but it no longer leaves the
      // operator without an answer: removeSessionPane records the server's
      // reason and the close-error banner says it.
      if (outcome === "failed") return;
      releaseWorkspacePane(sessionId);
      if (outcome === "undoable" && pane) {
        if (archiveUndo) discardUndoArchive(archiveUndo.sessionId);
        setArchiveUndo({ sessionId, pane, index });
      }
    },
    [archiveUndo, discardUndoArchive, releaseWorkspacePane, removeSessionPane, workspace.panes],
  );

  const requestClosePane = useCallback((sessionId: string) => { void handleRequestClose(sessionId); }, [handleRequestClose]);
  const requestLaunch = useCallback((opts?: LaunchOptions) => { void handleLaunch(opts); }, [handleLaunch]);
  const requestGroupFromRoles = useCallback((request: GroupCreationRequest) => { void createGroupFromRoles(request); }, [createGroupFromRoles]);

  const handleRetryClose = useCallback(() => {
    const target = lastCloseTargetRef.current;
    clearCloseError();
    if (target) void handleRequestClose(target);
  }, [clearCloseError, handleRequestClose]);

  useEffect(() => {
    if (!archiveUndo) return;
    if (archiveUndoFailure?.sessionId === archiveUndo.sessionId) return;
    const timer = window.setTimeout(() => {
      discardUndoArchive(archiveUndo.sessionId);
      setArchiveUndo(null);
    }, ARCHIVE_UNDO_WINDOW_MS);
    return () => { window.clearTimeout(timer); };
  }, [archiveUndo, archiveUndoFailure, discardUndoArchive]);

  const handleUndoArchive = useCallback(async () => {
    if (!archiveUndo || archiveUndoPending) return;
    setArchiveUndoPending(true);
    try {
      if (await undoArchive(archiveUndo.sessionId)) {
        useWorkspaceStore.setState((state) => {
          if (state.panes.some((pane) => pane.sessionId === archiveUndo.sessionId)) return state;
          const panes = [...state.panes];
          panes.splice(Math.min(archiveUndo.index, panes.length), 0, archiveUndo.pane);
          return { panes, activePane: archiveUndo.sessionId };
        });
        setArchiveUndo(null);
      }
    } finally {
      setArchiveUndoPending(false);
    }
  }, [archiveUndo, archiveUndoPending, undoArchive]);

  const dismissArchiveUndo = useCallback(() => {
    if (!archiveUndo) return;
    discardUndoArchive(archiveUndo.sessionId);
    setArchiveUndo(null);
  }, [archiveUndo, discardUndoArchive]);

  const handleConfirmDelete = useCallback(async () => {
    if (!pendingDelete) return;
    const failure = await deletePanePermanently(pendingDelete);
    if (failure) {
      setPendingDeleteFailure(failure);
      return;
    }
    releaseWorkspacePane(pendingDelete);
    setPendingDeleteFailure(null);
    setPendingDelete(null);
  }, [deletePanePermanently, pendingDelete, releaseWorkspacePane]);

  const requestPermanentDelete = useCallback((sessionId: string) => {
    setPendingDeleteFailure(null);
    setPendingDelete(sessionId);
  }, []);

  useTabLikeNavigationShortcuts({
    enabled: isTabLikeMode,
    panes: workspacePanes,
    activePane: workspace.activePane,
    onActivatePane: activatePane,
    onClosePane: requestClosePane,
  });

  useEffect(() => {
    if (!workspace.activePane) return;
    setLastVisitedBySession((prev) => ({
      ...prev,
      [workspace.activePane as string]: new Date().toISOString(),
    }));
  }, [workspace.activePane]);

  const handleExit = useCallback((sessionId: string) => {
    exitedSessionsRef.current.add(sessionId);
    sessionHandleExit(sessionId);
  }, [sessionHandleExit]);

  const handleSendToTerminal = useCallback(
    (data: string, intent: Exclude<InputIntent, "control">): GateResult => {
      return submitToActiveTerminal(data, intent, workspace.activePane ?? undefined);
    },
    [submitToActiveTerminal, workspace.activePane],
  );

  const handleSubscribeInputSettled = useCallback(
    (cb: (offset: number, ok: boolean) => void) =>
      subscribeActiveInputSettled(workspace.activePane ?? undefined, cb),
    [subscribeActiveInputSettled, workspace.activePane],
  );

  const handleAwaitInputOffset = useCallback(
    (offset: number, cb: Parameters<NonNullable<React.ComponentProps<typeof MobileToolbar>["awaitOffset"]>>[1]) =>
      awaitActiveInputOffset(workspace.activePane ?? undefined, offset, cb),
    [awaitActiveInputOffset, workspace.activePane],
  );

  const handleSubscribePendingInput = useCallback(
    (cb: () => void) =>
      subscribeActivePendingInput(workspace.activePane ?? undefined, cb),
    [subscribeActivePendingInput, workspace.activePane],
  );

  const handleGetPendingInputSnapshot = useCallback(
    () => getActivePendingInputSnapshot(workspace.activePane ?? undefined),
    [getActivePendingInputSnapshot, workspace.activePane],
  );

  const handleDiscardPendingInput = useCallback(
    (index: number) => { discardActivePendingInput(index, workspace.activePane ?? undefined); },
    [discardActivePendingInput, workspace.activePane],
  );
  const handleDiscardAllPendingInput = useCallback(
    () => { discardAllActivePendingInput(workspace.activePane ?? undefined); },
    [discardAllActivePendingInput, workspace.activePane],
  );
  const handleFlushPendingInputNow = useCallback(
    () => { flushActivePendingInputNow(workspace.activePane ?? undefined); },
    [flushActivePendingInputNow, workspace.activePane],
  );

  const handleFocusTerminal = useCallback(() => {
    focusActiveTerminal(workspace.activePane ?? undefined);
  }, [focusActiveTerminal, workspace.activePane]);

  // ── Stop TTS on the previous pane when switching tabs ──
  // Each TerminalPane manages its own TTS playback.  When the user switches
  // tabs, the newly-active pane may auto-play pending conversation events
  // (the auto-TTS effect in TerminalPane.tsx).  Without stopping the old
  // pane's TTS first, both audio streams play simultaneously — a jarring
  // experience.  We track the previous active pane and stop its TTS before
  // the new pane's auto-play effect fires.
  const prevActivePaneRef = useRef<string | null>(workspace.activePane);
  useEffect(() => {
    const prev = prevActivePaneRef.current;
    prevActivePaneRef.current = workspace.activePane;
    // Stop TTS on the pane we just left (if any)
    if (prev && prev !== workspace.activePane) {
      stopActiveTts(prev);
    }
  }, [workspace.activePane, stopActiveTts]);

  // ── Desktop auto-focus: focus terminal when active tab changes ──
  // On mobile we MUST NOT do this — focusing xterm's hidden <textarea> opens
  // the virtual keyboard, which shrinks the viewport and forces the user to
  // dismiss it before they can even read the terminal output.  The
  // MobileToolbar provides an alternative input path that doesn't require
  // terminal focus.
  //
  // On desktop there is no virtual keyboard, so auto-focusing the terminal
  // after a tab switch is safe and expected — it lets the user start typing
  // immediately without an extra click.
  //
  // requestAnimationFrame ensures the focus call runs after the browser has
  // painted the visibility change (tabs use `visibility: hidden/visible`).
  // Without this, the focus call can silently fail on some browsers because
  // the target element isn't yet visually rendered.
  //
  // IMPORTANT — REGRESSION GUARD: Do NOT remove the `isMobile` check.
  // It has been intentionally added twice before and each time was lost to
  // unrelated refactors. On mobile, terminal focus === keyboard popup.
  const settingsWasOpenRef = useRef(workspace.settingsModalOpen);
  useEffect(() => {
    const settingsJustClosed = settingsWasOpenRef.current && !workspace.settingsModalOpen;
    settingsWasOpenRef.current = workspace.settingsModalOpen;
    // The drawer restores focus to its opener. A close is not a pane switch.
    if (settingsJustClosed) return;
    if (!workspace.activePane || isMobile) return;
    // Don't steal focus from open modals or the full-screen composer (which
    // owns focus while open and restores it to the opener on close).
    if (workspace.settingsModalOpen || workspace.aiModalOpen || workspace.aiSuggestActive || workspace.appearanceModalPane !== null || composerOpen) return;
    const paneId = workspace.activePane;
    const rafId = requestAnimationFrame(() => {
      // Messages shows no terminal; its composer bar takes the keys instead.
      if (activeViewMode === "messages" && !needsTouchControls) mobileToolbarRef.current?.focusInput();
      else focusActiveTerminal(paneId);
    });
    return () => { cancelAnimationFrame(rafId); };
  }, [workspace.activePane, isMobile, workspace.settingsModalOpen, workspace.aiModalOpen, workspace.aiSuggestActive, workspace.appearanceModalPane, composerOpen, focusActiveTerminal, activeViewMode, needsTouchControls]);

  const handleVoiceTranscript = useCallback((text: string) => {
    if (composerOpen) {
      // Dictating into the full-screen composer — insert at its caret.
      composerDraft.appendAtCaret(text);
    } else if (composerBarVisibleRef.current) {
      // Whenever the composer bar is on screen it is the composer, so the
      // transcript waits there for review before sending. That is every
      // touch-controls device (not just phones) and Messages on any device.
      mobileToolbarRef.current?.appendText(text);
    } else {
      handleSendToTerminal(text, "bulk_text");
    }
  }, [composerOpen, composerDraft, handleSendToTerminal]);

  const voiceInput = useVoiceInput(handleVoiceTranscript);
  const [voiceModeAnchor, setVoiceModeAnchor] = useState<HTMLElement | null>(null);
  useEffect(() => { setVoiceModeAnchor(null); }, [workspace.activePane]);
  const requestVoiceMode = useCallback((anchor: HTMLElement) => { setVoiceModeAnchor(anchor); }, []);
  const agentVoiceConfigured = useWorkspaceStore((s) => s.agentVoiceConfigured);
  const voiceEnabled = useWorkspaceStore((s) => s.voiceEnabled);
  const setAgentVoiceMode = useWorkspaceStore((s) => s.setAgentVoiceMode);
  const needsVoiceChoice = !agentVoiceConfigured;
  const voiceModeRequest = needsVoiceChoice || voiceInput.native.error || voiceInput.needsRouteSelection ? requestVoiceMode : undefined;
  const voiceSupported = voiceModeRequest ? voiceEnabled : voiceInput.supported;
  const chooseVoiceMode = useCallback((mode: VoiceInputMode) => {
    setAgentVoiceMode(mode);
    setVoiceModeAnchor(null);
    markAudioIntent();
    stopActiveTts(workspace.activePane ?? undefined);
    void voiceInput.startRecordingWithMode(mode, { vadEnabled: vadAutoStop });
  }, [setAgentVoiceMode, workspace.activePane, voiceInput, markAudioIntent, stopActiveTts, vadAutoStop]);


  const handleVoiceStart = useCallback((opts?: { vadEnabled?: boolean }) => {
    if (needsVoiceChoice) {
      const microphones = Array.from(document.querySelectorAll<HTMLElement>("[data-rcl-voice-input]"));
      const anchor = microphones.find((element) => element.getBoundingClientRect().width > 0);
      if (anchor) requestVoiceMode(anchor);
      return;
    }
    markAudioIntent();
    // Always stop TTS before starting voice recording — the user wants to
    // speak, so any playing audio should yield.  This is unconditional
    // because the isTtsSpeaking flag can lag behind actual playback due to
    // the async propagation chain (useEffect in TerminalPane → Workspace
    // Set state).  Calling stop when nothing is playing is a no-op.
    stopActiveTts(workspace.activePane ?? undefined);
    void voiceInput.startRecording({ vadEnabled: vadAutoStop && opts?.vadEnabled });
  }, [needsVoiceChoice, requestVoiceMode, vadAutoStop, workspace.activePane, stopActiveTts, voiceInput, markAudioIntent]);

  const startVoiceOnPane = handleVoiceStart;

  const handleVoiceStop = useCallback(() => {
    voiceInput.stopRecording();
  }, [voiceInput]);

  const handleVoiceCancel = useCallback(() => {
    voiceInput.cancelTranscription();
  }, [voiceInput]);

  const handleVoiceCommandConfirm = useCallback((suggestion: { commandId: string; rawText: string; args: Record<string, unknown> }) => {
    voiceInput.dismissCommandSuggestion();
    const cmd = VOICE_COMMANDS.find((candidate) => candidate.id === suggestion.commandId);
    if (!cmd) return;
    cmd.execute({
      createTab: () => { void handleLaunch(); },
      switchToTab: (index: number) => {
        const pane = workspacePanes[index - 1];
        if (pane) setActiveWorkspacePane(pane.sessionId);
      },
      closeTab: () => {
        const active = activeWorkspacePane;
        if (active) void handleRequestClose(active);
      },
      sendToTerminal: (data: string) => { handleSendToTerminal(data, "bulk_text"); },
      copySelection: () => { void copySelectionOnPane(activeWorkspacePane ?? undefined); },
      pasteFromClipboard: () => { void pasteFromClipboardOnPane(activeWorkspacePane ?? undefined); },
      scrollTerminal: (lines: number) => { scrollTerminalOnPane(lines, activeWorkspacePane ?? undefined); },
      exitVoiceMode: () => { voiceInput.stopRecording(); },
    }, suggestion.args);
  }, [activeWorkspacePane, voiceInput, handleSendToTerminal, handleLaunch, handleRequestClose, setActiveWorkspacePane, workspacePanes, copySelectionOnPane, pasteFromClipboardOnPane, scrollTerminalOnPane]);

  const handleVoiceCommandDismiss = useCallback(() => {
    voiceInput.dismissCommandSuggestion();
  }, [voiceInput]);

  // ── Post-mic-permission focus ──
  // After the user grants microphone permission (or the browser permission
  // dialog closes), the browser leaves focus in limbo — nothing is focused.
  // This watches for the voice state to transition into "recording" and
  // moves focus to a useful target:
  //   • Composer bar on screen → its textarea (that is where the transcript
  //     lands, so the user sees it arrive)
  //   • Otherwise → terminal (so the user can keep typing)
  const prevVoiceState = useRef(voiceInput.voiceState);
  useEffect(() => {
    const wasNotRecording = prevVoiceState.current !== "recording";
    prevVoiceState.current = voiceInput.voiceState;
    if (voiceInput.voiceState !== "recording" || !wasNotRecording) return;

    // Small delay: the permission dialog may still be visually dismissing,
    // and focus calls during that animation are sometimes swallowed.
    requestAnimationFrame(() => {
      if (composerBarVisibleRef.current) {
        mobileToolbarRef.current?.focusInput();
      } else if (workspace.activePane) {
        focusActiveTerminal(workspace.activePane);
      }
    });
  }, [voiceInput.voiceState, workspace.activePane, focusActiveTerminal]);

  // --- TTS speaking state ---
  // Track which panes are currently speaking so voice input can stop active TTS
  // before recording. Playback presentation belongs to the audio bar.
  const [ttsSpeakingPanes, setTtsSpeakingPanes] = useState<Set<string>>(new Set());
  const [pillState, setPillState] = useState<PillState>("collapsed");
  const [ttsBackendReason, setTtsBackendReason] = useState("");
  const ttsBackendPreference = useWorkspaceStore((state) => state.ttsBackendPreference);
  const ttsVoiceName = useWorkspaceStore((state) => (state.ttsBackendPreference === "browser" ? state.ttsVoice : state.kokoroVoice));
  const handleTtsSpeakingChange = useCallback((sessionId: string, speaking: boolean) => {
    setTtsSpeakingPanes(prev => {
      const has = prev.has(sessionId);
      if (speaking && has) return prev;    // already tracked — no state change
      if (!speaking && !has) return prev;  // already absent — no state change
      const next = new Set(prev);
      if (speaking) next.add(sessionId);
      else next.delete(sessionId);
      return next;
    });
  }, []);
  const handleTtsBackendReasonChange = useCallback((sessionId: string, reason: string) => {
    if (sessionId === workspace.activePane) setTtsBackendReason(reason);
  }, [workspace.activePane]);
  const isTtsSpeaking = workspace.activePane ? ttsSpeakingPanes.has(workspace.activePane) : false;

  // Only the pause flag reaches Workspace: the pill reads the pane's
  // transport itself, so position updates never re-render the workspace.
  const isTtsPaused = usePlaybackPaused(workspace.activePane);
  // A message starting to speak brings a dismissed pill back.
  useEffect(() => {
    if (isTtsSpeaking) setPillState((state) => (state === "hidden" ? "collapsed" : state));
  }, [isTtsSpeaking]);

  const handleTtsPause = useCallback(() => {
    if (workspace.activePane) pauseTtsOnPane(workspace.activePane);
  }, [workspace.activePane, pauseTtsOnPane]);

  const handleTtsResume = useCallback(() => {
    if (workspace.activePane) resumeTtsOnPane(workspace.activePane);
  }, [workspace.activePane, resumeTtsOnPane]);

  const handleTtsSeek = useCallback((seconds: number) => {
    if (workspace.activePane) seekTtsOnPane(workspace.activePane, seconds);
  }, [workspace.activePane, seekTtsOnPane]);

  const handleTtsSetPlaybackRate = useCallback((rate: number) => {
    if (workspace.activePane) setTtsPlaybackRateOnPane(workspace.activePane, rate);
  }, [workspace.activePane, setTtsPlaybackRateOnPane]);

  const handleTtsSetVolume = useCallback((level: number) => {
    if (workspace.activePane) setTtsVolumeOnPane(workspace.activePane, level);
  }, [workspace.activePane, setTtsVolumeOnPane]);

  const handleTtsSetMuted = useCallback((next: boolean) => {
    if (workspace.activePane) setTtsMutedOnPane(workspace.activePane, next);
  }, [workspace.activePane, setTtsMutedOnPane]);

  const applySummarizeResult = useCallback((sessionId: string, eventId: string, speechParagraphs: string[]) => {
    const convState = useConversationStore.getState();
    const session = convState.sessions[sessionId];
    if (!session) return;
    const updatedEvents = session.events.map((event) =>
      event.id === eventId
        ? {
            ...event,
            summarized: true,
            originalSpeechParagraphs: event.originalSpeechParagraphs ?? event.speechParagraphs,
            speechParagraphs,
          }
        : event,
    );
    useConversationStore.setState({
      sessions: { ...convState.sessions, [sessionId]: { ...session, events: updatedEvents } },
    });
  }, []);

  // --- Messages View / replay-bar TTS controls ---
  const [summarizeError, setSummarizeError] = useState<SummarizeErrorState | null>(null);
  // Enable-audio affordance: set by TerminalPane when auto-TTS is rejected by
  // the browser's autoplay policy. `suppressed` is session-scoped — once the
  // user dismisses the banner it never reappears until the tab reloads.
  const [enableAudio, setEnableAudio] = useState<{ sessionId: string; enable: () => Promise<boolean> } | null>(null);
  const [enableAudioSuppressed, setEnableAudioSuppressed] = useState(false);

  const handleNeedsUnlock = useCallback((payload: { sessionId: string; enable: () => Promise<boolean> } | null) => {
    setEnableAudio(payload);
  }, []);

  // In-flight guard for the unlock gesture. It has to live here rather than
  // inside the banner because the banner is now a descriptor, not a component
  // — and the button must stay disabled across the await either way.
  const [enablingAudio, setEnablingAudio] = useState(false);

  const handleEnableAudio = useCallback(async (): Promise<boolean> => {
    if (!enableAudio || enablingAudio) return false;
    setEnablingAudio(true);
    try {
      const ok = await enableAudio.enable();
      if (ok) setEnableAudio(null);
      return ok;
    } finally {
      setEnablingAudio(false);
    }
  }, [enableAudio, enablingAudio]);

  const handleDismissEnableAudio = useCallback(() => {
    setEnableAudioSuppressed(true);
    setEnableAudio(null);
  }, []);

  const handleSummarizeFailed = useCallback((sessionId: string, eventId: string, message: string, source: "auto" | "on-demand") => {
    setSummarizeError({ sessionId, eventId, message, source, status: "failed" });
  }, []);

  const handleDismissSummarizeError = useCallback(() => {
    setSummarizeError(null);
  }, []);

  const handleSummarizeSucceeded = useCallback((sessionId: string, eventId: string) => {
    setSummarizeError((prev) => (
      prev && prev.sessionId === sessionId && prev.eventId === eventId ? null : prev
    ));
  }, []);

  const ttsPlaybackController = useTtsPlaybackController({
    activePaneId: workspace.activePane,
    autoTtsEnabled: workspace.autoTtsEnabled,
    audioState: { isSpeaking: isTtsSpeaking, isPaused: isTtsPaused },
    setViewMode: setConversationViewMode,
    speakText: (sessionId, text, paragraphs, opts) => {
      return speakTextOnPane(sessionId, text, paragraphs, opts);
    },
    stopPlayback: stopActiveTts,
    applySummarizeResult,
    onSummarizeFailed: (sessionId, eventId, message) => { handleSummarizeFailed(sessionId, eventId, message, "on-demand"); },
    onSummarizeSucceeded: handleSummarizeSucceeded,
  });
  const handlePlaybackTransportStopped = ttsPlaybackController.handleTransportStopped;
  const handlePaneTransportEventStart = ttsPlaybackController.handleTransportEventStart;
  const getSelectedPlaybackVersion = ttsPlaybackController.getSelectedVersion;
  const getPlaybackSummarizeError = ttsPlaybackController.getSummarizeError;
  const clearPlaybackSummarizeError = ttsPlaybackController.clearSummarizeError;
  // Asking for a message to be spoken is audio intent, same as
  // pressing the mic — it is the other way a reader finds out the
  // hard way that the backend is down, so it is the other place
  // that earns the notice.
  const ttsPlayEvent = ttsPlaybackController.playEvent;
  const ttsPlayFromHere = ttsPlaybackController.playFromHere;
  const playPaneEvent = useCallback((sessionId: string, eventId: string) => {
    markAudioIntent();
    ttsPlayEvent(sessionId, eventId);
  }, [ttsPlayEvent, markAudioIntent]);
  const playPaneFromHere = useCallback((sessionId: string, eventId: string) => {
    markAudioIntent();
    ttsPlayFromHere(sessionId, eventId);
  }, [ttsPlayFromHere, markAudioIntent]);
  const togglePanePlaybackVersion = ttsPlaybackController.toggleVersion;
  const changePaneSummarizeLevel = ttsPlaybackController.changeSummarizeLevel;
  const playbackFocusRequest = ttsPlaybackController.focusRequest;
  const handleConversationEventReceived = ttsPlaybackController.handleIncomingEvent;
  const handleTtsStop = useCallback(() => {
    ttsPlaybackController.stopPlayback(workspace.activePane);
  }, [ttsPlaybackController, workspace.activePane]);

  // Starting playback brings a dismissed pill back; it shows while the message loads.
  const activePlaybackEventId = ttsPlaybackController.activeEventId;
  useEffect(() => {
    if (activePlaybackEventId) setPillState((state) => (state === "hidden" ? "collapsed" : state));
  }, [activePlaybackEventId]);

  // Expose the active reply to lock-screen/headphone controls when the
  // browser provides Media Session. All calls are feature-detected because
  // desktop Safari and several embedded webviews omit this API.
  useEffect(() => {
    const mediaSession = typeof navigator !== "undefined" ? navigator.mediaSession : undefined;
    if (!mediaSession || !isTtsSpeaking || !workspace.activePane) return;
    const sessionId = workspace.activePane;
    const eventId = ttsPlaybackController.activeEventId;
    const event = eventId ? useConversationStore.getState().sessions[sessionId]?.events.find((candidate) => candidate.id === eventId) : undefined;
    const transport = getTransport(sessionId);
    return setupMediaSession(mediaSession, {
      title: event?.text.slice(0, 120) || "Assistant reply",
      artist: event?.source || "Vrooli",
      album: "Vrooli conversation",
      isPaused: isTtsPaused,
      duration: transport?.duration ?? null,
      currentTime: transport?.currentTime ?? 0,
      playbackRate: transport?.playbackRate ?? 1,
      handlers: {
        play: () => { ttsPlaybackController.resumePlayback(sessionId); },
        pause: () => { ttsPlaybackController.pausePlayback(sessionId); },
        stop: handleTtsStop,
        // Seeks read the position when pressed, not when the session was set up.
        seekbackward: () => { handleTtsSeek(Math.max(0, (getTransport(sessionId)?.currentTime ?? 0) - 10)); },
        seekforward: () => {
          const now = getTransport(sessionId);
          handleTtsSeek(Math.min(now?.duration ?? Infinity, (now?.currentTime ?? 0) + 10));
        },
        previoustrack: () => { ttsPlaybackController.previousTrack(sessionId); },
        nexttrack: () => { ttsPlaybackController.nextTrack(sessionId); },
      },
    });
  }, [handleTtsSeek, handleTtsStop, isTtsPaused, isTtsSpeaking, ttsPlaybackController, workspace.activePane]);

  const handlePaneToggleView = useCallback((sessionId: string, viewMode: PaneViewMode) => {
    setConversationViewMode(sessionId, viewMode === "terminal" ? "messages" : "terminal");
  }, [setConversationViewMode]);

  // Tracks which pane (if any) is mid view-switch so the tabs-mode floating
  // toggle button can show a loading spinner. Each pane shell reports its own
  // transition state; we only surface the active pane's.
  const [viewSwitchPendingPane, setViewSwitchPendingPane] = useState<string | null>(null);
  const handleViewSwitchPendingChange = useCallback((sessionId: string, pending: boolean) => {
    setViewSwitchPendingPane((prev) => {
      if (pending) return sessionId;
      return prev === sessionId ? null : prev;
    });
  }, []);

  const viewToggleButton = useMemo(() => {
    const switchLabel = t(activeViewMode === "terminal"
      ? strings.workspace.switchToMessagesTitle
      : strings.workspace.switchToTerminalTitle);
    const onClick = () => {
      if (workspace.activePane) {
        handlePaneToggleView(workspace.activePane, activeViewMode);
      }
    };

    return (
      <IconButton
        data-testid="workspace-toggle-view"
        data-view-mode={activeViewMode}
        // This one control is rendered from different parents — floating over the
        // terminal in one view, inline in the messages toolbar in another — so
        // switching views remounts it. A stable identity keeps the icon swap.
        swapIdentity="workspace-view-toggle"
        surface="soft"
        size="xs"
        onClick={onClick}
        // Dimmed rather than `pending`: the view flips synchronously on click
        // while the pending window stays open through hydration, so hiding the
        // glyph would hide the icon swap that is the whole point of the control.
        disabled={viewSwitchPendingPane === workspace.activePane}
        aria-label={switchLabel}
      >
        {activeViewMode === "terminal" ? <MessageSquareText /> : <TerminalSquare />}
      </IconButton>
    );
  }, [activeViewMode, handlePaneToggleView, t, viewSwitchPendingPane, workspace.activePane]);
  const browserViewButton = useMemo(() => (
    <IconButton
      data-testid="workspace-browser-view"
      data-view-mode="browser"
      aria-label={t(strings.workspaceTargetPicker.title.targets)}
      title={t(strings.workspaceTargetPicker.title.targets)}
      surface="soft"
      size="xs"
      shape="circle"
      disabled={viewSwitchPendingPane === workspace.activePane}
      onClick={(event) => {
        if (!workspace.activePane) return;
        openConversationBrowser(workspace.activePane, event.currentTarget);
      }}
    >
      <Globe />
    </IconButton>
  ), [openConversationBrowser, t, viewSwitchPendingPane, workspace.activePane]);
  const browserConversationId = browserWorkspaceEntry?.sessionID;
  const browserConversation = workspace.panes.find((pane) => pane.sessionId === browserConversationId);
  const browserReturnPane = browserConversationId
    ? browserConversation
    : workspace.panes.find((pane) => pane.sessionId === workspace.activePane);
  const closeBrowserToDestination = (destination?: BrowserWorkspaceDestination) => {
    if (destination) {
      const pane = destination.sessionId
        ? workspace.panes.find((candidate) => candidate.sessionId === destination.sessionId)
        : browserReturnPane;
      if (pane && (destination.mode === "terminal" || pane.supportsMessagesView)) {
        if (pane.sessionId !== workspace.activePane || destination.mode !== activeViewMode) {
          browserWorkspaceOpener.current = isMobile ? mobileSidebarToggle.current : null;
          if (pane.sessionId !== workspace.activePane) activatePane(pane.sessionId);
          setConversationViewMode(pane.sessionId, destination.mode);
        }
      }
    }
    closeBrowserWorkspace();
  };
  const browserWorkspace = browserWorkspaceEntry && (
    <Suspense fallback={<section aria-label={t(strings.workspaceTargetPicker.title.targets)} className="flex h-full min-h-0 items-center justify-center gap-3 bg-wc-surface-base p-4">
      <p role="status" className="flex items-center gap-2 text-sm text-wc-text-secondary">
        <Loader2 className="size-4 animate-spin motion-reduce:animate-none" aria-hidden="true" />{t(strings.workspace.browserDevicesLoading)}
      </p>
      <Button type="button" variant="secondary" size="sm" onClick={() => { closeBrowserToDestination(); }}>{t(strings.workspace.backToWorkspace)}</Button>
    </section>}>
      <ManagedBrowserWorkspace
        key={browserConversationId ? `conversation:${browserConversationId}` : "workspace"}
        onClose={closeBrowserToDestination}
        onOpenMachineDesktop={(desktopMachineId, returnFocus) => {
          machineDrawerReturnFocus.current = returnFocus;
          setMachineDrawer({ desktopMachineId });
        }}
        conversation={browserConversationId ? { id: browserConversationId, name: browserConversation?.name } : undefined}
        handoffConversation={browserReturnPane?.supportsMessagesView
          ? { id: browserReturnPane.sessionId, name: browserReturnPane.name }
          : undefined}
        conversationViews={browserReturnPane && { terminal: true, messages: browserReturnPane.supportsMessagesView }}
        sidebarToggle={workspace.displayMode === "sidebar" && !isMobile ? {
          open: !browserSidebarCollapsed,
          onToggle: () => { setBrowserSidebarCollapsed((collapsed) => !collapsed); },
        } : undefined}
        canOpenSourceConversation={(sessionId) => workspace.panes.some((pane) => pane.sessionId === sessionId && pane.supportsMessagesView)}
      />
    </Suspense>
  );
  const machineDrawerSurface = (
    <DeferredSurface active={Boolean(machineDrawer)}>
      <FleetDrawer open={Boolean(machineDrawer)} onClose={() => { setMachineDrawer(undefined); }}
        sessions={sessionPanes.map(({ session }) => session)}
        initialDesktopMachineId={machineDrawer?.desktopMachineId} returnFocusRef={machineDrawerReturnFocus}
        onStartSession={openLauncherForMachine} onInstallCapability={installCapability} />
    </DeferredSurface>
  );

  const handlePaneTransportSpeakingEvent = useCallback((sessionId: string, eventId: string | null) => {
    if (sessionId === workspace.activePane) {
      handlePaneTransportEventStart(sessionId, eventId);
    }
  }, [handlePaneTransportEventStart, workspace.activePane]);

  const handlePaneSummarizeError = useCallback((sessionId: string, eventId: string, message: string) => {
    handleSummarizeFailed(sessionId, eventId, message, "auto");
  }, [handleSummarizeFailed]);

  const handleRetrySummarize = useCallback(() => {
    setSummarizeError((prev) => {
      if (!prev) return prev;
      const { sessionId, eventId } = prev;
      const session = useConversationStore.getState().sessions[sessionId];
      const event = session?.events.find((candidate) => candidate.id === eventId);
      if (event) {
        ttsPlaybackController.changeSummarizeLevel(sessionId, eventId, ttsPlaybackController.summarizeLevel);
      }
      return { ...prev, status: "retrying" };
    });
  }, [ttsPlaybackController]);

  useEffect(() => {
    if (!isTtsSpeaking) {
      handlePlaybackTransportStopped();
    }
  }, [handlePlaybackTransportStopped, isTtsSpeaking]);

  // --- Mobile attachment staging ---
  // The toolbar attach button opens the shared attach source menu
  // in place. Only after a file is actually picked does the composer open for
  // review, so tapping attach never throws up the whole compose dialog first.
  const handleMobileUploadImage = useCallback((position: { x: number; y: number }) => {
    setToolbarAttachPosition(position);
  }, []);

  const handleToolbarAttachFiles = useCallback((files: File[]) => {
    if (files.length === 0) return;
    composerAttachments.addFiles(files);
    openComposer();
  }, [composerAttachments, openComposer]);

  const handleToolbarAttachHostPaths = useCallback((picks: HostAttachmentPick[]) => {
    if (picks.length === 0) return;
    composerAttachments.addHostPaths(picks);
    openComposer();
  }, [composerAttachments, openComposer]);

  // Resolve every staged attachment to a terminal path on send, in attachment
  // order: uploads are uploaded, host attachments already are their path.
  // Rejecting keeps the staged attachments + typed text intact so the
  // operator loses nothing; the composer surfaces a retryable error.
  const resolveComposerAttachmentPaths = useCallback(async (): Promise<string[]> => {
    const pane = workspace.activePane;
    if (!pane) throw new Error("no active pane");
    return resolveStagedAttachmentPaths(composerAttachments.attachments, (file) => uploadFile(pane, file), composerAttachments.setStatus);
  }, [workspace.activePane, composerAttachments]);

  // --- Resize logic ---
  const startResize = useCallback(
    (axis: "column" | "row", index: number) =>
      (e: ReactPointerEvent) => {
        const container = gridRef.current;
        if (!container) return;
        const rect = container.getBoundingClientRect();
        activeResizeRef.current = {
          axis,
          index,
          startPointer: axis === "column" ? e.clientX : e.clientY,
          containerSize: axis === "column" ? rect.width : rect.height,
          startValues:
            axis === "column"
              ? workspace.columnFractions
              : workspace.rowFractions,
        };
      },
    [workspace.columnFractions, workspace.rowFractions],
  );

  useEffect(() => {
    const handleMove = (e: PointerEvent) => {
      const resize = activeResizeRef.current;
      if (!resize) return;
      e.preventDefault();
      const delta =
        (resize.axis === "column" ? e.clientX : e.clientY) -
        resize.startPointer;
      const splitterCount = resize.startValues.length - 1;
      const updated = updateAdjacentFractions({
        startValues: resize.startValues,
        index: resize.index,
        delta,
        containerSize: resize.containerSize,
        splitterCount,
        minTrackPx: resize.axis === "column" ? MIN_COLUMN_PX : MIN_ROW_PX,
        splitterSize: SPLITTER_SIZE_PX,
      });
      if (resize.axis === "column") {
        workspace.setColumnFractions(updated);
      } else {
        workspace.setRowFractions(updated);
      }
    };

    const handleUp = () => {
      activeResizeRef.current = null;
    };

    window.addEventListener("pointermove", handleMove, { passive: false });
    window.addEventListener("pointerup", handleUp);
    return () => {
      window.removeEventListener("pointermove", handleMove);
      window.removeEventListener("pointerup", handleUp);
    };
  }, [workspace]);

  // Compute layout
  const orderedPanes = workspacePanes;

  // Provenance per session for the origin-bucketed sidebar. Origin lives on the
  // session (not the workspace pane metadata), so it comes from the session
  // manager's pane list rather than the store.
  const originBySession = useMemo(() => {
    const provenance: Record<string, SessionOriginName> = {};
    for (const sp of sessionPanes) provenance[sp.session.id] = sp.session.origin;
    return provenance;
  }, [sessionPanes]);

  const activeSidebarPane = orderedPanes.find(pane => pane.sessionId === workspace.activePane);

  // Single SSE subscription for the whole app: conversation events + unread
  // updates for ALL sessions flow here, decoupled from any terminal WS. Auto-
  // summarize failures surface through the active pane's banner handler.
  // Session lifecycle events (created/deleted/terminated from any origin) merge
  // into / drop from the pane list live; the store-reconciliation effect above
  // propagates those to the sidebar without a re-hydration.
  useGlobalEventStream({
    onSummarizeError: handlePaneSummarizeError,
    onSessionCreated: (session, supportsMessagesView) => {
      mergeExternalSession(session, supportsMessagesView);
      // The desktop evidence fixture is an intentionally labeled validation
      // session. Focus it so the rendered terminal surface, rather than the
      // empty-workspace placeholder, is what the bundled capture observes.
      if (workspace.activePane === null) {
        setActiveWorkspacePane(session.id);
      }
    },
    onSessionEnded: endExternalSession,
    onDeviceStatus: () => {
      void queryClient.invalidateQueries({ queryKey: ["devices", "roster"] });
    },
  });
  // Keep every session's conversation hydrated for badges even when its
  // terminal pane is unmounted (offscreen panes no longer hydrate themselves).
  useConversationHydration(orderedPanes.map((pane) => pane.sessionId), workspace.activePane);

  // --- Warm set: which sessions stay MOUNTED in tab-like modes ---
  // The core scaling fix: instead of mounting all N panes (and paying for N
  // xterms / WebSockets / observers) and hiding the inactive ones with
  // visibility:hidden, we mount only a small LRU warm set. Cost is flat in N.
  // K=2 (active + most-recent-previous) keeps the common back-and-forth toggle
  // instant while still bounding live terminals to a constant. Grid mode is
  // unchanged (it intentionally shows every visible cell).
  const WARM_SET_SIZE = 2;
  const [recentSessions, setRecentSessions] = useState<string[]>([]);
  useEffect(() => {
    const active = workspace.activePane;
    if (!active) return;
    setRecentSessions((prev) => {
      if (prev[0] === active) return prev;
      return [active, ...prev.filter((id) => id !== active)].slice(0, WARM_SET_SIZE);
    });
  }, [workspace.activePane]);
  const mountedTabSessions = useMemo(() => {
    const existing = new Set(orderedPanes.map((p) => p.sessionId));
    const ids = new Set<string>();
    if (workspace.activePane && existing.has(workspace.activePane)) ids.add(workspace.activePane);
    for (const id of recentSessions) {
      if (ids.size >= WARM_SET_SIZE) break;
      if (existing.has(id)) ids.add(id);
    }
    return ids;
  }, [orderedPanes, recentSessions, workspace.activePane]);

  const maxColumns = isMobile ? 1 : 2;
  const layout = resolveWorkspaceLayout(orderedPanes.length, maxColumns);
  const colFractions = reconcileTrackFractions(
    workspace.columnFractions,
    layout.columns,
  );
  const rowFractions = reconcileTrackFractions(
    workspace.rowFractions,
    layout.rows,
  );

  // Persist reconciled fractions if they differ.
  //
  // IMPORTANT — fractionsMatch uses an epsilon tolerance instead of strict
  // equality (===).  normalizeFractions divides each value by the sum of all
  // values.  For certain track counts (6, 7, 9, …) the sum is not exactly
  // 1.0 in IEEE 754 floating-point, so re-normalizing already-normalized
  // values produces slightly different results on each pass.  With strict
  // equality the effect detects a "difference", writes the new values to the
  // store (which triggers a re-render), re-normalizes (producing yet another
  // slightly different result), and loops — exceeding React's maximum update
  // depth (error #185).  An epsilon of 1e-12 is far below any user-visible
  // precision while absorbing the ~1 ULP drift that normalization introduces.
  //
  // Additionally, in tab-like display modes the grid is never rendered, so
  // fraction reconciliation is skipped entirely to avoid unnecessary store
  // writes.
  useEffect(() => {
    if (isTabLikeMode) return;
    if (!fractionsMatch(colFractions, workspace.columnFractions)) {
      workspace.setColumnFractions(colFractions);
    }
  }, [colFractions, isTabLikeMode, workspace]);

  useEffect(() => {
    if (isTabLikeMode) return;
    if (!fractionsMatch(rowFractions, workspace.rowFractions)) {
      workspace.setRowFractions(rowFractions);
    }
  }, [isTabLikeMode, rowFractions, workspace]);

  const colTemplate = buildGridTrackTemplate(colFractions, SPLITTER_SIZE_PX);
  const rowTemplate = buildGridTrackTemplate(rowFractions, SPLITTER_SIZE_PX);

  // Scale grid min-height by row count so each row can grow up to viewport height.
  // Without this, fr tracks share a single-viewport container and panes shrink
  // as rows are added instead of extending the scrollable surface.
  const viewportPaneHeight = typeof window === "undefined"
    ? MIN_ROW_PX
    : Math.max(MIN_ROW_PX, window.innerHeight);
  const rowSplittersHeight = Math.max(0, layout.rows - 1) * SPLITTER_SIZE_PX;
  const minimumGridHeightPx = (viewportPaneHeight * layout.rows) + rowSplittersHeight;
  const sidebarHeaderPressGesture = usePressGesture<string>({
    longPressMs: SIDEBAR_HEADER_LONG_PRESS_MS,
    moveThresholdPx: SIDEBAR_HEADER_PRESS_MOVE_THRESHOLD,
    onTap: () => {},
    onLongPress: (sessionId, point) => {
      workspace.setTabContextMenu({ sessionId, position: { x: point.x, y: point.y } });
    },
  });

  // ── Top-chrome notices ──────────────────────────────────────────────────
  // Every condition that can raise a banner, declared in one place as data.
  // Falsy entries are inactive conditions. `BannerRegion` sorts by priority,
  // shows the top one, and collapses the rest — nothing here decides layout,
  // and no condition can quietly render a second surface.
  //
  // Assembled before the early returns below so the empty and hydrating
  // states get the same arbitration as the populated workspace.
  const sessionRecoveryNotice = useSessionRecoveryBanner();
  const crashRecoveryNotice = useCrashRecoveryBanner(openCrashArchive);

  const banners: MaybeBanner[] = [
    ...appBanners,
    filePreviewDeepLink.error && filePreviewDeepLinkErrorBanner(filePreviewDeepLink.error, filePreviewDeepLink.retry),
    sessionRecoveryNotice,
    crashRecoveryNotice,
    // Mobile primary entrance to the approvals inbox: shown ONLY when something
    // is pending. On desktop the FloatingToolbar carries the persistent badged
    // entry, but the banner is medium-agnostic and harmless there — it is the
    // one top-chrome owner and arbitrated by priority like every other notice.
    approvalsPendingCount > 0 &&
      approvalsBanner(t, approvalsPendingCount, openApprovals),
    voiceInput.fallbackNotice &&
      voiceFallbackBanner(t, voiceInput.fallbackNotice, voiceInput.dismissFallbackNotice),
    voiceInput.rejectedAudio &&
      voiceRejectionBanner(t, voiceInput.rejectedAudio, {
        onRetry: () => { void voiceInput.retryWithoutFilter(); },
        onDismiss: voiceInput.dismissRejection,
      }),
    // What used to be one `VoiceRecoveryBanner` holding five unrelated
    // conditions and a row of buttons. They are independent states with
    // independent urgency, so they are independent banners.
    voiceInput.error && voiceErrorBanner(t, voiceInput.error),
    voiceInput.isTranscribing && voiceTranscribingBanner(t, handleVoiceCancel),
    voiceInput.staleLiveMicLease && voiceStaleMicBanner(t, voiceInput.releaseMicrophone),
    isTtsSpeaking && ttsSpeakingBanner(t, handleTtsStop),
    summarizeError &&
      summarizeErrorBanner(t, summarizeError, {
        onRetry: handleRetrySummarize,
        onDismiss: handleDismissSummarizeError,
      }),
    enableAudio &&
      !enableAudioSuppressed &&
      enableAudioBanner(t, {
        enabling: enablingAudio,
        onEnable: () => void handleEnableAudio(),
        onDismiss: handleDismissEnableAudio,
      }),
    // Keep a create failure beside the still-open launcher. If the operator
    // closes it, the empty-state card or workspace banner becomes the fallback.
    sessionPanes.length > 0 &&
      createError &&
      !launcherOpen &&
      createErrorBanner(t, createError, {
        onDismiss: clearError,
        onRetry: createError.retry ? handleRetry : undefined,
      }),
    closeError &&
      closeErrorBanner(t, closeError, {
        onDismiss: clearCloseError,
        onRetry: closeError.retry ? handleRetryClose : undefined,
      }),
    actionFailureNotice && reportedActionFailureBanner(t, actionFailureNotice.error, {
      onDismiss: () => { setActionFailureNotice(null); },
      onRetry: actionFailureNotice.retry ? () => {
        const retry = actionFailureNotice.retry;
        setActionFailureNotice(null);
        retry?.();
      } : undefined,
    }),
    roleActionFailure && roleActionFailureBanner(t, roleActionFailure, clearRoleActionFailure),
    activeSessionTrackingDegraded && activeViewMode === "messages" && trackingDegradedBanner(t),
  ];

  const filePreview = filePreviewRequest && (
    <DeferredFilePreview
      request={filePreviewRequest}
      mobile={isMobile}
      recentFiles={filePreviewRecent}
      onOpenRecent={openRecentFile}
      width={effectiveFilePreviewWidth}
      maxWidth={maxFilePreviewWidth}
      focusMode={!isMobile && filePreviewFocus}
      containerRef={filePreviewAreaRef}
      onWidthChange={setFilePreviewWidth}
      onFocus={() => { setFilePreviewFocus(true); }}
      onRestore={() => { setFilePreviewFocus(false); }}
      onClose={closeFilePreview}
      onHandoff={openHandoff}
      onRun={openRunScript}
    />
  );

  // While session hydration is in flight, show a loading screen to prevent
  // the empty state ("New Terminal" button) from flashing before we know
  // whether any sessions exist.
  if (!isHydrated) {
    return <LaunchScreen />;
  }

  // Empty state
  if (sessionPanes.length === 0) {
    return (
      <div className="flex h-wc-app flex-col bg-wc-surface-base text-wc-text-primary" data-testid="workspace-root" data-display-mode={workspace.displayMode}>
        <TopSafeArea testId="workspace-top-edge" containerRef={measureTopChrome}>
          <BannerRegion banners={banners} />
        </TopSafeArea>
        <div className="relative min-h-0 flex-1" data-testid="first-run-journey">
        <div ref={maskBrowserUnderlay} aria-hidden={browserWorkspaceActive || undefined} style={browserUnderlayStyle}
          className="flex h-full items-center justify-center">
          <div className="text-center">
            <h1 className="text-2xl font-semibold mb-4">{t(strings.app.title)}</h1>
            <p className="text-wc-text-muted mb-6">
              {t(strings.workspace.tagline)}
            </p>
            <ActivationSetupCard />
            {hydrationError && (
              <ErrorBanner
                error={hydrationError}
                onDismiss={clearHydrationError}
                onRetry={hydrationError.retry ? () => { window.location.reload(); } : undefined}
                className="mb-4"
              />
            )}
            {/* The open launcher owns its create failure; this is the fallback after it closes. */}
            {!launcherOpen && createError && (
              <ErrorBanner
                error={createError}
                onDismiss={clearError}
                onRetry={createError.retry ? handleRetry : undefined}
                className="mb-4"
              />
            )}
            <Button
              data-testid="new-terminal-button"
              onClick={openLauncher}
              disabled={isCreating}
              size="lg"
            >
              <Plus className="me-2 h-5 w-5" />
              {isCreating ? t(strings.workspace.creating) : t(strings.workspace.newTerminalButton)}
            </Button>
            <div className="mt-4 flex flex-wrap items-center justify-center gap-2">
              <Button data-testid="empty-workspace-browser-targets" variant="ghost"
                onClick={(event) => { openConversationBrowser(undefined, event.currentTarget); }}>
                <Globe className="h-4 w-4" aria-hidden="true" /> Browser &amp; devices
              </Button>
              <Button data-testid="empty-workspace-settings" variant="ghost"
                onClick={() => { workspace.setSettingsModalOpen(true); }}>
                <Settings className="me-2 h-4 w-4" />
                {t(strings.workspace.settingsTitle)}
              </Button>
            </div>
          </div>
        </div>
        {browserWorkspace && <div className="absolute inset-0">{browserWorkspace}</div>}
        </div>
        {machineDrawerSurface}
        <DeferredSurface active={workspace.settingsModalOpen}><SettingsModal
          sessions={sessionPanes}
          onDeleteSession={requestClosePane}
          onStartSessionForMachine={openLauncherForMachine}
          onInstallCapability={installCapability}
        /></DeferredSurface>
        <TerminalLauncher
          open={launcherOpen}
          onClose={closeLauncher}
          onLaunch={requestLaunch}
          isCreating={isCreating}
          createError={launcherOpen ? createError : null}
          onDismissCreateError={clearError}
          onRetryCreateError={createError?.retry ? handleRetry : undefined}
          defaultBackend={defaultBackend}
          defaultPolicy={defaultPolicy}
          availableBackends={availableBackends}
          availableTargets={availableTargets}
          targetCatalog={targetCatalog}
          targetsLoading={targetsLoading}
          onRefreshTargets={refreshTargetCatalog}
          onOpenMachines={openMachines}
          onInstallCapability={installCapability}
          groups={workspaceGroups}
          pendingGroupId={launcherGroupId}
          onDestinationChange={setLauncherGroupId}
          onCreateGroup={createLauncherGroup}
          appearance={launcherAppearance}
          onCreateGroupFromRoles={requestGroupFromRoles}
          initialTarget={launcherInitialTarget}
          onEditShortcuts={openShortcutSettings}
          onEditTemplates={openTemplateSettings}
        />
        <DeferredSurface active={archiveDrawerOpen}><ArchiveDrawer
          open={archiveDrawerOpen}
          initialSessionId={archiveInitialSessionId}
          onClose={closeArchiveDrawer}
          activeSessionId={workspace.activePane}
          onSendToComposer={sendArchivedMessageToComposer}
          onReopened={handleArchiveReopened}
          preferOrphans={archivePreferOrphans}
        /></DeferredSurface>
        <DeferredSurface active={approvalsOpen}><ApprovalsDrawer open={approvalsOpen} onClose={closeApprovals} onActivateSession={openAttentionSession} /></DeferredSurface>
        <WorkspaceHandoffComposer
          open={handoffState !== null}
          onClose={() => { setHandoffState(null); }}
          sourceLabel={handoffState?.sourceLabel ?? ""}
          payload={handoffState?.payload ?? ""}
          panes={workspacePanes}
          lastVisitedBySession={lastVisitedBySession}
          sourceSessionId={handoffState?.sourceSessionId}
          initialSelection={handoffState?.initialSelection}
          onSend={runHandoff}
        />
      </div>
    );
  }

  // Build splitter elements
  const columnSplitters: React.ReactNode[] = [];
  for (let i = 0; i < colFractions.length - 1; i++) {
    const gridCol = String(2 + i * 2);
    columnSplitters.push(
      <GridSplitter
        key={`col-${String(i)}`}
        axis="column"
        gridColumn={gridCol}
        gridRow={`1 / -1`}
        onPointerDown={startResize("column", i)}
        label={`Resize column ${String(i + 1)}`}
      />,
    );
  }

  const rowSplitters: React.ReactNode[] = [];
  for (let i = 0; i < rowFractions.length - 1; i++) {
    const gridRow = String(2 + i * 2);
    rowSplitters.push(
      <GridSplitter
        key={`row-${String(i)}`}
        axis="row"
        gridColumn={`1 / -1`}
        gridRow={gridRow}
        onPointerDown={startResize("row", i)}
        label={`Resize row ${String(i + 1)}`}
      />,
    );
  }

  // Map panes into grid cells
  const isDragging = activeArrangeDrag !== null;
  const paneCells = orderedPanes.map((paneMeta, idx) => {
    const col = idx % layout.columns;
    const row = Math.floor(idx / layout.columns);
    // Grid positions account for splitter tracks: content is at odd positions (1, 3, 5, ...)
    const gridColumn = String(1 + col * 2);
    const gridRow = String(1 + row * 2);

    const isBeingDragged = activeArrangeDrag?.paneId === paneMeta.sessionId;
    const isDropTarget =
      isDragging &&
      !isBeingDragged &&
      activeArrangeDrag.dropIndex === idx;

    return (
      <WorkspacePaneShell
        onRestarted={handleCreatedSession}
        key={paneMeta.sessionId}
        paneMeta={paneMeta}
        layoutMode="grid"
        gridColumn={gridColumn}
        gridRow={gridRow}
        paneIndex={idx}
        isActive={workspace.activePane === paneMeta.sessionId}
        isBeingDragged={isBeingDragged}
        isDropTarget={isDropTarget}
        isTtsSpeaking={isTtsSpeaking && workspace.activePane === paneMeta.sessionId}
        activeSpeakingEventId={workspace.activePane === paneMeta.sessionId ? ttsPlaybackController.activeEventId : null}
        loadingEventId={workspace.activePane === paneMeta.sessionId ? ttsPlaybackController.loadingEventId : null}
        summarizeLevel={ttsPlaybackController.summarizeLevel}
        summarizingEventId={ttsPlaybackController.summarizingEventId}
        getSummarizeError={getPlaybackSummarizeError}
        onClearSummarizeError={clearPlaybackSummarizeError}
        onToggleSummarized={togglePanePlaybackVersion}
        onChangeLevel={changePaneSummarizeLevel}
        selectedVersionForEvent={getSelectedPlaybackVersion}
        playbackFocusRequest={workspace.activePane === paneMeta.sessionId ? playbackFocusRequest : null}
        onActivate={activatePane}
        onOpenBrowserWorkspace={openConversationBrowser}
        onRequestClose={requestClosePane}
        onHandoff={openHandoff}
        onPromoteScratchRun={promoteScratchRun}
        onSendToComposer={stageMessageInComposer}
        onToggleView={handlePaneToggleView}
        onViewSwitchPendingChange={handleViewSwitchPendingChange}
        onStartArrangeDrag={startArrangeDrag}
        onTerminalExit={handleExit}
        onTerminalRef={registerTerminalRef}
        onVoiceStart={startVoiceOnPane}
        onVoiceStop={voiceInput.stopRecording}
        onTtsSpeakingChange={handleTtsSpeakingChange}
        onTtsBackendReasonChange={handleTtsBackendReasonChange}
        onSpeakingEventChange={handlePaneTransportSpeakingEvent}
        onConversationEventReceived={handleConversationEventReceived}
        onNeedsUnlock={handleNeedsUnlock}
        onPlayFromHere={playPaneFromHere}
        onPlayEvent={playPaneEvent}
        onOpenFilePreview={openFilePreview}
        onRunCommand={openRunCommand}
      />
    );
  });

  // With the mobile sidebar closed, this button is the only signal there is —
  // so a manually flagged session has to reach it too, as a dot (it has no
  // count of its own, and a real unread count outranks it).
  const sidebarHasFlagged = orderedPanes.some((pane) => pane.manuallyUnread);
  // h-wc-app maps to var(--wc-app-height, 100dvh) — the actual visible
  // viewport height set by useAppViewport(). This is the root layout
  // container; all descendants use flex to fill this height.
  // See src/hooks/useAppViewport.ts for the full design rationale.
  return (
    <div
      className={cn(
        "flex flex-col bg-wc-surface-base text-wc-text-primary h-wc-app",
        activeViewMode === "messages" && "wc-stable-theme",
      )}
      onPointerDownCapture={(event) => {
        if (event.button !== 0 || !(event.target instanceof Element)) return;
        const handle = event.target.closest<HTMLElement>("[data-rcl-resize-handle]");
        if (handle && handle.getAttribute("aria-disabled") !== "true") {
          // A drag can clear the narrow seam before RCL's movement threshold.
          handle.setPointerCapture(event.pointerId);
        }
      }}
      data-testid="workspace-root"
      data-display-mode={workspace.displayMode}
      data-wc-view-mode={activeViewMode}
    >
      {/* Floating toolbar — hidden on mobile tab mode where TabBar
       * already provides the plus button and we move settings there. */}
      <FloatingToolbar
        topInset={toolbarTopInset}
        reservedInlineEnd={filePreviewRequest && !isMobile ? effectiveFilePreviewWidth : 0}
        // Phones already drop it in tab-like modes. Sidebar mode drops it as
        // soon as the composer bar is on screen, because then every action it
        // held lives in the sidebar header (new / machines / profile) or the
        // bar itself (AI / expand / voice) — leaving nothing unique to show.
        hidden={
          Boolean(browserWorkspace) || filePreviewFocus || (isMobile && isTabLikeMode)
          || (workspace.displayMode === "sidebar" && composerBarVisible)
        }
        // Tab-like layouts carry their own new-session control (tab strip,
        // sidebar header), and the bottom composer bar owns AI / expand /
        // voice whenever it is on screen. Trimming both keeps the floating
        // bar to what only it can offer, instead of repeating them.
        showNewAction={!isTabLikeMode}
        showComposerActions={!composerBarVisible}
        onOpenSettings={() => { workspace.setSettingsModalOpen(true); }}
        onOpenApprovals={openApprovals}
        approvalsPendingCount={approvalsPendingCount}
        showApprovals={workspace.displayMode !== "sidebar"}
        onOpenAi={() => { workspace.setAiModalOpen(true); }}
        onNewTerminal={handleNewTerminal}
        onOpenLauncher={openLauncher}
        onExpandComposer={openComposer}
        isCreating={isCreating}
        voiceSupported={voiceSupported}
        onVoiceRequestMode={voiceModeRequest}
        voicePreparing={voiceInput.isPreparing}
        voiceRecording={voiceInput.isRecording}
        voicePersistentMode={voiceInput.persistentMode}
        voiceListening={voiceInput.isListening}
        voicePassive={voiceInput.isPassive}
        voiceTranscribing={voiceInput.isTranscribing}
        voiceError={voiceInput.error}
        voiceLevel={voiceInput.audioLevel}
        voiceActivity={voiceInput.voiceActivity}
        voiceBackend={voiceInput.backend}
        voiceCapabilityReason={voiceInput.capabilityReason}
        voiceOperatorCommand={voiceInput.operatorCommand}
        onVoicePrepare={voiceInput.prepareRecording}
        onVoiceStart={handleVoiceStart}
        onVoiceStop={handleVoiceStop}
        onVoiceExitPassive={voiceInput.exitPassiveMode}
      />

      <TopSafeArea testId="workspace-top-edge" containerRef={measureTopChrome}>
        <BannerRegion banners={banners} />
        {workspace.displayMode !== "sidebar" && (
          <div className="wc-chrome-surface wc-chrome-fg flex justify-end border-b border-wc-default px-2">
            <Button data-testid="workspace-browser-targets" variant="ghost" size="sm"
              onClick={(event) => { openConversationBrowser(undefined, event.currentTarget); }}>
              <Globe className="h-4 w-4" aria-hidden="true" /> Browser &amp; devices
            </Button>
          </div>
        )}

        {/* Tab bar (only in tabs mode) */}
        {workspace.displayMode === "tabs" && (
          <Profiler id="TabBar" onRender={onProfilerRender}>
          <TabBar
            panes={orderedPanes}
            activePane={workspace.activePane}
            onNewTerminal={handleNewTerminal}
            onOpenLauncher={openLauncher}
            onClosePane={requestClosePane}
            onDeletePanePermanently={requestPermanentDelete}
            isCreating={isCreating}
            onStartRole={startRoleFromSurface}
            onOpenRoleMenu={openRoleMenu}
            trailingActions={isMobile ? (
              <Button
                data-testid="tabbar-settings"
                variant="ghost"
                size="icon"
                shape="square"
                className="h-11 w-11 shrink-0 mx-1 self-center md:h-7 md:w-7"
                onClick={() => { workspace.setSettingsModalOpen(true); }}
                title={t(strings.workspace.settingsTitle)}
              >
                <Settings className="h-4 w-4" />
              </Button>
            ) : undefined}
          />
          </Profiler>
        )}

        {workspace.displayMode === "sidebar" && (
          <div
            data-testid="workspace-sidebar-topbar"
            className="wc-chrome-surface wc-chrome-fg flex h-11 shrink-0 items-center gap-2 border-b border-wc-default ps-[max(0.5rem,var(--wc-safe-left,0px))] pe-[max(0.5rem,var(--wc-safe-right,0px))] md:hidden"
          >
            <div data-testid="workspace-sidebar-toggle-control" className="relative h-11 w-[4.5rem] shrink-0">
              <Button
                ref={mobileSidebarToggle}
                data-testid="workspace-sidebar-toggle"
                variant="ghost"
                size="icon"
                shape="square"
                className="h-11 w-11"
                onClick={() => { setMobileSidebarOpen(true); }}
                title={t(strings.sessionSidebar.open)}
              >
                <Menu className="h-4 w-4" />
              </Button>
              <WorkspaceUnreadBadge panes={orderedPanes} flagged={sidebarHasFlagged} />
            </div>
            <div
              data-testid="workspace-sidebar-active-title"
              className={cn("min-w-0 flex-1 select-none font-medium touch-manipulation",
                browserWorkspace ? "text-xs leading-tight min-[375px]:text-sm" : "truncate text-sm")}
              title={browserWorkspace ? t(strings.workspaceTargetPicker.title.targets) : activeSidebarPane?.name ?? t(strings.sessionSidebar.title)}
              {...(!browserWorkspace && activeSidebarPane
                ? sidebarHeaderPressGesture.getGestureHandlers(activeSidebarPane.sessionId)
                : {})}
            >
              {browserWorkspace ? t(strings.workspaceTargetPicker.title.targets) : activeSidebarPane?.name ?? t(strings.sessionSidebar.title)}
            </div>
            {!browserWorkspace && activeSidebarPane && <WorkspaceUnreadBadge panes={[activeSidebarPane]} activeSessionId={activeSidebarPane.sessionId} />}
            <Button
              variant="ghost"
              size="icon"
              shape="square"
              className="h-8 w-8"
              disabled={isCreating}
              onClick={() => {
                if (workspace.plusButtonBehavior === "launcher") {
                  openLauncher();
                } else {
                  void handleLaunch();
                }
              }}
              title={workspace.plusButtonBehavior === "launcher" ? t(strings.floatingToolbar.launcherFirstTitle) : t(strings.floatingToolbar.terminalFirstTitle)}
            >
              <Plus className="h-4 w-4" />
            </Button>
            <Button
              variant="ghost"
              size="icon"
              shape="square"
              className="h-8 w-8"
              onClick={() => { workspace.setSettingsModalOpen(true); }}
              title={t(strings.workspace.settingsTitle)}
            >
              <Settings className="h-4 w-4" />
            </Button>
            {/* Persistent mobile access to the approvals inbox. It stays on the
                bar always so history is reachable, but carries weight only when
                a decision is pending: muted while idle, accent-coloured with a
                count badge when something needs the operator. */}
            <AttentionInboxButton
              testId="workspace-approvals"
              approvalsPendingCount={approvalsPendingCount}
              onOpen={openApprovals}
              className="h-8 w-8"
              shape="square"
            />
          </div>
        )}
      </TopSafeArea>

      {/* Main content area */}
      {isTabLikeMode ? (
        <div
          ref={workspace.displayMode === "sidebar" ? sidebarLayoutRef : undefined}
          className="flex flex-1 min-w-0 min-h-0 overflow-hidden"
        >
          {workspace.displayMode === "sidebar" && (
            <div id="workspace-sessions-sidebar" className={browserWorkspaceActive && !isMobile && browserSidebarCollapsed ? "hidden" : "contents"}>
            <Profiler id="SessionSidebar" onRender={onProfilerRender}>
            <WorkspaceSessionSidebar
              navigation={{ panes: orderedPanes, groups: workspace.groups, roles: workspace.roles,
                activePane: browserWorkspace ? null : workspace.activePane, viewModes: conversationViewModes, lastVisitedBySession,
                sortMode: workspace.sidebarSortMode, originBySession }}
              containerRef={sidebarLayoutRef}
              isMobile={isMobile}
              mobileOpen={mobileSidebarOpen}
              isCreating={isCreating}
              onCloseMobile={() => { setMobileSidebarOpen(false); }}
              onOpenBrowserWorkspace={openBrowserWorkspace}
              browserWorkspaceActive={Boolean(browserWorkspace)}
              onOpenApprovals={openApprovals}
              approvalsPendingCount={approvalsPendingCount}
              onOpenMobile={() => { setMobileSidebarOpen(true); }}
              onActivatePane={activateSidebarPane}
              onClosePane={requestClosePane}
              onDeletePanePermanently={requestPermanentDelete}
              onNewTerminal={handleNewTerminal}
              onOpenLauncher={openLauncher}
              onNewSessionInGroup={handleNewSessionInGroup}
          onStartRole={startRoleFromSurface}
          onHandoffToRole={handoffToRole}
          onOpenRoleMenu={openRoleMenu}
              onOpenArchiveDrawer={(sessionId) => {
                setMobileSidebarOpen(false);
                setArchiveInitialSessionId(sessionId ?? null);
                setArchiveDrawerOpen(true);
              }}
            />
            </Profiler>
            </div>
          )}
          {/* Tab-like modes: stacked panes with hidden inactive panes */}
          <div ref={filePreviewAreaRef} className="relative flex min-w-0 flex-1 min-h-0 overflow-hidden">
          <div className="relative flex min-w-0 flex-1 flex-col overflow-hidden">
          {/* These view actions occupy chrome above the pane. Keeping them in
           * normal flow gives the terminal its full unobscured content area. */}
          {activeViewMode === "terminal" && workspace.activePane && (
            <div
              data-testid="workspace-pane-actions"
              role="toolbar"
              aria-label={t(strings.workspace.terminalViewControls)}
              aria-hidden={browserWorkspaceActive || undefined}
              hidden={browserWorkspaceActive}
              className="wc-chrome-surface wc-chrome-fg z-wc-chrome-raised flex h-11 shrink-0 items-center justify-end gap-1.5 border-b border-wc-default pe-2"
            >
              {browserViewButton}
              {workspace.panes.find((pane) => pane.sessionId === workspace.activePane)?.supportsMessagesView && viewToggleButton}
            </div>
          )}
          <div ref={maskBrowserUnderlay} aria-hidden={browserWorkspaceActive || undefined} style={browserUnderlayStyle}
            className={cn("relative min-h-0 min-w-0 flex-1 overflow-hidden", filePreviewFocus && "invisible")}>
            {orderedPanes.filter((paneMeta) => mountedTabSessions.has(paneMeta.sessionId)).map((paneMeta) => {
              return (
                <WorkspacePaneShell
        onRestarted={handleCreatedSession}
                  key={paneMeta.sessionId}
                  paneMeta={paneMeta}
                  layoutMode="tabs"
                  isActive={paneMeta.sessionId === workspace.activePane}
                  isVisible={paneMeta.sessionId === workspace.activePane}
                  isTtsSpeaking={isTtsSpeaking && workspace.activePane === paneMeta.sessionId}
                  activeSpeakingEventId={workspace.activePane === paneMeta.sessionId ? ttsPlaybackController.activeEventId : null}
                  loadingEventId={workspace.activePane === paneMeta.sessionId ? ttsPlaybackController.loadingEventId : null}
                  summarizeLevel={ttsPlaybackController.summarizeLevel}
                  summarizingEventId={ttsPlaybackController.summarizingEventId}
                  getSummarizeError={getPlaybackSummarizeError}
                  onClearSummarizeError={clearPlaybackSummarizeError}
                  onToggleSummarized={togglePanePlaybackVersion}
                  onChangeLevel={changePaneSummarizeLevel}
                  selectedVersionForEvent={getSelectedPlaybackVersion}
                  playbackFocusRequest={workspace.activePane === paneMeta.sessionId ? playbackFocusRequest : null}
                  onActivate={activatePane}
                  onRequestClose={requestClosePane}
                  onHandoff={openHandoff}
                  onPromoteScratchRun={promoteScratchRun}
                  onSendToComposer={stageMessageInComposer}
                  onToggleView={handlePaneToggleView}
                  onViewSwitchPendingChange={handleViewSwitchPendingChange}
                  messagesToolbarTrailingAction={activeViewMode === "messages" && paneMeta.sessionId === workspace.activePane ? <>{browserViewButton}{viewToggleButton}</> : undefined}
                  onTerminalExit={handleExit}
                  onTerminalRef={registerTerminalRef}
                  onVoiceStart={startVoiceOnPane}
                  onVoiceStop={voiceInput.stopRecording}
                  onTtsSpeakingChange={handleTtsSpeakingChange}
                  onTtsBackendReasonChange={handleTtsBackendReasonChange}
                  onSpeakingEventChange={handlePaneTransportSpeakingEvent}
                  onConversationEventReceived={handleConversationEventReceived}
                  onNeedsUnlock={handleNeedsUnlock}
                  onPlayFromHere={playPaneFromHere}
                  onPlayEvent={playPaneEvent}
                  onOpenFilePreview={openFilePreview}
                  onRunCommand={openRunCommand}
                />
              );
            })}
          </div>
          {browserWorkspace && <div className="absolute inset-0">{browserWorkspace}</div>}
          </div>
          {!isMobile && filePreview}
          </div>
        </div>
      ) : (
        /* Grid mode: original grid layout with minimap */
        <div ref={filePreviewAreaRef} className="relative flex flex-1 min-w-0 min-h-0 overflow-hidden">
          <div className="relative min-w-0 flex-1 overflow-hidden">
          <div ref={maskBrowserUnderlay} aria-hidden={browserWorkspaceActive || undefined} style={browserUnderlayStyle}
            className={cn("absolute inset-0 overflow-hidden", filePreviewFocus && "invisible")}>
          <div
            ref={scrollContainerRef}
            className={cn("absolute inset-0 overflow-auto wc-hide-scrollbar", workspace.isMinimapVisible && "right-[34px]")}
          >
            <div
              ref={gridRef}
              data-testid="pane-grid"
              className={cn(
                "grid gap-0 p-1",
                isDragging && "select-none cursor-grabbing [&_.xterm]:pointer-events-none",
              )}
              style={{
                gridTemplateColumns: colTemplate,
                gridTemplateRows: rowTemplate,
                height: `${String(minimumGridHeightPx)}px`,
                minHeight: `${String(minimumGridHeightPx)}px`,
              }}
            >
              {paneCells}
              {columnSplitters}
              {rowSplitters}
            </div>
          </div>

          {/* Minimap (only in grid mode) */}
          <WorkspaceMinimap scrollRef={scrollContainerRef} rowCount={layout.rows} />
          </div>
          {browserWorkspace && <div className="absolute inset-0">{browserWorkspace}</div>}
          </div>
          {!isMobile && filePreview}
        </div>
      )}

      {isMobile && filePreview}

      {runScriptRequest && <RunScriptDialog path={runScriptRequest.path} text={runScriptRequest.text} onClose={() => { setRunScriptRequest(null); }} onRun={runScript} />}
      {runCommandRequest && <RunCommandDialog command={runCommandRequest.command} workingDir={runCommandRequest.workingDir} onClose={() => { setRunCommandRequest(null); }} onRun={runCommand} />}

      {/* Bottom bar */}
      <div className={cn("relative z-wc-chrome shrink-0", browserWorkspace && "hidden")}>
        {/* Playback pill: floats over the pane above the toolbar and takes no
         * layout height. Workspace passes who is speaking; the pill reads the
         * position from the pane's transport itself. */}
        {(() => {
          if (pillState === "hidden") return null;
          const context = ttsPlaybackController.buildPillContext(
            workspace.activePane,
            workspace.autoTtsEnabled,
            { isSpeaking: isTtsSpeaking, isPaused: isTtsPaused },
          );
          if (!context?.event || !context.sessionId) return null;
          const sessionId = context.sessionId;
          const activeEvent = context.event;
          const hasOriginal = (activeEvent.originalSpeechParagraphs?.length ?? 0) > 0;
          const canRequestSummarize = activeEvent.role === "assistant";
          return (
            <div
              className="pointer-events-none absolute inset-x-0 bottom-full mb-3 flex justify-center px-4"
              style={liftPillOverReader ? { marginBottom: "calc(0.75rem + var(--wc-reader-footer-h))" } : undefined}
            >
              <PlaybackPill
                sessionId={sessionId}
                event={activeEvent}
                expanded={pillState === "expanded"}
                onExpandedChange={(expanded) => { setPillState(expanded ? "expanded" : "collapsed"); }}
                isSpeaking={isTtsSpeaking}
                isLoading={ttsPlaybackController.loadingEventId === activeEvent.id}
                queuedAfter={Math.max(0, context.queueLength - context.queueIndex - 1)}
                canPrevious={context.queueIndex > 0}
                canNext={context.queueIndex < context.queueLength - 1}
                voiceName={ttsVoiceName}
                backendReason={ttsBackendPreference === "auto" ? ttsBackendReason : undefined}
                summarize={{
                  isSummarized: context.version === "active" && hasOriginal,
                  hasOriginalVersion: hasOriginal,
                  canSummarize: canRequestSummarize,
                  isSummarizing: ttsPlaybackController.summarizingEventId === activeEvent.id,
                  currentLevel: ttsPlaybackController.summarizeLevel,
                  onToggleSummarized: hasOriginal
                    ? (useSummarized) => { ttsPlaybackController.toggleVersion(sessionId, activeEvent.id, useSummarized); }
                    : undefined,
                  onChangeLevel: canRequestSummarize
                    ? (level) => { ttsPlaybackController.changeSummarizeLevel(sessionId, activeEvent.id, level); }
                    : undefined,
                }}
                onPause={() => {
                  ttsPlaybackController.pausePlayback(sessionId);
                  handleTtsPause();
                }}
                onResume={() => {
                  ttsPlaybackController.resumePlayback(sessionId);
                  // In replay nothing is loaded to resume; the controller starts it again.
                  if (isTtsSpeaking) handleTtsResume();
                }}
                onSeek={handleTtsSeek}
                onPrevious={() => { ttsPlaybackController.previousTrack(sessionId); }}
                onNext={() => { ttsPlaybackController.nextTrack(sessionId); }}
                onStop={() => {
                  ttsPlaybackController.stopPlayback(sessionId);
                  setPillState("hidden");
                }}
                onJumpToMessage={() => { ttsPlaybackController.focusCurrentEvent(workspace.activePane); }}
                onSetPlaybackRate={handleTtsSetPlaybackRate}
                onSetVolume={handleTtsSetVolume}
                onSetMuted={handleTtsSetMuted}
              />
            </div>
          );
        })()}
        {/* Mobile toolbar */}
        <MobileToolbar
          ref={mobileToolbarRef}
          visible={composerBarVisible}
          onInput={handleSendToTerminal}
          subscribeInputSettled={handleSubscribeInputSettled}
          awaitOffset={handleAwaitInputOffset}
          subscribePendingInput={handleSubscribePendingInput}
          getPendingInputSnapshot={handleGetPendingInputSnapshot}
          discardPendingInput={handleDiscardPendingInput}
          discardAllPendingInput={handleDiscardAllPendingInput}
          flushPendingInputNow={handleFlushPendingInputNow}
          // In Messages the terminal is off screen: a send keeps focus in the bar.
          onFocusTerminal={activeViewMode === "terminal" ? handleFocusTerminal : undefined}
          activeSessionId={workspace.activePane}
          draft={composerDraft}
          onExpandComposer={openComposer}
          voice={{
            supported: voiceSupported,
            onRequestVoiceMode: voiceModeRequest,
            preparing: voiceInput.isPreparing,
            recording: voiceInput.isRecording,
            persistentMode: voiceInput.persistentMode,
            listening: voiceInput.isListening,
            passive: voiceInput.isPassive,
            transcribing: voiceInput.isTranscribing,
            error: voiceInput.error,
            level: voiceInput.audioLevel,
            activity: voiceInput.voiceActivity,
            partialTranscript: voiceInput.partialTranscript,
            partialTranscriptRole: voiceInput.partialTranscriptRole,
            backend: voiceInput.backend,
            capabilityReason: voiceInput.capabilityReason,
            operatorCommand: voiceInput.operatorCommand,
            onPrepare: voiceInput.prepareRecording,
            onStart: handleVoiceStart,
            onStop: handleVoiceStop,
            onExitPassive: voiceInput.exitPassiveMode,
            commandSuggestion: voiceInput.commandSuggestion,
            onCommandConfirm: handleVoiceCommandConfirm,
            onCommandDismiss: handleVoiceCommandDismiss,
          }}
          onUploadImage={handleMobileUploadImage}
          onOpenAi={() => { workspace.setAiSuggestActive(!workspace.aiSuggestActive); }}
          onAiSuggestExecute={(cmd) => {
            handleSendToTerminal(cmd, "bulk_text");
            mobileToolbarRef.current?.clearInput();
            workspace.setAiSuggestActive(false);
          }}
          isTtsSpeaking={isTtsSpeaking}
          onTtsStop={handleTtsStop}
          viewMode={activeViewMode}
        />
      </div>

      {/* Full-screen composer — a portaled DrawerShell overlay shared by mobile
          (corner expand) and desktop (toolbar button + shortcut). It overlays
          the pane, so the xterm terminal stays mounted and never reflows. */}
      <FullScreenComposer
        open={composerOpen}
        onClose={closeComposer}
        draft={composerDraft}
        onInput={handleSendToTerminal}
        subscribeInputSettled={handleSubscribeInputSettled}
        awaitOffset={handleAwaitInputOffset}
        onFocusTerminal={handleFocusTerminal}
        interimTranscript={voiceInput.partialTranscript}
        interimTranscriptRole={voiceInput.partialTranscriptRole}
        agentVoiceActive={voiceInput.backend === "agent" && voiceInput.isActive}
        agentVoicePreparing={voiceInput.backend === "agent" && voiceInput.isPreparing}
        onEndAgentVoice={handleVoiceStop}
        attachments={composerAttachments.attachments}
        onAttachFiles={composerAttachments.addFiles}
        hostSessionId={workspace.activePane ?? undefined}
        onAttachHostPaths={composerAttachments.addHostPaths}
        onRemoveAttachment={composerAttachments.removeFile}
        resolveAttachmentPaths={resolveComposerAttachmentPaths}
        onClearAttachments={composerAttachments.clearAll}
        mic={
          <VoiceMicButton
            testId="voice-mic-btn"
            supported={voiceSupported}
            onRequestVoiceMode={voiceModeRequest}
            isPreparing={voiceInput.isPreparing}
            isRecording={voiceInput.isRecording}
            persistentMode={voiceInput.persistentMode}
            isListening={voiceInput.isListening}
            isPassive={voiceInput.isPassive}
            isTranscribing={voiceInput.isTranscribing}
            error={voiceInput.error}
            audioLevel={voiceInput.audioLevel}
            voiceActivity={voiceInput.voiceActivity}
            backend={voiceInput.backend}
            onPrepare={voiceInput.prepareRecording}
            onStart={handleVoiceStart}
            onStop={handleVoiceStop}
            onExitPassive={voiceInput.exitPassiveMode}
            // In the composer the mic is a primary, high-frequency action, so
            // give it a large tap target: the wrapper is a flex box that
            // stretches to the row height (= send button height), the button
            // fills it, min-width keeps it as wide as Send, and the icon is
            // enlarged to suit the bigger button.
            className="flex min-w-[5.5rem]"
            buttonClassName="flex w-full items-center justify-center"
            style={{ inlineSize: "100%", blockSize: "auto", alignSelf: "stretch" }}
            iconClassName="h-5 w-5"
          />
        }
      />

      <VoiceModeMenu
        anchor={voiceModeAnchor}
        nativeAvailable={voiceInput.native.capability.available}
        nativeChecking={voiceInput.native.isChecking}
        onChoose={chooseVoiceMode}
        onClose={() => { setVoiceModeAnchor(null); }}
        onReconnect={voiceInput.native.error || voiceInput.needsRouteSelection ? voiceInput.native.reconnect : undefined}
      />

      {/* Toolbar attach source menu — shown in place where the toolbar button
          was tapped, so the compose dialog only opens once a file is picked. */}
      <AttachSourceMenu
        open={toolbarAttachPosition !== null}
        onOpenChange={(next) => { if (!next) setToolbarAttachPosition(null); }}
        position={toolbarAttachPosition ?? undefined}
        onFilesPicked={handleToolbarAttachFiles}
        hostSessionId={workspace.activePane ?? undefined}
        onHostPathsPicked={handleToolbarAttachHostPaths}
        testIdPrefix="toolbar"
      />

      {/* Terminal Launcher */}
      <TerminalLauncher
        open={launcherOpen}
        onClose={closeLauncher}
        onLaunch={requestLaunch}
        isCreating={isCreating}
        createError={launcherOpen ? createError : null}
        onDismissCreateError={clearError}
        onRetryCreateError={createError?.retry ? handleRetry : undefined}
        defaultBackend={defaultBackend}
        defaultPolicy={defaultPolicy}
        availableBackends={availableBackends}
        availableTargets={availableTargets}
        targetCatalog={targetCatalog}
        targetsLoading={targetsLoading}
        onRefreshTargets={refreshTargetCatalog}
        onOpenMachines={openMachines}
        onInstallCapability={installCapability}
        groups={workspaceGroups}
        pendingGroupId={launcherGroupId}
        onDestinationChange={setLauncherGroupId}
        onCreateGroup={createLauncherGroup}
        appearance={launcherAppearance}
        onCreateGroupFromRoles={requestGroupFromRoles}
        initialTarget={launcherInitialTarget}
        onEditShortcuts={openShortcutSettings}
        onEditTemplates={openTemplateSettings}
      />

      {machineDrawerSurface}

      {/* Settings Modal */}
      <DeferredSurface active={workspace.settingsModalOpen}><SettingsModal
        sessions={sessionPanes}
        onDeleteSession={requestClosePane}
        onStartSessionForMachine={openLauncherForMachine}
        onInstallCapability={installCapability}
      /></DeferredSurface>

      {/* Appearance Modal */}
      <DeferredSurface active={workspace.appearanceModalPane !== null}><AppearanceModal /></DeferredSurface>

      {/* Manage Groups drawer (opened from TabBar / SessionSidebar menus) */}
      <ManageGroupsDrawer />

      {/* Rendered once, here: both the sidebar and the tab strip open the
          group menu, and a dialog owned by whichever one was clicked would
          be two implementations of the same consequences. Closing a session
          goes through the SAME handler the tab menu's Close uses, so it
          archives rather than destroys and the archive drawer can reopen it. */}
      <CloseGroupDialog onCloseGroup={closeGroup} onCloseSession={(sessionId) => { void handleRequestClose(sessionId); }} />

      {/* Handoff: one generic verb, reachable from every surface that has a
          payload worth moving. */}
      <WorkspaceHandoffComposer
        open={handoffState !== null}
        onClose={() => { setHandoffState(null); }}
        sourceLabel={handoffState?.sourceLabel ?? ""}
        payload={handoffState?.payload ?? ""}
        panes={workspacePanes}
        lastVisitedBySession={lastVisitedBySession}
        sourceSessionId={handoffState?.sourceSessionId}
        initialSelection={handoffState?.initialSelection}
        onSend={runHandoff}
      />

      <GroupUndoBanner
        onUndo={restoreClosedGroup}
        onRetryClose={closeGroup}
        onDismiss={dismissClosedGroupUndo}
      />

      {roleMenu && (
        <RoleMenu
          role={roleMenu.role}
          position={roleMenu.position}
          onStart={(role) => { setRoleMenu(null); startRoleFromSurface(role); }}
          onRename={(role) => {
            setRoleMenu(null);
            setRoleEditor({ role, field: "label", value: role.label });
          }}
          onEditPrompt={(role) => {
            setRoleMenu(null);
            setRoleEditor({ role, field: "incomingPrompt", value: role.incomingPrompt });
          }}
          onDelete={(role) => { setRoleMenu(null); void removeRole(role.id).catch(() => {}); }}
          onDismiss={() => { setRoleMenu(null); }}
        />
      )}
      {roleEditor && <form className="fixed bottom-4 end-4 z-wc-modal grid w-[min(32rem,calc(100vw-2rem))] gap-3 rounded-xl border border-wc-default bg-wc-panel p-4 text-wc-primary shadow-xl" aria-label={roleEditor.field === "label" ? t(strings.roles.roleLabel) : t(strings.roles.roleIncomingPromptHint)} onSubmit={(event) => {
        event.preventDefault();
        void updateRole(roleEditor.role.id, roleEditor.field === "label" ? { label: roleEditor.value.trim() } : { incomingPrompt: roleEditor.value }).catch(() => {});
        setRoleEditor(null);
      }}>
        <h2 className="text-base font-semibold">{roleEditor.field === "label" ? t(strings.roles.roleLabel) : t(strings.roles.roleIncomingPromptHint)}</h2>
        {roleEditor.field === "label" ? <Input autoFocus aria-label={t(strings.roles.roleLabel)} value={roleEditor.value} onChange={(event) => setRoleEditor({ ...roleEditor, value: event.target.value })} /> : <textarea autoFocus aria-label={t(strings.roles.roleIncomingPromptHint)} rows={8} value={roleEditor.value} onChange={(event) => setRoleEditor({ ...roleEditor, value: event.target.value })} className="w-full rounded-lg border border-wc-default bg-wc-surface-input p-3 text-sm text-wc-text-primary" />}
        <div className="flex justify-end gap-2"><Button type="button" variant="secondary" onClick={() => setRoleEditor(null)}>Cancel</Button><Button type="submit" disabled={roleEditor.field === "label" && !roleEditor.value.trim()}>Save</Button></div>
      </form>}

      <DeferredSurface active={archiveDrawerOpen}><ArchiveDrawer
        open={archiveDrawerOpen}
        initialSessionId={archiveInitialSessionId}
        onClose={closeArchiveDrawer}
        activeSessionId={workspace.activePane}
        onSendToComposer={sendArchivedMessageToComposer}
        onReopened={handleArchiveReopened}
        preferOrphans={archivePreferOrphans}
      /></DeferredSurface>
      <DeferredSurface active={approvalsOpen}><ApprovalsDrawer open={approvalsOpen} onClose={closeApprovals} onActivateSession={openAttentionSession} /></DeferredSurface>

      {/* AI Modal */}
      <AiInput onExecute={(cmd) => { handleSendToTerminal(cmd, "bulk_text"); }} />

      {/* Permanent deletion remains explicit and confirmation-backed. */}
      <AlertDialog
        open={pendingDelete !== null}
        title={t(strings.confirmDelete.title)}
        description={t(strings.confirmDelete.body, {
          name: workspace.panes.find((p) => p.sessionId === pendingDelete)?.name ?? "terminal",
        })}
        cancelLabel={t(strings.confirmDelete.cancel)}
        confirmLabel={t(strings.confirmDelete.confirm)}
        destructive
        status={pendingDeleteFailure ? "error" : "default"}
        errorMessage={pendingDeleteFailure
          ? [pendingDeleteFailure.message, pendingDeleteFailure.recovery, errorReference(pendingDeleteFailure)].filter(Boolean).join(" · ")
          : undefined}
        onConfirm={handleConfirmDelete}
        onCancel={() => { setPendingDelete(null); setPendingDeleteFailure(null); }}
        testIdPrefix="confirm-delete-session"
      />

      {archiveUndo && (
        <div
          role="status"
          data-testid="archive-undo-toast"
          className="fixed bottom-4 start-1/2 z-wc-toast flex -translate-x-1/2 items-center gap-3 rounded-xl border border-wc-default bg-wc-panel px-4 py-3 text-sm text-wc-primary shadow-xl"
        >
          {archiveUndoFailure?.sessionId === archiveUndo.sessionId
            ? <ErrorBanner
                error={archiveUndoFailure.error}
                onDismiss={dismissArchiveUndo}
                onRetry={archiveUndoFailure.error.retry ? () => { void handleUndoArchive(); } : undefined}
                className="max-w-xl"
              />
            : <>
                <span>{t(strings.archiveToast.archived, { name: archiveUndo.pane.name })}</span>
                <button
                  type="button"
                  disabled={archiveUndoPending}
                  className="font-semibold text-wc-accent hover:underline disabled:opacity-60"
                  onClick={() => void handleUndoArchive()}
                >
                  {t(strings.archiveToast.undo)}
                </button>
              </>}
        </div>
      )}
    </div>
  );
}
