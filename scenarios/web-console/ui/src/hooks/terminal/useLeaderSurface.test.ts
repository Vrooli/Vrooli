import { afterEach, describe, expect, it, vi } from "vitest";
import { renderHook } from "@testing-library/react";
import { useLeaderSurface } from "./useLeaderSurface";
import type { LeaderSurface } from "../../lib/leaderSurface";

function rect(left: number, top: number, width: number, height: number): DOMRect {
  return {
    x: left, y: top, left, top, width, height,
    right: left + width, bottom: top + height,
    toJSON: () => ({}),
  } as DOMRect;
}

/** A pane inside a workspace shell, with both element rects fixed. */
function mountPane(options: { shell: DOMRect; pane: DOMRect; screen?: { width: number; height: number } }) {
  if (options.screen) vi.stubGlobal("screen", options.screen);
  const shell = document.createElement("div");
  shell.setAttribute("data-testid", "workspace-root");
  const pane = document.createElement("div");
  shell.appendChild(pane);
  document.body.appendChild(shell);
  vi.spyOn(shell, "getBoundingClientRect").mockReturnValue(options.shell);
  vi.spyOn(pane, "getBoundingClientRect").mockReturnValue(options.pane);
  const ref = { current: pane };
  const { result } = renderHook(() => useLeaderSurface({ containerRef: ref, view: "terminal" }));
  return { result, shell, pane };
}

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  document.body.innerHTML = "";
});

describe("useLeaderSurface", () => {
  it("declares the chrome around a desktop pane and the screen aspect", () => {
    const { result } = mountPane({
      shell: rect(0, 0, 1440, 850),
      pane: rect(224, 44, 916, 730),
      screen: { width: 1920, height: 1080 },
    });
    const surface = result.current as LeaderSurface;
    expect(surface).not.toBeNull();
    expect(surface.aspect).toBeCloseTo(1920 / 1080, 5);
    expect(surface.tx).toBeCloseTo(224 / 1440, 4);
    expect(surface.ty).toBeCloseTo(44 / 850, 4);
    expect(surface.chrome).toEqual(["sidebar", "panel", "header", "composer"]);
  });

  it("reports only a header and composer for a phone with no side rails", () => {
    const { result } = mountPane({
      shell: rect(0, 0, 390, 800),
      pane: rect(0, 44, 390, 660),
      screen: { width: 390, height: 844 },
    });
    const surface = result.current as LeaderSurface;
    expect(surface.aspect).toBeCloseTo(390 / 844, 5);
    expect(surface.chrome).toEqual(["header", "composer"]);
  });

  it("does not publish a surface for a pane that has not been laid out", () => {
    const { result } = mountPane({
      shell: rect(0, 0, 1440, 850),
      pane: rect(0, 0, 0, 0),
      screen: { width: 1920, height: 1080 },
    });
    expect(result.current).toBeNull();
  });
});
