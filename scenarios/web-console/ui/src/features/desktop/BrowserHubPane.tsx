import { type PopupResult } from "../../../../../device-control/extension-client/availability";
import type { BrowserHistory } from "@vrooli/surface-presentation";
import type { Presentation } from "@vrooli/surface-presentation";
import { newRequestId } from "../../lib/requestId";
import { forwardRef, useCallback, useEffect, useImperativeHandle, useMemo, useRef, useState } from "react";
import { BrowserPane, type BrowserInputFrame, type BrowserPaneProps, type BrowserPaneSession } from "./BrowserPane";
import { encodeBrowserHubInput, type BrowserHubInputSocket } from "./browserHubInput";
import { SingleFlightSurfaceOperation, type SurfaceSize, isRepeatableBrowserKey } from "./remoteSurface";
import { WorkspaceSurfaceHandoff } from "./workspaceSurfaceContract";
import { LatestFrameRenderQueue } from "./frameRenderQueue";
import { BrowserHubTelemetry } from "./browserHubTelemetry";
import { createFailureSequenceReporter, toErrorInfo, type ErrorCategory } from "../../lib/errors";

export type HubMessage = {
  activity?: unknown;
  reason?: string;
  type?: string;
  session_id?: string;
  data?: string;
  media_type?: string;
  width?: number;
  height?: number;
  captured_at?: string;
  timestamp?: string;
  input_id?: string;
  history?: BrowserHistory;
  result?: PopupResult;
  code?: string;
  category?: ErrorCategory;
  recovery?: string;
  retry?: boolean;
  request_id?: string;
};

// Keep decoded canvas backing stores at or below 64 MiB RGBA per frame.
export const MAX_BROWSER_FRAME_PIXELS = 16_777_216;
const textReceiptTimeoutMs = 10_000;
const staleSourceMessage = "The active browser tab changed. Check the visible tab and try again.";

function returningControl(state: WorkspaceSurfaceHandoff["state"], closeAfterReturn: boolean): boolean {
  return state.pending === "handback" || (state.pending === "close" && closeAfterReturn);
}

type QueuedBrowserFrame = BrowserInputFrame & {
  data: Uint8Array<ArrayBuffer>;
  mediaType: string;
  width: number;
  height: number;
  capturedAt?: string;
  streamGeneration: number;
};

function fitsViewport(bitmap: SurfaceSize, viewport: SurfaceSize): boolean {
  const difference = Math.abs(bitmap.width * viewport.height - bitmap.height * viewport.width);
  return difference <= Math.max(viewport.width, viewport.height);
}

export function validateDecodedBrowserFrame(
  decodedWidth: number,
  decodedHeight: number,
  declaredWidth = 0,
  declaredHeight = 0,
): boolean {
  if (
    !Number.isInteger(decodedWidth)
    || !Number.isInteger(decodedHeight)
    || decodedWidth <= 0
    || decodedHeight <= 0
  ) return false;
  if (decodedWidth * decodedHeight > MAX_BROWSER_FRAME_PIXELS) return false;
  return (declaredWidth <= 0 || declaredWidth === decodedWidth)
    && (declaredHeight <= 0 || declaredHeight === decodedHeight);
}

export function decodeBrowserHubSessionFrame(message: HubMessage, sessionID: string): { image: Uint8Array<ArrayBuffer>; mediaType: string; width: number; height: number; capturedAt?: string } | undefined {
  const { data, media_type: mediaType, width, height, captured_at: capturedAt } = message;
  if (message.type !== "session_frame" || message.session_id !== sessionID || !data || !mediaType || !["image/png", "image/jpeg", "image/webp"].includes(mediaType) || typeof width !== "number" || typeof height !== "number" || !validateDecodedBrowserFrame(width, height, width, height) || data.length > 8 * 1024 * 1024 || (capturedAt !== undefined && (typeof capturedAt !== "string" || capturedAt.length > 64)) || (message.timestamp !== undefined && (typeof message.timestamp !== "string" || message.timestamp.length > 64)) || Object.keys(message).some((key) => !["type", "session_id", "data", "media_type", "width", "height", "captured_at", "timestamp"].includes(key))) return undefined;
  try {
    const raw = atob(data);
    const image = new Uint8Array(raw.length);
    for (let index = 0; index < raw.length; index += 1) image[index] = raw.charCodeAt(index);
    return { image, mediaType, width, height, capturedAt };
  } catch {
    return undefined;
  }
}

