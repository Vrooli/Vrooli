import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { DEFAULT_TEMPLATE } from "../templates/library";
import {
  DEFAULT_ENVIRONMENT,
  PREVIEW_ENVIRONMENT_STORAGE_KEY,
  applyThemeChoice,
  fixtureSurfaceFor,
  isDefaultEnvironment,
  paletteScheme,
  sanitizeEnvironment,
  shiftIntoView,
  simulationFilter,
  usePreviewEnvironment,
} from "./previewEnvironment";

describe("preview environment model", () => {
  beforeEach(() => window.localStorage.clear());
  afterEach(() => window.localStorage.clear());

  it("defaults to the surface's own look with nothing simulated", () => {
    const { result } = renderHook(() => usePreviewEnvironment());
    expect(result.current.value).toEqual(DEFAULT_ENVIRONMENT);
    expect(isDefaultEnvironment(result.current.value)).toBe(true);
    expect(simulationFilter(result.current.value)).toBe("");
  });

  it("persists across remounts and resets to the defaults", () => {
    const first = renderHook(() => usePreviewEnvironment());
    act(() => first.result.current.update({ theme: "light", vision: "tritanopia", blurPx: 4 }));
    first.unmount();

    const second = renderHook(() => usePreviewEnvironment());
    expect(second.result.current.value).toMatchObject({
      theme: "light",
      vision: "tritanopia",
      blurPx: 4,
    });
    act(() => second.result.current.reset());
    expect(second.result.current.value).toEqual(DEFAULT_ENVIRONMENT);
  });

  it("falls back axis by axis when storage holds something stale or hand-edited", () => {
    window.localStorage.setItem(
      PREVIEW_ENVIRONMENT_STORAGE_KEY,
      JSON.stringify({
        theme: "sepia",
        vision: "grayscale",
        blurPx: 99,
        direction: 5,
        textScale: 3,
      }),
    );
    const { result } = renderHook(() => usePreviewEnvironment());
    expect(result.current.value).toEqual({
      ...DEFAULT_ENVIRONMENT,
      vision: "grayscale",
      blurPx: 10,
    });
    expect(sanitizeEnvironment("nonsense")).toEqual(DEFAULT_ENVIRONMENT);
  });

  it("clamps blur on update and ignores unusable values", () => {
    const { result } = renderHook(() => usePreviewEnvironment());
    act(() => result.current.update({ blurPx: -5 }));
    expect(result.current.value.blurPx).toBe(0);
    act(() => result.current.update({ blurPx: Number.NaN }));
    expect(result.current.value.blurPx).toBe(0);
  });

  it("builds one filter chain for the human-only simulations", () => {
    expect(simulationFilter({ vision: "none", blurPx: 0 })).toBe("");
    expect(simulationFilter({ vision: "deuteranopia", blurPx: 0 })).toBe(
      "url(#rcl-vision-deuteranopia)",
    );
    expect(simulationFilter({ vision: "grayscale", blurPx: 3 })).toBe(
      "url(#rcl-vision-grayscale) blur(3px)",
    );
  });

  it("maps auto to the workbench's dark surface in Fixtures", () => {
    expect(fixtureSurfaceFor("auto")).toBe("dark");
    expect(fixtureSurfaceFor("dark")).toBe("dark");
    expect(fixtureSurfaceFor("light")).toBe("light");
  });

  it("repaints a template's neutrals but keeps its accents; auto and matching schemes are untouched", () => {
    const natural = paletteScheme(DEFAULT_TEMPLATE.palette);
    const opposite = natural === "light" ? "dark" : "light";

    expect(applyThemeChoice(DEFAULT_TEMPLATE, "auto")).toBe(DEFAULT_TEMPLATE);
    expect(applyThemeChoice(DEFAULT_TEMPLATE, natural)).toBe(DEFAULT_TEMPLATE);

    const flipped = applyThemeChoice(DEFAULT_TEMPLATE, opposite);
    expect(paletteScheme(flipped.palette)).toBe(opposite);
    expect(flipped.palette.accent).toBe(DEFAULT_TEMPLATE.palette.accent);
    expect(flipped.palette.secondary).toBe(DEFAULT_TEMPLATE.palette.secondary);
    expect(flipped.spec).toBe(DEFAULT_TEMPLATE.spec);
  });
});

describe("shiftIntoView", () => {
  it.each([
    ["already inside", { left: 40, right: 260 }, 0],
    ["hanging off the left edge", { left: -99, right: 200 }, 107],
    ["hanging off the right edge", { left: 200, right: 420 }, -38],
    ["wider than the room keeps its start visible", { left: -20, right: 480 }, 28],
  ])("%s", (_name, panel, expected) => {
    expect(shiftIntoView(panel, 390)).toBe(expected);
  });
});
