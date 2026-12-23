/**
 * Shared test doubles and mock factories.
 *
 * Centralizes mocks that were previously duplicated across test files,
 * providing a single source of truth for test infrastructure.
 */
import { vi } from "vitest";
import type { TerminalMessage } from "../types/terminal";
import type { SocketFactory } from "../hooks/terminal/useTerminalTransport";

// ---------------------------------------------------------------------------
// @vrooli/api-base mock factory
// ---------------------------------------------------------------------------

/**
 * Returns the vi.mock factory object for @vrooli/api-base.
 *
 * Usage at the top of a test file (must be hoisted):
 *   vi.mock("@vrooli/api-base", () => apiBaseMock());
 *
 * Uses a deterministic fake URL so fetch assertions are stable.
 * The URL is intentionally non-routable (RFC 2606 .invalid TLD)
 * to avoid hardcoded localhost:PORT audit violations.
 */
export function apiBaseMock() {
  const apiBase = "http://test-api.invalid/api/v1";
  const wsBase = "ws://test-api.invalid/ws";
  return {
    resolveApiBase: () => apiBase,
    buildApiUrl: (path: string, opts: { baseUrl: string }) =>
      `${opts.baseUrl}${path}`,
    resolveWsBase: () => wsBase,
    buildWsUrl: (path: string, opts: { baseUrl: string }) =>
      `${opts.baseUrl}${path}`,
    // Connect-Web transport used by src/api/*.ts domain clients. Tests
    // that exercise those clients mock the domain module directly (so the
    // transport is never invoked); a no-op stub here just stops the
    // import-time `createScenarioConnectTransport` call from crashing.
    createScenarioConnectTransport: () => ({}),
  };
}

// ---------------------------------------------------------------------------
// FakeWebSocket — lightweight WebSocket test double
// ---------------------------------------------------------------------------

/**
 * Minimal fake WebSocket that mirrors the subset of the real API
 * used by useTerminalTransport. The test controls the lifecycle via
 * triggerOpen / triggerMessage / triggerClose.
 */
export class FakeWebSocket {
  static CONNECTING = 0;
  static OPEN = 1;
  static CLOSED = 3;
  readyState = FakeWebSocket.CONNECTING;
  onopen: ((ev: Event) => void) | null = null;
  onmessage: ((ev: MessageEvent) => void) | null = null;
  onclose: ((ev: CloseEvent) => void) | null = null;

  sent: string[] = [];
  closed = false;
  /** Mirrors WebSocket.bufferedAmount; tests can set this directly to simulate back-pressure. */
  bufferedAmount = 0;
  /** When non-null, the next send() call will throw this error (tests set it explicitly). */
  sendError: Error | null = null;

  send(data: string) {
    if (this.sendError) {
      const err = this.sendError;
      this.sendError = null;
      throw err;
    }
    this.sent.push(data);
  }

  close() {
    this.closed = true;
  }

  triggerOpen() {
    this.readyState = FakeWebSocket.OPEN;
    this.onopen?.(new Event("open"));
  }

  triggerMessage(msg: TerminalMessage) {
    this.onmessage?.(
      new MessageEvent("message", { data: JSON.stringify(msg) }),
    );
  }

  triggerClose(code: number) {
    this.readyState = FakeWebSocket.CLOSED;
    this.onclose?.(new CloseEvent("close", { code }));
  }
}

/**
 * Creates a FakeWebSocket and a SocketFactory that returns it.
 * The factory is a vi.fn() so callers can assert on creation URL.
 */
export function createFakeSocketPair(): {
  fakeWs: FakeWebSocket;
  createSocket: SocketFactory;
} {
  const fakeWs = new FakeWebSocket();
  const createSocket = vi.fn(
    () => fakeWs as unknown as WebSocket,
  ) as SocketFactory;
  return { fakeWs, createSocket };
}

// ---------------------------------------------------------------------------
// Mock xterm Terminal
// ---------------------------------------------------------------------------

export interface MockTerminalLine {
  translateToString: ReturnType<typeof vi.fn>;
}

