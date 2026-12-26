import { describe, expect, it } from "vitest";
import {
  FULL_SURFACE,
  clampSurfaceBands,
  normalizeSurface,
  surfaceChromeBands,
  surfaceFromTerminalRect,
  surfaceTerminalRegion,
  surfaceToWire,
  surfacesEqual,
  type LeaderSurface,
} from "./leaderSurface";

describe("normalizeSurface", () => {
  it("rejects a frame without usable geometry", () => {
    expect(normalizeSurface(null)).toBeNull();
    expect(normalizeSurface("sidebar")).toBeNull();
    expect(normalizeSurface({ tx: 0, ty: 0 })).toBeNull();
    expect(normalizeSurface({ tx: 0, ty: 0, tw: 0, th: 1 })).toBeNull();
    expect(normalizeSurface({ tx: 0, ty: 0, tw: 1, th: Number.NaN })).toBeNull();
  });

  it("clamps a rect that overhangs the viewport", () => {
    const surface = normalizeSurface({ tx: 0.2, ty: 0, tw: 1.4, th: 1 })!;
    expect(surface.tw).toBeCloseTo(0.8, 6);
    expect(surface.th).toBeCloseTo(1, 6);
  });

  it("keeps only known chrome kinds and normalizes the view", () => {
    const surface = normalizeSurface({ tx: 0, ty: 0, tw: 1, th: 1, chrome: ["panel", "bogus", "sidebar"], view: "messages" })!;
    expect(surface.view).toBe("messages");
    expect(surface.chrome).toEqual(["sidebar", "panel"]);
  });

  it("treats an unknown view as terminal and drops empty chrome", () => {
    const surface = normalizeSurface({ tx: 0, ty: 0, tw: 1, th: 1, view: "chat" })!;
    expect(surface.view).toBe("terminal");
    expect(surface.chrome).toEqual([]);
  });

  it("reads a declared screen aspect and drops a nonsense one", () => {
    expect(normalizeSurface({ tx: 0, ty: 0, tw: 1, th: 1, aspect: 1.78 })!.aspect).toBeCloseTo(1.78, 6);
    expect(normalizeSurface({ tx: 0, ty: 0, tw: 1, th: 1, aspect: -3 })!.aspect).toBe(0);
    expect(normalizeSurface({ tx: 0, ty: 0, tw: 1, th: 1 })!.aspect).toBe(0);
  });
});

describe("surfaceFromTerminalRect", () => {
  const viewport = { width: 1000, height: 800 };

  it("reports a full surface when the terminal fills the viewport", () => {
    const surface = surfaceFromTerminalRect({ left: 0, top: 0, right: 1000, bottom: 800 }, viewport, "terminal");
    expect(surface).toEqual({ ...FULL_SURFACE, view: "terminal" });
  });

  it("names each band by the viewport edge it sits against", () => {
    const surface = surfaceFromTerminalRect(
      { left: 180, top: 44, right: 700, bottom: 720 },
      viewport,
      "terminal",
    );
    expect(surface.chrome).toEqual(["sidebar", "panel", "header", "composer"]);
    expect(surface.tx).toBeCloseTo(0.18, 6);
    expect(surface.ty).toBeCloseTo(0.055, 6);
    expect(surface.tw).toBeCloseTo(0.52, 6);
  });

  it("ignores a sliver narrower than the band floor", () => {
    // A 4px inset is pane padding, not a sidebar.
    const surface = surfaceFromTerminalRect({ left: 4, top: 2, right: 996, bottom: 798 }, viewport, "terminal");
    expect(surface.chrome).toEqual([]);
  });

  it("falls back to a full surface for a collapsed rect", () => {
    const surface = surfaceFromTerminalRect({ left: 10, top: 10, right: 10, bottom: 10 }, viewport, "messages");
    expect(surface).toEqual({ ...FULL_SURFACE, view: "messages" });
  });

  it("carries the screen aspect through to the surface", () => {
    const surface = surfaceFromTerminalRect({ left: 0, top: 0, right: 1000, bottom: 800 }, viewport, "terminal", 1.6);
    expect(surface.aspect).toBeCloseTo(1.6, 6);
  });
});

describe("surface projection", () => {
  const box = { x: 100, y: 50, width: 400, height: 300 };
  const surface: LeaderSurface = {
    view: "terminal",
    tx: 0.25,
    ty: 0.1,
    tw: 0.5,
    th: 0.8,
    aspect: 1.6,
    chrome: ["sidebar", "panel", "header", "composer"],
  };

  it("projects the terminal rect into the box", () => {
    expect(surfaceTerminalRegion(surface, box)).toEqual({ x: 200, y: 80, width: 200, height: 240 });
  });

  it("derives each chrome band as the complement of the terminal", () => {
    const bands = surfaceChromeBands(surface, box);
    expect(bands.sidebar).toEqual({ x: 100, y: 50, width: 100, height: 300 });
    expect(bands.panel).toEqual({ x: 400, y: 50, width: 100, height: 300 });
    expect(bands.header).toEqual({ x: 200, y: 50, width: 200, height: 30 });
    expect(bands.composer).toEqual({ x: 200, y: 320, width: 200, height: 30 });
  });
});

describe("clampSurfaceBands", () => {
  it("caps a wide side panel and a tall composer while keeping the declared kinds and aspect", () => {
    const clamped = clampSurfaceBands({
      view: "terminal", tx: 0.3, ty: 0.1, tw: 0.4, th: 0.7, aspect: 1.7,
      chrome: ["sidebar", "panel", "header", "composer"],
    });
    expect(clamped.tx).toBeCloseTo(0.2, 6);
    expect(1 - (clamped.tx + clamped.tw)).toBeCloseTo(0.22, 6);
    expect(clamped.ty).toBeCloseTo(0.08, 6);
    expect(1 - (clamped.ty + clamped.th)).toBeCloseTo(0.1, 6);
    expect(clamped.chrome).toEqual(["sidebar", "panel", "header", "composer"]);
    expect(clamped.aspect).toBe(1.7);
  });

  it("leaves a surface already inside the caps unchanged", () => {
    const surface: LeaderSurface = { view: "terminal", tx: 0.1, ty: 0.04, tw: 0.7, th: 0.9, aspect: 1.6, chrome: ["sidebar", "header"] };
    expect(clampSurfaceBands(surface)).toEqual(surface);
  });
});

describe("wire serialization", () => {
  it("drops empty chrome and rounds fractions", () => {
    expect(surfaceToWire({ ...FULL_SURFACE })).toEqual({ view: "terminal", tx: 0, ty: 0, tw: 1, th: 1 });
    expect(surfaceToWire({ view: "terminal", tx: 0.123456, ty: 0, tw: 1, th: 1, aspect: 1.5, chrome: ["sidebar"] })).toEqual({
      view: "terminal",
      tx: 0.1235,
      ty: 0,
      tw: 1,
      th: 1,
      aspect: 1.5,
      chrome: ["sidebar"],
    });
  });

  it("compares structurally, treating two nulls as equal", () => {
    expect(surfacesEqual(null, null)).toBe(true);
    expect(surfacesEqual(null, FULL_SURFACE)).toBe(false);
    expect(surfacesEqual(FULL_SURFACE, { ...FULL_SURFACE })).toBe(true);
    expect(surfacesEqual(FULL_SURFACE, { ...FULL_SURFACE, chrome: ["sidebar"] })).toBe(false);
  });
});
