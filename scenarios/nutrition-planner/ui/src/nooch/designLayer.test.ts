import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";

const css = readFileSync(resolve("src/nooch/nooch.css"), "utf8");

/**
 * Contract guard for the scenario-owned design layer.
 *
 * `nooch.css` is the single expression layer for the Web Studio redesign. Its
 * value comes from staying *connected* to the app it reskins: if a page is
 * refactored and a legacy surface class is renamed, the reskin silently stops
 * applying and a screen quietly drifts back to the pre-redesign look. These
 * assertions fail loudly when that connection is broken, so the design layer
 * can be trusted the way the rest of the app's behaviour is tested.
 */
describe("Nooch design layer", () => {
  it("declares the Archivo type departure and the redesign palette roots", () => {
    expect(css).toContain('font-family: "Archivo"');
    expect(css).toContain("--color-background: #f6f2e9");
    expect(css).toContain("--color-surface: #fffdf8");
  });

  it("re-skins the legacy surfaces of every content page", () => {
    // One representative class per routed page that renders feature markup.
    for (const surface of ["today-overview", "week-board-meals", "coverage-nutrient", "kitchen-panel", "groceries-ledger-card"]) {
      expect(css, `design layer no longer targets .${surface}`).toContain(surface);
    }
  });

  it("ships the shared component vocabulary the pages compose from", () => {
    for (const component of [".card", ".btn", ".chip", ".meter", ".fuel-k", ".fuelrow", ".fuel-foot"]) {
      expect(css, `design layer is missing ${component}`).toContain(component);
    }
  });

  it("keeps the redesign motion in one reduced-motion-respecting block", () => {
    expect(css).toContain("@media (prefers-reduced-motion: reduce)");
  });
});
