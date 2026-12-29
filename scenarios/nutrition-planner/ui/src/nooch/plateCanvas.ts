/*
 * The plate drawing canvas.
 *
 * Pure, deterministic SVG primitives shared by every dish form: the seeded RNG,
 * colour helpers, the food glyphs, the ingredient→cluster derivation, and the
 * bowl-family and box scenes. `plateForms.ts` composes these into dish
 * archetypes; `plate.ts` is the public entry point.
 */
import { CERAMIC, CERAMIC_KEYS, FOOD, FOOT, IFOOD_BASE, lookupFood, smoothieColor } from "./plateData";
import type { DerivedItem, FoodShape, PlateArt, PlateIngredient, PlateInput, PlateState } from "./plateTypes";

/** Food lookup for a key already validated as present (see `FOOD[key]` guards). */
export const F = (key: string): FoodShape => FOOD[key] as FoodShape;
const LEAF_SHAPES: readonly FoodShape[] = [F("lettuce"), F("arugula"), F("spinach")];
/** The cream ceramic, used when no valid ceramic is named. */
export const DEFAULT_CERAMIC: readonly [string, string, string] = ["#F4ECDB", "#E3D7BE", "#FFFBF1"];

/** Everything a form renderer needs, derived once per drawing. */
export type PlateContext = {
  input: PlateInput;
  art: PlateArt;
  state: PlateState;
  /** Resolved dish form (see `plateForms.ts`). */
  form: string;
  tick: boolean;
  /** Deterministic clip/gradient id, stable across renders and tests. */
  id: string;
  random: () => number;
  ingredients: readonly PlateIngredient[];
  base: FoodShape;
  items: DerivedItem[];
};

export function hashStr(value: string): number {
  let hash = 2166136261;
  for (let index = 0; index < value.length; index += 1) {
    hash ^= value.charCodeAt(index);
    hash = Math.imul(hash, 16777619);
  }
  return hash >>> 0;
}

