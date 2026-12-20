import { usePortalComposer } from "../hooks/usePortalComposer";
import { useChromeTabShare } from "../features/desktop/useChromeTabShare";
import { watchBrowserAccess } from "../api/browserAccess";
import { defaultPaneName } from "../lib/paneName";
import { RunPanel } from "./RunPanel";
import { chromeTheme } from "@vrooli/react-component-library/ChromeTheme";
// DOC: docs/concepts/ARCHITECTURE.md#system-layers
// DOC: docs/internal/SEAMS.md#1-entry-presentation
import { lazy, Profiler, Suspense, useState, useCallback, useEffect, useLayoutEffect, useMemo, useRef } from "react";
import { ArrowLeft, ArrowRightLeft, Ellipsis, FolderTree, Globe, Inbox, Loader2, Menu, MessageSquareText, MonitorSmartphone, PanelRightOpen, Plus, Settings, SquareTerminal, TerminalSquare, X } from "lucide-react";
import { useShallow } from "zustand/react/shallow";
import { useTranslation } from "react-i18next";
import { useLocation, useNavigate } from "react-router-dom";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { strings } from "../consts/strings";

import { onProfilerRender } from "../lib/profiler";
import { ARCHIVE_UNDO_WINDOW_MS, useSessionManager } from "../hooks/useSessionManager";
import { useGlobalEventStream } from "../hooks/useGlobalEventStream";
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
import { cn } from "../lib/classnames";
import { ACTION_FAILURE_NOTICE_EVENT, errorReference, logActionFailure, type ActionFailureNotice, type ErrorInfo } from "../lib/errors";
import { Button } from "@vrooli/react-component-library/Button/2";
import { SidePagePanel } from "./SidePagePanel";
import PaneChooser from "./PaneChooser";
import PaneSwitchMenu, { type PaneHistoryOption, type PaneSwitchOption } from "./PaneSwitchMenu";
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
import TerminalLauncher from "./TerminalLauncher";
import { useArchiveRepair } from "./launcher/useArchiveRepair";
import MobileToolbar from "./MobileToolbar";
import { isMobileLayout, sidePaneOverlay } from "../lib/layout";
import type { MobileToolbarHandle } from "./MobileToolbar";
import AiInput from "./AiInput";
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
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import { AlertDialog } from "@vrooli/react-component-library/AlertDialog/2";
import { Input } from "@vrooli/react-component-library/Input/1";
import WorkspacePaneShell from "./WorkspacePaneShell";
import { WorkspaceSessionSidebar, WorkspaceUnreadBadge } from "./SessionSidebar";
import type { BrowserWorkspaceDestination } from "../features/desktop/ManagedBrowserWorkspace";
import { PlaybackPill, type PillState } from "./tts/PlaybackPill";
import type { SummarizeErrorState } from "../types/summarize";
import TopSafeArea from "./TopSafeArea";
import { getFirstUnreadReply, getSessionUnreadCount, useConversationStore } from "../stores/useConversationStore";
import { useMessagesViewStore, type PaneViewMode } from "../stores/useMessagesViewStore";
import RunScriptDialog from "./file-preview/RunScriptDialog";
import RunCommandDialog from "./file-preview/RunCommandDialog";
import WorkspaceFilePreview from "./file-preview/WorkspaceFilePreview";
import { FILE_PREVIEW_MAX_WIDTH, fitFilePreviewWidth, useFilePreviewStore } from "../stores/useFilePreviewStore";
import type { PreviewSourceContext } from "@vrooli/file-viewer";
import { resolveSessionPath } from "../api/filePreview";
import { ARTIFACT_VIEWER_MIN_WIDTH, ARTIFACT_WORKSPACE_MIN_WIDTH } from "@vrooli/file-viewer";
import { getTransport, usePlaybackPaused } from "../domains/tts-playback/transport";
import { useTtsPlaybackController } from "../domains/tts-playback/useTtsPlaybackController";
import { setupMediaSession } from "../domains/tts-playback/mediaSession";
import { useTabLikeNavigationShortcuts } from "../hooks/useTabLikeNavigationShortcuts";
import { attentionPath, archivePath, parseSidePane, parseWorkspaceRoute, sessionPath, settingsPath, withSidePane, loadLastWorkspaceRoute, saveLastWorkspaceRoute, type SidePage, type SidePaneState } from "../lib/workspaceRoutes";

const FleetDrawer = lazy(() => import("./fleet/FleetDrawer"));
const SettingsPage = lazy(() => import("./SettingsPage"));
const AppearanceModal = lazy(() => import("./AppearanceModal"));
const ArchiveDrawer = lazy(() => import("./ArchiveDrawer"));
const ApprovalsDrawer = lazy(() => import("./approvals/ApprovalsDrawer"));
const ManagedBrowserWorkspace = lazy(() => import("../features/desktop/ManagedBrowserWorkspace").then(({ ManagedBrowserWorkspace: Surface }) => ({ default: Surface })));
const SIDEBAR_HEADER_LONG_PRESS_MS = 500;
const SIDEBAR_HEADER_PRESS_MOVE_THRESHOLD = 8;

type PaneHistoryEntry =
  | { kind: "new"; label: string }
  | { kind: "session"; sessionId: string; view?: PaneViewMode; label: string }
  | { kind: "devices"; sessionId?: string; preferAgentBrowser?: boolean; label: string }
  | { kind: "files"; sessionId: string; path: string; source: PreviewSourceContext; label: string }
  | { kind: "temp"; runId?: string; label: string }
  | { kind: "settings"; section?: string; label: string }
  | { kind: "attention"; filter?: string; itemId?: string; label: string };

type MainOverride =
  | { kind: "files"; request: { sessionId: string; path: string; source: PreviewSourceContext } }
  | { kind: "temp"; runId: string };

function pathBasename(path: string): string {
  const clean = path.replace(/[\\/]+$/, "");
  if (!clean) return path;
  const index = Math.max(clean.lastIndexOf("/"), clean.lastIndexOf("\\"));
  return index >= 0 ? clean.slice(index + 1) || clean : clean;
}

