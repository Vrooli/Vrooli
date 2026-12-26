import { AgentPresentation, type AgentView } from "./AgentPresentation";
import { useTranslation } from "react-i18next";
import { strings } from "../../consts/strings";
import { createPortal } from "react-dom";
import { BrowserNavigationSlot, ManagedBrowserNavigation, browserDestination } from "./ManagedBrowserNavigation";
import { useSurfaceZoom } from "./useSurfaceZoom";
import { useContext, cloneElement, useEffect, useRef, useState, type CanvasHTMLAttributes, type KeyboardEvent as ReactKeyboardEvent, type PointerEvent as ReactPointerEvent, type ReactElement, type ReactNode, type WheelEvent as ReactWheelEvent } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import { BrowserControlOverlay } from "./BrowserControlOverlay";
import { Keyboard, LogOut } from "lucide-react";
import { createFailureSequenceReporter, logActionFailure } from "../../lib/errors";
import { BrowserKeyboard } from "./BrowserKeyboard";
import { WorkspacePaneToolbar, WorkspaceSurfacePane } from "./WorkspaceSurface";
import { projectRemoteSurfaceState, isWorkspaceNavigationKey, workspaceSurfaceTouchAction } from "./workspaceSurfaceContract";
import { REMOTE_SURFACE_TEXT_INPUT_LIMIT, boundedClipboardText, boundedRemoteTextInput, mapSurfacePoint, OrderedLeaseInput, type BrowserSurfaceInput, type RemoteSurfaceState, type SurfaceSize, isRepeatableBrowserKey } from "./remoteSurface";
import { SurfaceStatus } from "./SurfaceStatus";

export interface BrowserPaneSession {
  sessionId: string;
  refreshHandleAt?: number;
  permissionProfile?: string;
  mode: "managed" | "installed" | "user-attached" | "remote";
  state: RemoteSurfaceState;
  controller: boolean;
  /** In-memory input-queue lease tag. Actual stream authority stays in the HttpOnly owner cookie. */
  controlReceipt?: string;
  sessionEpoch?: bigint;
  association: { source: "agent-run" | "conversation" | "workspace-target"; runId?: string; threadId?: string; verified: boolean };
  capabilities: { observe: boolean; control?: boolean; tabs?: boolean; frames?: boolean; downloads?: boolean; console?: boolean; clipboard?: boolean };
  page?: { id: string; title?: string; url?: string };
  pages?: Array<{ id: string; title?: string; url?: string; active: boolean }>;
  viewport?: SurfaceSize;
  inputSource?: string;
  pageOrigin?: string;
  frameSize?: SurfaceSize;
  frameAgeMs?: number;
  stats?: {
    frames: number;
    bytes: number;
    inputApplied?: number;
    attachToFirstFrameMs?: number;
    inputToPaintedFrameMs?: number;
    inputToPaintedFrameSamples?: number;
    inputToAckP95Ms?: number;
    inputToPaintedFrameP95Ms?: number;
    reconnectCount?: number;
    reconnectAttempts?: number;
    reconnectMs?: number;
    disconnectCode?: number;
  };
}

export interface BrowserInputFrame {
  /** A discrete event is queued. Stop pacing motion, preserving wire order. */
  flushMotion?: AbortSignal;
  viewport?: SurfaceSize;
  inputSource?: string;
  pageOrigin?: string;
}

const TAP_SLOP = 8;

function mergeMotion(previous: BrowserSurfaceInput, next: BrowserSurfaceInput): BrowserSurfaceInput | undefined {
  if (previous.type === "pointer" && previous.phase === "move" && next.type === "pointer" && next.phase === "move" &&
    previous.button === next.button && previous.modifiers?.join() === next.modifiers?.join()) return next;
  if (previous.type === "wheel" && next.type === "wheel" && previous.x === next.x && previous.y === next.y) {
    return { ...next, deltaX: previous.deltaX + next.deltaX, deltaY: previous.deltaY + next.deltaY };
  }
  return undefined;
}

export interface BrowserPaneProps {
  session?: BrowserPaneSession;
  /** Required before the owner is asked to open a session; no ad hoc session link. */
  launchAssociation?: { source: "agent-run" | "conversation"; runId?: string; threadId?: string; verified: boolean };
  /** Owner-decoded pixels render to canvas; never accept a live page/iframe as a browser surface. */
  agentView?: AgentView;
  frame?: ReactElement<CanvasHTMLAttributes<HTMLCanvasElement>, "canvas">;
  loading?: boolean;
  error?: string;
  onInput?: (input: BrowserSurfaceInput, order: number, lease: { receipt: string; epoch: bigint }, frame?: BrowserInputFrame) => Promise<void>;
  onPasteToBrowser?: (text: string, order: number, lease: { receipt: string; epoch: bigint }) => Promise<void>;
  onCopyFromBrowser?: (lease: { receipt: string; epoch: bigint }) => Promise<string>;
  onOpen?: () => void;
  /** Open an already-authorized session through Device Control; human tab consent stays with that owner. */
  onAttach?: () => void;
  onTakeControl?: () => void;
  onHandBack?: () => void;
  onReconnect?: () => void;
  embedded?: boolean;
  onClose?: () => void;
  closeLabel?: string;
  onSelectPage?: (pageId: string) => void;
  onShowDownloads?: () => void;
  onShowConsole?: () => void;
  onSurfaceFocusChange?: (focused: boolean) => void;
  headerActions?: ReactNode;
  /** Keep the observation canvas mounted while workspace navigation owns the empty state. */
  surfaceHidden?: boolean;
  controlsBeforeFrame?: boolean;
  framePending?: boolean;
  previewPaused?: boolean;
  privateStep?: boolean;
  fillWorkspace?: boolean;
  keyboardOpen?: boolean;
  onKeyboardOpenChange?: (open: boolean) => void;
  onActivateSurface?: (point?: { x: number; y: number }, frame?: BrowserInputFrame) => void;
}