export function rng(seed: string | number): () => number {
  let state = typeof seed === "string" ? hashStr(seed) : seed;
  return () => {
    state |= 0;
    state = (state + 0x6d2b79f5) | 0;
    let t = Math.imul(state ^ (state >>> 15), 1 | state);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

export function clamp(value: number, min: number, max: number): number {
  return Math.max(min, Math.min(max, value));
}

/** Lighten (`amt` 0..1) or darken (`amt` -1..0) a hex colour. */
export function shade(hex: string, amt: number): string {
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

/** Coherent fallback plates for meals whose ingredient list is not available. */
const FALLBACK_PLATES: readonly (readonly string[])[] = [
  ["Brown rice", "Broccoli", "Carrot", "Sesame seeds"],
  ["Quinoa", "Sweet potato", "Kale", "Pumpkin seeds"],
  ["Whole-wheat pasta", "Canned tomatoes", "Basil"],
  ["Rolled oats", "Banana", "Walnuts", "Cinnamon"],
  ["Canned chickpeas", "Cucumber", "Cherry tomatoes", "Flat-leaf parsley"],
  ["Canned black beans", "Corn", "Avocado", "Cilantro"],
];

export function resolveIngredients(input: PlateInput): readonly PlateIngredient[] {
  if (input.ingredients && input.ingredients.length > 0) return input.ingredients;
  const index = hashStr(input.seed || input.name || "nooch") % FALLBACK_PLATES.length;
  const plate = FALLBACK_PLATES[index] ?? FALLBACK_PLATES[0] ?? [];
  return plate.map((name) => ({ name }));
}

/** The bed a bowl-family meal sits on. `vessel` lets a form force soup, etc. */
export function deriveBase(input: PlateInput, ingredients: readonly PlateIngredient[], vessel = "bowl"): FoodShape {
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
  const named = ingredients.map((item) => lookupFood(item.name)).find((food) => food?.[1] === "base");
  if (named && FOOD[named[0]]) return F(named[0]);
  if ((input.name ?? "").toLowerCase().includes("smoothie")) return F("smoothie");
  if (vessel === "soup") return F("broth");
  return F("brownrice");
}

/** Resolve the recipe's ingredients into the food clusters to draw. */
export function deriveItems(input: PlateInput, ingredients: readonly PlateIngredient[], base: FoodShape): DerivedItem[] {
  if (input.art?.items) return input.art.items;
  const art = input.art ?? {};
  const baseKey = art.base ?? (base === F("brownrice") ? "brownrice" : null);
  const scale = clamp((input.kcal ?? 700) / 760, 0.82, 1.35);
  const seen = new Map<string, DerivedItem>();
  for (const ingredient of ingredients) {
    const food = lookupFood(ingredient.name);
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

/** Draw one food glyph. Returns "" for kinds that are not scattered (e.g. base). */
export function glyph(kind: string, food: FoodShape, x: number, y: number, rot: number, scale: number): string {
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
    case "chip":
      return `<g ${transform}><path d="M-1.9 -1.4Q0 -2.7 1.9 -1.4Q2.7 .6 1 1.9Q0 2.7 -1 1.9Q-2.7 .6 -1.9 -1.4Z" fill="${fill}"/><path d="M-1.1 -.9Q0 -1.7 1.1 -.9" stroke="${dark}" stroke-width=".5" fill="none" opacity=".7"/></g>`;
    case "shard":
      return `<g ${transform}><path d="M-2.4 -1.2L2 -1.9L2.4 .6L-1.6 2Z" fill="${fill}"/><path d="M-1.2 -1.4L.4 1.4" stroke="${dark}" stroke-width=".9" stroke-linecap="round" opacity=".85"/><path d="M1.6 -1.6L-1.4 1.2" stroke="${dark}" stroke-width=".5" stroke-linecap="round" opacity=".5"/></g>`;
    case "sprinkle":
      return `<g ${transform}><rect x="-1.7" y="-.4" width="3.4" height=".8" rx=".4" fill="${fill}"/></g>`;
    case "shred":
      return `<g ${transform}><path d="M-2 .4Q-1 -1.4 1 -.8Q2.4 -.4 1.8 1.2" stroke="${fill}" stroke-width=".9" fill="none" stroke-linecap="round"/><path d="M-1.4 .8Q0 .2 1.4 .8" stroke="${dark}" stroke-width=".5" fill="none" stroke-linecap="round" opacity=".6"/></g>`;
    case "pat":
      return `<g ${transform}><rect x="-2.8" y="-2.2" width="5.6" height="4.4" rx="1.2" fill="${fill}"/><rect x="-2.8" y="-2.2" width="5.6" height="1.8" rx="1" fill="${shade(fill, 0.3)}"/></g>`;
    case "crumb":
      return `<g ${transform}><circle r="1" fill="${fill}"/><circle cx="1.1" cy=".6" r=".6" fill="${dark}" opacity=".8"/></g>`;
    default:
      return "";
  }
}

export function baseTexture(food: FoodShape, random: () => number, radius: number): string {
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

/* ---------- high-level art helpers ---------- */
/* A small kit for drawing lit, organic objects: gradient defs, Catmull-Rom
 * silhouettes, contact shadows, and texture. Light falls from the top-left. */

/** Three-stop linear gradient def, lit from the top-left. */
export function linGrad(id: string, c: string, d: string, dx = 0.12, dy = 0, ex = 0.88, ey = 1): string {
  return `<linearGradient id="${id}" x1="${dx}" y1="${dy}" x2="${ex}" y2="${ey}"><stop offset="0" stop-color="${shade(c, 0.26)}"/><stop offset="0.5" stop-color="${c}"/><stop offset="1" stop-color="${d}"/></linearGradient>`;
}

/** Soft off-centre radial highlight def (for domes and glazed tops). */
export function radialGrad(id: string, inner: string, outer: string): string {
  return `<radialGradient id="${id}" cx="0.34" cy="0.28" r="0.82"><stop offset="0" stop-color="${inner}"/><stop offset="1" stop-color="${outer}"/></radialGradient>`;
}

/** A closed Catmull-Rom spline through points — organic, hand-drawn edges. */
export function smoothPath(points: readonly (readonly [number, number])[]): string {
  const n = points.length;
  if (n === 0) return "";
  if (n === 1) return `M${points[0]?.[0] ?? 0} ${points[0]?.[1] ?? 0}`;
  const at = (index: number): readonly [number, number] => points[((index % n) + n) % n] ?? [0, 0];
  let path = `M${at(0)[0].toFixed(1)} ${at(0)[1].toFixed(1)}`;
  for (let i = 0; i < n; i += 1) {
    const p0 = at(i - 1);
    const p1 = at(i);
    const p2 = at(i + 1);
    const p3 = at(i + 2);
    const c1x = p1[0] + (p2[0] - p0[0]) / 6;
    const c1y = p1[1] + (p2[1] - p0[1]) / 6;
    const c2x = p2[0] - (p3[0] - p1[0]) / 6;
    const c2y = p2[1] - (p3[1] - p1[1]) / 6;
    path += `C${c1x.toFixed(1)} ${c1y.toFixed(1)} ${c2x.toFixed(1)} ${c2y.toFixed(1)} ${p2[0].toFixed(1)} ${p2[1].toFixed(1)}`;
  }
  return `${path}Z`;
}

/** A blobby near-circle: radius modulated by lobes plus a little jitter. */
export function blob(cx: number, cy: number, r: number, lobes: number, amp: number, phase: number, jitter: number, random: () => number): [number, number][] {
  const count = 24;
  const points: [number, number][] = [];
  for (let i = 0; i < count; i += 1) {
    const a = (i / count) * 6.283;
    const rr = r * (1 + Math.sin(a * lobes + phase) * amp + (random() - 0.5) * jitter);
    points.push([cx + Math.cos(a) * rr, cy + Math.sin(a) * rr]);
  }
  return points;
}

/** A themed soft contact shadow (respects Light/Evening through `--pl-sh`). */
export function contactShadow(cx: number, cy: number, rx: number, ry: number): string {
  return `<ellipse class="pl-sh" style="opacity:calc(var(--pl-sh) * .55)" cx="${cx}" cy="${cy}" rx="${(rx * 1.16).toFixed(1)}" ry="${(ry * 1.16).toFixed(1)}"/><ellipse class="pl-sh" cx="${cx}" cy="${cy}" rx="${rx.toFixed(1)}" ry="${ry.toFixed(1)}"/>`;
}

/** A network of cracks/fissures for a baked surface: lit edge under a dark line. */
export function crackle(cx: number, cy: number, r: number, count: number, dark: string, light: string, random: () => number): string {
  let out = "";
  for (let k = 0; k < count; k += 1) {
    let x = cx + (random() - 0.5) * r * 0.5;
    let y = cy + (random() - 0.5) * r * 0.5;
    let ang = random() * 6.283;
    let path = `M${x.toFixed(1)} ${y.toFixed(1)}`;
    const segs = 2 + Math.floor(random() * 3);
    for (let s = 0; s < segs; s += 1) {
      const len = r * (0.1 + random() * 0.2);
      ang += (random() - 0.5) * 1.5;
      x += Math.cos(ang) * len;
      y += Math.sin(ang) * len;
      path += `L${x.toFixed(1)} ${y.toFixed(1)}`;
    }
    out += `<path d="${path}" stroke="${light}" stroke-width="1.6" fill="none" opacity=".5" stroke-linecap="round"/>`;
    out += `<path d="${path}" stroke="${dark}" stroke-width=".95" fill="none" opacity=".55" stroke-linecap="round" transform="translate(.7 .7)"/>`;
  }
  return out;
}

/** A crushed candy-cane shard: white irregular glass with a red stripe. */
export function candyShard(cx: number, cy: number, len: number, rot: number, random: () => number): string {
  const w = len * (0.3 + random() * 0.28);
  const ca = Math.cos(rot);
  const sa = Math.sin(rot);
  const pt = (lx: number, ly: number) => `${(cx + lx * ca - ly * sa).toFixed(1)} ${(cy + lx * sa + ly * ca).toFixed(1)}`;
  const L = len / 2;
  const j = (m: number) => (random() - 0.5) * m;
  const d = `M${pt(-L + j(w * 0.5), -w * 0.6 + j(w * 0.4))} L${pt(L * 0.9 + j(w * 0.4), -w + j(w * 0.4))} L${pt(L + j(w * 0.5), w * 0.6 + j(w * 0.4))} L${pt(-L * 0.9 + j(w * 0.4), w + j(w * 0.4))} Z`;
  const tint = random() < 0.25 ? "#F6E4E6" : "#F8F5EF";
  let stripe = "";
  if (random() < 0.82) {
    const t = (-0.2 + random() * 0.4) * L;
    const ang2 = (random() - 0.5) * 1.1;
    const sx = Math.cos(ang2) * w * 1.1;
    const sy = Math.sin(ang2) * w * 1.1;
    stripe = `<path d="M${pt(t - sx, -sy)} L${pt(t + sx, sy)}" stroke="#D23B34" stroke-width="${(len * 0.14).toFixed(2)}" stroke-linecap="round"/>`;
  }
  return `<g><path d="${d}" fill="${tint}"/>${stripe}<path d="${d}" fill="none" stroke="#D9D0C6" stroke-width=".35"/></g>`;
}

/** Fine powder/grain (sugar dust, crumbs) scattered in a disc. */
export function dust(cx: number, cy: number, r: number, count: number, colours: readonly string[], random: () => number): string {
  let out = "";
  for (let k = 0; k < count; k += 1) {
    const a = random() * 6.283;
    const rr = Math.sqrt(random()) * r;
    out += `<circle cx="${(cx + Math.cos(a) * rr).toFixed(1)}" cy="${(cy + Math.sin(a) * rr).toFixed(1)}" r="${(0.3 + random() * 0.5).toFixed(2)}" fill="${colours[k % colours.length] ?? "#fff"}" opacity=".72"/>`;
  }
  return out;
}

/** Small darker specks for a porous or crumbly surface, clipped by the caller. */
export function speckle(cx: number, cy: number, r: number, count: number, colour: string, random: () => number, size = 0.35): string {
  let out = "";
  for (let k = 0; k < count; k += 1) {
    const a = random() * 6.283;
    const rr = Math.sqrt(random()) * r;
    out += `<circle cx="${(cx + Math.cos(a) * rr).toFixed(1)}" cy="${(cy + Math.sin(a) * rr).toFixed(1)}" r="${(size * (0.6 + random() * 0.8)).toFixed(2)}" fill="${colour}" opacity=".3"/>`;
  }
  return out;
}

/** Inner radius and ceramic for a bowl-family vessel, plus its drawn frame. */
function vesselFrame(ctx: PlateContext, vessel: string) {
  const random = ctx.random;
  const ceramicKey = ctx.art.ceramic && CERAMIC[ctx.art.ceramic]
    ? ctx.art.ceramic
    : CERAMIC_KEYS[Math.floor(random() * 4)] ?? "cream";
  const ceramic = CERAMIC[ceramicKey] ?? DEFAULT_CERAMIC;
  const skillet = vessel === "skillet";
  const [cc, cd, cl] = skillet ? ["#33342F", "#22231F", "#4A4B45"] : ceramic;
  const inner = vessel === "plate" ? 36 : skillet ? 39 : 35.5;
  const wall = vessel === "plate" ? 41 : skillet ? 43 : 41.5;
  let out = `<ellipse class="pl-sh" cx="50" cy="53.5" rx="46" ry="45"/>`;
  if (skillet) out += `<rect x="84" y="45.5" width="16" height="9" rx="4" fill="${cd}" transform="rotate(-34 50 50)"/>`;
  out += `<circle cx="50" cy="50" r="47" fill="${cc}"/><circle cx="50" cy="50" r="46" fill="none" stroke="${cl}" stroke-width="1.2" opacity=".9"/>`;
  if (!skillet) {
    for (let index = 0; index < 10; index += 1) {
      const a = random() * 6.283;
      const r = 42 + random() * 4;
      out += `<circle cx="${(50 + Math.cos(a) * r).toFixed(1)}" cy="${(50 + Math.sin(a) * r).toFixed(1)}" r=".45" fill="${cd}" opacity=".7"/>`;
    }
  }
  out += `<circle cx="50" cy="50" r="${wall}" fill="${cd}"/>`;
  return { cc, cd, inner, out };
}

/** A filled bowl/plate/skillet/soup seen from above. */
export function vesselScene(ctx: PlateContext, vessel: string): string {
  const { inner, out: frame } = vesselFrame(ctx, vessel);
  const random = ctx.random;
  const base = ctx.base;
  let out = frame;
  out += `<circle cx="50" cy="50" r="${inner}" fill="${base.c}"/><g clip-path="url(#${ctx.id})">${baseTexture(base, random, inner)}`;
  const items = ctx.items.filter((item) => FOOD[item[0]]);
  const clusters = items.filter((item) => !["seed", "dust", "drizzle"].includes(F(item[0]).k));
  const tops = items.filter((item) => ["seed", "dust"].includes(F(item[0]).k));
  const driz = items.filter((item) => F(item[0]).k === "drizzle");
  const scatter = ctx.art.layout === "scatter" || base.tex === "leaf" || base.tex === "liquid" || base.tex === "swirl";
  const main = clusters.filter((item) => !(item[1] && item[1] <= 2));
  const accents = clusters.filter((item) => item[1] && item[1] <= 2);
  const n = main.length;
  const start = random() * 6.283;
  const growth = (ctx.art.scale ?? 1) * 1.32;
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
  out += `</g><circle cx="50" cy="50" r="${inner}" fill="url(#${ctx.id}g)"/><circle cx="50" cy="50" r="${inner}" fill="none" stroke="#000" stroke-opacity=".12" stroke-width=".8"/>`;
  return out;
}

/** A bowl-family vessel after the meal is eaten: clean dish, a smear, crumbs. */
export function vesselRemnant(ctx: PlateContext, vessel: string): string {
  const { cc, inner, out: frame } = vesselFrame(ctx, vessel);
  const random = ctx.random;
  const base = ctx.base;
  let out = frame;
  out += `<circle cx="50" cy="50" r="${inner}" fill="${shade(cc, 0.12)}"/><circle cx="50" cy="50" r="${inner}" fill="url(#${ctx.id}g)"/>`;
  out += `<path d="M${50 - inner * 0.5} ${50 + inner * 0.25}Q50 ${50 + inner * 0.75} ${50 + inner * 0.45} ${50 + inner * 0.1}" stroke="${base.c}" stroke-width="4.5" fill="none" stroke-linecap="round" opacity=".45" clip-path="url(#${ctx.id})"/>`;
  const foods = ctx.items.map((item) => F(item[0])).filter(Boolean);
  for (let index = 0; index < 7; index += 1) {
    const food = foods[index % Math.max(1, foods.length)] ?? base;
    const a = random() * 6.283;
    const r = Math.sqrt(random()) * inner * 0.8;
    out += `<circle cx="${(50 + Math.cos(a) * r).toFixed(1)}" cy="${(50 + Math.sin(a) * r).toFixed(1)}" r="${(0.6 + random() * 0.8).toFixed(2)}" fill="${food.c}" opacity=".85"/>`;
  }
  return out;
}

/** A lidded, taped portion box — the `box` state, independent of form. */
export function boxScene(ctx: PlateContext): string {
  const base = ctx.base;
  const random = ctx.random;
  const items = ctx.items.filter((item) => FOOD[item[0]] && !["seed", "dust", "drizzle", "dollop"].includes(F(item[0]).k));
  let out = `<rect class="pl-sh" x="7" y="16" width="86" height="74" rx="14"/><rect x="7" y="13" width="86" height="74" rx="14" fill="var(--box-rim)"/><rect x="13" y="19" width="74" height="62" rx="9" fill="${base.c}"/><g clip-path="url(#${ctx.id})">`;
  items.slice(0, 4).forEach((item, index) => {
    const food = F(item[0]);
    const cx = 24 + (index % 2) * 40 + random() * 10;
    const cy = 34 + Math.floor(index / 2) * 30 + random() * 4;
    for (let k = 0; k < 9; k += 1) {
      out += glyph(food.k, food, cx + (random() - 0.5) * 30, cy + (random() - 0.5) * 24, random() * 360, 1.5);
    }
  });
  out += `</g><rect x="13" y="19" width="74" height="62" rx="9" fill="var(--box-lid)"/><path d="M22 28H70" stroke="#fff" stroke-width="2" stroke-linecap="round" opacity=".35"/>`;
  out += `<g transform="rotate(-7 50 50)"><rect x="24" y="42" width="52" height="16" rx="1.5" fill="var(--tape)"/><path d="M30 48H62M30 53H52" stroke="var(--tape-ink)" stroke-width="1.6" stroke-linecap="round" opacity=".75"/></g>`;
  return out;
}

/** Dashed placeholder for the `skipped` state. */
export function skippedOutline(outline: "circle" | "rect"): string {
  if (outline === "circle") {
    return `<circle cx="50" cy="50" r="45" fill="none" stroke="currentColor" stroke-width="1.4" stroke-dasharray="3 4" opacity=".4"/><circle cx="50" cy="50" r="35.5" fill="none" stroke="currentColor" stroke-width="1" stroke-dasharray="2 4" opacity=".25"/>`;
  }
  return `<rect x="12" y="12" width="76" height="76" rx="16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-dasharray="3 4" opacity=".4"/><rect x="22" y="22" width="56" height="56" rx="12" fill="none" stroke="currentColor" stroke-width="1" stroke-dasharray="2 4" opacity=".25"/>`;
}

/** The rising steam overlay for the `cooking` state. */
export function steam(): string {
  return `<g class="steam"><path d="M38 30q-4-6 0-12t0-12"/><path d="M50 26q-4-6 0-12t0-12"/><path d="M62 30q-4-6 0-12t0-12"/></g>`;
}

/** The completion tick for the `eaten` state. */
export function tickMark(): string {
  return `<g class="pl-tick"><circle cx="50" cy="50" r="13" fill="var(--ok)"/><path d="M43.5 50.5l4.4 4.4 8.8-9.4" fill="none" stroke="var(--ok-on)" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round"/></g>`;
}

/** A neutral eaten plate for forms without their own remnant: dish plus crumbs. */
export function genericRemnant(ctx: PlateContext): string {
  const cream = CERAMIC.cream ?? DEFAULT_CERAMIC;
  const random = ctx.random;
  const foods = ctx.items.map((item) => F(item[0])).filter(Boolean);
  let out = contactShadow(50, 54, 40, 38);
  out += `<circle cx="50" cy="50" r="42" fill="${cream[0]}"/><circle cx="50" cy="50" r="41" fill="none" stroke="${cream[2]}" stroke-width="1.2"/>`;
  out += `<circle cx="50" cy="50" r="35" fill="${shade(cream[0], 0.1)}"/><circle cx="50" cy="50" r="35" fill="url(#${ctx.id}g)"/>`;
  for (let index = 0; index < 10; index += 1) {
    const food = foods[index % Math.max(1, foods.length)] ?? ctx.base;
    const a = random() * 6.283;
    const r = Math.sqrt(random()) * 24;
    out += `<circle cx="${(50 + Math.cos(a) * r).toFixed(1)}" cy="${(50 + Math.sin(a) * r).toFixed(1)}" r="${(0.7 + random() * 0.9).toFixed(2)}" fill="${food.c}" opacity=".8"/>`;
  }
  return out;
}
