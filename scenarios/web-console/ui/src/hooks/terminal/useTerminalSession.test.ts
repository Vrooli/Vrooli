import { act, renderHook } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { createTerminalStub } from "../../test-utils";
import { appendOutputProbe, stripTerminalResponses, useTerminalSession } from "./useTerminalSession";

class SessionSocket {
  static readonly OPEN = 1;
  readyState = 0;
  bufferedAmount = 0;
  sent: string[] = [];
  onopen: (() => void) | null = null;
  onmessage: ((event: MessageEvent<string>) => void) | null = null;
  onclose: ((event: CloseEvent) => void) | null = null;
  closeCode: number | undefined;
  send(data: string): void { this.sent.push(data); }
  close(code = 1000): void { this.closeCode = code; this.readyState = 0; this.onclose?.({ code } as CloseEvent); }
}


describe("stripTerminalResponses", () => {
  it("removes terminal query replies while preserving ordinary input", () => {
    expect(stripTerminalResponses("plain input")).toBe("plain input");
    expect(stripTerminalResponses("before\x1b[0nafter")).toBe("beforeafter");
    expect(stripTerminalResponses("before\x1b]10;rgb:ffff/ffff/ffff\x07after")).toBe("beforeafter");
  });

  it("keeps the socket URL stable across renders for one session", () => {
    const socket = new SessionSocket();
    const createSocket = vi.fn(() => socket as unknown as WebSocket);
    const terminal = createTerminalStub();
    const { rerender, unmount } = renderHook(() => useTerminalSession({
      sessionId: "session-stable-url",
      terminal: terminal as never,
      createSocket,
    }));

    rerender();

    expect(createSocket).toHaveBeenCalledOnce();
    unmount();
  });

  it("routes the session protocol through one socket and reports state transitions", async () => {
    const socket = new SessionSocket();
    const terminal = createTerminalStub();
    const statuses: unknown[] = [];
    const exits: string[] = [];
    const onData = terminal.onData as ReturnType<typeof vi.fn>;
    const createSocket = () => socket as unknown as WebSocket;
    const { result, unmount } = renderHook(() => useTerminalSession({
      sessionId: "session-1",
      terminal: terminal as never,
      createSocket,
      onStatus: (status) => statuses.push(status),
      onExit: (id) => exits.push(id),
    }));

    act(() => {
      socket.readyState = SessionSocket.OPEN;
      socket.onopen?.();
    });
    expect(socket.sent.map((entry) => JSON.parse(entry))).toContainEqual(expect.objectContaining({ type: "resize", cols: 80, rows: 24 }));

    const message = (payload: Record<string, unknown>) => act(() => {
      socket.onmessage?.({ data: JSON.stringify(payload) } as MessageEvent<string>);
    });
    message({ type: "session_ready", gen: 2, mouse_mode_known: true, mouse_mode: true, accepted_through: 0 });
    message({ type: "session_ready" });
    message({ type: "stdin_ack", accepted_through: 0, ok: false, reason: "rejected" });
    message({ type: "stdin_ack", accepted_through: 0, ok: false, reason: "unreconcilable" });
    message({ type: "stdin_ack", accepted_through: 0, ok: true });
    message({ type: "echo_state", echo_known: true, echo_enabled: true, in_alt_buffer: false, cursor_at_line_end: true });
    message({ type: "echo_state", echo_known: false, in_alt_buffer: true });
    message({ type: "stdout", data: "" });
    message({ type: "stdout", data: "snapshot" });
    message({ type: "history_end" });
    message({ type: "stdout", data: "live" });
    message({ type: "size_info", cols: 100, rows: 30, holdsLease: false, leaderDevice: "tablet", viewerCount: 2 });
    message({ type: "size_info", cols: 0, rows: 0 });
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 30)); });
    expect(terminal.write).toHaveBeenCalledWith("snapshotlive", expect.any(Function));
    expect(terminal.resize).toHaveBeenCalledWith(100, 30);
    expect(result.current.serverSize).toEqual({ cols: 100, rows: 30 });
    expect(result.current.isFollower).toBe(true);
    expect(result.current.leaderDevice).toBe("tablet");
    message({ type: "presence", holdsLease: false, leaderDevice: "laptop", viewerCount: 3 });
    expect(result.current.viewerCount).toBe(3);
    expect(result.current.leaderDevice).toBe("laptop");
    message({ type: "size_info", cols: 100, rows: 30, holdsLease: true });

    act(() => {
      result.current.submitInput("a", "typing");
      result.current.submitInput("b", "typing");
    });

    message({ type: "mouse_mode", data: "off" });
    expect(result.current.mouseMode).toBe(false);
    message({ type: "mouse_mode", data: "unsupported" });
    expect(result.current.mouseMode).toBeNull();
    message({ type: "snapshot_notice" });
    message({ type: "snapshot_notice", data: "truncated" });
    message({ type: "resync" });
    message({ type: "exit", code: 7 });
    message({ type: "exit", code: 0 });
    message({ type: "error", data: "Invalid message format" });
    message({ type: "error", data: "Terminal process is not accepting input" });
    message({ type: "error", data: "session_not_ready" });
    message({ type: "error", data: "" });
    message({ type: "sync_warning", data: "coalesced" });
    message({ type: "unknown_future_message" });
    expect(terminal.reset).toHaveBeenCalled();
    expect(terminal.clear).toHaveBeenCalled();
    expect(exits).toEqual(["session-1", "session-1"]);
    expect(statuses).toEqual(expect.arrayContaining([
      { kind: "resynced", detail: "Scrollback was truncated for replay" },
      { kind: "resynced", detail: "truncated" },
      { kind: "resynced" },
      { kind: "input-desynced", detail: "Reliable input is out of sync at byte 0. Reconnect or reopen this pane to recover." },
      { kind: "session-ended", detail: "Session ended with exit code 7" },
      { kind: "error", detail: "The terminal session did not confirm readiness in time. Reconnect or reopen this pane." },
      { kind: "error", detail: "Terminal error" },
    ]));

    act(() => {
      result.current.sendResize(0, 0);
      result.current.sendResize(120, 40);
      result.current.sendConversationAck("", "ui", "played");
      result.current.sendConversationAck("event-1", "ui", "played", "done", "browser");
      result.current.takeLease();
    });
    expect(socket.sent.map((entry) => JSON.parse(entry)).filter((entry) => entry.type === "resize")).toContainEqual({ type: "resize", cols: 120, rows: 40 });
    expect(socket.sent.map((entry) => JSON.parse(entry))).toContainEqual(expect.objectContaining({ type: "conversation_event_ack", eventId: "event-1", backend: "browser", data: "done" }));
    expect(socket.sent.map((entry) => JSON.parse(entry)).some((entry) => entry.type === "take_lease")).toBe(true);
    expect(onData).toHaveBeenCalled();
    unmount();
  });
});

