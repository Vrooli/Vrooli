import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { useTerminalTransport } from "./useTerminalTransport";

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

  it.each([1000, 1001])("reconnects a mounted terminal after server close %i", async (code) => {
    const sockets: FakeWebSocket[] = [];
    const createSocket = () => {
      const socket = new FakeWebSocket();
      sockets.push(socket);
      return socket as unknown as WebSocket;
    };
    const { unmount } = renderHook(() => useTerminalTransport({ url: "ws://example.test/terminal", createSocket }));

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
      url: "ws://example.test/heartbeat",
      createSocket: () => {
        const socket = new FakeWebSocket();
        // Simulate a browser whose close handshake never completes.
        socket.close = vi.fn();
        sockets.push(socket);
        return socket as unknown as WebSocket;
      },
    }));
    act(() => {
      sockets[0]!.readyState = FakeWebSocket.OPEN;
      sockets[0]!.onopen?.(new Event("open"));
      vi.advanceTimersByTime(45_400);
    });
    expect(JSON.parse(sockets[0]!.sent[0]!)).toEqual({ type: "ping" });
    expect(sockets).toHaveLength(2);
    unmount();
  });

  it("reconnects an explicit resync even when the close handshake hangs", () => {
    const sockets: FakeWebSocket[] = [];
    const onClose = vi.fn();
    const { result, unmount } = renderHook(() => useTerminalTransport({
      url: "ws://example.test/resync", onClose,
      createSocket: () => {
        const socket = new FakeWebSocket();
        socket.close = vi.fn(() => { socket.readyState = 2; });
        sockets.push(socket);
        return socket as unknown as WebSocket;
      },
    }));
    act(() => {
      sockets[0]!.readyState = FakeWebSocket.OPEN;
      sockets[0]!.onopen?.(new Event("open"));
      expect(result.current.reconnect()).toBe(true);
      expect(result.current.reconnect()).toBe(false);
      vi.advanceTimersByTime(400);
    });
    expect(onClose).toHaveBeenCalledTimes(1);
    expect(sockets).toHaveLength(2);
    // A late close from the retired connection must not close the new one.
    act(() => sockets[0]!.onclose?.({ code: 4000 } as CloseEvent));
    expect(result.current.state()).toBe("connecting");
    unmount();
  });

  it("keeps active and backgrounded sockets alive", () => {
    const socket = new FakeWebSocket();
    const visibility = Object.getOwnPropertyDescriptor(document, "visibilityState");
    const { unmount } = renderHook(() => useTerminalTransport({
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

  it("allows delayed event-loop work to drain and stops the watchdog on disposal", () => {
    const socket = new FakeWebSocket();
    const { unmount } = renderHook(() => useTerminalTransport({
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
    act(() => vi.advanceTimersByTime(120_000));
    expect(socket.sent).toHaveLength(sent);
  });

  it("keeps the transport handle identity stable across rerenders", () => {
    const socket = new FakeWebSocket();
    const createSocket = () => socket as unknown as WebSocket;
    const { result, rerender } = renderHook(
      ({ url }: { url: string }) => useTerminalTransport({ url, createSocket }),
      { initialProps: { url: "ws://example.test/stable" } },
    );
    const first = result.current;

    rerender({ url: "ws://example.test/stable" });

    expect(result.current).toBe(first);
  });

  it("keeps retrying after a long server restart", async () => {
    const sockets: FakeWebSocket[] = [];
    renderHook(() => useTerminalTransport({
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

  it("keeps reliable input on the open socket above the control-lane high-water mark", () => {
    const sockets: FakeWebSocket[] = [];
    const { result } = renderHook(() => useTerminalTransport({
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
      url: "ws://example.test/default",
    }));

    expect(sockets).toHaveLength(1);
    unmount();
    vi.unstubAllGlobals();
  });

  it("waits for visibility before reconnecting a hidden page", () => {
    const sockets: FakeWebSocket[] = [];
    const visibility = Object.getOwnPropertyDescriptor(document, "visibilityState");
    Object.defineProperty(document, "visibilityState", { configurable: true, value: "hidden" });
    try {
      renderHook(() => useTerminalTransport({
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
      act(() => document.dispatchEvent(new Event("visibilitychange")));
      expect(sockets).toHaveLength(2);
    } finally {
      if (visibility) Object.defineProperty(document, "visibilityState", visibility);
    }
  });

  it("delivers valid messages, ignores malformed frames, and isolates subscriber failures", () => {
    const sockets: FakeWebSocket[] = [];
    const message = vi.fn();
    const state = vi.fn();
    const { result } = renderHook(() => useTerminalTransport({
      url: "ws://example.test/messages",
      createSocket: () => {
        const socket = new FakeWebSocket();
        sockets.push(socket);
        return socket as unknown as WebSocket;
      },
    }));
    const unsubscribeMessage = result.current.subscribe(() => { throw new Error("subscriber failure"); });
    result.current.subscribe(message);
    const unsubscribeState = result.current.onStateChange(() => { throw new Error("state failure"); });
    result.current.onStateChange(state);

    act(() => {
      const socket = sockets[0];
      if (!socket) throw new Error("socket was not created");
      socket.readyState = FakeWebSocket.OPEN;
      socket.onopen?.(new Event("open"));
      socket.onmessage?.({ data: "not-json" } as MessageEvent<string>);
      socket.onmessage?.({ data: JSON.stringify({ type: "stdout", data: "ok" }) } as MessageEvent<string>);
    });
    expect(message).toHaveBeenCalledWith({ type: "stdout", data: "ok" });
    expect(state).toHaveBeenCalledWith("open");
    expect(result.current.sendJson({ type: "control", data: "ok" })).toBe(true);
    unsubscribeMessage();
    unsubscribeState();
  });
});
