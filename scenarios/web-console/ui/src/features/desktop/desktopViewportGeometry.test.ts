import { describe, expect, it } from "vitest";
import {
  constrainDesktopView, desktopFrameBounds, desktopFrameSize, desktopPresetView, keepDesktopCursorVisible,
  mapViewportPoint, projectViewportPoint, zoomDesktopView,
} from "./desktopViewportGeometry";

const display = { width: 1_920, height: 1_080 };
const frame = desktopFrameSize({ width: 960, height: 540 }, display);
const screen = { width: 960, height: 540 };

describe("desktop viewport geometry", () => {
  it.each([.5, 1, 2])("round trips desktop pixels at %s scale with clamped pan", (scale) => {
    const view = constrainDesktopView(screen, frame, { scale, x: 220, y: -170 });
    const expected = { x: 870, y: 600 };
    const point = projectViewportPoint(expected, desktopFrameBounds(screen, frame, view), display);
    expect(mapViewportPoint(point, screen, frame, view, display)).toEqual(expected);
  });

  it("fits and fills separately while actual size uses logical desktop pixels", () => {
    const portrait = { width: 400, height: 600 };
    expect(desktopPresetView(portrait, frame, "fit").scale).toBeCloseTo(400 / 1920);
    expect(desktopPresetView(portrait, frame, "fill").scale).toBeCloseTo(600 / 1080);
    expect(desktopPresetView(portrait, frame, "actual").scale).toBe(1);
    expect(mapViewportPoint({ x: 200, y: 50 }, portrait, frame, desktopPresetView(portrait, frame, "fit"), display)).toBeUndefined();
  });

  it("preserves the owner's point under an offset zoom and moving pinch midpoint", () => {
    const initial = { scale: 1, x: -100, y: 80 };
    const anchor = { x: 270, y: 360 };
    const destination = { x: 325, y: 305 };
    const zoomed = zoomDesktopView(screen, frame, initial, 2, anchor, destination);
    expect(mapViewportPoint(destination, screen, frame, zoomed, display)).toEqual(
      mapViewportPoint(anchor, screen, frame, initial, display),
    );
  });

  it("limits pan to the available image and brings a relative pointer back into view", () => {
    const atActual = { scale: 1, x: 0, y: 0 };
    const cursor = { x: 1_920 - 1, y: 1_080 - 1 };
    const view = keepDesktopCursorVisible(screen, frame, display, atActual, cursor);
    const projected = projectViewportPoint(cursor, desktopFrameBounds(screen, frame, view), display);
    expect(view).toEqual({ scale: 1, x: -480, y: -270 });
    expect(projected).toEqual({ x: 959.5, y: 539.5 });
    expect(mapViewportPoint({ x: -15, y: -10 }, screen, frame, view, display, true)).toEqual({ x: 945, y: 530 });
  });
});