describe("reconnect presentation", () => {
  it("keeps an explicitly ended session closed and preserves its status", async () => {
    vi.useFakeTimers();
    const sockets: SessionSocket[] = [];
    const statuses: unknown[] = [];
    const terminal = createTerminalStub();
    const createSocket = () => {
      const socket = new SessionSocket();
      sockets.push(socket);
      return socket as unknown as WebSocket;
    };
    const { unmount } = renderHook(() => useTerminalSession({
      sessionId: "ended-session", terminal: terminal as never, createSocket,
      onStatus: (status) => statuses.push(status),
    }));
    act(() => {
      sockets[0]!.readyState = SessionSocket.OPEN;
      sockets[0]!.onopen?.();
      sockets[0]!.onmessage?.({ data: JSON.stringify({ type: "exit", code: 7 }) } as MessageEvent<string>);
      sockets[0]!.close();
    });
    await act(async () => { await vi.advanceTimersByTimeAsync(10_000); });
    expect(sockets).toHaveLength(1);
    expect(statuses.at(-1)).toEqual({ kind: "session-ended", detail: "Session ended with exit code 7" });
    unmount();
    vi.useRealTimers();
  });

  it("reports reconnect in pane status without writing operator text to xterm", async () => {
    const socket = new SessionSocket();
    const terminal = createTerminalStub();
    const statuses: unknown[] = [];
    const { unmount } = renderHook(() => useTerminalSession({
      sessionId: "reconnect-session",
      terminal: terminal as never,
      createSocket: () => socket as unknown as WebSocket,
      onStatus: (status) => statuses.push(status),
    }));

    act(() => {
      socket.readyState = SessionSocket.OPEN;
      socket.onopen?.();
    });
    const message = (payload: Record<string, unknown>) => act(() => {
      socket.onmessage?.({ data: JSON.stringify(payload) } as MessageEvent<string>);
    });
    message({ type: "session_ready", accepted_through: 0 });
    message({ type: "stdout", data: "server-screen" });

    act(() => socket.onclose?.({ code: 1006 } as CloseEvent));
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 450)); });
    act(() => socket.onopen?.());
	message({ type: "session_ready", accepted_through: 0 });
	message({ type: "stdout", data: "server-screen" });
	await act(async () => { await new Promise((resolve) => setTimeout(resolve, 30)); });

    expect(statuses).toContainEqual({ kind: "disconnected" });
    expect(statuses).toContainEqual({ kind: "reconnected" });
    expect(terminal.write).toHaveBeenCalledWith("server-screen", expect.any(Function));
    expect(terminal.write).not.toHaveBeenCalledWith(expect.stringContaining("Disconnected"));
    expect(terminal.write).not.toHaveBeenCalledWith(expect.stringContaining("Reconnected"));
    unmount();
  });
});

