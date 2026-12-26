import { describe, expect, it } from "vitest";
import { DesktopTouchGesture, type DesktopTouchMode } from "./desktopTouchGesture";

const point = (x: number, y = 0) => ({ x, y });

describe("desktop touch gesture arbitration", () => {
  it("recognizes a stationary direct tap and keeps movement local", () => {
    const touch = new DesktopTouchGesture();
    touch.begin(1, point(50), "direct");
    expect(touch.move(1, point(53))).toBeUndefined();
    expect(touch.end(1, point(53))).toEqual({ type: "tap", point: point(53) });
    touch.begin(2, point(50), "direct");
    expect(touch.move(2, point(61))).toEqual({ type: "pan", delta: point(11) });
    expect(touch.end(2, point(61))).toBeUndefined();
  });

  it("moves the trackpad cursor freely and turns a stationary hold into a single right-click", () => {
    const touch = new DesktopTouchGesture();
    touch.begin(1, point(50), "trackpad");
    expect(touch.move(1, point(65))).toEqual({ type: "pointer", delta: point(15) });
    expect(touch.longPress()).toBeUndefined();
    touch.end(1, point(65));
    touch.begin(2, point(50), "trackpad");
    expect(touch.longPress()).toEqual({ type: "rightClick", point: point(50) });
    expect(touch.longPress()).toBeUndefined();
    expect(touch.end(2, point(50))).toBeUndefined();
  });

  it.each([["pan", "pan"], ["direct", "pan"], ["trackpad", "scroll"]] as const)(
    "arbitrates parallel two-finger travel in %s mode as %s rather than a pinch from a staggered event batch",
    (mode: DesktopTouchMode, expected: "pan" | "scroll") => {
      const touch = new DesktopTouchGesture();
      touch.begin(1, point(50), mode);
      touch.begin(2, point(90), mode);
      expect(touch.move(1, point(39))).toBeUndefined();
      expect(touch.move(2, point(79))).toMatchObject({ type: expected, delta: point(-11) });
      touch.end(1, point(39));
      expect(touch.move(2, point(65))).toBeUndefined();
      expect(touch.end(2, point(65))).toBeUndefined();
    },
  );

  it("locks a pinch to viewport zoom and rejects tap or remote wheel while it finishes", () => {
    const touch = new DesktopTouchGesture();
    touch.begin(1, point(50), "trackpad");
    touch.begin(2, point(90), "trackpad");
    expect(touch.move(1, point(30))).toBeUndefined();
    expect(touch.move(2, point(110))).toEqual({ type: "zoom", anchor: point(70), destination: point(70), factor: 2 });
    expect(touch.move(1, point(30, 50))).toMatchObject({ type: "zoom" });
    touch.cancel();
    expect(touch.move(2, point(125, 55))).toBeUndefined();
    expect(touch.end(2, point(125, 55))).toBeUndefined();
  });

  it("waits for a staggered parallel sample while still allowing a stationary pinch anchor", () => {
    const touch = new DesktopTouchGesture();
    touch.begin(1, point(50), "trackpad");
    touch.begin(2, point(90), "trackpad");
    expect(touch.move(1, point(20))).toBeUndefined();
    expect(touch.move(2, point(60))).toMatchObject({ type: "scroll", delta: point(-30) });
    touch.cancel();
    touch.begin(1, point(50), "trackpad");
    touch.begin(2, point(90), "trackpad");
    expect(touch.move(1, point(20))).toBeUndefined();
    expect(touch.settlePair()).toEqual({ type: "zoom", anchor: point(70), destination: point(55), factor: 1.75 });
  });

  it("uses one-finger travel as wheel in Scroll mode", () => {
    const touch = new DesktopTouchGesture();
    touch.begin(1, point(50, 80), "scroll");
    expect(touch.move(1, point(52, 40))).toEqual({ type: "scroll", delta: point(2, -40), point: point(50, 80) });
    expect(touch.end(1, point(52, 38))).toBeUndefined();
  });
});
