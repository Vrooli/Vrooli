/*
 * Shared types for the deterministic meal-art ("plate") system.
 *
 * This module is dependency-free on purpose: the data tables, the drawing
 * canvas, and the form registry all import it, so nothing forms a cycle. The
 * public entry point is `plate.ts`; consumers should import from there.
 */

/** Lifecycle of a meal's drawn face. */
export type PlateState = "full" | "eaten" | "skipped" | "cooking" | "box";

export type PlateIngredient = { name: string; quantity?: number; unit?: string };

/** Ingredient name → [FOOD key, pieces at one portion | "base"]. */
export type IngredientFood = readonly [string] | readonly [string, number | "base"];

/** How a single food is drawn. */
export type FoodShape = {
  /** Drawing kind (cube, round, leaf, base, chip, …). */
  k: string;
  /** Primary colour. */
  c: string;
  /** Second tone. */
  d?: string;
  /** Radius for the round/coin/half/citrus kinds. */
  r?: number;
  /** Size multiplier for the main scatter. */
  s?: number;
  /** Texture drawn across a base bed (grain, dot, leaf, liquid, swirl, …). */
  tex?: string;
};

/** One resolved ingredient cluster: a food key plus how many pieces to draw. */
export type DerivedItem = [key: string, count: number];

/**
 * Explicit art overrides. Every field is optional and inferred when absent,
 * so a caller only states what it actually knows.
 */
export type PlateArt = {
  /** Dish form (archetype), e.g. `cookie`, `bowl`, `mug`. Overrides inference. */
  form?: string;
  /** Vessel for the bowl-family forms: bowl, plate, skillet, soup. */
  vessel?: string;
  ceramic?: string;
  base?: string;
  layout?: string;
  scale?: number;
  items?: DerivedItem[];
};

export type PlateInput = {
  /** Stable identity (recipe id or name) — the drawing's RNG seed. */
  seed: string;
  name?: string;
  kcal?: number;
  ingredients?: readonly PlateIngredient[];
  art?: PlateArt;
};
