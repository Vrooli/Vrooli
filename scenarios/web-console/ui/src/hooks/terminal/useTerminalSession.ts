import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { Terminal } from "@xterm/xterm";
import { buildSessionWsUrl } from "../../api/sessions";
import { refreshConversationSession } from "../../hooks/useConversationSession";
import { isMouseTrackingSequence } from "../../lib/terminalKeys";
import { createScrollController } from "../../lib/terminalScroll";
import { createPredictionOverlay, type PredictionOverlay } from "../../lib/predictionOverlay";
import { applyModifiers } from "../../consts/toolbar-keys";
import { useWorkspaceStore, type TerminalPaneStatus } from "../../stores/useWorkspaceStore";
import {
  createInputGate,
  type GateResult,
  type InputIntent,
  type TerminalInputGate,
} from "../../components/terminal/inputGate";
import { getTerminalDebugProbe } from "../../components/terminal/debug";
import { deviceIdentity } from "../../lib/deviceIdentity";
import { logActionFailure } from "../../lib/errors";
import type { TerminalMessage } from "../../types/terminal";
import { initialTerminalProtocolStateFor, reduceTerminalMessage, type FollowerMode } from "../../lib/terminalProtocol";
import { surfaceToWire, surfacesEqual, type LeaderSurface } from "../../lib/leaderSurface";
import {
  useTerminalTransport,
  type SocketFactory,
} from "./useTerminalTransport";
import {
  useStdinStream,
  type InputSettledListener,
  type InputSettlementCallback,
  type PendingInputEntry,
} from "./useStdinStream";

const MAX_OUTPUT_PROBE_CHARS = 12000;
const TERMINAL_WRITE_BATCH_CHARS = 64 * 1024;
const MAX_PENDING_OUTPUT_CHARS = 1024 * 1024;
const TERMINAL_DEBUG_ENABLED = (() => {
  const env = (import.meta as unknown as { env?: Record<string, string | undefined> }).env;
  return env?.VITE_WC_TERMINAL_DEBUG === "1" || env?.VITE_WC_TERMINAL_DEBUG === "true";
})();

/** Maps known WS error messages to user-facing recovery hints. */
const WS_ERROR_RECOVERY: Record<string, string> = {
  "Invalid message format": "A malformed message was sent. This is usually harmless.",
  "Terminal process is not accepting input":
    "The terminal process has stopped. Close this pane and open a new terminal.",
  session_not_ready:
    "The terminal session did not confirm readiness in time. Reconnect or reopen this pane.",
};

export function appendOutputProbe(sessionId: string, data: string): void {
	if (typeof document !== "undefined" && data.includes("desktop-terminal-fixture")) {
		document.title = `${document.title.replace(/\s+— terminal_output=desktop-terminal-fixture$/, "")} — terminal_output=desktop-terminal-fixture`;
	}
	if (!TERMINAL_DEBUG_ENABLED || typeof window === "undefined" || !data) return;
  const probeWindow = window as Window & {
    __wc_terminal_output?: Record<string, string>;
  };
  const probe = probeWindow.__wc_terminal_output ?? {};
  const previous = probe[sessionId] ?? "";
  const next = (previous + data).slice(-MAX_OUTPUT_PROBE_CHARS);
  probe[sessionId] = next;
  probeWindow.__wc_terminal_output = probe;
}

/**
 * stripTerminalResponses removes terminal-generated replies from input
 * payloads before they reach the PTY. xterm.js emits these in reply to
 * queries that appear in PTY output — including queries replayed from the
 * snapshot, where the original querying program is long gone. Leaving them
 * in the input stream spams the current shell with garbage. Queries that
 * TUI programs (Claude Code, vim, etc.) legitimately need answered are
 * handled server-side in session.readLoop instead (see
 * api/ansi_responder.go).
 */
// eslint-disable-next-line no-control-regex -- intentionally matches CSI ESC byte
const RE_TERMINAL_RESPONSE = /\x1b\[[\x30-\x3f]*[\x20-\x2f]*[cnRypY]/g;
// eslint-disable-next-line no-control-regex -- intentionally matches OSC framing
const RE_OSC_COLOR_REPLY = /\x1b\][^\x07\x1b]*?rgb:[^\x07\x1b]*(?:\x07|\x1b\\)/g;
export function stripTerminalResponses(s: string): string {
  if (s.indexOf("\x1b") === -1) return s;
  return s.replace(RE_TERMINAL_RESPONSE, "").replace(RE_OSC_COLOR_REPLY, "");
}

export interface UseTerminalSessionOptions {
  sessionId: string;
  terminal: Terminal | null;
  onExit?: (sessionId: string) => void;
  onReady?: () => void;
  onStatus?: (status: TerminalPaneStatus | null) => void;
  predictionContainer?: HTMLElement | null;
  createSocket?: SocketFactory;
	onFollowerModeChange?: (mode: FollowerMode) => void;
	/**
	 * Called when a back-scroll reached a backend that has no history to reveal
	 * (a full-screen app like a Codex pane, which keeps no tmux scrollback).
	 * The gesture did nothing, so the pane surfaces a hint instead of failing
	 * silently. Not latched: a later scroll over real history still works.
	 */
	onScrollNoHistory?: () => void;
}