/** Web Console presentation adapter. Session creation, frames and input stay with Device Control. */
export function BrowserPane({ session, launchAssociation, frame, agentView, loading = false, error, onInput, onPasteToBrowser, onCopyFromBrowser, onOpen, onAttach, onTakeControl, onHandBack, onReconnect, onClose, closeLabel = "Close session", onSelectPage, onShowDownloads, onShowConsole, onSurfaceFocusChange, headerActions, embedded = false, surfaceHidden = false, controlsBeforeFrame = false, framePending = false, previewPaused = false, privateStep = false, fillWorkspace = false, keyboardOpen, onKeyboardOpenChange, onActivateSurface }: BrowserPaneProps) {
  const { t } = useTranslation();
  const surfaceRef = useRef<HTMLDivElement>(null);
  const inputQueueRef = useRef(new OrderedLeaseInput());
  const inputFailureReporter = useRef(createFailureSequenceReporter("browser.input.send"));
  const motionBurst = useRef<AbortController>();
  const pendingBatch = useRef<{ input: BrowserSurfaceInput; context?: BrowserInputFrame; receipt: string; epoch: bigint; result?: Promise<boolean> }>();
  const heldPointerRef = useRef<{ id: number; point: { x: number; y: number }; button: "left" | "middle" | "right"; viewport: SurfaceSize; inputSource?: string }>();
  const atomicGesture = useRef<{
    id: number; x: number; y: number; scrolling: boolean; anchor: { x: number; y: number };
    button?: "left" | "right"; viewport: SurfaceSize; source?: string;
  }>();
  const activationGesture = useRef<{ id: number; x: number; y: number; viewport: SurfaceSize; inputSource?: string; frameSize: SurfaceSize }>();
  const pressedKeysRef = useRef(new Set<string>());
  const sessionRef = useRef<BrowserPaneSession>();
  const lastMoveAtRef = useRef(0);
  const [inputError, setInputError] = useState("");
  const [clipboardStatus, setClipboardStatus] = useState("");
  const [textComposerOpen, setTextComposerOpen] = useState(false);
  const composerSource = useRef<string>();
  sessionRef.current = session;
  useEffect(() => { inputFailureReporter.current.reset(); }, [session?.sessionId]);
  const context = session?.association ?? launchAssociation;
  const associationValid = Boolean(context?.verified && (context.source === "conversation" ? context.threadId : true));
  const authorizationValid = associationValid && Boolean(session?.capabilities.observe);
  const state: RemoteSurfaceState = session && !authorizationValid || !session && !associationValid ? "blocked" : session?.state ?? (loading ? "connecting" : "ready");
  const paneState = projectRemoteSurfaceState(state, authorizationValid || !session && associationValid);
  const controller = authorizationValid && session?.capabilities.control === true && session.controller && Boolean(session.controlReceipt) && (session.sessionEpoch ?? 0n) > 0n && state === "controller";
  const canInteractWithFrame = !surfaceHidden && !previewPaused && !framePending && Boolean(session?.viewport && session.frameSize && session.capabilities.frames);
  const canSendInput = canInteractWithFrame && controller && Boolean(onInput);
  // Address and history commands bind to the document, not pixel geometry.
  const managedAgentBrowser = session?.mode === "managed" && session.association.source === "agent-run";
  const pageReady = Boolean(!surfaceHidden && !previewPaused && !framePending && session?.capabilities.frames && onInput &&
    (managedAgentBrowser || (session?.mode === "user-attached" && session.inputSource && session.frameSize)));
  const canNavigate = pageReady && controller;
  const canClaimPage = pageReady && authorizationValid && session?.capabilities.control && state === "viewer";
  const canActivate = canInteractWithFrame && authorizationValid && session?.capabilities.control === true && session.state === "viewer" && !controller && Boolean(onActivateSurface && frame);
  const showKeyboard = !surfaceHidden && !previewPaused && controller && Boolean(onInput) && (keyboardOpen ?? textComposerOpen);
  const associationLabel = context?.source === "agent-run"
    ? context.runId ? `Verified agent run ${context.runId}` : "Verified run attachment"
    : context?.source === "workspace-target" ? "Workspace browser" : `Conversation ${context?.threadId || "unverified"}`;
  const summary = session
    ? `Browser session · ${session.mode} · ${associationLabel}${context?.threadId ? ` · Thread ${context.threadId}` : ""}${session.page?.url ? ` · ${session.page.url}` : ""}`
    : associationValid ? `${associationLabel} · Open through the owning browser session broker.` : "Select a verified agent run or Web Console conversation before opening a browser session.";
  const stats = session?.stats
    ? `Frames ${session.stats.frames} · payload bytes this viewer ${session.stats.bytes}${session.stats.inputApplied === undefined ? "" : ` · inputs applied ${session.stats.inputApplied}`}${session.stats.attachToFirstFrameMs === undefined ? "" : ` · attach to first frame ${session.stats.attachToFirstFrameMs} ms`}${session.stats.inputToAckP95Ms === undefined ? "" : ` · input confirmation p95 ${session.stats.inputToAckP95Ms} ms`}${session.stats.inputToPaintedFrameP95Ms === undefined ? "" : ` · next paint p95 ${session.stats.inputToPaintedFrameP95Ms} ms`}${session.stats.inputToPaintedFrameMs === undefined ? "" : ` · input to next painted frame ${session.stats.inputToPaintedFrameMs} ms (${session.stats.inputToPaintedFrameSamples ?? 0} samples)`}${session.frameAgeMs === undefined ? "" : ` · frame age ${session.frameAgeMs} ms`}${session.stats.disconnectCode === undefined ? "" : ` · last WebSocket close code ${session.stats.disconnectCode}`}${session.stats.reconnectAttempts ? ` · reconnects ${session.stats.reconnectCount ?? 0}/${session.stats.reconnectAttempts} attempts${session.stats.reconnectMs === undefined ? "" : `, last ${session.stats.reconnectMs} ms`}` : ""}`
    : undefined;
  const frameSize = session?.frameSize ?? session?.viewport;
  const frameAspectRatio = frameSize && frameSize.width > 0 && frameSize.height > 0
    ? `${frameSize.width} / ${frameSize.height}`
    : "16 / 9";

  useEffect(() => {
    pendingBatch.current = undefined;
    setInputError("");
    inputQueueRef.current.updateLease(session?.controlReceipt && session.sessionEpoch
      ? { id: session.controlReceipt, epoch: session.sessionEpoch, controller }
      : undefined);
    if (!controller) {
      pressedKeysRef.current.clear();
      heldPointerRef.current = undefined;
      atomicGesture.current = undefined;
      setTextComposerOpen(false);
    }
  }, [controller, session?.controlReceipt, session?.sessionEpoch]);

  useEffect(() => {
    if (!canActivate) activationGesture.current = undefined;
  }, [canActivate]);

  useEffect(() => {
    if (keyboardOpen && (surfaceHidden || !controller)) onKeyboardOpenChange?.(false);
  }, [controller, keyboardOpen, onKeyboardOpenChange, surfaceHidden]);

  // Bind a draft to the input source displayed when the keyboard was opened.
  useEffect(() => {
    if (showKeyboard) composerSource.current = sessionRef.current?.inputSource;
  }, [showKeyboard, session?.sessionId, session?.sessionEpoch, session?.controlReceipt]);

  useEffect(() => {
    if (!previewPaused) return;
    pressedKeysRef.current.clear();
    atomicGesture.current = undefined;
    activationGesture.current = undefined;
  }, [previewPaused]);

  const sendBrowserInput = (input: BrowserSurfaceInput, frame?: BrowserInputFrame) => {
    const sessionId = session?.sessionId;
    const receipt = session?.controlReceipt;
    const epoch = session?.sessionEpoch;
    const release = input.type === "key" ? input.phase === "up" : input.type === "pointer" && input.phase === "up";
    const allowed = input.type === "navigate" || input.type === "history" ? canNavigate :
      input.type === "text" || release ? controller : canSendInput;
    if (previewPaused || !allowed || !receipt || !epoch || !onInput) return Promise.resolve(false);
    const context: BrowserInputFrame | undefined = frame?.viewport || frame?.inputSource ? { viewport: frame.viewport, inputSource: frame.inputSource } : undefined;
    // Shared Chrome applies each key atomically. Batch only unsent characters
    // behind a pending acknowledgement, within one lease and document.
    const sharedChrome = session.mode === "user-attached";
    if (sharedChrome && input.type === "key") {
      if (input.phase === "up") return Promise.resolve(true);
      if (input.key.length === 1 && input.modifiers.every(key => key === "Shift")) {
        input = { type: "text", text: input.key };
      }
    }
    const batchText = sharedChrome && input.type === "text" && Boolean(context?.inputSource);
    const previous = pendingBatch.current;
    if (previous?.result && previous.receipt === receipt && previous.epoch === epoch &&
      previous.context?.inputSource === context?.inputSource &&
      previous.context?.viewport?.width === context?.viewport?.width &&
      previous.context?.viewport?.height === context?.viewport?.height) {
      if (batchText && previous.input.type === "text" && input.type === "text") {
        const text = previous.input.text + input.text;
        if (new TextEncoder().encode(text).length <= REMOTE_SURFACE_TEXT_INPUT_LIMIT) {
          previous.input = { type: "text", text };
          return previous.result;
        }
      }
      const merged = mergeMotion(previous.input, input);
      if (merged) {
        previous.input = merged;
        return previous.result;
      }
    }
    const motion = input.type === "wheel" || (input.type === "pointer" && input.phase === "move");
    if (!motion) {
      motionBurst.current?.abort();
      motionBurst.current = undefined;
    } else if (context?.inputSource) {
      motionBurst.current ??= new AbortController();
      context.flushMotion = motionBurst.current.signal;
    }
    const entry = { input, context, receipt, epoch, result: undefined as Promise<boolean> | undefined };
    pendingBatch.current = motion || batchText ? entry : undefined;
    const detach = () => { if (pendingBatch.current === entry) pendingBatch.current = undefined; };
    entry.result = inputQueueRef.current.enqueue({ id: receipt, epoch, controller }, (order) => {
      detach();
      return context ? onInput(entry.input, order, { receipt, epoch }, context) : onInput(entry.input, order, { receipt, epoch });
    }, release)
      .then((accepted) => {
        if (accepted) {
          inputFailureReporter.current.reset();
          if (batchText) setInputError("");
        } else setInputError("Browser input was discarded because the control grant changed or the bounded queue is full.");
        return accepted;
      })
      .catch((cause: unknown) => {
        inputFailureReporter.current.report(cause, sessionId ? { session_id: sessionId } : {});
        setInputError(cause instanceof Error ? cause.message : "Browser input was rejected.");
        return false;
      })
      .finally(detach);
    return entry.result;
  };

  const pressToolbarKey = async (key: string, modifiers: string[]) => {
    const source = { inputSource: session?.inputSource };
    setInputError("");
    const [pressed] = await Promise.all([
      sendBrowserInput({ type: "key", phase: "down", key, modifiers }, source),
      sendBrowserInput({ type: "key", phase: "up", key, modifiers }, source),
    ]);
    return pressed;
  };

  const enterText = (value: string, modifiers: string[]) => {
    if (composerSource.current !== session?.inputSource) {
      composerSource.current = session?.inputSource;
      setInputError("The active browser tab changed. Check the visible tab before sending again.");
      return;
    }
    try {
      setInputError("");
      if (modifiers.length) return pressToolbarKey(value, modifiers);
      return sendBrowserInput({ type: "text", text: boundedRemoteTextInput(value) }, { inputSource: composerSource.current });
    } catch (cause) {
      setInputError(cause instanceof Error ? cause.message : "Text input is too large.");
      return;
    }
  };

  // Some embedded browsers do not expose the Clipboard API.
  const clipboard = controller && session.capabilities.clipboard ? navigator.clipboard : undefined;
  const clipboardLease = () => session?.controlReceipt && session.sessionEpoch && controller
    ? { id: session.controlReceipt, epoch: session.sessionEpoch, controller, receipt: session.controlReceipt }
    : undefined;

  const pasteToBrowser = async () => {
    const lease = clipboardLease();
    if (!lease || !onPasteToBrowser || !clipboard?.readText) return;
    try {
      const text = boundedClipboardText(await clipboard.readText());
      pendingBatch.current = undefined;
      const accepted = await inputQueueRef.current.enqueue(lease, (order) => onPasteToBrowser(text, order, { receipt: lease.receipt, epoch: lease.epoch }));
      if (!accepted) throw new Error("Clipboard transfer was discarded because the controller grant changed.");
      setClipboardStatus("Text sent to browser.");
    } catch (cause) {
      logActionFailure("browser.clipboard.paste", cause, session?.sessionId ? { session_id: session.sessionId } : {});
      setClipboardStatus(cause instanceof Error ? cause.message : "Browser clipboard transfer failed.");
    }
  };

  const copyFromBrowser = async () => {
    const lease = clipboardLease();
    if (!lease || !onCopyFromBrowser || !clipboard?.writeText) return;
    try {
      const text = boundedClipboardText(await onCopyFromBrowser({ receipt: lease.receipt, epoch: lease.epoch }));
      const current = sessionRef.current;
      if (!current || current.controlReceipt !== lease.receipt || current.sessionEpoch !== lease.epoch || !current.controller) {
        throw new Error("Browser clipboard transfer was discarded because the controller grant changed.");
      }
      await clipboard.writeText(text);
      setClipboardStatus("Text copied from browser.");
    } catch (cause) {
      logActionFailure("browser.clipboard.copy", cause, session?.sessionId ? { session_id: session.sessionId } : {});
      setClipboardStatus(cause instanceof Error ? cause.message : "Browser clipboard transfer failed.");
    }
  };

  const pointerAction = (phase: "move" | "down" | "up", event: ReactPointerEvent<HTMLDivElement>) => {
    event.preventDefault();
    event.stopPropagation();
    const heldPointer = heldPointerRef.current;
    if (!canSendInput || !session?.viewport || !session.frameSize) {
      if (phase === "up" && heldPointer?.id === event.pointerId) {
        heldPointerRef.current = undefined;
        sendBrowserInput({ type: "pointer", phase, button: heldPointer.button, ...heldPointer.point }, heldPointer);
      }
      return;
    }
    if (phase === "move" && heldPointer && heldPointer.id !== event.pointerId) return;
    if (phase === "move" && Date.now() - lastMoveAtRef.current < 33) return;
    if (phase === "up" && heldPointer?.id !== event.pointerId) return;
    const rect = surfaceRef.current?.getBoundingClientRect();
    const point = rect && mapSurfacePoint(event.clientX, event.clientY, rect, session.frameSize, session.viewport, phase === "up");
    if (!point) return;
    const button = phase !== "down" && heldPointer ? heldPointer.button : event.button === 2 ? "right" : event.button === 1 ? "middle" : "left";
    if (phase === "down") {
      event.currentTarget.focus({ preventScroll: true });
      heldPointerRef.current = { id: event.pointerId, point, button, viewport: session.viewport, inputSource: session.inputSource };
      if (typeof event.currentTarget.setPointerCapture === "function") event.currentTarget.setPointerCapture(event.pointerId);
    }
    const currentViewport = session.viewport;
    const frameChanged = session.association.source === "agent-run" && heldPointer
      && (heldPointer.inputSource !== session.inputSource || heldPointer.viewport.width !== currentViewport.width || heldPointer.viewport.height !== currentViewport.height);
    if (phase === "move" && frameChanged) return;
    if (phase === "move" && heldPointer) heldPointerRef.current = { ...heldPointer, point };
    if (phase === "up") heldPointerRef.current = undefined;
    if (phase === "move") lastMoveAtRef.current = Date.now();
    const modifiers = [event.shiftKey && "Shift", event.altKey && "Alt", event.ctrlKey && "Control", event.metaKey && "Meta"].filter((value): value is string => Boolean(value));
    const changedRelease = phase === "up" && frameChanged;
    const inputPoint = changedRelease ? heldPointer.point : point;
    const inputFrame = changedRelease ? heldPointer : { viewport: currentViewport, inputSource: session.inputSource };
    sendBrowserInput({ type: "pointer", phase, button, ...inputPoint, modifiers }, inputFrame);
  };

  const atomicAction = (phase: "move" | "down" | "up" | "cancel", event: ReactPointerEvent<HTMLDivElement>) => {
    event.preventDefault();
    event.stopPropagation();
    const gesture = atomicGesture.current;
    if (!canSendInput || !session?.viewport || !session.frameSize || phase === "cancel") {
      if (!gesture || gesture.id === event.pointerId) atomicGesture.current = undefined;
      return;
    }
    const mouse = event.pointerType !== "touch";
    if (mouse && phase === "move") {
      if (!gesture && !event.buttons && !event.ctrlKey && !event.metaKey && !event.shiftKey && !event.altKey)
        pointerAction("move", event);
      return;
    }
    if (phase === "down") {
      if (gesture || (mouse && (event.button !== 0 && event.button !== 2 || event.ctrlKey || event.altKey || event.metaKey || event.shiftKey))) return;
      // Keep wheel targeting stable through a swipe so pending deltas merge
      // even when the finger drifts or changes direction.
      const anchor = mapSurfacePoint(event.clientX, event.clientY, event.currentTarget.getBoundingClientRect(), session.frameSize, session.viewport);
      if (!anchor) return;
      event.currentTarget.focus({ preventScroll: true });
      atomicGesture.current = {
        id: event.pointerId, x: event.clientX, y: event.clientY, scrolling: false, anchor,
        button: mouse ? (event.button === 2 ? "right" : "left") : undefined,
        viewport: session.viewport, source: session.inputSource,
      };
      event.currentTarget.setPointerCapture?.(event.pointerId);
      return;
    }
    if (gesture?.id !== event.pointerId) return;
    if (phase === "up") atomicGesture.current = undefined;
    if (gesture.source !== session.inputSource || gesture.viewport.width !== session.viewport.width || gesture.viewport.height !== session.viewport.height) {
      atomicGesture.current = undefined;
      return;
    }
    const deltaX = gesture.x - event.clientX;
    const deltaY = gesture.y - event.clientY;
    if (phase === "move" && !gesture.scrolling && Math.hypot(deltaX, deltaY) < TAP_SLOP) return;
    if (phase === "move" && Date.now() - lastMoveAtRef.current < 33) return;
    const rect = surfaceRef.current?.getBoundingClientRect();
    const point = rect && mapSurfacePoint(event.clientX, event.clientY, rect, session.frameSize, session.viewport, phase === "move");
    if (!point) return;
    const inputFrame = { viewport: session.viewport, inputSource: session.inputSource };
    if (gesture.button) {
      // A shared tab never receives a held button across frames or leases.
      if (Math.hypot(deltaX, deltaY) < 4) {
        sendBrowserInput({ type: "pointer", phase: "click", button: gesture.button, ...point }, inputFrame);
      } else if (gesture.button === "left" && (point.x !== gesture.anchor.x || point.y !== gesture.anchor.y)) {
        sendBrowserInput({ type: "pointer", phase: "drag", button: "left", ...gesture.anchor, x2: point.x, y2: point.y }, inputFrame);
      }
    } else if (phase === "move" || gesture.scrolling || Math.hypot(deltaX, deltaY) >= TAP_SLOP) {
      if (deltaX || deltaY) {
        sendBrowserInput({ type: "wheel", ...gesture.anchor, deltaX, deltaY }, inputFrame);
        lastMoveAtRef.current = Date.now();
      }
      gesture.x = event.clientX;
      gesture.y = event.clientY;
      gesture.scrolling = true;
    } else if (session.association.source === "workspace-target" || session.mode === "user-attached") {
      sendBrowserInput({ type: "pointer", phase: "click", button: "left", ...point }, inputFrame);
    } else {
      sendBrowserInput({ type: "pointer", phase: "down", button: "left", ...point }, inputFrame);
      sendBrowserInput({ type: "pointer", phase: "up", button: "left", ...point }, inputFrame);
    }
  };

  const activatePointer = (phase: "move" | "down" | "up" | "cancel", event: ReactPointerEvent<HTMLDivElement>) => {
    if (!canActivate || !session?.viewport || !session.frameSize) return;
    const gesture = activationGesture.current;
    if (phase === "down") {
      if (event.isPrimary === false) {
        if (event.pointerType === "touch") activationGesture.current = undefined;
        return;
      }
      if (event.button !== 0 || gesture) return;
      const bounds = event.currentTarget.getBoundingClientRect();
      if (!mapSurfacePoint(event.clientX, event.clientY, bounds, session.frameSize, session.viewport)) return;
      activationGesture.current = { id: event.pointerId, x: event.clientX, y: event.clientY, viewport: session.viewport, frameSize: session.frameSize, inputSource: session.inputSource };
      return;
    }
    if (!gesture || gesture.id !== event.pointerId) return;
    const moved = Math.hypot(gesture.x - event.clientX, gesture.y - event.clientY) >= TAP_SLOP;
    if (phase === "move" && !moved) return;
    activationGesture.current = undefined;
    if (phase !== "up" || moved || gesture.inputSource !== session.inputSource ||
        gesture.viewport.width !== session.viewport.width || gesture.viewport.height !== session.viewport.height ||
        gesture.frameSize.width !== session.frameSize.width || gesture.frameSize.height !== session.frameSize.height) return;
    const point = mapSurfacePoint(event.clientX, event.clientY, event.currentTarget.getBoundingClientRect(), session.frameSize, session.viewport);
    if (!point) return;
    event.currentTarget.focus({ preventScroll: true });
    onActivateSurface?.(point, { viewport: session.viewport, inputSource: session.inputSource });
  };

  const surfacePointer = (phase: "move" | "down" | "up" | "cancel", event: ReactPointerEvent<HTMLDivElement>) => {
    if (canActivate) activatePointer(phase, event);
    else if (session?.mode === "user-attached" || event.pointerType === "touch") atomicAction(phase, event);
    else pointerAction(phase === "cancel" ? "up" : phase, event);
  };

  const keyboardAction = (phase: "down" | "up", event: ReactKeyboardEvent<HTMLDivElement>) => {
    // Keep an escape path from the remote keyboard target so keyboard users
    // can continue to the pane controls and leave the surface.
    if (isWorkspaceNavigationKey(event)) return;
    if (canActivate) {
      if (event.key === "Enter" || event.key === " ") {
        event.preventDefault();
        event.stopPropagation();
        if (phase === "down" && !event.repeat) onActivateSurface?.();
      }
      return;
    }
    event.preventDefault();
    event.stopPropagation();
    if (!canSendInput) return;
    if (phase === "down") {
      const held = pressedKeysRef.current.has(event.key);
      const repeatable = isRepeatableBrowserKey(event.key);
      // Skip ticks under backpressure. A release must never leave a trail of queued deletes.
      if (event.repeat ? !held || !repeatable || inputQueueRef.current.busy : held) return;
    }
    const modifiers = [event.shiftKey && "Shift", event.altKey && "Alt", event.ctrlKey && "Control", event.metaKey && "Meta"].filter((value): value is string => Boolean(value));
    if (phase === "down") pressedKeysRef.current.add(event.key);
    else pressedKeysRef.current.delete(event.key);
    sendBrowserInput({ type: "key", phase, key: event.key, modifiers }, { inputSource: session?.inputSource });
  };

  const releaseHeldInput = () => {
    activationGesture.current = undefined;
    atomicGesture.current = undefined;
    if (canSendInput) {
      for (const key of pressedKeysRef.current) sendBrowserInput({ type: "key", phase: "up", key, modifiers: [] });
    }
    const heldPointer = heldPointerRef.current;
    if (heldPointer) sendBrowserInput({ type: "pointer", phase: "up", button: heldPointer.button, ...heldPointer.point }, heldPointer);
    pressedKeysRef.current.clear();
    heldPointerRef.current = undefined;
  };

  const zoom = useSurfaceZoom(!surfaceHidden && session?.capabilities.frames && frame ? session?.sessionId : undefined, releaseHeldInput);
  const wheelAction = (event: ReactWheelEvent<HTMLDivElement>) => {
    if (!canSendInput || !session?.viewport || !session.frameSize) return;
    event.preventDefault();
    event.stopPropagation();
    const rect = surfaceRef.current?.getBoundingClientRect();
    const point = rect && mapSurfacePoint(event.clientX, event.clientY, rect, session.frameSize, session.viewport);
    if (point) {
      const multiplier = event.deltaMode === 1 ? 16 : event.deltaMode === 2 ? session.viewport.height : 1;
      sendBrowserInput({ type: "wheel", ...point, deltaX: event.deltaX * multiplier, deltaY: event.deltaY * multiplier }, { viewport: session.viewport, inputSource: session.inputSource });
    }
  };

  const typingLabel = showKeyboard ? "Hide typing controls" : "Type text";
  const toggleTyping = () => setTextComposerOpen((open) => !open);
  const ownKeyboardToggle = !surfaceHidden && !privateStep && controller && onInput && keyboardOpen === undefined;
  const floatingRelease = fillWorkspace && !surfaceHidden && !privateStep && controller && onHandBack;
  const canRelease = !floatingRelease && !privateStep && controller && (!fillWorkspace || onHandBack);
  const showClaimButton = !privateStep && (!fillWorkspace || session?.association.source === "agent-run") && (!embedded || onTakeControl) && authorizationValid && session?.capabilities.control && !controller && session.state === "viewer";
  // One centered status replaces the old stack of alert + revoked paragraph +
  // loading overlay. Input-only failures stay a compact notice over a live frame.
  const terminalStatus = state === "revoked" || state === "failed" || state === "blocked" || (state === "disconnected" && Boolean(error));
  const statusPanel = terminalStatus ? {
    kind: state === "revoked" ? "revoked" as const : state === "blocked" ? "blocked" as const : "error" as const,
    title: state === "revoked" ? "Stream ended" : state === "blocked" ? "Browser unavailable" : "Browser unavailable",
    description: state === "revoked" ? "The browser owner revoked this stream."
      : state === "blocked" ? (!associationValid ? "This browser session is not associated with a verified agent run or conversation thread." : "This browser session does not grant observation.")
        : error || "The live browser connection was interrupted.",
  } : undefined;
  const inlineError = terminalStatus ? "" : (error || inputError);
  const controls = session &&
      <WorkspacePaneToolbar label="Browser session controls" state={paneState} nowrap={controlsBeforeFrame}>
        {headerActions}
        {ownKeyboardToggle && <IconButton type="button" size="sm" surface="ghost" aria-label={typingLabel} title={typingLabel} aria-expanded={showKeyboard} onClick={toggleTyping}><Keyboard aria-hidden="true" /></IconButton>}
        {session.capabilities.clipboard && <>
          <Button type="button" variant="secondary" size="md" onClick={() => { void pasteToBrowser(); }} disabled={previewPaused || !controller || !onPasteToBrowser || !clipboard?.readText}>Send text</Button>
          <Button type="button" variant="secondary" size="md" onClick={() => { void copyFromBrowser(); }} disabled={!controller || !onCopyFromBrowser || !clipboard?.writeText}>Copy text</Button>
        </>}
        {showClaimButton && <Button type="button" variant="secondary" size="md" onClick={onTakeControl} disabled={previewPaused || !onTakeControl}>{t(strings.workspaceTargetCommand.takeControl)}</Button>}
        {canRelease && (controlsBeforeFrame && !surfaceHidden
          ? <IconButton type="button" size="sm" surface="ghost" aria-label={t(strings.workspaceTargetCommand.releaseControl)} title={t(strings.workspaceTargetCommand.releaseControl)} onClick={onHandBack} disabled={!onHandBack} className="ms-auto"><LogOut aria-hidden="true" /></IconButton>
          : <Button type="button" variant="secondary" size="md" onClick={onHandBack} disabled={!onHandBack}>{t(strings.workspaceTargetCommand.releaseControl)}</Button>)}
        {session.capabilities.downloads && <Button type="button" variant="secondary" size="md" onClick={onShowDownloads} disabled={!onShowDownloads}>Downloads</Button>}
        {session.capabilities.console && <Button type="button" variant="secondary" size="md" onClick={onShowConsole} disabled={!onShowConsole}>Console</Button>}
        {!embedded && !statusPanel && <Button type="button" variant="secondary" size="md" onClick={onClose} disabled={!onClose}>{closeLabel}</Button>}
      </WorkspacePaneToolbar>;

  const useFooter = embedded && fillWorkspace && !controlsBeforeFrame && Boolean(stats);
  return <WorkspaceSurfacePane footerActions={useFooter ? controls : undefined} label="Browser session" title="Browser" owner="device-control.browser" canControl={Boolean(session?.capabilities.control)} onFocusChange={onSurfaceFocusChange} state={paneState} summary={embedded ? undefined : summary} compact={embedded} showHeader={!embedded} stats={stats} className={fillWorkspace && !surfaceHidden ? "h-full min-h-0" : undefined}>
    {inlineError && <p role="alert" className="rounded border border-rose-400/30 bg-rose-400/10 p-2 text-xs text-rose-100">{inlineError}</p>}
    {state === "ready" && !session && associationValid && <div className="flex flex-1 flex-wrap items-center justify-center gap-2"><Button type="button" onClick={onOpen} disabled={!onOpen}>Open browser session</Button><Button type="button" variant="secondary" onClick={onAttach} disabled={!onAttach}>Attach an approved browser session</Button></div>}
    {session && <>
      {session.capabilities.tabs && session.pages && session.pages.length > 0 && <nav aria-label="Browser tabs" className="flex gap-1 overflow-x-auto">{session.pages.map((page) => <Button key={page.id} type="button" variant={page.active ? "primary" : "secondary"} size="md" shape="square" aria-current={page.active ? "page" : undefined} onClick={() => onSelectPage?.(page.id)} className="min-h-11 max-w-56 truncate">{page.title || page.url || page.id}</Button>)}</nav>}
      {!embedded && <p className="text-xs text-app-muted">Allowed: {[
        session.capabilities.observe && "observe",
        session.capabilities.control && "control",
        session.capabilities.tabs && "tabs",
        session.capabilities.frames && "frames",
        session.capabilities.downloads && "downloads",
        session.capabilities.console && "console",
        session.capabilities.clipboard && "clipboard",
      ].filter(Boolean).join(" · ") || "none"}{session.permissionProfile ? ` · permission profile ${session.permissionProfile}` : ""}</p>}
      {controlsBeforeFrame && controls}
      {(session.mode === "user-attached" || managedAgentBrowser) && !surfaceHidden && !privateStep && authorizationValid && (
        <SharedTabAddress key={session.sessionId} origin={session.pageOrigin} source={session.inputSource} managed={managedAgentBrowser}
          state={state} enabled={canNavigate} activate={canClaimPage ? onTakeControl : undefined}
          send={input => {
            setInputError("");
            return sendBrowserInput(input, session.inputSource ? { inputSource: session.inputSource } : undefined);
          }} />
      )}
      <div {...zoom.handlers} hidden={surfaceHidden} className={surfaceHidden ? undefined : "relative flex min-h-0 flex-1 flex-col overflow-hidden"}>
      {!privateStep && zoom.controls}
      <div ref={surfaceRef} hidden={surfaceHidden} role="group" aria-label="Live browser surface"
        aria-description={canActivate ? "Press Enter to control the browser." : undefined}
        aria-disabled={!canSendInput && !canActivate} tabIndex={canSendInput || canActivate ? 0 : -1}
        onBlur={releaseHeldInput}
        onContextMenu={event => { if (canSendInput) event.preventDefault(); }}
        onPointerLeave={() => { activationGesture.current = undefined; }}
        onClickCapture={(event) => { event.preventDefault(); event.stopPropagation(); }}
        onPointerMoveCapture={(event) => surfacePointer("move", event)}
        onPointerDownCapture={(event) => surfacePointer("down", event)}
        onPointerUpCapture={(event) => surfacePointer("up", event)}
        onPointerCancelCapture={(event) => surfacePointer("cancel", event)}
        onKeyDownCapture={(event) => keyboardAction("down", event)}
        onKeyUpCapture={(event) => keyboardAction("up", event)} onWheel={wheelAction}
        style={{ transform: zoom.transform, touchAction: workspaceSurfaceTouchAction(canSendInput), ...(fillWorkspace ? {} : { aspectRatio: frameAspectRatio, maxHeight: embedded ? "70dvh" : "70vh" }) }}
        className={`relative min-w-0 w-full flex-1 overflow-hidden bg-black ${fillWorkspace ? "min-h-0 outline-none focus-visible:outline focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-wc-accent" : "min-h-48 rounded border border-app-border"}${canSendInput ? "" : canActivate ? " cursor-pointer" : " pointer-events-none"}`}>
      {session.capabilities.frames ? frame ? cloneElement(frame, {
        role: frame.props.role ?? "img",
        "aria-label": frame.props["aria-label"] ?? "Live browser frame",
        className: ["block h-full w-full", frame.props.className].filter(Boolean).join(" "),
        style: { display: "block", width: "100%", height: "100%", objectFit: "contain", ...frame.props.style },
      }) : !statusPanel && !loading && !framePending ? <div className="flex min-h-48 items-center justify-center p-4 text-center text-sm text-white">{state === "connecting" ? "Waiting for the browser owner’s first frame…" : "The browser owner has not provided a live frame."}</div> : null : <div className="flex min-h-48 items-center justify-center p-4 text-center text-sm text-white">This permission profile does not allow frame viewing.</div>}
        {agentView && authorizationValid && !surfaceHidden && !privateStep && !previewPaused && !framePending && !loading &&
          !controller && session.state === "viewer" && session.capabilities.frames && session.capabilities.observe &&
          session.frameSize && frame && <AgentPresentation source={agentView} frame={session.frameSize}
            viewport={session.viewport ?? session.frameSize} />}
        {!statusPanel && loading && !framePending && session.capabilities.frames && !surfaceHidden &&
          <SurfaceStatus kind="loading" title="Connecting…" description="Waiting for the first browser frame…"
            className="absolute inset-0 z-10 bg-wc-surface-base" />}
        {framePending && !statusPanel && <div role="status" className="absolute inset-0 grid place-items-center bg-wc-surface-base p-4 text-center text-sm text-wc-text-secondary">Loading the live page…</div>}
        {canActivate && !fillWorkspace && <p aria-hidden="true" className="pointer-events-none absolute inset-x-0 bottom-3 mx-auto w-fit rounded bg-black/75 px-2.5 py-1 text-xs text-white">
          <span className="[@media(pointer:coarse)]:hidden">Click screen to control</span>
          <span className="hidden [@media(pointer:coarse)]:inline">Tap screen to control</span>
        </p>}
      </div>
      {statusPanel && !surfaceHidden && <SurfaceStatus kind={statusPanel.kind} title={statusPanel.title} description={statusPanel.description}
        className="absolute inset-0 z-20 bg-wc-surface-base"
        actions={<>
          {onReconnect && <Button type="button" variant="primary" size="md" onClick={onReconnect}>Reconnect</Button>}
          {onClose && <Button type="button" variant={onReconnect ? "secondary" : "primary"} size="md" onClick={onClose}>{closeLabel}</Button>}
        </>} />}
      {privateStep ? <div role="status" className="absolute inset-0 grid place-content-center gap-2 bg-wc-surface-raised p-6 text-center">
        <strong>{t(strings.browserAccess.privateTitle)}</strong>
        <p className="mx-auto max-w-xs text-sm text-wc-text-secondary">
          {t(controller ? strings.browserAccess.privateControl : strings.browserAccess.privatePreview)}
        </p>
      </div> : previewPaused && <div role="status" className="pointer-events-none absolute inset-x-0 bottom-3 mx-auto w-fit rounded bg-black/85 px-3 py-1 text-xs text-white">Chrome preview paused · Retrying…</div>}
      {floatingRelease && <BrowserControlOverlay onRelease={floatingRelease} />}
      </div>
      {!controlsBeforeFrame && !useFooter && controls}
      {showKeyboard && <BrowserKeyboard key={`${session.sessionId}:${String(session.sessionEpoch)}:${session.controlReceipt ?? ""}`}
        directKeys={canSendInput} onSend={enterText} onKey={(key, modifiers, repeating) => {
          if (!repeating || !inputQueueRef.current.busy) void pressToolbarKey(key, modifiers);
        }}
        onInvalidShortcut={() => setInputError("Enter a single key for this shortcut.")} />}
      {clipboardStatus && <p role="status" aria-live="polite" className="text-xs text-app-muted">{clipboardStatus}</p>}
      {!controller && !embedded && <p className="text-xs text-app-muted">Observer mode: browser input is unavailable until this verified session holds the controller lease.</p>}
      {!fillWorkspace && !surfaceHidden && !previewPaused && controller && !canSendInput && <p className="text-xs text-app-muted">Direct screen input is unavailable.{onInput ? " Use Type text to write into the focused page." : ""}</p>}
    </>}
  </WorkspaceSurfacePane>;
}

