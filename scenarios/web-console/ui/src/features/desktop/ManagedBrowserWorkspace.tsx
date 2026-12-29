import { openSession } from "../../../../../device-control/extension-client/availability";
import { ChromeAgentPrompt } from "../../../../../device-control/extension-client/ChromeGuide";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";
import { offerSharedTab } from "./chromeBridge";
import { copyText } from "../../lib/clipboard";
import type { AgentView } from "./AgentPresentation";
import { ChromeConnection, googleCloud } from "./ChromeConnection";
import { newRequestId } from "../../lib/requestId";
import { useImperativeHandle, type Ref, type ReactNode, useCallback, useEffect, useRef, useState } from "react";
import { Globe, Hand, History, Keyboard, Loader2, Share2, Undo2 } from "lucide-react";
import { flushSync } from "react-dom";
import { useTranslation } from "react-i18next";
import { strings } from "../../consts/strings";
import { runCapabilityAction } from "../../api/capabilities";
import { APIError, createFailureSequenceReporter, errorReference, logActionFailure, requireSuccessfulResponse, toErrorInfo } from "../../lib/errors";
import { Button } from "@vrooli/react-component-library/Button/2";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import type { BrowserHubPaneHandle } from "./BrowserHubPane";
import { BrowserPane, type BrowserInputFrame, type BrowserPaneSession } from "./BrowserPane";
import { BrowseChromeDesktop, BrowserNavigationSlot, ManagedBrowserNavigation, type BrowserHistoryOperation } from "./ManagedBrowserNavigation";
import { useStudioLaunch } from "./useStudioLaunch";
import { WorkspaceTargetHeader, type WorkspaceTargetCommand } from "./WorkspaceTargetHeader";
import { discoverRunBrowser, RunBrowserTarget } from "./RunBrowserTarget";
import { LiveScreenInspection } from "./LiveScreenInspection";
import { toBrowserHubRecordingInput } from "./browserHubInput";
import { startWorkspaceFrameSampler } from "./workspaceFrameSampler";
import { startWorkspaceFrameStream } from "./workspaceFrameStream";
import type { BrowserSurfaceInput, SurfaceSize } from "./remoteSurface";
import { WorkspaceTargetPicker, type EmulatorProfile, type WorkspaceTargetSummary } from "./WorkspaceTargetPicker";
import { NativeDeviceWorkspacePane, type DeviceInput, type DeviceKeyInput } from "./NativeDeviceWorkspacePane";
import { deviceScreenBlocked, fetchTarget, getConversationTarget, listBrowserSessionProfiles, route, workspaceTargetRequest, type BrowserSessionProfile, type DeviceTarget, type PhysicalDeviceDiscovery, type TargetProvider, type WorkspaceTargetRef } from "./workspaceTargetAPI";
import { TargetScreenshotHistory, type ScreenshotCheckpoint } from "./TargetScreenshotHistory";
import type { PaneViewMode } from "../../stores/useMessagesViewStore";

type BrowserTarget = WorkspaceTargetSummary & {
  kind: "browser";
  provider?: string;
  managed_extensions?: Record<string, string>;
  url?: string;
  is_default?: boolean;
  control_id?: string;
  agent_run_id?: string;
  actor_label?: string;
  return_to_run_id?: string;
  return_actor_label?: string;
  return_actor_session_id?: string;
};
type ManagedTarget = BrowserTarget | DeviceTarget;
type Claim = ManagedTarget & { lease_id: string; lease_expires_at: string };
class TargetProviderMismatchError extends Error {
  readonly code = "target_provider_mismatch";
  readonly category = "validation" as const;
  readonly retry = false;
}
const browserPreferenceKey = "web-console.browser-workspace.browser-source";
const lastTargetKey = "web-console.browser-workspace.last-target";
const emulatorBootKey = "web-console.browser-workspace.emulator-boot";
const desktopViewport = { width: 1280, height: 720 };
const emulatorBootWait = 180_000;
const deviceSnapshotDelayMs = 250;
const tvSnapshotDelayMs = 1_250;
const deviceSnapshotIntervals = { active: 180, idle: 700, recovery: 700 };
const inventoryCheckIntervalMs = 1_000;
const inventoryDiscoveryWindowMs = 20_000;

type EmulatorBootReceipt =
  | { state: "starting" }
  | { state: "ready"; target: DeviceTarget }
  | { state: "failed"; code?: string };

function sameSize(frame: SurfaceSize | undefined, viewport: SurfaceSize) {
  return frame?.width === viewport.width && frame.height === viewport.height;
}

function paintCanvas(canvas: HTMLCanvasElement, frame: ImageBitmap | HTMLCanvasElement) {
  if (!sameSize(canvas, frame)) {
    canvas.width = frame.width;
    canvas.height = frame.height;
  }
  canvas.getContext("2d")?.drawImage(frame, 0, 0);
}

const browserRequest = (endpoint: string, options?: Parameters<typeof workspaceTargetRequest>[2]) =>
  workspaceTargetRequest("browser", endpoint, options);

const historyPath = (targetId: string, checkpointId?: string) =>
  route(targetId, checkpointId ? `history/${encodeURIComponent(checkpointId)}` : "history");
const browserHistory = (targetId: string, checkpointId: string | undefined, signal: AbortSignal) =>
  fetchTarget("browser", historyPath(targetId, checkpointId), { signal });
const deviceHistory = (targetId: string, checkpointId: string | undefined, signal: AbortSignal) =>
  fetchTarget("device", historyPath(targetId, checkpointId), { signal });

const providerFor = (kind?: WorkspaceTargetSummary["kind"]): TargetProvider => !kind || kind === "browser" ? "browser" : "device";
const storedTarget = (target: ManagedTarget) => target.kind === "browser" ? target.id : `native:${target.id}`;

async function readTarget(response: Response, provider: TargetProvider): Promise<ManagedTarget> {
  if (provider === "device") return response.json() as Promise<DeviceTarget>;
  return { ...await response.json(), kind: "browser" } as BrowserTarget;
}

async function requestOpenTarget({ provider, id }: WorkspaceTargetRef, signal?: AbortSignal) {
  const response = provider === "browser"
    ? await browserRequest(route(id, "open"), { method: "POST", signal })
    : await workspaceTargetRequest(provider, route(id, "state"), { signal });
  const opened = await readTarget(response, provider);
  if (opened.id !== id || (provider === "device" && opened.kind !== "device" && opened.kind !== "emulator")) {
    throw new TargetProviderMismatchError();
  }
  return opened;
}

async function loadTargets(provider: TargetProvider, signal: AbortSignal, publish: (targets: ManagedTarget[], pending: boolean) => void) {
  const response = await workspaceTargetRequest(provider, "", { signal });
  if (provider === "browser") {
    const { targets } = await response.json() as { targets?: BrowserTarget[] };
    publish((targets ?? []).map((target) => ({ ...target, kind: "browser" })), false);
    return;
  }
  const deadline = Date.now() + inventoryDiscoveryWindowMs;
  let snapshot = await response.json() as { targets?: DeviceTarget[]; discovery_pending?: boolean };
  while (!signal.aborted) {
    const pending = snapshot.discovery_pending === true && Date.now() < deadline;
    publish(snapshot.targets ?? [], pending);
    if (!pending) return;
    await new Promise<void>((resolve) => window.setTimeout(resolve, inventoryCheckIntervalMs));
    if (signal.aborted) return;
    const next = await workspaceTargetRequest(provider, "", { signal });
    snapshot = await next.json() as typeof snapshot;
  }
}

export interface BrowserWorkspaceDestination {
  mode: PaneViewMode;
  sessionId?: string;
}

interface ManagedBrowserWorkspaceProps {
  sidebarToggle?: ReactNode;
  paneActions?: ReactNode;
  startInPicker?: boolean;
  agentBrowserReady?: boolean;
  preferAgentBrowser?: boolean;
  exitRef?: Ref<(afterRelease?: () => void) => void>;
  onClose: (destination?: BrowserWorkspaceDestination) => void;
  /**
   * Where the leading arrow goes when there is nowhere left to step back
   * inside the browser (the picker root). A host that shows this workspace in a
   * side pane uses it to return to the pane's options instead of closing it.
   */
  onBackToPaneOptions?: () => void;
  onOpenMachineDesktop?: (machineId: string, returnFocus: HTMLElement | null) => void;
  conversation?: { id: string; name?: string };
  handoffConversation?: { id: string; name: string };
  conversationViews?: { terminal: boolean; messages: boolean };
  canOpenSourceConversation?: (sessionId: string) => boolean;
}