describe("stdout rendering", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("drains a coding-agent output burst across bounded animation frames", () => {
    const frames: FrameRequestCallback[] = [];
    vi.stubGlobal("requestAnimationFrame", (callback: FrameRequestCallback) => {
      frames.push(callback);
      return frames.length;
    });
    vi.stubGlobal("cancelAnimationFrame", vi.fn());

    const socket = new SessionSocket();
    const terminal = createTerminalStub();
    const { unmount } = renderHook(() => useTerminalSession({
      sessionId: "streaming-agent-session",
      terminal: terminal as never,
      createSocket: () => socket as unknown as WebSocket,
    }));
    const message = (payload: Record<string, unknown>) => act(() => {
      socket.onmessage?.({ data: JSON.stringify(payload) } as MessageEvent<string>);
    });
    act(() => {
      socket.readyState = SessionSocket.OPEN;
      socket.onopen?.();
    });
    message({ type: "session_ready", accepted_through: 0 });

    const burst = "x".repeat(65_535) + "😀\n" + "agent-output-😀\n".repeat(20_000);
    message({ type: "stdout", data: burst });
    expect(terminal.write).not.toHaveBeenCalled();

    let drained = "";
    while (frames.length > 0) {
      act(() => frames.shift()?.(0));
      const latestWrite = (terminal.write as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[0];
      if (typeof latestWrite === "string") {
        expect(latestWrite.length).toBeLessThanOrEqual(64 * 1024);
        const first = latestWrite.charCodeAt(0);
        const last = latestWrite.charCodeAt(latestWrite.length - 1);
        expect(first < 0xdc00 || first > 0xdfff).toBe(true);
        expect(last < 0xd800 || last > 0xdbff).toBe(true);
        drained += latestWrite;
      }
    }

    expect(drained).toBe(burst);
    unmount();
  });

  it("waits for xterm parsing before submitting another batch", () => {
    const frames: FrameRequestCallback[] = [];
    vi.stubGlobal("requestAnimationFrame", (callback: FrameRequestCallback) => { frames.push(callback); return frames.length; });
    vi.stubGlobal("cancelAnimationFrame", vi.fn());
    const socket = new SessionSocket();
    const terminal = createTerminalStub();
    const callbacks: Array<() => void> = [];
    terminal.write.mockImplementation((_data: string, callback?: () => void) => { if (callback) callbacks.push(callback); });
    const { unmount } = renderHook(() => useTerminalSession({ sessionId: "slow-renderer", terminal: terminal as never, createSocket: () => socket as unknown as WebSocket }));
    act(() => { socket.readyState = SessionSocket.OPEN; socket.onopen?.(); });
    const message = (data: string) => act(() => socket.onmessage?.({ data: JSON.stringify({ type: "stdout", data }) } as MessageEvent<string>));
    message("a".repeat(100_000));
    act(() => frames.shift()?.(0));
    expect(terminal.write).toHaveBeenCalledTimes(1);
    message("b".repeat(100_000));
    expect(frames).toHaveLength(0);
    act(() => callbacks.shift()?.());
    expect(frames).toHaveLength(1);
    act(() => frames.shift()?.(0));
    expect(terminal.write).toHaveBeenCalledTimes(2);
    message("c".repeat(1_000_000));
    expect(socket.closeCode).toBe(4000);
    act(() => callbacks.shift()?.());
    expect(frames).toHaveLength(0);
    unmount();
  });

  it("reconnects for an authoritative snapshot when suspended frames overflow the output queue", () => {
    const frames: FrameRequestCallback[] = [];
    vi.stubGlobal("requestAnimationFrame", (callback: FrameRequestCallback) => {
      frames.push(callback);
      return frames.length;
    });
    vi.stubGlobal("cancelAnimationFrame", vi.fn());

    const socket = new SessionSocket();
    const terminal = createTerminalStub();
    const { unmount } = renderHook(() => useTerminalSession({
      sessionId: "streaming-agent-session",
      terminal: terminal as never,
      createSocket: () => socket as unknown as WebSocket,
    }));
    const message = (payload: Record<string, unknown>) => act(() => {
      socket.onmessage?.({ data: JSON.stringify(payload) } as MessageEvent<string>);
    });
    act(() => {
      socket.readyState = SessionSocket.OPEN;
      socket.onopen?.();
    });
    message({ type: "session_ready", accepted_through: 0 });

    for (let index = 0; index < 17; index += 1) {
      message({ type: "stdout", data: "agent-output".repeat(6_000) });
    }

    expect(socket.closeCode).toBe(4000);
    expect(terminal.write).not.toHaveBeenCalled();
    unmount();
  });
});