export type { TerminalPaneStatus } from "../../stores/useWorkspaceStore";

export interface UseTerminalSessionResult {
  /** Single-path input entry used by every UI source. */
  submitInput: (data: string, intent: Exclude<InputIntent, "control">) => GateResult;
  /** Send best-effort synthetic terminal bytes outside the reliable lane. */
  sendControl: (data: string) => boolean;
  /** Set tmux mouse capture for this persistent pane; null means unsupported. */
  setMouseMode: (enabled: boolean) => boolean;
  mouseMode: boolean | null;
  scrollBy: (lines: number, source: "touch" | "wheel" | "programmatic") => void;
  /**
   * Cancel a stranded backend copy-mode and return the pane to the live
   * program without delivering a keystroke. Idempotent and best-effort: safe
   * to call on a live pane. This is the recovery path for a pane a scroll
   * gesture parked in copy-mode where typing can no longer reach the shell
   * (a follower with no lease, or a wedged mobile gesture layer).
   */
  returnToLive: () => boolean;
  /**
   * True once a back-scroll has been acknowledged and the pane has not since
   * returned to live (via a keystroke or returnToLive). Drives the visible
   * "Jump to live" recovery control.
   */
  scrolledBack: boolean;
  gate: TerminalInputGate;
  sendResize: (cols: number, rows: number) => void;
	getServerSize: () => { cols: number; rows: number } | null;
	serverSize: { cols: number; rows: number } | null;
	isFollower: boolean;
	followerMode: FollowerMode;
	leaderDevice: string;
	/** Leader-declared device family, used to frame a follower's view. */
	leaderClass: string;
	/** The leader's virtual keyboard covers part of its viewport. */
	leaderKbOpen: boolean;
	/**
	 * How the leader's window composes its terminal with the chrome around it,
	 * or `null` when no leader has declared a surface.
	 */
	leaderSurface: LeaderSurface | null;
	viewerCount: number;
	takeLease: () => void;
	/** Declare this client's virtual-keyboard state to the session. */
	setKeyboardOpen: (open: boolean) => void;
	/** Declare how this client's window composes its terminal to the session. */
	setSurface: (surface: LeaderSurface | null) => void;
  subscribeInputSettled: (cb: InputSettledListener) => () => void;
  awaitOffset: (offset: number, cb: InputSettlementCallback) => () => void;
  subscribePendingInput: (cb: () => void) => () => void;
  getPendingInputSnapshot: () => readonly PendingInputEntry[];
  discardPendingInput: (index: number) => void;
  discardAllPendingInput: () => void;
  flushPendingInputNow: () => void;
  /**
   * Sends a conversation_event_ack frame (client→server playback telemetry)
   * over this pane's terminal WebSocket. Conversation events themselves now
   * arrive via the global SSE channel, but acks stay on the per-pane WS since
   * playback only happens on the mounted/active pane.
   */
  sendConversationAck: (
    eventId: string,
    source: string,
    stage: string,
    message?: string,
    backend?: string,
  ) => void;
}

/**
 * useTerminalSession is the protocol orchestrator for a single
 * terminal pane. It composes:
 *   - useTerminalTransport (WebSocket lifecycle)
 *   - useStdinStream      (cumulative-offset queue and reconnect replay)
 *   - TerminalInputGate   (single-path input decision layer)
 *
 * Wire flow on every WS open (fresh OR reconnect):
 *   1. terminal.reset()
 *   2. write every {type:"stdout"} frame directly to xterm
 *      (these are the snapshot, encoding screen + alt-buffer + scrollback)
 *   3. on {type:"history_end"} flip to live mode
 *   4. write every subsequent {type:"stdout"} as live PTY output
 *
 * The xterm instance is a pure renderer; the server's emulator is the
 * source of truth.
 *
 * [REQ:P0-002b] WebSocket I/O Streaming
 * [REQ:P0-004b] api-base WebSocket Integration
 */
