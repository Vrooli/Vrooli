import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { useTerminalTransport } from "./useTerminalTransport";
import type { TerminalMessage } from "../../types/terminal";

class FakeWebSocket {
  static readonly OPEN = 1;
  static readonly CLOSED = 3;
  readyState = 0;
  bufferedAmount = 0;
  sent: string[] = [];
  onopen: ((event: Event) => void) | null = null;
  onmessage: ((event: MessageEvent<string>) => void) | null = null;
  onclose: ((event: CloseEvent) => void) | null = null;

  closeWithFailure(): void {
    this.readyState = FakeWebSocket.CLOSED;
    this.onclose?.({ code: 1006, wasClean: false } as CloseEvent);
  }

  close(): void {
    this.readyState = FakeWebSocket.CLOSED;
    this.onclose?.({ code: 1000, wasClean: true } as CloseEvent);
  }

  send(data: string): void { this.sent.push(data); }
}

describe("useTerminalTransport", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it("opens and reconnects on HTTP origins without randomUUID", async () => {
    const ids: (string | null)[] = [];
    const socket = new FakeWebSocket();
    const createSocket = (url: string) => {
      ids.push(new URL(url).searchParams.get("request_id"));
      return socket as unknown as WebSocket;
    };
    vi.stubGlobal("crypto", { getRandomValues: crypto.getRandomValues.bind(crypto) });
    const { unmount } = renderHook(() => useTerminalTransport({ sessionId: "session-1", url: "ws://example.test/terminal", createSocket }));
    try {
      act(() => socket.closeWithFailure());
      await act(async () => { await vi.advanceTimersByTimeAsync(500); });
      expect(ids).toHaveLength(2);
      expect(ids[0]).not.toBe(ids[1]);
      for (const id of ids) expect(id).toMatch(/^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$/);
    } finally {
      unmount();
      vi.unstubAllGlobals();
    }
  });

  it.each([1000, 1001])("reconnects a mounted terminal after server close %i", async (code) => {
    const sockets: FakeWebSocket[] = [];
    const createSocket = () => {
      const socket = new FakeWebSocket();
      sockets.push(socket);
      return socket as unknown as WebSocket;
    };
    const { unmount } = renderHook(() => useTerminalTransport({ sessionId: "session-1", url: "ws://example.test/terminal", createSocket }));

    act(() => sockets[0]?.onclose?.({ code, wasClean: true } as CloseEvent));
    await act(async () => { await vi.advanceTimersByTimeAsync(400); });
    expect(sockets).toHaveLength(2);

    unmount();
    await act(async () => { await vi.advanceTimersByTimeAsync(10_000); });
    expect(sockets).toHaveLength(2);
  });

  it("reconnects a blackholed open socket without waiting for its close event", () => {
    const sockets: FakeWebSocket[] = [];
    const { unmount } = renderHook(() => useTerminalTransport({
      sessionId: "session-1",
      url: "ws://example.test/heartbeat",
      createSocket: () => {
        const socket = new FakeWebSocket();
        // Simulate a browser whose close handshake never completes.
        socket.close = vi.fn();
        sockets.push(socket);
        return socket as unknown as WebSocket;
      },
    }));
    const socket = sockets[0];
    if (!socket) throw new Error("socket was not created");
    act(() => {
      socket.readyState = FakeWebSocket.OPEN;
      socket.onopen?.(new Event("open"));
      vi.advanceTimersByTime(45_400);
    });
    expect(socket.sent[0]).toBe(JSON.stringify({ type: "ping" }));
    expect(sockets).toHaveLength(2);
    unmount();
  });

  it("reconnects an explicit resync even when the close handshake hangs", () => {
    const sockets: FakeWebSocket[] = [];
    const onClose = vi.fn();
    const { result, unmount } = renderHook(() => useTerminalTransport({
      sessionId: "session-1",
      url: "ws://example.test/resync", onClose,
      createSocket: () => {
        const socket = new FakeWebSocket();
        socket.close = vi.fn(() => { socket.readyState = 2; });
        sockets.push(socket);
        return socket as unknown as WebSocket;
      },
    }));
    const firstSocket = sockets[0];
    if (!firstSocket) throw new Error("socket was not created");
    act(() => {
      firstSocket.readyState = FakeWebSocket.OPEN;
      firstSocket.onopen?.(new Event("open"));
      expect(result.current.reconnect()).toBe(true);
      expect(result.current.reconnect()).toBe(false);
      vi.advanceTimersByTime(400);
    });
    expect(onClose).toHaveBeenCalledTimes(1);
    expect(sockets).toHaveLength(2);
    // A late close from the retired connection must not close the new one.
    act(() => firstSocket.onclose?.({ code: 4000 } as CloseEvent));
    expect(result.current.state()).toBe("connecting");
    unmount();
  });

  it("keeps active and backgrounded sockets alive", () => {
    const socket = new FakeWebSocket();
    const visibility = Object.getOwnPropertyDescriptor(document, "visibilityState");
    const { unmount } = renderHook(() => useTerminalTransport({
      sessionId: "session-1",
      url: "ws://example.test/heartbeat", createSocket: () => socket as unknown as WebSocket,
    }));
    try {
      act(() => {
        socket.readyState = FakeWebSocket.OPEN;
        socket.onopen?.(new Event("open"));
        for (let i = 0; i < 4; i++) {
          vi.advanceTimersByTime(30_000);
          socket.onmessage?.({ data: JSON.stringify({ type: i % 2 ? "stdout" : "pong" }) } as MessageEvent<string>);
        }
        Object.defineProperty(document, "visibilityState", { configurable: true, value: "hidden" });
        document.dispatchEvent(new Event("visibilitychange"));
        vi.advanceTimersByTime(120_000);
        Object.defineProperty(document, "visibilityState", { configurable: true, value: "visible" });
        document.dispatchEvent(new Event("visibilitychange"));
        vi.advanceTimersByTime(30_000);
      });
      expect(socket.readyState).toBe(FakeWebSocket.OPEN);
    } finally {
      unmount();
      if (visibility) Object.defineProperty(document, "visibilityState", visibility);
    }
  });

  it("allows delayed event-loop work to drain and stops the watchdog on disposal", async () => {
    const socket = new FakeWebSocket();
    const { unmount } = renderHook(() => useTerminalTransport({
      sessionId: "session-1",
      url: "ws://example.test/stalled", createSocket: () => socket as unknown as WebSocket,
    }));
    act(() => {
      socket.readyState = FakeWebSocket.OPEN;
      socket.onopen?.(new Event("open"));
      vi.setSystemTime(Date.now() + 120_000);
      vi.advanceTimersByTime(15_000);
    });
    expect(socket.readyState).toBe(FakeWebSocket.OPEN);
    unmount();
    const sent = socket.sent.length;
    await act(async () => { await vi.advanceTimersByTimeAsync(120_000); });
    expect(socket.sent).toHaveLength(sent);
  });

  it("keeps the transport handle identity stable across rerenders", () => {
    const socket = new FakeWebSocket();
    const createSocket = () => socket as unknown as WebSocket;
    const { result, rerender } = renderHook(
      ({ url }: { url: string }) => useTerminalTransport({ sessionId: "session-1", url, createSocket }),
      { initialProps: { url: "ws://example.test/stable" } },
    );
    const first = result.current;

    rerender({ url: "ws://example.test/stable" });

    expect(result.current).toBe(first);
  });

  it("keeps retrying after a long server restart", async () => {
    const sockets: FakeWebSocket[] = [];
    renderHook(() => useTerminalTransport({
      sessionId: "session-1",
      url: "ws://example.test/terminal",
      createSocket: () => {
        const socket = new FakeWebSocket();
        sockets.push(socket);
        return socket as unknown as WebSocket;
      },
    }));

    // A lifecycle restart can outlast the first five exponential retries.
    // The connection must remain recoverable rather than permanently leaving
    // the mounted terminal at "[Disconnected]".
    for (let attempt = 0; attempt < 6; attempt += 1) {
      act(() => sockets.at(-1)?.closeWithFailure());
      await act(async () => { await vi.advanceTimersByTimeAsync(5_000); });
    }

    expect(sockets).toHaveLength(7);
  });

  it("reports and retries a socket-construction failure", async () => {
    const online = Object.getOwnPropertyDescriptor(navigator, "onLine");
    Object.defineProperty(navigator, "onLine", { configurable: true, value: true });
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(null, { status: 204 })));
    const consoleError = vi.spyOn(console, "error").mockImplementation(() => {});
    const socket = new FakeWebSocket();
    let attempts = 0;
    const { unmount } = renderHook(() => useTerminalTransport({
      sessionId: "session-1",
      url: "ws://example.test/retry-construction",
      createSocket: () => {
        attempts += 1;
        if (attempts === 1) throw new Error("constructor secret");
        return socket as unknown as WebSocket;
      },
    }));

    try {
      expect(attempts).toBe(1);
      await act(async () => { await vi.advanceTimersByTimeAsync(400); });
      expect(attempts).toBe(2);
      const events = consoleError.mock.calls.flatMap(([entry]) => {
        try { return [JSON.parse(String(entry)) as Record<string, unknown>]; } catch { return []; }
      }).filter((entry) => entry.event === "web_console_action_failure");
      expect(events).toHaveLength(1);
      expect(events[0]).toMatchObject({
        operation: "terminal.transport.connect",
        code: "dependency_unavailable",
        category: "dependency",
        retry: true,
      });
      expect(JSON.stringify(events)).not.toContain("constructor secret");
    } finally {
      unmount();
      consoleError.mockRestore();
      vi.unstubAllGlobals();
      if (online) Object.defineProperty(navigator, "onLine", online);
      else Reflect.deleteProperty(navigator, "onLine");
    }
  });

  it("times out a stalled handshake and retries with a fresh request ID", async () => {
    const consoleError = vi.spyOn(console, "error").mockImplementation(() => {});
    const sockets: FakeWebSocket[] = [];
    const attemptURLs: string[] = [];
    let attempts = 0;
    const { unmount } = renderHook(() => useTerminalTransport({
      sessionId: "session-timeout",
      url: "ws://example.test/stalled-handshake",
      createSocket: (url) => {
        attemptURLs.push(url);
        attempts += 1;
        const socket = new FakeWebSocket();
        sockets.push(socket);
        if (attempts === 2) {
          setTimeout(() => {
            socket.readyState = FakeWebSocket.OPEN;
            socket.onopen?.(new Event("open"));
          }, 0);
        }
        return socket as unknown as WebSocket;
      },
    }));

    try {
      await act(async () => { await vi.advanceTimersByTimeAsync(15_400); });
      expect(sockets).toHaveLength(2);
      const events = consoleError.mock.calls.flatMap(([entry]) => {
        try { return [JSON.parse(String(entry)) as Record<string, unknown>]; } catch { return []; }
      }).filter((entry) => entry.event === "web_console_action_failure");
      expect(events).toHaveLength(1);
      expect(events[0]).toMatchObject({
        operation: "terminal.transport.connection",
        resource_id: "session-timeout",
        code: "dependency_unavailable",
        category: "dependency",
        retry: true,
      });
      const requestIDs = attemptURLs
        .map((attemptURL) => new URL(attemptURL).searchParams.get("request_id"))
        .filter((requestID): requestID is string => requestID !== null);
      expect(requestIDs).toHaveLength(2);
      expect(new Set(requestIDs).size).toBe(2);
    } finally {
      unmount();
      consoleError.mockRestore();
    }
  });

  it("reports one correlated failure per connection outage and rearms after recovery", async () => {
    const consoleError = vi.spyOn(console, "error").mockImplementation(() => {});
    const sockets: FakeWebSocket[] = [];
    const attemptURLs: string[] = [];
    const { unmount } = renderHook(() => useTerminalTransport({
      sessionId: "session-42",
      url: "ws://example.test/session?deviceId=device-1",
      createSocket: (url) => {
        attemptURLs.push(url);
        const socket = new FakeWebSocket();
        sockets.push(socket);
        return socket as unknown as WebSocket;
      },
    }));

    try {
      sockets[0]?.closeWithFailure();
      await act(async () => { await vi.advanceTimersByTimeAsync(400); });
      sockets[1]?.closeWithFailure();
      await act(async () => { await vi.advanceTimersByTimeAsync(800); });
      sockets[2]?.onopen?.(new Event("open"));
      sockets[2]?.closeWithFailure();

      const events = consoleError.mock.calls.flatMap(([entry]) => {
        try { return [JSON.parse(String(entry)) as Record<string, unknown>]; } catch { return []; }
      }).filter((entry) => entry.event === "web_console_action_failure");
      expect(events).toHaveLength(2);
      expect(events).toEqual(expect.arrayContaining([
        expect.objectContaining({
          operation: "terminal.transport.connection",
          resource_id: "session-42",
          code: "dependency_unavailable",
          category: "dependency",
          retry: true,
        }),
      ]));
      expect(events[0]?.request_id).toBeTruthy();
      expect(attemptURLs.map((attemptURL) => new URL(attemptURL).searchParams.get("request_id")))
        .toEqual(expect.arrayContaining([expect.any(String)]));
      expect(new Set(attemptURLs.map((attemptURL) => new URL(attemptURL).searchParams.get("request_id"))).size)
        .toBe(attemptURLs.length);
    } finally {
      unmount();
      consoleError.mockRestore();
    }
  });

  it("keeps reliable input on the open socket above the control-lane high-water mark", () => {
    const sockets: FakeWebSocket[] = [];
    const { result } = renderHook(() => useTerminalTransport({
      sessionId: "session-1",
      url: "ws://example.test/terminal",
      createSocket: () => {
        const socket = new FakeWebSocket();
        sockets.push(socket);
        return socket as unknown as WebSocket;
      },
    }));

    act(() => {
      const socket = sockets[0];
      if (!socket) throw new Error("socket was not created");
      socket.readyState = FakeWebSocket.OPEN;
      socket.bufferedAmount = 2 * 1024 * 1024;
      socket.onopen?.(new Event("open"));
    });

    expect(result.current.sendJson({ type: "control", data: "mouse" })).toBe(false);
    expect(result.current.sendReliableJson({ type: "stdin", data: "input", offset: 0 })).toBe(true);
    expect(sockets[0]?.sent).toHaveLength(1);
  });

  it("uses the browser WebSocket when no factory override is supplied", () => {
    const sockets: FakeWebSocket[] = [];
    class BrowserWebSocket extends FakeWebSocket {
      constructor() {
        super();
        sockets.push(this);
      }
    }
    vi.stubGlobal("WebSocket", BrowserWebSocket);

    const { unmount } = renderHook(() => useTerminalTransport({
      sessionId: "session-1",
      url: "ws://example.test/default",
    }));

    expect(sockets).toHaveLength(1);
    unmount();
    vi.unstubAllGlobals();
  });

  it("waits for visibility before reconnecting a hidden page", async () => {
    const sockets: FakeWebSocket[] = [];
    const visibility = Object.getOwnPropertyDescriptor(document, "visibilityState");
    Object.defineProperty(document, "visibilityState", { configurable: true, value: "hidden" });
    try {
      renderHook(() => useTerminalTransport({
        sessionId: "session-1",
        url: "ws://example.test/visibility",
        createSocket: () => {
          const socket = new FakeWebSocket();
          sockets.push(socket);
          return socket as unknown as WebSocket;
        },
      }));

      act(() => sockets[0]?.closeWithFailure());
      vi.advanceTimersByTime(5_000);
      expect(sockets).toHaveLength(1);

      Object.defineProperty(document, "visibilityState", { configurable: true, value: "visible" });
      await act(async () => {
        await Promise.resolve();
        document.dispatchEvent(new Event("visibilitychange"));
      });
      expect(sockets).toHaveLength(2);
    } finally {
      if (visibility) Object.defineProperty(document, "visibilityState", visibility);
    }
  });

  it("reports terminal transport failures once without logging frame contents", async () => {
    const online = Object.getOwnPropertyDescriptor(navigator, "onLine");
    Object.defineProperty(navigator, "onLine", { configurable: true, value: true });
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(null, { status: 204 })));
    const consoleError = vi.spyOn(console, "error").mockImplementation(() => {});
    const sockets: FakeWebSocket[] = [];
    const message = vi.fn();
    const state = vi.fn();
    try {
      const { result } = renderHook(() => useTerminalTransport({
        sessionId: "session-1",
        url: "ws://example.test/messages",
        createSocket: () => {
          const socket = new FakeWebSocket();
          sockets.push(socket);
          return socket as unknown as WebSocket;
        },
      }));
      const unsubscribeMessage = result.current.subscribe(() => { throw new Error("subscriber secret"); });
      result.current.subscribe(message);
      const unsubscribeState = result.current.onStateChange(() => { throw new Error("state secret"); });
      result.current.onStateChange(state);

      act(() => {
        const socket = sockets[0];
        if (!socket) throw new Error("socket was not created");
        socket.readyState = FakeWebSocket.OPEN;
        socket.onopen?.(new Event("open"));
        socket.onmessage?.({ data: "not-json-secret" } as MessageEvent<string>);
        socket.onmessage?.({ data: "another-bad-frame" } as MessageEvent<string>);
        socket.onmessage?.({ data: JSON.stringify({ type: "stdout", data: "ok" }) } as MessageEvent<string>);
        socket.onmessage?.({ data: JSON.stringify({ type: "stdout", data: "still ok" }) } as MessageEvent<string>);
        const circular: { type: string; data?: unknown } = { type: "control" };
        circular.data = circular;
        expect(result.current.sendJson(circular as unknown as TerminalMessage)).toBe(false);
        socket.send = () => { throw new Error("socket send secret"); };
        expect(result.current.sendJson({ type: "control", data: "ok" })).toBe(false);
        expect(result.current.sendJson({ type: "control", data: "again" })).toBe(false);
      });
      await act(async () => { await vi.advanceTimersByTimeAsync(15_000); });
      expect(message).toHaveBeenCalledTimes(2);
      expect(message).toHaveBeenNthCalledWith(1, { type: "stdout", data: "ok" });
      expect(message).toHaveBeenNthCalledWith(2, { type: "stdout", data: "still ok" });
      expect(state).toHaveBeenCalledWith("open");

      const events = consoleError.mock.calls.flatMap(([entry]) => {
        try { return [JSON.parse(String(entry)) as Record<string, unknown>]; } catch { return []; }
      }).filter((entry) => entry.event === "web_console_action_failure");
      const operations = events.map((entry) => entry.operation);
      expect(operations).toEqual(expect.arrayContaining([
        "terminal.transport.state_subscriber",
        "terminal.transport.message_decode",
        "terminal.transport.message_subscriber",
        "terminal.transport.message_encode",
        "terminal.transport.send",
        "terminal.transport.heartbeat",
      ]));
      expect(operations.filter((operation) => operation === "terminal.transport.message_decode")).toHaveLength(1);
      expect(operations.filter((operation) => operation === "terminal.transport.message_subscriber")).toHaveLength(1);
      expect(operations.filter((operation) => operation === "terminal.transport.send")).toHaveLength(1);
      expect(operations.filter((operation) => operation === "terminal.transport.heartbeat")).toHaveLength(1);
      const sendFailure = events.find((entry) => entry.operation === "terminal.transport.send");
      expect(sendFailure).toMatchObject({ code: "dependency_unavailable", category: "dependency", retry: false });
      const decodeFailure = events.find((entry) => entry.operation === "terminal.transport.message_decode");
      expect(decodeFailure).toMatchObject({ code: "internal_error", category: "internal", retry: false });
      const encodeFailure = events.find((entry) => entry.operation === "terminal.transport.message_encode");
      expect(encodeFailure).toMatchObject({ code: "internal_error", category: "internal", retry: false });
      const heartbeatFailure = events.find((entry) => entry.operation === "terminal.transport.heartbeat");
      expect(heartbeatFailure).toMatchObject({ code: "dependency_unavailable", category: "dependency", retry: false });
      expect(JSON.stringify(events)).not.toContain("secret");
      expect(JSON.stringify(events)).not.toContain("another-bad-frame");
      unsubscribeMessage();
      unsubscribeState();
    } finally {
      consoleError.mockRestore();
      vi.unstubAllGlobals();
      if (online) Object.defineProperty(navigator, "onLine", online);
      else Reflect.deleteProperty(navigator, "onLine");
    }
  });
});
