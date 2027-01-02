import { newRequestId } from "../../lib/requestId";
import { useCallback, useEffect, useMemo, useRef } from "react";
import type { TerminalMessage } from "../../types/terminal";
import { logActionFailure, type ErrorCategory } from "../../lib/errors";

const transportFailureCategories = {
  dependency_unavailable: "dependency",
  internal_error: "internal",
} as const satisfies Record<string, ErrorCategory>;

function classifiedTransportError(
  message: string,
  code: keyof typeof transportFailureCategories,
  retry = false,
  requestId?: string,
): Error {
  return Object.assign(new Error(message), {
    code,
    category: transportFailureCategories[code],
    retry,
    ...(requestId ? { requestId } : {}),
  });
}

function reportOnce(
  reports: WeakMap<object, Set<string>>,
  owner: object,
  operation: string,
  cause: unknown,
  context: Record<string, string | number | boolean> = {},
): void {
  let operations = reports.get(owner);
  if (!operations) {
    operations = new Set();
    reports.set(owner, operations);
  }
  if (operations.has(operation)) return;
  operations.add(operation);
  logActionFailure(operation, cause, context);
}

/** Factory for creating WebSocket connections. Override in tests. */
export type SocketFactory = (url: string) => WebSocket;

// Module-level so the default has stable identity across renders; a
// default parameter would allocate a new function every call and churn
// the connect effect below.
const defaultSocketFactory: SocketFactory = (u) => new WebSocket(u);

const RECONNECT_BASE_DELAY_MS = 400;
const RECONNECT_MAX_DELAY_MS = 5000;
const CONNECT_TIMEOUT_MS = 15_000;
const HEARTBEAT_INTERVAL_MS = 15_000;
const HEARTBEAT_TIMEOUT_MS = 45_000;

/** bufferedAmount high-water mark above which sends are refused. */
const WS_SEND_HIGH_WATER = 1 * 1024 * 1024;

/** ConnectionState is the read-only view of transport liveness. */
export type ConnectionState = "idle" | "connecting" | "open" | "closed";

export interface TransportHandle {
  /** Attempt an immediate ws.send. Returns true iff the browser accepted it. */
  sendJson: (msg: TerminalMessage) => boolean;
  /** Send reliable frames whenever the socket is open; cumulative offsets provide the replay barrier. */
  sendReliableJson: (msg: TerminalMessage) => boolean;
  /** Returns the current generation (monotonic per successful open). */
  currentGen: () => number;
  /** Close an open socket as unexpected so the next connection gets a snapshot. */
  reconnect: () => boolean;
  /** Subscribe to incoming messages. Returns an unsubscribe function. */
  subscribe: (listener: (msg: TerminalMessage) => void) => () => void;
  /** Subscribe to connect/disconnect lifecycle. */
  onStateChange: (listener: (s: ConnectionState) => void) => () => void;
  /** Current connection state. */
  state: () => ConnectionState;
}

export interface UseTerminalTransportOptions {
  url: string;
  /** Session whose connection failures this transport reports. */
  sessionId: string;
  /** Injectable WebSocket factory for testing without real connections. */
  createSocket?: SocketFactory;
  /**
   * Called once per successful connection (onopen). Use this to reset
   * per-connection state (history buffers, ack maps) in caller hooks.
   * `wasReconnect` is true for every open after the first.
   */
  onOpen?: (wasReconnect: boolean, gen: number) => void;
  /**
   * Called when the socket closes. The transport handles retry and
   * defers reconnecting while the page is hidden.
   */
  onClose?: (event: CloseEvent) => void;
  /** Whether a closed connection should be restored for this session. */
  shouldReconnect?: () => boolean;
}

/**
 * useTerminalTransport owns the WebSocket: connect, reconnect with
 * backoff, message delivery to subscribers, and a per-connection
 * generation counter that callers use for write-barrier decisions.
 *
 * This hook deliberately knows nothing about the message *protocol*.
 * It just marshals JSON frames in and out. Protocol semantics
 * (session_ready, stdin_ack, history_end, ...) live in
 * useTerminalSession.
 */
