import { describe, expect, it } from "vitest";

import { renderPlate } from "./plate";

describe("renderPlate", () => {
  it("is deterministic for the same seed and ingredients", () => {
    const input = { seed: "recipe-chili", name: "Smoky bean chili", kcal: 780, ingredients: [{ name: "Canned black beans" }, { name: "Corn" }, { name: "Avocado" }] };
    expect(renderPlate(input)).toBe(renderPlate(input));
  });

  it("draws a complete, aria-hidden svg with a deterministic clip id", () => {
    const svg = renderPlate({ seed: "recipe-oats", name: "Cinnamon pear oats", ingredients: [{ name: "Rolled oats" }, { name: "Pear" }, { name: "Walnuts" }] });
    expect(svg.startsWith("<svg")).toBe(true);
    expect(svg.endsWith("</svg>")).toBe(true);
    expect(svg).toContain('aria-hidden="true"');
    expect(svg).toMatch(/id="np-[a-z0-9]+"/);
    expect(svg).not.toContain("undefined");
    expect(svg).not.toContain("NaN");
  });

  it("gives a missing-ingredient meal a coherent fallback plate rather than a bare bowl", () => {
    const svg = renderPlate({ seed: "mystery-meal", name: "Mystery meal" });
    expect(svg).toContain("<circle");
    // A base bed is always drawn; the fallback supplies items on top of it.
    expect((svg.match(/<g transform=/g) ?? []).length).toBeGreaterThan(0);
  });

  it("draws the eaten tick unless asked not to", () => {
    expect(renderPlate({ seed: "s" }, { state: "eaten" })).toContain("pl-tick");
    expect(renderPlate({ seed: "s" }, { state: "eaten", tick: false })).not.toContain("pl-tick");
  });

  it("draws a prepped portion as a lidded box", () => {
    const svg = renderPlate({ seed: "recipe-tofu", name: "Crispy tofu bowl" }, { state: "box" });
    expect(svg).toContain("st-box");
    expect(svg).toContain("var(--tape)");
  });
});
