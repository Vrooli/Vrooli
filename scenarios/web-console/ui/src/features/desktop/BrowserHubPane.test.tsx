import { setLocale } from "../../i18n";
import { createRef, useState, type ReactNode } from "react";
import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders as render } from "../../test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { BrowserHubPane, decodeBrowserHubBinaryFrame, decodeBrowserHubSessionFrame, MAX_BROWSER_FRAME_PIXELS, validateDecodedBrowserFrame, type BrowserHubPaneHandle, type HubMessage } from "./BrowserHubPane";
import { BrowserNavigationSlot } from "./ManagedBrowserNavigation";

const cue = vi.hoisted(() => vi.fn());
vi.mock("@vrooli/surface-presentation", async load => ({
  ...await load<typeof import("@vrooli/surface-presentation")>(),
  createPresentation: () => ({ show: cue, clear() {}, destroy() {} }),
}));

class FakeWebSocket extends EventTarget {
  static CONNECTING = 0;
  static OPEN = 1;
  static CLOSING = 2;
  static CLOSED = 3;
  readyState = FakeWebSocket.CONNECTING;
  sent: string[] = [];
  url: string;
  constructor(url: string | URL) { super(); this.url = String(url); FakeWebSocket.created.push(this); }
  static created: FakeWebSocket[] = [];
  send(data: string) { this.sent.push(data); }
  packet(index: number) {
    const packet = this.sent[index];
    if (!packet) throw new Error("Expected a browser packet");
    return JSON.parse(packet) as { role?: string; input?: { input_id: string } };
  }
  input(index: number) {
    const { input } = this.packet(index);
    if (!input?.input_id) throw new Error("Expected an input packet with a receipt ID");
    return input;
  }
  acknowledge(input: { input_id: string }) {
    this.message(JSON.stringify({ type: "recording_input_applied", session_id: "tap-session", input_id: input.input_id }));
  }
  close() { this.readyState = FakeWebSocket.CLOSED; this.dispatchEvent(new Event("close")); }
  open() { this.readyState = FakeWebSocket.OPEN; this.dispatchEvent(new Event("open")); }
  message(data: string) { const event = new Event("message"); Object.defineProperty(event, "data", { value: data }); this.dispatchEvent(event); }
  binaryMessage(data: ArrayBuffer) { const event = new Event("message"); Object.defineProperty(event, "data", { value: data }); this.dispatchEvent(event); }
}

function frameFor(sessionID: string, fields: Record<string, unknown> = {}): ArrayBuffer {
  const header = new TextEncoder().encode(JSON.stringify({ version: 1, session_id: sessionID, ...fields }));
  const frame = new Uint8Array(4 + header.length + 2);
  new DataView(frame.buffer).setUint32(0, header.length, false);
  frame.set(header, 4);
  frame.set([0xff, 0xd8], 4 + header.length);
  return frame.buffer;
}

afterEach(() => {
  FakeWebSocket.created = [];
  vi.unstubAllGlobals();
});

// These tests assert the user-facing English labels and announcements.
beforeEach(async () => { await setLocale("en"); });