describe("scroll no-history hint", () => {
  it("fires onScrollNoHistory for an empty scroll but not for an unsupported one", () => {
    const socket = new SessionSocket();
    const terminal = createTerminalStub();
    const onScrollNoHistory = vi.fn();
    const { unmount } = renderHook(() => useTerminalSession({
      sessionId: "scroll-hint-session",
      terminal: terminal as never,
      createSocket: () => socket as unknown as WebSocket,
      onScrollNoHistory,
    }));

    act(() => {
      socket.readyState = SessionSocket.OPEN;
      socket.onopen?.();
    });
    const message = (payload: Record<string, unknown>) => act(() => {
      socket.onmessage?.({ data: JSON.stringify(payload) } as MessageEvent<string>);
    });

    // A backend-failure "unsupported" latches scroll off silently — no hint.
    message({ type: "scroll", data: "unsupported" });
    expect(onScrollNoHistory).not.toHaveBeenCalled();

    // An "empty" scroll (fresh shell, no history) surfaces the hint.
    message({ type: "scroll", data: "empty" });
    expect(onScrollNoHistory).toHaveBeenCalledTimes(1);

    // A "forwarded" scroll (full-screen agent — the gesture was forwarded to
    // the program, which scrolled) also surfaces the one-time Messages pointer.
    message({ type: "scroll", data: "forwarded" });
    expect(onScrollNoHistory).toHaveBeenCalledTimes(2);

    unmount();
  });
});

describe("return-to-live recovery state", () => {
  it("raises scrolledBack on a back-scroll ack and clears it on a keystroke or return_to_live", () => {
    const socket = new SessionSocket();
    const terminal = createTerminalStub();
    // createSocket must be a stable reference: an inline arrow re-runs the
    // transport effect on every re-render and churns the connection.
    const createSocket = () => socket as unknown as WebSocket;
    const { result, unmount } = renderHook(() => useTerminalSession({
      sessionId: "return-to-live-session",
      terminal: terminal as never,
      createSocket,
    }));

    act(() => {
      socket.readyState = SessionSocket.OPEN;
      socket.onopen?.();
    });
    const message = (payload: Record<string, unknown>) => act(() => {
      socket.onmessage?.({ data: JSON.stringify(payload) } as MessageEvent<string>);
    });

    expect(result.current.scrolledBack).toBe(false);

    // A forward-scroll ack must NOT arm the pill — only a back-scroll parks the
    // pane in copy-mode.
    message({ type: "scroll", ok: true, lines: 4 });
    expect(result.current.scrolledBack).toBe(false);

    // A back-scroll ack means the pane is now parked in backend copy-mode.
    message({ type: "scroll", ok: true, lines: -3 });
    expect(result.current.scrolledBack).toBe(true);

    // return_to_live cancels the mode → pill retires.
    act(() => { result.current.returnToLive(); });
    expect(socket.sent.map((e) => JSON.parse(e))).toContainEqual({ type: "return_to_live" });
    message({ type: "return_to_live", ok: true });
    expect(result.current.scrolledBack).toBe(false);

    // Back in copy-mode, then a keystroke lands: typing runs exitModeIfAny on
    // the backend, so the pane is live again and the pill clears.
    message({ type: "scroll", ok: true, lines: -1 });
    expect(result.current.scrolledBack).toBe(true);
    message({ type: "stdin_ack", accepted_through: 0, ok: true });
    expect(result.current.scrolledBack).toBe(false);

    unmount();
  });
});

describe("terminal debug output probe", () => {
	it("marks the native application title when the rendered terminal receives the fixture output", () => {
		document.title = "Web Console";
		appendOutputProbe("session-1", "desktop-terminal-fixture\n");
		expect(document.title).toBe("Web Console — terminal_output=desktop-terminal-fixture");
	});

  it("returns before touching window when terminal debug is disabled", () => {
    const descriptor = Object.getOwnPropertyDescriptor(globalThis, "window");
    Object.defineProperty(globalThis, "window", {
      configurable: true,
      get: () => { throw new Error("window should not be read"); },
    });
    try {
      expect(() => appendOutputProbe("session-1", "output")).not.toThrow();
    } finally {
      if (descriptor) Object.defineProperty(globalThis, "window", descriptor);
    }
  });
});