export function useTerminalSession({
  sessionId,
  terminal,
  onExit,
  onReady,
  onStatus,
  predictionContainer,
  createSocket,
	onFollowerModeChange,
	onScrollNoHistory,
}: UseTerminalSessionOptions): UseTerminalSessionResult {
  const sessionReadyRef = useRef(false);
  const sessionEndedRef = useRef(false);
  const wsGenAtReadyRef = useRef(0);
  // True from terminal.reset() until history_end. While true, local-echo
  // stays disabled so the snapshot's alt-buffer markers / TUI paint render
  // cleanly.
  const inSnapshotRef = useRef(true);
	const outputCursorRef = useRef(0);
	const identityRef = useRef<ReturnType<typeof deviceIdentity> | null>(null);
	if (identityRef.current === null) identityRef.current = deviceIdentity();
	const identity = identityRef.current;
	const protocolStateRef = useRef(initialTerminalProtocolStateFor(identity.id));
  const predictionOverlayRef = useRef<PredictionOverlay | null>(null);
	const predictionSentAtRef = useRef(new Map<number, number>());
	const predictionLatencyEmaRef = useRef(0);
	const echoStateRef = useRef({ known: false, enabled: false, inAltBuffer: false, cursorAtLineEnd: false });
	// Latched when the backend answers a scroll frame with `unsupported`, so
	// the client stops asking a backend that owns no history of its own.
	const serverScrollUnsupportedRef = useRef(false);
	const serverSizeRef = useRef<{ cols: number; rows: number } | null>(null);
	const pendingResizeRef = useRef<{ cols: number; rows: number } | null>(null);
	const outputQueueRef = useRef<string[]>([]);
	const outputQueueCharsRef = useRef(0);
	// Advancing a head index avoids repeated Array.shift() while draining many
	// small frames in one bounded write.
	const outputQueueHeadRef = useRef(0);
	const outputFlushRafRef = useRef<number | null>(null);
	const outputWriteInFlightRef = useRef(false);
	const outputEpochRef = useRef(0);
	const resyncRequestedRef = useRef(false);
	const historyReadyRef = useRef(false);
	// This is deliberately separate from serverSizeRef. A follower renders the
	// leader's grid, but must retain its own most recently declared grid so an
	// explicit Take over can resize the PTY for the device that requested it.
	const declaredSizeRef = useRef<{ cols: number; rows: number } | null>(null);
	const leaseRequestInFlightRef = useRef(false);
  const [serverSize, setServerSize] = useState<{ cols: number; rows: number } | null>(null);
	const [mouseMode, setMouseMode] = useState<boolean | null>(null);
	// True while the pane is parked in backend copy-mode (scrolled back). Set
	// when a back-scroll is acknowledged, cleared when a keystroke lands or the
	// pane is explicitly returned to live. Drives the recovery pill.
	const [scrolledBack, setScrolledBack] = useState(false);
	const [leaseState, setLeaseState] = useState(() => protocolStateRef.current);

  const onExitRef = useRef(onExit);
  const onReadyRef = useRef(onReady);
  const onScrollNoHistoryRef = useRef(onScrollNoHistory);
  onExitRef.current = onExit;
  onReadyRef.current = onReady;
  onScrollNoHistoryRef.current = onScrollNoHistory;

  const wsUrl = useMemo(
    () => buildSessionWsUrl(sessionId, typeof window === "undefined" ? undefined : identity),
    [sessionId, identity],
  );

  // Transport is constructed first; the stdin stream and session layer
  // consult transport.currentGen() and transport.sendJson().
  const transportRef = useRef<ReturnType<typeof useTerminalTransport> | null>(
    null,
  );
	const clearOutputQueue = useCallback(() => {
	  outputQueueRef.current = [];
	  outputQueueHeadRef.current = 0;
	  outputQueueCharsRef.current = 0;
	  outputWriteInFlightRef.current = false;
	  outputEpochRef.current += 1;
	  if (outputFlushRafRef.current !== null) {
		if (typeof cancelAnimationFrame === "function") cancelAnimationFrame(outputFlushRafRef.current);
		else clearTimeout(outputFlushRafRef.current);
	  }
	  outputFlushRafRef.current = null;
	}, []);

  const isSessionReady = useCallback(() => sessionReadyRef.current, []);
  const sendFrame = useCallback(
    (msg: TerminalMessage): boolean => transportRef.current?.sendReliableJson(msg) ?? false,
    [],
  );

  const stdin = useStdinStream({
    sendFrame,
    isSessionReady,
    onUnreconcilable: useCallback((offset: number) => {
      onStatus?.({
        kind: "input-desynced",
        detail: `Reliable input is out of sync at byte ${String(offset)}. Reconnect or reopen this pane to recover.`,
      });
    }, [onStatus]),
  });

  const gate: TerminalInputGate = useRef(
    createInputGate({
      transport: {
        send: stdin.send,
        enqueue: stdin.enqueue,
      },
    }),
  ).current;

  // Hold the terminal in a ref so transport callbacks always see the latest
  // instance.
  const terminalRef = useRef<Terminal | null>(terminal);
  terminalRef.current = terminal;

  const onTransportOpen = useCallback((wasReconnect: boolean, _gen: number) => {
    sessionEndedRef.current = false;
    sessionReadyRef.current = false;
	historyReadyRef.current = false;
	clearOutputQueue();
	resyncRequestedRef.current = false;
	if (wasReconnect) outputCursorRef.current = 0;
		echoStateRef.current = { known: false, enabled: false, inAltBuffer: false, cursorAtLineEnd: false };
		serverScrollUnsupportedRef.current = false;
    stdin.resetForNewConnection(outputCursorRef.current);
	    inSnapshotRef.current = true;

    const t = terminalRef.current;
	if (t && !wasReconnect) {
      // Wipe xterm.js buffers BEFORE the snapshot streams in. Two calls
      // are necessary because:
      //   - reset() is a soft reset (DECSTR) — clears modes/charsets but
      //     in xterm.js v5+ does not wipe scrollback or buffer cells.
      //   - clear() empties the buffer, including scrollback. Without
      //     this, scrollback content from before a WS reconnect or API
      //     restart layers underneath the new snapshot, producing the
      //     "scroll up shows last page repeated" symptom.
		// The reconnect snapshot is authoritative; discard any output whose
		// pending animation frame was suspended while the page was backgrounded.
		t.reset();
      t.clear();
		predictionOverlayRef.current?.clear();
		predictionSentAtRef.current.clear();
		predictionLatencyEmaRef.current = 0;
	}
	if (t) {
		declaredSizeRef.current = { cols: t.cols, rows: t.rows };
		pendingResizeRef.current = declaredSizeRef.current;
		transportRef.current?.sendJson({ type: "resize", cols: t.cols, rows: t.rows });
	}
	if (t && wasReconnect) {
	  predictionOverlayRef.current?.clear();
	  predictionSentAtRef.current.clear();
	  if (onStatus) onStatus({ kind: "reconnected" });
	}
    if (wasReconnect) {
      void refreshConversationSession(sessionId);
    }
    onReadyRef.current?.();
  }, [clearOutputQueue, onStatus, sessionId, stdin]);

	const flushOutputQueue = useCallback(() => {
	  outputFlushRafRef.current = null;
	  const t = terminalRef.current;
	  if (!t || outputQueueHeadRef.current === outputQueueRef.current.length) return;
	  let remaining = TERMINAL_WRITE_BATCH_CHARS;
	  const batch: string[] = [];
	  while (remaining > 0 && outputQueueHeadRef.current < outputQueueRef.current.length) {
	    const head = outputQueueHeadRef.current;
	    const first = outputQueueRef.current[head];
	    if (first === undefined) break;
	    let take = Math.min(remaining, first.length);
	    // Keep UTF-16 surrogate pairs intact when splitting a large WS frame.
	    if (take < first.length) {
	      const before = first.charCodeAt(take - 1);
	      const after = first.charCodeAt(take);
	      if (before >= 0xd800 && before <= 0xdbff && after >= 0xdc00 && after <= 0xdfff) take -= 1;
	    }
	    if (take === 0) break;
	    batch.push(first.slice(0, take));
	    remaining -= take;
	    if (take === first.length) outputQueueHeadRef.current += 1;
	    else outputQueueRef.current[head] = first.slice(take);
	  }
	  const output = batch.join("");
	  // xterm parses asynchronously; count its in-flight batch against the
	  // backlog limit and wait for it before submitting another batch.
	  outputWriteInFlightRef.current = true;
	  const epoch = outputEpochRef.current;
	  if (outputQueueHeadRef.current === outputQueueRef.current.length) {
	    outputQueueRef.current = [];
	    outputQueueHeadRef.current = 0;
	  } else if (outputQueueHeadRef.current > 1024 && outputQueueHeadRef.current * 2 >= outputQueueRef.current.length) {
	    outputQueueRef.current = outputQueueRef.current.slice(outputQueueHeadRef.current);
	    outputQueueHeadRef.current = 0;
	  }
	  t.write(output, () => {
	    // A reset, reconnect, or unmount invalidates old stream callbacks.
	    if (epoch !== outputEpochRef.current) return;
	    outputQueueCharsRef.current -= output.length;
	    outputWriteInFlightRef.current = false;
	    if (outputQueueHeadRef.current === outputQueueRef.current.length) return;
	    if (typeof requestAnimationFrame === "function") {
	      outputFlushRafRef.current = requestAnimationFrame(flushOutputQueue);
	    } else {
	      outputFlushRafRef.current = Number(setTimeout(flushOutputQueue, 0));
	    }
	  });
	}, []);

	const enqueueOutput = useCallback((data: string) => {
	  if (outputQueueCharsRef.current + data.length > MAX_PENDING_OUTPUT_CHARS) {
		// A suspended/throttled animation frame can otherwise let PTY output
		// consume unbounded memory. Reconnect from cursor zero so the server's
		// authoritative screen snapshot replaces the discarded backlog.
		clearOutputQueue();
		outputCursorRef.current = 0;
		if (!resyncRequestedRef.current) {
		  resyncRequestedRef.current = true;
		  transportRef.current?.reconnect();
		}
		return;
	  }
	  outputQueueRef.current.push(data);
	  outputQueueCharsRef.current += data.length;
	  if (outputFlushRafRef.current !== null || outputWriteInFlightRef.current) return;
	  if (typeof requestAnimationFrame === "function") {
		outputFlushRafRef.current = requestAnimationFrame(flushOutputQueue);
	  } else {
		outputFlushRafRef.current = Number(setTimeout(flushOutputQueue, 0));
	  }
	}, [clearOutputQueue, flushOutputQueue]);

  const onTransportClose = useCallback(() => {
    sessionReadyRef.current = false;
    stdin.handleClose();
    predictionOverlayRef.current?.clear();
	predictionSentAtRef.current.clear();
    if (sessionEndedRef.current) return;
    onStatus?.({ kind: "disconnected" });
  }, [onStatus, stdin]);

  const transport = useTerminalTransport({
    url: wsUrl,
    sessionId,
    createSocket,
    onOpen: onTransportOpen,
    onClose: onTransportClose,
    shouldReconnect: () => !sessionEndedRef.current,
  });
  transportRef.current = transport;

  const sendControl = useCallback(
    (data: string): boolean => transport.sendJson({ type: "control", data }),
    [transport],
  );

  const requestMouseMode = useCallback(
    (enabled: boolean): boolean => transport.sendJson({ type: "mouse_mode", data: enabled ? "on" : "off" }),
    [transport],
  );

  // Ask the backend to scroll its own history. Used only for panes where
  // neither the client nor the program can scroll: a tmux client holds xterm
  // in the alternate buffer, so the pane's tmux history is the only scrollback
  // that exists. Best-effort like `control`: never acknowledged, never replayed.
  const sendScroll = useCallback(
    (lines: number): boolean => {
      if (serverScrollUnsupportedRef.current) return false;
      return transport.sendJson({ type: "scroll", lines });
    },
    [transport],
  );

  const sendScrollRef = useRef(sendScroll);
  sendScrollRef.current = sendScroll;

  // Cancel a stranded copy-mode on the backend pane. Best-effort like
  // `scroll`/`control`: it carries no offset and is never replayed. Idempotent
  // server-side, so it is always safe to send regardless of the pane's state.
  const returnToLive = useCallback(
    (): boolean => transport.sendJson({ type: "return_to_live" }),
    [transport],
  );

  const scrollControllerRef = useRef<ReturnType<typeof createScrollController> | null>(null);
  if (scrollControllerRef.current === null) {
    scrollControllerRef.current = createScrollController(() => terminalRef.current, sendControl, {
      getSensitivity: (source) => {
        const state = useWorkspaceStore.getState();
        return source === "touch" ? state.touchScrollSensitivity : state.wheelScrollSensitivity;
      },
      sendScroll: (lines) => sendScrollRef.current(lines),
      // A tmux scroll is synchronous on the server's WebSocket input loop.
      // Keep only one in flight so a long wheel gesture cannot queue work
      // ahead of keyboard, resize, and heartbeat messages.
      maxUnacknowledgedFrames: 1,
      maxFramesPerSecond: 30,
      maxPendingLines: 512,
      onAcknowledgementTimeout: () => logActionFailure("terminal.scroll.acknowledgement", {
        message: "Terminal scroll acknowledgements stalled",
        code: "dependency_timeout",
        category: "dependency",
      }),
    });
  }
  const scrollController = scrollControllerRef.current;

  const requestLease = useCallback((explicit = false) => {
		if (!explicit && leaseRequestInFlightRef.current) return;
		// Frames on one WebSocket are ordered. Refresh our declaration first so
		// AcquireLease applies this device's grid even when it has only ever
		// rendered as a follower.
		const declared = declaredSizeRef.current;
		if (declared) transport.sendJson({ type: "resize", cols: declared.cols, rows: declared.rows });
    const sent = transport.sendJson({ type: "take_lease" });
		// Do not leave a follower stuck waiting when the tap happened during a
		// mobile reconnect and there was no open socket to carry the request.
		leaseRequestInFlightRef.current = sent;
  }, [transport]);

  // The visible Take over control is an explicit operator action. It must be
  // retryable even when a preceding automatic input request is awaiting a
  // server response (for example after a mobile reconnect).
  const takeLease = useCallback(() => { requestLease(true); }, [requestLease]);

  // Presentational only: followers draw the leader's keyboard and window
  // composition rather than inferring them. The two facts travel together on
  // one `device_state` frame, because the wire cannot otherwise tell "keyboard
  // closed" from "this frame only carried a surface", and a surface update
  // would silently clear an open keyboard.
  const keyboardOpenRef = useRef(false);
  const leaderSurfaceRef = useRef<LeaderSurface | null>(null);
  const publishPresentation = useCallback(() => {
    transport.sendJson({
      type: "device_state",
      kbOpen: keyboardOpenRef.current,
      ...(leaderSurfaceRef.current ? { surface: surfaceToWire(leaderSurfaceRef.current) } : {}),
    });
  }, [transport]);
  const setKeyboardOpen = useCallback((open: boolean) => {
    if (keyboardOpenRef.current === open) return;
    keyboardOpenRef.current = open;
    publishPresentation();
  }, [publishPresentation]);
  const setSurface = useCallback((surface: LeaderSurface | null) => {
    if (surfacesEqual(leaderSurfaceRef.current, surface)) return;
    leaderSurfaceRef.current = surface;
    publishPresentation();
  }, [publishPresentation]);

  const submitInput = useCallback(
    (data: string, intent: Exclude<InputIntent, "control">): GateResult => {
      if (!leaseState.holdsLease) requestLease();
      return gate.submit(data, intent);
    },
    [gate, leaseState.holdsLease, requestLease],
  );

  const sendConversationAck = useCallback(
    (
      eventId: string,
      source: string,
      stage: string,
      message?: string,
      backend?: string,
    ) => {
      if (!eventId || !source) return;
      transport.sendJson({
        type: "conversation_event_ack",
        eventId,
        source,
        stage,
        backend,
        data: message,
      });
    },
    [transport],
  );

  // Incoming message handler. Installed as a transport subscriber.
  useEffect(() => {
    const unsubscribe = transport.subscribe((msg) => {
	  const nextProtocol = reduceTerminalMessage(protocolStateRef.current, msg);
	  protocolStateRef.current = nextProtocol;
	  setLeaseState((previous) => {
	      if (previous.holdsLease === nextProtocol.holdsLease && previous.leaderDevice === nextProtocol.leaderDevice && previous.leaderClass === nextProtocol.leaderClass && previous.leaderKbOpen === nextProtocol.leaderKbOpen && surfacesEqual(previous.leaderSurface, nextProtocol.leaderSurface) && previous.viewerCount === nextProtocol.viewerCount && previous.followerMode === nextProtocol.followerMode && previous.leaderDeviceId === nextProtocol.leaderDeviceId) return previous;
      return nextProtocol;
	  });
	  useWorkspaceStore.getState().setViewerCount(sessionId, nextProtocol.viewerCount);
	  onFollowerModeChange?.(nextProtocol.followerMode);
      switch (msg.type) {
        case "session_ready": {
          sessionReadyRef.current = true;
          wsGenAtReadyRef.current = msg.gen ?? transport.currentGen();
			setMouseMode(msg.mouse_mode_known ? msg.mouse_mode === true : null);
          stdin.reconcile(msg.accepted_through ?? 0);
          predictionOverlayRef.current?.retireThrough(msg.accepted_through ?? 0);
          stdin.replay();
          stdin.flush();
		  const pending = pendingResizeRef.current;
		  if (pending) transport.sendJson({ type: "resize", cols: pending.cols, rows: pending.rows });
          // A fresh socket carries no presentation state. Re-publish what this
          // client last declared so a reconnect does not leave the server with
          // the previous connection's keyboard or surface.
          publishPresentation();
          break;
        }
        case "stdin_ack": {
          const acceptedThrough = msg.accepted_through ?? 0;
          const now = performance.now();
          for (const [offset, sentAt] of predictionSentAtRef.current) {
            if (offset <= acceptedThrough) {
              const sample = Math.max(0, now - sentAt);
              predictionLatencyEmaRef.current = predictionLatencyEmaRef.current === 0
                ? sample
                : predictionLatencyEmaRef.current * 0.75 + sample * 0.25;
              predictionSentAtRef.current.delete(offset);
            }
          }
          stdin.acknowledge(msg.accepted_through ?? 0, msg.ok === true, msg.reason);
          // A keystroke that lands runs exitModeIfAny on the backend before
          // delivery, so the pane is live again — retire the recovery pill.
          if (msg.ok === true) setScrolledBack(false);
		  if (msg.ok) {
			const active = terminalRef.current?.buffer.active;
			predictionOverlayRef.current?.retireThrough(
			  acceptedThrough,
			  active && typeof active.cursorX === "number" && typeof active.cursorY === "number"
				? { col: active.cursorX, row: active.cursorY }
				: undefined,
			);
		  } else {
			predictionOverlayRef.current?.clear();
		  }
          break;
        }
		case "echo_state": {
			const previous = echoStateRef.current;
			echoStateRef.current = {
				known: msg.echo_known === true,
				enabled: msg.echo_enabled === true,
				inAltBuffer: msg.in_alt_buffer === true,
				cursorAtLineEnd: msg.cursor_at_line_end === true,
			};
			if (
				previous.known !== echoStateRef.current.known ||
				previous.enabled !== echoStateRef.current.enabled ||
				previous.inAltBuffer !== echoStateRef.current.inAltBuffer ||
				previous.cursorAtLineEnd !== echoStateRef.current.cursorAtLineEnd
			) {
				predictionOverlayRef.current?.clear();
				predictionSentAtRef.current.clear();
			}
			break;
		}
		case "mouse_mode": {
			if (msg.data === "on" || msg.data === "off") setMouseMode(msg.data === "on");
			else if (msg.data === "unsupported") setMouseMode(null);
			break;
		}
		case "scroll": {
			// A backend with no history of its own can never satisfy a scroll
			// frame. Latch that once instead of re-sending on every gesture:
			// each failed frame would otherwise occupy the acknowledgement
			// gate until the watchdog cleared it.
			if (msg.data === "unsupported") {
				serverScrollUnsupportedRef.current = true;
				scrollController.notifyScroll();
			} else if (msg.data === "empty") {
				// The pane had no history above the viewport (a fresh shell).
				// The gesture did nothing, so surface a hint — but do not latch:
				// a shell with real history still scrolls. Release the
				// acknowledgement gate either way.
				scrollController.notifyScroll();
				onScrollNoHistoryRef.current?.();
			} else if (msg.data === "forwarded") {
				// The pane is a full-screen agent (a Codex/Claude/OpenCode TUI):
				// tmux holds no transcript, so the gesture was forwarded to the
				// program, which scrolled its own view. The terminal did move —
				// release the gate and point once at the full transcript in
				// Messages, where the complete history lives.
				scrollController.notifyScroll();
				onScrollNoHistoryRef.current?.();
			} else if (msg.ok === true) {
				scrollController.notifyScroll();
				// A back-scroll just landed: the pane is now parked in backend
				// copy-mode. Surface the recovery pill. Forward scrolls and
				// non-negative acks leave the flag alone — returning to live is
				// owned by a keystroke landing or an explicit returnToLive.
				if (typeof msg.lines === "number" && msg.lines < 0) setScrolledBack(true);
			}
			break;
		}
		case "return_to_live": {
			// The pane was cancelled out of copy-mode (or was never in it).
			// Either way it is live now, so retire the recovery pill.
			if (msg.ok === true) setScrolledBack(false);
			break;
		}
        case "stdout": {
          if (!msg.data) break;
          const t = terminalRef.current;
          if (!t) break;
          if (inSnapshotRef.current) {
            // Snapshot bytes from the server — write verbatim. xterm
            // applies the encoded \x1bc reset, scrollback rows, and any
            // \x1b[?1049h alt-buffer enter so its state matches the
            // server's emulator state at subscribe time.
			enqueueOutput(msg.data);
          } else {
            appendOutputProbe(sessionId, msg.data);
			enqueueOutput(msg.data);
          }
		  if (typeof msg.output_cursor === "number") outputCursorRef.current = msg.output_cursor;
		  const pending = pendingResizeRef.current;
		  if (pending && sessionReadyRef.current) transport.sendJson({ type: "resize", cols: pending.cols, rows: pending.rows });
          scrollController.notifyOutput();
          break;
        }
        case "history_end": {
          inSnapshotRef.current = false;
		  historyReadyRef.current = true;
		  if (typeof msg.output_cursor === "number") outputCursorRef.current = msg.output_cursor;
          break;
        }
        case "resync": {
          const t = terminalRef.current;
          if (t) {
			clearOutputQueue();
            t.reset();
            t.clear();
          }
          predictionOverlayRef.current?.clear();
		  predictionSentAtRef.current.clear();
          inSnapshotRef.current = true;
          onStatus?.({ kind: "resynced" });
          break;
        }
        case "snapshot_notice": {
          onStatus?.({ kind: "resynced", detail: msg.data ?? "Scrollback was truncated for replay" });
          break;
        }
        case "exit": {
          sessionEndedRef.current = true;
          inSnapshotRef.current = false;
          const code = msg.code ?? 0;
          onStatus?.({
            kind: "session-ended",
            detail: code === 0 ? "Session ended" : `Session ended with exit code ${String(code)}`,
          });
          onExitRef.current?.(sessionId);
          break;
        }
        case "error": {
          const hint = WS_ERROR_RECOVERY[msg.data ?? ""] ?? "";
          onStatus?.({ kind: "error", detail: hint || msg.data || "Terminal error" });
          break;
        }
        case "sync_warning": {
          // Coalescing is an internal recovery signal. It is deliberately
          // not written into the emulator/xterm stream; a resync frame owns
          // recovery and pane chrome will own operator-facing status.
          break;
        }
		case "size_info": {
			if (!msg.cols || !msg.rows) break;
			serverSizeRef.current = { cols: msg.cols, rows: msg.rows };
			const pendingResize = pendingResizeRef.current;
			if (pendingResize && pendingResize.cols === msg.cols && pendingResize.rows === msg.rows) {
			  pendingResizeRef.current = null;
			}
			setServerSize(serverSizeRef.current);
			if (msg.holdsLease !== undefined && (msg.holdsLease || !leaseRequestInFlightRef.current)) leaseRequestInFlightRef.current = false;
			const t = terminalRef.current;
			if (t && (t.cols !== msg.cols || t.rows !== msg.rows)) t.resize(msg.cols, msg.rows);
			break;
		}
		case "presence": {
			if (msg.holdsLease === true || !leaseRequestInFlightRef.current) leaseRequestInFlightRef.current = false;
			break;
		}
		default:
			// Ignore forward-compatible message types without affecting the
			// terminal stream or reporting a spurious error.
			break;
      }
    });
    return unsubscribe;
  }, [clearOutputQueue, enqueueOutput, onFollowerModeChange, onStatus, publishPresentation, scrollController, sessionId, stdin, transport]);

  useEffect(() => {
    if (!terminal || !predictionContainer) return;
    const overlay = createPredictionOverlay(terminal, predictionContainer);
    predictionOverlayRef.current = overlay;
    return () => {
      if (predictionOverlayRef.current === overlay) predictionOverlayRef.current = null;
      overlay.dispose();
    };
  }, [predictionContainer, terminal]);

  // xterm.onData → gate.submit (single path). Prediction is rendered as a
  // non-mutating overlay elsewhere; xterm remains the server-state renderer.
  useEffect(() => {
    if (!terminal) return;
    const disposable = terminal.onData((rawData) => {
	  if (isMouseTrackingSequence(rawData)) {
	    sendControl(rawData);
	    return;
	  }
      const mods = useWorkspaceStore.getState().modifiers;
      const hasModifier = mods.ctrl || mods.alt || mods.shift;
      let data = stripTerminalResponses(rawData);
      if (data.length === 0) return;
      if (hasModifier) {
        const { data: modified } = applyModifiers(data, mods);
        data = modified;
        useWorkspaceStore.getState().clearModifiers();
      }
	  const result = submitInput(data, "typing");
      const currentTerminal = terminalRef.current;
      if (
        result.status === "sent" &&
        data.length === 1 &&
        data >= " " &&
        data !== "\x7f" &&
		  !echoStateRef.current.inAltBuffer &&
			echoStateRef.current.known &&
			echoStateRef.current.enabled &&
			echoStateRef.current.cursorAtLineEnd
      ) {
        if (!currentTerminal) return;
        const active = currentTerminal.buffer.active;
		predictionSentAtRef.current.set(result.offset, performance.now());
		const threshold = useWorkspaceStore.getState().predictionLatencyThresholdMs;
		predictionOverlayRef.current?.add(
		  data,
		  active.cursorX,
		  active.cursorY,
		  result.offset,
		  predictionLatencyEmaRef.current > threshold,
		);
      }
    });
    return () => {
      disposable.dispose();
    };
	}, [terminal, sendControl, submitInput]);

  // Cleanup on unmount.
  useEffect(() => {
    return () => {
      clearOutputQueue();
      gate.dispose();
      stdin.dispose();
      getTerminalDebugProbe().remove(sessionId);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [clearOutputQueue]);

  // Debug probe publishing. Updates on every state-bearing transition.
  useEffect(() => {
    const probe = getTerminalDebugProbe();
    const publish = () => {
      const t = terminalRef.current;
      probe.update({
        sessionId,
        connectionState: transport.state(),
        wsGen: transport.currentGen(),
        pendingInput: stdin.getPendingSnapshot().length,
        pendingReliableInput: stdin.getPendingInputCount(),
        altBuffer: t ? t.buffer.active === t.buffer.alternate : false,
      });
    };
    publish();
    const unsubPending = stdin.subscribePendingInput(publish);
    const unsubState = transport.onStateChange(publish);
    return () => {
      unsubPending();
      unsubState();
    };
  }, [sessionId, transport, stdin]);

  const sendResize = useCallback(
    (cols: number, rows: number) => {
			if (cols <= 0 || rows <= 0) return;
			declaredSizeRef.current = { cols, rows };
      transport.sendJson({ type: "resize", cols, rows });
    },
    [transport],
  );

	const getServerSize = useCallback(() => serverSizeRef.current, []);
	const guardedScrollBy = useCallback((lines: number, source: "touch" | "wheel" | "programmatic") => {
		if (!historyReadyRef.current) return;
		scrollController.scrollBy(lines, source);
	}, [scrollController]);

  return {
    submitInput,
    sendControl,
    setMouseMode: requestMouseMode,
    mouseMode,
		scrollBy: guardedScrollBy,
		returnToLive,
		scrolledBack,
    gate,
		sendResize,
		getServerSize,
		serverSize,
		isFollower: leaseState.followerMode === "follower",
		followerMode: leaseState.followerMode,
		leaderDevice: leaseState.leaderDevice,
		leaderClass: leaseState.leaderClass,
		leaderKbOpen: leaseState.leaderKbOpen,
		leaderSurface: leaseState.leaderSurface,
		viewerCount: leaseState.viewerCount,
		takeLease,
		setKeyboardOpen,
		setSurface,
    subscribeInputSettled: stdin.subscribeInputSettled,
    awaitOffset: stdin.awaitOffset,
    subscribePendingInput: stdin.subscribePendingInput,
    getPendingInputSnapshot: stdin.getPendingSnapshot,
    discardPendingInput: stdin.discardEntry,
    discardAllPendingInput: stdin.discardAll,
    flushPendingInputNow: stdin.flushNow,
    sendConversationAck,
  };
}