type PageCommand = Extract<BrowserSurfaceInput, { type: "navigate" | "history" }>;

function SharedTabAddress({ origin, source, managed, state, enabled, activate, send }: {
  origin?: string;
  source?: string;
  managed?: boolean;
  state: RemoteSurfaceState;
  enabled: boolean;
  activate?: () => void;
  send: (input: PageCommand) => Promise<boolean>;
}) {
  const slot = useContext(BrowserNavigationSlot);
  const [draft, setDraft] = useState<string>();
  const [opening, setOpening] = useState(false);
  const [error, setError] = useState("");
  const pending = useRef<{ input: PageCommand; source: string }>();
  const destination = browserDestination(draft ?? "");
  const differentSite = destination && origin && new URL(destination).origin !== origin;
  const ready = managed || Boolean(source);
  const execute = async (input: PageCommand) => {
    if (await send(input)) setDraft(undefined);
    setOpening(false);
  };
  const request = (input: PageCommand) => {
    if (!ready || opening || (!enabled && !activate)) return;
    setError("");
    setOpening(true);
    if (enabled) void execute(input);
    else {
      pending.current = { input, source: source ?? "" };
      activate?.();
    }
  };
  // Keep the edit mounted across the viewer → controller socket change.
  useEffect(() => {
    const queued = pending.current;
    if (!queued) return;
    if (enabled && ready) {
      pending.current = undefined;
      if (queued.source === (source ?? "")) { void execute(queued.input); return; }
    } else if (["viewer", "connecting", "controller"].includes(state)) return;
    pending.current = undefined;
    setError("The tab changed. Check the page and try again.");
    setOpening(false);
  });
  useEffect(() => {
    if (!opening || !pending.current) return;
    const timer = window.setTimeout(() => {
      if (!pending.current) return;
      pending.current = undefined;
      setOpening(false);
      setError("Couldn’t take control. Try again.");
    }, 10000);
    return () => window.clearTimeout(timer);
  }, [opening]);
  const navigation = <ManagedBrowserNavigation start={false} value={draft ?? origin ?? ""} edited={draft !== undefined}
    readOnly={(!enabled && !activate) || !ready || opening} busy={opening} opening={opening}
    onReset={() => { setDraft(undefined); setError(""); }}
    history={operation => request({ type: "history", operation })}
    onChange={value => { setError(""); setDraft(value); }} onNavigate={url => request({ type: "navigate", url })} />;
  const message = error || (draft && !destination ? "Enter a valid HTTP or HTTPS address."
    : differentSite ? "To stay connected, enable “Keep sharing across sites” when sharing in Chrome." : "");
  // The host owns the browser address bar. It provides a header slot and this
  // portals the shared-tab navigation into it, so the pane never renders a
  // second, non-functional address bar over the live stream. Hosts that give the
  // pane no slot (the managed pane renders its own navigation) get none here.
  if (!slot) return null;
  return <>
    {createPortal(navigation, slot)}
    {message && <p className="px-3 py-1 text-xs text-wc-text-secondary" role="status">{message}</p>}
  </>;
}
