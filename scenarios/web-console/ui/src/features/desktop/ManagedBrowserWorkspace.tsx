import { useCallback, useEffect, useRef, useState } from "react";
import { ArrowLeft, ChevronDown, Ellipsis, Globe, Loader2, MessageSquareText, Monitor, Scan, Smartphone, TerminalSquare } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { IconButton } from "@vrooli/react-component-library/IconButton";
import type { BrowserHubPaneHandle } from "./BrowserHubPane";
import { BrowserPane, type BrowserPaneSession } from "./BrowserPane";
import { discoverRunBrowser, RunBrowserTarget } from "./RunBrowserTarget";
import { LiveScreenInspection } from "./LiveScreenInspection";
import { toBASHubRecordingInput } from "./browserHubInput";
import type { SurfaceSize } from "./remoteSurface";
import { WorkspaceTargetPicker, type EmulatorProfile, type WorkspaceTargetSummary } from "./WorkspaceTargetPicker";
import { NativeDeviceWorkspacePane, type DeviceInput } from "./NativeDeviceWorkspacePane";
import { deviceScreenBlocked, fetchTarget, getConversationTarget, route, TargetRequestError, workspaceTargetRequest, type DeviceTarget, type PhysicalDeviceDiscovery, type TargetProvider, type WorkspaceTargetRef } from "./workspaceTargetAPI";
import { TargetScreenshotHistory, type ScreenshotCheckpoint } from "./TargetScreenshotHistory";
import type { PaneViewMode } from "../../stores/useMessagesViewStore";

