import { useCallback, useEffect, useRef, useState } from "react";
import { Globe, Hand, History, Keyboard, Loader2, Share2, Undo2 } from "lucide-react";
import { flushSync } from "react-dom";
import { Button } from "@vrooli/react-component-library/Button/2";
import { IconButton } from "@vrooli/react-component-library/IconButton";
import type { BrowserHubPaneHandle } from "./BrowserHubPane";
import { BrowserPane, type BrowserInputFrame, type BrowserPaneSession } from "./BrowserPane";
import { ManagedBrowserNavigation, type BrowserHistoryOperation } from "./ManagedBrowserNavigation";
import { WorkspaceTargetHeader, type WorkspaceTargetCommand } from "./WorkspaceTargetHeader";
import { discoverRunBrowser, RunBrowserTarget } from "./RunBrowserTarget";
import { LiveScreenInspection } from "./LiveScreenInspection";
import { toBASHubRecordingInput } from "./browserHubInput";
import { startWorkspaceFrameSampler } from "./workspaceFrameSampler";
import { startWorkspaceFrameStream } from "./workspaceFrameStream";
import type { BrowserSurfaceInput, SurfaceSize } from "./remoteSurface";
import { WorkspaceTargetPicker, type EmulatorProfile, type WorkspaceTargetSummary } from "./WorkspaceTargetPicker";
import { NativeDeviceWorkspacePane, type DeviceInput, type DeviceKeyInput } from "./NativeDeviceWorkspacePane";
import { deviceScreenBlocked, fetchTarget, getConversationTarget, listBrowserSessionProfiles, route, TargetRequestError, workspaceTargetRequest, type BrowserSessionProfile, type DeviceTarget, type PhysicalDeviceDiscovery, type TargetProvider, type WorkspaceTargetRef } from "./workspaceTargetAPI";
import { TargetScreenshotHistory, type ScreenshotCheckpoint } from "./TargetScreenshotHistory";
import type { PaneViewMode } from "../../stores/useMessagesViewStore";

type BrowserTarget = WorkspaceTargetSummary & {
  kind: "browser";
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
    throw new Error(`The ${provider} provider returned a different target.`);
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
  onClose: (destination?: BrowserWorkspaceDestination) => void;
  onOpenMachineDesktop?: (machineId: string, returnFocus: HTMLElement | null) => void;
  conversation?: { id: string; name?: string };
  handoffConversation?: { id: string; name: string };
  conversationViews?: { terminal: boolean; messages: boolean };
  sidebarToggle?: { open: boolean; onToggle: () => void };
  canOpenSourceConversation?: (sessionId: string) => boolean;
}

