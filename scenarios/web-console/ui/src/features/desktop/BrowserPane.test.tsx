import { setLocale } from "../../i18n";
import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders as render } from "../../test-utils";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { BrowserPane } from "./BrowserPane";
import type { BrowserSurfaceInput } from "./remoteSurface";

const session = {
  sessionId: "bas-session-17",
  mode: "managed" as const,
  state: "viewer" as const,
  controller: false,
  association: { source: "agent-run" as const, runId: "run-31", threadId: "thread-9", verified: true },
  capabilities: { observe: true, control: true, tabs: true, frames: true },
  viewport: { width: 100, height: 50 },
  frameSize: { width: 200, height: 100 },
  pages: [{ id: "page-1", title: "Docs", url: "https://example.test", active: true }],
};

// These tests assert the user-facing English labels and announcements.
beforeEach(async () => { await setLocale("en"); });

describe("BrowserPane", () => {
  it("zooms and pans locally without sending browser input and restores fit", () => {
    const onInput = vi.fn(async () => undefined);
    const controlled = { ...session, state: "controller" as const, controller: true, controlReceipt: "opaque", sessionEpoch: 3n };
    render(<BrowserPane session={controlled} frame={<canvas />} onInput={onInput} />);
    const surface = screen.getByLabelText("Live browser surface");
    vi.spyOn(surface.parentElement!, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 100, 100));
    fireEvent.click(screen.getByRole("button", { name: "Zoom in" }));
    fireEvent.click(screen.getByRole("button", { name: "Pan live screen" }));
    fireEvent.pointerDown(surface, { pointerId: 1, clientX: 50, clientY: 50 });
    fireEvent.pointerMove(surface, { pointerId: 1, clientX: 60, clientY: 50 });
    fireEvent.pointerUp(surface, { pointerId: 1, clientX: 60, clientY: 50 });
    expect(surface.style.transform).toBe("translate(10px, 0px) scale(1.5)");
    fireEvent.click(screen.getByRole("button", { name: "Fit" }));
    expect(surface.style.transform).toBe("");
    fireEvent.wheel(surface, { ctrlKey: true, deltaY: -100, clientX: 50, clientY: 50 });
    expect(surface.style.transform).toContain("scale(1.22");
    expect(onInput).not.toHaveBeenCalled();
  });

  it.each([320, 375, 1280])("uses the shared pane and toolbar contract at %i px", (width) => {
    render(<div style={{ width }}><BrowserPane session={session} frame={<canvas aria-label="Browser frame" />} onTakeControl={() => undefined} onClose={() => undefined} /></div>);
    expect(screen.getByTestId("workspace-surface-pane")).toHaveAttribute("data-state", "observe");
    expect(screen.getByTestId("workspace-pane-state")).toHaveAttribute("data-pane-state", "observe");
    const toolbar = screen.getByRole("toolbar", { name: "Browser session controls" });
    expect(toolbar).toHaveAttribute("data-pane-state", "observe");
    const controls = Array.from(toolbar.querySelectorAll<HTMLButtonElement>("button:not(:disabled)"));
    expect(controls[0]).toHaveAttribute("tabindex", "0");
    controls.slice(1).forEach((control) => { expect(control).toHaveAttribute("tabindex", "-1"); });
    expect(screen.getByRole("status")).toHaveTextContent(/Browser: Observe mode/);
  });

  it.each([
    ["connecting", "loading", /loading or connecting.*content will appear/i],
    ["disconnected", "reconnecting", /connection was lost.*reconnect is available/i],
    ["failed", "failed", /connection failed.*review the message/i],
    ["revoked", "revoked", /access to this surface was revoked/i],
  ] as const)("announces %s with an actionable state at a 320 px pane width", (state, projectedState, announcement) => {
    render(<div style={{ width: 320 }}><BrowserPane session={{ ...session, state, stats: { frames: 4, bytes: 512, inputApplied: 0 } }} frame={<canvas />} onReconnect={() => undefined} onClose={() => undefined} /></div>);
    expect(screen.getByTestId("workspace-pane-state")).toHaveAttribute("data-pane-state", projectedState);
    expect(screen.getByRole("status")).toHaveTextContent(announcement);
    expect(screen.getByRole("toolbar", { name: "Browser session controls" })).toHaveClass("flex-wrap");
    expect(screen.getByLabelText("Live browser surface")).toHaveClass("min-h-48", "min-w-0");
    expect(screen.getByLabelText("Browser transport statistics")).toHaveClass("min-w-0", "break-words");
  });

  it("shows owner session and verified run/thread context with observer controls", () => {
    const onTakeControl = vi.fn();
    render(<BrowserPane session={session} frame={<canvas aria-label="Browser frame" />} onTakeControl={onTakeControl} />);
    expect(screen.getByText(/Browser session · managed · Verified agent run run-31 · Thread thread-9/)).toBeInTheDocument();
    expect(screen.getByTestId("workspace-surface-pane")).toHaveAttribute("data-state", "observe");
    expect(screen.getByTestId("workspace-pane-state")).toHaveAttribute("data-pane-state", "observe");
    expect(screen.getByRole("toolbar", { name: "Browser session controls" })).toHaveAttribute("data-pane-state", "observe");
    expect(screen.getByRole("navigation", { name: "Browser tabs" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Take control" }));
    expect(onTakeControl).toHaveBeenCalledOnce();
    expect(screen.getByRole("img", { name: "Browser frame" })).toBeInTheDocument();
  });

  it("exposes bounded telemetry as a non-live viewer measurement", () => {
    render(<BrowserPane session={{ ...session, frameAgeMs: 18, stats: {
      frames: 12, bytes: 4096, inputApplied: 2, attachToFirstFrameMs: 240,
      inputToPaintedFrameMs: 95, inputToPaintedFrameSamples: 2, reconnectCount: 1, reconnectAttempts: 1, reconnectMs: 310,
    } }} />);
    const telemetry = screen.getByLabelText("Browser transport statistics");
    expect(telemetry).toHaveTextContent("payload bytes this viewer 4096");
    expect(telemetry).toHaveTextContent("attach to first frame 240 ms");
    expect(telemetry).toHaveTextContent("input to next painted frame 95 ms (2 samples)");
    expect(telemetry).toHaveTextContent("frame age 18 ms");
    expect(telemetry).toHaveTextContent("reconnects 1/1 attempts, last 310 ms");
    expect(telemetry).not.toHaveAttribute("aria-live");
    expect(telemetry.textContent).not.toMatch(/secret|credential|session[_ -]?id|node url|sdp|clipboard/i);
  });

  it("announces controller state and keeps hand-back keyboard reachable", () => {
    render(<BrowserPane session={{ ...session, state: "controller", controller: true, controlReceipt: "opaque-lease", sessionEpoch: 4n }} onHandBack={() => undefined} />);
    expect(screen.getByTestId("workspace-pane-state")).toHaveAttribute("data-pane-state", "controlling");
    expect(screen.getByRole("status")).toHaveTextContent(/Control is active for this surface/);
    expect(screen.getByRole("button", { name: "Release control" })).toBeInTheDocument();
  });

  it("announces owner revocation as revoked and keeps recovery explicit", () => {
    render(<BrowserPane session={{ ...session, state: "revoked" }} onClose={() => undefined} />);
    expect(screen.getByTestId("workspace-pane-state")).toHaveAttribute("data-pane-state", "revoked");
    expect(screen.getByTestId("workspace-pane-state")).toHaveTextContent(/Revoked/);
    expect(screen.getByText(/browser owner revoked this stream/i)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Take control" })).not.toBeInTheDocument();
  });

  it("renders one centered status when a revoked stream also carries an error and loading state", () => {
    render(<BrowserPane session={{ ...session, state: "revoked" }} loading
      error="The browser did not display a frame within 15 seconds."
      onReconnect={() => undefined} onClose={() => undefined} />);
    expect(screen.getByTestId("workspace-pane-state")).toHaveAttribute("data-pane-state", "revoked");
    expect(screen.getAllByRole("alert")).toHaveLength(1);
    expect(screen.getByRole("alert")).toHaveTextContent(/browser owner revoked this stream/i);
    expect(screen.getByRole("button", { name: "Reconnect" })).toBeVisible();
    expect(screen.getByRole("button", { name: "Close session" })).toBeVisible();
    expect(screen.queryByText("Browser stream unavailable.")).toBeNull();
  });

  it("gives an owner-decoded frame a useful accessible image name when the decoder omits one", () => {
    render(<BrowserPane session={session} frame={<canvas className="decoded-frame" style={{ imageRendering: "pixelated" }} />} />);
    const frame = screen.getByRole("img", { name: "Live browser frame" });
    expect(frame).toHaveClass("block", "h-full", "w-full", "decoded-frame");
    expect(frame).toHaveStyle({ width: "100%", height: "100%", objectFit: "contain", imageRendering: "pixelated" });
  });

  it("sizes the live frame region from owner dimensions and bounds it to the viewport height", () => {
    render(<BrowserPane session={session} frame={<canvas />} />);
    expect(screen.getByLabelText("Live browser surface")).toHaveStyle({ aspectRatio: "200 / 100", maxHeight: "70vh" });
  });

  it("fits the managed frame in the workspace and opens the shared keyboard from header state", async () => {
    const onInput = vi.fn(async (_input: BrowserSurfaceInput) => undefined);
    const onKeyboardOpenChange = vi.fn();
    const controlled = { ...session, state: "controller" as const, controller: true, controlReceipt: "opaque", sessionEpoch: 3n };
    const props = { frame: <canvas />, embedded: true, fillWorkspace: true, onInput, onKeyboardOpenChange };
    const { rerender } = render(<BrowserPane {...props} session={controlled} keyboardOpen={false} />);
    const surface = screen.getByLabelText("Live browser surface");
    expect(surface).toHaveClass("flex-1", "min-h-0");
    expect(surface.style.aspectRatio).toBe("");
    expect(screen.getByTestId("workspace-surface-pane")).toHaveClass("h-full", "min-h-0");
    expect(screen.queryByRole("button", { name: "Type text" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Release control" })).not.toBeInTheDocument();

    rerender(<BrowserPane {...props} session={controlled} keyboardOpen />);
    expect(screen.getByRole("textbox", { name: "Text to enter in browser" })).toHaveFocus();
    const toolbar = screen.getByRole("group", { name: "Browser keyboard controls" });
    expect(surface.compareDocumentPosition(toolbar) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Ctrl" }));
    fireEvent.click(screen.getByRole("button", { name: "Arrow left" }));
    await waitFor(() => expect(onInput).toHaveBeenCalledTimes(2));
    expect(onInput.mock.calls.map(([input]) => input)).toEqual([
      { type: "key", phase: "down", key: "ArrowLeft", modifiers: ["Control"] },
      { type: "key", phase: "up", key: "ArrowLeft", modifiers: ["Control"] },
    ]);

    rerender(<BrowserPane {...props} session={session} keyboardOpen />);
    expect(screen.queryByRole("textbox", { name: "Text to enter in browser" })).not.toBeInTheDocument();
    expect(onKeyboardOpenChange).toHaveBeenCalledWith(false);
  });

  it("never delivers early typing to a grant that replaced the clicked one", async () => {
    const onInput = vi.fn(async () => undefined);
    let confirm!: (receipt: string) => void;
    const clicked = new Promise<string>(resolve => { confirm = resolve; });
    const target = { ...session, association: { source: "workspace-target" as const, verified: true } };
    const { rerender } = render(<BrowserPane session={target} frame={<canvas />} onInput={onInput} onActivateSurface={() => clicked} />);
    const surface = screen.getByLabelText("Live browser surface");
    vi.spyOn(surface, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 100, 50));
    const tap = { pointerId: 3, isPrimary: true, button: 0, clientX: 50, clientY: 30 };
    fireEvent.pointerDown(surface, tap);
    fireEvent.pointerUp(surface, tap);
    fireEvent.keyDown(surface, { key: "x" });
    const replacement = { ...target, state: "controller" as const, controller: true, controlReceipt: "replacement", sessionEpoch: 2n };
    rerender(<BrowserPane session={replacement} frame={<canvas />} onInput={onInput} />);
    await act(async () => { confirm("original"); });
    fireEvent.keyDown(surface, { key: "y" });
    await waitFor(() => expect(onInput).toHaveBeenCalledOnce());
    expect(onInput.mock.calls[0]).toEqual(expect.arrayContaining([expect.objectContaining({ key: "y" })]));
  });

  it("activates an eligible observed browser on a mapped tap or Enter and leaves swipes alone", () => {
    const onActivateSurface = vi.fn();
    const frame = <canvas />;
    const { rerender } = render(<BrowserPane session={session} frame={frame} embedded onActivateSurface={onActivateSurface} />);
    const surface = screen.getByLabelText("Live browser surface");
    vi.spyOn(surface, "getBoundingClientRect").mockReturnValue({ left: 0, top: 0, right: 100, bottom: 100, width: 100, height: 100, x: 0, y: 0, toJSON: () => ({}) });
    const tap = { pointerId: 4, pointerType: "touch", isPrimary: true, button: 0, clientX: 50, clientY: 30 };
    fireEvent.pointerDown(surface, tap);
    fireEvent.pointerMove(surface, { ...tap, clientY: 50 });
    fireEvent.pointerUp(surface, { ...tap, clientY: 50 });
    fireEvent.pointerDown(surface, { ...tap, clientY: 10 });
    fireEvent.pointerUp(surface, { ...tap, clientY: 10 });
    fireEvent.pointerDown(surface, tap);
    expect(onActivateSurface).not.toHaveBeenCalled();
    fireEvent.pointerUp(surface, tap);
    expect(onActivateSurface).toHaveBeenCalledOnce();
    expect(onActivateSurface).toHaveBeenCalledWith({ x: 50, y: 5 }, { viewport: session.viewport });
    expect(surface).toHaveFocus();
    fireEvent.keyDown(surface, { key: "Enter" });
    expect(onActivateSurface).toHaveBeenLastCalledWith();

    rerender(<BrowserPane session={session} frame={frame} framePending embedded onActivateSurface={onActivateSurface} />);
    fireEvent.pointerDown(surface, tap);
    fireEvent.pointerUp(surface, tap);
    expect(onActivateSurface).toHaveBeenCalledTimes(2);
  });

  it("lets keyboard users tab out of the remote input surface to its controls", async () => {
    const user = userEvent.setup();
    render(<BrowserPane session={session} frame={<canvas />} onTakeControl={() => undefined} />);
    const surface = screen.getByLabelText("Live browser surface");
    surface.focus();
    await user.tab();
    expect(screen.getByRole("button", { name: "Take control" })).toHaveFocus();
  });

  it("refuses control when the run/thread association is unverified", () => {
    const onTakeControl = vi.fn();
    render(<BrowserPane session={{ ...session, association: { ...session.association, verified: false } }} onTakeControl={onTakeControl} />);
    expect(screen.getByText(/not associated with a verified agent run or conversation thread/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Take control" })).not.toBeInTheDocument();
    expect(onTakeControl).not.toHaveBeenCalled();
  });

  it("requires a verified association before opening a broker-owned session", () => {
    const onOpen = vi.fn();
    const onAttach = vi.fn();
    const { rerender } = render(<BrowserPane onOpen={onOpen} />);
    expect(screen.queryByRole("button", { name: "Open browser session" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Attach an approved browser session" })).not.toBeInTheDocument();
    expect(onOpen).not.toHaveBeenCalled();
    rerender(<BrowserPane launchAssociation={{ source: "conversation", threadId: "thread-9", verified: true }} onOpen={onOpen} onAttach={onAttach} />);
    fireEvent.click(screen.getByRole("button", { name: "Open browser session" }));
    fireEvent.click(screen.getByRole("button", { name: "Attach an approved browser session" }));
    expect(onOpen).toHaveBeenCalledOnce();
    expect(onAttach).toHaveBeenCalledOnce();
  });

  it("offers downloads and console only at the declared owner capability", () => {
    const onShowDownloads = vi.fn();
    const onShowConsole = vi.fn();
    const capable = { ...session, capabilities: { ...session.capabilities, downloads: true, console: true } };
    render(<BrowserPane session={capable} onShowDownloads={onShowDownloads} onShowConsole={onShowConsole} />);
    fireEvent.click(screen.getByRole("button", { name: "Downloads" }));
    fireEvent.click(screen.getByRole("button", { name: "Console" }));
    expect(onShowDownloads).toHaveBeenCalledOnce();
    expect(onShowConsole).toHaveBeenCalledOnce();
    expect(screen.queryByRole("button", { name: "Clipboard" })).not.toBeInTheDocument();
  });

  it("streams typed text live through the ordered owner input under the controller receipt", async () => {
    const onInput = vi.fn(async (_input: BrowserSurfaceInput) => undefined);
    const controlled = { ...session, state: "controller" as const, controller: true, controlReceipt: "opaque", sessionEpoch: 3n };
    render(<BrowserPane session={controlled} onInput={onInput} />);
    fireEvent.click(screen.getByRole("button", { name: "Type text" }));
    const entry = screen.getByRole("textbox", { name: "Text to enter in browser" });
    fireEvent.change(entry, { target: { value: "hello from phone" } });
    await waitFor(() => expect(onInput).toHaveBeenCalledOnce());
    expect(onInput).toHaveBeenCalledWith({ type: "text", text: "hello from phone" }, 1, { receipt: "opaque", epoch: 3n });
    expect(entry).toHaveValue("hello from phone");
  });

  it("isolates the rendered frame from its child click handlers", () => {
    const sendInput = vi.fn();
    const frame = <canvas aria-label="Browser frame" onClick={sendInput} />;
    const { rerender } = render(<BrowserPane session={session} frame={frame} />);
    fireEvent.click(screen.getByLabelText("Browser frame"));
    expect(sendInput).not.toHaveBeenCalled();

    rerender(<BrowserPane session={{ ...session, state: "controller", controller: true, controlReceipt: "opaque", sessionEpoch: 3n }} frame={frame} />);
    fireEvent.click(screen.getByLabelText("Browser frame"));
    expect(sendInput).not.toHaveBeenCalled();
  });

  it("sends one bounded drag to the shared Chrome document and never holds the remote button", async () => {
    const onInput = vi.fn(async (_input: BrowserSurfaceInput) => undefined);
    const controlled = { ...session, mode: "user-attached" as const, state: "controller" as const, controller: true, controlReceipt: "opaque", sessionEpoch: 3n, inputSource: "a".repeat(32) };
    render(<BrowserPane session={controlled} frame={<canvas />} onInput={onInput} />);
    const surface = screen.getByLabelText("Live browser surface");
    vi.spyOn(surface, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 100, 100));
    const start = { pointerType: "mouse", pointerId: 1, clientX: 50, clientY: 30, button: 0 };
    fireEvent.pointerDown(surface, start);
    fireEvent.pointerMove(surface, { ...start, clientX: 80, buttons: 1 });
    expect(onInput).not.toHaveBeenCalled();
    fireEvent.pointerUp(surface, { ...start, clientX: 80 });
    await waitFor(() => expect(onInput).toHaveBeenCalledOnce());
    expect(onInput.mock.calls.at(0)?.[0]).toEqual({ type: "pointer", phase: "drag", button: "left", x: 50, y: 5, x2: 80, y2: 5 });
  });

  it.each(["mouse", "touch"])("sends one atomic shared Chrome click from %s", async pointerType => {
    const onInput = vi.fn(async (_input: BrowserSurfaceInput) => undefined);
    const controlled = { ...session, mode: "user-attached" as const, state: "controller" as const, controller: true, controlReceipt: "opaque", sessionEpoch: 3n, inputSource: "a".repeat(32) };
    render(<BrowserPane session={controlled} frame={<canvas />} onInput={onInput} />);
    const surface = screen.getByLabelText("Live browser surface");
    vi.spyOn(surface, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 100, 100));
    const tap = { pointerType, pointerId: 1, clientX: 50, clientY: 30, button: 0 };
    fireEvent.pointerDown(surface, tap);
    expect(onInput).not.toHaveBeenCalled();
    fireEvent.pointerUp(surface, tap);
    await waitFor(() => expect(onInput).toHaveBeenCalledOnce());
    expect(onInput).toHaveBeenCalledWith({ type: "pointer", phase: "click", button: "left", x: 50, y: 5 }, 1,
      { receipt: "opaque", epoch: 3n }, expect.objectContaining({ viewport: session.viewport, inputSource: controlled.inputSource }));
  });

  it("accepts the next shared click after capture loss and handles Shift released before the letter", async () => {
    const onInput = vi.fn(async (_input: BrowserSurfaceInput) => undefined);
    const controlled = { ...session, mode: "user-attached" as const, state: "controller" as const, controller: true, controlReceipt: "opaque", sessionEpoch: 3n };
    render(<BrowserPane session={controlled} frame={<canvas />} onInput={onInput} />);
    const surface = screen.getByLabelText("Live browser surface");
    vi.spyOn(surface, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 100, 100));
    const tap = { pointerType: "mouse", pointerId: 2, clientX: 50, clientY: 30, button: 0 };
    fireEvent.pointerDown(surface, { ...tap, clientX: 10 });
    fireEvent.lostPointerCapture(surface, tap);
    fireEvent.pointerDown(surface, tap);
    fireEvent.pointerUp(surface, tap);
    for (let i = 0; i < 2; i++) {
      fireEvent.keyDown(surface, { key: "Shift", code: "ShiftLeft", shiftKey: true });
      fireEvent.keyDown(surface, { key: "A", code: "KeyA", shiftKey: true });
      fireEvent.keyUp(surface, { key: "Shift", code: "ShiftLeft" });
      fireEvent.keyUp(surface, { key: "a", code: "KeyA" });
    }
    await waitFor(() => expect(onInput.mock.calls.map(([event]) => event)).toEqual([
      { type: "pointer", phase: "click", button: "left", x: 50, y: 5 },
      { type: "text", text: "A" }, { type: "text", text: "A" },
    ]));
  });

  it("maps HiDPI frame coordinates and queues typed input under the opaque lease epoch", async () => {
    const onInput = vi.fn(async (_input: BrowserSurfaceInput) => undefined);
    const controlled = { ...session, state: "controller" as const, controller: true, controlReceipt: "opaque", sessionEpoch: 3n };
    render(<BrowserPane session={controlled} frame={<canvas aria-label="Browser frame" />} onInput={onInput} />);
    const surface = screen.getByLabelText("Live browser surface");
    vi.spyOn(surface, "getBoundingClientRect").mockReturnValue({ left: 0, top: 0, right: 100, bottom: 100, width: 100, height: 100, x: 0, y: 0, toJSON: () => ({}) });
    fireEvent.pointerDown(surface, { pointerId: 4, clientX: 50, clientY: 30, button: 0 });
    expect(surface).toHaveFocus();
    await waitFor(() => expect(onInput).toHaveBeenCalledOnce());
    expect(onInput).toHaveBeenCalledWith({ type: "pointer", phase: "down", button: "left", x: 50, y: 5, modifiers: [] }, 1, { receipt: "opaque", epoch: 3n }, expect.objectContaining({ viewport: { width: 100, height: 50 } }));
  });

  it("releases held keys and pointer buttons when the live surface loses focus", async () => {
    const onInput = vi.fn(async (_input: BrowserSurfaceInput) => undefined);
    const controlled = { ...session, state: "controller" as const, controller: true, controlReceipt: "opaque", sessionEpoch: 3n };
    render(<BrowserPane session={controlled} frame={<canvas aria-label="Browser frame" />} onInput={onInput} />);
    const surface = screen.getByLabelText("Live browser surface");
    vi.spyOn(surface, "getBoundingClientRect").mockReturnValue({ left: 0, top: 0, right: 100, bottom: 100, width: 100, height: 100, x: 0, y: 0, toJSON: () => ({}) });
    fireEvent.keyDown(surface, { key: "Shift" });
    fireEvent.pointerDown(surface, { pointerId: 9, clientX: 50, clientY: 30, button: 0 });
    fireEvent.blur(surface);
    await waitFor(() => expect(onInput).toHaveBeenCalledTimes(4));
    expect(onInput.mock.calls.map(([input]) => input)).toEqual([
      { type: "key", phase: "down", key: "Shift", modifiers: [] },
      { type: "pointer", phase: "down", button: "left", x: 50, y: 5, modifiers: [] },
      { type: "key", phase: "up", key: "Shift", modifiers: [] },
      { type: "pointer", phase: "up", button: "left", x: 50, y: 5 },
    ]);
  });

  it("merges a moving touch swipe while a previous input waits for the browser", async () => {
    let finish!: () => void;
    const onInput = vi.fn<(input: BrowserSurfaceInput) => Promise<void>>()
      .mockImplementationOnce(() => new Promise<void>((resolve) => { finish = resolve; }))
      .mockResolvedValue(undefined);
    const controlled = { ...session, state: "controller" as const, controller: true, controlReceipt: "opaque", sessionEpoch: 3n };
    render(<BrowserPane session={controlled} frame={<canvas />} onInput={onInput} />);
    const surface = screen.getByLabelText("Live browser surface");
    vi.spyOn(surface, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 100, 100));
    const finger = { pointerId: 4, pointerType: "touch", isPrimary: true, button: 0, clientX: 50, clientY: 65 };
    fireEvent.pointerDown(surface, finger);
    fireEvent.pointerMove(surface, { ...finger, clientY: 55 });
    await waitFor(() => expect(onInput).toHaveBeenCalledOnce());
    const clock = vi.spyOn(Date, "now");
    try {
      for (let i = 1; i <= 10; i++) {
        clock.mockReturnValue(Date.now() + 40);
        fireEvent.pointerMove(surface, { ...finger, clientX: 50 + i % 2, clientY: 55 - i * 2 });
      }
      fireEvent.pointerUp(surface, { ...finger, clientY: 35 });
    } finally { clock.mockRestore(); }
    finish();
    await waitFor(() => expect(onInput).toHaveBeenCalledTimes(2));
    expect(onInput.mock.calls.map(([input]) => input)).toMatchObject([
      { type: "wheel", y: 40, deltaY: 10 },
      { type: "wheel", y: 40, deltaY: 20, deltaX: 0 },
    ]);
  });

  it("merges queued wheel events without delaying the following pointer press", async () => {
    let finishFirst!: () => void;
    const onInput = vi.fn<(input: BrowserSurfaceInput) => Promise<void>>()
      .mockImplementationOnce(() => new Promise<void>((resolve) => { finishFirst = resolve; }))
      .mockResolvedValue(undefined);
    const controlled = { ...session, state: "controller" as const, controller: true, controlReceipt: "opaque", sessionEpoch: 3n };
    render(<BrowserPane session={controlled} frame={<canvas aria-label="Browser frame" />} onInput={onInput} />);
    const surface = screen.getByLabelText("Live browser surface");
    vi.spyOn(surface, "getBoundingClientRect").mockReturnValue({ left: 0, top: 0, right: 100, bottom: 100, width: 100, height: 100, x: 0, y: 0, toJSON: () => ({}) });
    const wheel = { clientX: 50, clientY: 30, deltaY: 8 };
    fireEvent.wheel(surface, wheel);
    await waitFor(() => expect(onInput).toHaveBeenCalledTimes(1));
    for (let index = 0; index < 80; index += 1) fireEvent.wheel(surface, { ...wheel, clientX: 50 + index % 2 });
    fireEvent.pointerDown(surface, { pointerId: 4, clientX: 50, clientY: 30, button: 0 });
    fireEvent.wheel(surface, { ...wheel, deltaY: -8 });
    finishFirst();
    await waitFor(() => expect(onInput).toHaveBeenCalledTimes(4));
    expect(onInput.mock.calls.map(([input]) => input)).toMatchObject([
      { type: "wheel", deltaY: 8 },
      { type: "wheel", deltaY: 640 },
      { type: "pointer", phase: "down" },
      { type: "wheel", deltaY: -8 },
    ]);
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("batches workspace Chrome typing behind a slow input without crossing a shortcut", async () => {
    let finishFirst!: () => void;
    const onInput = vi.fn<(input: BrowserSurfaceInput) => Promise<void>>()
      .mockImplementationOnce(() => new Promise<void>((resolve) => { finishFirst = resolve; }))
      .mockResolvedValue(undefined);
    const controlled = { ...session, mode: "user-attached" as const, association: { source: "workspace-target" as const, verified: true },
      state: "controller" as const, controller: true, controlReceipt: "opaque", sessionEpoch: 3n };
    render(<BrowserPane session={controlled} frame={<canvas />} onInput={onInput} />);
    const surface = screen.getByLabelText("Live browser surface");
    const type = (key: string) => {
      fireEvent.keyDown(surface, { key });
      fireEvent.keyUp(surface, { key });
    };
    type("a");
    await waitFor(() => expect(onInput).toHaveBeenCalledOnce());
    for (const key of "b".repeat(80)) type(key);
    type("Enter");
    type("c");
    finishFirst();
    await waitFor(() => expect(onInput).toHaveBeenCalledTimes(4));
    expect(onInput.mock.calls.map(([input]) => input)).toMatchObject([
      { text: "a" }, { text: "b".repeat(80) }, { key: "Enter" }, { text: "c" },
    ]);
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("sends immediately on a new grant while the previous grant is stalled", async () => {
    let finishFirst!: () => void;
    const onInput = vi.fn<(input: BrowserSurfaceInput) => Promise<void>>()
      .mockImplementationOnce(() => new Promise<void>((resolve) => { finishFirst = resolve; }))
      .mockResolvedValue(undefined);
    const controlled = { ...session, state: "controller" as const, controller: true, controlReceipt: "opaque", sessionEpoch: 3n };
    const { rerender } = render(<BrowserPane session={controlled} frame={<canvas />} onInput={onInput} />);
    const surface = screen.getByLabelText("Live browser surface");
    fireEvent.keyDown(surface, { key: "a" });
    fireEvent.keyUp(surface, { key: "a" });
    await waitFor(() => expect(onInput).toHaveBeenCalledOnce());
    rerender(<BrowserPane session={{ ...controlled, sessionEpoch: 4n }} frame={<canvas />} onInput={onInput} />);
    fireEvent.keyDown(surface, { key: "b" });
    await waitFor(() => expect(onInput).toHaveBeenCalledTimes(2));
    finishFirst();
    fireEvent.keyUp(surface, { key: "b" });
    await waitFor(() => expect(onInput).toHaveBeenCalledTimes(3));
    expect(onInput.mock.calls.map(([input]) => input)).toMatchObject([
      { key: "a", phase: "down" }, { key: "b", phase: "down" }, { key: "b", phase: "up" },
    ]);
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("returns a held attachment pointer to its original source across a same-size tab switch", async () => {
    const onInput = vi.fn(async (_input: BrowserSurfaceInput) => undefined);
    const controlled = { ...session, state: "controller" as const, controller: true, controlReceipt: "opaque", sessionEpoch: 3n, inputSource: "a".repeat(32) };
    const frame = <canvas />;
    const { rerender } = render(<BrowserPane session={controlled} frame={frame} onInput={onInput} />);
    const surface = screen.getByLabelText("Live browser surface");
    vi.spyOn(surface, "getBoundingClientRect").mockReturnValue({ left: 0, top: 0, right: 100, bottom: 100, width: 100, height: 100, x: 0, y: 0, toJSON: () => ({}) });
    fireEvent.pointerDown(surface, { pointerId: 4, clientX: 50, clientY: 30, button: 0 });
    await waitFor(() => expect(onInput).toHaveBeenCalledOnce());
    rerender(<BrowserPane session={{ ...controlled, inputSource: "b".repeat(32) }} frame={frame} onInput={onInput} />);
    expect(surface).toHaveAttribute("aria-disabled", "false");
    fireEvent.pointerUp(surface, { pointerId: 4, clientX: 80, clientY: 90, button: 0 });
    await waitFor(() => expect(onInput).toHaveBeenCalledTimes(2));
    expect(onInput).toHaveBeenLastCalledWith({ type: "pointer", phase: "up", button: "left", x: 50, y: 5, modifiers: [] }, 2, { receipt: "opaque", epoch: 3n }, { viewport: { width: 100, height: 50 }, inputSource: "a".repeat(32) });
  });

  it("refuses to stream text after the viewed tab changes", async () => {
    const onInput = vi.fn(async (_input: BrowserSurfaceInput) => undefined);
    const controlled = { ...session, state: "controller" as const, controller: true, controlReceipt: "opaque", sessionEpoch: 3n, inputSource: "a".repeat(32) };
    const { rerender } = render(<BrowserPane session={controlled} onInput={onInput} />);
    fireEvent.click(screen.getByRole("button", { name: "Type text" }));
    const text = screen.getByRole("textbox", { name: "Text to enter in browser" });
    rerender(<BrowserPane session={{ ...controlled, inputSource: "b".repeat(32) }} onInput={onInput} />);
    fireEvent.change(text, { target: { value: "keep this draft" } });
    expect(screen.getByRole("alert")).toHaveTextContent(/active browser tab changed/);
    expect(text).toHaveValue("keep this draft");
    expect(onInput).not.toHaveBeenCalled();
  });

  it("sends pointer-up at the clipped content edge when capture cancels outside the frame", async () => {
    const onInput = vi.fn(async (_input: BrowserSurfaceInput) => undefined);
    const controlled = { ...session, state: "controller" as const, controller: true, controlReceipt: "opaque", sessionEpoch: 3n };
    render(<BrowserPane session={controlled} frame={<canvas aria-label="Browser frame" />} onInput={onInput} />);
    const surface = screen.getByLabelText("Live browser surface");
    vi.spyOn(surface, "getBoundingClientRect").mockReturnValue({ left: 0, top: 0, right: 100, bottom: 100, width: 100, height: 100, x: 0, y: 0, toJSON: () => ({}) });
    fireEvent.pointerDown(surface, { pointerId: 4, clientX: 50, clientY: 30, button: 0 });
    fireEvent.pointerCancel(surface, { pointerId: 4, clientX: -20, clientY: 10, button: -1 });
    await waitFor(() => expect(onInput).toHaveBeenCalledTimes(2));
    expect(onInput.mock.calls.map(([input]) => input)).toEqual([
      { type: "pointer", phase: "down", button: "left", x: 50, y: 5, modifiers: [] },
      { type: "pointer", phase: "up", button: "left", x: 0, y: 0, modifiers: [] },
    ]);
  });

  it("bounds and transfers clipboard text only under the current controller grant", async () => {
    const previousClipboard = navigator.clipboard;
    const readText = vi.fn(async () => "private clipboard value");
    const writeText = vi.fn(async () => undefined);
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: { readText, writeText } });
    try {
      const controlled = { ...session, state: "controller" as const, controller: true, controlReceipt: "opaque", sessionEpoch: 3n, capabilities: { ...session.capabilities, clipboard: true } };
      const onPasteToBrowser = vi.fn(async (_text: string, _order: number, _lease: { receipt: string; epoch: bigint }) => undefined);
      const onCopyFromBrowser = vi.fn(async () => "browser clipboard value");
      render(<BrowserPane session={controlled} onPasteToBrowser={onPasteToBrowser} onCopyFromBrowser={onCopyFromBrowser} />);
      fireEvent.click(screen.getByRole("button", { name: "Send text" }));
      await waitFor(() => expect(onPasteToBrowser).toHaveBeenCalledOnce());
      expect(onPasteToBrowser).toHaveBeenCalledWith("private clipboard value", 1, { receipt: "opaque", epoch: 3n });
      fireEvent.click(screen.getByRole("button", { name: "Copy text" }));
      await waitFor(() => expect(writeText).toHaveBeenCalledWith("browser clipboard value"));
      expect(screen.queryByText(/private clipboard value|browser clipboard value/)).not.toBeInTheDocument();
    } finally {
      Object.defineProperty(navigator, "clipboard", { configurable: true, value: previousClipboard });
    }
  });
});
