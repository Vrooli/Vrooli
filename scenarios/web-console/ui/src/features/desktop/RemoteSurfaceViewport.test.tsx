import { act, fireEvent, screen } from "@testing-library/react";
import { renderWithProviders as render } from "../../test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { strings } from "../../consts/strings";
import { RemoteSurfaceViewport } from "./RemoteSurfaceViewport";

const size = { width: 1920, height: 1080 };
const viewport = () => screen.getByTestId("remote-desktop-screen");
const zoom = () => screen.getByLabelText(strings.desktopViewport.zoomLevel);
const pointer = (type: "pointerDown" | "pointerMove" | "pointerUp" | "pointerCancel", surface: HTMLElement, id: number, x: number, y: number, pointerType = "touch") => {
  fireEvent[type](surface, { pointerId: id, pointerType, clientX: x, clientY: y, button: 0 });
};
const tap = (surface: HTMLElement, x: number, y: number) => {
  pointer("pointerDown", surface, 1, x, y);
  pointer("pointerUp", surface, 1, x, y);
};
const advance = (milliseconds: number) => act(() => { vi.advanceTimersByTime(milliseconds); });

beforeEach(() => {
  vi.useFakeTimers();
  vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockReturnValue({
    x: 0, y: 0, width: 480, height: 270, left: 0, top: 0, right: 480, bottom: 270,
    toJSON: () => ({}),
  });
});
afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

describe("RemoteSurfaceViewport", () => {
  it("maps a direct single tap and keeps a double tap entirely local", () => {
    const input = vi.fn();
    render(<RemoteSurfaceViewport frameSize={size} controller mode="direct" onInput={input} />);
    expect(zoom()).toHaveTextContent("25%");
    tap(viewport(), 110, 90);
    expect(input).not.toHaveBeenCalled();
    advance(280);
    expect(input.mock.calls.map(([event]) => event)).toEqual([
      { type: "pointer", phase: "down", button: "left", x: 440, y: 360 },
      { type: "pointer", phase: "up", button: "left", x: 440, y: 360 },
    ]);

    input.mockClear();
    tap(viewport(), 110, 90);
    advance(100);
    tap(viewport(), 110, 90);
    advance(280);
    expect(zoom()).toHaveTextContent("100%");
    expect(input).not.toHaveBeenCalled();
  });

  it("supports local pan and zoom with a viewer lease", () => {
    const input = vi.fn();
    render(<RemoteSurfaceViewport frameSize={size} controller={false} mode="direct" onInput={input} />);
    tap(viewport(), 240, 135);
    tap(viewport(), 240, 135);
    expect(zoom()).toHaveTextContent("100%");
    fireEvent.wheel(viewport(), { clientX: 240, clientY: 135, deltaY: -100, ctrlKey: true });
    expect(zoom()).toHaveTextContent("122%");
    expect(input).not.toHaveBeenCalled();
  });

  it("sends a mouse drag through the remote and keeps the explicit pan tool local", () => {
    const input = vi.fn();
    render(<RemoteSurfaceViewport frameSize={size} controller mode="direct" onInput={input} />);
    fireEvent.click(screen.getByRole("button", { name: "100%" }));
    pointer("pointerDown", viewport(), 5, 120, 100, "mouse");
    pointer("pointerMove", viewport(), 5, 160, 100, "mouse");
    advance(32);
    pointer("pointerCancel", viewport(), 5, 160, 100, "mouse");
    expect(input.mock.calls.map(([event]) => event.phase)).toEqual(["down", "move", "up"]);
    expect(input.mock.lastCall?.[0]).toMatchObject({ x: 880, y: 505 });

    input.mockClear();
    fireEvent.click(screen.getByRole("button", { name: strings.desktopViewport.panView }));
    pointer("pointerDown", viewport(), 5, 120, 100, "mouse");
    pointer("pointerMove", viewport(), 5, 160, 100, "mouse");
    pointer("pointerUp", viewport(), 5, 160, 100, "mouse");
    expect(input).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: strings.desktopViewport.panView }));
    pointer("pointerDown", viewport(), 5, 120, 100, "mouse");
    expect(input.mock.lastCall?.[0]).toMatchObject({ phase: "down", x: 800, y: 505 });
  });

  it("shares a trackpad cursor with the screen, scrolls and right-clicks without dragging", () => {
    const input = vi.fn();
    render(<RemoteSurfaceViewport frameSize={size} controller mode="trackpad" onInput={input} />);
    const trackpad = screen.getByRole("group", { name: "Desktop trackpad" });
    pointer("pointerDown", trackpad, 1, 100, 100);
    pointer("pointerMove", trackpad, 1, 115, 100);
    advance(32);
    pointer("pointerUp", trackpad, 1, 115, 100);
    const move = input.mock.lastCall?.[0];
    expect(move).toMatchObject({ type: "pointer", phase: "move" });
    expect(move.x).toBeGreaterThan(960);

    pointer("pointerDown", trackpad, 1, 110, 100);
    pointer("pointerDown", trackpad, 2, 160, 100);
    pointer("pointerMove", trackpad, 1, 110, 70);
    pointer("pointerMove", trackpad, 2, 160, 70);
    expect(input.mock.lastCall?.[0]).toMatchObject({ type: "wheel", x: move.x, y: move.y, deltaY: 30 });
    pointer("pointerUp", trackpad, 1, 110, 70);
    pointer("pointerUp", trackpad, 2, 160, 70);

    pointer("pointerDown", trackpad, 1, 120, 100);
    advance(520);
    pointer("pointerUp", trackpad, 1, 120, 100);
    expect(input.mock.calls.slice(-2).map(([event]) => event)).toEqual([
      { ...move, phase: "down", button: "right" }, { ...move, phase: "up", button: "right" },
    ]);
  });

  it("discards a delayed tap when the interaction lease changes", () => {
    const input = vi.fn();
    const { rerender } = render(<RemoteSurfaceViewport frameSize={size} controller mode="direct" interactionKey="first" onInput={input} />);
    tap(viewport(), 110, 90);
    rerender(<RemoteSurfaceViewport frameSize={size} controller mode="direct" interactionKey="second" onInput={input} />);
    advance(600);
    expect(input).not.toHaveBeenCalled();
  });

  it("retains Tab for focus navigation and Escape for the enclosing viewer", () => {
    const keyboard = vi.fn();
    render(<RemoteSurfaceViewport frameSize={size} controller mode="direct" onKeyInput={keyboard} />);
    expect(fireEvent.keyDown(viewport(), { key: "Tab" })).toBe(true);
    expect(fireEvent.keyDown(viewport(), { key: "Escape" })).toBe(true);
    expect(fireEvent.keyDown(viewport(), { key: "ArrowDown" })).toBe(false);
    expect(keyboard).toHaveBeenCalledTimes(1);
  });
});
