/*
 * The plate generator (Web Studio redesign v3, `02-plate.js`).
 *
 * A pure, deterministic SVG drawing of a meal seen from above. Given the same
 * seed and ingredients it always draws the same plate, so it is safe to compute
 * during render. States: `full` (planned), `eaten` (clean plate), `skipped`
 * (outline), `cooking` (steam), `box` (a prepped portion container).
 */
import { CERAMIC, CERAMIC_KEYS, FOOD, FOOT, IFOOD, IFOOD_BASE, smoothieColor, type FoodShape } from "./plateData";

/** Food lookup for a key already validated as present (see `FOOD[key]` guards). */
const F = (key: string): FoodShape => FOOD[key] as FoodShape;
const LEAF_SHAPES: readonly FoodShape[] = [F("lettuce"), F("arugula"), F("spinach")];
/** The cream ceramic, used when no valid ceramic is named. */
const DEFAULT_CERAMIC: readonly [string, string, string] = ["#F4ECDB", "#E3D7BE", "#FFFBF1"];

export type PlateState = "full" | "eaten" | "skipped" | "cooking" | "box";

export type PlateIngredient = { name: string; quantity?: number; unit?: string };

export type PlateArt = { items?: DerivedItem[]; vessel?: string; ceramic?: string; base?: string; layout?: string; scale?: number };

export type PlateInput = {
  /** Stable identity (recipe id or name) — the drawing's RNG seed. */
  seed: string;
  name?: string;
  kcal?: number;
  ingredients?: readonly PlateIngredient[];
  art?: PlateArt;
};

type DerivedItem = [key: string, count: number];

/** Coherent fallback plates for meals whose ingredient list is not available. */
const FALLBACK_PLATES: readonly (readonly string[])[] = [
  ["Brown rice", "Broccoli", "Carrot", "Sesame seeds"],
  ["Quinoa", "Sweet potato", "Kale", "Pumpkin seeds"],
  ["Whole-wheat pasta", "Canned tomatoes", "Basil"],
  ["Rolled oats", "Banana", "Walnuts", "Cinnamon"],
  ["Canned chickpeas", "Cucumber", "Cherry tomatoes", "Flat-leaf parsley"],
  ["Canned black beans", "Corn", "Avocado", "Cilantro"],
];

function hashStr(value: string): number {
  let hash = 2166136261;
  for (let index = 0; index < value.length; index += 1) {
    hash ^= value.charCodeAt(index);
    hash = Math.imul(hash, 16777619);
  }
  return hash >>> 0;
}