describe("BrowserHubPane", () => {
  it("preserves the owner revoked state instead of showing an endless connect state", () => {
    const session = {
      sessionId: "opaque-pane-handle-revoked",
      mode: "managed" as const,
      state: "revoked" as const,
      controller: false,
      association: { source: "agent-run" as const, verified: true },
      capabilities: { observe: true, control: false, frames: true },
    };
    render(<BrowserHubPane session={session} onClose={() => undefined} />);
    expect(screen.getByTestId("workspace-pane-state")).toHaveAttribute("data-pane-state", "revoked");
    expect(screen.getByText(/browser owner revoked this stream/i)).toBeInTheDocument();
    expect(FakeWebSocket.created).toHaveLength(0);
  });

  it("accepts only sanitized binary frames for the selected Device Control session", () => {
    const header = JSON.stringify({ version: 1, session_id: "bas-session-17", captured_at: "2026-11-19T00:00:00Z" });
    const encodedHeader = new TextEncoder().encode(header);
    const bytes = new Uint8Array(4 + encodedHeader.length + 4);
    new DataView(bytes.buffer).setUint32(0, encodedHeader.length, false);
    bytes.set(encodedHeader, 4);
    bytes.set([0xff, 0xd8, 0xff, 0xd9], 4 + encodedHeader.length);
    expect(decodeBrowserHubBinaryFrame(bytes.buffer, "bas-session-17")?.jpeg).toEqual(new Uint8Array([0xff, 0xd8, 0xff, 0xd9]));
    expect(decodeBrowserHubBinaryFrame(bytes.buffer, "other-session")).toBeUndefined();
    const withPrivateURL = new TextEncoder().encode(JSON.stringify({ version: 1, session_id: "bas-session-17", page_url: "https://example.test/?token=private" }));
    const unsafe = new Uint8Array(4 + withPrivateURL.length + 2);
    new DataView(unsafe.buffer).setUint32(0, withPrivateURL.length, false);
    unsafe.set(withPrivateURL, 4);
    unsafe.set([0xff, 0xd8], 4 + withPrivateURL.length);
    expect(decodeBrowserHubBinaryFrame(unsafe.buffer, "bas-session-17")).toBeUndefined();
    expect(decodeBrowserHubBinaryFrame(frameFor("bas-session-17", { viewport_width: 1280, viewport_height: 720 }), "bas-session-17")?.viewport).toEqual({ width: 1280, height: 720 });
    for (const invalid of [{ viewport_width: 1280 }, { viewport_width: 0, viewport_height: 720 }, { viewport_width: 16_385, viewport_height: 720 }, { viewport_width: 1280, viewport_height: 720.5 }]) {
      expect(decodeBrowserHubBinaryFrame(frameFor("bas-session-17", invalid), "bas-session-17")).toBeUndefined();
    }
  });

  it("preserves identical JPEG fixture bytes across binary and session-frame encodings", () => {
    const sessionID = "bas-session-17";
    const jpeg = new Uint8Array([0xff, 0xd8, 0x01, 0x02, 0xff, 0xd9]);
    const header = new TextEncoder().encode(JSON.stringify({ version: 1, session_id: sessionID }));
    const binary = new Uint8Array(4 + header.length + jpeg.length);
    new DataView(binary.buffer).setUint32(0, header.length, false);
    binary.set(header, 4);
    binary.set(jpeg, 4 + header.length);
    const textFrame = {
      type: "session_frame",
      session_id: sessionID,
      data: btoa(String.fromCharCode(...jpeg)),
      media_type: "image/jpeg",
      width: 2,
      height: 1,
      captured_at: "2026-11-21T00:00:00Z",
    };

    const binaryDecoded = decodeBrowserHubBinaryFrame(binary.buffer, sessionID);
    const textDecoded = decodeBrowserHubSessionFrame(textFrame, sessionID);
    expect(binaryDecoded?.jpeg).toEqual(jpeg);
    expect(binaryDecoded?.jpeg.buffer).toBe(binary.buffer);
    expect(binaryDecoded?.jpeg.byteOffset).toBe(4 + header.length);
    expect(textDecoded?.image).toEqual(jpeg);
    expect(textDecoded?.image).toEqual(binaryDecoded?.jpeg);
    expect(decodeBrowserHubSessionFrame({ ...textFrame, session_id: "other-session" }, sessionID)).toBeUndefined();
    expect(decodeBrowserHubSessionFrame({ ...textFrame, data: "%%%" }, sessionID)).toBeUndefined();

    // Fixture-only representation size: distinct envelopes and stream kinds, not a transport benchmark.
    const binaryBytes = binary.byteLength;
    const textBytes = new TextEncoder().encode(JSON.stringify(textFrame)).byteLength;
    expect(textBytes).toBeGreaterThan(binaryBytes);
  });

  it("bounds decoded canvas dimensions and checks session-frame metadata", () => {
    expect(validateDecodedBrowserFrame(1920, 1080, 1920, 1080)).toBe(true);
    expect(validateDecodedBrowserFrame(1920, 1080, 1080, 1920)).toBe(false);
    expect(validateDecodedBrowserFrame(MAX_BROWSER_FRAME_PIXELS + 1, 1)).toBe(false);
    expect(validateDecodedBrowserFrame(0, 1080)).toBe(false);
  });

  it("rejects oversized or inconsistent JSON metadata before base64 decode", () => {
    const decode = vi.spyOn(globalThis, "atob");
    const frame: HubMessage = {
      type: "session_frame",
      session_id: "bas-session-17",
      data: btoa("jpeg-bytes"),
      media_type: "image/jpeg",
      width: 5000,
      height: 4000,
      captured_at: "2026-11-21T00:00:00Z",
      timestamp: "2026-11-21T00:00:00Z",
    };

    expect(decodeBrowserHubSessionFrame(frame, "bas-session-17")).toBeUndefined();
    expect(decodeBrowserHubSessionFrame({ ...frame, width: 2, height: 1, page_url: "https://private.invalid/" } as HubMessage, "bas-session-17")).toBeUndefined();
    expect(decodeBrowserHubSessionFrame({ ...frame, width: 2, height: 1, captured_at: "x".repeat(65) }, "bas-session-17")).toBeUndefined();
    expect(decode).not.toHaveBeenCalled();
  });

  it("closes and refuses an oversized decoded frame before canvas allocation", async () => {
    vi.stubGlobal("WebSocket", FakeWebSocket);
    const close = vi.fn();
    vi.stubGlobal("createImageBitmap", vi.fn(async () => ({ width: 5000, height: 4000, close })));
    const drawImage = vi.fn();
    vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({ drawImage } as unknown as CanvasRenderingContext2D);
    const session = {
      sessionId: "oversized-frame-session",
      mode: "managed" as const,
      state: "viewer" as const,
      controller: false,
      association: { source: "agent-run" as const, verified: true },
      capabilities: { observe: true, control: false, frames: true },
    };
    render(<BrowserHubPane session={session} />);
    await waitFor(() => expect(FakeWebSocket.created).toHaveLength(1));
    const socket = FakeWebSocket.created[0]!;
    act(() => socket.open());
    act(() => socket.binaryMessage(frameFor(session.sessionId)));

    await screen.findByText("The browser owner sent a frame with invalid dimensions.");
    expect(close).toHaveBeenCalledTimes(1);
    expect(drawImage).not.toHaveBeenCalled();
  });

  it.each(["managed", "user-attached"] as const)("loads and selects a %s history entry through the controller socket", async mode => {
    const { socket } = await takeControlByTap(mode, true);
    await screen.findByRole("button", { name: "Release control" });
    const historyInputs = () => socket.sent.map(packet => JSON.parse(packet).input).filter(input => input?.type === "history");
    const back = screen.getByTestId("navigation-slot").querySelector("nav button")!;
    fireEvent.contextMenu(back);
    await waitFor(() => expect(historyInputs()[0]?.operation).toBe("list"));
    act(() => socket.message(JSON.stringify({ type: "recording_input_applied", session_id: "tap-session",
      input_id: historyInputs()[0].input_id, history: { currentIndex: 1, entries: [
        { id: "42", title: "Earlier page", url: "https://earlier.test" },
        { id: "43", title: "Current page", url: "https://current.test" },
      ] } })));
    fireEvent.click(await screen.findByText("Earlier page"));
    await waitFor(() => expect(historyInputs()[1]).toMatchObject({ operation: "traverse", entryId: "42" }));
  });

  async function takeControlByTap(mode: "managed" | "user-attached", same: boolean, refuse?: () => Promise<void>) {
    vi.stubGlobal("WebSocket", FakeWebSocket);
    vi.stubGlobal("createImageBitmap", vi.fn(async () => ({ width: 100, height: 100, close() {} })));
    vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({ drawImage() {} } as unknown as CanvasRenderingContext2D);
    render(<NavigationHost><BrowserHubPane embedded fillWorkspace onControlReturned={refuse} session={{ sessionId: "tap-session", mode, state: "viewer", controller: false,
      association: { source: "agent-run", verified: true }, capabilities: { observe: true, control: true, frames: true } }} /></NavigationHost>);
    const paint = (index: number, source: string) => {
      const socket = FakeWebSocket.created[index]!;
      act(() => {
        socket.open();
        socket.binaryMessage(frameFor("tap-session", { viewport_width: 100, viewport_height: 100, input_source: source.repeat(32) }));
      });
      return socket;
    };
    paint(0, "a");
    const surface = screen.getByLabelText("Live browser surface");
    await waitFor(() => expect(surface).toHaveAttribute("aria-disabled", "false"));
    vi.spyOn(surface, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 100, 100));
    const tap = { pointerId: 1, isPrimary: true, button: 0, clientX: 30, clientY: 40 };
    fireEvent.pointerDown(surface, tap);
    fireEvent.pointerUp(surface, tap);
    await waitFor(() => expect(FakeWebSocket.created).toHaveLength(2));
    if (refuse) {
      const control = FakeWebSocket.created[1];
      if (!control) throw new Error("Expected the control socket");
      act(() => {
        control.open();
        control.message(JSON.stringify({ type: "browser_stream_error", reason: "control_not_issued" }));
      });
      await waitFor(() => expect(FakeWebSocket.created).toHaveLength(3));
      return { surface, tap, socket: paint(2, "a") };
    }
    return { surface, tap, socket: paint(1, same ? "a" : "b") };
  }

  it("only shows agent activity on the live, verified observing pane", async () => {
    vi.stubGlobal("WebSocket", FakeWebSocket);
    vi.stubGlobal("createImageBitmap", vi.fn(async () => ({ width: 100, height: 100, close() {} })));
    vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({ drawImage() {} } as unknown as CanvasRenderingContext2D);
    render(<BrowserHubPane session={{
      sessionId: "tab", mode: "user-attached", state: "viewer", controller: false,
      association: { source: "agent-run", verified: true }, capabilities: { observe: true, control: true, frames: true },
    }} />);
    const observer = FakeWebSocket.created[0];
    if (!observer) throw new Error("Missing observer connection");
    const activity = { kind: "click", at: { x: 30, y: 40 } };
    const input = (session_id: string) => JSON.stringify({ type: "agent_activity", session_id, activity });
    act(() => {
      observer.open();
      observer.message(input("tab"));
      observer.binaryMessage(frameFor("tab", { viewport_width: 100, viewport_height: 100, input_source: "a".repeat(32) }));
    });
    await screen.findByTestId("agent-presentation");
    act(() => { observer.message(input("other-tab")); });
    expect(cue).not.toHaveBeenCalled();
    act(() => { observer.message(input("tab")); });
    expect(cue).toHaveBeenCalledTimes(1);
    expect(cue).toHaveBeenCalledWith(activity);
    fireEvent.click(screen.getByRole("button", { name: "Take control" }));
    expect(screen.queryByTestId("agent-presentation")).not.toBeInTheDocument();
    const control = FakeWebSocket.created[1];
    if (!control) throw new Error("Missing control connection");
    act(() => {
      control.open();
      control.binaryMessage(frameFor("tab", { viewport_width: 100, viewport_height: 100, input_source: "a".repeat(32) }));
      control.message(input("tab"));
      observer.message(input("tab"));
    });
    await screen.findByRole("button", { name: "Release control" });
    expect(cue).toHaveBeenCalledTimes(1);
    expect(screen.queryByTestId("agent-presentation")).not.toBeInTheDocument();
  });

  it("restores observation without returning a refused takeover", async () => {
    const handback = vi.fn(async () => {});
    const { surface, socket } = await takeControlByTap("user-attached", true, handback);
    await waitFor(() => expect(surface).toHaveAttribute("aria-disabled", "false"));
    expect(socket.packet(0)).toMatchObject({ role: "observe" });
    expect(handback).not.toHaveBeenCalled();
    expect(socket.sent).toHaveLength(2);
  });

  it("keeps keyboard focus and sends typed text to the shared Chrome document after click takeover", async () => {
    const { surface, socket } = await takeControlByTap("user-attached", true);
    await waitFor(() => expect(socket.sent).toHaveLength(3));
    const source = "a".repeat(32);
    expect(socket.input(2)).toMatchObject({ action: "click", x: 30, y: 40, expected_input_source: source });
    expect(surface).toHaveFocus();
    fireEvent.keyDown(surface, { key: "a" });
    fireEvent.keyUp(surface, { key: "a" });
    await waitFor(() => { expect(socket.sent).toHaveLength(4); });
    const input = socket.input(3);
    expect(input).toMatchObject({ type: "keyboard", text: "a", expected_input_source: source });
    for (const key of ["b", "c", "Backspace", "d"]) {
      fireEvent.keyDown(surface, { key });
      fireEvent.keyUp(surface, { key });
    }
    expect(socket.sent).toHaveLength(4);
    act(() => { socket.acknowledge(input); });
    for (const [index, expected] of [{ text: "bc" }, { key: "Backspace" }, { text: "d" }].entries()) {
      await waitFor(() => { expect(socket.sent).toHaveLength(index + 5); });
      const next = socket.input(index + 4);
      expect(next).toMatchObject({ ...expected, expected_input_source: source });
      act(() => { socket.acknowledge(next); });
    }
  });

  it.each([true, false])("takes control on a tap and forwards it once only for the same source (same: %s)", async (same) => {
    const { surface, tap, socket } = await takeControlByTap("managed", same);
    const release = await screen.findByRole("button", { name: "Release control" });
    expect(release.closest('[role="toolbar"]')).toBeNull();
    const grip = screen.getByTitle("Drag to move");
    fireEvent.pointerDown(grip, tap);
    fireEvent.pointerMove(grip, { ...tap, clientX: -10, clientY: -10 });
    fireEvent.pointerUp(grip, tap);
    expect(release.parentElement).toHaveStyle({ left: "0%", top: "0%" });
    expect(screen.getByRole("button", { name: "Connection details" })).toHaveAccessibleDescription(/Frames/);
    const clicks = socket.sent.map(value => JSON.parse(value)).filter(value => value.type === "recording_input");
    expect(clicks).toHaveLength(same ? 1 : 0);
    if (same) expect(clicks[0].input).toMatchObject({ action: "click", x: 30, y: 40 });
    if (same) {
      const wheel = { clientX: 30, clientY: 40, deltaY: 5 };
      const start = socket.sent.length;
      fireEvent.wheel(surface, wheel);
      await act(async () => {});
      const first = JSON.parse(socket.sent[start]!);
      for (let n = 0; n < 40; n++) {
        fireEvent.wheel(surface, wheel);
        await act(async () => {});
      }
      expect(socket.sent.length).toBe(start + 1);
      act(() => socket.message(JSON.stringify({ type: "recording_input_applied", session_id: "tap-session", input_id: first.input.input_id })));
      await act(async () => {});
      expect(socket.sent.length).toBe(start + 2);
      expect(JSON.parse(socket.sent[start + 1]!).input.delta_y).toBe(200);
      // No further receipt or timer tick. The key must flush both the
      // in-flight motion wait and the next queued scroll before sending.
      fireEvent.wheel(surface, wheel);
      fireEvent.keyDown(surface, { key: "x" });
      await act(async () => {});
      expect(socket.sent.slice(start + 2).map(raw => JSON.parse(raw).input)).toMatchObject([
        { type: "wheel", delta_y: 5 }, { type: "keyboard", key: "x" },
      ]);

      const startDelete = socket.sent.length;
      fireEvent.keyDown(surface, { key: "Backspace" });
      await act(async () => {});
      const deletion = JSON.parse(socket.sent[startDelete]!).input;
      expect(deletion.key).toBe("Backspace");
      for (let n = 0; n < 30; n++) fireEvent.keyDown(surface, { key: "Backspace", repeat: true });
      act(() => socket.message(JSON.stringify({ type: "recording_input_applied", session_id: "tap-session", input_id: deletion.input_id })));
      await act(async () => {});
      expect(socket.sent.length).toBe(startDelete + 1);
      fireEvent.keyDown(surface, { key: "Backspace", repeat: true });
      fireEvent.keyUp(surface, { key: "Backspace" });
      await act(async () => {});
      expect(socket.sent.length).toBe(startDelete + 2);
      const repeated = JSON.parse(socket.sent[startDelete + 1]!).input;
      act(() => socket.message(JSON.stringify({ type: "recording_input_applied", session_id: "tap-session", input_id: repeated.input_id })));
      await act(async () => {});
    }
    fireEvent.click(release);
    await waitFor(() => expect(FakeWebSocket.created).toHaveLength(3));
  });

  it("never turns a dropped takeover into an implicit observer or handback", async () => {
    vi.stubGlobal("WebSocket", FakeWebSocket);
    vi.stubGlobal("createImageBitmap", vi.fn(async () => ({ width: 100, height: 100, close() {} })));
    vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({ drawImage() {} } as unknown as CanvasRenderingContext2D);
    const returnRun = vi.fn(async () => {});
    const revalidate = vi.fn<() => Promise<boolean>>().mockResolvedValue(true);
    render(<BrowserHubPane session={{ sessionId: "capture", mode: "managed", state: "viewer", controller: false,
      association: { source: "agent-run", verified: true }, capabilities: { observe: true, control: true, frames: true } }}
      onControlReturned={returnRun} onRevalidateOwner={revalidate} />);
    act(() => FakeWebSocket.created[0]!.open());
    fireEvent.click(screen.getByRole("button", { name: "Take control" }));
    const socket = FakeWebSocket.created[1]!;
    await act(async () => {
      socket.open();
      socket.close();
      await revalidate.mock.results[0]?.value;
    });
    expect(revalidate).toHaveBeenLastCalledWith("stream-lost");
    expect(returnRun).not.toHaveBeenCalled();
    expect(FakeWebSocket.created).toHaveLength(2);
    fireEvent.click(await screen.findByRole("button", { name: "Reconnect" }));
    await waitFor(() => { expect(revalidate).toHaveBeenCalledTimes(2); });
    expect(FakeWebSocket.created).toHaveLength(2);
    expect(returnRun).not.toHaveBeenCalled();
  });

  it("takes control through a fresh owner receipt and releases it by rotating to observe", async () => {
    vi.stubGlobal("WebSocket", FakeWebSocket);
    vi.stubGlobal("createImageBitmap", vi.fn(async () => ({ width: 100, height: 100, close() {} })));
    vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({ drawImage() {} } as unknown as CanvasRenderingContext2D);
    const returnRun = vi.fn(async () => {});
    const driver = vi.fn();
    const session = {
      sessionId: "bas-session-17",
      mode: "managed" as const,
      state: "controller" as const,
      controller: true,
      controlReceipt: "opaque-controller-receipt",
      sessionEpoch: 2n,
      association: { source: "agent-run" as const, runId: "run-31", threadId: "thread-9", verified: true },
      capabilities: { observe: true, control: true, frames: true },
    };
    render(<BrowserHubPane onDriverChange={driver} session={{ ...session, state: "viewer", controller: false, controlReceipt: undefined, sessionEpoch: undefined }} onControlReturned={returnRun} />);
    await waitFor(() => expect(FakeWebSocket.created).toHaveLength(1));
    const observer = FakeWebSocket.created[0]!;
    expect(new URL(observer.url).searchParams.get("request_id")).toBeTruthy();
    expect(observer.url).toContain("/api/v1/browser/stream");
    expect(observer.url).not.toContain("bas-session-17");
    expect(observer.url).not.toContain("receipt");
    act(()=>{observer.open();});
    expect(observer.sent.map((value) => JSON.parse(value))).toEqual([
      { type: "attach", role: "observe", pane_handle: "bas-session-17" },
      { type: "subscribe_recording", session_id: "bas-session-17" },
    ]);
    fireEvent.click(screen.getByRole("button", { name: "Take control" }));
    await waitFor(() => expect(FakeWebSocket.created).toHaveLength(2));
    const socket = FakeWebSocket.created[1]!;
    act(()=>{socket.open();});
    expect(socket.sent.map((value) => JSON.parse(value))).toEqual([
      { type: "attach", role: "control", pane_handle: "bas-session-17" },
      { type: "subscribe_recording", session_id: "bas-session-17" },
    ]);
    expect(socket.sent.join("\n")).not.toContain("opaque-controller-receipt");
    expect(driver).not.toHaveBeenCalledWith("human");
    act(() => socket.binaryMessage(frameFor("bas-session-17")));
    await screen.findByRole("button", { name: "Type text" });
    expect(driver).toHaveBeenLastCalledWith("human");
    const surface = screen.getByLabelText("Live browser surface");
    expect(surface).toHaveAttribute("aria-disabled", "true");
    const source = "a".repeat(32);
    act(() => socket.binaryMessage(frameFor("bas-session-17", { viewport_width: 100, viewport_height: 50, input_source: source })));
    await waitFor(() => expect(screen.getByLabelText("Browser transport statistics")).toHaveTextContent(/Frames 2/));
    expect(surface).toHaveAttribute("aria-disabled", "true");
    act(() => socket.binaryMessage(frameFor("bas-session-17", { viewport_width: 100, viewport_height: 100 })));
    await waitFor(() => expect(screen.getByLabelText("Browser transport statistics")).toHaveTextContent(/Frames 3/));
    expect(surface).toHaveAttribute("aria-disabled", "true");
    act(() => socket.binaryMessage(frameFor("bas-session-17", { viewport_width: 100, viewport_height: 100, input_source: source })));
    await waitFor(() => expect(surface).toHaveAttribute("aria-disabled", "false"));
    fireEvent.keyDown(surface, { key: "a" });
    fireEvent.keyUp(surface, { key: "a" });
    await waitFor(() => expect(socket.sent).toHaveLength(3));
    const sentInput = JSON.parse(socket.sent[2]!) as { input: { input_id?: string } };
    expect(JSON.parse(socket.sent[2]!)).toMatchObject({ type: "recording_input", session_id: "bas-session-17", input: { type: "keyboard", key: "a", modifiers: [], expected_input_source: source } });
    expect(sentInput.input.input_id).toMatch(/^wc-input-\d+$/);
    act(() => socket.message(JSON.stringify({ type: "recording_input_applied", session_id: "bas-session-17", input_id: sentInput.input.input_id })));
    act(() => socket.binaryMessage(frameFor("bas-session-17")));
    await waitFor(() => expect(screen.getByLabelText("Browser transport statistics")).toHaveTextContent(/input to next painted frame .* \(1 samples\)/));
    expect(screen.queryByText(/stream is not ready for input/)).toBeNull();
    expect(surface).toHaveAttribute("aria-disabled", "true");
    act(() => socket.message(JSON.stringify({ type: "recording_input_rejected", session_id: "bas-session-17", code: "TAB_INPUT_UNAVAILABLE", input_id: sentInput.input.input_id })));
    await screen.findByText(/Check the shared tab before trying again/);
    act(() => socket.message(JSON.stringify({ type: "recording_input_rejected", session_id: "bas-session-17", code: "INPUT_SOURCE_CHANGED" })));
    await screen.findByText(/active browser tab changed/);
    fireEvent.click(screen.getByRole("button", { name: "Release control" }));
    await waitFor(() => expect(FakeWebSocket.created).toHaveLength(3));
    const recoveryObserver = FakeWebSocket.created[2]!;
    act(()=>{recoveryObserver.open();});
    expect(recoveryObserver.sent.map((value) => JSON.parse(value))).toEqual([
      { type: "attach", role: "observe", pane_handle: "bas-session-17", release_control: true },
      { type: "subscribe_recording", session_id: "bas-session-17" },
    ]);
    const header = new TextEncoder().encode(JSON.stringify({ version: 1, session_id: "bas-session-17" }));
    const frame = new Uint8Array(4 + header.length + 2);
    new DataView(frame.buffer).setUint32(0, header.length, false);
    frame.set(header, 4);
    frame.set([0xff, 0xd8], 4 + header.length);
    act(() => recoveryObserver.binaryMessage(frame.buffer));
    await waitFor(() => expect(returnRun).toHaveBeenCalledTimes(1));
    await waitFor(() => { expect(driver).toHaveBeenLastCalledWith("agent"); });
    await act(async () => { await returnRun.mock.results[0]?.value; });
    fireEvent.click(screen.getByRole("button", { name: "Take control" }));
    await waitFor(() => expect(FakeWebSocket.created).toHaveLength(4));
    const reconnected = FakeWebSocket.created[3]!;
    act(() => reconnected.open());
    act(() => reconnected.binaryMessage(frame.buffer));
    await screen.findByRole("button", { name: "Release control" });
    fireEvent.click(screen.getByRole("button", { name: "Release control" }));
    await waitFor(() => expect(FakeWebSocket.created).toHaveLength(5));
    const returned = FakeWebSocket.created[4]!;
    act(()=>{returned.open();});
    expect(returned.sent.map((value) => JSON.parse(value))).toEqual([
      { type: "attach", role: "observe", pane_handle: "bas-session-17", release_control: true },
      { type: "subscribe_recording", session_id: "bas-session-17" },
    ]);
    expect(returnRun).toHaveBeenCalledTimes(1);
    act(() => returned.binaryMessage(frame.buffer));
    await waitFor(() => expect(returnRun).toHaveBeenCalledTimes(2));
    expect(reconnected.readyState).toBe(FakeWebSocket.CLOSED);
  });

  it("clears the canvas and blocks release and text while a private field is active", async () => {
    const { socket } = await takeControlByTap("user-attached", true);
    fireEvent.click(await screen.findByRole("button", { name: "Type text" }));
    act(() => { socket.message(JSON.stringify({ type: "tab_preview_private", session_id: "tap-session" })); });
    expect(await screen.findByText("Finish this step in Chrome")).toBeInTheDocument();
    expect(screen.getByLabelText("Live browser frame")).toHaveAttribute("width", "0");
    expect(screen.queryByRole("button", { name: "Release control" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Type text" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Hide typing controls" })).toBeNull();
    act(() => { socket.binaryMessage(frameFor("tap-session")); });
    expect(await screen.findByRole("button", { name: "Release control" })).toBeInTheDocument();
    expect(screen.queryByText("Finish this step in Chrome")).toBeNull();
  });

  it("blocks stale Chrome input until repaint while leaving Release available", async () => {
    const { surface, socket } = await takeControlByTap("user-attached", true);
    await waitFor(() => expect(socket.sent).toHaveLength(3));
    vi.useFakeTimers();
    try {
      const paint = async () => {
        socket.binaryMessage(frameFor("tap-session", {
          viewport_width: 100, viewport_height: 100, input_source: "a".repeat(32),
        }));
        await vi.advanceTimersByTimeAsync(0);
      };
      await act(paint);
      act(() => { vi.advanceTimersByTime(2999); });
      expect(surface).toHaveAttribute("aria-disabled", "false");
      act(() => { vi.advanceTimersByTime(1); });
      expect(screen.getByText("Chrome preview paused · Retrying…")).toBeVisible();
      expect(surface).toHaveAttribute("aria-disabled", "true");
      expect(screen.getByRole("button", { name: "Release control" })).toBeEnabled();
      await act(async () => {
        fireEvent.keyDown(surface, { key: "a" });
        await vi.advanceTimersByTimeAsync(0);
      });
      expect(socket.sent).toHaveLength(3);
      await act(paint);
      expect(screen.queryByText(/Chrome preview paused/)).toBeNull();
      expect(surface).toHaveAttribute("aria-disabled", "false");
    } finally {
      vi.useRealTimers();
    }
  });

  it.each([["managed", 15], ["user-attached", 35]] as const)("bounds a silent %s stream and stops the deadline after paint", async (mode, seconds) => {
    vi.useFakeTimers();
    vi.stubGlobal("WebSocket", FakeWebSocket);
    const drawImage = vi.fn();
    const context = vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({ drawImage } as unknown as CanvasRenderingContext2D);
    vi.stubGlobal("createImageBitmap", async () => ({ width: 800, height: 600, close() {} }));
    try {
      const session = { sessionId: "silent", mode, state: "viewer" as const, controller: false,
        association: { source: "agent-run" as const, verified: true }, capabilities: { observe: true, frames: true } };
      render(<BrowserHubPane session={session} />);
      const first = FakeWebSocket.created[0]!;
      act(() => first.open());
      expect(screen.getByText(/Waiting for the first browser frame/)).toBeVisible();
      act(() => { vi.advanceTimersByTime(seconds * 1000 - 1); });
      expect(first.readyState).toBe(FakeWebSocket.OPEN);
      act(() => { vi.advanceTimersByTime(1); });
      expect(first.readyState).toBe(FakeWebSocket.CLOSED);
      expect(FakeWebSocket.created).toHaveLength(1);
      expect(screen.getByRole("alert")).toHaveTextContent(`${String(seconds)} seconds`);
      first.binaryMessage(frameFor(session.sessionId));
      fireEvent.click(screen.getByRole("button", { name: "Reconnect" }));
      const second = FakeWebSocket.created[1]!;
      await act(async () => { second.open(); second.binaryMessage(frameFor(session.sessionId)); });
      act(() => { vi.advanceTimersByTime(40_000); });
      expect(Boolean(screen.queryByText(/Chrome preview paused/))).toBe(mode === "user-attached");
      expect(drawImage).toHaveBeenCalledOnce();
      expect(second.readyState).toBe(FakeWebSocket.OPEN);
      expect(screen.queryByText(/Waiting for the first browser frame/)).toBeNull();
    } finally {
      context.mockRestore();
      vi.useRealTimers();
    }
  });

  it("reconnects through the owner with a fresh server-side receipt exchange", async()=>{
    vi.stubGlobal("WebSocket",FakeWebSocket);
    const session={sessionId:"opaque-pane-handle-1",mode:"managed" as const,state:"viewer" as const,controller:false,
      association:{source:"agent-run" as const,verified:true},capabilities:{observe:true,control:false,frames:true}};
    const onRevalidateOwner=vi.fn(async()=>true);
    render(<BrowserHubPane session={session} onRevalidateOwner={onRevalidateOwner}/>);
    await waitFor(()=>expect(FakeWebSocket.created).toHaveLength(1));
    const first=FakeWebSocket.created[0]!; act(()=>{first.open(); first.close();});
    await waitFor(()=>expect(onRevalidateOwner).toHaveBeenCalledOnce());
    const reconnect=await screen.findByRole("button",{name:"Reconnect"}); fireEvent.click(reconnect);
    await waitFor(()=>expect(FakeWebSocket.created).toHaveLength(2));
    const second=FakeWebSocket.created[1]!; act(()=>{second.open();});
    expect(second.url).toContain("/api/v1/browser/stream");
    expect(second.url).not.toContain("opaque-pane-handle-1");
    expect(second.sent.map((value)=>JSON.parse(value))).toEqual([{type:"attach",role:"observe",pane_handle:"opaque-pane-handle-1"},{type:"subscribe_recording",session_id:"opaque-pane-handle-1"}]);
  });

  it("does not expose reconnect when the owner cannot revalidate the run", async()=>{
    vi.stubGlobal("WebSocket", FakeWebSocket);
    const onRevalidateOwner=vi.fn(async()=>false);
    const session={sessionId:"opaque-pane-handle-2",mode:"managed" as const,state:"viewer" as const,controller:false,
      association:{source:"agent-run" as const,verified:true},capabilities:{observe:true,control:false,frames:true}};
    render(<BrowserHubPane session={session} onRevalidateOwner={onRevalidateOwner}/>);
    await waitFor(()=>expect(FakeWebSocket.created).toHaveLength(1));
    act(()=>{FakeWebSocket.created[0]!.open(); FakeWebSocket.created[0]!.close();});
    await waitFor(()=>expect(onRevalidateOwner).toHaveBeenCalledOnce());
    expect(screen.queryByRole("button",{name:"Reconnect"})).not.toBeInTheDocument();
  });

  it("does not retry after Device Control refuses a reconnect even if the run lookup succeeds", async()=>{
    vi.stubGlobal("WebSocket", FakeWebSocket);
    const onRevalidateOwner=vi.fn(async()=>true);
    const session={sessionId:"opaque-pane-handle-denied",mode:"managed" as const,state:"viewer" as const,controller:false,
      association:{source:"agent-run" as const,verified:true},capabilities:{observe:true,control:false,frames:true}};
    render(<BrowserHubPane session={session} onRevalidateOwner={onRevalidateOwner}/>);
    await waitFor(()=>expect(FakeWebSocket.created).toHaveLength(1));
    const socket=FakeWebSocket.created[0]!;
    act(()=>{socket.open(); socket.message(JSON.stringify({type:"browser_stream_error"}));});
    await waitFor(()=>expect(onRevalidateOwner).toHaveBeenCalledWith("owner-refused"));
    act(() => {
      socket.dispatchEvent(new Event("error"));
      socket.dispatchEvent(new CloseEvent("close", { code: 1006 }));
    });
    expect(onRevalidateOwner).toHaveBeenCalledOnce();
    expect(screen.queryByRole("button",{name:"Reconnect"})).not.toBeInTheDocument();
    expect(screen.getByRole("alert")).toHaveTextContent(/refused or lost/i);
  });

  it("shows owner revocation as terminal and does not offer stale-handle reconnect", async () => {
    vi.stubGlobal("WebSocket", FakeWebSocket);
    const session = { sessionId: "opaque-pane-handle-ended", mode: "managed" as const, state: "viewer" as const, controller: false,
      association: { source: "agent-run" as const, verified: true }, capabilities: { observe: true, control: false, frames: true } };
    render(<BrowserHubPane session={session} />);
    await waitFor(() => expect(FakeWebSocket.created).toHaveLength(1));
    const socket = FakeWebSocket.created[0]!;
    act(() => socket.open());
    act(() => socket.message(JSON.stringify({ type: "session_access_revoked", session_id: session.sessionId })));
    act(() => socket.close());
    expect(screen.getByTestId("workspace-pane-state")).toHaveAttribute("data-pane-state", "revoked");
    expect(screen.getByText(/browser owner revoked this stream/i)).toBeInTheDocument();
    expect(screen.getAllByRole("alert")).toHaveLength(1);
    expect(screen.queryByRole("button", { name: "Reconnect" })).not.toBeInTheDocument();
  });

  it("rechecks a revoked owner and offers reconnect when a new session may be ready", async () => {
    vi.stubGlobal("WebSocket", FakeWebSocket);
    const onRevalidateOwner = vi.fn(async (_reason: string) => false);
    const session = { sessionId: "opaque-pane-handle-revoked-recheck", mode: "managed" as const, state: "viewer" as const, controller: false,
      association: { source: "agent-run" as const, verified: true }, capabilities: { observe: true, control: false, frames: true } };
    render(<BrowserHubPane session={session} onRevalidateOwner={onRevalidateOwner} />);
    await waitFor(() => expect(FakeWebSocket.created).toHaveLength(1));
    const socket = FakeWebSocket.created[0]!;
    act(() => socket.open());
    act(() => socket.message(JSON.stringify({ type: "session_access_revoked", session_id: session.sessionId })));
    expect(await screen.findByText(/browser owner revoked this stream/i)).toBeInTheDocument();
    await waitFor(() => expect(onRevalidateOwner).toHaveBeenCalledWith("poll"), { timeout: 2500 });
    fireEvent.click(screen.getByRole("button", { name: "Reconnect" }));
    await waitFor(() => expect(onRevalidateOwner.mock.calls.filter(([reason]) => reason === "poll").length).toBeGreaterThanOrEqual(2));
  });

  it.each([false, true])("waits for confirmed run handback before closing a controller pane (retry: %s)", async (retry) => {
    vi.stubGlobal("WebSocket", FakeWebSocket);
    vi.stubGlobal("createImageBitmap", vi.fn(async () => ({ width: 2, height: 2, close() {} })));
    vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({ drawImage() {} } as unknown as CanvasRenderingContext2D);
    const onClose = vi.fn();
    const onCloseFailed = vi.fn();
    const hub = createRef<BrowserHubPaneHandle>();
    const onControlReturned = vi.fn(async () => {});
    if (retry) onControlReturned.mockRejectedValueOnce(new Error("Return not confirmed"));
    render(<BrowserHubPane ref={hub} session={{ sessionId: "opaque-pane-handle-7", mode: "managed", state: "viewer", controller: false,
      association: { source: "agent-run", verified: true }, capabilities: { observe: true, control: true, frames: true } }}
      onClose={onClose} onCloseFailed={onCloseFailed} onControlReturned={onControlReturned} />);
    await waitFor(() => expect(FakeWebSocket.created).toHaveLength(1));
    act(() => FakeWebSocket.created[0]!.open());
    fireEvent.click(screen.getByRole("button", { name: "Take control" }));
    await waitFor(() => expect(FakeWebSocket.created).toHaveLength(2));
    act(() => FakeWebSocket.created[1]!.open());
    fireEvent.click(screen.getByRole("button", { name: "Close session" }));
    await waitFor(() => expect(FakeWebSocket.created).toHaveLength(3));
    act(() => hub.current?.requestClose());
    expect(onClose).not.toHaveBeenCalled();
    const observer = FakeWebSocket.created[2]!;
    act(() => observer.open());
    expect(onClose).not.toHaveBeenCalled();
    const header = new TextEncoder().encode(JSON.stringify({ version: 1, session_id: "opaque-pane-handle-7" }));
    const frame = new Uint8Array(4 + header.length + 2);
    new DataView(frame.buffer).setUint32(0, header.length, false);
    frame.set(header, 4);
    frame.set([0xff, 0xd8], 4 + header.length);
    act(() => observer.binaryMessage(frame.buffer));
    await waitFor(() => expect(onControlReturned).toHaveBeenCalledTimes(1));
    if (retry) {
      await waitFor(() => expect(onCloseFailed).toHaveBeenCalledOnce());
      expect(onClose).not.toHaveBeenCalled();
      act(() => hub.current?.requestClose());
      expect(onClose).not.toHaveBeenCalled();
      act(() => observer.binaryMessage(frame.buffer));
      await waitFor(() => expect(onControlReturned).toHaveBeenCalledTimes(2));
    }
    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
  });
});