type BrowserTarget = WorkspaceTargetSummary & {
  kind: "browser";
  url?: string;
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

async function loadTargets(provider: TargetProvider, signal: AbortSignal): Promise<ManagedTarget[]> {
  const response = await workspaceTargetRequest(provider, "", { signal });
  if (provider === "browser") {
    const { targets } = await response.json() as { targets?: BrowserTarget[] };
    return (targets ?? []).map((target) => ({ ...target, kind: "browser" }));
  }
  const { targets } = await response.json() as { targets?: DeviceTarget[] };
  return targets ?? [];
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
  canOpenSourceConversation?: (sessionId: string) => boolean;
}

export function ManagedBrowserWorkspace({
  onClose, onOpenMachineDesktop, conversation, handoffConversation,
  conversationViews, canOpenSourceConversation,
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
  const [copiedTargetID, setCopiedTargetID] = useState("");
  const [checkpoint, setCheckpoint] = useState<ScreenshotCheckpoint>();
  const reviewing = useRef(false);
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const [inspectionOpen, setInspectionOpen] = useState(false);
  const inspectionCanvas = useRef<HTMLCanvasElement | null>(null);
  const inspectTrigger = useRef<HTMLButtonElement>(null);
  const attachInspectionCanvas = useCallback((canvas: HTMLCanvasElement | null) => {
    inspectionCanvas.current = canvas;
    if (canvas && canvasRef.current) paintCanvas(canvas, canvasRef.current);
  }, []);
  const operationPending = useRef(false);
  const pendingCreation = useRef("");
  const expiresAt = useRef(0);
  const leaseControlID = useRef<string>();
  const operationVersion = useRef(0);
  const targetId = target?.id;
  const provider = providerFor(target?.kind);
  const browser = target?.kind === "browser" ? target : undefined;
  const displayedViewport = frameViewport ?? size;
  const narrowBrowser = (displayedViewport?.width ?? 0) < (displayedViewport?.height ?? 0);
  const deviceBlocked = target && target.kind !== "browser" && deviceScreenBlocked(target);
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
    inventoryRequest.current?.abort();
  }, []);

  const selectCheckpoint = useCallback((next: ScreenshotCheckpoint | undefined) => {
    reviewing.current = Boolean(next);
    setCheckpoint(next);
  }, []);

  const select = useCallback((next: ManagedTarget) => {
    selectCheckpoint(undefined);
    setInspectionOpen(false);
    setSize(undefined);
    setFrameViewport(undefined);
    setBrowserViewport(undefined);
    setWaitingForViewport(false);
    setViewportDelayed(false);
    setFrameError(false);
    setTarget(next);
    setNavigation(undefined);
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
      void loadTargets(provider, signal).then((results) => {
        if (!signal.aborted) setTargets((current) => {
          const other = current.filter((target) => providerFor(target.kind) !== provider);
          return provider === "browser" ? [...results, ...other] : [...other, ...results];
        });
      }).catch(() => {
        if (!signal.aborted) setInventoryErrors((current) => ({
          ...current, [provider]: provider === "browser" ? "Browser targets are unavailable." : "Device targets are unavailable.",
        }));
      }).finally(() => {
        if (!signal.aborted) setInventoryLoading((current) => current.filter((item) => item !== provider));
      });
    }
    return signal;
  }, []);

  const stopOpening = () => {
    openingRequest.current?.abort();
    setOpening(false);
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
          let pickerOffered = false;
          const showTargets = () => {
            if (signal.aborted || pickerOffered) return;
            pickerOffered = true;
            setOpening(false);
            setPicker(true);
            refreshTargets();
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
            if (!signal.aborted) select(opened);
            return;
          } catch (failure) {
            if (!(failure instanceof TargetRequestError) || failure.status !== 404) throw failure;
          }
        }
        if (signal.aborted) return;
        const response = await browserRequest("/default/open", { method: "POST", signal });
        const opened = await readTarget(response, "browser");
        if (!signal.aborted) select(opened);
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
    let next: number;
    const sample = async () => {
      try {
        const response = await workspaceTargetRequest(provider, route(targetId, "frame"), { signal: controller.signal });
        const bitmap = await createImageBitmap(await response.blob());
        try {
          const canvas = canvasRef.current;
          if (controller.signal.aborted || !canvas) return;
          // The React state updater can run after bitmap.close() clears its
          // dimensions. Retain the geometry while the decoded frame is live.
          const { width, height } = bitmap;
          paintCanvas(canvas, bitmap);
          // Inspection mirrors the decoded frame from this same observation
          // poll. The inspection canvas has no target input handlers.
          if (inspectionCanvas.current) paintCanvas(inspectionCanvas.current, bitmap);
          setSize((previous) => sameSize(previous, { width, height }) ? previous : { width, height });
          if (provider === "browser") {
            const viewport = {
              width: Number(response.headers.get("X-Browser-Frame-Width")),
              height: Number(response.headers.get("X-Browser-Frame-Height")),
            };
            const confirmed = Number.isSafeInteger(viewport.width) && viewport.width > 0 &&
              Number.isSafeInteger(viewport.height) && viewport.height > 0 &&
              Math.abs(width * viewport.height - height * viewport.width) <= viewport.height;
            setFrameViewport((previous) => confirmed ? (sameSize(previous, viewport) ? previous : viewport) : undefined);
          }
          setFrameError(false);
        } finally {
          bitmap.close();
        }
      } catch {
        if (!controller.signal.aborted) setFrameError(true);
      } finally {
        if (!controller.signal.aborted) next = window.setTimeout(() => { void sample(); }, provider === "browser" ? 300 : 700);
      }
    };
    void sample();
    return () => {
      controller.abort();
      window.clearTimeout(next);
    };
  }, [targetId, target?.availability, provider, picker, canObserve]);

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
  };

  const release = async () => {
    if (!target || !lease) return;
    try {
      await workspaceTargetRequest(provider, route(target.id, "release"), { method: "POST", lease });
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
    } else if (!target.control_id) {
      setTarget({ ...target, driver: "idle" });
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
    setPicker(true);
    const signal = refreshTargets();
    if (conversationId && !runBrowser && !showEmulators) {
      void discoverRunBrowser(conversationId, signal).then((attachment) => {
        if (!signal.aborted) setRunBrowserAvailable(Boolean(attachment));
      });
    }
    if (showEmulators) browseEmulators();
  };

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

  const claim = () => run(async () => {
    if (!target) return;
    const takingFromAgent = target.driver === "agent" && Boolean(target.control_id);
    const response = await workspaceTargetRequest(provider, route(target.id, takingFromAgent ? "take-control" : "claim"), {
      method: "POST", data: takingFromAgent ? { control_id: target.control_id } : undefined,
    });
    const claimed = await readTarget(response, provider) as Claim;
    const expiration = Date.parse(claimed.lease_expires_at);
    if (claimed.id !== target.id || claimed.driver !== "human" || !claimed.lease_id || !(expiration > Date.now())) {
      throw new Error("The provider did not confirm control.");
    }
    leaseControlID.current = claimed.control_id;
    expiresAt.current = expiration;
    setLease(claimed.lease_id);
    setTarget(claimed);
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
  const deviceUnavailable = Boolean(target && target.kind !== "browser" && frameError);
  const canChangeViewport = Boolean(browser && lease && target?.driver === "human" && !browserDisconnected && !checkpoint && size);
  const resizeBrowser = () => run(async () => {
    if (!browser || !canChangeViewport || expiresAt.current <= Date.now() || reviewing.current) return;
    const width = Math.max(320, Math.min(480, Math.floor((viewer.current?.clientWidth || 390) - 16)));
    const requested = waitingForViewport && browserViewport
      ? browserViewport
      : narrowBrowser ? desktopViewport : { width, height: Math.round(width * 1.48) };
    const response = await browserRequest(route(browser.id, "viewport"), { method: "POST", data: requested, lease });
    const applied = await response.json() as SurfaceSize;
    if (applied.width !== requested.width || applied.height !== requested.height) throw new Error("The browser did not confirm the requested view.");
    setBrowserViewport(applied);
    setViewportDelayed(false);
    setWaitingForViewport(true);
  });
  const controlLabel = browserDisconnected ? "Browser unavailable" : deviceUnavailable ? "Device unavailable" :
    target?.availability !== "ready" ? undefined : lease ? "You have control" :
    target.driver === "agent" ? target.actor_label ? `${target.actor_label} is driving` : "Agent has control" : target.driver === "human" ? "Another viewer has control" :
    target.driver === "releasing" ? "Releasing control" : target.kind !== "browser" && target.screen_state === "off" ? "Screen off" :
    target.kind !== "browser" && target.lock_state === "locked" ? "Locked" : "Ready";
  const session: BrowserPaneSession | undefined = browser && {
    sessionId: browser.id,
    mode: "managed",
    state: browserDisconnected ? "disconnected" : lease ? "controller" : size ? "viewer" : "connecting",
    controller: Boolean(lease) && !checkpoint && !waitingForViewport,
    controlReceipt: lease || undefined,
    sessionEpoch: lease ? 1n : undefined,
    association: { source: "workspace-target", verified: true },
    capabilities: { observe: true, control: true, frames: true },
    frameSize: size,
    viewport: displayedViewport,
  };
  const canShare = target?.kind === "browser" ? !browserDisconnected : !deviceUnavailable && !deviceBlocked && target?.can_control !== false;
  const handoffLabel = target?.return_to_run_id
    ? returnSessionId && (target.return_actor_label ? `Return to ${target.return_actor_label}` : "Return to agent")
    : handoffConversation && `Share with ${handoffConversation.name}`;
  const handoffAction = handoffLabel && target?.control_id && target.availability === "ready" &&
    canShare && (lease || target.driver === "idle") ? (
      <Button type="button" variant={lease ? "primary" : "secondary"} size="md" className="min-w-0 flex-1 sm:flex-none" disabled={busy} onClick={() => {
        void transfer(target.return_to_run_id ? "return" : "share");
      }}>
        {handoffLabel}
      </Button>
    ) : undefined;
  const canTakeDevice = target?.kind !== "browser" && target?.availability === "ready" && !deviceUnavailable && !deviceBlocked &&
    target.can_control !== false && (target.driver === "idle" || (target.driver === "agent" && target.control_id && target.agent_run_id));
  const canTakeBrowser = browser && session?.state === "viewer" &&
    (browser.driver === "idle" || (browser.driver === "agent" && browser.control_id && browser.agent_run_id));
  const controlAction = canTakeBrowser || canTakeDevice ? (
    <Button type="button" variant="primary" size="md" className="min-w-0 flex-1 sm:flex-none" disabled={busy || !size} onClick={() => { void claim(); }}>
      {browser || target?.driver === "agent" ? "Take control" : "Control device"}
    </Button>
  ) : undefined;
  const inspectionFrame = target?.availability === "ready" && canObserve && !frameError ? size : undefined;
  const inspectAction = target && !lease && canObserve && (
    <Button ref={inspectTrigger} type="button" variant="secondary" size="md" aria-haspopup="dialog"
      className="min-w-0 flex-1 sm:flex-none" disabled={!inspectionFrame || busy} onClick={() => setInspectionOpen(true)}>
      <Scan className="mr-1.5 h-4 w-4 shrink-0" aria-hidden="true" />Inspect Live
    </Button>
  );
  const viewerActions = checkpoint ? (
    <Button type="button" variant="primary" size="md" className="w-full sm:w-auto" onClick={() => selectCheckpoint(undefined)}>Return to Live</Button>
  ) : (inspectAction || handoffAction || controlAction) && <>{inspectAction}{handoffAction}{controlAction}</>;

  return (
    <>
      <section ref={viewer} tabIndex={-1} aria-label="Browser & devices" data-testid="managed-browser-workspace"
        className="flex h-full min-h-0 w-full flex-col overflow-hidden bg-wc-surface-base outline-none"
        onKeyDown={(event) => {
          if (event.key !== "Escape" || picker || event.defaultPrevented) return;
          event.preventDefault();
          close();
        }}>
        <div className="flex shrink-0 items-center gap-1 border-b border-wc-default bg-wc-surface-raised px-1.5 py-1.5 sm:gap-3 sm:px-4">
          <IconButton size="xs" onClick={() => close()} disabled={busy || switchingFromRun} title="Back to workspace" aria-label="Back to workspace">
            <ArrowLeft aria-hidden="true" />
          </IconButton>
          <Button type="button" variant="ghost" size="sm" className="min-w-0 !px-1 sm:!px-2" onClick={() => openPicker()} disabled={busy || switchingFromRun} aria-haspopup="dialog" title={displayedTarget?.name}>
            <span className="flex min-w-0 items-center gap-1.5 sm:gap-2">
              <span className="hidden h-7 w-7 shrink-0 items-center justify-center rounded-lg bg-wc-accent/10 text-wc-accent min-[375px]:flex sm:h-8 sm:w-8">
                {target?.kind && target.kind !== "browser"
                  ? <Smartphone className="h-4 w-4" aria-hidden="true" />
                  : <Globe className="h-4 w-4" aria-hidden="true" />}
              </span>
              <span className="line-clamp-2 min-w-0 whitespace-normal break-words text-start text-xs leading-tight sm:text-sm">{displayedTarget?.name ?? "Choose a target"}</span>
              <ChevronDown className="h-3 w-3 shrink-0 text-wc-text-secondary" aria-hidden="true" />
            </span>
          </Button>
          {controlLabel && <span role="status" title={controlLabel} className="ms-auto flex max-w-[38%] shrink-0 items-center gap-1.5 text-xs leading-tight text-wc-text-secondary sm:max-w-[45%] sm:text-sm">
            <span aria-hidden="true" className={`h-1.5 w-1.5 shrink-0 rounded-full ${lease ? "bg-emerald-400" : target?.driver === "agent" ? "bg-sky-400" : "bg-current opacity-60"}`} />
            <span className="line-clamp-2 min-w-0 break-words">{controlLabel}</span>
          </span>}
          {(busy || switchingFromRun) && <Loader2 className="h-4 w-4 animate-spin motion-reduce:animate-none" aria-label="Working" />}
          {target && <details key={target.id} className="relative shrink-0 text-sm text-wc-text-secondary"
            onKeyDown={(event) => {
              if (event.key !== "Escape" || !event.currentTarget.open) return;
              event.preventDefault();
              event.currentTarget.open = false;
              event.currentTarget.querySelector("summary")?.focus();
            }}>
            <summary className="grid h-9 w-8 cursor-pointer list-none place-items-center rounded hover:bg-wc-surface-input sm:w-9" aria-label="Target details">
              <Ellipsis className="h-4 w-4" aria-hidden="true" />
            </summary>
            <div className="absolute end-0 top-full z-10 w-64 rounded-lg border border-wc-default bg-wc-surface-raised p-3 shadow-lg">
              <p className="mb-1 font-semibold text-wc-text-primary">{browser ? "Browser" : "Device"} target ID</p>
              <code className="select-all break-all">{target.id}</code>
              {navigator.clipboard && <Button type="button" variant="ghost" size="sm" onClick={() => {
                void navigator.clipboard.writeText(target.id).then(() => setCopiedTargetID(target.id))
                  .catch(() => setError("Copy the target ID from the text above."));
              }}>{copiedTargetID === target.id ? "Copied" : "Copy ID"}</Button>}
            </div>
          </details>}
        </div>
        <div className="flex min-h-0 flex-1 flex-col px-2 py-2 sm:px-4 sm:py-3">
        {Boolean(displayedTarget?.attached_conversations?.length) && <p className="mb-2 flex shrink-0 flex-wrap items-baseline gap-x-2 text-xs text-wc-text-secondary">
          <span>{runBrowser ? "Attached to" : "Shared with"}</span>
          {displayedTarget?.attached_conversations?.map(({ id, label }) => canOpenSourceConversation?.(id) ? (
            <button key={id} type="button" disabled={busy || switchingFromRun} className="break-words text-start font-medium text-wc-text-primary underline decoration-wc-text-secondary underline-offset-2"
              onClick={() => close({ sessionId: id, mode: "messages" })}>{label}</button>
          ) : <span key={id} className="break-words font-medium text-wc-text-primary">{label}</span>)}
        </p>}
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
        {browser && !browserDisconnected && !checkpoint && <form aria-label="Browser navigation" className="mb-2 flex shrink-0 items-center gap-1.5 rounded-lg border border-wc-default bg-wc-surface-raised p-1 sm:gap-2" onSubmit={(event) => {
          event.preventDefault();
          if (!lease || waitingForViewport || !navigation?.trim()) return;
          void run(async () => {
            const response = await browserRequest(route(browser.id, "navigate"), { method: "POST", data: { url: navigation.trim() }, lease });
            const { url } = await response.json() as { url?: string };
            setTarget({ ...browser, url: url ?? navigation.trim() });
            setNavigation(undefined);
          });
        }}>
          <Globe className="ms-1 h-4 w-4 shrink-0 text-wc-text-secondary" aria-hidden="true" />
          <input type="url" required={Boolean(lease)} readOnly={!lease || waitingForViewport} value={(lease ? navigation : undefined) ?? browser.url ?? ""} onChange={(event) => setNavigation(event.currentTarget.value)} aria-label="Browser URL" placeholder={lease ? "Enter a website" : "Browser address"} className="h-9 min-w-0 flex-1 rounded bg-wc-surface-input px-2 text-sm text-wc-text-primary" />
          {lease && <Button type="submit" variant="secondary" size="sm" disabled={busy || waitingForViewport || !navigation?.trim()}>Go</Button>}
          {canChangeViewport && <Button type="button" variant="ghost" size="sm"
            disabled={busy || (waitingForViewport && !viewportDelayed)}
            aria-label={viewportDelayed ? "Retry browser view" : narrowBrowser ? "Desktop view" : "Fit to phone"}
            title={viewportDelayed ? "Retry browser view" : narrowBrowser ? "Desktop view" : "Fit to phone"}
            onClick={resizeBrowser}>
            <span className="flex items-center gap-1.5 whitespace-nowrap">
              {narrowBrowser ? <Monitor className="h-3.5 w-3.5" aria-hidden="true" /> : <Smartphone className="h-3.5 w-3.5" aria-hidden="true" />}
              {viewportDelayed ? "Retry" : narrowBrowser ? "Desktop" : "Phone fit"}
            </span>
          </Button>}
        </form>}
        {canChangeViewport && waitingForViewport && <p role="status" className="mb-2 text-xs text-wc-text-secondary">
          {viewportDelayed ? "The new view is taking longer to load. Retry the view or reconnect." : "Resizing browser…"}
        </p>}
        {session && browser && <>
        <div hidden={Boolean(checkpoint)} className="min-h-0 flex-1 overflow-auto"><BrowserPane
          session={session}
          frame={<canvas ref={canvasRef} aria-label="Live browser frame" style={browserDisconnected || !size ? { display: "none" } : undefined} />}
          error={picker ? undefined : error || (browserDisconnected ? "Live frames are unavailable. Reconnect to the browser." : undefined)}
          onHandBack={busy ? undefined : () => { void run(release); }}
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
            const event = toBASHubRecordingInput(browser.id, input);
            if (!event) return;
            if (frameViewport && inputFrame?.viewport && !release && (event.input.type === "pointer" || event.input.type === "wheel")) {
              event.input.expected_viewport_width = inputFrame.viewport.width;
              event.input.expected_viewport_height = inputFrame.viewport.height;
            }
            await browserRequest(route(browser.id, "input"), { method: "POST", data: event.input, lease: currentLease.receipt });
          }}
          onClose={close}
          closeLabel="Back to workspace"
          embedded
        /></div>
        </>}
        {target && target.kind !== "browser" && <div hidden={Boolean(checkpoint)} className="min-h-0 flex-1 overflow-auto"><NativeDeviceWorkspacePane
          key={target.id} canvasRef={canvasRef} size={size} target={target} busy={busy}
          controller={Boolean(lease) && !checkpoint && !deviceUnavailable} frameError={frameError} error={picker ? undefined : error}
          onRelease={() => { void run(release); }}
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
              setFrameError(false);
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
                setFrameError(false);
              } else {
                const response = await workspaceTargetRequest("device", route(target.id, "reconnect"), { method: "POST", lease });
                const recovered = await readTarget(response, "device");
                if (recovered.id !== target.id || recovered.kind !== "emulator") {
                  throw new Error("Device Control returned a different emulator.");
                }
                setTarget(recovered);
                setFrameError(false);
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
          onOpenConversation={(sessionId) => close({ mode: "messages", sessionId })}
          conversationNavigationDisabled={busy}
          liveStatus={target.availability === "offline" ? "offline" :
            target.kind !== "browser" && target.screen_state === "off" ? "screen off" :
            target.kind !== "browser" && target.lock_state === "locked" ? "locked" :
            !canObserve || frameError ? "unavailable" : undefined} />}
        {!displayedTarget && !picker && <div className="grid min-h-0 flex-1 place-items-center overflow-auto px-2 py-6">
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
        {(viewerActions || conversationViews) && <div className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-t border-wc-default py-2">
          {conversationViews && <nav aria-label="Conversation views" className="flex items-center gap-1.5">
            {conversationViews.messages && <IconButton size="xs" disabled={busy || switchingFromRun} title="Messages" aria-label="Messages" onClick={() => close({ mode: "messages" })}>
              <MessageSquareText aria-hidden="true" />
            </IconButton>}
            {conversationViews.terminal && <IconButton size="xs" disabled={busy || switchingFromRun} title="Terminal" aria-label="Terminal" onClick={() => close({ mode: "terminal" })}>
              <TerminalSquare aria-hidden="true" />
            </IconButton>}
          </nav>}
          {viewerActions && <div className="ms-auto flex w-full flex-wrap justify-end gap-2 sm:w-auto">{viewerActions}</div>}
        </div>}
        </div>
      </section>
      <LiveScreenInspection open={inspectionOpen} frame={inspectionFrame} driver={controlLabel}
        canvasRef={attachInspectionCanvas} returnFocusRef={inspectionFrame ? inspectTrigger : viewer}
        onClose={() => setInspectionOpen(false)} />
      <WorkspaceTargetPicker
        open={picker} returnFocusRef={viewer} busy={busy || switchingFromRun}
        error={error || (emulatorProfiles || showPhysical || showMachines ? "" : Object.values(inventoryErrors).join(" "))} selected={displayedTarget}
        loading={inventoryLoading.length > 0}
        onRefresh={() => openPicker()}
        targets={runTarget ? [runTarget, ...targets] : targets}
        onClose={() => { if (!busy && !switchingFromRun) { stopOpening(); leaveEmulatorSetup(); leavePhysicalSetup(); leaveMachineSetup(); setPicker(false); } }}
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
        onNewBrowser={() => leaveRunBrowser(() => { void run(async () => {
          await release();
          pendingCreation.current ||= crypto.randomUUID();
          const response = await browserRequest("", { method: "POST", data: { name: "New browser" }, idempotencyKey: pendingCreation.current });
          select(await readTarget(response, "browser"));
          pendingCreation.current = "";
          setPicker(false);
        }); })}
      />
    </>
  );
}