export function useTerminalTransport({
  url,
  sessionId,
  createSocket = defaultSocketFactory,
  onOpen,
  onClose,
  shouldReconnect,
}: UseTerminalTransportOptions): TransportHandle {
  const wsRef = useRef<WebSocket | null>(null);
  const forceReconnectRef = useRef<(() => boolean) | null>(null);
  const genRef = useRef(0);
  const stateRef = useRef<ConnectionState>("idle");
  const messageSubsRef = useRef<Set<(msg: TerminalMessage) => void>>(new Set());
  const stateSubsRef = useRef<Set<(s: ConnectionState) => void>>(new Set());
  // A broken peer or subscriber can fail repeatedly; report each failure kind
  // once per socket/listener so telemetry stays useful under a noisy stream.
  const reportedFailuresRef = useRef(new WeakMap<object, Set<string>>());
  const onOpenRef = useRef(onOpen);
  const onCloseRef = useRef(onClose);
  const shouldReconnectRef = useRef(shouldReconnect);
  onOpenRef.current = onOpen;
  onCloseRef.current = onClose;
  shouldReconnectRef.current = shouldReconnect;

  const setState = (next: ConnectionState) => {
    if (stateRef.current === next) return;
    stateRef.current = next;
    for (const cb of stateSubsRef.current) {
      try {
        cb(next);
      } catch {
        reportOnce(
          reportedFailuresRef.current,
          cb,
          "terminal.transport.state_subscriber",
          classifiedTransportError("Terminal state subscriber failed", "internal_error"),
        );
      }
    }
  };

  useEffect(() => {
    let disposed = false;
    let reconnectAttempts = 0;
    let connectedAtLeastOnce = false;
    let connectionFailureReported = false;
    let visibilityListener: (() => void) | null = null;
    let reconnectTimer: ReturnType<typeof setTimeout> | null = null;
    let connectTimer: ReturnType<typeof setTimeout> | null = null;
    let heartbeatTimer: ReturnType<typeof setInterval> | null = null;
    let lastReceivedAt = Date.now();
    let lastHeartbeatAt = Date.now();
    // A suspended tab cannot reliably run timers. Give it a fresh heartbeat
    // window when it returns instead of treating suspension as a failure.
    const onVisibilityChange = () => { lastReceivedAt = lastHeartbeatAt = Date.now(); };
    document.addEventListener("visibilitychange", onVisibilityChange);
    const stopHeartbeat = () => {
      if (heartbeatTimer !== null) clearInterval(heartbeatTimer);
      heartbeatTimer = null;
    };
    const stopConnectTimer = () => {
      if (connectTimer !== null) clearTimeout(connectTimer);
      connectTimer = null;
    };

    const connect = () => {
      if (disposed) return;
      setState("connecting");
      let requestId = "";
      let ws: WebSocket;
      try {
        const attemptURL = new URL(url);
        requestId = newRequestId();
        attemptURL.searchParams.set("request_id", requestId);
        ws = createSocket(attemptURL.toString());
      } catch {
        reportOnce(
          reportedFailuresRef.current,
          createSocket,
          "terminal.transport.connect",
          classifiedTransportError("Terminal connection could not be created", "dependency_unavailable", true),
          { session_id: sessionId },
        );
        setState("closed");
        scheduleReconnect();
        return;
      }
      wsRef.current = ws;

      ws.onopen = () => {
        if (disposed || wsRef.current !== ws) return;
        stopConnectTimer();
        connectionFailureReported = false;
        lastReceivedAt = lastHeartbeatAt = Date.now();
        stopHeartbeat();
        heartbeatTimer = setInterval(() => {
          if (disposed || wsRef.current !== ws || document.visibilityState === "hidden") return;
          const now = Date.now();
          // A blocked or throttled event loop may have queued incoming data.
          // Give it a fresh window to drain before judging the connection.
          if (now - lastHeartbeatAt > HEARTBEAT_INTERVAL_MS * 2) lastReceivedAt = now;
          lastHeartbeatAt = now;
          if (now - lastReceivedAt >= HEARTBEAT_TIMEOUT_MS) {
            // Do not wait for the browser's close handshake: a blackholed
            // socket may remain CLOSING for a long time.
            reportOnce(
              reportedFailuresRef.current,
              ws,
              "terminal.transport.heartbeat",
              classifiedTransportError("Terminal heartbeat timed out", "dependency_unavailable", true),
              { session_id: sessionId },
            );
            connectionFailureReported = true;
            handleClose({ code: 4000, wasClean: false } as CloseEvent, false);
            ws.close(4000, "Terminal heartbeat timed out");
            return;
          }
          try { ws.send(JSON.stringify({ type: "ping" })); } catch {
            reportOnce(
              reportedFailuresRef.current,
              ws,
              "terminal.transport.heartbeat",
              classifiedTransportError("Terminal heartbeat failed", "dependency_unavailable"),
            );
            connectionFailureReported = true;
            handleClose({ code: 4000, wasClean: false } as CloseEvent, false);
            ws.close();
          }
        }, HEARTBEAT_INTERVAL_MS);
        const wasReconnect = connectedAtLeastOnce;
        connectedAtLeastOnce = true;
        reconnectAttempts = 0;
        genRef.current += 1;
        setState("open");
        onOpenRef.current?.(wasReconnect, genRef.current);
      };

      ws.onmessage = (event) => {
        if (disposed || wsRef.current !== ws) return;
        lastReceivedAt = Date.now();
        let msg: TerminalMessage;
        try {
          msg = JSON.parse(event.data as string) as TerminalMessage;
        } catch {
          reportOnce(
            reportedFailuresRef.current,
            ws,
            "terminal.transport.message_decode",
            classifiedTransportError("Terminal server sent an invalid message", "internal_error"),
          );
          return;
        }
        for (const cb of messageSubsRef.current) {
          try {
            cb(msg);
          } catch {
            reportOnce(
              reportedFailuresRef.current,
              cb,
              "terminal.transport.message_subscriber",
              classifiedTransportError("Terminal message subscriber failed", "internal_error"),
            );
          }
        }
      };

      const handleClose = (event: CloseEvent, reportFailure = true) => {
        if (wsRef.current !== ws) return;
        wsRef.current = null;
        stopConnectTimer();
        stopHeartbeat();
        setState("closed");
        const reconnectAllowed = !disposed && shouldReconnectRef.current?.() !== false;
        if (reportFailure && reconnectAllowed && !connectionFailureReported) {
          connectionFailureReported = true;
          logActionFailure(
            "terminal.transport.connection",
            classifiedTransportError("Terminal connection was interrupted", "dependency_unavailable", true, requestId),
            { session_id: sessionId },
            { ensureClientReport: true },
          );
        }
        if (!disposed) onCloseRef.current?.(event);
        // A clean close can still come from a restarting server or proxy.
        // Only disposal of this mounted transport means retry is unwanted.
        scheduleReconnect();
      };
      ws.onclose = handleClose;
      // Retire the connection locally before closing it: a blackholed peer
      // can leave the browser in CLOSING without ever dispatching close.
      forceReconnectRef.current = () => {
        if (wsRef.current !== ws || ws.readyState !== WebSocket.OPEN) return false;
        handleClose({ code: 4000, wasClean: false } as CloseEvent, false);
        ws.close(4000, "Client requested terminal resync");
        return true;
      };
      connectTimer = setTimeout(() => {
        if (wsRef.current !== ws || ws.readyState === WebSocket.OPEN) return;
        handleClose({ code: 4000, wasClean: false } as CloseEvent);
        ws.close(4000, "Terminal connection timed out");
      }, CONNECT_TIMEOUT_MS);
    };

    const scheduleReconnect = () => {
      if (disposed || shouldReconnectRef.current?.() === false) return;
      if (typeof document !== "undefined" && document.visibilityState === "hidden") {
        const onVisible = () => {
          if (document.visibilityState !== "visible") return;
          document.removeEventListener("visibilitychange", onVisible);
          visibilityListener = null;
          if (disposed) return;
          reconnectAttempts = 0;
          connect();
        };
        document.addEventListener("visibilitychange", onVisible);
        visibilityListener = onVisible;
        return;
      }
      reconnectAttempts += 1;
      const delay = Math.min(
        RECONNECT_BASE_DELAY_MS * 2 ** (reconnectAttempts - 1),
        RECONNECT_MAX_DELAY_MS,
      );
      reconnectTimer = setTimeout(connect, delay);
    };

    connect();

    return () => {
      disposed = true;
      forceReconnectRef.current = null;
      stopConnectTimer();
      stopHeartbeat();
      document.removeEventListener("visibilitychange", onVisibilityChange);
      if (reconnectTimer !== null) {
        clearTimeout(reconnectTimer);
        reconnectTimer = null;
      }
      if (visibilityListener) {
        document.removeEventListener("visibilitychange", visibilityListener);
        visibilityListener = null;
      }
      wsRef.current?.close();
      wsRef.current = null;
    };
  }, [url, createSocket, sessionId]);

  const send = useCallback((msg: TerminalMessage, respectHighWater: boolean): boolean => {
    const ws = wsRef.current;
    if (!ws || ws.readyState !== WebSocket.OPEN) return false;
    if (respectHighWater && ws.bufferedAmount > WS_SEND_HIGH_WATER) return false;
    let payload: string;
    try {
      payload = JSON.stringify(msg);
    } catch {
      reportOnce(
        reportedFailuresRef.current,
        ws,
        "terminal.transport.message_encode",
        classifiedTransportError("Terminal message could not be encoded", "internal_error"),
      );
      return false;
    }
    try {
      ws.send(payload);
      return true;
    } catch {
      reportOnce(
        reportedFailuresRef.current,
        ws,
        "terminal.transport.send",
        classifiedTransportError("Terminal message could not be sent", "dependency_unavailable"),
      );
      return false;
    }
  }, []);

  const sendJson = useCallback((msg: TerminalMessage): boolean => send(msg, true), [send]);
  const sendReliableJson = useCallback((msg: TerminalMessage): boolean => send(msg, false), [send]);
  const reconnect = useCallback((): boolean => {
    return forceReconnectRef.current?.() ?? false;
  }, []);

  const subscribe = useCallback((listener: (msg: TerminalMessage) => void) => {
    messageSubsRef.current.add(listener);
    return () => {
      messageSubsRef.current.delete(listener);
    };
  }, []);

  const onStateChange = useCallback((listener: (s: ConnectionState) => void) => {
    stateSubsRef.current.add(listener);
    return () => {
      stateSubsRef.current.delete(listener);
    };
  }, []);

  const currentGen = useCallback(() => genRef.current, []);
  const state = useCallback(() => stateRef.current, []);

  return useMemo(
    () => ({ sendJson, sendReliableJson, currentGen, reconnect, subscribe, onStateChange, state }),
    [sendJson, sendReliableJson, currentGen, reconnect, subscribe, onStateChange, state],
  );
}