function paneHistoryKey(entry: PaneHistoryEntry): string {
  switch (entry.kind) {
    case "session": return `session:${entry.sessionId}`;
    case "devices": return `devices:${entry.sessionId ?? ""}:${entry.preferAgentBrowser ? "agent" : "workspace"}`;
    case "files": return `files:${entry.sessionId}`;
    case "temp": return `temp:${entry.runId ?? ""}`;
    case "settings": return `settings:${entry.section ?? ""}`;
    case "attention": return `attention:${entry.filter ?? ""}:${entry.itemId ?? ""}`;
    default: return entry.kind;
  }
}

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
  const location = useLocation();
  const navigate = useNavigate();
  const route = useMemo(() => parseWorkspaceRoute(location.pathname, location.search), [location.pathname, location.search]);
  const initialSidePane = useMemo(() => parseSidePane(location.search), []);
  const settingsRouteActive = route.kind === "settings";
  const attentionRouteActive = route.kind === "attention";
  const queryClient = useQueryClient();
  const handoffRequest = useHandoffRequestStore((state) => state.request);
  const consumeHandoffRequest = useHandoffRequestStore((state) => state.consume);
  const [targetCatalog, setTargetCatalog] = useState<TargetCatalog>({
    status: "ready",
    targets: [],
  });
  const [targetsLoading, setTargetsLoading] = useState(true);
  const catalogRequest = useRef(0);
  const refreshTargetCatalog = useCallback(async () => {
    const request = ++catalogRequest.current;
    setTargetsLoading(true);
    try {
      const catalog = await listTargetCatalog();
      if (catalogRequest.current === request) setTargetCatalog(catalog);
    } catch (error) {
      if (catalogRequest.current !== request) return;
      logActionFailure("targets.catalog.load", error);
      setTargetCatalog({
        status: "registry-error",
        targets: [],
        message: "The target catalog could not be loaded.",
        recovery_action: "Check Aquila and Bridge health, then try again.",
      });
    } finally {
      if (catalogRequest.current === request) setTargetsLoading(false);
    }
  }, []);
  useEffect(() => {
    void refreshTargetCatalog();
  }, [refreshTargetCatalog]);
  const agentChanged = useCallback(async (target: string) => {
    if (target === "local") window.dispatchEvent(new CustomEvent("web-console:archive-changed"));
    await refreshTargetCatalog();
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
    }).finally(() => agentChanged(target.id));
    const outcome: InstallOutcome = { status: installStatusOf(result.status, result.success) };
    if (result.message) outcome.message = result.message;
    return outcome;
  }, [agentChanged]);
  const {
    panes: allSessionPanes,
    keepRun,
    isHydrated,
    hasSessionBaseline,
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
    mergeRecoverySnapshot,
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
  // Exclude temporary PTYs before workspace reconciliation, layout sync and navigation.
  const sessionPanes = useMemo(() => allSessionPanes.filter(p => !p.ephemeral), [allSessionPanes]);
  const runs = useMemo(() => allSessionPanes.filter(p => p.ephemeral).map(p => p.session), [allSessionPanes]);
  const [showFileFirst, setShowFileFirst] = useState(() => initialSidePane?.kind === "files");
  const [selectedRun, selectRun] = useState(() => initialSidePane?.kind === "temp" ? initialSidePane.runId ?? "" : "");
  const activeRun = runs.find(run => run.id === selectedRun) ?? runs[runs.length - 1];
  // Keep the exact launch request that produced the current creation error.
  // Recovery must retry the same destination and command; falling back to an
  // empty launch silently moved failed remote launches back to this machine.
  const lastLaunchOptionsRef = useRef<{ options?: LaunchOptions; idempotencyKey: string; side?: { kind: "new" }; groupId?: string | null } | null>(null);

  const workspace = useWorkspaceStore(useShallow((state) => ({
    panes: state.panes,
    activePane: state.activePane,
    appearanceModalPane: state.appearanceModalPane,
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
    plusButtonBehavior: state.plusButtonBehavior,
    defaultHeaderColor: state.defaultHeaderColor,
    defaultThemeId: state.defaultThemeId,
    defaultFontSize: state.defaultFontSize,
    addPane: state.addPane,
    setPaneEphemeral: state.setPaneEphemeral,
    setPaneGroup: state.setPaneGroup,
    removePane: state.removePane,
    setActivePane: state.setActivePane,
    setSettingsModalOpen: state.setSettingsModalOpen,
    setAiModalOpen: state.setAiModalOpen,
    setAiSuggestActive: state.setAiSuggestActive,
    setTabContextMenu: state.setTabContextMenu,
  })));
  const workspacePanes = workspace.panes;
  const workspaceGroups = workspace.groups;
  const activeWorkspacePane = workspace.activePane;
  const activeSession = sessionPanes.find((pane) => pane.session.id === workspace.activePane)?.session;
  const addWorkspacePane = workspace.addPane;
  const setWorkspacePaneEphemeral = workspace.setPaneEphemeral;
  const setWorkspacePaneGroup = workspace.setPaneGroup;
  const removeWorkspacePane = workspace.removePane;
  const setActiveWorkspacePane = workspace.setActivePane;
  const vadAutoStop = workspace.vadAutoStop;
  const { syncActivePane, syncPaneUpdate, syncPaneOrder } = useWorkspaceSync();
  const promoteScratchRun = useCallback((sessionId: string) => {
    try { sessionStorage.removeItem(`web-console:scratch:${sessionId}`); } catch { /* storage is optional */ }
    setWorkspacePaneEphemeral(sessionId, false);
  }, [setWorkspacePaneEphemeral]);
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


  const sidebarLayoutRef = useRef<HTMLDivElement>(null);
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
  // The composer toolbar is the workspace's persistent input surface on every
  // viewport; it carries snippets, history, attachments, voice and AI.
  const composerBarVisible = true;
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
    navigate("/archive?full=1");
  }, [navigate]);
  const { manageArchivedAgent, resetRepair, repair } = useArchiveRepair();
  const closeArchiveDrawer = useCallback(() => {
    resetRepair();
    setArchiveDrawerOpen(false);
    setArchivePreferOrphans(false);
    setArchiveInitialSessionId(null);
    if (location.pathname.startsWith("/archive/")) navigate(archivePath(), { replace: true });
  }, [location.pathname, navigate, resetRepair]);
  // Approvals inbox. A light always-on poll keeps the pending count (the badge
  // and mobile banner source) honest even while the drawer is closed. A deep
  // link recorded at boot opens the drawer and selects its decision.
  const [approvalsOpen, setApprovalsOpen] = useState(false);
  useApprovalsBadgePoll(true);
  const approvalsPendingCount = useApprovalsStore((state) => state.pendingCount);
  const approvalsShouldOpen = useApprovalsStore((state) => state.shouldOpenDrawer);
  const leavePageRoute = useCallback(() => {
    const active = useWorkspaceStore.getState().activePane;
    const mode = active ? (useMessagesViewStore.getState().viewModes[active] ?? "terminal") : "terminal";
    navigate(active ? sessionPath(active, mode) : "/new");
  }, [navigate]);
  const openApprovals = useCallback(() => { setMobileSidebarOpen(false); navigate(attentionPath()); }, [navigate]);
  const closeApprovals = useCallback(() => { setApprovalsOpen(false); leavePageRoute(); }, [leavePageRoute]);
  // Honor a deep-link intent by entering the routed attention page (the page
  // itself selects the decision and clears the intent).
  useEffect(() => {
    if (!approvalsShouldOpen) return;
    const pending = useApprovalsStore.getState().pendingDeepLinkId;
    navigate(attentionPath(undefined, pending ?? undefined));
  }, [approvalsShouldOpen, navigate]);
  useEffect(() => { setApprovalsOpen(attentionRouteActive); }, [attentionRouteActive]);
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
    resetRepair();
    setArchiveDrawerOpen(false);
  }, [resetRepair, stageMessageInComposer]);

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

  const handleCreatedSession = useCallback((sessionId: string, focus = true) => {
    if (focus) {
      pendingActivePaneRef.current = sessionId;
      markPendingIntents();
    }
    void getSession(sessionId).then((session) => {
      mergeExternalSession(session, true);
    }).catch((cause: unknown) => {
      // The session.created event is the authoritative fallback. Keeping the
      // pending target makes that later merge focus the reopened pane.
      logActionFailure("sessions.created.load_session", cause, { session_id: sessionId });
    });
  }, [markPendingIntents, mergeExternalSession]);
  const handleArchiveReopened = useCallback((result: RecoverResult) => { handleCreatedSession(result.new_session_id); }, [handleCreatedSession]);

  const [folders, setFolders] = useState<{ target: string; path: string }[]>([]);
  const [launcherRequested, setLauncherOpen] = useState(false);
  const [launcherInitialTarget, setLauncherInitialTarget] = useState<TerminalTarget>();
  const [machineDrawer, setMachineDrawer] = useState<{ desktopMachineId?: string; link?: boolean }>();
  const machineDrawerReturnFocus = useRef<HTMLElement | null>(null);
  const [mobileSidebarOpen, setMobileSidebarOpen] = useState(false);
  const [sidebarCollapsed, setSidebarCollapsed] = useState(false);
  const [browserWorkspaceEntry, setBrowserWorkspaceEntry] = useState<{ sessionID?: string; startInPicker: boolean; preferAgentBrowser: boolean }>();
  type PageInPane = (SidePage & { target?: TerminalTarget; preferAgentBrowser?: boolean });
  const [sidePage, setSidePage] = useState<PageInPane | null>(() =>
    initialSidePane?.kind === "session" || initialSidePane?.kind === "new" || initialSidePane?.kind === "devices" ? initialSidePane : null);
  const sideBrowser = sidePage?.kind === "devices" && !browserWorkspaceEntry ? sidePage : undefined;
  const [paneChooserOpen, setPaneChooserOpen] = useState(() => initialSidePane?.kind === "chooser");
  const [mainOverride, setMainOverride] = useState<MainOverride | null>(null);
  const [mainFileLocation, setMainFileLocation] = useState("");
  const [mainFileHandoff, setMainFileHandoff] = useState<{ sessionId: string; path: string } | null>(null);
  const [sideFileHandoff, setSideFileHandoff] = useState<{ sessionId: string; path: string } | null>(null);
  const [sideHistory, setSideHistory] = useState<PaneHistoryEntry[]>([]);
  const [mainHistory, setMainHistory] = useState<PaneHistoryEntry[]>([]);
  const keepMainOverrideOnRouteRef = useRef(false);
  const paneActionRef = useRef<HTMLButtonElement | null>(null);
  const browserWorkspaceActive = Boolean(browserWorkspaceEntry);
  const launcherOpen = !browserWorkspaceActive && !settingsRouteActive && !attentionRouteActive && route.kind !== "archive" && route.kind !== "devices" && (launcherRequested || (isHydrated && sessionPanes.length === 0));
  const pageActive = (browserWorkspaceActive || launcherOpen || settingsRouteActive || attentionRouteActive) && !mainOverride;
  const browserUnderlayStyle = pageActive ? { visibility: "hidden" as const, opacity: 0 } : undefined;
  const maskBrowserUnderlay = useCallback((node: HTMLDivElement | null) => {
    if (node) node.inert = pageActive;
  }, [pageActive]);
  const mobileSidebarToggle = useRef<HTMLButtonElement>(null);
  const browserWorkspaceOpener = useRef<HTMLElement | null>(null);
  const openConversationBrowser = useCallback((sessionID?: string, opener?: HTMLElement, startInPicker = !sessionID, preferAgentBrowser = false) => {
    const active = document.activeElement;
    browserWorkspaceOpener.current = mobileSidebarOpen
      ? mobileSidebarToggle.current
      : opener ?? (active instanceof HTMLElement ? active : null);
    setMobileSidebarOpen(false);
    setMainOverride(null);
    setMainFileHandoff(null);
    setSidePage(page => page?.kind === "devices" ? null : page);
    setBrowserWorkspaceEntry({ sessionID, startInPicker, preferAgentBrowser });
    // Restore this conversation on a phone reload. The server rediscovers
    // the live browser and who controls it. Neither is saved in history.
    navigate("/devices", { state: sessionID ? { browserConversation: sessionID, preferAgentBrowser } : null });
  }, [mobileSidebarOpen, navigate]);
  useChromeTabShare(activeSession?.id, workspacePanes.find(pane => pane.sessionId === activeSession?.id)?.name,
    id => openConversationBrowser(id, undefined, false, true));
  const closeBrowserWorkspace = useCallback(() => {
    setBrowserWorkspaceEntry(undefined);
    if (location.pathname.startsWith("/devices")) {
      const active = useWorkspaceStore.getState().activePane;
      const mode = active ? (useMessagesViewStore.getState().viewModes[active] ?? "terminal") : "terminal";
      navigate(active ? sessionPath(active, mode) : "/new", { replace: true });
    }
  }, [location.pathname, navigate]);
  useEffect(() => {
    if (browserWorkspaceActive || sideBrowser) return;
    const opener = browserWorkspaceOpener.current?.isConnected
      ? browserWorkspaceOpener.current
      : paneActionRef.current;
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
  }, [browserWorkspaceActive, sideBrowser]);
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

  const navigatedSessionRef = useRef<string | null>(null);
  const navigateToSession = useCallback((sessionId: string, view?: "terminal" | "messages", replace = false) => {
    navigatedSessionRef.current = sessionId;
    const mode = view ?? useMessagesViewStore.getState().viewModes[sessionId] ?? "terminal";
    navigate(sessionPath(sessionId, mode), { replace });
  }, [navigate]);
  const activatePaneCore = useCallback((sessionId: string, background = false) => {
    if (!background) {
      setLauncherOpen(false);
      setBrowserWorkspaceEntry(undefined);
    }
    const messages = useMessagesViewStore.getState();
    if (messages.attentionTarget && messages.attentionTarget.sessionId !== sessionId) messages.setAttentionTarget(null);
    // Activation clears a manual unread flag — but only on a real transition,
    // so flagging the session you are looking at survives until you leave and
    // come back. See the store's setActivePane.
    const clearedUnread = setActiveWorkspacePane(sessionId);
    syncActivePane(workspacePanes.map((pane) => pane.sessionId), sessionId);
    if (clearedUnread) syncPaneUpdate(sessionId, { manually_unread: false });
  }, [setActiveWorkspacePane, syncActivePane, syncPaneUpdate, workspacePanes]);
  const activatePane = useCallback((sessionId: string, background = false) => {
    activatePaneCore(sessionId, background);
    if (!background) navigateToSession(sessionId);
  }, [activatePaneCore, navigateToSession]);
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
    setMainOverride(null);
    setMainFileHandoff(null);
    setSidePage(current => current?.kind === "session" && current.sessionId === sessionId ? null : current);
    const pane = workspacePanes.find((item) => item.sessionId === sessionId);
    if (pane?.supportsMessagesView && getSessionUnreadCount(useConversationStore.getState(), sessionId) > 0) {
      openAttentionSession(sessionId);
      return;
    }
    activatePane(sessionId);
  }, [activatePane, openAttentionSession, workspacePanes]);


  const [filePreviewFocus, setFilePreviewFocus] = useState(() => initialSidePane?.kind === "files" && initialSidePane.maximized === true);
  const [filePreviewLocation, setFilePreviewLocation] = useState(() => initialSidePane?.kind === "files" ? initialSidePane.path : "");
  const filePreviewRequest = useFilePreviewStore((state) => state.request);
  const filePreviewWidth = useFilePreviewStore((state) => state.width);
  const setFilePreviewRequest = useFilePreviewStore((state) => state.setRequest);
  const setFilePreviewWidth = useFilePreviewStore((state) => state.setWidth);
  const clearFilePreview = useFilePreviewStore((state) => state.clear);
  const filePreviewRecent = useFilePreviewStore((state) => state.recent);
  const seededInitialPane = useRef(false);
  useLayoutEffect(() => {
    if (seededInitialPane.current) return;
    seededInitialPane.current = true;
    if (initialSidePane?.kind !== "files") return;
    if (useFilePreviewStore.getState().request) return;
    setFilePreviewRequest({
      sessionId: initialSidePane.sessionId,
      path: initialSidePane.path,
      source: initialSidePane.source as PreviewSourceContext,
    });
  }, [initialSidePane, setFilePreviewRequest]);
  useEffect(() => {
    if (!filePreviewRequest) {
      setFilePreviewLocation("");
      return;
    }
    setFilePreviewLocation(filePreviewRequest.path);
  }, [filePreviewRequest]);
  const [runScriptRequest, setRunScriptRequest] = useState<{ sessionId: string; path: string; text: string } | null>(null);
  const [runCommandRequest, setRunCommandRequest] = useState<{ sessionId: string; command: string; workingDir: string } | null>(null);
  const filePreviewAreaRef = useRef<HTMLDivElement | null>(null);
  const openFilePreview = useCallback((sessionId: string, path: string, source: PreviewSourceContext) => {
    setMainOverride(null);
    setMainFileHandoff(null);
    setSidePage(null);
    activatePane(sessionId);
    setFilePreviewFocus(false);
    setShowFileFirst(true);
    setFilePreviewRequest({ sessionId, path, source });
  }, [activatePane, setFilePreviewRequest]);
  const openDeepLinkedFile = useCallback((sessionId: string, path: string) => {
    openFilePreview(sessionId, path, "message_link");
  }, [openFilePreview]);
  const openRecentFile = useCallback((sessionId: string, path: string) => {
    openFilePreview(sessionId, path, "message_link");
  }, [openFilePreview]);
  const filePreviewDeepLink = useFilePreviewDeepLink({
    hydrated: hasSessionBaseline,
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
  // --- Mobile single-column layout ---
  const coarsePointer = () => typeof window !== "undefined" && Boolean(window.matchMedia?.("(pointer: coarse)")?.matches);
  const [isMobile, setIsMobile] = useState(
    () => typeof window !== "undefined" && isMobileLayout(window.innerWidth, window.innerHeight, coarsePointer()),
  );
  const launchRun = useCallback(async (command: string, workingDir: string) => {
    const session = await launchSession({ command, workingDir, ephemeral: true });
    if (!session) return false;
    setShowFileFirst(false);
    selectRun(session.id);
    setFilePreviewFocus(false);
    return true;
  }, [launchSession]);
  const runScript = useCallback(async (command: string, workingDir: string) => {
    if (await launchRun(command, workingDir)) setRunScriptRequest(null);
  }, [launchRun]);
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
    if (!await launchRun(command, workingDir)) throw new Error("Terminal launch failed");
    setRunCommandRequest(null);
  }, [launchRun]);
  useEffect(() => { chromeTheme.setBase({ statusColor: "#102039" }); }, []);

  const [viewportWidth, setViewportWidth] = useState(
    () => typeof window !== "undefined" ? window.innerWidth : 1280,
  );
  const [filePreviewAreaWidth, setFilePreviewAreaWidth] = useState(0);
  useEffect(() => {
    const onResize = () => {
      const coarse = coarsePointer();
      setIsMobile(isMobileLayout(window.innerWidth, window.innerHeight, coarse));
      setViewportWidth(window.innerWidth);
    };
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
  }, []);
  const availableFilePreviewWidth = filePreviewAreaWidth > 0 ? filePreviewAreaWidth : viewportWidth;
  const effectiveFilePreviewWidth = fitFilePreviewWidth(filePreviewWidth, availableFilePreviewWidth);
  const maxFilePreviewWidth = Math.min(
    FILE_PREVIEW_MAX_WIDTH,
    Math.max(ARTIFACT_VIEWER_MIN_WIDTH, availableFilePreviewWidth - ARTIFACT_WORKSPACE_MIN_WIDTH),
  );
  const overlaySecondaryPane = sidePaneOverlay(isMobile, viewportWidth);
  const mobileSideBySide = isMobile && !overlaySecondaryPane;


  const initializedPanes = useRef(new Set<string>());

  // Reconcile session manager panes with workspace store.
  // Only remove stale store panes after session hydration completes —
  // otherwise the initial empty sessionPanes would nuke persisted metadata.
  useEffect(() => {
    const sessionIds = new Set(sessionPanes.map((p) => p.session.id));
    const storeIds = new Set(workspacePanes.map((p) => p.sessionId));

    // Add new sessions to store (auto-activate if user just created it)
    for (const sp of sessionPanes) {
      const id = sp.session.id;
      const shouldActivate = pendingActivePaneRef.current === id;
      if (shouldActivate) pendingActivePaneRef.current = null;
      if (!storeIds.has(id)) {
        addWorkspacePane(id, defaultPaneName(sp.session), shouldActivate, sp.supportsMessagesView, sp.ephemeral);
      } else if (shouldActivate) {
        activatePane(id);
      }

      // A session event can precede the create response. Consume launch
      // intent in either order, but never save this device's defaults for
      // sessions opened elsewhere. Only an explicit rename writes a name.
      const groupId = pendingGroupBySessionRef.current.get(id);
      if (groupId) {
        pendingGroupBySessionRef.current.delete(id);
        setWorkspacePaneGroup(id, groupId);
      }
      const initialize = sp.createdHere && !initializedPanes.current.has(id);
      if (initialize || groupId) {
        const { panes, activePane } = useWorkspaceStore.getState();
        const index = panes.findIndex(pane => pane.sessionId === id);
        if (initialize) {
          initializedPanes.current.add(id);
          syncPaneUpdate(id, {
            header_color: panes[index]?.headerColor ?? workspace.defaultHeaderColor,
            theme_id: workspace.defaultThemeId,
            font_size: workspace.defaultFontSize,
            sort_order: Math.max(0, index),
            supports_messages_view: sp.supportsMessagesView,
            ...(groupId ? { group_id: groupId } : {}),
          });
        } else if (groupId) {
          syncPaneUpdate(id, { group_id: groupId });
        }
        if (groupId) syncPaneOrder(panes.map(pane => pane.sessionId), activePane);
      }

      const roleId = pendingRoleBySessionRef.current.get(id);
      if (roleId) {
        pendingRoleBySessionRef.current.delete(id);
        void setRoleSession(roleId, id).catch(() => {});
      }
      pendingHandoffBySessionRef.current.flush(
        id,
        (pendingText) => submitToActiveTerminal(pendingText, "bulk_text", id),
      );
    }
    // Dismissing a startup error does not establish which panes were deleted.
    if (hasSessionBaseline) {
      for (const sid of storeIds) {
        if (!sessionIds.has(sid)) {
          pendingHandoffBySessionRef.current.removeSession(sid);
          removeWorkspacePane(sid);
          // A role pointing at a session that no longer exists would be a
          // handoff target aimed at nothing, so it returns to waiting.
          const orphaned = useWorkspaceStore.getState().roles.find((r) => r.sessionId === sid);
          if (orphaned) void setRoleSession(orphaned.id, null).catch(() => {});
        }
      }
    }
  }, [
    activatePane,
    addWorkspacePane,
    setWorkspacePaneGroup,
    hasSessionBaseline,
    pendingIntentTick,
    removeWorkspacePane,
    sessionPanes,
    syncPaneOrder,
    syncPaneUpdate,
    setRoleSession,
    submitToActiveTerminal,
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
      if (lastPane) activatePane(lastPane.sessionId, true);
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

  const openLauncher = useCallback(() => {
    setLauncherGroupId(null);
    setLauncherInitialTarget(undefined);
    setMainOverride(null);
    setMainFileHandoff(null);
    setBrowserWorkspaceEntry(undefined);
    setMobileSidebarOpen(false);
    setLauncherOpen(true);
    navigate("/new");
  }, [navigate]);
  const openLauncherForMachine = useCallback((machine: { target: TerminalTarget }) => {
    setMachineDrawer(undefined);
    setLauncherInitialTarget(machine.target);
    setBrowserWorkspaceEntry(undefined);
    setMobileSidebarOpen(false);
    setLauncherOpen(true);
    navigate("/new");
  }, [navigate]);
  const openMachines = useCallback((action: "link" | "manage") => {
    machineDrawerReturnFocus.current = null;
    setMachineDrawer({link: action === "link"});
  }, []);
  /**
   * Hand the launcher off to the settings surface that OWNS the list it is
   * rendering. The launcher shows agents and templates; neither is editable
   * there, and leaving the operator to find the right settings tab is the
   * kind of gap that makes a dialog feel unfinished.
   */
  const openSettingsTab = useCallback((tab: string) => {
    navigate(settingsPath(tab));
  }, [navigate]);
  const resumeAccount = useCallback((target: TerminalTarget) => {
    setLauncherInitialTarget(target);
    setLauncherOpen(true);
    openSettingsTab("account");
  }, [openSettingsTab]);
  const openShortcutSettings = useCallback(() => { openSettingsTab("shortcuts"); }, [openSettingsTab]);
  const openTemplateSettings = useCallback(() => { openSettingsTab("templates"); }, [openSettingsTab]);
  const closeLauncher = useCallback(() => {
    setLauncherGroupId(null);
    setLauncherInitialTarget(undefined);
    setLauncherOpen(false);
    const active = useWorkspaceStore.getState().activePane;
    const mode = active ? (useMessagesViewStore.getState().viewModes[active] ?? "terminal") : "terminal";
    navigate(active ? sessionPath(active, mode) : "/", { replace: true });
  }, [navigate]);

  const [sideGroupId, setSideGroupId] = useState<string | null>(null);
  useEffect(() => { if (sidePage?.kind !== "new") setSideGroupId(null); }, [sidePage]);
  const handleLaunch = useCallback(
    async (opts?: LaunchOptions, retryKey?: string, side?: { kind: "new" }, groupId = launcherGroupRef.current) => {
      const idempotencyKey = retryKey ?? newSessionIdempotencyKey();
      lastLaunchOptionsRef.current = { options: opts, idempotencyKey, side, groupId };
      try {
        const session = await launchSession({ ...opts, idempotencyKey });
        if (session) {
          if (opts?.workingDir) {
            const folder = { target: opts.target?.id ?? "local", path: opts.workingDir };
            setFolders(previous => [folder, ...previous.filter(f => f.target !== folder.target || f.path !== folder.path)].slice(0, 20));
          }
          if (groupId) pendingGroupBySessionRef.current.set(session.id, groupId);
          if (side) {
            // A delayed response must not replace a different page opened meanwhile.
            setSidePage(current => current === side ? { kind: "session", sessionId: session.id } : current);
            markPendingIntents();
            return;
          }
          setLauncherOpen(false);
          // Mark session for auto-activation. The reconciliation effect
          // will add the pane and activate it atomically in a single
          // zustand set(), avoiding cross-system state races.
          pendingActivePaneRef.current = session.id;
          markPendingIntents();
          setLauncherGroupId(null);
          navigate(sessionPath(session.id, "terminal"), { replace: true });
        } else if (!side) {
          setLauncherGroupId(null);
        }
      } catch (error) {
        if (!side) setLauncherGroupId(null);
        throw error;
      }
    },
    [launchSession, markPendingIntents, navigate],
  );

  const handleNewSessionInGroup = useCallback((groupId: string) => {
    setLauncherGroupId(groupId);
    setBrowserWorkspaceEntry(undefined);
    setMobileSidebarOpen(false);
    setLauncherOpen(true);
    navigate("/new");
  }, [navigate]);

  const handleRetry = useCallback(() => {
    const pending = lastLaunchOptionsRef.current;
    clearError();
    if (pending) void handleLaunch(pending.options, pending.idempotencyKey, pending.side, pending.groupId);
  }, [clearError, handleLaunch]);

  // Stable callback so a conversation event landing in the store doesn't
  // re-render the whole sidebar via an inline arrow.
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
      closeGroupIfFinished(pane?.groupId ?? null);
      if (outcome === "undoable" && pane) {
        if (archiveUndo) discardUndoArchive(archiveUndo.sessionId);
        setArchiveUndo({ sessionId, pane, index });
      }
    },
    [archiveUndo, closeGroupIfFinished, discardUndoArchive, releaseWorkspacePane, removeSessionPane, workspace.panes],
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
    const groupId = workspace.panes.find((pane) => pane.sessionId === pendingDelete)?.groupId ?? null;
    const failure = await deletePanePermanently(pendingDelete);
    if (failure) {
      setPendingDeleteFailure(failure);
      return;
    }
    releaseWorkspacePane(pendingDelete);
    closeGroupIfFinished(groupId);
    setPendingDeleteFailure(null);
    setPendingDelete(null);
  }, [closeGroupIfFinished, deletePanePermanently, pendingDelete, releaseWorkspacePane, workspace.panes]);

  const requestPermanentDelete = useCallback((sessionId: string) => {
    setPendingDeleteFailure(null);
    setPendingDelete(sessionId);
  }, []);

  useTabLikeNavigationShortcuts({
    enabled: true,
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
    if (pageActive || !workspace.activePane || isMobile) return;
    // Don't steal focus from open modals or the full-screen composer (which
    // owns focus while open and restores it to the opener on close).
    if (workspace.settingsModalOpen || settingsRouteActive || attentionRouteActive || workspace.aiModalOpen || workspace.aiSuggestActive || workspace.appearanceModalPane !== null || composerOpen) return;
    const paneId = workspace.activePane;
    const rafId = requestAnimationFrame(() => {
      // Messages shows no terminal; its composer bar takes the keys instead.
      if (activeViewMode === "messages" && !needsTouchControls) mobileToolbarRef.current?.focusInput();
      else focusActiveTerminal(paneId);
    });
    return () => { cancelAnimationFrame(rafId); };
  }, [pageActive, workspace.activePane, isMobile, workspace.settingsModalOpen, settingsRouteActive, attentionRouteActive, workspace.aiModalOpen, workspace.aiSuggestActive, workspace.appearanceModalPane, composerOpen, focusActiveTerminal, activeViewMode, needsTouchControls]);

  usePortalComposer({
    pane: activeWorkspacePane,
    available: !!workspacePanes.find(item => item.sessionId === activeWorkspacePane)?.supportsMessagesView
      && !pageActive && !composerOpen && !workspace.settingsModalOpen && !settingsRouteActive
      && !attentionRouteActive && !workspace.aiModalOpen && !workspace.aiSuggestActive
      && workspace.appearanceModalPane === null && !composerAttachments.attachments.length,
    messages: activeViewMode === "messages",
    showMessages: (pane) => setConversationViewMode(pane, "messages"),
    toolbar: mobileToolbarRef,
    draft: composerDraft,
  });

  const handleVoiceTranscript = useCallback((text: string) => {
    const phrase = text.trim().replace(/[.!]$/, "").replace(/\s+/g, " ").toLowerCase();
    if (phrase === "focus message input" || phrase === "send message") {
      const pane = workspacePanes.find((item) => item.sessionId === activeWorkspacePane);
      if (!pane?.supportsMessagesView || pageActive || composerOpen
        || workspace.settingsModalOpen || workspace.aiModalOpen || workspace.aiSuggestActive
        || document.querySelector('[aria-modal="true"]')) return;
      if (phrase === "focus message input") {
        if (activeViewMode !== "messages") setConversationViewMode(pane.sessionId, "messages");
        requestAnimationFrame(() => {
          if (useWorkspaceStore.getState().activePane === pane.sessionId
            && useMessagesViewStore.getState().viewModes[pane.sessionId] === "messages") mobileToolbarRef.current?.focusInput();
        });
      } else if (activeViewMode === "messages" && !composerAttachments.attachments.length) {
        mobileToolbarRef.current?.sendVoiceMessage();
      }
      return;
    }
    if (composerOpen || composerBarVisibleRef.current) {
      text = text.replace(/^(\s*)literal[,:]?\s+/i, "$1");
      if (!composerDraft.getValue()) text = text.trimStart();
    }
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
  }, [composerOpen, composerDraft, handleSendToTerminal, workspacePanes, activeWorkspacePane, pageActive,
    workspace.settingsModalOpen, workspace.aiModalOpen,
    workspace.aiSuggestActive, activeViewMode, setConversationViewMode, composerAttachments.attachments]);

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
    const next = viewMode === "terminal" ? "messages" : "terminal";
    setConversationViewMode(sessionId, next);
    navigate(sessionPath(sessionId, next));
  }, [navigate, setConversationViewMode]);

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
        if (browserWorkspaceActive) closeBrowserWorkspace();
        handlePaneToggleView(workspace.activePane, activeViewMode);
      }
    };

    return (
      <IconButton
        data-testid="workspace-toggle-view"
        data-view-mode={activeViewMode}
        // This one control can move between the topbar and pane actions across
        // breakpoints, so a stable identity keeps the icon swap.
        swapIdentity="workspace-view-toggle"
        surface="ghost"
        shape="rounded"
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
  }, [activeViewMode, browserWorkspaceActive, closeBrowserWorkspace, handlePaneToggleView, t, viewSwitchPendingPane, workspace.activePane]);
  const browserExit = useRef<(afterRelease?: () => void) => void>(null);
  const exitDevices = useCallback(() => browserExit.current ? browserExit.current() : closeBrowserWorkspace(), [closeBrowserWorkspace]);
  const activeConversation = workspace.activePane;
  const browserAvailability = useQuery({
    queryKey: ["agent-browser-ready", activeConversation],
    enabled: Boolean(activeConversation) && !launcherOpen,
    queryFn: async ({ signal }) => {
      if (!activeConversation) return false;
      const { discoverRunBrowser } = await import("../features/desktop/RunBrowserTarget");
      return Boolean(await discoverRunBrowser(activeConversation, signal));
    },
    retry: false,
    // While the browser workspace owns the screen, its own live handle is
    // authoritative; polling discovery only adds owner round trips and load.
    refetchInterval: query => pageActive ? false : query.state.status === "error" ? 15000 : query.state.data ? 8000 : 3000,
    gcTime: 0,
  });
  const { refetch: checkBrowser } = browserAvailability;
  useEffect(() => watchBrowserAccess(changed => {
    if (changed && changed === activeConversation && !launcherOpen) void checkBrowser();
  }), [activeConversation, launcherOpen, checkBrowser]);
  const { data: sharedTarget } = useQuery({
    queryKey: ["conversation-target", activeConversation],
    enabled: Boolean(activeConversation) && !pageActive,
    queryFn: async ({ signal }) => {
      if (!activeConversation) return false;
      const { getConversationTarget } = await import("../features/desktop/workspaceTargetAPI");
      return Boolean(await getConversationTarget(activeConversation, signal));
    },
    retry: false,
    refetchInterval: 30000,
  });
  const agentBrowserReady = browserAvailability.isSuccess && browserAvailability.data;
  const attached = agentBrowserReady || sharedTarget;
  const [browserNotice, setBrowserNotice] = useState<string>();
  const lastReadyBrowser = useRef<string>();
  useEffect(() => {
    const ready = agentBrowserReady ? activeConversation : undefined;
    const newlyReady = ready && lastReadyBrowser.current !== ready;
    lastReadyBrowser.current = ready ?? undefined;
    if (!newlyReady || pageActive || !activeConversation) {
      setBrowserNotice(undefined);
      return;
    }
    setBrowserNotice(activeConversation);
    const timer = window.setTimeout(() => setBrowserNotice(undefined), 10000);
    return () => window.clearTimeout(timer);
  }, [activeConversation, agentBrowserReady, pageActive]);
  const openAgentBrowser = useCallback((opener?: HTMLElement) => {
    if (!activeConversation) return;
    setBrowserNotice(undefined);
    openConversationBrowser(activeConversation, opener, false, true);
  }, [activeConversation, openConversationBrowser]);
  const browserEntry = browserWorkspaceEntry ?? (sideBrowser && {
    sessionID: sideBrowser.sessionId, startInPicker: !sideBrowser.sessionId, preferAgentBrowser: sideBrowser.preferAgentBrowser ?? false,
  });
  const browserConversationId = browserEntry?.sessionID;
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
    if (sideBrowser) setSidePage(null);
    else closeBrowserWorkspace();
  };
  const machineDrawerSurface = (
    <DeferredSurface active={Boolean(machineDrawer)}>
      <FleetDrawer link={machineDrawer?.link} open={Boolean(machineDrawer)} onClose={() => { setMachineDrawer(undefined); void refreshTargetCatalog(); }}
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
    sessionIds: useMemo(() => orderedPanes.map(pane => pane.sessionId), [orderedPanes]),
    activeSessionId: workspace.activePane,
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
  // --- Warm set: which sessions stay mounted ---
  // The core scaling fix: instead of mounting all N panes (and paying for N
  // xterms / WebSockets / observers) and hiding the inactive ones with
  // visibility:hidden, we mount only a small LRU warm set. Cost is flat in N.
  // K=2 (active + most-recent-previous) keeps the common back-and-forth toggle
  // instant while bounding live terminals to a constant.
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
  const sessionRecoveryNotice = useSessionRecoveryBanner(mergeRecoverySnapshot);
  const crashRecoveryNotice = useCrashRecoveryBanner(openCrashArchive);

  const banners: MaybeBanner[] = [
    ...appBanners,
    filePreviewDeepLink.error && filePreviewDeepLinkErrorBanner(filePreviewDeepLink.error, filePreviewDeepLink.retry),
    sessionRecoveryNotice,
    crashRecoveryNotice,
    // Primary entrance to the approvals inbox: shown ONLY when something is
    // pending. The sidebar carries the persistent badged entry, while this
    // banner is the one top-chrome owner arbitrated by priority like every
    // other notice.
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
      !launcherOpen && sidePage?.kind !== "new" &&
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
    activeSession?.tracking_degraded && (activeSession.origin === "remote" || activeViewMode === "messages") &&
      trackingDegradedBanner(t, activeSession.origin === "remote"),
  ];

  const showRun = activeRun && !(filePreviewRequest && showFileFirst);
  const hasSecondaryPane = Boolean(sidePage) || Boolean(activeRun) || Boolean(filePreviewRequest) || paneChooserOpen;
  const chooseFiles = useCallback(() => {
    setPaneChooserOpen(false);
    setSidePage(null);
    if (filePreviewRequest) {
      setShowFileFirst(true);
      return;
    }
    const sessionId = workspace.activePane ?? workspacePanes[0]?.sessionId;
    if (!sessionId) return;
    setShowFileFirst(true);
    setFilePreviewRequest({ sessionId, path: ".", source: "cli" });
  }, [filePreviewRequest, setFilePreviewRequest, workspace.activePane, workspacePanes]);
  const chooseTemp = useCallback(async () => {
    setPaneChooserOpen(false);
    setSidePage(null);
    if (activeRun) {
      selectRun(activeRun.id);
      setShowFileFirst(false);
      return;
    }
    const session = await launchSession({ ephemeral: true });
    if (!session) return;
    selectRun(session.id);
    setShowFileFirst(false);
    setFilePreviewFocus(false);
  }, [activeRun, launchSession, selectRun]);
  const replaceSide = (next: () => void) => {
    if (sideBrowser && browserExit.current) browserExit.current(next);
    else next();
  };
  const choosePage = (page: PageInPane) => {
    setPaneChooserOpen(false);
    setFilePreviewFocus(false);
    setSidePage(page);
  };
  const chooseBrowser = () => {
    setBrowserNotice(undefined);
    browserWorkspaceOpener.current = paneActionRef.current;
    const move = () => {
      if (browserWorkspaceActive) closeBrowserWorkspace();
      choosePage({ kind: "devices", sessionId: browserWorkspaceEntry?.sessionID ?? workspace.activePane ?? undefined,
        preferAgentBrowser: browserWorkspaceEntry?.preferAgentBrowser ?? agentBrowserReady });
    };
    if (browserWorkspaceActive && browserExit.current) browserExit.current(move);
    else replaceSide(move);
  };
  const ensureSessionRouteForMainOverride = useCallback(() => {
    const sessionId = workspace.activePane ?? workspacePanes[0]?.sessionId;
    if (!sessionId) return false;
    const path = sessionPath(sessionId, activeViewMode);
    if (location.pathname !== path) {
      keepMainOverrideOnRouteRef.current = true;
      navigate(path, { replace: true });
    }
    return true;
  }, [activeViewMode, location.pathname, navigate, workspace.activePane, workspacePanes]);
  const chooseMainFiles = useCallback(() => {
    const sessionId = workspace.activePane ?? workspacePanes[0]?.sessionId;
    if (!sessionId) return;
    ensureSessionRouteForMainOverride();
    setLauncherOpen(false);
    setBrowserWorkspaceEntry(undefined);
    setMainFileHandoff(null);
    setMainFileLocation(".");
    setMainOverride({ kind: "files", request: { sessionId, path: ".", source: "cli" } });
  }, [ensureSessionRouteForMainOverride, workspace.activePane, workspacePanes]);
  const chooseMainTemp = useCallback(async () => {
    ensureSessionRouteForMainOverride();
    setLauncherOpen(false);
    setBrowserWorkspaceEntry(undefined);
    if (mainOverride?.kind === "temp" && runs.some(run => run.id === mainOverride.runId)) return;
    if (activeRun) {
      setMainOverride({ kind: "temp", runId: activeRun.id });
      return;
    }
    const session = await launchSession({ ephemeral: true });
    if (!session) return;
    setMainOverride({ kind: "temp", runId: session.id });
  }, [activeRun, ensureSessionRouteForMainOverride, launchSession, mainOverride, runs]);
  const chooseMainBrowser = useCallback(() => {
    setMainOverride(null);
    setMainFileHandoff(null);
    openConversationBrowser(workspace.activePane ?? undefined, paneActionRef.current ?? undefined, !workspace.activePane, false);
  }, [openConversationBrowser, workspace.activePane]);
  const sidePaneState = useMemo<SidePaneState | null>(() => {
    if (paneChooserOpen) return { kind: "chooser" };
    if (sidePage) return sidePage;
    if (showRun && activeRun) return { kind: "temp", runId: activeRun.id };
    if (filePreviewRequest && (showFileFirst || !activeRun)) {
      return {
        kind: "files",
        sessionId: filePreviewRequest.sessionId,
        path: filePreviewLocation || filePreviewRequest.path,
        source: filePreviewRequest.source,
        ...(filePreviewFocus ? { maximized: true } : {}),
      };
    }
    return null;
  }, [activeRun, sidePage, filePreviewFocus, filePreviewLocation, filePreviewRequest, paneChooserOpen, showFileFirst, showRun]);
  useEffect(() => {
    if (!isHydrated || typeof window === "undefined") return;
    if (import.meta.env.MODE === "test") return;
    if (window.location.pathname !== location.pathname) return;
    const nextSearch = withSidePane(location.search, sidePaneState);
    const target = `${location.pathname}${nextSearch}${location.hash}`;
    const current = `${window.location.pathname}${window.location.search}${window.location.hash}`;
    if (target !== current) window.history.replaceState(window.history.state, "", target);
  }, [isHydrated, location.hash, location.pathname, location.search, sidePaneState]);

  const mainRun = mainOverride?.kind === "temp" ? runs.find(run => run.id === mainOverride.runId) : undefined;
  const sideHistoryEntry = useMemo<PaneHistoryEntry | null>(() => {
    if (!sidePaneState || sidePaneState.kind === "chooser") return null;
    if (sidePaneState.kind === "new") return { kind: "new", label: "New session" };
    if (sidePaneState.kind === "session") {
      const meta = workspacePanes.find(pane => pane.sessionId === sidePaneState.sessionId);
      return { kind: "session", sessionId: sidePaneState.sessionId, label: meta?.name ?? "Session" };
    }
    if (sidePaneState.kind === "devices") {
      return { kind: "devices", ...(sidePaneState.sessionId ? { sessionId: sidePaneState.sessionId } : {}), label: "Browser & devices" };
    }
    if (sidePaneState.kind === "temp") {
      return { kind: "temp", ...(sidePaneState.runId ? { runId: sidePaneState.runId } : {}), label: "Temp session" };
    }
    return {
      kind: "files",
      sessionId: sidePaneState.sessionId,
      path: sidePaneState.path,
      source: sidePaneState.source as PreviewSourceContext,
      label: sidePaneState.path === "." ? "Browse files" : pathBasename(sidePaneState.path),
    };
  }, [runs, sidePaneState, workspacePanes]);
  const mainHistoryEntry = useMemo<PaneHistoryEntry | null>(() => {
    if (mainOverride?.kind === "files") {
      const path = mainFileLocation || mainOverride.request.path;
      return { kind: "files", sessionId: mainOverride.request.sessionId, path, source: mainOverride.request.source,
        label: path === "." ? "Browse files" : pathBasename(path) };
    }
    if (mainOverride?.kind === "temp") {
      return { kind: "temp", runId: mainOverride.runId, label: "Temp session" };
    }
    if (settingsRouteActive) return { kind: "settings", section: route.kind === "settings" ? route.section : undefined, label: "Settings" };
    if (attentionRouteActive) return { kind: "attention",
      filter: route.kind === "attention" ? route.filter : undefined,
      itemId: route.kind === "attention" ? route.itemId : undefined, label: "Attention" };
    if (browserWorkspaceActive) {
      return { kind: "devices", sessionId: browserEntry?.sessionID, preferAgentBrowser: browserEntry?.preferAgentBrowser, label: "Browser & devices" };
    }
    if (launcherOpen) return { kind: "new", label: "New session" };
    const sessionId = route.kind === "session" ? route.sessionId : workspace.activePane;
    if (!sessionId) return null;
    const meta = workspacePanes.find(pane => pane.sessionId === sessionId);
    return { kind: "session", sessionId, view: activeViewMode, label: meta?.name ?? "Session" };
  }, [activeViewMode, browserEntry, browserWorkspaceActive, launcherOpen, mainFileLocation, mainOverride, route, runs, settingsRouteActive, attentionRouteActive, workspace.activePane, workspacePanes]);

  const sidePreviousRef = useRef<PaneHistoryEntry | null>(null);
  const mainPreviousRef = useRef<PaneHistoryEntry | null>(null);
  useEffect(() => {
    if (!sideHistoryEntry) return;
    const previous = sidePreviousRef.current;
    sidePreviousRef.current = sideHistoryEntry;
    if (!previous) return;
    const previousKey = paneHistoryKey(previous);
    const currentKey = paneHistoryKey(sideHistoryEntry);
    if (previousKey === currentKey) return;
    setSideHistory((history) => {
      const next = [previous, ...history.filter(entry => {
        const key = paneHistoryKey(entry);
        return key !== previousKey && key !== currentKey;
      })].slice(0, 8);
      const unchanged = next.length === history.length && next.every((entry, index) => paneHistoryKey(entry) === paneHistoryKey(history[index]!));
      return unchanged ? history : next;
    });
  }, [sideHistoryEntry]);
  useEffect(() => {
    if (!mainHistoryEntry) return;
    const previous = mainPreviousRef.current;
    mainPreviousRef.current = mainHistoryEntry;
    if (!previous) return;
    const previousKey = paneHistoryKey(previous);
    const currentKey = paneHistoryKey(mainHistoryEntry);
    if (previousKey === currentKey) return;
    setMainHistory((history) => {
      const next = [previous, ...history.filter(entry => {
        const key = paneHistoryKey(entry);
        return key !== previousKey && key !== currentKey;
      })].slice(0, 8);
      const unchanged = next.length === history.length && next.every((entry, index) => paneHistoryKey(entry) === paneHistoryKey(history[index]!));
      return unchanged ? history : next;
    });
  }, [mainHistoryEntry]);

  const handoffSessionMessages = useCallback((sessionId: string, mainPane: boolean) => {
    setConversationViewMode(sessionId, "messages");
    if (mainPane && sessionId === workspace.activePane) navigate(sessionPath(sessionId, "messages"));
    useMessagesViewStore.getState().requestExportSelection(sessionId);
  }, [navigate, setConversationViewMode, workspace.activePane]);
  const restoreSideHistory = useCallback((entry: PaneHistoryEntry) => {
    if (entry.kind === "new") { replaceSide(() => choosePage({ kind: "new" })); return; }
    if (entry.kind === "session") { replaceSide(() => choosePage({ kind: "session", sessionId: entry.sessionId })); return; }
    if (entry.kind === "devices") {
      replaceSide(() => choosePage({ kind: "devices", ...(entry.sessionId ? { sessionId: entry.sessionId } : {}), preferAgentBrowser: entry.preferAgentBrowser }));
      return;
    }
    if (entry.kind === "files") {
      replaceSide(() => {
        setPaneChooserOpen(false);
        setSidePage(null);
        setFilePreviewFocus(false);
        setShowFileFirst(true);
        setFilePreviewRequest({ sessionId: entry.sessionId, path: entry.path, source: entry.source });
      });
      return;
    }
    if (entry.kind === "temp") {
      replaceSide(() => {
        if (entry.runId && runs.some(run => run.id === entry.runId)) {
          setPaneChooserOpen(false);
          setSidePage(null);
          selectRun(entry.runId);
          setShowFileFirst(false);
          return;
        }
        void chooseTemp();
      });
    }
  }, [choosePage, chooseTemp, replaceSide, runs, selectRun, setFilePreviewRequest]);
  const restoreMainHistory = useCallback((entry: PaneHistoryEntry) => {
    if (entry.kind === "session") {
      setMainOverride(null); setMainFileHandoff(null);
      if (entry.sessionId !== workspace.activePane) activatePane(entry.sessionId);
      const view = entry.view ?? "terminal";
      setConversationViewMode(entry.sessionId, view);
      navigate(sessionPath(entry.sessionId, view));
      return;
    }
    if (entry.kind === "new") { openLauncher(); return; }
    if (entry.kind === "devices") {
      setMainOverride(null); setMainFileHandoff(null);
      openConversationBrowser(entry.sessionId, undefined, !entry.sessionId, entry.preferAgentBrowser ?? false);
      return;
    }
    if (entry.kind === "settings") { setMainOverride(null); setMainFileHandoff(null); navigate(settingsPath(entry.section)); return; }
    if (entry.kind === "attention") { setMainOverride(null); setMainFileHandoff(null); navigate(attentionPath(entry.filter, entry.itemId)); return; }
    if (entry.kind === "files") {
      ensureSessionRouteForMainOverride();
      setLauncherOpen(false); setBrowserWorkspaceEntry(undefined);
      setMainFileHandoff(null); setMainFileLocation(entry.path);
      setMainOverride({ kind: "files", request: { sessionId: entry.sessionId, path: entry.path, source: entry.source } });
      return;
    }
    if (entry.kind === "temp") {
      ensureSessionRouteForMainOverride();
      setLauncherOpen(false); setBrowserWorkspaceEntry(undefined);
      if (entry.runId && runs.some(run => run.id === entry.runId)) setMainOverride({ kind: "temp", runId: entry.runId });
      else void chooseMainTemp();
    }
  }, [activatePane, chooseMainTemp, ensureSessionRouteForMainOverride, navigate, openConversationBrowser, openLauncher, runs, setConversationViewMode, workspace.activePane]);

  const historyIcon = (entry: PaneHistoryEntry) => {
    if (entry.kind === "session") return entry.view === "messages" ? MessageSquareText : TerminalSquare;
    if (entry.kind === "files") return FolderTree;
    if (entry.kind === "devices") return MonitorSmartphone;
    if (entry.kind === "temp") return SquareTerminal;
    if (entry.kind === "settings") return Settings;
    if (entry.kind === "attention") return Inbox;
    return Plus;
  };
  const historyDescription = (entry: PaneHistoryEntry) => {
    if (entry.kind === "files") return entry.path === "." ? undefined : entry.path;
    if (entry.kind === "session") return entry.view === "messages" ? "Messages" : "Terminal";
    if (entry.kind === "settings") return "Page";
    if (entry.kind === "attention") return "Page";
    return undefined;
  };
  const historyOptions = (entries: PaneHistoryEntry[], restore: (entry: PaneHistoryEntry) => void): PaneHistoryOption[] =>
    entries.map((entry, index) => ({
      id: `${index}-${paneHistoryKey(entry)}`,
      label: entry.label,
      description: historyDescription(entry),
      icon: historyIcon(entry),
      onSelect: () => restore(entry),
      disabled: entry.kind === "session" && !workspacePanes.some(pane => pane.sessionId === entry.sessionId),
    }));

  const mainHandoffSession = !mainOverride && !browserWorkspaceActive && !launcherOpen && !settingsRouteActive && !attentionRouteActive
    ? workspacePanes.find(pane => pane.sessionId === workspace.activePane)
    : undefined;
  const mainHandoff = mainOverride?.kind === "files" && mainFileHandoff
    ? { label: "Hand off", onSelect: () => openHandoff(mainFileHandoff.sessionId, mainFileHandoff.path) }
    : mainHandoffSession?.supportsMessagesView
      ? { label: "Hand off", onSelect: () => handoffSessionMessages(mainHandoffSession.sessionId, true) }
      : null;
  const mainPaneActions: PaneSwitchOption[] = [
    { id: "new", label: "New session", icon: Plus, onSelect: openLauncher },
    { id: "temp", label: "Temp session", icon: SquareTerminal, onSelect: () => { void chooseMainTemp(); } },
    { id: "files", label: "Browse files", icon: FolderTree, onSelect: chooseMainFiles,
      disabled: !workspace.activePane && workspacePanes.length === 0,
      hint: workspace.activePane || workspacePanes.length > 0 ? undefined : "Start a session first" },
    { id: "browser", label: "Browser & devices", icon: MonitorSmartphone, onSelect: chooseMainBrowser },
  ];
  const mainMenu = (
    <PaneSwitchMenu
      ref={paneActionRef}
      pane="main"
      testId="workspace-switch-pane"
      triggerTestId="workspace-switch-pane-button"
      options={mainPaneActions}
      secondaryActions={hasSecondaryPane ? [] : [{ id: "open-side", label: "Open side pane", icon: PanelRightOpen, onSelect: () => { setPaneChooserOpen(true); } }]}
      history={historyOptions(mainHistory, restoreMainHistory)}
      handoff={mainHandoff}
      attached={attached}
    />
  );
  const sideHandoffSession = sidePaneState?.kind === "session"
    ? workspacePanes.find(pane => pane.sessionId === sidePaneState.sessionId)
    : undefined;
  const sideHandoff = sidePaneState?.kind === "files" && sideFileHandoff
    ? { label: "Hand off", onSelect: () => openHandoff(sideFileHandoff.sessionId, sideFileHandoff.path) }
    : sideHandoffSession?.supportsMessagesView
      ? { label: "Hand off", onSelect: () => handoffSessionMessages(sideHandoffSession.sessionId, false) }
      : null;
  const sidePaneActions: PaneSwitchOption[] = [
    { id: "new", label: "New session", icon: Plus, onSelect: () => { replaceSide(() => choosePage({ kind: "new" })); } },
    { id: "temp", label: "Temp session", icon: SquareTerminal, onSelect: () => { replaceSide(() => { void chooseTemp(); }); } },
    { id: "files", label: "Browse files", icon: FolderTree, onSelect: () => { replaceSide(chooseFiles); },
      disabled: !workspacePanes.length, hint: workspacePanes.length ? undefined : "Start a session first" },
    { id: "browser", label: "Browser & devices", icon: MonitorSmartphone, onSelect: chooseBrowser },
  ];
  const sideMenu = (
    <PaneSwitchMenu
      pane="side"
      testId="workspace-switch-side-pane"
      triggerTestId="workspace-switch-side-pane-button"
      options={sidePaneActions}
      secondaryActions={sideBrowser ? [{
        id: "move-browser-main",
        label: "Move browser to main pane",
        icon: ArrowRightLeft,
        onSelect: () => replaceSide(() => openConversationBrowser(sideBrowser.sessionId, paneActionRef.current ?? undefined, !sideBrowser.sessionId, sideBrowser.preferAgentBrowser)),
      }] : []}
      history={historyOptions(sideHistory, restoreSideHistory)}
      handoff={sideHandoff}
    />
  );

  const closeSideSession = () => setSidePage(null);
  const restartInSide = useCallback((sessionId: string) => {
    handleCreatedSession(sessionId, false);
    setSidePage({ kind: "session", sessionId });
  }, [handleCreatedSession, setSidePage]);
  const toggleSideView = useCallback((sessionId: string, mode: PaneViewMode) => {
    setConversationViewMode(sessionId, mode === "terminal" ? "messages" : "terminal");
  }, [setConversationViewMode]);
  const renderSession = (paneMeta: PaneMetadata, side: boolean) => (
    <WorkspacePaneShell
      onRestarted={side ? restartInSide : handleCreatedSession}
      key={paneMeta.sessionId}
      paneMeta={paneMeta}
      isActive={side || paneMeta.sessionId === workspace.activePane}
      isVisible={side || paneMeta.sessionId === workspace.activePane}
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
      onHandoff={openHandoff}
      onSendToComposer={side ? undefined : stageMessageInComposer}
      onToggleView={side ? toggleSideView : handlePaneToggleView}
      onViewSwitchPendingChange={handleViewSwitchPendingChange}
      onTerminalExit={handleExit}
      onTerminalRef={registerTerminalRef}
      onVoiceStart={side ? undefined : startVoiceOnPane}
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
  const renderLauncher = (side: boolean) => (
    <TerminalLauncher
      open={side || launcherOpen}
      folders={folders}
      repair={side ? null : repair}
      onClose={side ? closeSideSession : closeLauncher}
      onLaunch={side && sidePage?.kind === "new" ? options => { void handleLaunch(options, undefined, sidePage, sideGroupId); } : requestLaunch}
      isCreating={isCreating}
      createError={(side || launcherOpen) && Boolean(lastLaunchOptionsRef.current?.side) === side ? createError : null}
      onDismissCreateError={clearError}
      onRetryCreateError={createError?.retry ? handleRetry : undefined}
      defaultBackend={defaultBackend}
      defaultPolicy={defaultPolicy}
      availableBackends={availableBackends}
      availableTargets={availableTargets}
      targetCatalog={targetCatalog}
      targetsLoading={targetsLoading}
      onAgentChange={agentChanged}
      onRefreshTargets={refreshTargetCatalog}
      onOpenMachines={side ? () => setSidePage({ kind: "devices" }) : openMachines}
      accountWorkspace={workspace.activePane} onResumeAccount={side ? target => setSidePage({ kind: "new", target }) : resumeAccount}
      onOpenAccount={() => openSettingsTab("account")} settingsOpen={settingsRouteActive}
      onInstallCapability={installCapability}
      groups={workspaceGroups}
      pendingGroupId={side ? sideGroupId : launcherGroupId}
      onDestinationChange={side ? setSideGroupId : setLauncherGroupId}
      onCreateGroup={createLauncherGroup}
      appearance={launcherAppearance}
      onCreateGroupFromRoles={side ? undefined : requestGroupFromRoles}
      initialTarget={side && sidePage?.kind === "new" ? sidePage.target : launcherInitialTarget}
      onEditShortcuts={openShortcutSettings}
      onEditTemplates={openTemplateSettings}
    />
  );

  // A session owns one terminal transport, even if it is a recently visited tab.
  const sideMeta = sidePage?.kind === "session" ? orderedPanes.find(pane => pane.sessionId === sidePage.sessionId) : undefined;
  const alreadyVisible = sideMeta && !pageActive && sideMeta.sessionId === workspace.activePane;
  const sideSession = alreadyVisible ? undefined : sideMeta;
  const sideMode = (sideSession && conversationViewModes[sideSession.sessionId]) || "terminal";
  const sideSessionContent = (sidePage?.kind === "new" || sidePage?.kind === "session") && <>
    <header className="wc-chrome-surface wc-chrome-fg flex h-11 shrink-0 items-center gap-1 border-b border-wc-default px-2">
      <h2 className="min-w-0 flex-1 truncate text-sm font-medium">{sidePage.kind === "new" ? "New session" : sideMeta?.name ?? "Session"}</h2>
      {sideSession?.supportsMessagesView && (
        <IconButton size="xs" surface="ghost" shape="rounded" aria-label={sideMode === "terminal" ? "Show messages" : "Show terminal"}
          onClick={() => toggleSideView(sideSession.sessionId, sideMode)}>
          {sideMode === "terminal" ? <MessageSquareText /> : <TerminalSquare />}
        </IconButton>
      )}
      {sideMenu}
      <IconButton size="xs" surface="ghost" shape="rounded" aria-label="Close session pane" onClick={closeSideSession}><X /></IconButton>
    </header>
    <div className="relative min-h-0 flex-1 overflow-auto" data-testid="side-session">
      {sidePage.kind === "new" ? renderLauncher(true) : sideSession ? renderSession(sideSession, true) :
        <p className="p-4 text-sm">{alreadyVisible ? "This session is open in the main pane." : hasSessionBaseline ? "Session unavailable" : "Loading session…"}</p>}
    </div>
  </>;

  const filePreview = <>
    {activeRun && <div className={showRun ? "contents" : "hidden"}>
    <RunPanel runs={runs} active={activeRun.id} select={selectRun} mobile={isMobile}
      paneActions={sideMenu}
      containerRef={filePreviewAreaRef} width={effectiveFilePreviewWidth}
      maxWidth={maxFilePreviewWidth} onWidthChange={setFilePreviewWidth}
      keep={id => {
        pendingActivePaneRef.current = id;
        keepRun(id);
        markPendingIntents();
      }}
      close={async id => {
        const failure = await deletePanePermanently(id);
        return !failure;
      }}
    />
  </div>}
  {!showRun && filePreviewRequest && (
    <WorkspaceFilePreview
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
      onLocationChange={setFilePreviewLocation}
      onHandoff={openHandoff}
      onHandoffTargetChange={setSideFileHandoff}
      paneActions={sideMenu}
      onRun={openRunScript}
      onRunCommand={openRunCommand}
    />
  )}</>;

  // Route → workspace state. Surface resets follow actual URL changes only, so
  // a pending router transition cannot clobber local state (browser open,
  // launcher open) on a render that still holds the previous route.
  const routeKey = `${location.pathname}${location.search}`;
  useEffect(() => {
    if (keepMainOverrideOnRouteRef.current) keepMainOverrideOnRouteRef.current = false;
    else {
      setMainOverride(null);
      setMainFileHandoff(null);
    }
    switch (route.kind) {
      case "session":
        setLauncherOpen(false);
        setBrowserWorkspaceEntry(undefined);
        useWorkspaceStore.getState().setSidebarView?.("list");
        return;
      case "archive":
        setLauncherOpen(false);
        setBrowserWorkspaceEntry(undefined);
        useWorkspaceStore.getState().setSidebarView?.("archive");
        if (route.sessionId) {
          setArchiveInitialSessionId(route.sessionId);
          setArchiveDrawerOpen(true);
        } else if (route.full) {
          setArchiveInitialSessionId(null);
          setArchiveDrawerOpen(true);
        } else {
          setArchiveInitialSessionId(null);
          setArchiveDrawerOpen(false);
        }
        return;
      case "settings":
        setLauncherOpen(false);
        setBrowserWorkspaceEntry(undefined);
        useWorkspaceStore.getState().setSidebarView?.("settings");
        useWorkspaceStore.getState().setSettingsModalOpen(false);
        return;
      case "attention":
        setLauncherOpen(false);
        setBrowserWorkspaceEntry(undefined);
        useWorkspaceStore.getState().setSidebarView?.("attention");
        if (route.itemId && !route.itemId.includes(":")) useApprovalsStore.getState().requestOpen(route.itemId);
        return;
      case "devices":
        setLauncherOpen(false);
        setPaneChooserOpen(false);
        useWorkspaceStore.getState().setSidebarView?.("list");
        return;
      case "new":
      case "root":
        return;
    }
    // routeKey is the intentional trigger; route fields mirror that key.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [routeKey]);

  const sessionRouteId = route.kind === "session" ? route.sessionId : null;
  const sessionRouteView = route.kind === "session" ? route.view : "terminal";
  useEffect(() => {
    if (!sessionRouteId || !isHydrated) return;
    const exists = workspacePanes.some((pane) => pane.sessionId === sessionRouteId);
    if (!exists) {
      if (pendingActivePaneRef.current === sessionRouteId) return;
      if (hasSessionBaseline) navigate("/", { replace: true });
      return;
    }
    if (navigatedSessionRef.current && navigatedSessionRef.current !== sessionRouteId) return;
    if (workspace.activePane !== sessionRouteId) {
      if (navigatedSessionRef.current !== sessionRouteId) activatePaneCore(sessionRouteId, true);
    } else if (navigatedSessionRef.current === sessionRouteId) {
      navigatedSessionRef.current = null;
    }
    const currentMode = useMessagesViewStore.getState().viewModes[sessionRouteId] ?? "terminal";
    if (currentMode !== sessionRouteView) setConversationViewMode(sessionRouteId, sessionRouteView);
  }, [
    activatePaneCore,
    hasSessionBaseline,
    isHydrated,
    navigate,
    sessionRouteId,
    sessionRouteView,
    setConversationViewMode,
    workspace.activePane,
    workspacePanes,
  ]);

  useEffect(() => {
    if (route.kind !== "new") return;
    setBrowserWorkspaceEntry(undefined);
    useWorkspaceStore.getState().setSidebarView?.("list");
    setLauncherOpen(true);
  }, [location.pathname, route.kind]);

  useEffect(() => {
    if (route.kind !== "devices" || browserWorkspaceEntry || !isHydrated) return;
    // A direct visit or a removed conversation opens the picker. Never
    // substitute the active pane, which can change while a phone is asleep.
    const state: unknown = location.state;
    const entry = state && typeof state === "object" && "browserConversation" in state ? state : undefined;
    const sessionID = workspacePanes.find(pane => pane.sessionId === entry?.browserConversation)?.sessionId;
    setBrowserWorkspaceEntry({
      sessionID,
      startInPicker: !sessionID,
      preferAgentBrowser: Boolean(sessionID && entry && "preferAgentBrowser" in entry && entry.preferAgentBrowser === true),
    });
  }, [browserWorkspaceEntry, isHydrated, location.state, route.kind, workspacePanes]);

  // Persist the last navigable surface and resolve `/` to it.
  useEffect(() => {
    if (route.kind !== "root") saveLastWorkspaceRoute(location.pathname);
  }, [location.pathname, route.kind]);

  useEffect(() => {
    if (route.kind !== "root" || !isHydrated) return;
    const approvalsIntent = useApprovalsStore.getState();
    if (approvalsIntent.shouldOpenDrawer) {
      navigate(attentionPath(undefined, approvalsIntent.pendingDeepLinkId ?? undefined), { replace: true });
      return;
    }
    const hasSessionParam = new URLSearchParams(location.search).has("session");
    if (hasSessionParam && workspace.activePane) {
      navigate(sessionPath(workspace.activePane, activeViewMode), { replace: true });
      return;
    }
    const last = loadLastWorkspaceRoute();
    if (last) {
      const parsed = parseWorkspaceRoute(last.split("?")[0] ?? last, last.includes("?") ? `?${last.split("?")[1]}` : "");
      const sessionMissing = parsed.kind === "session" && !workspacePanes.some((pane) => pane.sessionId === parsed.sessionId);
      if (!sessionMissing) {
        navigate(last, { replace: true });
        return;
      }
    }
    const fallbackPane = workspace.activePane ?? workspacePanes[0]?.sessionId;
    if (fallbackPane) {
      navigate(sessionPath(fallbackPane, activeViewMode), { replace: true });
      return;
    }
    navigate("/new", { replace: true });
  }, [activeViewMode, isHydrated, location.search, navigate, route.kind, workspace.activePane, workspacePanes]);

  // While session hydration is in flight, show a loading screen to prevent
  // the empty state ("New Terminal" button) from flashing before we know
  // whether any sessions exist.
  if (!isHydrated) {
    return <LaunchScreen />;
  }

  // With the mobile sidebar closed, this button is the only signal there is —
  // so a manually flagged session has to reach it too, as a dot (it has no
  // count of its own, and a real unread count outranks it).
  const otherPanes = orderedPanes.filter(pane => browserWorkspaceActive || pane.sessionId !== activeSidebarPane?.sessionId);
  const sidebarHasFlagged = otherPanes.some((pane) => pane.manuallyUnread);
  const activePaneMeta = workspace.panes.find((pane) => pane.sessionId === workspace.activePane);
  const topbarTitle = activeSidebarPane?.name ?? t(strings.sessionSidebar.title);
  const browserViewButton = agentBrowserReady ? (
    <Button
      data-testid="workspace-browser-view"
      data-view-mode="browser"
      variant="secondary"
      size="sm"
      disabled={viewSwitchPendingPane === activeConversation}
      onClick={event => { openAgentBrowser(event.currentTarget); }}
    >
      <span className="inline-flex items-center gap-1.5">
        <Globe aria-hidden="true" className="size-4 shrink-0" />
        {t(strings.workspaceTargetPicker.viewBrowser)}
      </span>
    </Button>
  ) : (
    <IconButton
      data-testid="workspace-browser-view"
      data-view-mode="browser"
      aria-label={t(strings.workspaceTargetPicker.title.targets)}
      title={t(strings.workspaceTargetPicker.title.targets)}
      surface="ghost"
      shape="rounded"
      size="xs"
      disabled={viewSwitchPendingPane === activeConversation}
      onClick={event => {
        if (activeConversation) openConversationBrowser(activeConversation, event.currentTarget);
      }}
    >
      <Globe />
    </IconButton>
  );
  const paneViewActions = (
    <>
      {!browserWorkspaceActive && browserViewButton}
      {!browserWorkspaceActive && !launcherOpen && !mainOverride && activePaneMeta?.supportsMessagesView && viewToggleButton}
      {mainMenu}
    </>
  );
  const sidebarToggle = (
    <div data-testid="workspace-sidebar-toggle-control" className="h-11 w-14 shrink-0">
      <Button
        ref={mobileSidebarToggle}
        data-testid="workspace-sidebar-toggle"
        variant="ghost"
        size="icon"
        shape="square"
        className="h-11 w-11"
        onClick={() => { if (isMobile) setMobileSidebarOpen(true); else setSidebarCollapsed(false); }}
        title={t(strings.sessionSidebar.open)}
        icon={<WorkspaceUnreadBadge panes={otherPanes} flagged={sidebarHasFlagged} approvalsPendingCount={approvalsPendingCount}><Menu className="size-5" /></WorkspaceUnreadBadge>}
      >{null}</Button>
    </div>
  );
  const browserWorkspace = browserEntry && (
    <Suspense fallback={<section aria-label={t(strings.workspaceTargetPicker.title.targets)} className="flex h-full min-h-0 items-start gap-3 bg-wc-surface-base p-2">
      <IconButton size="xs" surface="ghost" onClick={exitDevices} aria-label={t(strings.workspaceTargetHeader.back)}><ArrowLeft /></IconButton>
      <p role="status" className="flex items-center gap-2 text-sm text-wc-text-secondary">
        <Loader2 className="size-4 animate-spin motion-reduce:animate-none" aria-hidden="true" />{t(strings.workspace.browserDevicesLoading)}
      </p>

    </section>}>
      <ManagedBrowserWorkspace
        key={browserConversationId ? `conversation:${browserConversationId}` : "workspace"}
        sidebarToggle={!sideBrowser && (isMobile || sidebarCollapsed) && sidebarToggle}
        paneActions={sideBrowser ? sideMenu : mainMenu}
        startInPicker={browserEntry.startInPicker}
        preferAgentBrowser={browserEntry.preferAgentBrowser}
        agentBrowserReady={browserConversationId === activeConversation ? agentBrowserReady : undefined}
        exitRef={browserExit}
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
        canOpenSourceConversation={(sessionId) => workspace.panes.some((pane) => pane.sessionId === sessionId && pane.supportsMessagesView)}
      />
    </Suspense>
  );
  const secondaryPane = paneChooserOpen ? (
    <PaneChooser mobile={isMobile} canBrowseFiles={workspacePanes.length > 0} busy={isCreating}
      onSelectNew={() => choosePage({ kind: "new" })}
      onSelectFiles={() => { void chooseFiles(); }}
      onSelectTemp={() => { void chooseTemp(); }}
      onSelectBrowser={chooseBrowser}
      paneActions={sideMenu}
      onClose={() => setPaneChooserOpen(false)} />
  ) : sideBrowser || sideSessionContent ? (
    <SidePagePanel containerRef={filePreviewAreaRef} mobile={overlaySecondaryPane} width={effectiveFilePreviewWidth}
      maxWidth={maxFilePreviewWidth} onWidthChange={setFilePreviewWidth}>
      {sideBrowser ? browserWorkspace : sideSessionContent}
    </SidePagePanel>
  ) : filePreview;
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
      data-display-mode="sidebar"
      data-wc-view-mode={activeViewMode}
    >
      <TopSafeArea testId="workspace-top-edge">
        <BannerRegion banners={banners} />
        {!browserWorkspaceActive && (
          <div
            data-testid="workspace-sidebar-topbar"
            className={cn("wc-chrome-surface wc-chrome-fg flex shrink-0 items-center gap-2 ps-[max(0.5rem,var(--wc-safe-left,0px))] pe-[max(0.5rem,var(--wc-safe-right,0px))]",
              "h-11 border-b border-wc-default", !sidebarCollapsed && "md:hidden")}
          >
            {sidebarToggle}
            {launcherOpen ? <div className="flex min-w-0 flex-1 items-center gap-2 text-sm font-semibold">
              <img alt="" src="/public/logo.svg" className="size-7" />Web Console
            </div> : <div
              data-testid="workspace-sidebar-active-title"
              className="min-w-0 flex-1 select-none truncate text-sm font-medium touch-manipulation"
              title={topbarTitle}
              {...(!browserWorkspace && activeSidebarPane
                ? sidebarHeaderPressGesture.getGestureHandlers(activeSidebarPane.sessionId)
                : {})}
            >
              {topbarTitle}
            </div>}
            {(isMobile || sidebarCollapsed) && paneViewActions}
          </div>
        )}
      </TopSafeArea>

      {/* Main content area */}
      <div
          ref={sidebarLayoutRef}
          className="flex flex-1 min-w-0 min-h-0 overflow-hidden"
        >
            <div id="workspace-sessions-sidebar" className={!isMobile && sidebarCollapsed ? "hidden" : "contents"}>
            <Profiler id="SessionSidebar" onRender={onProfilerRender}>
            <WorkspaceSessionSidebar
              navigation={{ panes: orderedPanes, groups: workspace.groups, roles: workspace.roles,
                activePane: pageActive ? null : workspace.activePane, viewModes: conversationViewModes, lastVisitedBySession,
                sortMode: workspace.sidebarSortMode, originBySession }}
              containerRef={sidebarLayoutRef}
              isMobile={isMobile}
              mobileOpen={mobileSidebarOpen}
              isCreating={isCreating}
              onCloseMobile={() => { setMobileSidebarOpen(false); }}
              onOpenApprovals={openApprovals}
              approvalsPendingCount={approvalsPendingCount}
              onOpenMobile={() => { setMobileSidebarOpen(true); }}
              onActivatePane={activateSidebarPane}
              onOpenBeside={sessionId => replaceSide(() => choosePage({ kind: "session", sessionId }))}
              onPromoteScratchRun={promoteScratchRun}
              onClosePane={requestClosePane}
              onDeletePanePermanently={requestPermanentDelete}
              onNewTerminal={handleNewTerminal}
              launcherActive={launcherOpen}
              onCollapseSidebar={() => setSidebarCollapsed(true)}
              onOpenLauncher={openLauncher}
              onNewSessionInGroup={handleNewSessionInGroup}
          onStartRole={startRoleFromSurface}
          onHandoffToRole={handoffToRole}
          onOpenRoleMenu={openRoleMenu}
              onOpenArchiveDrawer={(sessionId) => {
                setMobileSidebarOpen(false);
                navigate(sessionId ? archivePath(sessionId) : "/archive?full=1");
              }}
            />
            </Profiler>
            </div>
          <div ref={filePreviewAreaRef} className="relative flex min-w-0 flex-1 min-h-0 overflow-hidden">
          <div className="relative flex min-w-0 flex-1 flex-col overflow-hidden">
          {/* Desktop keeps the pane view actions in the same horizontal band as
           * the sidebar header while the sidebar is open. Mobile and collapsed
           * sidebars place them in the single topbar row instead. */}
          {!browserWorkspaceActive && !isMobile && !sidebarCollapsed && (
            <div
              data-testid="workspace-pane-actions"
              role="toolbar"
              aria-label={t(strings.workspace.terminalViewControls)}
              className="wc-chrome-surface wc-chrome-fg z-wc-chrome-raised flex h-11 shrink-0 items-center justify-end gap-1.5 border-b border-wc-default px-2"
            >
              <span className="min-w-0 flex-1 truncate text-sm font-medium" title={launcherOpen ? "Web Console" : topbarTitle}>
                {launcherOpen ? "Web Console" : topbarTitle}
              </span>
              {paneViewActions}
            </div>
          )}
          <div className="relative flex min-h-0 min-w-0 flex-1 flex-col">
          <div ref={maskBrowserUnderlay} aria-hidden={pageActive || Boolean(mainOverride) || undefined}
            style={mainOverride ? { visibility: "hidden", opacity: 0 } : browserUnderlayStyle}
            className={cn("relative min-h-0 min-w-0 flex-1 overflow-hidden", filePreviewFocus && "invisible")}>
            {orderedPanes.filter(pane => mountedTabSessions.has(pane.sessionId) && pane !== sideSession)
              .map(pane => renderSession(pane, false))}
          </div>
          <div hidden={!launcherOpen || Boolean(mainOverride)} className="absolute inset-0 overflow-auto bg-wc-surface-base" data-testid={sessionPanes.length ? "launcher-workspace" : "first-run-journey"}>
            {launcherOpen && !sessionPanes.length && <ActivationSetupCard />}
            {launcherOpen && hydrationError && <ErrorBanner error={hydrationError} onDismiss={clearHydrationError} onRetry={hydrationError.retry ? () => window.location.reload() : undefined} />}
            {/* Terminal Launcher */}
            {renderLauncher(false)}

          </div>
          {browserWorkspaceActive && !mainOverride && <div className="absolute inset-0">{browserWorkspace}</div>}
          {settingsRouteActive && !mainOverride && (
            <div className="absolute inset-0 z-wc-chrome-raised" data-testid="settings-route">
              <Suspense fallback={null}>
                <SettingsPage
                  section={route.kind === "settings" ? route.section : undefined}
                  sessions={sessionPanes}
                  onDeleteSession={requestClosePane}
                  onRequestClose={leavePageRoute}
                  onStartSessionForMachine={openLauncherForMachine}
                  onInstallCapability={installCapability}
                />
              </Suspense>
            </div>
          )}
          {attentionRouteActive && !mainOverride && (
            <div className="absolute inset-0 z-wc-chrome-raised" data-testid="attention-route">
              <Suspense fallback={null}>
                <ApprovalsDrawer
                  open
                  embedded
                  filter={route.kind === "attention" ? route.filter as "needs-you" | "pending" | "all" | "resolved" | "expired" | undefined : undefined}
                  onFilterChange={(next) => { navigate(attentionPath(next)); }}
                  selectedItemId={route.kind === "attention" ? route.itemId : undefined}
                  onSelectItem={(itemId) => {
                    navigate(attentionPath(route.kind === "attention" ? route.filter : undefined, itemId ?? undefined), { replace: true });
                  }}
                  onClose={closeApprovals}
                  onActivateSession={openAttentionSession}
                />
              </Suspense>
            </div>
          )}
          {mainOverride && (
            <div className="absolute inset-0 z-wc-chrome-raised flex min-h-0 min-w-0 flex-col bg-wc-surface-base" data-testid="main-pane-page">
              {mainOverride.kind === "files" ? (
                <WorkspaceFilePreview
                  request={mainOverride.request}
                  mobile={false}
                  embedded
                  recentFiles={filePreviewRecent}
                  onOpenRecent={(sessionId, path) => {
                    setMainFileLocation(path);
                    setMainFileHandoff(null);
                    setMainOverride({ kind: "files", request: { sessionId, path, source: "message_link" } });
                  }}
                  width={effectiveFilePreviewWidth}
                  maxWidth={maxFilePreviewWidth}
                  focusMode={false}
                  containerRef={filePreviewAreaRef}
                  onWidthChange={setFilePreviewWidth}
                  onFocus={() => {}}
                  onRestore={() => {}}
                  onClose={() => { setMainOverride(null); setMainFileHandoff(null); }}
                  onLocationChange={setMainFileLocation}
                  onHandoff={openHandoff}
                  onHandoffTargetChange={setMainFileHandoff}
                  onRun={openRunScript}
                  onRunCommand={openRunCommand}
                />
              ) : mainRun ? (
                <RunPanel
                  runs={runs}
                  active={mainRun.id}
                  select={(id) => { setMainOverride({ kind: "temp", runId: id }); }}
                  mobile={false}
                  embedded
                  containerRef={filePreviewAreaRef}
                  width={effectiveFilePreviewWidth}
                  maxWidth={maxFilePreviewWidth}
                  onWidthChange={setFilePreviewWidth}
                  keep={(id) => {
                    pendingActivePaneRef.current = id;
                    keepRun(id);
                    markPendingIntents();
                  }}
                  close={async (id) => {
                    const failure = await deletePanePermanently(id);
                    if (!failure) setMainOverride(null);
                    return !failure;
                  }}
                />
              ) : (
                <p role="status" className="p-4 text-sm text-wc-text-secondary">Starting temporary terminal…</p>
              )}
            </div>
          )}
          </div>
          </div>
          {!overlaySecondaryPane && secondaryPane}
          </div>
        </div>

      {overlaySecondaryPane && secondaryPane}

      {runScriptRequest && <RunScriptDialog path={runScriptRequest.path} text={runScriptRequest.text} onClose={() => { setRunScriptRequest(null); }} onRun={runScript} />}
      {runCommandRequest && <RunCommandDialog command={runCommandRequest.command} workingDir={runCommandRequest.workingDir} onClose={() => { setRunCommandRequest(null); }} onRun={runCommand} />}

      {/* Bottom bar */}
      <div
        className={cn("relative z-wc-chrome shrink-0", pageActive && "hidden")}
        style={mobileSideBySide && Boolean(secondaryPane) ? { width: `calc(100% - ${effectiveFilePreviewWidth}px)` } : undefined}
      >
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
          visible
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

      {machineDrawerSurface}


      {/* Appearance Modal */}
      <DeferredSurface active={workspace.appearanceModalPane !== null}><AppearanceModal /></DeferredSurface>

      {/* Manage Groups drawer (opened from SessionSidebar menus) */}
      <ManageGroupsDrawer />

      {/* Rendered once, here: the sidebar opens the group menu, and a dialog
          owned by whichever one was clicked would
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
        onManageAgent={manageArchivedAgent}
        activeSessionId={workspace.activePane}
        onSendToComposer={sendArchivedMessageToComposer}
        onReopened={handleArchiveReopened}
        onBackgroundResume={result => handleCreatedSession(result.new_session_id, false)}
        livePanes={workspacePanes}
        onActivateSession={activateSidebarPane}
        preferOrphans={archivePreferOrphans}
      /></DeferredSurface>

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

      {browserNotice && browserNotice === activeConversation && agentBrowserReady && !pageActive && !archiveUndo && (
        <div role="status" data-testid="agent-browser-notice"
          className="fixed bottom-[min(40dvh,calc(8rem+var(--wc-safe-bottom,0px)))] start-1/2 z-[var(--layer-toast)] flex w-max max-w-[94vw] -translate-x-1/2 items-center gap-2 rounded-xl border border-wc-default bg-wc-surface-raised ps-4 pe-1 py-1 text-sm text-wc-text-primary shadow-xl rtl:translate-x-1/2">
          <MonitorSmartphone aria-hidden="true" className="size-4 shrink-0" />
          <span>{t(strings.workspaceTargetPicker.browserReady)}</span>
          <button type="button" className="min-h-11 font-semibold text-wc-accent underline underline-offset-4" onClick={() => { openAgentBrowser(paneActionRef.current ?? undefined); }}>
            {t(strings.workspaceTargetPicker.viewBrowser)}
          </button>
          <button type="button" className="grid size-11 shrink-0 place-items-center rounded-lg" aria-label={t(strings.workspaceTargetPicker.dismissBrowserNotice)} onClick={() => { setBrowserNotice(undefined); }}><X aria-hidden="true" className="size-4" /></button>
        </div>
      )}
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