export interface MockTerminal {
  cols: number;
  rows: number;
  write: ReturnType<typeof vi.fn>;
  onWriteParsed: ReturnType<typeof vi.fn>;
  onData: ReturnType<typeof vi.fn>;
  written: string[];
  /** Simulate user typing in the terminal. */
  simulateInput(data: string): void;
  // Scroll APIs
  scrollLines: ReturnType<typeof vi.fn>;
  scrollToBottom: ReturnType<typeof vi.fn>;
  attachCustomWheelEventHandler: ReturnType<typeof vi.fn>;
  // Terminal control
  clear: ReturnType<typeof vi.fn>;
  reset: ReturnType<typeof vi.fn>;
  // Selection APIs
  select: ReturnType<typeof vi.fn>;
  selectAll: ReturnType<typeof vi.fn>;
  getSelection: ReturnType<typeof vi.fn>;
  getSelectionPosition: ReturnType<typeof vi.fn>;
  clearSelection: ReturnType<typeof vi.fn>;
  onSelectionChange: ReturnType<typeof vi.fn>;
  // Focus
  focus: ReturnType<typeof vi.fn>;
  // Buffer
  buffer: {
    active: {
      viewportY: number;
      baseY: number;
      length: number;
      getLine: ReturnType<typeof vi.fn>;
    };
  };
}

/**
 * Creates a minimal xterm Terminal mock with controllable I/O.
 * Captures all write() calls and exposes simulateInput() to fire
 * onData callbacks. Includes scroll, selection, and buffer APIs
 * needed by useTerminalTouch.
 */
export function createMockTerminal(): MockTerminal {
  const written: string[] = [];
  const dataCallbacks: ((data: string) => void)[] = [];
  const mockLine: MockTerminalLine = {
    translateToString: vi.fn().mockReturnValue("hello world test line"),
  };
  return {
    cols: 80,
    rows: 24,
    write: vi.fn((data: string, callback?: () => void) => { written.push(data); callback?.(); }),
    onWriteParsed: vi.fn(() => ({ dispose: vi.fn() })),
    onData: vi.fn((cb: (data: string) => void) => {
      dataCallbacks.push(cb);
      return { dispose: vi.fn() };
    }),
    written,
    simulateInput(data: string) {
      for (const cb of dataCallbacks) cb(data);
    },
    scrollLines: vi.fn(),
    attachCustomWheelEventHandler: vi.fn(),
    scrollToBottom: vi.fn(),
    clear: vi.fn(),
    reset: vi.fn(),
    select: vi.fn(),
    selectAll: vi.fn(),
    getSelection: vi.fn().mockReturnValue(""),
    getSelectionPosition: vi.fn().mockReturnValue(undefined),
    clearSelection: vi.fn(),
    onSelectionChange: vi.fn(() => ({ dispose: vi.fn() })),
    focus: vi.fn(),
    buffer: {
      active: {
        viewportY: 0,
        baseY: 0,
        length: 24,
        getLine: vi.fn().mockReturnValue(mockLine),
      },
    },
  };
}

/**
 * Find a write() call containing `needle` in the first argument.
 * Returns the full string or undefined if not found.
 */
export function findWriteCall(
  mock: ReturnType<typeof vi.fn>,
  needle: string,
): string | undefined {
  const calls = mock.mock.calls as string[][];
  const match = calls.find(
    (c) => typeof c[0] === "string" && c[0].includes(needle),
  );
  return match ? match[0] : undefined;
}

// ---------------------------------------------------------------------------
// Session data factories
// ---------------------------------------------------------------------------

import type { SessionInfo } from "../api/sessions";

/**
 * Creates an array of session entries suitable for component props.
 * Each session gets a bash shell and default policy.
 */
export function makeSessions(
  ...ids: string[]
): Array<{ session: SessionInfo }> {
  return ids.map((id) => ({
    session: {
      id,
      shell: "/bin/bash",
      created_at: "2026-01-15T14:30:00Z",
      cols: 80,
      rows: 24,
      backend: "standard" as const,
      survives_restart: false,
      policy: { mode: "never" as const },
      origin: "ui" as const,
      owner: "",
      display_label: "",
    },
  }));
}

/**
 * Creates a single SessionInfo object with optional overrides.
 */
export function createMockSession(
  overrides: Partial<SessionInfo> = {},
): SessionInfo {
  return {
    id: "test-session-id",
    shell: "/bin/bash",
    created_at: "2026-01-15T14:30:00Z",
    cols: 80,
    rows: 24,
    backend: "standard" as const,
    survives_restart: false,
    policy: { mode: "never" as const },
    origin: "ui" as const,
    owner: "",
    display_label: "",
    ...overrides,
  };
}

// ---------------------------------------------------------------------------
// Fetch mock helpers
// ---------------------------------------------------------------------------

/**
 * Installs a successful fetch mock that returns the given JSON body.
 */
export function mockFetchSuccess(body: unknown) {
  globalThis.fetch = vi.fn().mockResolvedValue({
    ok: true,
    json: () => Promise.resolve(body),
  }) as typeof fetch;
}

