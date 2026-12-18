import { describe, expect, it } from "vitest";

import { overflowAt, parseCssColor, relativeLuminance } from "./instruments";

import { workbenchColor } from "../color-data";

describe("colour parsing", () => {
  it("reads hex, rgb and rgba values", () => {
    expect(parseCssColor(workbenchColor("hex_fff"))).toEqual({ r: 255, g: 255, b: 255, a: 1 });
    expect(parseCssColor(workbenchColor("hex_0c0e12"))).toEqual({ r: 12, g: 14, b: 18, a: 1 });
    expect(parseCssColor(workbenchColor("rgb_12_14_18"))).toEqual({ r: 12, g: 14, b: 18, a: 1 });
    expect(parseCssColor(workbenchColor("rgba_0_0_0_0_5"))).toEqual({ r: 0, g: 0, b: 0, a: 0.5 });
    expect(parseCssColor("transparent")).toEqual({ r: 0, g: 0, b: 0, a: 0 });
    expect(parseCssColor("not-a-colour")).toBeNull();
  });

  it("measures luminance at the WCAG extremes", () => {
    expect(relativeLuminance({ r: 255, g: 255, b: 255, a: 1 })).toBeCloseTo(1, 5);
    expect(relativeLuminance({ r: 0, g: 0, b: 0, a: 1 })).toBeCloseTo(0, 5);
  });
});

describe("overflow", () => {
  it("compares scrollWidth to the logical width", () => {
    expect(overflowAt(390, 390)).toBe(false);
    expect(overflowAt(390, 391)).toBe(false);
    expect(overflowAt(390, 394)).toBe(true);
    expect(overflowAt(390, Number.NaN)).toBe(false);
    expect(overflowAt(0, 400)).toBe(false);
  });
});