export function decodeBrowserHubBinaryFrame(buffer: ArrayBuffer, sessionID: string): (BrowserInputFrame & { jpeg: Uint8Array<ArrayBuffer>; capturedAt?: string }) | undefined {
  if (buffer.byteLength < 6 || buffer.byteLength > 8 * 1024 * 1024) return undefined;
  const bytes = new Uint8Array(buffer);
  const headerLength = new DataView(buffer).getUint32(0, false);
  if (headerLength <= 0 || headerLength > 16 * 1024 || 4 + headerLength + 2 > bytes.length) return undefined;
  let header: { version?: number; session_id?: string; captured_at?: string; viewport_width?: number; viewport_height?: number; input_source?: string; page_origin?: string };
  try { header = JSON.parse(new TextDecoder().decode(bytes.subarray(4, 4 + headerLength))) as typeof header; }
  catch { return undefined; }
  if (!header || header.version !== 1 || header.session_id !== sessionID || (header.captured_at !== undefined && typeof header.captured_at !== "string") || Object.keys(header).some((key) => !["version", "session_id", "captured_at", "viewport_width", "viewport_height", "input_source", "page_origin"].includes(key))) return undefined;
  const pageOrigin = header.page_origin === "" ? undefined : header.page_origin;
  if (pageOrigin !== undefined) {
    try {
      if (typeof pageOrigin !== "string" || !/^https?:\/\//.test(pageOrigin) || new URL(pageOrigin).origin !== pageOrigin) return undefined;
    } catch { return undefined; }
  }
  const { viewport_width: width, viewport_height: height, input_source: inputSource } = header;
  if (inputSource !== undefined && (typeof inputSource !== "string" || !/^[0-9a-f]{32}$/.test(inputSource))) return undefined;
  let viewport: SurfaceSize | undefined;
  if (width !== undefined || height !== undefined) {
    if (typeof width !== "number" || typeof height !== "number" || !Number.isInteger(width) || !Number.isInteger(height) || width <= 0 || height <= 0 || width > 16_384 || height > 16_384) return undefined;
    viewport = { width, height };
  }
  const jpeg = bytes.subarray(4 + headerLength);
  if (jpeg[0] !== 0xff || jpeg[1] !== 0xd8) return undefined;
  // Blob snapshots only the JPEG view when decoding starts.
  return { jpeg, capturedAt: header.captured_at, viewport, inputSource, pageOrigin };
}

export interface BrowserHubPaneProps extends Omit<BrowserPaneProps, "frame" | "onInput" | "loading" | "error"> {
  onControlReturned?: () => Promise<void>;
  /** Presentation only. Report the driver after the matching stream has painted. */
  onDriverChange?: (driver: "human" | "agent" | "idle") => void;
  onCloseFailed?: () => void;
  /** Rechecks the exact Web Console/run/thread owner chain after stream loss. */
  onRevalidateOwner?: (reason: "stream-lost" | "verify-only" | "owner-refused" | "poll") => Promise<boolean>;
}

let nextLocalControlGeneration = 0;
let nextBrowserInputID = 0;

/**
 * BrowserPane wired to the Web Console same-origin Device Control stream facade. Device Control
 * validates the role receipt and remains the only session/input owner.
 */
export interface BrowserHubPaneHandle {
  requestClose: () => void;
}

export const BrowserHubPane = forwardRef<BrowserHubPaneHandle, BrowserHubPaneProps>(function BrowserHubPane({
  session, onControlReturned, onCloseFailed, onRevalidateOwner, onDriverChange, ...paneProps
}, ref) {
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const presentation = useRef<Presentation | null>(null);
  const [previewPaused, setPreviewPaused] = useState(false);
  const [privateStep, setPrivateStep] = useState(false);
  const pauseTimer = useRef<number>();
  const firstPaintTimer = useRef<number>();
  const socketRef = useRef<WebSocket>();
  const telemetry = useMemo(() => new BrowserHubTelemetry(), [session?.sessionId]);
  const [stats, setStats] = useState(() => telemetry.snapshot());
  const [renderedFrame, setRenderedFrame] = useState<BrowserInputFrame & { size: SurfaceSize }>();
  // Paint every frame. Publish diagnostics at most twice a second during
  // steady playback, without waking React for an idle or hidden stream.
  const statsTimer = useRef<number>();
  const scheduleStats = useCallback(() => {
    if (statsTimer.current !== undefined) return;
    statsTimer.current = window.setTimeout(() => {
      statsTimer.current = undefined;
      setStats(telemetry.snapshot());
    }, 500);
  }, [telemetry]);
  useEffect(() => () => {
    window.clearTimeout(statsTimer.current);
    statsTimer.current = undefined;
  }, [telemetry]);
  const [streamError, setStreamError] = useState("");
  const [inputSourceError, setInputSourceError] = useState("");
  const pendingInput = useRef<{ id: string; settle: (error?: string, history?: BrowserHistory, result?: PopupResult) => void }>();
  const [streamRevoked, setStreamRevoked] = useState(false);
  const streamRevokedRef = useRef(false);
  const frameContextRef = useRef<{
    streamGeneration: number;
    setError: (message: string) => void;
    render: (frame: QueuedBrowserFrame, bitmap: ImageBitmap) => void;
  }>({ streamGeneration: 0, setError: () => undefined, render: () => undefined });
  frameContextRef.current.setError = setStreamError;
  const frameQueueRef = useRef<LatestFrameRenderQueue<QueuedBrowserFrame, ImageBitmap>>();
  if (!frameQueueRef.current) {
    frameQueueRef.current = new LatestFrameRenderQueue(
      (frame) => createImageBitmap(new Blob([frame.data], { type: frame.mediaType })),
      (frame, bitmap) => {
        if (frame.streamGeneration !== frameContextRef.current.streamGeneration) {
          bitmap.close();
          return;
        }
        if (!validateDecodedBrowserFrame(bitmap.width, bitmap.height, frame.width, frame.height)) {
          bitmap.close();
          frameContextRef.current.setError("The browser owner sent a frame with invalid dimensions.");
          return;
        }
        frameContextRef.current.render(frame, bitmap);
      },
      (bitmap) => bitmap.close(),
      (_error, frame) => {
        if (frame.streamGeneration === frameContextRef.current.streamGeneration) {
          frameContextRef.current.setError("The browser owner sent a frame that could not be decoded.");
        }
      },
    );
  }
  const [connectionState, setConnectionState] = useState<BrowserPaneSession["state"]>("connecting");
  const [reconnectAllowed, setReconnectAllowed] = useState(false);
  const [reconnectCount, setReconnectCount] = useState(0);
  const returnStartedRef = useRef(false);
  const autoReconnectTimer = useRef<number>();
  const autoReconnectAttempts = useRef(0);
  const revalidatePendingRef = useRef(false);
  const ownerRevalidationFailureReporter = useRef(createFailureSequenceReporter("browser.owner.revalidate"));
  const handbackFailureReporter = useRef(createFailureSequenceReporter("browser.control.handback"));
  const streamFailureReporter = useRef(createFailureSequenceReporter("browser.stream.failure", { ensureClientReport: true }));
  const returnControlRef = useRef(onControlReturned);
  returnControlRef.current = onControlReturned;
  const closeAfterReturnRef = useRef(false);
  const returnUnconfirmed = useRef(false);
  // Device Control owns the session. This guard only coalesces pane requests that would
  // otherwise trigger duplicate role-stream transitions from rapid clicks.
  const lifecycleRef = useRef(new SingleFlightSurfaceOperation());
  const handoff = useMemo(() => {
    const owner = new WorkspaceSurfaceHandoff("device-control.browser", session?.sessionId ?? "unbound", Boolean(session?.capabilities.control));
    if (session) owner.dispatch({ type: "owner-opened", owner: "device-control.browser", canControl: Boolean(session.capabilities.control), leaseHeld: session.controller });
    return owner;
  }, [session?.sessionId]);
  const [handoffState, setHandoffState] = useState(handoff.state);
  const currentHandoffState = handoffState.id === handoff.state.id ? handoffState : handoff.state;
  const handoffStateRef = useRef(currentHandoffState);
  handoffStateRef.current = currentHandoffState;
  const dispatchHandoff = useCallback((event: Parameters<WorkspaceSurfaceHandoff["dispatch"]>[0]) => {
    const next = handoff.dispatch(event);
    setHandoffState({ ...next });
    return next;
  }, [handoff]);
  const handbackPending = returningControl(currentHandoffState, closeAfterReturnRef.current);
  const controlRoleRequested = Boolean(session?.capabilities.control && !handbackPending && (currentHandoffState.pending === "takeover" || (currentHandoffState.access === "control" && currentHandoffState.pending !== "close")));
  const controllerActive = currentHandoffState.access === "control" && !handbackPending && currentHandoffState.pending !== "close";
  // This is only an in-memory queue fence. The Device Control stream cookie and owner
  // receipt remain the authority for attaching and sending browser input.
  const localControlLease = useMemo(() => {
    const generation = ++nextLocalControlGeneration;
    return { receipt: `local-control-${generation}`, epoch: BigInt(generation) };
  }, [session?.sessionId, reconnectCount, controlRoleRequested]);
  const currentControlRef = useRef({
    sessionId: session?.sessionId,
    receipt: localControlLease.receipt,
    epoch: localControlLease.epoch,
    active: controllerActive && !previewPaused,
  });
  currentControlRef.current = {
    sessionId: session?.sessionId,
    receipt: localControlLease.receipt,
    epoch: localControlLease.epoch,
    active: controllerActive && !previewPaused,
  };
  useEffect(() => {
    ownerRevalidationFailureReporter.current.reset();
    handbackFailureReporter.current.reset();
    streamFailureReporter.current.reset();
  }, [session?.sessionId]);
  const role = controlRoleRequested ? "control" : "observe";
  const canObserve = Boolean(session && session.association.source === "agent-run" && (session.state === "viewer" || session.state === "controller") && session.capabilities.observe && session.association.verified);
  const streamURL = useMemo(() => {
    if (typeof window === "undefined") return "";
    const scheme = window.location.protocol === "https:" ? "wss:" : "ws:";
    return `${scheme}//${window.location.host}/api/v1/browser/stream`;
  }, []);
  const reportStreamFailure = useCallback((message: string, code: string, requestId: string, reason?: string) => {
    streamFailureReporter.current.report({
      message, code, category: "dependency", retry: true, requestId,
    });
    // Sleep, loss of connectivity or an interrupted first paint is not a
    // handback. Keep the role until fresh discovery confirms the next state.
    if (role === "control" && reason !== "control_not_issued") return;
    dispatchHandoff({ type: "owner-failed", owner: "device-control.browser", message });
  }, [dispatchHandoff, role]);
  // Discovery issues fresh handles. Switching handles starts a socket and
  // resets the handoff, so only allow one automatic switch between paints.
  const attemptedRecovery = useRef(false);
  const revalidateOwner = useCallback(async (reason: "stream-lost" | "verify-only" | "owner-refused" | "poll") => {
    if (revalidatePendingRef.current) return;
    revalidatePendingRef.current = true;
    setReconnectAllowed(false);
    if (!onRevalidateOwner) { revalidatePendingRef.current = false; return; }
    try {
      const pending = handoffStateRef.current.pending;
      const preserveHandle = attemptedRecovery.current ||
        pending === "handback" || pending === "close" || returnUnconfirmed.current;
      if (reason === "stream-lost") attemptedRecovery.current = true;
      const active = await onRevalidateOwner(reason === "stream-lost" && preserveHandle ? "verify-only" : reason);
      ownerRevalidationFailureReporter.current.reset();
      if (active && reason === "stream-lost") setReconnectAllowed(true);
    } catch (cause) {
      // An owner lookup failure is not evidence that a run or session remains active.
      ownerRevalidationFailureReporter.current.report(cause, {
        region: reason,
      });
      setReconnectAllowed(false);
    } finally {
      revalidatePendingRef.current = false;
    }
  }, [onRevalidateOwner]);

  const refreshIdleViewer = useCallback(() => {
    if (!session?.refreshHandleAt || Date.now() < session.refreshHandleAt ||
        !onRevalidateOwner || role !== "observe" || returnUnconfirmed.current ||
        streamRevokedRef.current || handoffStateRef.current.pending === "close" ||
        handoffStateRef.current.pending === "handback") return false;
    // Discovery may select a different tab. Never replay input across handles.
    attemptedRecovery.current = false;
    void revalidateOwner("stream-lost");
    return true;
  }, [session?.refreshHandleAt, onRevalidateOwner, role, revalidateOwner]);

  useEffect(() => {
    const resume = () => {
      if (document.hidden) return;
      if (connectionState === "disconnected" && onRevalidateOwner && !handbackPending) {
        attemptedRecovery.current = false;
        void revalidateOwner("stream-lost");
      } else refreshIdleViewer();
    };
    window.addEventListener("pageshow", resume);
    window.addEventListener("online", resume);
    window.addEventListener("focus", resume);
    document.addEventListener("visibilitychange", resume);
    return () => {
      window.removeEventListener("pageshow", resume);
      window.removeEventListener("online", resume);
      window.removeEventListener("focus", resume);
      document.removeEventListener("visibilitychange", resume);
    };
  }, [refreshIdleViewer, connectionState, handbackPending, onRevalidateOwner, revalidateOwner]);

  // A revoked handle is not necessarily the end of the conversation's browser.
  // The agent may open a fresh tab/run session. Poll the owner while this pane
  // is visible; a new handle updates `session`, which reconnects this viewer.
  useEffect(() => {
    if (!streamRevoked || !onRevalidateOwner) return;
    let stopped = false;
    let timer: number | undefined;
    const check = async () => {
      if (stopped) return;
      if (!document.hidden) await revalidateOwner("poll");
      if (!stopped) timer = window.setTimeout(() => { void check(); }, 3000);
    };
    timer = window.setTimeout(() => { void check(); }, 1200);
    return () => { stopped = true; window.clearTimeout(timer); };
  }, [streamRevoked, onRevalidateOwner, revalidateOwner]);

  frameContextRef.current.render = ({ capturedAt, viewport, inputSource, pageOrigin }, bitmap) => {
    try {
      const target = canvasRef.current;
      if (!target || target.width !== bitmap.width || target.height !== bitmap.height) {
        if (target) { target.width = bitmap.width; target.height = bitmap.height; }
      }
      const context = target?.getContext("2d");
      if (!context) return;
      context.drawImage(bitmap, 0, 0, bitmap.width, bitmap.height);
      window.clearTimeout(firstPaintTimer.current);
      if (session?.mode === "user-attached") {
        window.clearTimeout(pauseTimer.current);
        setPreviewPaused(false);
        setPrivateStep(false);
        pauseTimer.current = window.setTimeout(() => { setPreviewPaused(true); }, 3000);
      }
      attemptedRecovery.current = false;
      autoReconnectAttempts.current = 0;
      telemetry.recordFramePainted(performance.now(), capturedAt, Date.now());
      const size = { width: bitmap.width, height: bitmap.height };
      // A cropped or transitional image cannot locate a point across the full CSS viewport.
      const usable = inputSource && viewport && fitsViewport(size, viewport) ? viewport : undefined;
      if (renderedFrame?.size.width !== size.width || renderedFrame.size.height !== size.height ||
          renderedFrame.pageOrigin !== pageOrigin || renderedFrame.inputSource !== inputSource || renderedFrame.viewport?.width !== usable?.width ||
          renderedFrame.viewport?.height !== usable?.height) {
        setRenderedFrame({ size, inputSource, pageOrigin, viewport: usable });
        setStats(telemetry.snapshot());
      } else scheduleStats();
      if (handoffStateRef.current.pending === "takeover") dispatchHandoff({ type: "owner-control-granted", owner: "device-control.browser", leaseHeld: true });
      else if (handoffStateRef.current.pending === "reconnect") dispatchHandoff({ type: "owner-reconnected", owner: "device-control.browser", access: controlRoleRequested ? "control" : "observe", leaseHeld: controlRoleRequested });
      else if (handoffStateRef.current.pending === "open") dispatchHandoff({ type: "owner-opened", owner: "device-control.browser", canControl: Boolean(session?.capabilities.control), leaseHeld: controlRoleRequested });
      if (handbackPending && !controlRoleRequested && !returnStartedRef.current && returnControlRef.current) {
        returnStartedRef.current = true;
        void returnControlRef.current().then(() => {
          handbackFailureReporter.current.reset();
          returnUnconfirmed.current = false;
          if (handoffStateRef.current.pending === "handback" || handoffStateRef.current.pending === "close" || handoffStateRef.current.lifecycle === "failed") dispatchHandoff({ type: "owner-handback-complete", owner: "device-control.browser", leaseHeld: false });
          if (closeAfterReturnRef.current) {
            closeAfterReturnRef.current = false;
            paneProps.onClose?.();
            dispatchHandoff({ type: "owner-closed", owner: "device-control.browser" });
          }
        }).catch((cause: unknown) => {
          handbackFailureReporter.current.report(cause);
          returnUnconfirmed.current = true;
          if (closeAfterReturnRef.current) {
            closeAfterReturnRef.current = false;
            onCloseFailed?.();
          }
          dispatchHandoff({ type: "owner-operation-failed", owner: "device-control.browser", operation: "handback", message: "Run handback was not confirmed." });
          returnStartedRef.current = false;
          setStreamError("The browser is observing, but Agent Manager has not confirmed return to the run.");
        });
      }
    } finally {
      bitmap.close();
    }
  };

  const paintFrame = (frame: Omit<QueuedBrowserFrame, "streamGeneration">) => {
    frameQueueRef.current?.enqueue({
      ...frame,
      streamGeneration: frameContextRef.current.streamGeneration,
    });
  };

  useEffect(() => {
    frameContextRef.current.streamGeneration += 1;
    frameQueueRef.current?.clear();
    const current = canvasRef.current;
    const sessionID = session?.sessionId;
    // Handback belongs to this handshake. Completing it must not open
    // a second observer or replay the one-time release.
    const releaseAtAttach = returningControl(handoffStateRef.current, closeAfterReturnRef.current);
    dispatchHandoff({ type: "request", operation: reconnectCount > 0 ? "reconnect" : role === "control" ? "takeover" : "open" });
    if (current) {
      current.width = 0;
      current.height = 0;
    }
    setStats(telemetry.snapshot());
    setRenderedFrame(undefined);
    setInputSourceError("");
    setPreviewPaused(false);
    setPrivateStep(false);
    setConnectionState("connecting");
    streamRevokedRef.current = false;
    setStreamRevoked(false);
    returnStartedRef.current = false;
    if (!canObserve || !sessionID || !streamURL || !current) return;
    setStreamError("");
    telemetry.beginAttach(performance.now());
    const connectionRequestID = newRequestId();
    const connectionURL = new URL(streamURL);
    connectionURL.searchParams.set("request_id", connectionRequestID);
    let failureReported = false;
    const socket = new WebSocket(connectionURL);
    socket.binaryType = "arraybuffer";
    socketRef.current = socket;
    setReconnectAllowed(false);
    // A successful handshake does not guarantee a usable image. Retry only on
    // explicit request, through the same owner-authorized attach exchange.
    const firstPaintSeconds = session.mode === "user-attached" ? 35 : 15;
    const timer = window.setTimeout(() => {
      if (socketRef.current !== socket || failureReported || streamRevokedRef.current) return;
      socketRef.current = undefined;
      frameContextRef.current.streamGeneration += 1;
      frameQueueRef.current?.clear();
      socket.close();
      const message = `The browser did not display a frame within ${String(firstPaintSeconds)} seconds. Reconnect to try again.`;
      reportStreamFailure(message, "browser_first_frame_timeout", connectionRequestID);
      setStreamError(message);
      setConnectionState("disconnected");
      setReconnectAllowed(true);
    }, firstPaintSeconds * 1000);
    firstPaintTimer.current = timer;
    socket.addEventListener("open", () => {
      if (socketRef.current !== socket) return;
      streamFailureReporter.current.reset();
      setConnectionState("viewer");
      const attach = JSON.stringify({ type: "attach", role, pane_handle: sessionID, release_control: releaseAtAttach || undefined });
      const subscribe = JSON.stringify({ type: "subscribe_recording", session_id: sessionID });
      socket.send(attach);
      socket.send(subscribe);
      telemetry.addBytes(new TextEncoder().encode(attach).byteLength + new TextEncoder().encode(subscribe).byteLength);
      setStats(telemetry.snapshot());
    });
    socket.addEventListener("message", (event) => {
      if (socketRef.current !== socket || streamRevokedRef.current) return;
      if (event.data instanceof ArrayBuffer) {
        telemetry.addBytes(event.data.byteLength);
        const frame = decodeBrowserHubBinaryFrame(event.data, sessionID);
        if (!frame) { setStreamError("The browser owner sent a frame outside this session."); return; }
        paintFrame({ data: frame.jpeg, mediaType: "image/jpeg", width: 0, height: 0, capturedAt: frame.capturedAt, viewport: frame.viewport, inputSource: frame.inputSource, pageOrigin: frame.pageOrigin });
        return;
      }
      if (typeof event.data !== "string") return;
      let message: HubMessage;
      try { message = JSON.parse(event.data) as HubMessage; }
      catch { setStreamError("The browser owner sent an unreadable stream message."); return; }
      telemetry.addBytes(new TextEncoder().encode(event.data).byteLength);
      if (message.type === "agent_activity") {
        if (role === "observe" && message.session_id === sessionID) presentation.current?.show(message.activity);
        return;
      }
      if (message.type === "browser_stream_error") {
        presentation.current?.clear();
        const failure = toErrorInfo({
          message: "The browser owner refused or lost the authorized browser stream.",
          code: message.code, category: message.category, recovery: message.recovery,
          retry: message.retry, requestId: message.request_id,
        });
        const details = session?.mode === "user-attached"
          ? role === "control" ? "Couldn’t take control of the shared tab." : "The browser owner refused or lost the stream."
          : "The browser owner refused or lost the stream.";
        failureReported = true;
        void revalidateOwner("owner-refused");
        reportStreamFailure([details, failure.recovery].filter(Boolean).join(" "), failure.code ?? "browser_stream_failed", failure.requestId ?? connectionRequestID, message.reason);
        setInputSourceError("");
        setStreamError(details);
        setConnectionState("failed");
        return;
      }
      if (message.type === "tab_preview_private" && session.mode === "user-attached" && message.session_id === sessionID) {
        presentation.current?.clear();
        // A private field is an intentional pause. Discard the last page and
        // any pending tap. The next safe frame will resume the same stream.
        window.clearTimeout(timer);
        window.clearTimeout(pauseTimer.current);
        frameContextRef.current.streamGeneration += 1;
        frameQueueRef.current?.clear();
        pendingTap.current = undefined;
        pendingInput.current?.settle("Chrome paused for a private step.");
        current.width = 0;
        current.height = 0;
        setRenderedFrame(undefined);
        setPrivateStep(true);
        setPreviewPaused(true);
        return;
      }
      if (message.type === "session_access_revoked" && message.session_id === sessionID
        && Object.keys(message).every((key) => key === "type" || key === "session_id")) {
        presentation.current?.clear();
        streamRevokedRef.current = true;
        pendingInput.current?.settle("Browser access ended before input was confirmed.");
        frameContextRef.current.streamGeneration += 1;
        frameQueueRef.current?.clear();
        setRenderedFrame(undefined);
        setStreamRevoked(true);
        setInputSourceError("");
        setStreamError("");
        setConnectionState("revoked");
        return;
      }
      if (message.type === "recording_input_applied" && message.session_id === sessionID) {
        if (pendingInput.current?.id === message.input_id) pendingInput.current?.settle(undefined, message.history, message.result);
        telemetry.recordInputApplied(typeof message.input_id === "string" ? message.input_id : undefined, performance.now());
        scheduleStats();
        return;
      }
      if (message.type === "recording_input_rejected" && message.session_id === sessionID) {
        const feedback = message.code === "INPUT_SOURCE_CHANGED" ? staleSourceMessage
          : message.code === "HISTORY_UNAVAILABLE" ? "Browser history is unavailable for this page or session."
          : message.code === "TAB_INPUT_UNAVAILABLE" ? "Chrome couldn’t confirm this action. Check the shared tab before trying again."
          : undefined;
        if (!feedback) {
          const rejection = "Chrome rejected the action. Check the shared tab and try again.";
          if (pendingInput.current?.id === message.input_id) pendingInput.current?.settle(rejection);
          if (session.mode === "user-attached") setInputSourceError(rejection);
          return;
        }
        if (pendingInput.current?.id === message.input_id) pendingInput.current?.settle(feedback);
        setInputSourceError(feedback);
        return;
      }
      const frame = decodeBrowserHubSessionFrame(message, sessionID);
      if (!frame) return;
      paintFrame({ data: frame.image, mediaType: frame.mediaType, width: frame.width, height: frame.height, capturedAt: frame.capturedAt });
    });
    socket.addEventListener("close", (event) => {
      if (socketRef.current !== socket || streamRevokedRef.current) return;
      window.clearTimeout(timer);
      telemetry.markDisconnected(performance.now(), event.code);
      setStats(telemetry.snapshot());
      // A trailing close still carries telemetry, but must preserve the original failure and retry decision.
      if (failureReported) return;
      void revalidateOwner("stream-lost");
      const normalClosure = event.code === 1000 || event.code === 1001;
      if (!normalClosure || role === "control") {
        reportStreamFailure(`Browser stream closed with WebSocket code ${event.code} (request ${connectionRequestID}).`, "browser_stream_closed", connectionRequestID);
        setStreamError("The browser connection was interrupted.");
      }
      if (attemptedRecovery.current && role === "observe") {
        setStreamError("Connection interrupted. Reconnect to try again.");
      }
      setConnectionState("disconnected");
      // Recover a dropped observation or control stream automatically a bounded
      // number of times. Never switch roles or release control on a reconnect.
      if (!streamRevokedRef.current && autoReconnectAttempts.current < 2) {
        autoReconnectAttempts.current += 1;
        window.clearTimeout(autoReconnectTimer.current);
        autoReconnectTimer.current = window.setTimeout(() => {
          if (socketRef.current === socket || streamRevokedRef.current) return;
          void (onRevalidateOwner ? revalidateOwner("stream-lost") : Promise.resolve(true)).then((active) => {
            if (!active || streamRevokedRef.current) return;
            dispatchHandoff({ type: "request", operation: "reconnect" });
            setReconnectCount((count) => count + 1);
          });
        }, 350 * autoReconnectAttempts.current);
      }
    });
    socket.addEventListener("error", () => {
      if (socketRef.current !== socket || streamRevokedRef.current || failureReported) return;
      failureReported = true;
      void revalidateOwner("stream-lost");
      telemetry.markDisconnected(performance.now());
      setStats(telemetry.snapshot());
      reportStreamFailure(`Browser stream connection failed (request ${connectionRequestID}).`, "browser_stream_connection_failed", connectionRequestID);
      setStreamError("Couldn’t reach the browser stream.");
      setConnectionState("disconnected");
    });
    return () => {
      window.clearTimeout(timer);
      window.clearTimeout(pauseTimer.current);
      window.clearTimeout(autoReconnectTimer.current);
      pendingInput.current?.settle("The browser connection changed before input was confirmed.");
      frameContextRef.current.streamGeneration += 1;
      frameQueueRef.current?.clear();
      socketRef.current = undefined;
      if (socket.readyState === WebSocket.OPEN || socket.readyState === WebSocket.CONNECTING) socket.close();
    };
  }, [canObserve, reconnectCount, role, session?.mode, session?.sessionId, streamURL, controlRoleRequested, handoff, dispatchHandoff, reportStreamFailure, revalidateOwner, scheduleStats, telemetry]);

  const onInput: BrowserPaneProps["onInput"] = async (input, _order, lease, frame) => {
    // The Device Control driver applies a key press atomically when it receives key-down.
    if (input.type === "key" && input.phase === "up") return;
    if (session?.mode === "user-attached" && input.type === "key") {
      if (input.modifiers.length || !["Enter", "Escape", "Backspace", "Tab", "ArrowUp", "ArrowDown", "ArrowLeft", "ArrowRight"].includes(input.key)) {
        return;
      }
    }
    const current = currentControlRef.current;
    const socket = socketRef.current as (WebSocket & BrowserHubInputSocket) | undefined;
    const inputID = `wc-input-${++nextBrowserInputID}`;
    const encoded = current.sessionId ? encodeBrowserHubInput(current.sessionId, input, inputID, frame) : undefined;
    if (streamRevokedRef.current || !current.active || !current.sessionId || lease.receipt !== current.receipt || lease.epoch !== current.epoch || socket?.readyState !== WebSocket.OPEN || !encoded) {
      throw new Error("The owner-admitted browser stream is not ready for input.");
    }
    setInputSourceError("");
    let receipt: Promise<void> | undefined;
    // Let BrowserPane merge a burst while the driver processes the prior
    // motion. Bound the wait so a missing ack cannot strand a pointer-up.
    const motion = input.type === "wheel" || (input.type === "pointer" && input.phase === "move");
    const flush = motion ? frame?.flushMotion : undefined;
    const editing = input.type === "key" && isRepeatableBrowserKey(input.key);
    const navigation = input.type === "extension-action" || input.type === "navigate" || input.type === "history";
    const expectsReceipt = input.type === "text" || (navigation && (Boolean(frame?.inputSource) || session?.mode !== "user-attached"));
    if ((motion || editing || expectsReceipt) && !flush?.aborted) {
      receipt = new Promise((resolve, reject) => {
        const release = () => settle();
        const settle = (message?: string, history?: BrowserHistory, result?: PopupResult) => {
          flush?.removeEventListener("abort", release);
          window.clearTimeout(timer);
          pendingInput.current = undefined;
          if (message) reject(new Error(message));
          else {
            if (input.type === "extension-action" && result) input.receive(result);
            if (input.type === "history" && input.operation === "list" && history) input.receive(history);
            resolve();
          }
        };
        const timer = motion || editing
          ? window.setTimeout(() => settle(), editing ? 500 : 80)
          : window.setTimeout(() => settle(navigation
            ? (session?.mode === "user-attached" ? "Chrome did not confirm navigation. Check the shared tab before trying again." : "The browser did not confirm navigation. Check the page before trying again.")
            : "The browser did not confirm the text. Check before sending again."), textReceiptTimeoutMs);
        pendingInput.current = { id: inputID, settle };
        flush?.addEventListener("abort", release, { once: true });
      });
    }
    try {
      socket.send(encoded);
    } catch (cause) {
      if (!receipt) throw cause;
      pendingInput.current?.settle("The browser connection closed before input was sent.");
    }
    telemetry.addBytes(new TextEncoder().encode(encoded).byteLength);
    telemetry.recordInputSent(inputID, performance.now());
    scheduleStats();
    await receipt;
  };

  const ownerTerminalState = session && ["offline", "blocked", "revoked", "failed"].includes(session.state) ? session.state : undefined;
  const liveState: BrowserPaneSession["state"] = ownerTerminalState ?? (streamRevoked ? "revoked" : connectionState === "viewer" && controllerActive ? "controller" : connectionState);
  const driver = !renderedFrame || currentHandoffState.pending || currentHandoffState.lifecycle !== "ready" ? "idle" :
    liveState === "controller" ? "human" : liveState === "viewer" ? "agent" : "idle";
  useEffect(() => { onDriverChange?.(driver); }, [driver, onDriverChange]);
  const liveSession = session ? { ...session, state: liveState, controller: controllerActive, controlReceipt: controllerActive ? localControlLease.receipt : undefined, sessionEpoch: controllerActive ? localControlLease.epoch : undefined, frameSize: renderedFrame?.size, viewport: renderedFrame?.viewport, pageOrigin: renderedFrame?.pageOrigin, inputSource: renderedFrame?.inputSource, stats, frameAgeMs: stats.frameAgeMs } : undefined;
  const reconnect = () => { void lifecycleRef.current.run("reconnect", async () => {
    window.clearTimeout(autoReconnectTimer.current);
    autoReconnectAttempts.current = 0;
    if (onRevalidateOwner && (streamRevoked || controlRoleRequested)) {
      attemptedRecovery.current = false;
      await revalidateOwner(streamRevoked ? "poll" : "stream-lost");
      return;
    }
    if (refreshIdleViewer()) return; telemetry.startReconnect(performance.now()); setStats(telemetry.snapshot()); dispatchHandoff({ type: "request", operation: "reconnect" }); setStreamError(""); setConnectionState("connecting"); setReconnectCount((count)=>count+1); }); };
  const pendingTap = useRef<{ sessionId: string; reconnectCount: number; point: { x: number; y: number }; frame: BrowserInputFrame }>();
  const takeControl: NonNullable<BrowserPaneProps["onActivateSurface"]> = (point, frame) => {
    void lifecycleRef.current.run("takeover", async () => {
      if (refreshIdleViewer()) return;
      const pending = dispatchHandoff({ type: "request", operation: "takeover" });
      if (pending.pending !== "takeover") return;
      pendingTap.current = session && point && frame?.inputSource && frame.viewport
        ? { sessionId: session.sessionId, reconnectCount, point, frame } : undefined;
      setStreamError("");
      setConnectionState("connecting");
    });
  };

  useEffect(() => {
    const tap = pendingTap.current;
    if (!tap) return;
    if (tap.sessionId !== session?.sessionId || tap.reconnectCount !== reconnectCount || !controlRoleRequested ||
        liveState === "failed" || liveState === "revoked" || liveState === "disconnected") {
      pendingTap.current = undefined;
      return;
    }
    if (liveState !== "controller" || !renderedFrame) return;
    pendingTap.current = undefined;
    if (!renderedFrame.viewport || renderedFrame.inputSource !== tap.frame.inputSource ||
        renderedFrame.viewport.width !== tap.frame.viewport?.width || renderedFrame.viewport.height !== tap.frame.viewport.height) return;
    void onInput({ type: "pointer", phase: "click", button: "left", ...tap.point }, 1, localControlLease, tap.frame)
      .catch(() => setInputSourceError("The browser could not apply the first click."));
  }, [liveState, renderedFrame, controlRoleRequested, reconnectCount, session?.sessionId, localControlLease, onInput]);

  const beginHandback = () => {
    const pending = dispatchHandoff({ type: "request", operation: "handback" });
    if (pending.pending !== "handback" && pending.pending !== "close") return false;
    setStreamError(""); returnStartedRef.current = false; setConnectionState("connecting");
    return true;
  };
  const releaseControl = () => { void lifecycleRef.current.run("handback", async () => { beginHandback(); }); };
  const closePane = () => {
    if (closeAfterReturnRef.current) return;
    if (privateStep) { paneProps.onClose?.(); return; }
    if (controlRoleRequested || handbackPending || returnUnconfirmed.current) {
      closeAfterReturnRef.current = true;
      if (!handbackPending) beginHandback();
      dispatchHandoff({ type: "request", operation: "close" });
      return;
    }
    dispatchHandoff({ type: "request", operation: "close" });
    paneProps.onClose?.();
    dispatchHandoff({ type: "owner-closed", owner: "device-control.browser" });
  };
  useImperativeHandle(ref, () => ({ requestClose: closePane }));
  const turn = `${session?.sessionId ?? "none"}:${String(session?.sessionEpoch ?? 0n)}:${String(reconnectCount)}:${canObserve ? role : "closed"}`;
  return <BrowserPane {...paneProps}
    agentView={driver === "agent" && role === "observe" && canObserve ? { pane: presentation, turn } : undefined}
    session={liveSession}
    frame={<canvas key={turn} ref={canvasRef} />}
    privateStep={privateStep}
    previewPaused={previewPaused && (liveState === "viewer" || liveState === "controller")}
    loading={Boolean(session && canObserve && !renderedFrame && !privateStep)}
    error={streamError || inputSourceError || undefined}
    onClose={closePane}
    onInput={onInput}
    onTakeControl={() => { takeControl(); }}
    onActivateSurface={takeControl}
    onHandBack={releaseControl}
    onReconnect={reconnectAllowed || (streamRevoked && Boolean(onRevalidateOwner)) ? reconnect : undefined}
    onSurfaceFocusChange={(focused) => { dispatchHandoff({ type: "focus", focused }); }} />;
});