/**
 * Installs a failing fetch mock that returns the given status and JSON body.
 */
export function mockFetchError(status: number, body?: unknown) {
  globalThis.fetch = vi.fn().mockResolvedValue({
    ok: false,
    headers: new Headers(),
    status,
    json: body !== undefined
      ? () => Promise.resolve(body)
      : () => Promise.reject(new Error("not json")),
  }) as typeof fetch;
}


/**
 * A minimal xterm stand-in for the terminal hooks.
 *
 * Four test files each carried a near-identical private `terminalFixture`, and
 * three more built an ad-hoc `.xterm-screen` element by hand. One helper here
 * keeps a change to xterm's shape a single edit.
 *
 * `screen` attaches a measurable `.xterm-screen` child — the element the
 * follower presentation derives its cell aspect from. Omit it for hooks that
 * never measure.
 */
export function createTerminalStub(options: {
  cols?: number;
  rows?: number;
  mouseTrackingMode?: string;
  screen?: { width: number; height: number } | null;
  /**
   * Park the stub on the alternate buffer, which is where every tmux-backed
   * pane lives: the tmux client emits `\x1b[?1049h` on attach and never
   * leaves. There is no scrollback in that state, so `scrollLines` is a no-op.
   */
  onAltBuffer?: boolean;
} = {}) {
  const onData = vi.fn();
  onData.mockReturnValue({ dispose: vi.fn() });
  const normal = {};
  const alternate = {};

  // xterm types `Terminal.element` as optional, not nullable. Matching that
  // exactly is what lets the terminal hooks take a narrow structural type
  // instead of the whole `Terminal`, which is what the `as never` casts in
  // this suite used to pay for.
  let element: HTMLElement | undefined;
  if (options.screen !== null && options.screen !== undefined) {
    element = document.createElement("div");
    const screen = document.createElement("div");
    screen.className = "xterm-screen";
    Object.defineProperties(screen, {
      clientWidth: { configurable: true, value: options.screen.width },
      clientHeight: { configurable: true, value: options.screen.height },
    });
    element.appendChild(screen);
  }

  return {
    cols: options.cols ?? 80,
    rows: options.rows ?? 24,
    options: {} as { fontSize?: number },
    element,
    modes: { mouseTrackingMode: options.mouseTrackingMode ?? "none" },
    buffer: { active: options.onAltBuffer ? alternate : normal, normal, alternate, cursorX: 4, cursorY: 5 },
    reset: vi.fn(),
    clear: vi.fn(),
    write: vi.fn((_data: string, callback?: () => void) => callback?.()),
    resize: vi.fn(),
    onData,
    scrollLines: vi.fn(),
    attachCustomWheelEventHandler: vi.fn(),
  };
}

export type TerminalStub = ReturnType<typeof createTerminalStub>;


/**
 * A complete `useTerminalSession` stand-in for `TerminalPane` component tests.
 *
 * Five test files each carried their own partial mock of this hook, so adding
 * one field to the session interface broke all five at once. This returns
 * every member with an inert default; a test overrides only what it asserts on.
 *
 * References are created once per call and reused across renders, because
 * `TerminalPane` keys effects on them and a fresh identity each render would
 * re-run its unmount-save path.
 */
export function createTerminalSessionStub(overrides: Record<string, unknown> = {}) {
  const sent = { status: "sent" as const, offset: 1 };
  const base = {
    submitInput: vi.fn(() => sent),
    sendControl: vi.fn(() => true),
    setMouseMode: vi.fn(() => true),
    mouseMode: null,
    scrollBy: vi.fn(),
    gate: { submit: vi.fn(() => sent), dispose: vi.fn() },
    sendResize: vi.fn(),
    getServerSize: vi.fn(() => null),
    serverSize: null,
    isFollower: false,
		followerMode: "leader" as const,
    leaderDevice: "",
    leaderClass: "",
    leaderKbOpen: false,
    leaderSurface: null,
    viewerCount: 1,
    takeLease: vi.fn(),
    setKeyboardOpen: vi.fn(),
    setSurface: vi.fn(),
    subscribeInputSettled: vi.fn(() => () => {}),
    awaitOffset: vi.fn(() => () => {}),
    subscribePendingInput: vi.fn(() => () => {}),
    getPendingInputSnapshot: vi.fn(() => []),
    discardPendingInput: vi.fn(),
    discardAllPendingInput: vi.fn(),
    flushPendingInputNow: vi.fn(),
    sendConversationAck: vi.fn(),
  };
  return { ...base, ...overrides };
}