function rng(seed: string | number): () => number {
  let state = typeof seed === "string" ? hashStr(seed) : seed;
  return () => {
    state |= 0;
    state = (state + 0x6d2b79f5) | 0;
    let t = Math.imul(state ^ (state >>> 15), 1 | state);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

function clamp(value: number, min: number, max: number): number {
  return Math.max(min, Math.min(max, value));
}

/** Lighten (`amt` 0..1) or darken (`amt` -1..0) a hex colour. */
function shade(hex: string, amt: number): string {
  const n = parseInt(hex.slice(1), 16);
  let r = n >> 16;
  let g = (n >> 8) & 255;
  let b = n & 255;
  const target = amt < 0 ? 0 : 255;
  const p = Math.abs(amt);
  r = Math.round(r + (target - r) * p);
  g = Math.round(g + (target - g) * p);
  b = Math.round(b + (target - b) * p);
  return `#${((1 << 24) | (r << 16) | (g << 8) | b).toString(16).slice(1)}`;
}

function resolveIngredients(input: PlateInput): readonly PlateIngredient[] {
  if (input.ingredients && input.ingredients.length > 0) return input.ingredients;
  const index = hashStr(input.seed || input.name || "nooch") % FALLBACK_PLATES.length;
  const plate = FALLBACK_PLATES[index] ?? FALLBACK_PLATES[0] ?? [];
  return plate.map((name) => ({ name }));
}

function deriveBase(input: PlateInput, ingredients: readonly PlateIngredient[]): FoodShape {
  const art = input.art ?? {};
  if (art.base && FOOD[art.base]) {
    const base = { ...F(art.base) };
    if (art.base === "smoothie") {
      const tint = smoothieColor(ingredients.map((item) => item.name)) ?? [base.c, base.d ?? base.c];
      base.c = tint[0];
      base.d = tint[1];
    }
    return base;
  }
  const named = ingredients.map((item) => IFOOD[item.name]).find((food) => food?.[1] === "base");
  if (named && FOOD[named[0]]) return F(named[0]);
  const vessel = art.vessel ?? "bowl";
  if ((input.name ?? "").toLowerCase().includes("smoothie")) return F("smoothie");
  if (vessel === "soup") return F("broth");
  return F("brownrice");
}

function deriveItems(input: PlateInput, ingredients: readonly PlateIngredient[], base: FoodShape): DerivedItem[] {
  if (input.art?.items) return input.art.items;
  const art = input.art ?? {};
  const baseKey = art.base ?? (base === F("brownrice") ? "brownrice" : null);
  const scale = clamp((input.kcal ?? 700) / 760, 0.82, 1.35);
  const seen = new Map<string, DerivedItem>();
  for (const ingredient of ingredients) {
    const food = IFOOD[ingredient.name];
    if (!food) continue;
    const key = food[0];
    if (key === "skip" || !FOOD[key]) continue;
    const shape = F(key);
    if (food[1] === "base" || key === baseKey) continue;
    if (IFOOD_BASE.includes(key) && (art.base ? key === art.base : false)) continue;
    const count = food[1] != null ? food[1] : shape.k === "dust" ? 50 : 26;
    const quantity = ingredient.unit === "g" && shape.k !== "dust" && shape.k !== "seed"
      ? clamp(Math.sqrt((ingredient.quantity ?? 0) / 120), 0.7, 1.5)
      : 1;
    const pieces = Math.max(1, Math.round(count * scale * quantity));
    const existing = seen.get(key);
    if (existing) existing[1] = Math.min(20, existing[1] + Math.round(pieces / 2));
    else seen.set(key, [key, pieces]);
  }
  return [...seen.values()];
}

function glyph(kind: string, food: FoodShape, x: number, y: number, rot: number, scale: number): string {
  const fill = food.c;
  const dark = food.d ?? shade(food.c, -0.25);
  const transform = `transform="translate(${x.toFixed(1)} ${y.toFixed(1)}) rotate(${rot.toFixed(0)}) scale(${scale.toFixed(2)})"`;
  switch (kind) {
    case "cube":
      return `<g ${transform}><rect x="-3.4" y="-3.4" width="6.8" height="6.8" rx="1.5" fill="${fill}"/><path d="M-3.4 1.2V1.9A1.5 1.5 0 0 0 -1.9 3.4H1.9A1.5 1.5 0 0 0 3.4 1.9V-1.6Q1.6 2.4 -3.4 1.2Z" fill="${dark}" opacity=".75"/><rect x="-2" y="-2.3" width="2.4" height="1" rx=".5" fill="#fff" opacity=".35"/></g>`;
    case "round": {
      const r = food.r ?? 2.4;
      return `<g ${transform}><circle r="${r}" fill="${fill}"/><path d="M${-r} 0A${r} ${r} 0 0 0 ${r} 0Q0 ${r * 0.9} ${-r} 0Z" fill="${dark}" opacity=".55"/><circle cx="${-r * 0.3}" cy="${-r * 0.35}" r="${r * 0.28}" fill="#fff" opacity=".4"/></g>`;
    }
    case "bean":
      return `<g ${transform}><ellipse rx="3.6" ry="2.2" fill="${fill}"/><path d="M-2.2 -.6Q0 -1.9 2.2 -.6" stroke="${dark}" stroke-width=".8" fill="none" stroke-linecap="round" opacity=".9"/></g>`;
    case "lentil":
      return `<g ${transform}><ellipse rx="1.9" ry="1.5" fill="${fill}"/><ellipse cx=".3" cy=".3" rx="1.2" ry=".8" fill="${dark}" opacity=".5"/></g>`;
    case "leaf":
      return `<g ${transform}><path d="M0 -6C4.4 -3.6 4.4 3 0 6C-4.4 3 -4.4 -3.6 0 -6Z" fill="${fill}"/><path d="M0 -5V5M0 -2L2 -3.4M0 .6L-2.2 -1M0 2.6L2 1.2" stroke="${dark}" stroke-width=".6" fill="none" stroke-linecap="round"/></g>`;
    case "sprig":
      return `<g ${transform}><path d="M0 4V-1" stroke="${dark}" stroke-width=".7" stroke-linecap="round"/><circle cx="0" cy="-2.6" r="1.9" fill="${fill}"/><circle cx="-2" cy="-.6" r="1.6" fill="${fill}"/><circle cx="2" cy="-.6" r="1.6" fill="${fill}"/></g>`;
    case "ring":
      return `<g ${transform}><circle r="2" fill="${dark}"/><circle r="2" fill="none" stroke="${fill}" stroke-width="1.1"/></g>`;
    case "coin": {
      const r = food.r ?? 3.2;
      return `<g ${transform}><circle r="${r}" fill="${fill}"/><circle r="${r * 0.68}" fill="${dark}"/><circle r="${r * 0.16}" cx="${r * 0.2}" cy="${-r * 0.15}" fill="${fill}" opacity=".7"/><circle r="${r * 0.14}" cx="${-r * 0.25}" cy="${r * 0.2}" fill="${fill}" opacity=".7"/></g>`;
    }
    case "half": {
      const r = food.r ?? 3;
      return `<g ${transform}><circle r="${r}" fill="${fill}"/><circle r="${r * 0.62}" fill="${dark}" opacity=".8"/><circle cx="${-r * 0.25}" r="${r * 0.15}" fill="#F7E4A0"/><circle cx="${r * 0.25}" cy="${r * 0.1}" r="${r * 0.15}" fill="#F7E4A0"/></g>`;
    }
    case "citrus": {
      const r = food.r ?? 4;
      let segments = "";
      for (let index = 0; index < 8; index += 1) {
        const a = (index * Math.PI) / 4;
        segments += `<path d="M0 0L${(Math.cos(a) * r * 0.78).toFixed(2)} ${(Math.sin(a) * r * 0.78).toFixed(2)}" stroke="${fill}" stroke-width=".5"/>`;
      }
      return `<g ${transform}><circle r="${r}" fill="${fill}"/><circle r="${r * 0.8}" fill="${dark}"/>${segments}</g>`;
    }
    case "wedge":
      return `<g ${transform}><path d="M-5.2 -1A5.4 5.4 0 0 0 5.2 -1Q0 1.6 -5.2 -1Z" fill="${dark}"/><path d="M-4.4 -1.2A4.6 4.6 0 0 0 4.4 -1.2Q0 1 -4.4 -1.2Z" fill="${fill}"/></g>`;
    case "floret":
      return `<g ${transform}><rect x="-.9" y="0" width="1.8" height="3.6" rx=".8" fill="${shade(fill, 0.35)}"/><circle cx="-2" cy="-.4" r="2.1" fill="${fill}"/><circle cx="2" cy="-.4" r="2.1" fill="${fill}"/><circle cx="0" cy="-2.3" r="2.3" fill="${fill}"/><circle cx="-.5" cy="-.8" r="1.5" fill="${dark}" opacity=".6"/><circle cx="1.2" cy="-2.4" r=".7" fill="${dark}" opacity=".6"/></g>`;
    case "cap":
      return `<g ${transform}><path d="M-4 0A4 3.4 0 0 1 4 0Q0 1.2 -4 0Z" fill="${fill}"/><rect x="-1" y=".2" width="2" height="3" rx=".9" fill="${shade(fill, 0.45)}"/><path d="M-2.6 -.6Q0 -2.6 2.6 -.6" stroke="${dark}" stroke-width=".6" fill="none" opacity=".7"/></g>`;
    case "strip":
      return `<g ${transform}><path d="M-5 1.4Q0 -3.4 5 1.4" stroke="${fill}" stroke-width="2.1" fill="none" stroke-linecap="round"/><path d="M-4.4 1.6Q0 -2.2 4.4 1.6" stroke="${dark}" stroke-width=".6" fill="none" stroke-linecap="round" opacity=".6"/></g>`;
    case "chunk":
      return `<g ${transform}><path d="M-3.2 -1.4Q-2.4 -3.4 .2 -3Q3.2 -2.8 3.4 -.2Q3.6 2.6 .8 3.2Q-2.6 3.6 -3.4 1.2Z" fill="${fill}"/><path d="M-3.3 .6Q-2.6 3.4 .8 3.2Q3.4 2.6 3.4 0Q1.4 2.6 -3.3 .6Z" fill="${dark}" opacity=".6"/></g>`;
    case "dollop":
      return `<g ${transform}><path d="M-6 -1Q-6.4 -5.4 -1.2 -5.8Q4.6 -6.6 6 -1.4Q6.8 3.6 1.4 5.4Q-4.6 6.4 -6 -1Z" fill="${fill}"/><path d="M-2.6 -1.6Q0 -4 2.6 -1.4Q3.2 1.2 .4 1.6" stroke="${dark}" stroke-width="1" fill="none" stroke-linecap="round"/></g>`;
    default:
      return "";
  }
}

function baseTexture(food: FoodShape, random: () => number, radius: number): string {
  const dark = food.d ?? shade(food.c, -0.25);
  let out = "";
  if (food.tex === "grain") {
    for (let index = 0; index < 95; index += 1) {
      const a = random() * 6.283;
      const r = Math.sqrt(random()) * radius;
      const x = 50 + Math.cos(a) * r;
      const y = 50 + Math.sin(a) * r;
      const rot = random() * 180;
      out += `<rect x="${(x - 1.5).toFixed(1)}" y="${(y - 0.55).toFixed(1)}" width="3" height="1.1" rx=".55" fill="${random() > 0.5 ? dark : shade(food.c, 0.4)}" opacity=".7" transform="rotate(${rot.toFixed(0)} ${x.toFixed(1)} ${y.toFixed(1)})"/>`;
    }
  } else if (food.tex === "dot") {
    for (let index = 0; index < 130; index += 1) {
      const a = random() * 6.283;
      const r = Math.sqrt(random()) * radius;
      out += `<circle cx="${(50 + Math.cos(a) * r).toFixed(1)}" cy="${(50 + Math.sin(a) * r).toFixed(1)}" r="${(0.55 + random() * 0.4).toFixed(2)}" fill="${random() > 0.45 ? dark : shade(food.c, 0.45)}" opacity=".75"/>`;
    }
  } else if (food.tex === "flake") {
    for (let index = 0; index < 70; index += 1) {
      const a = random() * 6.283;
      const r = Math.sqrt(random()) * radius;
      const x = 50 + Math.cos(a) * r;
      const y = 50 + Math.sin(a) * r;
      out += `<ellipse cx="${x.toFixed(1)}" cy="${y.toFixed(1)}" rx="1.7" ry="1.1" fill="${random() > 0.5 ? dark : shade(food.c, 0.5)}" opacity=".6" transform="rotate(${(random() * 180).toFixed(0)} ${x.toFixed(1)} ${y.toFixed(1)})"/>`;
    }
  } else if (food.tex === "leaf") {
    for (let index = 0; index < 26; index += 1) {
      const leaf = LEAF_SHAPES[index % 3] ?? LEAF_SHAPES[0];
      if (!leaf) continue;
      const a = random() * 6.283;
      const r = Math.sqrt(random()) * radius * 0.95;
      out += glyph("leaf", leaf, 50 + Math.cos(a) * r, 50 + Math.sin(a) * r, random() * 360, 1.25 + random() * 0.5);
    }
  } else if (food.tex === "noodle") {
    for (let index = 0; index < 9; index += 1) {
      const r = radius * (0.2 + index * 0.095);
      const w = 2 + random() * 2.4;
      const phase = random() * 6.283;
      let path = "";
      for (let k = 0; k <= 40; k += 1) {
        const a = phase + (k / 40) * 6.283;
        const rr = r + Math.sin(a * w * 2) * 1.3;
        path += `${k ? "L" : "M"}${(50 + Math.cos(a) * rr).toFixed(1)} ${(50 + Math.sin(a) * rr).toFixed(1)}`;
      }
      out += `<path d="${path}Z" fill="none" stroke="${index % 2 ? dark : shade(food.c, 0.3)}" stroke-width="1.7" opacity=".85"/>`;
    }
  } else if (food.tex === "liquid") {
    out += `<path d="M${50 - radius * 0.6} ${50 - radius * 0.2}Q50 ${50 - radius * 0.75} ${50 + radius * 0.55} ${50 - radius * 0.3}" stroke="${shade(food.c, 0.28)}" stroke-width="1.6" fill="none" stroke-linecap="round" opacity=".55"/><path d="M${50 - radius * 0.35} ${50 + radius * 0.55}Q${50 + radius * 0.1} ${50 + radius * 0.8} ${50 + radius * 0.5} ${50 + radius * 0.4}" stroke="${dark}" stroke-width="1.4" fill="none" stroke-linecap="round" opacity=".5"/>`;
  } else if (food.tex === "swirl") {
    let path = "";
    for (let k = 0; k <= 70; k += 1) {
      const a = (k / 70) * 10;
      const rr = radius * 0.12 + (k / 70) * radius * 0.72;
      path += `${k ? "L" : "M"}${(50 + Math.cos(a) * rr).toFixed(1)} ${(50 + Math.sin(a) * rr).toFixed(1)}`;
    }
    out += `<path d="${path}" fill="none" stroke="${dark}" stroke-width="1.5" stroke-linecap="round" opacity=".7"/>`;
  }
  return out;
}

function boxArt(input: PlateInput, ingredients: readonly PlateIngredient[], random: () => number, id: string): string {
  const base = deriveBase(input, ingredients);
  const items = deriveItems(input, ingredients, base).filter((item) => FOOD[item[0]] && !["seed", "dust", "drizzle", "dollop"].includes(F(item[0]).k));
  let out = `<svg class="plate st-box" viewBox="0 0 100 100" aria-hidden="true"><defs><clipPath id="${id}"><rect x="13" y="19" width="74" height="62" rx="9"/></clipPath></defs>`;
  out += `<rect class="pl-sh" x="7" y="16" width="86" height="74" rx="14"/><rect x="7" y="13" width="86" height="74" rx="14" fill="var(--box-rim)"/><rect x="13" y="19" width="74" height="62" rx="9" fill="${base.c}"/><g clip-path="url(#${id})">`;
  items.slice(0, 4).forEach((item, index) => {
    const food = F(item[0]);
    const cx = 24 + (index % 2) * 40 + random() * 10;
    const cy = 34 + Math.floor(index / 2) * 30 + random() * 4;
    for (let k = 0; k < 9; k += 1) {
      out += glyph(food.k, food, cx + (random() - 0.5) * 30, cy + (random() - 0.5) * 24, random() * 360, 1.5);
    }
  });
  out += `</g><rect x="13" y="19" width="74" height="62" rx="9" fill="var(--box-lid)"/><path d="M22 28H70" stroke="#fff" stroke-width="2" stroke-linecap="round" opacity=".35"/>`;
  out += `<g transform="rotate(-7 50 50)"><rect x="24" y="42" width="52" height="16" rx="1.5" fill="var(--tape)"/><path d="M30 48H62M30 53H52" stroke="var(--tape-ink)" stroke-width="1.6" stroke-linecap="round" opacity=".75"/></g></svg>`;
  return out;
}

/** Draw a plate for a meal. Returns a complete `<svg>` string (aria-hidden). */
export function renderPlate(input: PlateInput, options: { state?: PlateState; tick?: boolean } = {}): string {
  const state: PlateState = options.state ?? "full";
  const art = input.art ?? {};
  const random = rng(`${input.seed}|plate`);
  // Deterministic id so the drawing is stable across renders and tests.
  const id = `np-${hashStr(`${input.seed}|${state}`).toString(36)}`;
  const ingredients = resolveIngredients(input);
  if (state === "box") return boxArt(input, ingredients, random, id);

  const vessel = art.vessel ?? "bowl";
  const ceramicKey = art.ceramic && CERAMIC[art.ceramic]
    ? art.ceramic
    : CERAMIC_KEYS[Math.floor(random() * 4)] ?? "cream";
  const ceramic = CERAMIC[ceramicKey] ?? DEFAULT_CERAMIC;
  const skillet = vessel === "skillet";
  const [cc, cd, cl] = skillet ? ["#33342F", "#22231F", "#4A4B45"] : ceramic;
  const inner = vessel === "plate" ? 36 : vessel === "skillet" ? 39 : 35.5;
  const wall = vessel === "plate" ? 41 : vessel === "skillet" ? 43 : 41.5;
  let out = `<svg class="plate st-${state}" viewBox="0 0 100 100" aria-hidden="true">`;
  out += `<defs><clipPath id="${id}"><circle cx="50" cy="50" r="${inner}"/></clipPath><radialGradient id="${id}g" cx="50%" cy="46%" r="52%"><stop offset=".62" stop-color="#000" stop-opacity="0"/><stop offset="1" stop-color="#000" stop-opacity=".2"/></radialGradient></defs>`;
  if (state !== "skipped") out += `<ellipse class="pl-sh" cx="50" cy="53.5" rx="46" ry="45"/>`;
  if (skillet) out += `<rect x="84" y="45.5" width="16" height="9" rx="4" fill="${cd}" transform="rotate(-34 50 50)"/>`;
  if (state === "skipped") {
    out += `<circle cx="50" cy="50" r="45" fill="none" stroke="currentColor" stroke-width="1.4" stroke-dasharray="3 4" opacity=".4"/><circle cx="50" cy="50" r="${inner}" fill="none" stroke="currentColor" stroke-width="1" stroke-dasharray="2 4" opacity=".25"/></svg>`;
    return out;
  }
  out += `<circle cx="50" cy="50" r="47" fill="${cc}"/><circle cx="50" cy="50" r="46" fill="none" stroke="${cl}" stroke-width="1.2" opacity=".9"/>`;
  if (!skillet) {
    for (let index = 0; index < 10; index += 1) {
      const a = random() * 6.283;
      const r = 42 + random() * 4;
      out += `<circle cx="${(50 + Math.cos(a) * r).toFixed(1)}" cy="${(50 + Math.sin(a) * r).toFixed(1)}" r=".45" fill="${cd}" opacity=".7"/>`;
    }
  }
  out += `<circle cx="50" cy="50" r="${wall}" fill="${cd}"/>`;
  if (state === "eaten") {
    out += `<circle cx="50" cy="50" r="${inner}" fill="${shade(cc, 0.12)}"/><circle cx="50" cy="50" r="${inner}" fill="url(#${id}g)"/>`;
    const items = deriveItems(input, ingredients, deriveBase(input, ingredients)).map((item) => F(item[0]));
    const base = (art.base && FOOD[art.base]) ? F(art.base) : deriveBase(input, ingredients);
    out += `<path d="M${50 - inner * 0.5} ${50 + inner * 0.25}Q50 ${50 + inner * 0.75} ${50 + inner * 0.45} ${50 + inner * 0.1}" stroke="${base.c}" stroke-width="4.5" fill="none" stroke-linecap="round" opacity=".45" clip-path="url(#${id})"/>`;
    for (let index = 0; index < 7; index += 1) {
      const food = items[index % Math.max(1, items.length)] ?? base;
      const a = random() * 6.283;
      const r = Math.sqrt(random()) * inner * 0.8;
      out += `<circle cx="${(50 + Math.cos(a) * r).toFixed(1)}" cy="${(50 + Math.sin(a) * r).toFixed(1)}" r="${(0.6 + random() * 0.8).toFixed(2)}" fill="${food.c}" opacity=".85"/>`;
    }
    if (options.tick !== false) out += `<g class="pl-tick"><circle cx="50" cy="50" r="13" fill="var(--ok)"/><path d="M43.5 50.5l4.4 4.4 8.8-9.4" fill="none" stroke="var(--ok-on)" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round"/></g>`;
    return `${out}</svg>`;
  }
  const base = deriveBase(input, ingredients);
  out += `<circle cx="50" cy="50" r="${inner}" fill="${base.c}"/><g clip-path="url(#${id})">${baseTexture(base, random, inner)}`;
  const items = deriveItems(input, ingredients, base).filter((item) => FOOD[item[0]]);
  const clusters = items.filter((item) => !["seed", "dust", "drizzle"].includes(F(item[0]).k));
  const tops = items.filter((item) => ["seed", "dust"].includes(F(item[0]).k));
  const driz = items.filter((item) => F(item[0]).k === "drizzle");
  const scatter = art.layout === "scatter" || base.tex === "leaf" || base.tex === "liquid" || base.tex === "swirl";
  const main = clusters.filter((item) => !(item[1] && item[1] <= 2));
  const accents = clusters.filter((item) => item[1] && item[1] <= 2);
  const n = main.length;
  const start = random() * 6.283;
  const growth = (art.scale ?? 1) * 1.32;
  const placed: [number, number][] = [];
  const put = (food: FoodShape, x: number, y: number, rot: number, scale: number) => {
    placed.push([x, y]);
    out += glyph(food.k, food, x, y, rot, scale);
  };
  main.forEach((item, clusterIndex) => {
    const food = F(item[0]);
    const s = (food.s ?? 1) * growth;
    const foot = (FOOT[food.k] ?? 3.5) * (food.r ? food.r / 3 : 1) * s;
    const points: [number, number][] = [];
    const a0 = start + (clusterIndex / n) * 6.283;
    const a1 = a0 + 6.283 / n;
    const pad = n > 1 ? 0.1 : 0;
    if (food.k === "wedge" && !scatter) {
      const am = (a0 + a1) / 2;
      const rr = inner * 0.56;
      const cx = 50 + Math.cos(am) * rr;
      const cy = 50 + Math.sin(am) * rr;
      const count = n > 3 ? 4 : 5;
      for (let k = 0; k < count; k += 1) {
        const t = (k - (count - 1) / 2) * (3.3 * s) / 1.3;
        put(food, cx + Math.cos(am + 1.57) * t, cy + Math.sin(am + 1.57) * t, (am * 57.3) + 90 + (random() - 0.5) * 12, 1.3 * s);
      }
      return;
    }
    const want = scatter ? Math.min(item[1] || 9, 14) : 60;
    const gap = foot * (scatter ? 2.2 : 1.55);
    for (let t = 0; t < (scatter ? 90 : 260) && points.length < want; t += 1) {
      const a = scatter ? random() * 6.283 : a0 + pad + random() * (a1 - a0 - 2 * pad);
      const r = Math.sqrt(scatter ? random() : 0.03 + random() * 0.97) * (inner - foot * 0.35);
      const x = 50 + Math.cos(a) * r;
      const y = 50 + Math.sin(a) * r;
      if (points.every((q) => (q[0] - x) ** 2 + (q[1] - y) ** 2 > gap * gap) && (!scatter || placed.every((q) => (q[0] - x) ** 2 + (q[1] - y) ** 2 > (gap * 0.8) ** 2))) {
        points.push([x, y]);
        put(food, x, y, random() * 360, (0.92 + random() * 0.2) * s);
      }
    }
  });
  accents.forEach((item, clusterIndex) => {
    const food = F(item[0]);
    const s = (food.s ?? 1) * growth;
    for (let k = 0; k < item[1]; k += 1) {
      const a = start + 2.2 + clusterIndex * 2.1 + k * 0.8;
      const r = inner * (food.k === "dollop" ? 0.3 : 0.6);
      put(food, 50 + Math.cos(a) * r, 50 + Math.sin(a) * r, random() * 360, 1.1 * s);
    }
  });
  driz.forEach((item) => {
    const food = F(item[0]);
    let path = "";
    const a = random() * 3.14;
    const ca = Math.cos(a);
    const sa = Math.sin(a);
    for (let k = 0; k <= 26; k += 1) {
      const t = (k / 26 - 0.5) * inner * 1.3;
      const w = (k % 2 ? 1 : -1) * inner * (0.14 + 0.08 * Math.sin((k / 26) * 3.14));
      path += `${k ? "L" : "M"}${(50 + ca * t - sa * w).toFixed(1)} ${(50 + sa * t + ca * w).toFixed(1)}`;
    }
    out += `<path d="${path}" fill="none" stroke="${food.c}" stroke-width=".8" stroke-linecap="round" stroke-linejoin="round" opacity=".6"/>`;
  });
  tops.forEach((item) => {
    const food = F(item[0]);
    const count = item[1] || (food.k === "dust" ? 60 : 34);
    for (let k = 0; k < count; k += 1) {
      const a = random() * 6.283;
      const r = Math.sqrt(random()) * inner * 0.92;
      const x = 50 + Math.cos(a) * r;
      const y = 50 + Math.sin(a) * r;
      out += food.k === "dust"
        ? `<circle cx="${x.toFixed(1)}" cy="${y.toFixed(1)}" r=".4" fill="${food.c}" opacity=".7"/>`
        : `<ellipse cx="${x.toFixed(1)}" cy="${y.toFixed(1)}" rx="1" ry=".6" fill="${food.c}" transform="rotate(${(random() * 180).toFixed(0)} ${x.toFixed(1)} ${y.toFixed(1)})"/>`;
    }
  });
  out += `</g><circle cx="50" cy="50" r="${inner}" fill="url(#${id}g)"/><circle cx="50" cy="50" r="${inner}" fill="none" stroke="#000" stroke-opacity=".12" stroke-width=".8"/>`;
  if (state === "cooking") out += `<g class="steam"><path d="M38 30q-4-6 0-12t0-12"/><path d="M50 26q-4-6 0-12t0-12"/><path d="M62 30q-4-6 0-12t0-12"/></g>`;
  return `${out}</svg>`;
}