// The pane portals its shared-tab address bar into a host slot. A standalone
// pane with no host is not a topology the app renders, so the test supplies one.
function NavigationHost({ children }: { children: ReactNode }) {
  const [slot, setSlot] = useState<HTMLDivElement | null>(null);
  return <>
    <div data-testid="navigation-slot" ref={setSlot} />
    <BrowserNavigationSlot.Provider value={slot}>{children}</BrowserNavigationSlot.Provider>
  </>;
}

it.each(["navigate", "go-back", "go-forward", "reload", "changed-page"])("takes control before shared tab %s and binds it to the displayed source", async operation => {
  vi.stubGlobal("WebSocket", FakeWebSocket);
  vi.stubGlobal("createImageBitmap", vi.fn(async () => ({ width: 100, height: 100, close() {} })));
  vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({ drawImage() {} } as unknown as CanvasRenderingContext2D);
  render(<NavigationHost><BrowserHubPane session={{ sessionId: "shared", mode: "user-attached", state: "viewer", controller: false,
    association: { source: "agent-run", verified: true }, capabilities: { observe: true, control: true, frames: true } }} /></NavigationHost>);
  const source = "b".repeat(32);
  const paint = async (index: number) => {
    await waitFor(() => expect(FakeWebSocket.created).toHaveLength(index + 1));
    const socket = FakeWebSocket.created[index]!;
    act(() => {
      socket.open();
      socket.binaryMessage(frameFor("shared", { viewport_width: 100, viewport_height: operation === "navigate" ? 50 : 100, input_source: index && operation === "changed-page" ? "c".repeat(32) : source, page_origin: "https://example.com" }));
    });
    return socket;
  };
  const viewer = await paint(0);
  const field = await screen.findByDisplayValue("https://example.com");
  expect(field).not.toHaveAttribute("readonly");
  if (operation === "navigate" || operation === "changed-page") {
    fireEvent.change(field, { target: { value: "other.example/path" } });
    expect(screen.getByText(/Keep sharing across sites/)).toBeVisible();
    fireEvent.submit(field.closest("form")!);
  } else {
    const buttons = field.closest("form")!.querySelectorAll("nav button");
    fireEvent.click(buttons[["go-back", "go-forward", "reload"].indexOf(operation)]!);
  }
  expect(viewer.sent.some(packet => packet.includes("recording_input"))).toBe(false);
  const socket = await paint(1);
  if (operation === "changed-page") {
    expect(await screen.findByText(/The tab changed/)).toBeVisible();
    expect(field).toHaveValue("other.example/path");
    expect(socket.sent.some(packet => packet.includes("recording_input"))).toBe(false);
    return;
  }
  await waitFor(() => expect(socket.sent).toHaveLength(3));
  const { input } = JSON.parse(socket.sent[2]!);
  const action = operation === "navigate" ? { type: "navigate", url: "https://other.example/path" } : { type: "history", operation };
  expect(input).toEqual({ ...action, expected_input_source: source, input_id: expect.any(String) });
  act(() => socket.message(JSON.stringify({ type: "recording_input_rejected", session_id: "shared", input_id: input.input_id, code: "TAB_INPUT_UNAVAILABLE" })));
  expect(await screen.findByRole("alert")).toHaveTextContent(/couldn’t confirm/);
});