export function ManagedBrowserWorkspace({
  onClose, onOpenMachineDesktop, conversation, handoffConversation,
  conversationViews, sidebarToggle, canOpenSourceConversation,
}: ManagedBrowserWorkspaceProps) {
  const viewer = useRef<HTMLElement>(null);
  const [target, setTarget] = useState<ManagedTarget>();
  const [targets, setTargets] = useState<ManagedTarget[]>([]);
  const [picker, setPicker] = useState(false);
  const [runBrowser, setRunBrowser] = useState<BrowserPaneSession>();
  const [runBrowserAvailable, setRunBrowserAvailable] = useState(false);
  const [switchingFromRun, setSwitchingFromRun] = useState(false);
  const runBrowserPane = useRef<BrowserHubPaneHandle>(null);
  const afterRunBrowserClose = useRef<() => void>();
  const [inventoryErrors, setInventoryErrors] = useState<Partial<Record<TargetProvider, string>>>({});
  const [inventoryLoading, setInventoryLoading] = useState<TargetProvider[]>([]);
  const inventoryRequest = useRef<AbortController>();
  const openingRequest = useRef<AbortController>();
  const [showPhysical, setShowPhysical] = useState(false);
  const [showMachines, setShowMachines] = useState(false);
  const [showBrowserProfiles, setShowBrowserProfiles] = useState(false);
  const [browserProfiles, setBrowserProfiles] = useState<BrowserSessionProfile[]>();
  const [browserProfilesLoading, setBrowserProfilesLoading] = useState(false);
  const browserProfileCatalog = useRef<AbortController>();
  const [physicalDiscovery, setPhysicalDiscovery] = useState<PhysicalDeviceDiscovery>();
  const [connectingDevice, setConnectingDevice] = useState<DeviceTarget>();
  const [emulatorProfiles, setEmulatorProfiles] = useState<EmulatorProfile[]>();
  const [emulatorProfilesLoading, setEmulatorProfilesLoading] = useState(false);
  const emulatorCatalog = useRef<AbortController>();
  const [startingEmulator, setStartingEmulator] = useState<EmulatorProfile>();
  const emulatorStartup = useRef<AbortController>();
  const [opening, setOpening] = useState(true);
  const [busy, setBusy] = useState(false);
  const [openAttempt, setOpenAttempt] = useState(0);
  const [error, setError] = useState("");
  const [frameError, setFrameError] = useState(false);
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
  const runTarget: WorkspaceTargetSummary | undefined = conversation && (runBrowser || runBrowserAvailable) ? {
    id: conversation.id,
    name: "Run browser",
    kind: "browser",
    source: "active-run",
    driver: "agent",
    availability: "ready",
    attached_conversations: [{ id: conversation.id, label: conversation.name || "This conversation" }],
  } : undefined;
  const displayedTarget = runBrowser ? runTarget : target;
  const runBrowserUnavailable = useCallback((finished: boolean) => {
    const next = afterRunBrowserClose.current;
    afterRunBrowserClose.current = undefined;
    setSwitchingFromRun(false);
    if (next && !finished) {
      setError("Browser control has not been returned to the run. Try again.");
      return;
    }
    setRunBrowser(undefined);
    setRunBrowserAvailable(false);
    if (next) next();
    else {
      setError("The run browser is no longer available.");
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
    setFrameError(false);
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
      }).catch(() => {
        if (!signal.aborted) setInventoryErrors((current) => ({
          ...current, [provider]: provider === "browser" ? "Browser targets are unavailable." : "Device targets are unavailable.",
        }));
      }).finally(() => {
        if (!signal.aborted) finishLoading();
      });
    }
    return signal;
  }, []);

  const stopOpening = () => {
    openingRequest.current?.abort();
    setOpening(false);
    queuedAddress.current = undefined;
    setNavigationQueued(false);
  };

  useEffect(() => {
    const controller = new AbortController();
    openingRequest.current = controller;
    setOpening(true);
    setError("");
    let offerPicker: number | undefined;
    void (async () => {
      try {
        const { signal } = controller;
        if (conversationId) {
          const reference = await getConversationTarget(conversationId, signal);
          if (signal.aborted) return;
          if (reference) {
            try {
              const opened = await requestOpenTarget(reference, signal);
              if (!signal.aborted) select(opened);
              return;
            } catch (failure) {
              if (!(failure instanceof TargetRequestError) || ![401, 403, 404].includes(failure.status)) throw failure;
            }
          }
          if (signal.aborted) return;
          refreshTargets();
          let pickerOffered = false;
          const showTargets = () => {
            if (signal.aborted || pickerOffered) return;
            pickerOffered = true;
            setOpening(false);
            setPicker(true);
          };
          offerPicker = window.setTimeout(showTargets, 220);
          const attachment = await discoverRunBrowser(conversationId, signal);
          if (!signal.aborted) {
            setRunBrowserAvailable(Boolean(attachment));
            if (attachment && !pickerOffered) setRunBrowser(attachment);
            else showTargets();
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
            if (!(failure instanceof TargetRequestError) || failure.status !== 404) throw failure;
          }
        }
        if (signal.aborted) return;
        const response = await browserRequest("/default/open", { method: "POST", signal });
        const opened = await readTarget(response, "browser");
        if (!signal.aborted) select(opened, true);
      } catch (failure) {
        if (!controller.signal.aborted) setError(failure instanceof Error ? failure.message : "Browser unavailable.");
      } finally {
        window.clearTimeout(offerPicker);
        if (!controller.signal.aborted) setOpening(false);
      }
    })();
    return () => {
      controller.abort();
      window.clearTimeout(offerPicker);
    };
  }, [conversationId, openAttempt, refreshTargets, select]);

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
    const paint = (bitmap: ImageBitmap, viewport?: SurfaceSize) => {
      const canvas = canvasRef.current;
      if (signal.aborted || !canvas || streamEpoch !== browserPaintEpoch.current) return false;
      const { width, height } = bitmap;
      const confirmed = viewport && Number.isSafeInteger(viewport.width) && viewport.width > 0 &&
        Number.isSafeInteger(viewport.height) && viewport.height > 0 &&
        Math.abs(width * viewport.height - height * viewport.width) <=
          (provider === "browser" ? viewport.height : Math.max(viewport.width, viewport.height));
      if (provider === "device" && viewport && !confirmed) throw new Error("Invalid Android stream geometry.");
      paintCanvas(canvas, bitmap);
      if (inspectionCanvas.current) paintCanvas(inspectionCanvas.current, bitmap);
      setSize((previous) => sameSize(previous, { width, height }) ? previous : { width, height });
      if (provider === "browser") setWaitingForBrowserPaint(false);
      setFrameViewport((previous) => confirmed ? (sameSize(previous, viewport) ? previous : viewport) : undefined);
      failures = 0;
      setFrameError(false);
      return true;
    };
    const sample = async (sampleSignal: AbortSignal) => {
      try {
        const response = await fetchTarget(provider, route(targetId, "frame"), { signal: sampleSignal, frameTag });
        if (response.status === 304 && frameTag) {
          failures = 0;
          if (!sampleSignal.aborted && streamEpoch === browserPaintEpoch.current) {
            setFrameError(false);
            setWaitingForBrowserPaint(false);
          }
          return "unchanged" as const;
        }
        if (!response.ok) throw new TargetRequestError(response.status, provider);
        const bitmap = await createImageBitmap(await response.blob());
        try {
          const viewport = provider === "browser" ? {
            width: Number(response.headers.get("X-Browser-Frame-Width")),
            height: Number(response.headers.get("X-Browser-Frame-Height")),
          } : undefined;
          if (sampleSignal.aborted || !paint(bitmap, viewport)) return "unchanged" as const;
          frameTag = response.headers.get("ETag") ?? undefined;
          const changed = !hasFrame || Boolean(frameTag);
          hasFrame = true;
          return changed ? "changed" as const : "unchanged" as const;
        } finally {
          bitmap.close();
        }
      } catch (error) {
        if (!sampleSignal.aborted) {
          failures += 1;
          if (provider === "device" || failures >= 2 ||
            (error instanceof TargetRequestError && [401, 403, 404].includes(error.status))) setFrameError(true);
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
    if (provider === "browser") startSnapshots();
    else snapshotTimer = window.setTimeout(startSnapshots, tvPreview ? tvSnapshotDelayMs : deviceSnapshotDelayMs);
    startWorkspaceFrameStream(provider, targetId, {
      signal,
      onFrame: paint,
      onInitialFailure: tvPreview ? startSnapshots : undefined,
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
  }, [targetId, target?.availability, provider, picker, canObserve, streamEpoch, tvPreview]);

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
    const controller = new AbortController();
    let next: number;
    const renew = async () => {
      try {
        const response = await workspaceTargetRequest(provider, route(targetId, "claim"), { method: "POST", lease, signal: controller.signal });
        const renewed = await response.json() as Claim;
        if (controller.signal.aborted) return;
        const expiration = Date.parse(renewed.lease_expires_at);
        if (renewed.lease_id !== lease || !(expiration > Date.now())) throw new Error("Control changed. Claim it again to continue.");
        expiresAt.current = expiration;
        next = window.setTimeout(() => { void renew(); }, 20_000);
      } catch (failure) {
        if (controller.signal.aborted) return;
        setLease("");
        leaseControlID.current = undefined;
        setError(failure instanceof Error ? failure.message : "Control expired.");
      }
    };
    next = window.setTimeout(() => { void renew(); }, 20_000);
    return () => {
      controller.abort();
      window.clearTimeout(next);
    };
  }, [targetId, lease, provider]);

  const run = async (action: () => Promise<void>) => {
    if (busy || operationPending.current) return;
    operationPending.current = true;
    operationVersion.current++;
    setBusy(true);
    setError("");
    try {
      await action();
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : "Browser unavailable.");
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
      if (!(failure instanceof TargetRequestError) || ![403, 404, 409].includes(failure.status)) {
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

  const choose = (next: WorkspaceTargetSummary) => {
    stopOpening();
    if (next.source === "active-run") {
      if (runBrowser) {
        setPicker(false);
        return;
      }
      void run(async () => {
        const attachment = await discoverRunBrowser(next.id);
        if (!attachment) {
          setRunBrowserAvailable(false);
          throw new Error("The run browser is no longer available.");
        }
        await release();
        setTarget(undefined);
        setRunBrowser(attachment);
        setPicker(false);
      });
      return;
    }
    leaveRunBrowser(() => {
      void run(async () => {
        if (next.id !== targetId || next.kind !== target?.kind) {
          await release();
          await openTarget(next);
        }
        setPicker(false);
      });
    });
  };

  const close = (destination?: BrowserWorkspaceDestination) => {
    if (busy || switchingFromRun) return;
    stopOpening();
    if (runBrowser) {
      leaveRunBrowser(() => onClose(destination));
      return;
    }
    if (!lease) onClose(destination);
    else void run(async () => { await release(); onClose(destination); });
  };

  const openPicker = (showEmulators = false) => {
    stopOpening();
    setError("");
    setEmulatorProfiles(showEmulators ? [] : undefined);
    setShowPhysical(false);
    setShowMachines(false);
    setShowBrowserProfiles(false);
    setPicker(true);
    const signal = refreshTargets();
    if (conversationId && !runBrowser && !showEmulators) {
      void discoverRunBrowser(conversationId, signal).then((attachment) => {
        if (!signal.aborted) setRunBrowserAvailable(Boolean(attachment));
      });
    }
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
    }).catch(() => {
      if (!controller.signal.aborted) setError("Could not load browser profiles. Try again.");
    }).finally(() => {
      if (!controller.signal.aborted) setBrowserProfilesLoading(false);
    });
  };

  const createBrowser = (profile?: BrowserSessionProfile) => leaveRunBrowser(() => { void run(async () => {
    await release();
    if (!pendingCreation.current || pendingCreation.current.profileId !== profile?.id) {
      pendingCreation.current = { key: crypto.randomUUID(), profileId: profile?.id };
    }
    const response = await browserRequest("", {
      method: "POST",
      data: profile ? { session_profile_id: profile.id } : { name: "New browser" },
      idempotencyKey: pendingCreation.current.key,
    });
    select(await readTarget(response, "browser"));
    pendingCreation.current = undefined;
    leaveBrowserProfiles();
    setPicker(false);
  }); });

  const browseMachines = () => {
    setError("");
    setShowMachines(true);
  };

  const leaveMachineSetup = () => {
    setError("");
    setShowMachines(false);
  };

  const openMachineDesktop = (machineId: string) => {
    leaveRunBrowser(() => { void run(async () => {
      await release();
      setPicker(false);
      onOpenMachineDesktop?.(machineId, viewer.current);
    }); });
  };

  const browsePhysical = () => {
    setShowPhysical(true);
    void run(async () => {
      try {
        const response = await workspaceTargetRequest("device", "/physical");
        const discovery = await response.json() as PhysicalDeviceDiscovery;
        if (!Array.isArray(discovery.targets) || typeof discovery.discovery_available !== "boolean") {
          throw new Error("Invalid Android discovery response");
        }
        setPhysicalDiscovery(discovery);
        setTargets((current) => [
          ...current.filter((entry) => entry.kind !== "device"),
          ...discovery.targets,
        ]);
      } catch {
        setPhysicalDiscovery(undefined);
        throw new Error("Device Control could not check for Android devices. Check again to retry.");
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
      if (failure instanceof TargetRequestError && failure.status === 404) {
        throw new Error("This Android device is no longer in Device Control. Check for devices again.");
      }
      if (failure instanceof TargetRequestError && failure.status === 403) throw failure;
      throw new Error("Device Control could not reconnect this device. Check its USB or wireless connection and try again.");
    }
    if (current.id !== device.id || current.kind !== "device") throw new Error("Device Control returned a different device. Check for devices again.");
    return current;
  };

  const connectPhysical = (device: DeviceTarget) => run(async () => {
    setConnectingDevice(device);
    try {
      const current = await recoverPhysical(device);
      setPhysicalDiscovery((previous) => previous && {
        ...previous, targets: previous.targets.map((entry) => entry.id === current.id ? current : entry),
      });
      setTargets((previous) => previous.map((entry) => entry.kind === "device" && entry.id === current.id ? current : entry));
      if (current.availability !== "ready") {
        throw new Error(current.connection_issue === "authorization_required"
          ? "Unlock Android and approve the debugging prompt, then check again."
          : "This device is still offline. Check its USB or wireless connection and try again.");
      }
      if (current.id !== targetId || target?.kind !== current.kind) await release();
      select(current);
      leavePhysicalSetup();
      setPicker(false);
    } finally {
      setConnectingDevice(undefined);
    }
  });

  const browseEmulators = () => {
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
        setEmulatorProfiles(catalog.emulators ?? []);
        const pending = catalog.emulators?.find((profile) => profile.id === sessionStorage.getItem(emulatorBootKey));
        if (pending) void followEmulatorBoot(pending, false);
      } catch {
        if (!signal.aborted) setError("Emulator profiles are unavailable. Try loading them again.");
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
          if (failure instanceof TargetRequestError && failure.status < 500) throw failure;
        }
      }
      if (signal.aborted) return;
      if (receipt.state === "starting") {
        throw new Error("Device Control is still starting the emulator. Open this list again to check its progress.");
      }
      if (sessionStorage.getItem(emulatorBootKey) === profile.id) sessionStorage.removeItem(emulatorBootKey);
      if (receipt.state === "failed") {
        throw new Error(receipt.code === "unknown_emulator" ? "This emulator profile is no longer available." :
          receipt.code === "emulator_busy" ? "An emulator is already starting. Wait a moment, then try again." :
          "The emulator did not become ready. You can retry from this list.");
      }
      const started = receipt.state === "ready" ? receipt.target : undefined;
      if (started?.kind !== "emulator" || started.availability !== "ready" || !started.id) {
        throw new Error("Device Control has not confirmed that this emulator is ready.");
      }
      await run(async () => {
        await release();
        select(started);
        setPicker(false);
        setEmulatorProfiles(undefined);
      });
    } catch (failure) {
      if (signal.aborted) return;
      const status = failure instanceof TargetRequestError ? failure.status : 0;
      if (status === 404 && sessionStorage.getItem(emulatorBootKey) === profile.id) {
        sessionStorage.removeItem(emulatorBootKey);
        if (!start) return;
      }
      setError(status === 409 ? "Device Control is already starting an emulator. Wait a moment, then retry." :
        status === 404 ? "This emulator profile is no longer available. Go back and check the list again." :
        status >= 500 ? "The emulator did not become ready. You can retry from this list." :
        failure instanceof Error ? failure.message : "The emulator did not become ready.");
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
      throw new Error("The provider did not confirm control.");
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

  const claim = () => run(async () => {
    if (target) await acquireControl(target, target.driver === "agent" && Boolean(target.control_id));
  });

  const returnSessionId = target?.return_to_run_id ? target.return_actor_session_id ?? handoffConversation?.id : undefined;
  const transfer = (action: "share" | "return") => run(async () => {
    const sessionId = action === "return" ? returnSessionId : handoffConversation?.id;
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
        throw new Error(`The ${provider} provider did not confirm the agent handoff.`);
      }
      clearHumanLease();
      setTarget(next);
    } catch (failure) {
      // The provider can fence input before a failed or interrupted transition.
      // Do not continue writing with the captured token until explicitly reclaimed.
      if (!(failure instanceof TargetRequestError) || ![403, 422].includes(failure.status)) clearHumanLease();
      if (provider === "browser" && failure instanceof TargetRequestError && failure.status === 422) {
        throw new Error("Open a website in this browser before sharing it with this Codex turn.");
      }
      if (failure instanceof TargetRequestError && failure.status === 403) {
        throw new Error(`This conversation has no active run authorized for ${provider} control.`);
      }
      throw failure;
    }
  });

  const browserDisconnected = Boolean(browser && (browser.availability === "offline" || frameError));
  const browserStart = Boolean(browser && (browser.url === "about:blank" || (!browser.url && !size)));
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
    if (!sameSize(applied, requested)) throw new Error("The browser did not confirm the requested view.");
    expectBrowserViewport(applied);
    setStreamEpoch(++browserPaintEpoch.current);
  };
  const navigateBrowser = (destination: { url: string } | { operation: BrowserHistoryOperation }) => run(async () => {
    if (!browser || addressReadOnly || checkpoint) return;
    setNavigating(true);
    try {
      const viewport = browserStart && !returnedToBrowserStart && !narrowBrowser && "url" in destination &&
        window.matchMedia?.("(max-width: 639px) and (pointer: coarse)").matches ? phoneViewport() : undefined;
      let result: { url?: string };
      if ("url" in destination && browser.control_id && (!lease || viewport)) {
        const response = await browserRequest(route(browser.id, "open-address"), {
          method: "POST", lease, data: { url: destination.url, control_id: browser.control_id, viewport },
        });
        const opened = { ...await response.json(), kind: "browser" } as Claim & BrowserTarget & { viewport?: SurfaceSize };
        acceptControl(browser, opened);
        if (viewport && sameSize(opened.viewport, viewport)) expectBrowserViewport(viewport);
        result = opened;
      } else {
        const receipt = lease || (await acquireControl(browser, false)).lease_id;
        if (viewport) await requestBrowserViewport(browser.id, viewport, receipt).catch(() => undefined);
        const response = await browserRequest(route(browser.id, "navigate"), { method: "POST", data: destination, lease: receipt });
        result = await response.json() as { url?: string };
      }
      const url = result.url ?? ("url" in destination ? destination.url : browser.url);
      setStreamEpoch(++browserPaintEpoch.current);
      setWaitingForBrowserPaint(true);
      setReturnedToBrowserStart(url === "about:blank" && "operation" in destination && destination.operation === "go-back");
      setTarget((current) => current?.kind === "browser" && current.id === browser.id ? { ...current, url } : current);
      setNavigation(undefined);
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
      setError("The browser could not open your address. Check its connection or take control and try again.");
      return;
    }
    void navigateBrowser({ url: address });
  }, [navigationQueued, browser, busy, picker, addressReadOnly, browserDisconnected, navigateBrowser]);
  const deviceUnavailable = Boolean(target && target.kind !== "browser" && frameError);
  const canChangeViewport = Boolean(browser && lease && target?.driver === "human" && !browserDisconnected && !checkpoint && size);
  const resizeBrowser = () => run(async () => {
    if (!browser || !canChangeViewport || expiresAt.current <= Date.now() || reviewing.current) return;
    const requested = waitingForViewport && browserViewport
      ? browserViewport
      : narrowBrowser ? desktopViewport : phoneViewport();
    await requestBrowserViewport(browser.id, requested, lease);
  });
  const canNavigateHistory = Boolean(browser && !browserStart && !browserDisconnected && !checkpoint && !addressReadOnly);
  const navigateHistory = (operation: BrowserHistoryOperation) => { void navigateBrowser({ operation }); };
  const controlLabel = browserDisconnected ? "Browser unavailable" : deviceUnavailable ? "Device unavailable" :
    target?.availability !== "ready" ? undefined : lease ? "You have control" :
    target.driver === "agent" ? target.actor_label ? `${target.actor_label} is driving` : "Agent has control" : target.driver === "human" ? "Another viewer has control" :
    target.driver === "releasing" ? "Releasing control" : target.kind !== "browser" && target.screen_state === "off" ?
    target.device_class === "tv" ? "Standby" : "Screen off" :
    target.kind !== "browser" && target.lock_state === "locked" ? "Locked" : "Ready";
  const session: BrowserPaneSession | undefined = browser && {
    sessionId: browser.id,
    mode: "managed",
    state: browserDisconnected ? "disconnected" : lease ? "controller" : size ? "viewer" : "connecting",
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
  const canActivate = Boolean(inputReady && target?.driver === "idle" && !lease && !busy && !picker);
  const liveInputContext = useRef<{ targetId?: string; size?: SurfaceSize; viewport?: SurfaceSize; inputReady: boolean }>({ inputReady: false });
  liveInputContext.current = { targetId, size, viewport: displayedViewport, inputReady };

  const sendBrowserInput = async (id: string, input: BrowserSurfaceInput, receipt: string, viewport?: SurfaceSize) => {
    const event = toBASHubRecordingInput(id, input);
    if (!event) return;
    if (viewport && (event.input.type === "pointer" || event.input.type === "wheel")) {
      event.input.expected_viewport_width = viewport.width;
      event.input.expected_viewport_height = viewport.height;
    }
    await browserRequest(route(id, "input"), { method: "POST", data: event.input, lease: receipt });
    refreshLiveFrame.current?.();
  };

  const activateSurface = (point?: { x: number; y: number }, inputFrame?: BrowserInputFrame, deviceInput?: DeviceInput, deviceFrame?: SurfaceSize) => {
    if (!target || !canActivate) return;
    const viewedSize = size;
    const viewedViewport = inputFrame?.viewport ?? deviceFrame;
    const viewedEpoch = browserPaintEpoch.current;
    void run(async () => {
      const granted = await acquireControl(target, false);
      const live = liveInputContext.current;
      if (!viewedSize || !viewedViewport || !live.inputReady || live.targetId !== target.id ||
          !sameSize(live.viewport, viewedViewport) || browserPaintEpoch.current !== viewedEpoch ||
          Date.now() >= expiresAt.current) return;
      if (target.kind === "browser" && point && sameSize(live.size, viewedSize) && sameSize(canvasRef.current ?? undefined, viewedSize)) {
        await sendBrowserInput(target.id, { type: "pointer", phase: "click", button: "left", ...point }, granted.lease_id, viewedViewport);
      } else if (target.kind !== "browser" && deviceInput) {
        await workspaceTargetRequest("device", route(target.id, "input"), { method: "POST", data: deviceInput, lease: granted.lease_id });
        refreshLiveFrame.current?.();
      }
    });
  };
  const activateTVKey = (input: DeviceKeyInput) => {
    if (!target || target.kind !== "device" || target.device_class !== "tv" || target.availability !== "ready" ||
        target.can_control !== true || target.driver !== "idle" || deviceBlocked || picker || checkpoint) return;
    void run(async () => {
      const granted = await acquireControl(target, false);
      await workspaceTargetRequest("device", route(target.id, "input"), { method: "POST", data: input, lease: granted.lease_id });
      refreshLiveFrame.current?.();
    });
  };
  const restartDevicePreview = () => {
    setSize(undefined);
    setFrameViewport(undefined);
    setFrameError(false);
    setStreamEpoch(++browserPaintEpoch.current);
  };

  const canShare = target?.kind === "browser" ? !browserDisconnected && !browserStart : !deviceUnavailable && !deviceBlocked && target?.can_control !== false;
  const handoffLabel = target?.return_to_run_id
    ? returnSessionId && (target.return_actor_label ? `Return to ${target.return_actor_label}` : "Return to agent")
    : handoffConversation && `Share with ${handoffConversation.name}`;
  const canHandoff = Boolean(handoffLabel && target?.control_id && target.availability === "ready" &&
    canShare && !checkpoint && (lease || target.driver === "idle"));
  const handoff = () => { void transfer(target?.return_to_run_id ? "return" : "share"); };
  const handoffAction = canHandoff ? (
    <IconButton type="button" size="sm" surface="ghost" aria-label={handoffLabel!} title={handoffLabel} disabled={busy}
      onClick={handoff}>
      {target?.return_to_run_id ? <Undo2 aria-hidden="true" /> : <Share2 aria-hidden="true" />}
      </IconButton>
    ) : undefined;
  const canTakeFromAgent = Boolean(inputReady && target?.driver === "agent" && target.control_id && target.agent_run_id);
  const canUseKeyboard = Boolean(browser && inputReady && lease);
  const keyboardLabel = keyboardOpen ? "Hide browser keyboard" : "Browser keyboard";
  const toggleKeyboard = () => flushSync(() => setKeyboardOpen(!keyboardOpen));
  const openActivity = (trigger: HTMLElement | null) => {
    activityReturnFocus.current = trigger;
    setActivityOpen(true);
  };
  const shortcuts = <>
    {canTakeFromAgent && <IconButton type="button" size="sm" surface="ghost" aria-label="Take control" title="Take control"
      disabled={busy} onClick={() => { void claim(); }}><Hand aria-hidden="true" /></IconButton>}
    {handoffAction}
  </>;

  const showBrowserNavigation = Boolean(browser && !browserDisconnected && !browserStart && !startingBrowser);
  const commands: WorkspaceTargetCommand[] = [];
  if (canNavigateHistory) commands.push({ label: "Page back", invoke: () => navigateHistory("go-back"), disabled: busy });
  if (canNavigateHistory && lease) commands.push({ label: "Forward", invoke: () => navigateHistory("go-forward"), disabled: busy });
  if (canNavigateHistory) commands.push({ label: "Reload page", invoke: () => navigateHistory("reload"), disabled: busy });
  if (showBrowserNavigation) {
    if (canTakeFromAgent) commands.push({ label: "Take control", invoke: () => { void claim(); }, disabled: busy });
    if (canUseKeyboard) commands.push({ label: "Agent activity", invoke: () => openActivity(inspectTrigger.current) });
    if (canHandoff && handoffLabel) commands.push({ label: handoffLabel, invoke: handoff, disabled: busy });
  }
  if (canChangeViewport && !browserStart) commands.push({
    label: viewportDelayed ? "Retry browser view" : narrowBrowser ? "Desktop view" : "Fit to phone",
    invoke: () => { void resizeBrowser(); }, disabled: busy || (waitingForViewport && !viewportDelayed),
  });
  if (inspectionFrame && !checkpoint && !browserStart) commands.push({ label: "Inspect Live", invoke: () => setInspectionOpen(true), disabled: busy });
  if (lease) commands.push({ label: "Release control", invoke: () => { void run(release); }, disabled: busy });
  if (conversationViews?.messages) commands.push({ label: "Messages", invoke: () => close({ mode: "messages" }), disabled: busy || switchingFromRun });
  if (conversationViews?.terminal) commands.push({ label: "Terminal", invoke: () => close({ mode: "terminal" }), disabled: busy || switchingFromRun });
  for (const { id, label } of displayedTarget?.attached_conversations ?? []) {
    const accessible = canOpenSourceConversation?.(id);
    commands.push({ label: `${runBrowser ? "Attached to" : "Shared with"} ${label}`, invoke: () => close({ sessionId: id, mode: "messages" }), disabled: busy || !accessible });
  }
  if (target && navigator.clipboard) commands.push({
    label: copiedTargetID === target.id ? "Copied target ID" : "Copy target ID",
    invoke: () => { void navigator.clipboard.writeText(target.id).then(() => setCopiedTargetID(target.id))
      .catch(() => setError("Could not copy the target ID.")); },
  });

  const browserNavigation = (startingBrowser || (browser && !browserDisconnected)) ? <ManagedBrowserNavigation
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
          edited={navigation !== undefined}
          history={canNavigateHistory ? navigateHistory : undefined}
          startActions={<>
            <Button type="button" variant="ghost" size="sm" disabled={busy} onClick={() => {
              openPicker();
              browseBrowserProfiles();
            }}>Saved profiles</Button>
            <Button type="button" variant="ghost" size="sm" disabled={busy} onClick={() => openPicker()}>Browse targets</Button>
          </>}
          onForward={lease && !waitingForViewport ? () => { void navigateBrowser({ operation: "go-forward" }); } : undefined}
          canGoForwardFromStart={returnedToBrowserStart}
        /> : undefined;

  return (
    <>
      <section ref={viewer} tabIndex={-1} aria-label="Browser & devices" data-testid="managed-browser-workspace"
        className="flex h-full min-h-0 w-full flex-col overflow-hidden bg-wc-surface-base outline-none"
        onKeyDown={(event) => {
          if (event.key !== "Escape" || picker || activityOpen || event.defaultPrevented) return;
          event.preventDefault();
          close();
        }}>
        <WorkspaceTargetHeader name={displayedTarget?.name} isDevice={Boolean(target && target.kind !== "browser")} isTV={displayedTarget?.device_class === "tv"}
          sidebarToggle={sidebarToggle}
          status={canActivate ? "Tap to control" : controlLabel ?? (runBrowser ? "Agent has control" : undefined)}
          driving={lease ? "human" : displayedTarget?.driver === "agent" ? "agent" : "idle"}
          busy={busy || switchingFromRun} onClose={() => close()} onSwitch={() => openPicker()}
          navigation={showBrowserNavigation ? browserNavigation : undefined}
          keyboard={canUseKeyboard && <IconButton type="button" size="sm" surface="ghost" aria-label={keyboardLabel}
            title={keyboardLabel} aria-expanded={keyboardOpen} disabled={busy}
            onClick={toggleKeyboard}><Keyboard aria-hidden="true" /></IconButton>}
          activity={browser && <IconButton type="button" size="sm" surface="ghost"
            className={showBrowserNavigation && canUseKeyboard ? "wc-browser-toolbar-activity-in-menu" : undefined}
            aria-label="Agent activity" title="Agent activity" aria-haspopup="dialog" aria-expanded={activityOpen}
            onClick={(event) => openActivity(event.currentTarget)}><History aria-hidden="true" /></IconButton>}
          shortcuts={shortcuts} commands={commands} menuTrigger={inspectTrigger}
          detail={target ? { id: target.id, label: browser ? `Browser Automation Studio${browserProfile ? ` · ${browserProfile}` : ""}` : "Device Control" } : undefined} />
        <div className={`flex min-h-0 flex-1 flex-col ${showBrowserNavigation ? "" : "px-2 pb-1 pt-2 sm:px-3"}`}>
        {runBrowser && conversationId && <div className="min-h-0 flex-1 overflow-auto">
          <RunBrowserTarget ref={runBrowserPane} conversationId={conversationId} initialSession={runBrowser}
            onUnavailable={runBrowserUnavailable} onClose={() => {
              const next = afterRunBrowserClose.current;
              afterRunBrowserClose.current = undefined;
              setSwitchingFromRun(false);
              setRunBrowser(undefined);
              next?.();
            }} onCloseFailed={() => {
              afterRunBrowserClose.current = undefined;
              setSwitchingFromRun(false);
              setError("Browser control has not been returned to the run. Try again.");
            }} />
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
          onActivateSurface={canActivate ? (point, frame) => activateSurface(point, frame) : undefined}
          framePending={!browserDisconnected && (!size || waitingForBrowserPaint)}
          frame={<canvas ref={canvasRef} aria-label="Live browser frame" style={browserDisconnected || !size || waitingForBrowserPaint ? { display: "none" } : undefined} />}
          error={picker || (browserStart && !browserDisconnected) ? undefined : error || (browserDisconnected ? "Live frames are unavailable. Reconnect to the browser." : undefined)}
          onReconnect={busy || !browser ? undefined : () => { void run(async () => {
            await openTarget(browser);
          }); }}
          onInput={async (input, _order, currentLease, inputFrame) => {
            const release = (input.type === "key" || input.type === "pointer") && input.phase === "up";
            if (operationPending.current || ((reviewing.current || waitingForViewport) && !release)) return;
            if (!browser || Date.now() >= expiresAt.current) {
              clearHumanLease();
              throw new Error("Browser control expired. Claim it again to continue.");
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
          controller={Boolean(lease) && !picker && !checkpoint} frameError={frameError} error={picker ? undefined : error}
          onActivateSurface={canActivate ? (input, frame) => activateSurface(undefined, undefined, input, frame) : undefined}
          onActivateTVKey={!picker && !checkpoint ? activateTVKey : undefined}
          onPrepare={target.kind === "device" && target.can_prepare && target.driver === "idle" ? () => {
            void run(async () => {
              const response = await workspaceTargetRequest("device", route(target.id, "ready"), { method: "POST" });
              const prepared = await readTarget(response, "device");
              if (prepared.id !== target.id || prepared.kind !== "device") {
                throw new Error("Device Control returned a different device.");
              }
              setTarget(prepared);
              if (prepared.availability !== "ready" || prepared.screen_state !== "on" || prepared.lock_state !== "unlocked") {
                throw new Error("Device Control could not verify an awake, unlocked screen. Check the device and try again.");
              }
              restartDevicePreview();
            });
          } : undefined}
          onRetry={() => {
            if (target.kind === "emulator" && target.availability === "offline") {
              openPicker(true);
              return;
            }
            void run(async () => {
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
                  throw new Error("Device Control returned a different emulator.");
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
              throw new Error("Device control expired. Claim it again to continue.");
            }
            try {
              await workspaceTargetRequest("device", route(target.id, "input"), { method: "POST", data: input, lease });
              refreshLiveFrame.current?.();
            } catch (failure) {
              if (failure instanceof TargetRequestError && [403, 404].includes(failure.status)) clearHumanLease();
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
          <div className="flex w-full max-w-sm flex-col items-center gap-3 rounded-xl border border-wc-default bg-wc-surface-raised px-4 py-6 text-center">
            <span className="grid size-10 place-items-center rounded-lg bg-wc-accent/10 text-wc-accent">
              {opening ? <Loader2 className="size-5 animate-spin motion-reduce:animate-none" aria-hidden="true" /> : <Globe className="size-5" aria-hidden="true" />}
            </span>
            <p role={error ? "alert" : "status"} className="text-sm text-wc-text-secondary">{error || (conversationId
              ? opening ? "Checking for a shared target…" : "Choose a target to view in this conversation."
              : opening ? "Opening your browser…" : "Choose a target to get started.")}</p>
            <div className="flex flex-wrap justify-center gap-2">
              <Button type="button" variant="primary" size="sm" onClick={() => openPicker()}>Browse targets</Button>
              {error && <Button type="button" variant="secondary" size="sm" disabled={busy}
                aria-label={conversationId ? "Check shared target again" : "Retry opening browser"}
                onClick={() => setOpenAttempt((attempt) => attempt + 1)}>
                Retry
              </Button>}
            </div>
          </div>
        </div>}
        </div>
      </section>
      <LiveScreenInspection open={inspectionOpen} frame={inspectionFrame} driver={controlLabel}
        canvasRef={attachInspectionCanvas} returnFocusRef={inspectionFrame ? inspectTrigger : viewer}
        onClose={() => setInspectionOpen(false)} />
      <WorkspaceTargetPicker
        open={picker} returnFocusRef={viewer} busy={busy || switchingFromRun}
        error={error || (emulatorProfiles || showPhysical || showMachines || showBrowserProfiles ? "" : Object.values(inventoryErrors).join(" "))} selected={displayedTarget}
        loading={inventoryLoading.length > 0}
        onRefresh={() => openPicker()}
        targets={runTarget ? [runTarget, ...targets] : targets}
        onClose={() => { if (!busy && !switchingFromRun) { stopOpening(); leaveEmulatorSetup(); leavePhysicalSetup(); leaveMachineSetup(); leaveBrowserProfiles(); setPicker(false); } }}
        onBrowseBrowserProfiles={browseBrowserProfiles}
        browserProfileSetup={showBrowserProfiles ? {
          profiles: browserProfiles, loading: browserProfilesLoading, back: leaveBrowserProfiles,
          reload: browseBrowserProfiles, start: createBrowser,
        } : undefined}
        onSelect={choose}
        onBrowseEmulators={browseEmulators}
        onBrowsePhysical={browsePhysical}
        onBrowseMachines={onOpenMachineDesktop && browseMachines}
        machineSetup={showMachines ? { back: leaveMachineSetup, connect: openMachineDesktop } : undefined}
        physicalSetup={showPhysical ? {
          discovery: physicalDiscovery, connecting: connectingDevice,
          back: leavePhysicalSetup, reload: browsePhysical,
          connect: (device) => leaveRunBrowser(() => { void connectPhysical(device); }),
        } : undefined}
        emulatorSetup={emulatorProfiles && {
          profiles: emulatorProfiles, loading: emulatorProfilesLoading, starting: startingEmulator,
          start: (profile) => leaveRunBrowser(() => { void followEmulatorBoot(profile, true); }),
          reload: browseEmulators, back: leaveEmulatorSetup,
        }}
        onNewBrowser={() => createBrowser()}
      />
    </>
  );
}