export function ManagedBrowserWorkspace({
  sidebarToggle, paneActions, startInPicker: requestedPicker = false, agentBrowserReady, preferAgentBrowser, exitRef, onClose, onBackToPaneOptions, onOpenMachineDesktop, conversation, handoffConversation,
  conversationViews, canOpenSourceConversation,
}: ManagedBrowserWorkspaceProps) {
  const { t: translateRaw } = useTranslation();
  const t = translateRaw as (key: string, options?: Record<string, unknown>) => string;
  const viewer = useRef<HTMLElement>(null);
  const [target, setTarget] = useState<ManagedTarget>();
  const [targets, setTargets] = useState<ManagedTarget[]>([]);
  const [chromeStart] = useState(() => new URLSearchParams(location.search).get("chromeStart"));
  const startInPicker = requestedPicker || chromeStart === "google-cloud" || chromeStart === "new-tab" || chromeStart === "install";
  const [picker, setPicker] = useState(startInPicker);
  const [addressSlot, setAddressSlot] = useState<HTMLDivElement | null>(null);
  const [connectChrome, setConnectChrome] = useState(chromeStart === "install" || chromeStart === "google-cloud" || chromeStart === "new-tab");
  const [chromeAutoStart] = useState(chromeStart === "install");
  const [runBrowser, setRunBrowser] = useState<BrowserPaneSession>();
  const [runDriver, setRunDriver] = useState<"human" | "agent" | "idle">("idle");
  const [browserPreference, setBrowserPreference] = useState(() => localStorage.getItem(browserPreferenceKey) || "auto");
  const [sharedConversation, setSharedConversation] = useState<string>();
  const [runBrowserAvailable, setRunBrowserAvailable] = useState<boolean>();
  const [lookupError, setLookupError] = useState<string>();
  const reportLookupFailure = useCallback((failure: unknown) => {
    const denied = failure instanceof APIError && [401, 403].includes(failure.status);
    // The pane endpoint supplies a safe, specific recovery message for service
    // failures. A generic refresh prompt hides a missing service registration.
    const dependency = failure instanceof APIError && failure.status === 503 &&
      failure.code === "dependency_unavailable" && failure.category === "dependency";
    setLookupError(dependency ? failure.message : t(denied
      ? strings.workspaceTargetError.inventoryRestricted
      : strings.workspaceTargetError.agentLookupFailed));
    setRunBrowserAvailable(false);
  }, [t]);

  useEffect(() => {
    // A later conversation poll can recover while the picker stays open.
    if (agentBrowserReady !== undefined) {
      setRunBrowserAvailable(undefined);
      if (agentBrowserReady) setLookupError(undefined);
    }
  }, [agentBrowserReady]);
  const [switchingFromRun, setSwitchingFromRun] = useState(false);
  const runBrowserPane = useRef<BrowserHubPaneHandle>(null);
  const afterRunBrowserClose = useRef<() => void>();
  const [inventoryErrors, setInventoryErrors] = useState<Partial<Record<TargetProvider, "browserTargetsUnavailable" | "deviceTargetsUnavailable" | "inventoryRestricted">>>({});
  // Async state for the dependency heal action (restarting, failed, done).
  const [providerFix, setProviderFix] = useState<{ pending: boolean; outcome?: { success: boolean; text: string } }>({ pending: false });
  const [inventoryLoading, setInventoryLoading] = useState<TargetProvider[]>([]);
  const inventoryRequest = useRef<AbortController>();
  const openingRequest = useRef<AbortController>();
  const [showPhysical, setShowPhysical] = useState(false);
  const [showMachines, setShowMachines] = useState(false);
  const [chromeMachine, setChromeMachine] = useState<string>();
  const [showBrowserProfiles, setShowBrowserProfiles] = useState(false);
  const [browserProfiles, setBrowserProfiles] = useState<BrowserSessionProfile[]>();
  const [browserProfilesLoading, setBrowserProfilesLoading] = useState(false);
  const browserProfileCatalog = useRef<AbortController>();
  const [physicalDiscovery, setPhysicalDiscovery] = useState<PhysicalDeviceDiscovery>();
  const [connectingDevice, setConnectingDevice] = useState<DeviceTarget>();
  const [emulatorPlatform, setEmulatorPlatform] = useState("android");
  const [emulatorProfiles, setEmulatorProfiles] = useState<EmulatorProfile[]>();
  const [emulatorProfilesLoading, setEmulatorProfilesLoading] = useState(false);
  const emulatorCatalog = useRef<AbortController>();
  const [startingEmulator, setStartingEmulator] = useState<EmulatorProfile>();
  const emulatorStartup = useRef<AbortController>();
  const [opening, setOpening] = useState(true);
  const [busy, setBusy] = useState(false);
  const [openAttempt, setOpenAttempt] = useState(0);
  const [error, setError] = useState("");
  const studio = useStudioLaunch(
    picker || Boolean(target && !runBrowser && target.availability === "ready"),
    picker ? undefined : target,
    () => { setError(t(strings.workspaceTargetHeader.studioUnavailable)); },
  );
  const [frameHealth, setFrameHealth] = useState<"ok" | "retrying" | "unavailable">("ok");
  const frameError = frameHealth !== "ok";
  const [privateStep, setPrivateStep] = useState(false);
  const [size, setSize] = useState<SurfaceSize>();
  const [frameViewport, setFrameViewport] = useState<SurfaceSize>();
  const [browserViewport, setBrowserViewport] = useState<SurfaceSize>();
  const [waitingForViewport, setWaitingForViewport] = useState(false);
  const [viewportDelayed, setViewportDelayed] = useState(false);
  const [lease, setLease] = useState("");
  const [navigation, setNavigation] = useState<string>();
  const queuedAddress = useRef<string>();
  const [navigationQueued, setNavigationQueued] = useState(false);
  const [navigating, setNavigating] = useState(false);
  const [waitingForBrowserPaint, setWaitingForBrowserPaint] = useState(false);
  const browserPaintEpoch = useRef(0);
  const [streamEpoch, setStreamEpoch] = useState(0);
  const [returnedToBrowserStart, setReturnedToBrowserStart] = useState(false);
  const [copiedTargetID, setCopiedTargetID] = useState("");
  const [keyboardOpen, setKeyboardOpen] = useState(false);
  const [checkpoint, setCheckpoint] = useState<ScreenshotCheckpoint>();
  const reviewing = useRef(false);
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const refreshLiveFrame = useRef<() => void>();
  const [shareTarget, setShareTarget] = useState<string>();
  const [inspectionOpen, setInspectionOpen] = useState(false);
  const inspectionCanvas = useRef<HTMLCanvasElement | null>(null);
  const inspectTrigger = useRef<HTMLButtonElement>(null);
  const activityReturnFocus = useRef<HTMLElement | null>(null);
  const [activityOpen, setActivityOpen] = useState(false);
  const attachInspectionCanvas = useCallback((canvas: HTMLCanvasElement | null) => {
    inspectionCanvas.current = canvas;
    if (canvas && canvasRef.current) paintCanvas(canvas, canvasRef.current);
  }, []);
  const operationPending = useRef(false);
  const leaseRenewalFailureReporter = useRef(createFailureSequenceReporter("workspace_target.lease.renew"));
  const frameFailureReporter = useRef(createFailureSequenceReporter("workspace_target.frame.load"));
  const pendingCreation = useRef<{ key: string; profileId?: string }>();
  const expiresAt = useRef(0);
  const leaseControlID = useRef<string>();
  const operationVersion = useRef(0);
  const targetId = target?.id;
  const provider = providerFor(target?.kind);
  const browser = target?.kind === "browser" ? target : undefined;
  const displayedViewport = frameViewport ?? size;
  const narrowBrowser = (displayedViewport?.width ?? 0) < (displayedViewport?.height ?? 0);
  const deviceBlocked = target && target.kind !== "browser" && deviceScreenBlocked(target);
  const tvPreview = target?.kind === "device" && target.device_class === "tv";
  const canObserve = target?.kind === "browser" || (!deviceBlocked && target?.can_observe !== false);
  const conversationId = conversation?.id;
  const sharedTab = runBrowser ? runBrowser.mode === "user-attached" : Boolean(conversationId && sharedConversation === conversationId && runBrowserAvailable);
  const runTarget: WorkspaceTargetSummary | undefined = conversation && (runBrowser || (runBrowserAvailable ?? agentBrowserReady)) ? {
    id: conversation.id,
    name: t(sharedTab ? strings.workspaceTargetHeader.sharedChrome : strings.workspaceTargetHeader.agentBrowser),
    kind: "browser",
    source: "active-run",
    driver: "agent",
    availability: "ready",
    attached_conversations: [{ id: conversation.id, label: conversation.name || "This conversation" }],
  } : undefined;
  const namedTarget = (item: WorkspaceTargetSummary & { url?: string }) => {
    if (item.kind !== "browser" || item.source || !["", "New browser", "Browser"].includes(item.name)) return item;
    let name = item.session_profile_name;
    if (!name && item.url) {
      try { name = new URL(item.url).hostname; } catch { /* A blank session has no hostname. */ }
    }
    return { ...item, name: (name || t(strings.workspaceTargetHeader.browser)) + " · " + item.id.slice(-4).toUpperCase() };
  };
  const displayedTarget = runBrowser ? runTarget : target && namedTarget(target);
  const inventory = [...(runTarget ? [runTarget] : []), ...targets.map(namedTarget)];
  const isSelected = (item: WorkspaceTargetSummary) => item.id === displayedTarget?.id && item.source === displayedTarget.source && item.kind === displayedTarget.kind;
  const browserSessions = displayedTarget?.kind === "browser" ? [
    displayedTarget, ...inventory.filter(item => item.kind === "browser" && item.availability === "ready" && !isSelected(item)),
  ] : undefined;
  const runBrowserUnavailable = useCallback((finished: boolean) => {
    const next = afterRunBrowserClose.current;
    afterRunBrowserClose.current = undefined;
    setSwitchingFromRun(false);
    if (next && !finished) {
      setError(t(strings.workspaceTargetError.browserControlNotReturned));
      return;
    }
    setRunBrowser(undefined);
    setRunBrowserAvailable(false);
    if (next) next();
    else {
      setError(t(strings.workspaceTargetError.runBrowserUnavailable));
      setPicker(true);
    }
  }, []);

  useEffect(() => { viewer.current?.focus(); }, []);

  useEffect(() => () => {
    emulatorStartup.current?.abort();
    emulatorCatalog.current?.abort();
    browserProfileCatalog.current?.abort();
    inventoryRequest.current?.abort();
  }, []);

  const selectCheckpoint = useCallback((next: ScreenshotCheckpoint | undefined) => {
    reviewing.current = Boolean(next);
    setCheckpoint(next);
  }, []);

  const select = useCallback((next: ManagedTarget, keepAddress = false) => {
    setShareTarget(undefined);
    setStreamEpoch(++browserPaintEpoch.current);
    selectCheckpoint(undefined);
    setInspectionOpen(false);
    setActivityOpen(false);
    setKeyboardOpen(false);
    setSize(undefined);
    setFrameViewport(undefined);
    setBrowserViewport(undefined);
    setWaitingForViewport(false);
    setViewportDelayed(false);
    setFrameHealth("ok");
    setTarget(next);
    if (!keepAddress) {
      setNavigation(undefined);
      queuedAddress.current = undefined;
      setNavigationQueued(false);
    }
    setReturnedToBrowserStart(false);
    setWaitingForBrowserPaint(false);
    localStorage.setItem(lastTargetKey, storedTarget(next));
  }, [selectCheckpoint]);

  const refreshTargets = useCallback(() => {
    inventoryRequest.current?.abort();
    const controller = new AbortController();
    inventoryRequest.current = controller;
    const { signal } = controller;
    const providers: TargetProvider[] = ["browser", "device"];
    setInventoryErrors({});
    setInventoryLoading(providers);
    for (const provider of providers) {
      const finishLoading = () => setInventoryLoading((current) => current.filter((item) => item !== provider));
      void loadTargets(provider, signal, (results, pending) => {
        if (signal.aborted) return;
        setTargets((current) => {
          const other = current.filter((target) => providerFor(target.kind) !== provider);
          return provider === "browser" ? [...results, ...other] : [...other, ...results];
        });
        if (results.length || !pending) finishLoading();
      }).catch((cause: unknown) => {
        if (!signal.aborted) {
          logActionFailure(`workspace_target.${provider}_targets.list`, cause);
          const restricted = cause instanceof APIError && [401, 403].includes(cause.status);
          if (restricted) setTargets((current) => current.filter((item) => providerFor(item.kind) !== provider));
          setInventoryErrors((current) => ({
            ...current,
            [provider]: restricted ? "inventoryRestricted" :
              provider === "browser" ? "browserTargetsUnavailable" : "deviceTargetsUnavailable",
          }));
        }
      }).finally(() => {
        if (!signal.aborted) finishLoading();
      });
    }
    return signal;
  }, []);

  // Heal the browser/device inventory provider (Device Control) when it is down.
  const restartDeviceControl = useCallback(async () => {
    setProviderFix({ pending: true });
    try {
      const result = await runCapabilityAction("device-control", "scenario_restart");
      if (result.success) {
        setProviderFix({ pending: false, outcome: { success: true, text: t(strings.workspaceTargetError.deviceControlRestarted) } });
        refreshTargets();
      } else {
        setProviderFix({ pending: false, outcome: { success: false, text: result.message || t(strings.workspaceTargetError.deviceControlRestartFailed) } });
      }
    } catch (cause) {
      logActionFailure("workspace_target.device_control.restart", cause);
      setProviderFix({ pending: false, outcome: { success: false, text: t(strings.workspaceTargetError.deviceControlRestartFailed) } });
    }
  }, [refreshTargets, t]);

  const dependencyDown = inventoryErrors.browser === "browserTargetsUnavailable" || inventoryErrors.device === "deviceTargetsUnavailable";
  const recovery = dependencyDown ? {
    message: t(strings.workspaceTargetError.deviceControlDown),
    actionLabel: t(strings.workspaceTargetError.restartDeviceControl),
    pendingLabel: t(strings.workspaceTargetError.restartingDeviceControl),
    pending: providerFix.pending,
    onRun: () => { void restartDeviceControl(); },
    ...(providerFix.outcome ? { outcome: providerFix.outcome } : {}),
  } : undefined;

  const stopOpening = () => {
    openingRequest.current?.abort();
    setOpening(false);
    queuedAddress.current = undefined;
    setNavigationQueued(false);
  };

  const loadPicker = useCallback((checkRun: boolean) => {
    const signal = refreshTargets();
    if (conversationId && checkRun) {
      void discoverRunBrowser(conversationId, signal).then((attachment) => {
        if (signal.aborted) return;
        setLookupError(undefined);
        setSharedConversation(attachment?.mode === "user-attached" ? conversationId : undefined);
        setRunBrowserAvailable(attachment ? true : undefined);
      }).catch(failure => {
        if (!signal.aborted) reportLookupFailure(failure);
      });
    }
  }, [conversationId, refreshTargets, reportLookupFailure]);

  useEffect(() => {
    if (startInPicker) {
      setOpening(false);
      loadPicker(true);
      return;
    }
    const controller = new AbortController();
    openingRequest.current = controller;
    setOpening(true);
    setError("");
    void (async () => {
      try {
        const { signal } = controller;
        if (conversationId) {
          const reference = preferAgentBrowser ? undefined : await getConversationTarget(conversationId, signal);
          if (signal.aborted) return;
          // A saved managed target can outlive a subsequent personal share.
          // Only prefer an owner-confirmed tab for this conversation in auto mode.
          if (reference?.provider === "browser" && localStorage.getItem(browserPreferenceKey) === "auto") {
            const live = await discoverRunBrowser(conversationId, signal).catch(() => undefined);
            if (signal.aborted) return;
            if (live?.mode === "user-attached") {
              setRunBrowser(live);
              return;
            }
          }
          if (reference) {
            try {
              const opened = await requestOpenTarget(reference, signal);
              if (!signal.aborted) select(opened);
              return;
            } catch (failure) {
              if (!(failure instanceof APIError) || ![401, 403, 404].includes(failure.status)) throw failure;
            }
          }
          if (signal.aborted) return;
          // Direct viewing only needs the agent's stream. In the general
          // picker, start inventory discovery alongside the run lookup.
          if (!preferAgentBrowser) refreshTargets();
          const attachment = await discoverRunBrowser(conversationId, signal).catch(failure => {
            if (!signal.aborted) reportLookupFailure(failure);
            return undefined;
          });
          if (!signal.aborted) {
            if (attachment) setRunBrowser(attachment);
            else {
              if (preferAgentBrowser) refreshTargets();
              setPicker(true);
            }
          }
          return;
        }
        const last = localStorage.getItem(lastTargetKey);
        if (last) {
          const reference: WorkspaceTargetRef = last.startsWith("native:")
            ? { provider: "device", id: last.slice("native:".length) }
            : { provider: "browser", id: last };
          try {
            const opened = await requestOpenTarget(reference, signal);
            if (!signal.aborted) select(opened, opened.kind === "browser");
            return;
          } catch (failure) {
            if (!(failure instanceof APIError) || failure.status !== 404) throw failure;
          }
        }
        if (signal.aborted) return;
        const response = await browserRequest("/default/open", { method: "POST", signal });
        const opened = await readTarget(response, "browser");
        if (!signal.aborted) select(opened, true);
      } catch (failure) {
        if (!controller.signal.aborted) {
          logActionFailure("workspace_target.initial_open", failure, { target_id: conversationId ?? targetId ?? "unselected" });
          if (failure instanceof TargetProviderMismatchError) {
            setError(t(strings.workspaceTargetError.targetProviderMismatch));
          } else {
            const info = toErrorInfo(failure);
            const reference = errorReference(info);
            setError([info.message || t(strings.workspaceTargetError.browserUnavailable), reference ? `(${reference})` : ""].filter(Boolean).join(" "));
          }
        }
      } finally {
        if (!controller.signal.aborted) setOpening(false);
      }
    })();
    return () => {
      controller.abort();
    };
  }, [conversationId, openAttempt, refreshTargets, select, startInPicker, loadPicker, preferAgentBrowser, reportLookupFailure]);

  useEffect(() => {
    if (deviceBlocked) setSize(undefined);
  }, [deviceBlocked]);

  useEffect(() => {
    if (!targetId || target?.availability !== "ready" || picker || !canObserve) return;
    const controller = new AbortController();
    const { signal } = controller;
    let snapshotTimer: number | undefined;
    let snapshots: AbortController | undefined;
    let frameTag: string | undefined;
    let failures = 0;
    let hasFrame = false;
    setPrivateStep(false);
    const paint = (bitmap: ImageBitmap, viewport?: SurfaceSize) => {
      const canvas = canvasRef.current;
      if (signal.aborted || !canvas || streamEpoch !== browserPaintEpoch.current) return false;
      const { width, height } = bitmap;
      const confirmed = viewport && Number.isSafeInteger(viewport.width) && viewport.width > 0 &&
        Number.isSafeInteger(viewport.height) && viewport.height > 0 &&
        Math.abs(width * viewport.height - height * viewport.width) <=
          (provider === "browser" ? viewport.height : Math.max(viewport.width, viewport.height));
      if (provider === "device" && viewport && !confirmed) throw new Error(t(strings.workspaceTargetError.invalidAndroidStreamGeometry));
      paintCanvas(canvas, bitmap);
      if (inspectionCanvas.current) paintCanvas(inspectionCanvas.current, bitmap);
      setSize((previous) => sameSize(previous, { width, height }) ? previous : { width, height });
      if (provider === "browser") setWaitingForBrowserPaint(false);
      setFrameViewport((previous) => confirmed ? (sameSize(previous, viewport) ? previous : viewport) : undefined);
      failures = 0;
      frameFailureReporter.current.reset();
      setFrameHealth("ok");
      setPrivateStep(false);
      return true;
    };
    const sample = async (sampleSignal: AbortSignal) => {
      try {
        const requestSignal = provider === "browser"
          ? AbortSignal.any([sampleSignal, AbortSignal.timeout(8_000)]) : sampleSignal;
        const response = await fetchTarget(provider, route(targetId, "frame"), { signal: requestSignal, frameTag });
        if (response.status === 423) {
          frameTag = undefined;
          failures = 0;
          if (!sampleSignal.aborted && streamEpoch === browserPaintEpoch.current) {
            setFrameHealth("ok");
            setPrivateStep(true);
            setWaitingForBrowserPaint(false);
          }
          return "unchanged" as const;
        }
        if (response.status === 304 && frameTag) {
          failures = 0;
          if (!sampleSignal.aborted && streamEpoch === browserPaintEpoch.current) {
            setFrameHealth("ok");
            setWaitingForBrowserPaint(false);
          }
          return "unchanged" as const;
        }
        const frameResponse = await requireSuccessfulResponse(response, `The ${provider} frame request failed`);
        const bitmap = await createImageBitmap(await frameResponse.blob());
        try {
          const viewport = provider === "browser" ? {
            width: Number(frameResponse.headers.get("X-Browser-Frame-Width")),
            height: Number(frameResponse.headers.get("X-Browser-Frame-Height")),
          } : undefined;
          if (sampleSignal.aborted || !paint(bitmap, viewport)) return "unchanged" as const;
          frameTag = frameResponse.headers.get("ETag") ?? undefined;
          const changed = !hasFrame || Boolean(frameTag);
          hasFrame = true;
          return changed ? "changed" as const : "unchanged" as const;
        } finally {
          bitmap.close();
        }
      } catch (error) {
        if (!sampleSignal.aborted) {
          frameFailureReporter.current.report(error, { target_id: targetId ?? "unselected" });
          failures += 1;
          // A capture gap says nothing about whether the browser is still
          // open. Require fresh pixels before re-enabling control.
          if (provider === "device" || (error instanceof APIError && [401, 403, 404].includes(error.status))) {
            frameTag = undefined;
            setFrameHealth("unavailable");
          } else if (failures >= 2 || (error instanceof DOMException && error.name === "TimeoutError")) {
            frameTag = undefined;
            setFrameHealth(previous => previous === "unavailable" ? previous : "retrying");
          }
        }
        return "failed" as const;
      }
    };
    const startSnapshots = () => {
      if (signal.aborted || snapshots) return;
      snapshots = new AbortController();
      const sampleSignal = snapshots.signal;
      // The stream may have painted a different screen since the last sample.
      frameTag = undefined;
      refreshLiveFrame.current = startWorkspaceFrameSampler(() => sample(sampleSignal), sampleSignal,
        provider === "device" ? deviceSnapshotIntervals : undefined);
    };
    // The Chrome stream and snapshot both ask the same extension to
    // capture the tab. Give the stream the first attempt on its own.
    if (provider === "browser") {
      if (browser?.provider !== "chrome") startSnapshots();
    } else snapshotTimer = window.setTimeout(startSnapshots, tvPreview ? tvSnapshotDelayMs : deviceSnapshotDelayMs);
    startWorkspaceFrameStream(provider, targetId, {
      signal,
      onFrame: paint,
      onInitialFailure: tvPreview || provider === "browser" ? startSnapshots : undefined,
      onStreamingChange: (active) => {
        if (!active) {
          startSnapshots();
          return;
        }
        window.clearTimeout(snapshotTimer);
        snapshots?.abort();
        snapshots = undefined;
        refreshLiveFrame.current = undefined;
      },
    });
    return () => {
      controller.abort();
      snapshots?.abort();
      window.clearTimeout(snapshotTimer);
      refreshLiveFrame.current = undefined;
    };
  }, [targetId, target?.availability, provider, picker, canObserve, streamEpoch, tvPreview, browser?.provider]);

  useEffect(() => {
    if (!targetId) return;
    const controller = new AbortController();
    let next: number;
    const refresh = async () => {
      const version = operationVersion.current;
      try {
        const response = await workspaceTargetRequest(provider, route(targetId, "state"), { signal: controller.signal });
        const state = await readTarget(response, provider);
        if (controller.signal.aborted || state.id !== targetId || operationPending.current || version !== operationVersion.current) return;
        setTarget(state);
        if (leaseControlID.current && (state.driver !== "human" || state.control_id !== leaseControlID.current)) {
          expiresAt.current = 0;
          leaseControlID.current = undefined;
          setLease("");
        }
      } catch {
        // Rendered frame failures report provider availability separately.
      } finally {
        if (!controller.signal.aborted) next = window.setTimeout(() => { void refresh(); }, 2_000);
      }
    };
    next = window.setTimeout(() => { void refresh(); }, 2_000);
    return () => {
      controller.abort();
      window.clearTimeout(next);
    };
  }, [targetId, provider]);

  useEffect(() => {
    if (!waitingForViewport || !browserViewport) return;
    if (sameSize(displayedViewport, browserViewport)) {
      setWaitingForViewport(false);
      setViewportDelayed(false);
      return;
    }
    const timeout = window.setTimeout(() => setViewportDelayed(true), 5_000);
    return () => window.clearTimeout(timeout);
  }, [browserViewport, displayedViewport, waitingForViewport]);

  useEffect(() => {
    if (!targetId || !lease) return;
    leaseRenewalFailureReporter.current.reset();
    const controller = new AbortController();
    let next: number;
    let failures = 0;
    // A tab resume can fire visibilitychange, focus and online together.
    // Only one request may schedule the next renewal for this lease.
    let renewing = false;
    const renew = async () => {
      if (renewing || controller.signal.aborted || document.hidden) return;
      renewing = true;
      try {
        const response = await workspaceTargetRequest(provider, route(targetId, "claim"), { method: "POST", lease, signal: controller.signal });
        const renewed = await response.json() as Claim;
        if (controller.signal.aborted) return;
        const expiration = Date.parse(renewed.lease_expires_at);
        if (renewed.lease_id !== lease || !(expiration > Date.now())) throw new Error(t(strings.workspaceTargetError.controlChanged));
        expiresAt.current = expiration;
        failures = 0;
        leaseRenewalFailureReporter.current.reset();
        next = window.setTimeout(() => { void renew(); }, 15_000);
      } catch (failure) {
        if (controller.signal.aborted) return;
        failures += 1;
        leaseRenewalFailureReporter.current.report(failure, { target_id: targetId });
        if (failures < 2 && Date.now() < expiresAt.current) {
          // Keep a held lease through a transient network or auth blip.
          next = window.setTimeout(() => { void renew(); }, 3_000);
          return;
        }
        setLease("");
        leaseControlID.current = undefined;
        setError(failure instanceof Error ? failure.message : t(strings.workspaceTargetError.controlExpired));
      } finally {
        renewing = false;
      }
    };
    const resume = () => {
      if (document.hidden) return;
      window.clearTimeout(next);
      void renew();
    };
    next = window.setTimeout(() => { void renew(); }, 15_000);
    window.addEventListener("focus", resume);
    window.addEventListener("online", resume);
    document.addEventListener("visibilitychange", resume);
    return () => {
      controller.abort();
      window.clearTimeout(next);
      window.removeEventListener("focus", resume);
      window.removeEventListener("online", resume);
      document.removeEventListener("visibilitychange", resume);
    };
  }, [targetId, lease, provider]);

  const run = async (operation: string, action: () => Promise<void>) => {
    if (busy || operationPending.current) return;
    operationPending.current = true;
    operationVersion.current++;
    setBusy(true);
    setError("");
    try {
      await action();
    } catch (failure) {
      logActionFailure(operation, failure, { target_id: target?.id ?? targetId ?? "unselected" });
      setError(failure instanceof TargetProviderMismatchError
        ? t(strings.workspaceTargetError.targetProviderMismatch)
        : failure instanceof Error ? failure.message : t(strings.workspaceTargetError.browserUnavailable));
    } finally {
      operationPending.current = false;
      setBusy(false);
    }
  };

  const clearHumanLease = () => {
    expiresAt.current = 0;
    leaseControlID.current = undefined;
    setLease("");
    setKeyboardOpen(false);
  };

  const release = async () => {
    if (!target || !lease) return;
    let released = false;
    try {
      await workspaceTargetRequest(provider, route(target.id, "release"), { method: "POST", lease });
      released = true;
    } catch (failure) {
      if (!(failure instanceof APIError) || ![403, 404, 409].includes(failure.status)) {
        clearHumanLease();
        throw failure;
      }
    }
    clearHumanLease();
    if (provider === "device") {
      setTarget({ ...target, driver: "releasing", control_id: undefined, return_to_run_id: undefined });
      try {
        const state = await readTarget(await workspaceTargetRequest("device", route(target.id, "state")), "device");
        if (state.id === target.id) setTarget(state);
      } catch {
        // State polling will recover when the provider confirms release.
      }
    } else if (released) {
      setTarget({ ...target, driver: "idle", control_id: undefined, return_to_run_id: undefined });
    }
  };

  const openTarget = async (next: WorkspaceTargetSummary) => {
    const opened = await requestOpenTarget({ provider: providerFor(next.kind), id: next.id });
    if (leaseControlID.current && (opened.driver !== "human" || opened.control_id !== leaseControlID.current)) {
      clearHumanLease();
    }
    select(opened);
  };

  const leaveRunBrowser = (next: () => void) => {
    if (!runBrowserPane.current) {
      next();
      return;
    }
    if (afterRunBrowserClose.current) return;
    afterRunBrowserClose.current = next;
    setSwitchingFromRun(true);
    runBrowserPane.current.requestClose();
  };

  const choose = (next: WorkspaceTargetSummary, requireShared = false) => {
    stopOpening();
    if (next.source === "active-run") {
      if (runBrowser) {
        setPicker(false);
        return;
      }
      void run("workspace_target.run_browser.attach", async () => {
        const attachment = await discoverRunBrowser(next.id);
        if (!attachment || (requireShared && attachment.mode !== "user-attached")) {
          setRunBrowserAvailable(false);
          throw new Error(t(strings.workspaceTargetError.runBrowserUnavailable));
        }
        await release();
        setTarget(undefined);
        setRunBrowser(attachment);
        setPicker(false);
      });
      return;
    }
    leaveRunBrowser(() => {
      void run("workspace_target.select", async () => {
        if (next.id !== targetId || next.kind !== target?.kind) {
          await release();
          await openTarget(next);
        }
        setPicker(false);
      });
    });
  };

  const close = (destination?: BrowserWorkspaceDestination, afterRelease = () => onClose(destination)) => {
    if (busy || switchingFromRun) return;
    stopOpening();
    if (runBrowser) {
      leaveRunBrowser(afterRelease);
      return;
    }
    if (!lease) afterRelease();
    else void run("workspace_target.close", async () => { await release(); afterRelease(); });
  };

  useImperativeHandle(exitRef, () => (afterRelease?: () => void) => close(undefined, afterRelease));

  const openPicker = (showEmulators = false) => {
    stopOpening();
    setError("");
    setConnectChrome(false);
    setEmulatorProfiles(showEmulators ? [] : undefined);
    setShowPhysical(false);
    setShowMachines(false);
    setChromeMachine(undefined);
    setShowBrowserProfiles(false);
    setPicker(true);
    loadPicker(!runBrowser && !showEmulators);
    if (showEmulators) browseEmulators();
  };

  const leaveBrowserProfiles = () => {
    browserProfileCatalog.current?.abort();
    setShowBrowserProfiles(false);
    setError("");
  };

  const browseBrowserProfiles = () => {
    setError("");
    setShowBrowserProfiles(true);
    setBrowserProfiles(undefined);
    setBrowserProfilesLoading(true);
    browserProfileCatalog.current?.abort();
    const controller = new AbortController();
    browserProfileCatalog.current = controller;
    void listBrowserSessionProfiles(controller.signal).then((profiles) => {
      if (!controller.signal.aborted) setBrowserProfiles(profiles);
    }).catch((cause: unknown) => {
      if (!controller.signal.aborted) {
        logActionFailure("workspace_target.browser_profiles.list", cause, { target_id: targetId ?? "unselected" });
        setError(t(strings.workspaceTargetError.browserProfilesUnavailable));
      }
    }).finally(() => {
      if (!controller.signal.aborted) setBrowserProfilesLoading(false);
    });
  };

  const createBrowser = (profile?: BrowserSessionProfile, source?: string, startUrl?: string) => {
    const open = async () => {
      await release();
      if (!pendingCreation.current || pendingCreation.current.profileId !== profile?.id) {
        pendingCreation.current = { key: newRequestId(), profileId: profile?.id };
      }
      const response = await browserRequest("", {
        method: "POST",
        data: profile ? { session_profile_id: profile.id } : { name: "Browser" },
        idempotencyKey: pendingCreation.current.key,
      });
      select(await readTarget(response, "browser"));
      if (startUrl) {
        queuedAddress.current = startUrl;
        setNavigationQueued(true);
      }
      if (profile) rememberBrowser("profile:" + profile.id);
      else if (source) rememberBrowser(source);
      pendingCreation.current = undefined;
      leaveBrowserProfiles();
      setPicker(false);
    };
    leaveRunBrowser(() => { void run("workspace_target.browser.create", open); });
  };

  const rememberBrowser = (source: string) => {
    setBrowserPreference(source);
    localStorage.setItem(browserPreferenceKey, source);
  };
  const configureBrowser = () => {
    openPicker();
    browseBrowserProfiles();
  };
  const openPreferredBrowser = (source = browserPreference) => {
    if (source === "auto" && sharedTab && runTarget) {
      rememberBrowser(source);
      leaveBrowserProfiles();
      choose(runTarget, true);
    } else if (source.startsWith("profile:")) {
      createBrowser({ id: source.slice("profile:".length), name: "" });
    } else createBrowser(undefined, source);
  };
  const backFromPicker = () => {
    if (busy || switchingFromRun) return;
    stopOpening();
    leaveEmulatorSetup();
    leavePhysicalSetup();
    leaveMachineSetup();
    leaveBrowserProfiles();
    if (displayedTarget) setPicker(false);
    else if (onBackToPaneOptions) onBackToPaneOptions();
    else close();
  };

  const browseMachines = () => {
    setError("");
    setShowMachines(true);
  };

  const browseChromeDesktop = onOpenMachineDesktop && ((label?: string) => {
    openPicker();
    browseMachines();
    setChromeMachine(label ?? "");
  });

  const leaveMachineSetup = () => {
    setError("");
    setShowMachines(false);
    setChromeMachine(undefined);
  };

  const openMachineDesktop = (machineId: string) => {
    leaveRunBrowser(() => { void run("workspace_target.desktop.open", async () => {
      await release();
      setPicker(false);
      onOpenMachineDesktop?.(machineId, viewer.current);
    }); });
  };

  const browsePhysical = () => {
    setShowPhysical(true);
    void run("workspace_target.device.discover", async () => {
      try {
        const response = await workspaceTargetRequest("device", "/physical");
        const discovery = await response.json() as PhysicalDeviceDiscovery;
        if (!Array.isArray(discovery.targets) || typeof discovery.discovery_available !== "boolean") {
          throw new Error(t(strings.workspaceTargetError.invalidAndroidDiscoveryResponse));
        }
        setPhysicalDiscovery(discovery);
        setTargets((current) => [
          ...current.filter((entry) => entry.kind !== "device"),
          ...discovery.targets,
        ]);
      } catch {
        setPhysicalDiscovery(undefined);
        throw new Error(t(strings.workspaceTargetError.physicalDiscoveryFailed));
      }
    });
  };

  const leavePhysicalSetup = () => {
    setError("");
    setShowPhysical(false);
    setPhysicalDiscovery(undefined);
  };

  const recoverPhysical = async (device: DeviceTarget) => {
    const needsReconnect = device.availability !== "ready";
    let current: DeviceTarget;
    try {
      const response = await workspaceTargetRequest("device", route(device.id, needsReconnect ? "reconnect" : "state"),
        needsReconnect ? { method: "POST" } : undefined);
      current = await response.json() as DeviceTarget;
    } catch (failure) {
      if (failure instanceof APIError && failure.status === 404) {
        throw new Error(t(strings.workspaceTargetError.androidDeviceUnavailable));
      }
      if (failure instanceof APIError && failure.status === 403) throw failure;
      throw new Error(t(strings.workspaceTargetError.androidReconnectFailed));
    }
    if (current.id !== device.id || current.kind !== "device") throw new Error(t(strings.workspaceTargetError.androidDifferentDevice));
    return current;
  };

  const connectPhysical = (device: DeviceTarget) => run("workspace_target.device.connect", async () => {
    setConnectingDevice(device);
    try {
      const current = await recoverPhysical(device);
      setPhysicalDiscovery((previous) => previous && {
        ...previous, targets: previous.targets.map((entry) => entry.id === current.id ? current : entry),
      });
      setTargets((previous) => previous.map((entry) => entry.kind === "device" && entry.id === current.id ? current : entry));
      if (current.availability !== "ready") {
        throw new Error(current.connection_issue === "authorization_required"
          ? t(strings.workspaceTargetError.androidApprovalRequired)
          : t(strings.workspaceTargetError.deviceStillOffline));
      }
      if (current.id !== targetId || target?.kind !== current.kind) await release();
      select(current);
      leavePhysicalSetup();
      setPicker(false);
    } finally {
      setConnectingDevice(undefined);
    }
  });

  const browseEmulators = (platform = "android") => {
    setEmulatorPlatform(platform);
    emulatorCatalog.current?.abort();
    const controller = new AbortController();
    emulatorCatalog.current = controller;
    const { signal } = controller;
    setError("");
    setEmulatorProfiles((current) => current ?? []);
    setEmulatorProfilesLoading(true);
    void (async () => {
      try {
        const response = await workspaceTargetRequest("device", "/emulators", { signal });
        const catalog = await response.json() as { emulators: EmulatorProfile[] };
        if (signal.aborted) return;
        const profiles = (catalog.emulators ?? []).filter(profile => (profile.platform?.trim().toLowerCase() || "android") === platform);
        setEmulatorProfiles(profiles);
        const pending = profiles.find((profile) => profile.id === sessionStorage.getItem(emulatorBootKey));
        if (pending) void followEmulatorBoot(pending, false);
      } catch (cause) {
        if (!signal.aborted) {
          logActionFailure("workspace_target.emulator_profiles.list", cause);
          setError(t(strings.workspaceTargetError.emulatorProfilesUnavailable));
        }
      } finally {
        if (!signal.aborted) setEmulatorProfilesLoading(false);
      }
    })();
  };

  const leaveEmulatorSetup = () => {
    emulatorCatalog.current?.abort();
    emulatorStartup.current?.abort();
    emulatorStartup.current = undefined;
    setEmulatorProfilesLoading(false);
    setStartingEmulator(undefined);
    setError("");
    setEmulatorProfiles(undefined);
  };

  const followEmulatorBoot = async (profile: EmulatorProfile, start: boolean) => {
    if (operationPending.current || emulatorStartup.current) return;
    const controller = new AbortController();
    const { signal } = controller;
    emulatorStartup.current = controller;
    const endpoint = `/emulators/${encodeURIComponent(profile.id)}/boot`;
    const deadline = Date.now() + emulatorBootWait;
    if (start) sessionStorage.setItem(emulatorBootKey, profile.id);
    setStartingEmulator(profile);
    setError("");
    try {
      const request = (method?: "POST") => workspaceTargetRequest("device", endpoint, { signal, method })
        .then((response) => response.json() as Promise<EmulatorBootReceipt>);
      let receipt = await request(start ? "POST" : undefined);
      while (receipt.state === "starting" && Date.now() < deadline && !signal.aborted) {
        await new Promise<void>((resolve) => window.setTimeout(resolve, 900));
        if (signal.aborted) return;
        try {
          receipt = await request();
        } catch (failure) {
          if (failure instanceof APIError && failure.status < 500) throw failure;
        }
      }
      if (signal.aborted) return;
      if (receipt.state === "starting") {
        throw new Error(t(strings.workspaceTargetError.emulatorStarting));
      }
      if (sessionStorage.getItem(emulatorBootKey) === profile.id) sessionStorage.removeItem(emulatorBootKey);
      if (receipt.state === "failed") {
        throw new Error(receipt.code === "unknown_emulator" ? t(strings.workspaceTargetError.emulatorProfileUnavailable) :
          receipt.code === "emulator_busy" ? t(strings.workspaceTargetError.emulatorBusy) :
          t(strings.workspaceTargetError.emulatorNotReady));
      }
      const started = receipt.state === "ready" ? receipt.target : undefined;
      if (started?.kind !== "emulator" || started.availability !== "ready" || !started.id) {
        throw new Error(t(strings.workspaceTargetError.androidEmulatorNotReady));
      }
      await run("workspace_target.emulator.select", async () => {
        await release();
        select(started);
        setPicker(false);
        setEmulatorProfiles(undefined);
      });
    } catch (failure) {
      if (signal.aborted) return;
      const status = failure instanceof APIError ? failure.status : 0;
      if (status === 404 && sessionStorage.getItem(emulatorBootKey) === profile.id) {
        sessionStorage.removeItem(emulatorBootKey);
        if (!start) return;
      }
      logActionFailure(`workspace_target.emulator.${start ? "start" : "status"}`, failure, { target_id: profile.id });
      setError(status === 409 ? t(strings.workspaceTargetError.emulatorBusy) :
        status === 404 ? t(strings.workspaceTargetError.emulatorProfileUnavailable) :
        status >= 500 ? t(strings.workspaceTargetError.emulatorNotReady) :
        failure instanceof Error ? failure.message : t(strings.workspaceTargetError.emulatorNotReady));
    } finally {
      if (emulatorStartup.current === controller) {
        emulatorStartup.current = undefined;
        setStartingEmulator(undefined);
      }
    }
  };

  const acceptControl = (next: ManagedTarget, claimed: Claim) => {
    const expiration = Date.parse(claimed.lease_expires_at);
    if (claimed.id !== next.id || claimed.kind !== next.kind || claimed.driver !== "human" || !claimed.lease_id || !(expiration > Date.now())) {
      throw new Error(t(strings.workspaceTargetError.controlNotConfirmed));
    }
    leaseControlID.current = claimed.control_id;
    expiresAt.current = expiration;
    setLease(claimed.lease_id);
    setTarget(claimed);
    return claimed;
  };

  const acquireControl = async (next: ManagedTarget, takeFromAgent: boolean) => {
    const nextProvider = providerFor(next.kind);
    const response = await workspaceTargetRequest(nextProvider, route(next.id, takeFromAgent ? "take-control" : "claim"), {
      method: "POST", data: takeFromAgent ? { control_id: next.control_id } : undefined,
    });
    return acceptControl(next, await readTarget(response, nextProvider) as Claim);
  };

  const claim = () => run("workspace_target.control.claim", async () => {
    if (target) await acquireControl(target, target.driver === "agent" && Boolean(target.control_id));
  });

  const returnSessionId = target?.return_to_run_id ? target.return_actor_session_id ?? (browser ? conversationId : handoffConversation?.id) : undefined;
  const transfer = (action: "share" | "return") => run(`workspace_target.control.${action}`, async () => {
    const sessionId = action === "return" ? returnSessionId : browser ? conversationId : handoffConversation?.id;
    if (!target?.control_id || !sessionId || (action === "return" && (!lease || !target.return_to_run_id))) return;
    try {
      const response = await workspaceTargetRequest(provider, route(target.id, action), {
        method: "POST", lease, data: {
          control_id: target.control_id,
          web_console_session_id: sessionId,
          ...(action === "return" ? { run_id: target.return_to_run_id } : {}),
        },
      });
      const next = await readTarget(response, provider);
      if (next.id !== target.id || next.kind !== target.kind || next.driver !== "agent" || !next.agent_run_id) {
        clearHumanLease();
        throw new Error(t(strings.workspaceTargetError.agentHandoffNotConfirmed, { provider }));
      }
      clearHumanLease();
      setTarget(next);
    } catch (failure) {
      // The provider can fence input before a failed or interrupted transition.
      // Do not continue writing with the captured token until explicitly reclaimed.
      if (!(failure instanceof APIError) || ![403, 422].includes(failure.status)) clearHumanLease();
      if (provider === "browser" && failure instanceof APIError && failure.code === "browser_handoff_requires_origin") {
        throw new Error(t(strings.workspaceTargetError.browserOpenSiteBeforeSharing));
      }
      if (provider === "browser" && failure instanceof APIError && failure.code === "browser_handoff_requires_turn") {
        throw new Error(t(strings.workspaceTargetError.browserNeedsTurn));
      }
      if (provider !== "browser" && failure instanceof APIError && failure.status === 403) {
        throw new Error(t(strings.workspaceTargetError.conversationNoActiveRun, { provider }));
      }
      throw failure;
    }
  });

  const browserDisconnected = Boolean(browser && (browser.availability === "offline" || frameHealth === "unavailable"));
  const retryingFrames = !browserDisconnected && frameHealth === "retrying";
  const browserStart = Boolean(browser && (browser.url === "about:blank" || (!browser.url && !size && browser.provider !== "chrome" && !retryingFrames)));
  const startingBrowser = !displayedTarget && !conversationId && opening && !picker &&
    !localStorage.getItem(lastTargetKey)?.startsWith("native:");
  const browserProfile = browser?.session_profile_name ? `From ${browser.session_profile_name}` : browser?.is_default ? "Default profile" : undefined;
  const addressReadOnly = Boolean(waitingForViewport || (!lease && browser?.driver !== "idle" && !startingBrowser));
  const phoneViewport = () => {
    const width = Math.max(320, Math.min(480, Math.floor((viewer.current?.clientWidth || 390) - 16)));
    return { width, height: Math.round(width * 1.48) };
  };
  const expectBrowserViewport = (applied: SurfaceSize) => {
    setBrowserViewport(applied);
    setViewportDelayed(false);
    setWaitingForViewport(true);
  };
  const requestBrowserViewport = async (id: string, requested: SurfaceSize, receipt: string) => {
    const response = await browserRequest(route(id, "viewport"), { method: "POST", data: requested, lease: receipt });
    const applied = await response.json() as SurfaceSize;
    if (!sameSize(applied, requested)) throw new Error(t(strings.workspaceTargetError.browserViewNotConfirmed));
    expectBrowserViewport(applied);
    setStreamEpoch(++browserPaintEpoch.current);
  };
  const navigateBrowser = (destination: { url: string } | { operation: BrowserHistoryOperation } | { operation: "traverse"; entryId: string }) => run("workspace_target.browser.navigate", async () => {
    if (!browser || addressReadOnly || checkpoint) return;
    setNavigating(true);
    try {
      const viewport = browserStart && !returnedToBrowserStart && !narrowBrowser && "url" in destination &&
        window.matchMedia?.("(max-width: 639px) and (pointer: coarse)").matches ? phoneViewport() : undefined;
      let result: { url?: string };
      // The owner's shared Chrome tab is controlled through the plain navigate
      // route. open-address belongs to managed browsers (it mints a claim and a
      // viewport for a fresh sandbox) and the chrome target has no such route, so
      // sending it there left the address bar unable to resolve anything.
      if ("url" in destination && browser.control_id && browser.provider !== "chrome" && (!lease || viewport)) {
        const response = await browserRequest(route(browser.id, "open-address"), {
          method: "POST", lease, data: { url: destination.url, control_id: browser.control_id, viewport },
        });
        const opened = { ...await response.json(), kind: "browser" } as Claim & BrowserTarget & { viewport?: SurfaceSize };
        acceptControl(browser, opened);
        if (viewport && sameSize(opened.viewport, viewport)) expectBrowserViewport(viewport);
        result = opened;
      } else {
        const receipt = lease || (await acquireControl(browser, false)).lease_id;
        if (viewport) await requestBrowserViewport(browser.id, viewport, receipt).catch((cause: unknown) => {
          logActionFailure("browser.viewport.set", cause, { target_id: browser.id });
          setViewportDelayed(true);
        });
        const response = await browserRequest(route(browser.id, "navigate"), { method: "POST", data: destination, lease: receipt });
        result = await response.json() as { url?: string };
      }
      const url = result.url ?? ("url" in destination ? destination.url : browser.url);
      setStreamEpoch(++browserPaintEpoch.current);
      setWaitingForBrowserPaint(true);
      setReturnedToBrowserStart(url === "about:blank" && "operation" in destination && destination.operation !== "reload");
      setTarget((current) => current?.kind === "browser" && current.id === browser.id ? { ...current, url } : current);
      setNavigation(undefined);
    } catch (cause) {
      if (cause instanceof APIError && cause.code === "history_extension_outdated") {
        setError(t(strings.workspaceBrowserNavigation.historyExtensionOutdated));
        return;
      }
      if (!(cause instanceof APIError) || cause.code !== "navigation_unavailable" || !("operation" in destination)) throw cause;
      const label = strings.workspaceBrowserNavigation;
      setError(t(destination.operation === "go-back" ? label.noEarlier :
        destination.operation === "go-forward" ? label.noLater : label.entryChanged));
    } finally {
      setNavigating(false);
    }
  });
  useEffect(() => {
    const address = queuedAddress.current;
    if (!address || !browser || busy || picker) return;
    queuedAddress.current = undefined;
    setNavigationQueued(false);
    if (addressReadOnly || browserDisconnected) {
      setNavigation(undefined);
      setError(t(strings.workspaceTargetError.browserCouldNotOpenAddress));
      return;
    }
    void navigateBrowser({ url: address });
  }, [navigationQueued, browser, busy, picker, addressReadOnly, browserDisconnected, navigateBrowser]);
  const deviceUnavailable = Boolean(target && target.kind !== "browser" && frameError);
  const canChangeViewport = Boolean(browser && lease && target?.driver === "human" && !browserDisconnected && !checkpoint && size);
  const resizeBrowser = () => run("workspace_target.browser.viewport.set", async () => {
    if (!browser || !canChangeViewport || expiresAt.current <= Date.now() || reviewing.current) return;
    const requested = waitingForViewport && browserViewport
      ? browserViewport
      : narrowBrowser ? desktopViewport : phoneViewport();
    await requestBrowserViewport(browser.id, requested, lease);
  });
  const canNavigateHistory = Boolean(browser && !browserStart && !browserDisconnected && !checkpoint && !addressReadOnly);
  const historyLease = useRef<string>();
  const navigationHistory = browser && !addressReadOnly && !checkpoint && !picker && !privateStep ? {
    targetId: browser.id,
    load: async () => {
      // Reading history requires the same control grant as following an entry.
      let receipt = lease;
      if (!receipt) await run("workspace_target.history.claim", async () => {
        receipt = (await acquireControl(browser, false)).lease_id;
      });
      if (!receipt) throw new Error(t(strings.workspaceTargetError.controlNotConfirmed));
      historyLease.current = receipt;
      const response = await browserRequest(route(browser.id, "navigation-history"), { lease: receipt });
      return response.json();
    },
    select: (entryId: string) => {
      if (!lease || lease !== historyLease.current || Date.now() >= expiresAt.current) {
        setError(t(strings.workspaceTargetError.browserControlExpired));
        return;
      }
      void navigateBrowser({ operation: "traverse", entryId });
    },
  } : undefined;
  const navigateHistory = (operation: BrowserHistoryOperation) => { void navigateBrowser({ operation }); };
  const runStatus = runBrowser?.mode !== "user-attached" && runBrowser && runDriver !== "idle" ? {
    label: t(runDriver === "human" ? strings.workspaceTargetPicker.status.youHaveControl : strings.workspaceTargetPicker.status.agentHasControl),
    compact: t(runDriver === "human" ? strings.messagesPane.speaker.you : strings.messagesPane.speaker.agent),
  } : undefined;
  const controlLabel = browserDisconnected ? t(strings.workspaceTargetPicker.status.browserUnavailable) : deviceUnavailable ? t(strings.workspaceTargetPicker.status.deviceUnavailable) :
    target?.availability !== "ready" ? undefined : lease ? t(strings.workspaceTargetPicker.status.youHaveControl) :
    target.driver === "agent" ? target.actor_label ? t(strings.workspaceTargetPicker.status.agentDrivingNamed, { name: target.actor_label }) : t(strings.workspaceTargetPicker.status.agentDriving) :
    target.driver === "human" ? t(strings.workspaceTargetPicker.status.anotherViewer) :
    target.driver === "releasing" ? t(strings.workspaceTargetPicker.status.releasing) : target.kind !== "browser" && target.screen_state === "off" ?
    target.device_class === "tv" ? t(strings.workspaceTargetPicker.status.standby) : t(strings.workspaceTargetPicker.status.screenOff) :
    target.kind !== "browser" && target.lock_state === "locked" ? t(strings.workspaceTargetPicker.status.locked) : t(strings.workspaceTargetPicker.status.ready);
  const agentView: AgentView | undefined = target?.driver === "agent" && target.availability === "ready" &&
    !runBrowser && !lease && !picker && !checkpoint && !busy && !frameError && !waitingForViewport && !waitingForBrowserPaint
    ? { target: { provider: target.kind === "browser" ? "browser" : "device", id: target.id },
      turn: target.control_id ?? target.agent_run_id ?? target.id }
    : undefined;
  const session: BrowserPaneSession | undefined = browser && {
    sessionId: browser.id,
    // The owner's own shared Chrome tab is a personal, attached tab, not a
    // managed sandbox. Classifying it as such sends atomic clicks (never a
    // held button) and batches typing, matching the extension's shared-tab
    // contract. Every other browser target stays managed.
    mode: browser.provider === "chrome" ? "user-attached" : "managed",
    state: browserDisconnected ? "disconnected" : retryingFrames ? "connecting" : lease ? "controller" : size ? "viewer" : "connecting",
    controller: Boolean(lease) && !checkpoint && !waitingForViewport && !waitingForBrowserPaint && !navigating,
    controlReceipt: lease || undefined,
    sessionEpoch: lease ? 1n : undefined,
    association: { source: "workspace-target", verified: true },
    capabilities: { observe: true, control: true, frames: true },
    frameSize: size,
    viewport: displayedViewport,
  };
  const inspectionFrame = target?.availability === "ready" && canObserve && !frameError ? size : undefined;
  const inputReady = Boolean(inspectionFrame && !checkpoint && !waitingForViewport && !waitingForBrowserPaint &&
    !browserDisconnected && !deviceUnavailable && target &&
    (target.kind === "browser" ? !browserStart && displayedViewport : !deviceBlocked && target.can_control !== false));
  const canTakeFromAgent = Boolean(inputReady && target?.driver === "agent" && target.control_id && target.agent_run_id);
  const canActivate = Boolean(inputReady && (target?.driver === "idle" || (browser && canTakeFromAgent)) && !lease && !busy && !picker);
  const liveInputContext = useRef<{ targetId?: string; size?: SurfaceSize; viewport?: SurfaceSize; inputReady: boolean }>({ inputReady: false });
  liveInputContext.current = { targetId, size, viewport: displayedViewport, inputReady };

  const sendBrowserInput = async (id: string, input: BrowserSurfaceInput, receipt: string, viewport?: SurfaceSize) => {
    const event = toBrowserHubRecordingInput(id, input);
    if (!event) return;
    if (viewport && (event.input.type === "pointer" || event.input.type === "wheel")) {
      event.input.expected_viewport_width = viewport.width;
      event.input.expected_viewport_height = viewport.height;
    }
    await browserRequest(route(id, "input"), { method: "POST", data: event.input, lease: receipt });
    refreshLiveFrame.current?.();
  };

  const activateSurface = async (point?: { x: number; y: number }, inputFrame?: BrowserInputFrame, deviceInput?: DeviceInput, deviceFrame?: SurfaceSize) => {
    if (!target || !canActivate) return;
    const viewedSize = size;
    const viewedViewport = inputFrame?.viewport ?? deviceFrame;
    const viewedEpoch = browserPaintEpoch.current;
    let clickedLease: string | undefined;
    await run("workspace_target.control.activate_surface", async () => {
      const granted = await acquireControl(target, canTakeFromAgent);
      const live = liveInputContext.current;
      if (!viewedSize || !viewedViewport || !live.inputReady || live.targetId !== target.id ||
          !sameSize(live.viewport, viewedViewport) || browserPaintEpoch.current !== viewedEpoch ||
          Date.now() >= expiresAt.current) return;
      if (target.kind === "browser" && point && sameSize(live.size, viewedSize) && sameSize(canvasRef.current ?? undefined, viewedSize)) {
        await sendBrowserInput(target.id, { type: "pointer", phase: "click", button: "left", ...point }, granted.lease_id, viewedViewport);
        if (browserPaintEpoch.current === viewedEpoch) clickedLease = granted.lease_id;
      } else if (target.kind !== "browser" && deviceInput) {
        await workspaceTargetRequest("device", route(target.id, "input"), { method: "POST", data: deviceInput, lease: granted.lease_id });
        refreshLiveFrame.current?.();
      }
    });
    return clickedLease;
  };
  const activateTVKey = (input: DeviceKeyInput) => {
    if (!target || target.kind !== "device" || target.device_class !== "tv" || target.availability !== "ready" ||
        target.can_control !== true || target.driver !== "idle" || deviceBlocked || picker || checkpoint) return;
    void run("workspace_target.device.send_key", async () => {
      const granted = await acquireControl(target, false);
      await workspaceTargetRequest("device", route(target.id, "input"), { method: "POST", data: input, lease: granted.lease_id });
      refreshLiveFrame.current?.();
    });
  };
  const restartDevicePreview = () => {
    setSize(undefined);
    setFrameViewport(undefined);
    setFrameHealth("ok");
    setStreamEpoch(++browserPaintEpoch.current);
  };

  const canShare = target?.kind === "browser" ? !browserDisconnected && !browserStart : !deviceUnavailable && !deviceBlocked && target?.can_control !== false;
  const handoffLabel = target?.return_to_run_id
    ? returnSessionId && (target.return_actor_label
      ? t(strings.workspaceTargetCommand.returnToName, { name: target.return_actor_label })
      : t(strings.workspaceTargetCommand.returnToAgent))
    : browser ? t(strings.workspaceTargetCommand.shareBrowser)
    : handoffConversation && t(strings.workspaceTargetCommand.shareWithName, { name: handoffConversation.name });
  const canHandoff = Boolean(handoffLabel && target?.control_id && target.availability === "ready" &&
    canShare && !checkpoint && (lease || target.driver === "idle"));
  const handoff = () => {
    if (browser?.provider === "chrome" && !browser.return_to_run_id) {
      void run("workspace_target.control.share", async () => {
        if (lease) await release();
        const result = await offerSharedTab(browser.id);
        if (!result.ok) throw new Error(t(strings.workspaceTargetCommand.shareChromeUnavailable));
        setShareTarget(browser.id);
      });
    } else if (browser && !browser.return_to_run_id) setShareTarget(browser.id);
    else void transfer(target?.return_to_run_id ? "return" : "share");
  };
  const handoffAction = canHandoff ? (
    <IconButton type="button" size="sm" surface="ghost" aria-label={handoffLabel!} title={handoffLabel} disabled={busy}
      onClick={handoff}>
      {target?.return_to_run_id ? <Undo2 aria-hidden="true" /> : <Share2 aria-hidden="true" />}
      </IconButton>
    ) : undefined;

  const canUseKeyboard = Boolean(inputReady && lease && (browser || (target && target.kind !== "browser")));
  const keyboardLabel = browser
    ? t(keyboardOpen ? strings.workspaceTargetCommand.hideBrowserKeyboard : strings.workspaceTargetCommand.browserKeyboard)
    : t(keyboardOpen ? strings.nativeDeviceWorkspace.hideKeyboard : strings.nativeDeviceWorkspace.keyboard);
  const toggleKeyboard = () => flushSync(() => setKeyboardOpen(!keyboardOpen));
  const openActivity = (trigger: HTMLElement | null) => {
    activityReturnFocus.current = trigger;
    setActivityOpen(true);
  };
  const takeLabel = t(strings.workspaceTargetCommand.takeControl);
  const shortcuts = <>
    {canTakeFromAgent && (browser ?
      <Button type="button" size="sm" variant="secondary" className="wc-browser-takeover" aria-label={takeLabel} title={takeLabel}
        disabled={busy} onClick={() => { void claim(); }}>
        <Hand aria-hidden="true" className="size-4" /><span className="wc-browser-take-label">{takeLabel}</span>
      </Button> :
      <IconButton type="button" size="sm" surface="ghost" aria-label={takeLabel} title={takeLabel}
        disabled={busy} onClick={() => { void claim(); }}><Hand aria-hidden="true" /></IconButton>)}
    {handoffAction}
  </>;

  const showBrowserNavigation = Boolean(browser && !browserDisconnected && !browserStart && !startingBrowser);
  const commands: WorkspaceTargetCommand[] = [];
  if (canNavigateHistory) commands.push({ label: t(strings.workspaceTargetCommand.pageBack), invoke: () => navigateHistory("go-back"), disabled: busy });
  if (canNavigateHistory && lease) commands.push({ label: t(strings.workspaceTargetCommand.forward), invoke: () => navigateHistory("go-forward"), disabled: busy });
  if (canNavigateHistory) commands.push({ label: t(strings.workspaceTargetCommand.reloadPage), invoke: () => navigateHistory("reload"), disabled: busy });
  if (showBrowserNavigation) {
    if (canTakeFromAgent) commands.push({ label: t(strings.workspaceTargetCommand.takeControl), invoke: () => { void claim(); }, disabled: busy });
    if (canUseKeyboard || canTakeFromAgent) commands.push({ label: t(strings.workspaceTargetCommand.agentActivity), invoke: () => { openActivity(inspectTrigger.current); } });
    if (canHandoff && handoffLabel) commands.push({ label: handoffLabel, invoke: handoff, disabled: busy });
  }
  if (canChangeViewport && !browserStart) commands.push({
    label: t(viewportDelayed ? strings.workspaceTargetCommand.retryBrowserView : narrowBrowser ? strings.workspaceTargetCommand.desktopView : strings.workspaceTargetCommand.fitToPhone),
    invoke: () => { void resizeBrowser(); }, disabled: busy || (waitingForViewport && !viewportDelayed),
  });
  if (studio && !picker) commands.push({ label: t(strings.workspaceTargetHeader.openStudio), invoke: studio.open, disabled: busy || studio.pending });
  if (inspectionFrame && !checkpoint && !browserStart) commands.push({ label: t(strings.workspaceTargetCommand.inspectLive), invoke: () => setInspectionOpen(true), disabled: busy });
  if (lease) commands.push({ label: t(strings.workspaceTargetCommand.releaseControl), invoke: () => { void run("workspace_target.control.release", release); }, disabled: busy });
  if (conversationViews?.messages) commands.push({ label: t(strings.workspaceTargetCommand.messages), invoke: () => close({ mode: "messages" }), disabled: busy || switchingFromRun });
  if (conversationViews?.terminal) commands.push({ label: t(strings.workspaceTargetCommand.terminal), invoke: () => close({ mode: "terminal" }), disabled: busy || switchingFromRun });
  for (const { id, label } of displayedTarget?.attached_conversations ?? []) {
    const accessible = canOpenSourceConversation?.(id);
    commands.push({ label: t(runBrowser ? strings.workspaceTargetCommand.attachedTo : strings.workspaceTargetCommand.sharedWith, { name: label }), invoke: () => close({ sessionId: id, mode: "messages" }), disabled: busy || !accessible });
  }
  if (target && navigator.clipboard) commands.push({
    label: t(copiedTargetID === target.id ? strings.workspaceTargetCommand.copiedTargetID : strings.workspaceTargetCommand.copyTargetID),
    invoke: () => { void navigator.clipboard.writeText(target.id).then(() => setCopiedTargetID(target.id))
      .catch(() => setError(t(strings.workspaceTargetError.copyTargetFailed))); },
  });

  const browserNavigation = (startingBrowser || (browser && !browserDisconnected)) ? <ManagedBrowserNavigation
          extensionContext={browser && { targetId: browser.id, provider: browser.provider ?? "managed", managed_extensions: browser.managed_extensions,
            openPopup: navigationHistory && !busy && !browserDisconnected && browser.provider !== "chrome" ? async id => {
              const receipt = lease || (await acquireControl(browser, false)).lease_id;
              return openSession(async command => {
                const response = await browserRequest(route(browser.id, "extension-action"), {
                  method: "POST", lease: receipt, data: { extension_id: id, ...command },
                });
                return (await response.json()).result;
              });
            } : undefined,
          }}
          onBrowseDesktops={browseChromeDesktop}
          start={startingBrowser || browserStart}
          starting={startingBrowser}
          profileName={browserProfile}
          value={navigation ?? (browserStart ? "" : browser?.url ?? "")}
          busy={busy || navigationQueued}
          opening={navigating || navigationQueued}
          readOnly={addressReadOnly || Boolean(checkpoint)}
          error={browserStart && !picker ? error : undefined}
          onChange={(value) => { queuedAddress.current = undefined; setNavigationQueued(false); setNavigation(value); }}
          onNavigate={(url) => {
            if (startingBrowser) {
              queuedAddress.current = url;
              setNavigationQueued(true);
              return;
            }
            void navigateBrowser({ url });
          }}
          onReset={() => setNavigation(undefined)}
          edited={navigation !== undefined}
          history={canNavigateHistory ? navigateHistory : undefined}
          navigationHistory={navigationHistory}
          startActions={<>
            <Button type="button" variant="ghost" size="sm" disabled={busy} onClick={() => {
              openPicker();
              browseBrowserProfiles();
            }}>{t(strings.workspaceBrowserNavigation.savedProfiles)}</Button>
            <Button type="button" variant="ghost" size="sm" disabled={busy} onClick={() => openPicker()}>{t(strings.workspaceBrowserNavigation.browseTargets)}</Button>
          </>}
          onForward={lease && !waitingForViewport ? () => { void navigateBrowser({ operation: "go-forward" }); } : undefined}
          canGoForwardFromStart={returnedToBrowserStart}
        /> : undefined;

  return (
    <>
      <section ref={viewer} tabIndex={-1} aria-label="Browser & devices" data-testid="managed-browser-workspace"
        className="flex h-full min-h-0 w-full flex-col overflow-hidden bg-wc-surface-base outline-none"
        onKeyDown={(event) => {
          if (event.key !== "Escape" || activityOpen || event.defaultPrevented) return;
          event.preventDefault();
          close();
        }}>
        {picker ? <WorkspaceTargetHeader sidebarToggle={sidebarToggle} paneActions={paneActions} busy={busy || switchingFromRun} onClose={() => close()} onSwitch={backFromPicker} driving="idle" shortcuts={null} commands={[]} menuTrigger={inspectTrigger} isDevice={false} picking /> :
        <WorkspaceTargetHeader sidebarToggle={sidebarToggle} paneActions={paneActions} name={displayedTarget?.name} isDevice={Boolean(target && target.kind !== "browser")} isTV={displayedTarget?.device_class === "tv"}
          status={runBrowser ? runStatus?.label : retryingFrames || (browser && lease && !browserDisconnected) ? undefined :
            canActivate && !canTakeFromAgent ? undefined : controlLabel}
          compactStatus={runStatus?.compact}
          driving={runBrowser ? runDriver : lease ? "human" : displayedTarget?.driver === "agent" ? "agent" : "idle"}
          busy={busy || switchingFromRun} onClose={() => close()} onSwitch={() => openPicker()}
          onSessionsOpen={() => loadPicker(!runBrowser)}
          sessions={browserSessions?.map(item => ({
            label: item.name, current: isSelected(item),
            icon: item.source === "active-run" && sharedTab ? "chrome" : undefined,
            invoke: () => { if (!isSelected(item)) choose(item, item.source === "active-run" && sharedTab); },
          }))}
          sessionActions={[
            ...(conversationId && !sharedTab ? [{ label: t(strings.chromeConnection.connect), icon: "chrome" as const,
              invoke: () => { openPicker(); setConnectChrome(true); } }] : []),
            { label: t(strings.workspaceTargetPicker.add.newBrowser), icon: "add", invoke: () => createBrowser() },
            { label: t(strings.workspaceTargetHeader.browserSettings), icon: "settings", invoke: configureBrowser },
          ]}
          navigation={runBrowser
            ? <div ref={setAddressSlot} className="flex min-w-0 flex-1" />
            : showBrowserNavigation ? browserNavigation : undefined}
          keyboard={canUseKeyboard && <IconButton type="button" size="sm" surface="ghost" aria-label={keyboardLabel}
            title={keyboardLabel} aria-expanded={keyboardOpen} disabled={busy}
            onClick={toggleKeyboard}><Keyboard aria-hidden="true" /></IconButton>}
          activity={browser && <IconButton type="button" size="sm" surface="ghost"
            className={showBrowserNavigation && (canUseKeyboard || canTakeFromAgent) ? "wc-browser-toolbar-activity-in-menu" : undefined}
            aria-label={t(strings.workspaceTargetCommand.agentActivity)} title={t(strings.workspaceTargetCommand.agentActivity)} aria-haspopup="dialog" aria-expanded={activityOpen}
            onClick={(event) => openActivity(event.currentTarget)}><History aria-hidden="true" /></IconButton>}
          shortcuts={shortcuts} commands={commands} menuTrigger={inspectTrigger}
          detail={target ? { id: target.id, label: browser ? `Device Control${browserProfile ? ` · ${browserProfile}` : ""}` : "Device Control" } : undefined} />}
        <div className={`${picker ? "hidden" : "flex"} min-h-0 flex-1 flex-col ${showBrowserNavigation || runBrowser ? "" : "px-2 pb-1 pt-2 sm:px-3"}`}>
        {runBrowser && conversationId && <div className="min-h-0 flex-1 overflow-auto">
          <BrowseChromeDesktop.Provider value={browseChromeDesktop}>
          <BrowserNavigationSlot.Provider value={addressSlot}>
          <RunBrowserTarget ref={runBrowserPane} conversationId={conversationId} initialSession={runBrowser} onSessionChange={setRunBrowser} onDriverChange={setRunDriver}
            onUnavailable={runBrowserUnavailable} onClose={() => {
              const next = afterRunBrowserClose.current;
              afterRunBrowserClose.current = undefined;
              setSwitchingFromRun(false);
              setRunBrowser(undefined);
              next?.();
            }} onCloseFailed={() => {
              afterRunBrowserClose.current = undefined;
              setSwitchingFromRun(false);
              setError(t(strings.workspaceTargetError.browserControlNotReturned));
            }} />
          </BrowserNavigationSlot.Provider>
          </BrowseChromeDesktop.Provider>
        </div>}
        {browserNavigation && !showBrowserNavigation && browserNavigation}
        {canChangeViewport && waitingForViewport && <p role="status" className="mb-2 text-xs text-wc-text-secondary">
          {viewportDelayed ? "The new view is taking longer to load. Retry the view or reconnect." : "Resizing browser…"}
        </p>}
        {session && browser && <>
        <div hidden={Boolean(checkpoint)} className={browserStart && !browserDisconnected ? "shrink-0" : "min-h-0 flex-1"}><BrowserPane
          key={browser.id}
          session={session}
          surfaceHidden={browserStart && !browserDisconnected}
          fillWorkspace
          keyboardOpen={keyboardOpen}
          onKeyboardOpenChange={setKeyboardOpen}
          onHandBack={lease ? () => { if (!busy) void run("workspace_target.control.release", release); } : undefined}
          onActivateSurface={canActivate ? (point, frame) => activateSurface(point, frame) : undefined}
          agentView={browserDisconnected || browserStart ? undefined : agentView}
          framePending={!browserDisconnected && (!size || waitingForBrowserPaint || retryingFrames)}
          onRetryFrames={retryingFrames ? () => setStreamEpoch(++browserPaintEpoch.current) : undefined}
          privateStep={privateStep}
          frame={<canvas ref={canvasRef} aria-label="Live browser frame" style={browserDisconnected || retryingFrames || !size || waitingForBrowserPaint ? { display: "none" } : undefined} />}
          error={picker || (browserStart && !browserDisconnected) ? undefined : error || (browserDisconnected ? t(strings.workspaceTargetError.browserFramesUnavailable) : undefined)}
          onReconnect={busy || !browser ? undefined : () => { void run("workspace_target.browser.reconnect", async () => {
            await openTarget(browser);
          }); }}
          onInput={async (input, _order, currentLease, inputFrame) => {
            const release = (input.type === "key" || input.type === "pointer") && input.phase === "up";
            if (operationPending.current || ((reviewing.current || waitingForViewport) && !release)) return;
            if (!browser || Date.now() >= expiresAt.current) {
              clearHumanLease();
              throw new Error(t(strings.workspaceTargetError.browserControlExpired));
            }
            await sendBrowserInput(browser.id, input, currentLease.receipt, frameViewport && !release ? inputFrame?.viewport : undefined);
          }}
          onClose={close}
          closeLabel="Back to workspace"
          embedded
        /></div>
        </>}
        {target && target.kind !== "browser" && <div hidden={Boolean(checkpoint)} className="min-h-0 flex-1"><NativeDeviceWorkspacePane
          key={target.id} canvasRef={canvasRef} size={size} viewport={displayedViewport} target={target} busy={busy}
          agentView={agentView}
          controller={Boolean(lease) && !picker && !checkpoint} frameError={frameError} error={picker ? undefined : error}
          keyboardOpen={keyboardOpen}
          onKeyboardOpenChange={setKeyboardOpen}
          onActivateSurface={canActivate ? (input, frame) => activateSurface(undefined, undefined, input, frame) : undefined}
          onActivateTVKey={!picker && !checkpoint ? activateTVKey : undefined}
          onPrepare={target.kind === "device" && target.can_prepare && target.driver === "idle" ? () => {
            void run("workspace_target.device.prepare", async () => {
              const response = await workspaceTargetRequest("device", route(target.id, "ready"), { method: "POST" });
              const prepared = await readTarget(response, "device");
              if (prepared.id !== target.id || prepared.kind !== "device") {
                throw new Error(t(strings.workspaceTargetError.deviceDifferentReturned));
              }
              setTarget(prepared);
              if (prepared.availability !== "ready" || prepared.screen_state !== "on" || prepared.lock_state !== "unlocked") {
                throw new Error(t(strings.workspaceTargetError.deviceAwakeUnlockNotVerified));
              }
              restartDevicePreview();
            });
          } : undefined}
          onRetry={() => {
            if (target.kind === "emulator" && target.availability === "offline") {
              openPicker(true);
              return;
            }
            void run("workspace_target.device.recover", async () => {
              if (target.kind === "device") {
                const recovered = await recoverPhysical(target);
                setTarget(recovered);
                if (recovered.availability !== "ready") {
                  throw new Error(recovered.connection_issue === "authorization_required"
                    ? "Approve the debugging prompt on Android, then try again."
                    : "The device is still offline. Check its USB or wireless connection and try again.");
                }
                restartDevicePreview();
              } else {
                const response = await workspaceTargetRequest("device", route(target.id, "reconnect"), { method: "POST", lease });
                const recovered = await readTarget(response, "device");
                if (recovered.id !== target.id || recovered.kind !== "emulator") {
              throw new Error(t(strings.workspaceTargetError.emulatorDifferentReturned));
                }
                setTarget(recovered);
                restartDevicePreview();
              }
            });
          }}
          onInput={async (input: DeviceInput) => {
            if (operationPending.current || reviewing.current || deviceBlocked) return;
            if (!lease || Date.now() >= expiresAt.current) {
              clearHumanLease();
              throw new Error(t(strings.workspaceTargetError.deviceControlExpired));
            }
            try {
              await workspaceTargetRequest("device", route(target.id, "input"), { method: "POST", data: input, lease });
              refreshLiveFrame.current?.();
            } catch (failure) {
              if (failure instanceof APIError && [403, 404].includes(failure.status)) clearHumanLease();
              throw failure;
            }
          }}
        /></div>}
        {target && <TargetScreenshotHistory key={`${provider}:${target.id}`} targetId={target.id}
          selected={checkpoint} onSelect={selectCheckpoint} request={provider === "browser" ? browserHistory : deviceHistory}
          activeRunId={target.driver === "agent" ? target.agent_run_id : undefined}
          canOpenConversation={canOpenSourceConversation}
          compact
          overlay={browser ? { open: activityOpen, onClose: () => setActivityOpen(false), returnFocusRef: activityReturnFocus } : undefined}
          onOpenConversation={(sessionId) => close({ mode: "messages", sessionId })}
          conversationNavigationDisabled={busy}
          liveStatus={target.availability === "offline" ? "offline" :
            target.kind !== "browser" && target.screen_state === "off" ? "screen off" :
            target.kind !== "browser" && target.lock_state === "locked" ? "locked" :
            !canObserve || frameError ? "unavailable" : undefined} />}
        {!displayedTarget && !picker && !startingBrowser && <div className="grid min-h-0 flex-1 place-items-center overflow-auto px-2 py-6">
          <div className="flex w-full max-w-lg flex-col items-center gap-4 px-4 py-8 text-center">
            <span className="grid size-12 place-items-center rounded-xl border border-wc-accent/20 bg-wc-accent/10 text-wc-accent">
              {opening ? <Loader2 className="size-5 animate-spin motion-reduce:animate-none" aria-hidden="true" /> : <Globe className="size-5" aria-hidden="true" />}
            </span>
            <div className="max-w-md space-y-2">
              <h2 className="text-base font-semibold text-wc-text-primary">{error ? t(strings.workspaceTargetPicker.emptyState.errorTitle) : opening
                ? t(strings.workspaceTargetPicker.emptyState.loadingTitle)
                : conversationId ? t(strings.workspaceTargetPicker.emptyState.conversationTitle) : t(strings.workspaceTargetPicker.emptyState.workspaceTitle)}</h2>
              <p role={error ? "alert" : opening ? "status" : undefined} className="text-sm leading-relaxed text-wc-text-secondary">{error || (opening
                ? conversationId ? t(strings.workspaceTargetPicker.emptyState.checkingShared) : t(strings.workspaceTargetPicker.emptyState.checkingBrowser)
                : conversationId ? t(strings.workspaceTargetPicker.emptyState.conversationDescription) : t(strings.workspaceTargetPicker.emptyState.workspaceDescription))}</p>
            </div>
            <div className="flex flex-wrap justify-center gap-2">
              <Button type="button" variant="primary" size="md" onClick={() => openPicker()}>{t(strings.workspaceTargetPicker.emptyState.browse)}</Button>
              {error && <Button type="button" variant="secondary" size="md" disabled={busy}
                aria-label={conversationId ? t(strings.workspaceTargetPicker.emptyState.retryShared) : t(strings.workspaceTargetPicker.emptyState.retryBrowser)}
                onClick={() => setOpenAttempt((attempt) => attempt + 1)}>
                {t(strings.workspaceTargetPicker.action.retry)}
              </Button>}
            </div>
          </div>
        </div>}
        </div>
      <WorkspaceTargetPicker
        open={picker} studio={studio} returnFocusRef={viewer} busy={busy || switchingFromRun}
        error={error} selected={displayedTarget}
        inventoryError={Array.from(new Set([lookupError, ...Object.values(inventoryErrors).map(key => key && t(strings.workspaceTargetError[key]))])).filter(Boolean).join(" ")}
        recovery={recovery}
        loading={inventoryLoading.length > 0}
        onRefresh={() => openPicker()}
        targets={inventory}
        onClose={backFromPicker}
        focusChrome={connectChrome}
        onBrowseChrome={conversationId && !sharedTab ? () => { openPicker(); setConnectChrome(true); } : undefined}
        chromeConnection={conversationId && !sharedTab ? <ChromeConnection mode="connect" autoStart={chromeAutoStart} key={conversationId} sessionId={conversationId}
          inventoryRestricted={inventoryErrors.browser === "inventoryRestricted"}
          disabled={busy || switchingFromRun} onConnected={attachment => {
            stopOpening();
            leaveRunBrowser(() => { void run("workspace_target.browser.connect", async () => {
              await release();
              rememberBrowser("auto");
              leaveBrowserProfiles();
              setTarget(undefined);
              setRunBrowser(attachment);
              setSharedConversation(attachment.mode === "user-attached" ? conversationId : undefined);
              setRunBrowserAvailable(true);
              setPicker(false);
            }); });
          }}
          onStudioTarget={(id) => {
            // The owner's shared tab is a browser target. Open it in the pane
            // here, with no agent run and no second application.
            setPicker(false);
            select({ id, kind: "browser", provider: "chrome", name: t(strings.workspaceTargetPicker.chrome),
              availability: "ready", driver: "idle" } as BrowserTarget);
            refreshTargets();
          }} /> : undefined}
        onBrowseBrowserProfiles={browseBrowserProfiles}
        browserProfileSetup={showBrowserProfiles ? {
          profiles: browserProfiles, loading: browserProfilesLoading, back: leaveBrowserProfiles,
          reload: browseBrowserProfiles, start: createBrowser,
        } : undefined}
        onSelect={choose}
        onBrowseEmulators={browseEmulators}
        onBrowsePhysical={browsePhysical}
        onBrowseMachines={onOpenMachineDesktop && browseMachines}
        machineSetup={showMachines ? { back: leaveMachineSetup, connect: openMachineDesktop, chromeMachine } : undefined}
        physicalSetup={showPhysical ? {
          discovery: physicalDiscovery, connecting: connectingDevice,
          back: leavePhysicalSetup, reload: browsePhysical,
          connect: (device) => leaveRunBrowser(() => { void connectPhysical(device); }),
        } : undefined}
        emulatorSetup={emulatorProfiles && {
          platform: emulatorPlatform, profiles: emulatorProfiles, loading: emulatorProfilesLoading, starting: startingEmulator,
          start: (profile) => leaveRunBrowser(() => { void followEmulatorBoot(profile, true); }),
          reload: () => browseEmulators(emulatorPlatform), back: leaveEmulatorSetup,
        }}
        onFreshGoogle={chromeStart === "google-cloud" && !inventoryErrors.browser ? () => createBrowser(undefined, "fresh", googleCloud) : undefined}
        onNewBrowser={() => openPreferredBrowser()}
        browserDefault={browserPreference.startsWith("profile:") ? t(strings.workspaceTargetPicker.title.browserProfiles) :
          t(browserPreference === "fresh" ? strings.workspaceTargetPicker.add.fresh :
            sharedTab ? strings.workspaceTargetPicker.add.personal : strings.workspaceTargetPicker.add.autoHelp)}
        onAuto={() => openPreferredBrowser("auto")}
        onFresh={usage => { createBrowser(undefined, usage === "default" ? "fresh" : undefined); }}
        onPersonal={sharedTab ? () => openPreferredBrowser("auto") : undefined}
      />
      </section>
      {browser && browser.id === shareTarget && canHandoff && !browser.return_to_run_id && (
        <ResponsiveDialog open onClose={() => setShareTarget(undefined)} returnFocusRef={viewer}
          title={t(strings.workspaceTargetCommand.shareBrowser)} closeLabel={t(strings.handoff.close)}
          dismissAffordance="close" contentClassName="p-4">
          <ChromeAgentPrompt
            title={browser.name}
            lead={t(browser.provider === "chrome" ? strings.workspaceTargetCommand.shareChromeLead : strings.workspaceTargetCommand.shareBrowserLead)}
            prompt={browser.provider === "chrome" ? `vrooli browser open --backend chrome --shared-tab ${browser.id}` : `${t(strings.workspaceTargetCommand.shareBrowserPrompt)}\ndevice-control browser attach --session ${browser.id} --json`}
            copy={copyText}
            copyLabel={t(strings.chromeConnection.copyPrompt)}
            copiedLabel={t(strings.chromeConnection.copiedPrompt)}
            handoffLabel={conversation?.name && t(strings.workspaceTargetCommand.shareWithName, { name: conversation.name })}
            onHandoff={browser.provider !== "chrome" && conversationId && !busy ? () => { setShareTarget(undefined); void transfer("share"); } : undefined}
          />
        </ResponsiveDialog>
      )}
      <LiveScreenInspection open={inspectionOpen} frame={inspectionFrame} driver={controlLabel}
        canvasRef={attachInspectionCanvas} returnFocusRef={inspectionFrame ? inspectTrigger : viewer}
        onClose={() => setInspectionOpen(false)} />
    </>
  );
}
