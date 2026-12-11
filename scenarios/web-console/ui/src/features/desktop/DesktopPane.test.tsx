import { setLocale } from "../../i18n";
import { act, fireEvent, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderWithProviders as render } from "../../test-utils";
import type { DesktopReadiness, DesktopSession } from "@vrooli/proto-types/device-control/v1/desktop/desktop_pb";
import { DesktopPane } from "./DesktopPane";

const ready = {
  state: 6, selectedDisplayId: "display-1", displays: [{ id: "display-1", width: 1920, height: 1080 }],
} as DesktopReadiness;
const viewer = {
  connectionState: "connected",
  controller: false,
  leaseId: "lease-1",
  leaseEpoch: 1n,
  selectedDisplayId: "display-1",
  codec: "VP8",
} as DesktopSession;
const controllerAt = (ms: number) => ({
  ...viewer, controller: true, expiresAt: { seconds: BigInt(Math.floor(ms / 1000)), nanos: ms % 1000 * 1_000_000 },
}) as DesktopSession;
const frame = "data:image/jpeg;base64,ZmFrZS1qcGVn";

// These tests assert the user-facing English labels and announcements.
beforeEach(async () => { await setLocale("en"); });

describe("DesktopPane", () => {
  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it("offers explicit controller and viewer entry points once readiness is proven", () => {
    const onOpen = vi.fn();
    const onOpenViewer = vi.fn();
    render(<DesktopPane readiness={ready} onOpen={onOpen} onOpenViewer={onOpenViewer} />);

    fireEvent.click(screen.getByRole("button", { name: "Open with control" }));
    fireEvent.click(screen.getByRole("button", { name: "View only" }));
    expect(onOpen).toHaveBeenCalledOnce();
    expect(onOpenViewer).toHaveBeenCalledOnce();
    expect(screen.getByTestId("workspace-surface-pane")).toHaveAttribute("data-state", "ready");
    expect(screen.queryByRole("combobox", { name: "Display" })).not.toBeInTheDocument();
  });

  it("offers a real display selector only when the owner provides multiple displays", () => {
    const onSelectDisplay = vi.fn();
    const readiness = { ...ready, displays: [...ready.displays, { ...ready.displays[0], id: "extra", name: "Projector" }] } as DesktopReadiness;
    render(<DesktopPane readiness={readiness} onSelectDisplay={onSelectDisplay} />);
    const display = screen.getByRole("combobox", { name: "Display" });
    expect(display).toHaveValue("display-1");
    fireEvent.change(display, { target: { value: "extra" } });
    expect(onSelectDisplay).toHaveBeenCalledWith("extra");
  });

  it("keeps release, Done and confirmed revoke distinct", () => {
    const onReleaseControl = vi.fn();
    const onClose = vi.fn();
    const onRevoke = vi.fn();
    render(<DesktopPane readiness={ready} session={controllerAt(Date.now() + 60_000)} onReleaseControl={onReleaseControl} onClose={onClose} onRevoke={onRevoke} />);
    expect(screen.getByText("You have control")).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "Release control" }));
    fireEvent.click(screen.getByRole("button", { name: "Done" }));
    expect(onReleaseControl).toHaveBeenCalledOnce();
    expect(onClose).toHaveBeenCalledOnce();
    expect(onRevoke).not.toHaveBeenCalled();
    expect(screen.queryByRole("button", { name: /revoke/i })).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "More desktop options" }));
    fireEvent.click(screen.getByRole("button", { name: "Revoke…" }));
    expect(onRevoke).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    fireEvent.click(screen.getByRole("button", { name: "Revoke…" }));
    fireEvent.click(screen.getByRole("button", { name: "Revoke session" }));
    expect(onRevoke).toHaveBeenCalledOnce();
    expect(onClose).toHaveBeenCalledOnce();
  });

  it("refreshes blocked readiness and keeps a close escape after revocation", () => {
    const onRefresh = vi.fn();
    const onClose = vi.fn();
    const { rerender } = render(<DesktopPane readiness={{ state: 2, recovery: "Sign in to the desktop session." } as DesktopReadiness} onRefresh={onRefresh} />);
    fireEvent.click(screen.getByRole("button", { name: "Check readiness" }));
    expect(onRefresh).toHaveBeenCalledOnce();

    rerender(<DesktopPane readiness={ready} session={{ ...viewer, connectionState: "revoked" }} onClose={onClose} />);
    expect(screen.getByTestId("workspace-pane-state")).toHaveAttribute("data-pane-state", "revoked");
    expect(screen.getByText(/controller lease was revoked/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Close session" }));
    expect(onClose).toHaveBeenCalledOnce();
  });

  it("shares owner announcements and gives a viewer local view tools but no input deck", () => {
    const onInput = vi.fn();
    const onClipboardToDesktop = vi.fn();
    render(<DesktopPane readiness={ready} session={viewer} onInput={onInput} onClipboardToDesktop={onClipboardToDesktop} />);
    expect(screen.getByTestId("workspace-surface-pane")).toHaveAttribute("data-state", "observe");
    expect(screen.getByRole("status")).toHaveTextContent(/Remote desktop: Observe mode/);
    expect(screen.getByRole("button", { name: "Zoom in" })).toBeEnabled();
    expect(screen.queryByRole("group", { name: "Desktop input mode" })).not.toBeInTheDocument();
    fireEvent.pointerDown(screen.getByTestId("remote-desktop-screen"), { pointerId: 1, clientX: 10, clientY: 20 });
    expect(onInput).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "More desktop options" }));
    expect(screen.queryByRole("button", { name: "Copy to desktop clipboard" })).not.toBeInTheDocument();
    expect(screen.getByText("Connection details").closest("details")).not.toHaveAttribute("open");
    expect(screen.getByLabelText("Desktop transport statistics")).toHaveTextContent("VP8");
  });

  it("stops input at expiry and refuses controller input with an unknown deadline", () => {
    vi.useFakeTimers();
    const onKeyInput = vi.fn();
    const onRenew = vi.fn();
    const { rerender } = render(<DesktopPane readiness={ready} session={controllerAt(Date.now() + 1700)} onKeyInput={onKeyInput} onRenew={onRenew} />);
    expect(screen.getByLabelText("Time left on the desktop lease")).toHaveTextContent("0:02 left");
    fireEvent.click(screen.getByRole("button", { name: "Enter" }));
    expect(onKeyInput).toHaveBeenCalledOnce();

    act(() => { vi.advanceTimersByTime(1700); });
    expect(screen.getByText("Control expired")).toBeVisible();
    expect(screen.queryByRole("button", { name: "Enter" })).not.toBeInTheDocument();
    fireEvent.keyDown(screen.getByTestId("remote-desktop-screen"), { key: "ArrowDown" });
    expect(onKeyInput).toHaveBeenCalledOnce();
    fireEvent.click(screen.getByRole("button", { name: "Reopen with control" }));
    expect(onRenew).toHaveBeenCalledOnce();

    rerender(<DesktopPane readiness={ready} session={{ ...viewer, controller: true }} onKeyInput={onKeyInput} />);
    expect(screen.getByText("Control expiry unknown")).toBeVisible();
    expect(screen.queryByRole("button", { name: "Release control" })).not.toBeInTheDocument();
  });

  it("keeps the viewport and lease mounted and restores focus through fullscreen and Escape", () => {
    const onReleaseInput = vi.fn();
    const onKeyInput = vi.fn();
    render(<DesktopPane targetName="Fixture workstation" readiness={ready} frame={frame} session={controllerAt(Date.now() + 60_000)} onReleaseInput={onReleaseInput} onKeyInput={onKeyInput} />);
    const display = screen.getByRole("img", { name: "Selected desktop display" });
    const enter = screen.getByRole("button", { name: "Enter full screen" });
    fireEvent.click(enter);
    const dialog = screen.getByRole("dialog", { name: "Fixture workstation remote desktop" });
    expect(within(dialog).getByText("You have control")).toBeVisible();
    expect(within(dialog).getByRole("button", { name: "Release control" })).toBeVisible();
    expect(within(dialog).getByRole("img", { name: "Selected desktop display" })).toBe(display);
    fireEvent.keyDown(screen.getByTestId("remote-desktop-screen"), { key: "Escape" });
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Enter full screen" })).toHaveFocus();
    expect(screen.getByRole("img", { name: "Selected desktop display" })).toBe(display);
    expect(onReleaseInput).toHaveBeenCalled();
    expect(onKeyInput).not.toHaveBeenCalled();
  });

  it("covers locally and refuses concealed text when the owner cannot pause capture", () => {
    const onTypeText = vi.fn();
    render(<DesktopPane readiness={ready} session={controllerAt(Date.now() + 60_000)}
      frame={frame} onTypeText={onTypeText} />);
    fireEvent.click(screen.getByRole("button", { name: "Keyboard" }));
    fireEvent.click(screen.getByRole("button", { name: "Hide text" }));
    expect(screen.getByText("This desktop cannot confirm capture privacy. Private entry is unavailable.")).toBeVisible();
    expect(screen.getByText("Desktop preview hidden", { exact: true })).toBeVisible();
    expect(screen.getByLabelText("Type into the focused desktop field")).toBeDisabled();
    fireEvent.submit(screen.getByRole("form", { name: "Send text to the focused desktop field" }));
    expect(onTypeText).not.toHaveBeenCalled();
  });

  it("detaches the WebRTC display when the operator hides the local preview", () => {
    const stream = { id: "test-stream" } as MediaStream;
    render(<DesktopPane readiness={ready} session={viewer} mediaStream={stream} />);
    const display = () => screen.getByLabelText("Selected desktop display") as HTMLVideoElement;
    expect(display().srcObject).toBe(stream);
    fireEvent.click(screen.getByRole("button", { name: "More desktop options" }));
    fireEvent.click(screen.getByRole("button", { name: "Hide local preview" }));
    expect(screen.getByText("Local preview hidden. The desktop stream is still active.")).toBeVisible();
    expect(display().srcObject).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Show preview" }));
    expect(display().srcObject).toBe(stream);
  });

  it("keeps Tab and Escape local while sending regular hardware keys and one-shot modifiers", () => {
    const onKeyInput = vi.fn();
    render(<DesktopPane readiness={ready} session={controllerAt(Date.now() + 60_000)} onKeyInput={onKeyInput} />);
    const viewport = screen.getByTestId("remote-desktop-screen");
    expect(fireEvent.keyDown(viewport, { key: "Tab" })).toBe(true);
    expect(fireEvent.keyDown(viewport, { key: "Escape" })).toBe(true);
    expect(fireEvent.keyDown(viewport, { key: "ArrowDown" })).toBe(false);
    fireEvent.keyUp(viewport, { key: "ArrowDown" });
    fireEvent.click(screen.getByRole("button", { name: "Ctrl" }));
    fireEvent.click(screen.getByRole("button", { name: "Tab" }));
    expect(onKeyInput.mock.calls).toEqual([
      ["ArrowDown", "down", []], ["ArrowDown", "up", []], ["Tab", "press", ["Control"]],
    ]);
    expect(screen.getByRole("button", { name: "Ctrl" })).toHaveAttribute("aria-pressed", "false");
  });

  it("uses one keyboard strip, preserves native input focus, and repeats remote arrows", () => {
    vi.useFakeTimers();
    const onKeyInput = vi.fn();
    render(<DesktopPane readiness={ready} session={controllerAt(Date.now() + 60_000)}
      frame={frame} onKeyInput={onKeyInput} onTypeText={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: "Enter full screen" }));
    fireEvent.click(screen.getByRole("button", { name: "Keyboard" }));
    const toolbar = screen.getByTestId("desktop-keyboard-toolbar");
    expect(within(toolbar).getAllByTestId(/^toolbar-row-/)).toHaveLength(1);
    const overflow = within(toolbar).getByTestId("toolbar-overflow-strip");
    expect(overflow).toContainElement(screen.getByRole("button", { name: "Ctrl" }));
    expect(overflow).toHaveAttribute("role", "region");
    expect(overflow).toHaveAttribute("tabindex", "0");
    expect(overflow).toHaveAccessibleName("Additional toolbar controls");
    expect(screen.getAllByRole("button", { name: "Ctrl" })).toHaveLength(1);
    const field = screen.getByRole("textbox", { name: "Type into the focused desktop field" });
    expect(field).toHaveFocus();
    fireEvent.click(screen.getByRole("button", { name: "Ctrl" }));
    fireEvent.change(field, { target: { value: "C" } });
    fireEvent.submit(screen.getByRole("form", { name: "Send text to the focused desktop field" }));
    expect(onKeyInput.mock.calls).toEqual([["c", "press", ["Control"]]]);
    expect(field).toHaveValue("");

    const arrows = screen.getByRole("button", { name: "Arrow down" });
    fireEvent.pointerDown(arrows, { pointerType: "touch", pointerId: 1 });
    fireEvent.pointerCancel(arrows, { pointerType: "touch", pointerId: 1 });
    expect(onKeyInput.mock.calls).toHaveLength(1);
    fireEvent.pointerDown(arrows, { pointerType: "touch", pointerId: 2 });
    act(() => { vi.advanceTimersByTime(445); });
    fireEvent.pointerUp(arrows, { pointerType: "touch", pointerId: 2 });
    fireEvent.click(arrows, { detail: 1 });
    act(() => { vi.advanceTimersByTime(400); });
    expect(onKeyInput.mock.calls.slice(1)).toEqual([["ArrowDown", "press", []], ["ArrowDown", "press", []]]);
    expect(field).toHaveFocus();
  });
});
