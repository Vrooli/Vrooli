import { describe, expect, it } from "vitest";

import { FOOD, IFOOD, lookupFood } from "./plateData";
import { glyph } from "./plateCanvas";
import { deriveForm, FORM_KEYS, FORMS, renderPlate, resolveForm, type FormKey } from "./plate";

const clean = (svg: string) => {
  expect(svg.startsWith("<svg")).toBe(true);
  expect(svg.endsWith("</svg>")).toBe(true);
  expect(svg).toContain('aria-hidden="true"');
  expect(svg).toMatch(/id="np-[a-z0-9]+"/);
  expect(svg).not.toContain("undefined");
  expect(svg).not.toContain("NaN");
};

describe("renderPlate", () => {
  it("is deterministic for the same seed and ingredients", () => {
    const input = { seed: "recipe-chili", name: "Smoky bean chili", kcal: 780, ingredients: [{ name: "Canned black beans" }, { name: "Corn" }, { name: "Avocado" }] };
    expect(renderPlate(input)).toBe(renderPlate(input));
  });

  it("draws a complete, aria-hidden svg with a deterministic clip id", () => {
    clean(renderPlate({ seed: "recipe-oats", name: "Cinnamon pear oats", ingredients: [{ name: "Rolled oats" }, { name: "Pear" }, { name: "Walnuts" }] }));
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

describe("dish forms", () => {
  it("has a definition and label for every key", () => {
    for (const key of FORM_KEYS) {
      expect(FORMS[key], `no definition for ${key}`).toBeTruthy();
      expect(FORMS[key].label.length).toBeGreaterThan(0);
      expect(FORMS[key].scene).toBeTypeOf("function");
    }
  });

  it("draws every form deterministically and cleanly in every state", () => {
    for (const key of FORM_KEYS) {
      const input = { seed: `seed-${key}`, name: `Test ${key}`, kcal: 600, ingredients: [{ name: "Rolled oats" }, { name: "Banana" }], art: { form: key } };
      expect(renderPlate(input), key).toBe(renderPlate(input));
      const svg = renderPlate(input);
      clean(svg);
      expect(svg, key).toContain(`form-${key}`);
      for (const state of ["full", "eaten", "skipped", "cooking", "box"] as const) {
        const stated = renderPlate(input, { state });
        clean(stated);
        expect(stated, `${key}/${state}`).toContain(`st-${state}`);
      }
    }
  });

  it("self-describes its form in the rendered class (queryable)", () => {
    expect(renderPlate({ seed: "s", name: "Vegan Chocolate Peppermint Cookies" })).toContain("form-cookie");
    expect(renderPlate({ seed: "s", name: "Crispy tofu bowl" })).toContain("form-bowl");
    expect(renderPlate({ seed: "s", name: "Mushroom flatbread pizza" })).toContain("form-pizza");
  });
});

describe("form inference", () => {
  const cases: readonly [string, FormKey][] = [
    ["Vegan Chocolate Peppermint Cookies", "cookie"],
    ["Fudgy walnut brownies", "bar"],
    ["Blueberry muffins", "muffin"],
    ["Lemon drizzle cake", "cake"],
    ["Avocado toast", "toast"],
    ["Fluffy banana pancakes", "stack"],
    ["Black bean burrito wrap", "wrap"],
    ["Tempeh club sandwich", "sandwich"],
    ["Lentil tacos", "taco"],
    ["Margherita flatbread pizza", "pizza"],
    ["Crispy tofu bowl", "bowl"],
    ["Smoky bean chili", "bowl"],
    ["Cinnamon pear oats", "bowl"],
    ["Lemon chickpea salad", "salad"],
    ["Iced coffee latte", "mug"],
    ["Green mango smoothie", "glass"],
    ["Miso mushroom soup", "soup"],
    ["Ginger tofu stir-fry", "skillet"],
    ["Lemon salmon plate", "plate"],
    ["Spinach lentil potato cakes", "plate"],
    ["Rice cakes", "plate"],
  ];
  it.each(cases)("infers %s → %s", (name, form) => {
    expect(deriveForm({ seed: "s", name })).toBe(form);
  });

  it("prefers an explicit form, then an explicit vessel, then inference", () => {
    expect(resolveForm({ seed: "s", name: "Cookies", art: { form: "bowl" } })).toBe("bowl");
    expect(resolveForm({ seed: "s", name: "Cookies", art: { vessel: "plate" } })).toBe("plate");
    expect(resolveForm({ seed: "s", name: "Cookies" })).toBe("cookie");
  });

  it("ignores an unknown explicit form and falls back to inference", () => {
    expect(resolveForm({ seed: "s", name: "Cookies", art: { form: "not-a-form" } })).toBe("cookie");
  });

  it("detects a sweet baked dish from its ingredients when the name is generic", () => {
    expect(deriveForm({ seed: "s", name: "Weekend treat", ingredients: [{ name: "All-purpose flour" }, { name: "Granulated sugar" }, { name: "Non-dairy chocolate chips" }] })).toBe("cookie");
  });
});

describe("the real cookie recipe", () => {
  const ingredients = [
    { name: "Vegan butter" }, { name: "Granulated sugar" }, { name: "Pure vanilla extract" },
    { name: "Peppermint extract" }, { name: "Cornstarch" }, { name: "Unsweetened soy milk" },
    { name: "All-purpose flour" }, { name: "Dutch-processed cocoa powder" }, { name: "Baking soda" },
    { name: "Salt" }, { name: "Non-dairy chocolate chips" }, { name: "Crushed candy cane pieces" },
  ];
  const input = { seed: "6fae14b5", name: "Vegan Chocolate Peppermint Cookies", ingredients };

  it("renders a cookie, not a brown-rice bowl", () => {
    const svg = renderPlate(input);
    expect(svg).toContain("form-cookie");
    expect(svg).not.toContain("form-bowl");
  });

  it("tints the dough for the cocoa and adds the candy-cane flecks", () => {
    const svg = renderPlate(input);
    expect(svg).toContain("#2A1710"); // dark chocolate dough
    expect(svg).toContain("#D23B34"); // peppermint candy stripe
  });
});

describe("food vocabulary", () => {
  it("points every ingredient mapping at a real food (or an explicit skip)", () => {
    for (const [name, food] of Object.entries(IFOOD)) {
      const key = food[0];
      expect(key === "skip" || key in FOOD, `${name} → ${key}`).toBe(true);
    }
  });

  it("can draw every scattered food kind", () => {
    // base beds, seeds, dusts and drizzles are drawn by their own scene logic.
    const special = ["base", "seed", "dust", "drizzle"];
    for (const [key, shape] of Object.entries(FOOD)) {
      if (special.includes(shape.k)) continue;
      expect(glyph(shape.k, shape, 0, 0, 0, 1), `${key} (${shape.k}) has no glyph`).not.toBe("");
    }
  });

  it("matches imported ingredient names case- and space-insensitively", () => {
    expect(lookupFood("  NON-DAIRY CHOCOLATE CHIPS ")).toEqual(IFOOD["Non-dairy chocolate chips"]);
    expect(lookupFood("cocoa powder")).toEqual(IFOOD["Cocoa powder"]);
    expect(lookupFood("Something unknown")).toBeUndefined();
  });
});
