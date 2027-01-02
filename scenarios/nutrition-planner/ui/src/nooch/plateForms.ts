/*
 * The dish forms (archetypes).
 *
 * A form is a strategy for composing a meal's face: a bowl of food, a cookie,
 * a burger, a mug. `deriveForm` picks one deterministically from the recipe's
 * name, ingredients, meal slots, and any explicit `art.form`; `FORMS` maps each
 * form to its renderer. Adding a form is a localized, data-driven change.
 *
 * Renderers draw lit, organic objects: gradient volumes, Catmull-Rom
 * silhouettes, contact shadows, and surface texture, so the fallback reads as
 * food rather than flat clip-art.
 */
import { CERAMIC, FORM_PALETTE, namesInclude, cookieColor, drinkColor, smoothieColor } from "./plateData";
import {
  DEFAULT_CERAMIC, F, blob, candyShard, clamp, contactShadow, crackle, deriveBase, deriveItems, dust, glyph, hashStr,
  linGrad, radialGrad, resolveIngredients, rng, shade, smoothPath, speckle, vesselRemnant, vesselScene,
  type PlateContext,
} from "./plateCanvas";
import type { DerivedItem, FoodShape, PlateInput, PlateState } from "./plateTypes";

export const FORM_KEYS = [
  "bowl", "plate", "skillet", "soup",
  "cookie", "bar", "muffin", "cake", "toast", "stack",
  "wrap", "sandwich", "taco", "pizza", "salad", "glass", "mug",
] as const;

export type FormKey = (typeof FORM_KEYS)[number];

export type FormDef = {
  label: string;
  /** Silhouette used for the `skipped` placeholder. */
  outline: "circle" | "rect";
  /** clipPath shape markup for the form's content. */
  clip: string;
  scene: (ctx: PlateContext) => string;
  /** What remains when the meal is eaten; defaults to a neutral plate. */
  remnant?: (ctx: PlateContext) => string;
};

const FULL_RECT = '<rect x="0" y="0" width="100" height="100"/>';
const item = (ctx: PlateContext, keys: readonly string[]) => ctx.items.find((i) => keys.includes(i[0]));
const R2 = (n: number) => n.toFixed(1);

/** Scatter glyphs of one food within an ellipse — chips, toppings, nuts. */
function scatter(food: FoodShape, cx: number, cy: number, rx: number, ry: number, count: number, random: () => number, scale = 1): string {
  let out = "";
  for (let k = 0; k < count; k += 1) {
    const a = random() * 6.283;
    const r = Math.sqrt(random());
    out += glyph(food.k, food, cx + Math.cos(a) * r * rx, cy + Math.sin(a) * r * ry, random() * 360, scale * (0.9 + random() * 0.2));
  }
  return out;
}

/** Colour dots for a filling cross-section; works for base foods too. */
function fillDots(cx: number, cy: number, rx: number, ry: number, foods: readonly FoodShape[], random: () => number): string {
  let out = "";
  foods.forEach((food, index) => {
    const a = random() * 6.283 + index;
    const r = Math.sqrt(random());
    out += `<circle cx="${R2(cx + Math.cos(a) * r * rx)}" cy="${R2(cy + Math.sin(a) * r * ry)}" r="${(1.4 + random() * 0.9).toFixed(1)}" fill="${food.c}"/>`;
  });
  return out;
}

/* ---------- bowl family ---------- */

const bowl: FormDef = { label: "Bowl", outline: "circle", clip: '<circle cx="50" cy="50" r="35.5"/>', scene: (c) => vesselScene(c, "bowl"), remnant: (c) => vesselRemnant(c, "bowl") };
const plate: FormDef = { label: "Plate", outline: "circle", clip: '<circle cx="50" cy="50" r="36"/>', scene: (c) => vesselScene(c, "plate"), remnant: (c) => vesselRemnant(c, "plate") };
const skillet: FormDef = { label: "Skillet", outline: "circle", clip: '<circle cx="50" cy="50" r="39"/>', scene: (c) => vesselScene(c, "skillet"), remnant: (c) => vesselRemnant(c, "skillet") };
const soup: FormDef = { label: "Soup", outline: "circle", clip: '<circle cx="50" cy="50" r="35.5"/>', scene: (c) => vesselScene(c, "soup"), remnant: (c) => vesselRemnant(c, "soup") };

/* ---------- sweet + baked ---------- */

function cookieScene(ctx: PlateContext): string {
  const names = ctx.ingredients.map((i) => i.name);
  const [c, d] = cookieColor(names);
  const id = ctx.id;
  const chips = item(ctx, ["chocolatechip"]);
  const choc = item(ctx, ["chocolate", "whitechocolate"]);
  const candy = item(ctx, ["candy"]);
  const chocCookie = namesInclude(names, ["Cocoa powder", "Dutch-processed cocoa powder", "Unsweetened cocoa", "Cocoa", "Chocolate chips", "Non-dairy chocolate chips", "Dark chocolate", "Chocolate"]);
  const chipColour = chocCookie ? "#5C3824" : "#6B4A2E";
  const big = smoothPath(blob(46, 55, 30, 11, 0.035, ctx.random() * 6.283, 0.02, ctx.random));
  const small = smoothPath(blob(76, 31, 15, 10, 0.05, ctx.random() * 6.283, 0.025, ctx.random));
  const defs = `<defs>${radialGrad(`${id}c`, shade(c, 0.2), d)}${radialGrad(`${id}k`, shade(chipColour, 0.34), chipColour)}${radialGrad(`${id}d`, "#ffffff", shade(c, 0.25))}<clipPath id="${id}cb"><path d="${big}"/></clipPath><clipPath id="${id}cs"><path d="${small}"/></clipPath></defs>`;
  const one = (path: string, clip: string, cx: number, cy: number, r: number, sweet: boolean): string => {
    let o = contactShadow(cx, cy + r * 0.58, r * 1.06, r * 0.26);
    o += `<path d="${path}" fill="url(#${id}c)"/>`;
    o += `<path d="${path}" fill="none" stroke="${shade(d, -0.2)}" stroke-width="1.8" opacity=".5"/>`;
    o += `<g clip-path="url(#${clip})">`;
    o += `<ellipse cx="${R2(cx - r * 0.3)}" cy="${R2(cy - r * 0.34)}" rx="${R2(r * 0.66)}" ry="${R2(r * 0.5)}" fill="url(#${id}d)" opacity=".16"/>`;
    o += crackle(cx, cy, r, Math.round(r * 0.5), "#170B06", shade(c, 0.38), ctx.random);
    o += crackle(cx, cy, r, Math.round(r * 0.28), "#170B06", shade(c, 0.3), ctx.random);
    o += speckle(cx, cy, r * 0.96, Math.round(r * 0.8), shade(d, -0.1), ctx.random, 0.4);
    const chipCount = chips ? clamp(Math.round((chips[1] || 10) * 1.1), 6, 12) : 0;
    if (chipCount) {
      for (let k = 0; k < chipCount; k += 1) {
        const a = ctx.random() * 6.283;
        const rr = Math.sqrt(ctx.random()) * r * 0.86;
        const x = cx + Math.cos(a) * rr;
        const y = cy + Math.sin(a) * rr;
        const s = (2.2 + ctx.random() * 1.5) * (r / 30);
        o += `<ellipse cx="${R2(x)}" cy="${R2(y)}" rx="${R2(s)}" ry="${R2(s * 0.8)}" fill="url(#${id}k)" transform="rotate(${(ctx.random() * 60 - 30).toFixed(0)} ${R2(x)} ${R2(y)})"/>`;
        o += `<ellipse cx="${R2(x - s * 0.3)}" cy="${R2(y - s * 0.35)}" rx="${R2(s * 0.3)}" ry="${R2(s * 0.24)}" fill="#fff" opacity=".28"/>`;
      }
    }
    if (choc) o += scatter(F(choc[0] === "whitechocolate" ? "whitechocolate" : "chocolate"), cx, cy, r * 0.78, r * 0.78, 5, ctx.random, 1);
    if (sweet && candy) {
      const n = clamp(Math.round((candy[1] || 8) * 1.8), 12, 18);
      for (let k = 0; k < n; k += 1) {
        const a = ctx.random() * 6.283;
        const rr = Math.sqrt(ctx.random()) * r * 0.74;
        o += candyShard(cx + Math.cos(a) * rr, cy + Math.sin(a) * rr, r * (0.11 + ctx.random() * 0.12), ctx.random() * 6.283, ctx.random);
      }
      o += dust(cx, cy, r * 0.8, 40, ["#FBF7F2", "#F3C9CE", "#E7A6AD", "#FFFFFF"], ctx.random);
    }
    o += `</g>`;
    return o;
  };
  return defs + one(small, `${id}cs`, 76, 31, 15, false) + one(big, `${id}cb`, 46, 55, 30, true);
}

function cookieRemnant(ctx: PlateContext): string {
  const [c, d] = cookieColor(ctx.ingredients.map((i) => i.name));
  const cream = CERAMIC.cream ?? DEFAULT_CERAMIC;
  const id = ctx.id;
  const bite = smoothPath(blob(46, 54, 26, 9, 0.05, ctx.random() * 6.283, 0.012, ctx.random));
  const defs = `<defs>${linGrad(`${id}c`, c, d)}<clipPath id="${id}b"><path d="${bite}"/></clipPath></defs>`;
  let o = contactShadow(50, 72, 32, 7);
  o += `<path d="${bite}" fill="url(#${id}c)"/>`;
  o += `<path d="${bite}" fill="none" stroke="${shade(d, -0.12)}" stroke-width="1.2" opacity=".4"/>`;
  o += `<g clip-path="url(#${id}b)">${speckle(46, 54, 24, 16, shade(d, -0.05), ctx.random, 0.5)}`;
  o += `<path d="M56 30 Q68 40 74 56 Q64 62 58 50 Q62 40 56 30 Z" fill="${cream[0]}"/>`;
  o += `</g>`;
  o += `<ellipse class="pl-sh" cx="66" cy="44" rx="12" ry="10"/>`;
  o += scatter(F("crumb"), 44, 62, 24, 10, 12, ctx.random, 1.1);
  return defs + o;
}

function barScene(ctx: PlateContext): string {
  const [c] = cookieColor(ctx.ingredients.map((i) => i.name));
  const top = item(ctx, ["chocolate"]) ?? item(ctx, ["jam"]) ?? item(ctx, ["cream"]) ?? item(ctx, ["icing"]);
  const topC = top ? F(top[0]).c : shade(c, 0.12);
  const topD = top ? (F(top[0]).d ?? shade(topC, -0.28)) : shade(c, -0.06);
  const nuts = item(ctx, ["walnut", "almond", "peanut"]);
  const id = ctx.id;
  // A chunky portion block in 3/4: crackled glossy top, cakey front, dark side.
  const A = [24, 54] as const, Bp = [60, 54] as const, C = [70, 43] as const, D = [34, 43] as const;
  const H = 28;
  const topFace = `M${A[0]} ${A[1]} L${Bp[0]} ${Bp[1]} L${C[0]} ${C[1]} L${D[0]} ${D[1]} Z`;
  const frontFace = `M${A[0]} ${A[1]} L${Bp[0]} ${Bp[1]} L${Bp[0]} ${Bp[1] + H} L${A[0]} ${A[1] + H} Z`;
  const rightFace = `M${Bp[0]} ${Bp[1]} L${C[0]} ${C[1]} L${C[0]} ${C[1] + H} L${Bp[0]} ${Bp[1] + H} Z`;
  const defs = `<defs>${linGrad(`${id}t`, shade(topC, 0.16), topD)}${linGrad(`${id}f`, shade(c, 0.08), shade(c, -0.2))}${linGrad(`${id}r`, shade(c, -0.28), shade(c, -0.54))}<clipPath id="${id}n"><path d="${topFace}"/></clipPath><clipPath id="${id}g"><path d="${frontFace}"/></clipPath></defs>`;
  let o = contactShadow(50, A[1] + H + 7, 27, 5.5);
  o += `<path d="${rightFace}" fill="url(#${id}r)"/>`;
  o += `<path d="${frontFace}" fill="url(#${id}f)"/>`;
  o += `<path d="${topFace}" fill="url(#${id}t)"/>`;
  o += `<g clip-path="url(#${id}n)"><ellipse cx="44" cy="47" rx="13" ry="4" fill="#fff" opacity=".12"/>${crackle(48, 48, 21, 7, "#170B06", shade(topC, 0.5), ctx.random)}</g>`;
  o += `<g clip-path="url(#${id}g)">${speckle(42, A[1] + H / 2, 16, 24, shade(c, -0.32), ctx.random, 0.4)}</g>`;
  if (nuts) o += scatter(F(nuts[0]), 48, 48, 15, 5, 5, ctx.random, 0.85);
  o += `<path d="${topFace}" fill="none" stroke="${shade(topD, -0.12)}" stroke-width=".8" opacity=".4"/>`;
  o += `<path d="M${A[0]} ${A[1]} L${A[0]} ${A[1] + H}" stroke="${shade(c, -0.42)}" stroke-width=".8" opacity=".35"/>`;
  return defs + o;
}

function muffinScene(ctx: PlateContext): string {
  const [c, d] = cookieColor(ctx.ingredients.map((i) => i.name));
  const chips = item(ctx, ["chocolatechip"]);
  const berries = item(ctx, ["blueberry"]) ?? item(ctx, ["cherrytomato", "driedfruit"]);
  const id = ctx.id;
  // A fluted paper liner with a domed top overflowing it.
  const liner = "M22 60 L31 84 Q50 88 69 84 L78 60 Q50 65 22 60 Z";
  const dome = "M22 60 Q19 38 50 35 Q81 38 78 60 Q64 67 50 66 Q36 67 22 60 Z";
  const defs = `<defs>${linGrad(`${id}l`, FORM_PALETTE.wrapper[0], FORM_PALETTE.wrapper[1])}${radialGrad(`${id}m`, shade(c, 0.26), d)}<clipPath id="${id}t"><path d="${dome}"/></clipPath></defs>`;
  let o = contactShadow(50, 87, 26, 6);
  o += `<path d="${liner}" fill="url(#${id}l)"/>`;
  for (let k = 1; k < 8; k += 1) {
    const t = k / 8;
    o += `<path d="M${R2(22 + t * 56)} 61 L${R2(31 + t * 38)} 84" stroke="${shade(FORM_PALETTE.wrapper[1], -0.08)}" stroke-width="1" opacity=".35"/>`;
  }
  o += `<path d="${dome}" fill="url(#${id}m)"/>`;
  o += `<g clip-path="url(#${id}t)">`;
  o += crackle(50, 50, 24, 5, "#1C0E08", shade(c, 0.34), ctx.random);
  o += speckle(50, 50, 28, 22, shade(d, -0.06), ctx.random, 0.5);
  if (chips) o += scatter(F("chocolatechip"), 50, 50, 25, 12, 9, ctx.random, 1.1);
  if (berries) o += scatter(F("blueberry"), 50, 50, 25, 12, 6, ctx.random, 1.1);
  o += `</g>`;
  o += `<path d="${dome}" fill="none" stroke="${shade(d, -0.14)}" stroke-width="1" opacity=".4"/>`;
  o += `<ellipse cx="40" cy="44" rx="12" ry="6" fill="#fff" opacity=".15"/>`;
  return defs + o;
}

function cakeScene(ctx: PlateContext): string {
  const names = ctx.ingredients.map((i) => i.name);
  const [sponge, spongeD] = cookieColor(names);
  const icing = item(ctx, ["icing"]) ?? item(ctx, ["cream"]) ?? item(ctx, ["yogurt"]);
  const icingC = icing ? F(icing[0]).c : "#F7EFE0";
  const icingD = icing ? (F(icing[0]).d ?? shade(icingC, -0.18)) : "#E4D6BC";
  const jam = item(ctx, ["jam", "cherry", "berry", "strawberry"]);
  const jamC = jam ? F(jam[0]).c : "#B23A48";
  const lemon = namesInclude(names, ["Lemon", "Lime"]);
  const id = ctx.id;
  // A wedge cut from a round cake, in 3/4: tip at the left, frosted rim at the right.
  const T = [28, 59] as const, B = [28, 85] as const, N = [56, 56] as const, NB = [56, 82] as const, Fr = [69, 44] as const, FB = [69, 70] as const;
  const farFace = `M${T[0]} ${T[1]} L${Fr[0]} ${Fr[1]} L${FB[0]} ${FB[1]} L${B[0]} ${B[1]} Z`;
  const rim = `M${N[0]} ${N[1]} Q${Fr[0] + 3} ${Fr[1] + 7} ${Fr[0]} ${Fr[1]} L${FB[0]} ${FB[1]} Q${Fr[0] + 1} ${FB[1] - 6} ${NB[0]} ${NB[1]} Z`;
  const top = `M${T[0]} ${T[1]} L${N[0]} ${N[1]} Q${Fr[0] + 2} ${Fr[1] + 8} ${Fr[0]} ${Fr[1]} Z`;
  const nearFace = `M${T[0]} ${T[1]} L${N[0]} ${N[1]} L${NB[0]} ${NB[1]} L${B[0]} ${B[1]} Z`;
  const defs = `<defs>${linGrad(`${id}s`, sponge, spongeD)}${linGrad(`${id}f`, shade(spongeD, -0.14), shade(spongeD, -0.44))}${linGrad(`${id}i`, shade(icingC, 0.14), icingD)}<clipPath id="${id}n"><path d="${nearFace}"/></clipPath></defs>`;
  let o = contactShadow(48, 87, 25, 5);
  o += `<path d="${farFace}" fill="url(#${id}f)"/>`;
  o += `<path d="${rim}" fill="url(#${id}i)"/>`;
  o += `<path d="${top}" fill="url(#${id}i)"/>`;
  o += `<path d="${top}" fill="none" stroke="${shade(icingD, -0.12)}" stroke-width=".8" opacity=".4"/>`;
  o += `<path d="${nearFace}" fill="url(#${id}s)"/>`;
  o += `<g clip-path="url(#${id}n)">`;
  // layers: a cream filling and a jam line through the cut face
  o += `<path d="M28 66 L56 63 L56 67 L28 70 Z" fill="${shade(icingC, 0.05)}"/>`;
  o += `<path d="M28 71 L56 68 L56 70.5 L28 73.5 Z" fill="${jamC}" opacity=".85"/>`;
  o += `<path d="M28 76 L56 73 L56 75.5 L28 78.5 Z" fill="${shade(icingC, 0.05)}"/>`;
  o += speckle(42, 62, 12, 16, shade(spongeD, -0.12), ctx.random, 0.4);
  o += `</g>`;
  o += `<path d="${nearFace}" fill="none" stroke="${shade(spongeD, -0.24)}" stroke-width=".9" opacity=".5"/>`;
  // icing drip over the near cut edge
  o += `<path d="M28 59 L56 56 Q52 62 46 61 Q40 66 34 63 Q30 65 28 62 Z" fill="url(#${id}i)"/>`;
  o += `<path d="M56 56 Q60 60 62 58" fill="none" stroke="${shade(icingD, -0.1)}" stroke-width="1" opacity=".5"/>`;
  if (lemon) {
    for (let k = 0; k < 3; k += 1) {
      const y = 48 + k * 3;
      o += `<path d="M34 ${y} Q44 ${y - 3} 56 ${y - 1}" stroke="#E7C74A" stroke-width="1.5" fill="none" opacity=".85" stroke-linecap="round"/>`;
    }
  }
  o += `<ellipse cx="40" cy="48" rx="7" ry="3.4" fill="#fff" opacity=".2"/>`;
  // a cherry on the frosted top
  o += `<g transform="translate(63 41)"><circle r="4.4" fill="#C0392B"/><circle cx="-1.4" cy="-1.4" r="1.4" fill="#E06A5C" opacity=".8"/><path d="M0 -4 q2.4 -4 5.6 -5.2" stroke="#3E7A45" stroke-width="1.1" fill="none" stroke-linecap="round"/></g>`;
  return defs + o;
}

/* ---------- breakfast ---------- */

function toastScene(ctx: PlateContext): string {
  const spread = item(ctx, ["avocado"]) ?? item(ctx, ["butter"]) ?? item(ctx, ["jam"]) ?? item(ctx, ["pb"]);
  const spreadC = spread ? F(spread[0]).c : "#E8D5A6";
  const toppings = ctx.items.filter((i) => ["cherrytomato", "blueberry", "banana", "driedfruit", "walnut", "sesame", "radish", "cucumber", "sprig"].includes(i[0]));
  const id = ctx.id;
  // A slice of toast in 3/4: a crust edge under a golden slice, spread on top.
  const bread = "M28 82 L28 46 C28 37 35 32 43 35 C47 28 57 28 61 35 C70 33 75 39 75 48 L75 82 C75 87 68 89 61 89 L42 89 C35 89 28 87 28 82 Z";
  const inset = (s: number) => `transform="translate(51 60) scale(${s}) translate(-51 -60)"`;
  const spreadPath = smoothPath(blob(50, 59, 19, 7, 0.1, ctx.random() * 6.283, 0.02, ctx.random));
  const defs = `<defs>${linGrad(`${id}c`, FORM_PALETTE.crust[0], FORM_PALETTE.crust[1])}${linGrad(`${id}r`, FORM_PALETTE.crumb[0], FORM_PALETTE.crumb[1])}${radialGrad(`${id}s`, shade(spreadC, 0.24), shade(spreadC, -0.18))}<clipPath id="${id}b"><path d="${bread}"/></clipPath><clipPath id="${id}p"><path d="${spreadPath}"/></clipPath></defs>`;
  let o = contactShadow(52, 91, 25, 5);
  o += `<path d="${bread}" transform="translate(2.5 4)" fill="${shade(FORM_PALETTE.crust[1], -0.22)}"/>`;
  o += `<path d="${bread}" fill="url(#${id}c)"/>`;
  o += `<path d="${bread}" ${inset(0.9)} fill="url(#${id}r)"/>`;
  o += `<path d="${spreadPath}" fill="url(#${id}s)"/>`;
  o += `<g clip-path="url(#${id}p)">${speckle(50, 59, 18, 20, shade(spreadC, -0.22), ctx.random, 0.5)}<ellipse cx="42" cy="51" rx="8" ry="5" fill="#fff" opacity=".18"/></g>`;
  o += `<g clip-path="url(#${id}b)">${speckle(50, 60, 22, 26, FORM_PALETTE.crumb[1], ctx.random, 0.4)}</g>`;
  for (const t of toppings.slice(0, 3)) o += scatter(F(t[0]), 50, 59, 13, 12, Math.min(t[1] || 6, 9), ctx.random, 1);
  o += `<path d="${spreadPath}" fill="none" stroke="${shade(spreadC, -0.3)}" stroke-width=".8" opacity=".35"/>`;
  o += `<path d="${bread}" fill="none" stroke="${shade(FORM_PALETTE.crust[1], -0.24)}" stroke-width="1" opacity=".5"/>`;
  return defs + o;
}

function stackScene(ctx: PlateContext): string {
  const [c, d] = cookieColor(ctx.ingredients.map((i) => i.name));
  const syrup = item(ctx, ["maple"]) ?? item(ctx, ["jam"]);
  const berries = item(ctx, ["blueberry"]) ?? item(ctx, ["cherrytomato", "raspberry"]);
  const butter = item(ctx, ["butter"]);
  const id = ctx.id;
  const syrupC = syrup ? F(syrup[0]).c : "#B8742B";
  // A stack of discs seen from the side: each shows its edge and its top.
  const disc = (cy: number, rx: number, ry: number): string => {
    let s = `<path d="M${R2(50 - rx)} ${R2(cy)} L${R2(50 - rx)} ${R2(cy + 3)} Q${R2(50 - rx)} ${R2(cy + 3 + ry)} 50 ${R2(cy + 3 + ry)} Q${R2(50 + rx)} ${R2(cy + 3 + ry)} ${R2(50 + rx)} ${R2(cy + 3)} L${R2(50 + rx)} ${R2(cy)} Z" fill="url(#${id}e)"/>`;
    s += `<ellipse cx="50" cy="${R2(cy)}" rx="${R2(rx)}" ry="${R2(ry)}" fill="url(#${id}p)"/>`;
    return s;
  };
  const defs = `<defs>${linGrad(`${id}p`, shade(c, 0.16), d)}${linGrad(`${id}e`, shade(c, -0.16), shade(c, -0.44))}<clipPath id="${id}t"><ellipse cx="50" cy="52" rx="27" ry="8"/></clipPath></defs>`;
  let o = contactShadow(50, 87, 34, 7);
  o += disc(78, 31, 8);
  o += disc(70, 30, 8);
  o += disc(62, 29, 8);
  o += disc(54, 28, 8);
  o += `<g clip-path="url(#${id}t)">`;
  o += `<ellipse cx="41" cy="49" rx="15" ry="5" fill="#fff" opacity=".14"/>`;
  if (berries) o += scatter(F(berries[0]), 50, 52, 20, 5, 7, ctx.random, 1);
  o += `</g>`;
  if (syrup) {
    o += `<path d="M30 52 Q33 45 50 44 Q67 45 70 52 Q62 56 50 56 Q38 56 30 52 Z" fill="${syrupC}"/>`;
    o += `<ellipse cx="44" cy="49" rx="9" ry="3" fill="${shade(syrupC, 0.42)}" opacity=".7"/>`;
    for (const [x, len] of [[34, 12], [44, 18], [56, 16], [66, 10]] as const) {
      o += `<path d="M${x} 55 Q${x + 2} ${55 + len * 0.6} ${x} ${55 + len}" stroke="${syrupC}" stroke-width="3" fill="none" stroke-linecap="round" opacity=".92"/>`;
    }
  }
  if (butter) o += glyph("pat", F("butter"), 52, 48, -8, 1.3);
  o += `<ellipse cx="50" cy="54" rx="28" ry="8" fill="none" stroke="${shade(d, -0.06)}" stroke-width="1" opacity=".35"/>`;
  return defs + o;
}

/* ---------- handhelds ---------- */

function wrapScene(ctx: PlateContext): string {
  const id = ctx.id;
  const fills: readonly DerivedItem[] = ctx.items.filter((i) => ["rice", "brownrice", "quinoa", "blackbean", "kidney", "whitebean", "corn", "lettuce", "greens", "tomato", "cheese", "patty", "tofu", "guac", "salsa"].includes(i[0]));
  const foods = (fills.length ? fills : [["blackbean", 6] as DerivedItem]).slice(0, 5).map((f) => F(f[0]));
  const defs = `<defs>${linGrad(`${id}t`, shade(FORM_PALETTE.tortilla[0], 0.06), FORM_PALETTE.tortilla[1])}${linGrad(`${id}e`, shade(FORM_PALETTE.tortilla[1], -0.05), shade(FORM_PALETTE.tortilla[1], -0.3))}<clipPath id="${id}b"><rect x="16" y="43" width="56" height="26" rx="13"/></clipPath></defs>`;
  let o = `<g transform="rotate(-13 50 56)">`;
  o += contactShadow(50, 73, 35, 7);
  o += `<rect x="16" y="43" width="56" height="26" rx="13" fill="url(#${id}t)"/>`;
  o += `<g clip-path="url(#${id}b)">`;
  for (const x of [30, 44]) o += `<path d="M${x} 44 Q${x + 4} 56 ${x} 68" stroke="${shade(FORM_PALETTE.tortilla[1], -0.05)}" stroke-width="1.2" fill="none" opacity=".4"/>`;
  for (const x of [24, 38, 52, 62]) o += `<path d="M${x} 44 L${x + 4} 68" stroke="#8A5A2B" stroke-width="3" fill="none" opacity=".18" stroke-linecap="round"/>`;
  o += `<ellipse cx="44" cy="48" rx="20" ry="4" fill="#fff" opacity=".14"/>`;
  o += `</g>`;
  for (let k = 0; k < 3; k += 1) {
    const x = 18 + k * 5;
    o += `<path d="M${x} 45 Q${x + 5} 56 ${x} 67" stroke="${shade(FORM_PALETTE.tortilla[1], -0.18)}" stroke-width="1.3" fill="none" opacity=".55"/>`;
  }
  o += `<ellipse cx="71" cy="56" rx="8.5" ry="13.5" fill="url(#${id}e)"/>`;
  o += `<ellipse cx="71" cy="56" rx="6.6" ry="11" fill="#EFE0BE"/>`;
  o += fillDots(71, 56, 5.6, 9.6, [...foods, ...foods, ...foods, ...foods], ctx.random);
  o += glyph("leaf", F("lettuce"), 70, 51, 12, 1.05);
  o += glyph("leaf", F("lettuce"), 72, 60, -18, 0.9);
  o += `<ellipse cx="71" cy="56" rx="6.6" ry="11" fill="none" stroke="${shade(FORM_PALETTE.tortilla[1], -0.25)}" stroke-width=".8" opacity=".5"/>`;
  o += `<rect x="16" y="43" width="56" height="26" rx="13" fill="none" stroke="#fff" stroke-opacity=".2" stroke-width="1.4"/>`;
  o += `</g>`;
  return defs + o;
}

function sandwichScene(ctx: PlateContext): string {
  const id = ctx.id;
  const defs = `<defs>${linGrad(`${id}b`, FORM_PALETTE.bun[0], FORM_PALETTE.bun[1])}${linGrad(`${id}p`, "#6E4A32", "#4A2E1E")}${linGrad(`${id}c`, "#F2C94C", "#D9A82B")}</defs>`;
  let o = contactShadow(50, 78, 32, 6);
  o += `<rect x="20" y="58" width="60" height="16" rx="8" fill="url(#${id}b)"/>`;
  o += `<rect x="20" y="58" width="60" height="16" rx="8" fill="none" stroke="${FORM_PALETTE.bun[1]}" stroke-width="1"/>`;
  o += `<path d="M22 58 Q35 49 50 58 Q65 49 78 58 Z" fill="#7FAE4E"/>`;
  o += `<rect x="24" y="50" width="52" height="9" rx="4.5" fill="url(#${id}p)"/>`;
  o += speckle(50, 54.5, 24, 10, "#2E1A10", ctx.random, 0.4);
  o += `<path d="M23 50 L77 50 L77 53 Q70 58 64 53 Q56 59 48 53 Q40 59 32 53 Q26 57 23 53 Z" fill="url(#${id}c)"/>`;
  o += `<circle cx="35" cy="48" r="4.2" fill="#D9482B"/><circle cx="62" cy="48" r="4.2" fill="#D9482B"/>`;
  o += `<path d="M20 47 Q20 27 50 27 Q80 27 80 47 Z" fill="url(#${id}b)"/>`;
  o += `<path d="M20 47 Q20 27 50 27 Q80 27 80 47 Z" fill="none" stroke="${FORM_PALETTE.bun[1]}" stroke-width="1"/>`;
  o += `<ellipse cx="40" cy="36" rx="14" ry="6" fill="#fff" opacity=".18"/>`;
  o += scatter(F("sesame"), 50, 35, 20, 5, 9, ctx.random, 1);
  return defs + o;
}

function tacoScene(ctx: PlateContext): string {
  const id = ctx.id;
  const fills: readonly DerivedItem[] = ctx.items.filter((i) => ["blackbean", "corn", "lettuce", "tomato", "cheese", "patty", "salsa", "guac", "rice", "lentil", "kidney", "onion"].includes(i[0]));
  const foods = (fills.length ? fills : [["blackbean", 6] as DerivedItem]).slice(0, 6).map((f) => F(f[0]));
  const defs = `<defs>${linGrad(`${id}s`, FORM_PALETTE.crust[0], FORM_PALETTE.crust[1])}${linGrad(`${id}i`, shade(FORM_PALETTE.crust[1], -0.02), shade(FORM_PALETTE.crust[1], -0.34))}<clipPath id="${id}f"><path d="M22 55 Q50 33 78 55 Q50 66 22 55 Z"/></clipPath></defs>`;
  let o = `<g transform="rotate(-6 50 62)">`;
  o += contactShadow(50, 91, 31, 5);
  // shell body (a U seen from the side)
  o += `<path d="M18 55 C18 88 33 93 50 93 C67 93 82 88 82 55 Z" fill="url(#${id}s)"/>`;
  // shadowed interior behind the filling
  o += `<path d="M24 55 C24 80 36 85 50 85 C64 85 76 80 76 55 Z" fill="url(#${id}i)"/>`;
  // filling mound poking above the rim
  o += `<path d="M22 56 Q23 41 33 36 Q43 31 50 32 Q58 31 67 36 Q77 41 78 56 Q64 62 50 62 Q36 62 22 56 Z" fill="${(foods[0] ?? F("blackbean")).c}"/>`;
  o += `<g clip-path="url(#${id}f)">${fillDots(50, 50, 25, 13, [...foods, ...foods, ...foods], ctx.random)}</g>`;
  o += glyph("leaf", F("lettuce"), 33, 43, -30, 1.6);
  o += glyph("leaf", F("lettuce"), 50, 38, 4, 1.5);
  o += glyph("leaf", F("lettuce"), 67, 44, 28, 1.5);
  // near wall of the shell (a crescent over the filling)
  o += `<path d="M18 55 C18 88 33 93 50 93 C67 93 82 88 82 55 L74 55 C74 82 63 86 50 86 C37 86 26 82 26 55 Z" fill="url(#${id}s)"/>`;
  o += speckle(50, 77, 26, 20, shade(FORM_PALETTE.crust[1], -0.18), ctx.random, 0.45);
  o += `<path d="M18 55 C18 88 33 93 50 93 C67 93 82 88 82 55" fill="none" stroke="${shade(FORM_PALETTE.crust[1], -0.12)}" stroke-width="1.2" opacity=".55"/>`;
  o += `<path d="M26 55 C26 82 37 86 50 86 C63 86 74 82 74 55" fill="none" stroke="${shade(FORM_PALETTE.crust[1], -0.22)}" stroke-width="1" opacity=".4"/>`;
  o += `<path d="M24 58 C26 72 34 80 50 81" fill="none" stroke="#fff" stroke-opacity=".22" stroke-width="1.6" stroke-linecap="round"/>`;
  o += `</g>`;
  return defs + o;
}

/* ---------- framed ---------- */

function pizzaScene(ctx: PlateContext): string {
  const id = ctx.id;
  const crust = smoothPath(blob(50, 50, 43, 14, 0.02, ctx.random() * 6.283, 0.006, ctx.random));
  const defs = `<defs>${linGrad(`${id}r`, FORM_PALETTE.crust[0], FORM_PALETTE.crust[1])}${radialGrad(`${id}c`, "#F6E29A", "#E7C158")}${linGrad(`${id}s`, "#D9552F", "#A8341C")}</defs>`;
  let o = contactShadow(50, 92, 40, 6);
  o += `<path d="${crust}" fill="url(#${id}r)"/>`;
  o += `<circle cx="50" cy="50" r="36" fill="url(#${id}s)"/>`;
  o += `<circle cx="50" cy="50" r="33.5" fill="url(#${id}c)"/>`;
  for (let k = 0; k < 9; k += 1) {
    const a = ctx.random() * 6.283;
    const rr = Math.sqrt(ctx.random()) * 28;
    o += `<ellipse cx="${R2(50 + Math.cos(a) * rr)}" cy="${R2(50 + Math.sin(a) * rr)}" rx="${(3 + ctx.random() * 2.5).toFixed(1)}" ry="${(2 + ctx.random() * 1.5).toFixed(1)}" fill="${shade("#E7C158", 0.18)}" opacity=".55"/>`;
  }
  for (let k = 0; k < 6; k += 1) {
    const a = (k * Math.PI) / 3;
    o += `<path d="M50 50 L${R2(50 + Math.cos(a) * 41)} ${R2(50 + Math.sin(a) * 41)}" stroke="${shade(FORM_PALETTE.crust[1], -0.1)}" stroke-width=".9" opacity=".4"/>`;
  }
  const tops = ctx.items.filter((i) => ["pepper", "yellowpepper", "tomato", "mushroom", "olive", "onion", "basil", "cheese"].includes(i[0]));
  const list: readonly DerivedItem[] = tops.length ? tops : [["olive", 4], ["basil", 4]];
  for (const t of list.slice(0, 4)) o += scatter(F(t[0]), 50, 50, 29, 29, Math.min(t[1] || 6, 10), ctx.random, 1);
  return defs + o;
}

function saladScene(ctx: PlateContext): string {
  const ceramic = CERAMIC.cream ?? DEFAULT_CERAMIC;
  const id = ctx.id;
  const defs = `<defs>${radialGrad(`${id}b`, shade(ceramic[0], 0.1), ceramic[1])}<clipPath id="${id}m"><circle cx="50" cy="50" r="38"/></clipPath></defs>`;
  let o = contactShadow(50, 58, 45, 42);
  o += `<circle cx="50" cy="50" r="45" fill="${ceramic[0]}"/><circle cx="50" cy="50" r="44" fill="none" stroke="${ceramic[2]}" stroke-width="1.2"/>`;
  o += `<circle cx="50" cy="50" r="39" fill="url(#${id}b)"/>`;
  o += `<circle cx="50" cy="50" r="38" fill="#7FA650"/>`;
  const leaves = [F("lettuce"), F("arugula"), F("spinach"), F("kale")];
  o += `<g clip-path="url(#${id}m)">`;
  for (let k = 0; k < 18; k += 1) {
    const a = ctx.random() * 6.283;
    const r = Math.sqrt(ctx.random()) * 31;
    const leaf = leaves[k % leaves.length] ?? F("lettuce");
    o += glyph("leaf", leaf, 50 + Math.cos(a) * r, 50 + Math.sin(a) * r, ctx.random() * 360, 1.15 + ctx.random() * 0.5);
  }
  const tops = ctx.items.filter((i) => ["cherrytomato", "cucumber", "carrot", "radish", "chickpea", "olive", "walnut", "avocado", "corn"].includes(i[0]));
  for (const t of tops.slice(0, 5)) o += scatter(F(t[0]), 50, 50, 26, 26, Math.min(t[1] || 6, 10), ctx.random, 1);
  o += `</g>`;
  o += `<circle cx="50" cy="50" r="38" fill="none" stroke="#000" stroke-opacity=".1" stroke-width=".8"/>`;
  return defs + o;
}

/* ---------- drinks ---------- */

function glassScene(ctx: PlateContext): string {
  const names = ctx.ingredients.map((i) => i.name);
  const [liq, liqDark] = drinkColor(names) ?? smoothieColor(names) ?? ["#E3C98A", "#C2A35C"];
  const id = ctx.id;
  const defs = `<defs>${linGrad(`${id}l`, liq, liqDark, 0, 0.2, 0.6, 1)}${linGrad(`${id}g`, FORM_PALETTE.glass[0], FORM_PALETTE.glass[1])}</defs>`;
  const body = "M36 22 L64 22 L60 82 Q50 86 40 82 Z";
  let o = contactShadow(50, 85, 17, 4.5);
  o += `<path d="${body}" fill="url(#${id}g)" opacity=".4"/>`;
  o += `<path d="M38 34 L62 34 L59 80 Q50 84 41 80 Z" fill="url(#${id}l)"/>`;
  o += `<ellipse cx="50" cy="34" rx="12" ry="3.2" fill="${shade(liq, 0.35)}" opacity=".85"/>`;
  o += `<rect x="43" y="40" width="3" height="34" rx="1.5" fill="#fff" opacity=".22"/>`;
  o += `<g transform="translate(52 50) rotate(14)"><rect x="-5" y="-5" width="10" height="10" rx="2.5" fill="#fff" opacity=".3"/><rect x="-5" y="-5" width="10" height="10" rx="2.5" fill="none" stroke="#fff" stroke-opacity=".4" stroke-width=".8"/></g>`;
  o += `<path d="${body}" fill="none" stroke="${FORM_PALETTE.glass[1]}" stroke-width="1.2"/>`;
  o += `<ellipse cx="50" cy="22" rx="14" ry="3.5" fill="${FORM_PALETTE.glass[1]}" opacity=".85"/>`;
  o += `<path d="M57 15 L61 43" stroke="#D06A8A" stroke-width="3.2" stroke-linecap="round" opacity=".92"/><path d="M57.6 16 L58.4 24" stroke="#fff" stroke-width="1" opacity=".4" stroke-linecap="round"/>`;
  for (let k = 0; k < 8; k += 1) {
    const y = 40 + ctx.random() * 38;
    o += `<circle cx="${R2(39 + ctx.random() * 3)}" cy="${R2(y)}" r=".7" fill="#fff" opacity=".35"/>`;
  }
  if (namesInclude(names, ["Lime", "Limeade"])) o += glyph("citrus", F("lime"), 63, 23, 20, 1.05);
  else if (namesInclude(names, ["Lemon", "Lemonade"])) o += glyph("citrus", F("lemon"), 63, 23, 20, 1.05);
  return defs + o;
}

function mugScene(ctx: PlateContext): string {
  const names = ctx.ingredients.map((i) => i.name);
  const [liq] = drinkColor(names) ?? ["#6B4326", "#452A18"];
  const id = ctx.id;
  const defs = `<defs>${linGrad(`${id}m`, FORM_PALETTE.mug[0], FORM_PALETTE.mug[1])}${linGrad(`${id}c`, shade(liq, 0.2), shade(liq, -0.2))}</defs>`;
  let o = contactShadow(50, 79, 25, 5);
  o += `<path d="M70 44 Q86 45 86 56 Q86 67 70 68" stroke="url(#${id}m)" stroke-width="4.4" fill="none" stroke-linecap="round"/>`;
  o += `<rect x="27" y="40" width="46" height="37" rx="6" fill="url(#${id}m)"/>`;
  o += `<rect x="27" y="40" width="46" height="37" rx="6" fill="none" stroke="${FORM_PALETTE.mug[1]}" stroke-width="1.1"/>`;
  o += `<rect x="31" y="46" width="4" height="26" rx="2" fill="#fff" opacity=".22"/>`;
  o += `<rect x="30" y="41" width="40" height="32" rx="5" fill="${liq}" opacity=".18"/>`;
  o += `<ellipse cx="50" cy="41" rx="22" ry="5" fill="url(#${id}c)"/>`;
  o += `<ellipse cx="46" cy="40" rx="9" ry="2.4" fill="${shade(liq, 0.4)}" opacity=".6"/>`;
  o += `<ellipse cx="50" cy="41" rx="22" ry="5" fill="none" stroke="${FORM_PALETTE.mug[1]}" stroke-width="1" opacity=".6"/>`;
  return defs + o;
}

export const FORMS: Record<FormKey, FormDef> = {
  bowl, plate, skillet, soup,
  cookie: { label: "Cookies", outline: "rect", clip: FULL_RECT, scene: cookieScene, remnant: cookieRemnant },
  bar: { label: "Bars", outline: "rect", clip: FULL_RECT, scene: barScene },
  muffin: { label: "Muffin", outline: "rect", clip: FULL_RECT, scene: muffinScene },
  cake: { label: "Cake", outline: "rect", clip: FULL_RECT, scene: cakeScene },
  toast: { label: "Toast", outline: "rect", clip: FULL_RECT, scene: toastScene },
  stack: { label: "Stack", outline: "rect", clip: FULL_RECT, scene: stackScene },
  wrap: { label: "Wrap", outline: "rect", clip: FULL_RECT, scene: wrapScene },
  sandwich: { label: "Sandwich", outline: "rect", clip: FULL_RECT, scene: sandwichScene },
  taco: { label: "Taco", outline: "rect", clip: FULL_RECT, scene: tacoScene },
  pizza: { label: "Pizza", outline: "rect", clip: FULL_RECT, scene: pizzaScene },
  salad: { label: "Salad", outline: "circle", clip: '<circle cx="50" cy="50" r="45"/>', scene: saladScene },
  glass: { label: "Glass", outline: "rect", clip: FULL_RECT, scene: glassScene },
  mug: { label: "Mug", outline: "rect", clip: FULL_RECT, scene: mugScene },
};

/** A named vessel maps straight to its form (explicit caller intent). */
const VESSEL_FORMS: Record<string, FormKey> = { bowl: "bowl", plate: "plate", skillet: "skillet", soup: "soup" };
/** The vessel each bowl-family form draws (for base selection). */
export const FORM_VESSEL: Partial<Record<FormKey, string>> = { bowl: "bowl", plate: "plate", skillet: "skillet", soup: "soup" };

const NAME_RULES: readonly (readonly [RegExp, FormKey])[] = [
  [/\b(cookies?|biscuits?|shortbreads?|snickerdoodles?|macarons?|amaretti|madeleines?)\b/, "cookie"],
  [/\b(brownies?|blondies?|flapjacks?|granola bars?|energy bars?|protein bars?|cereal bars?|bars?)\b/, "bar"],
  [/\b(muffins?|cupcakes?|cup\s*cakes?)\b/, "muffin"],
  [/\b(pancakes?|waffles?|hotcakes?|cr[eê]pes?|crumpets?|blinis?)\b/, "stack"],
  [/\b(toasts?|bruschetta|crostones?)\b/, "toast"],
  [/\b(wraps?|burritos?|shawarmas?|quesadillas?|kati)\b/, "wrap"],
  [/\b(sandwich(?:es)?|burgers?|sliders?|paninis?|bagels?|melts?|subs?|clubs?)\b/, "sandwich"],
  [/\b(tacos?|fajitas?|pitas?|gyros?|d[oö]ners?)\b/, "taco"],
  [/\b(pizzas?|flatbreads?|focaccias?|calzones?)\b/, "pizza"],
  // Savoury "cakes" (potato, fish, rice…) are plated patties, not layer cakes.
  [/\b(potato|fish|crab|rice|corn|oat|bean|lentil|chickpea|quinoa|veggie|vegetable|zucchini|cod|salmon|tuna) cakes?\b/, "plate"],
  [/\b(cakes?|cheesecakes?|g[âa]teaus?)\b/, "cake"],
  [/\b(smoothies?|shakes?|frapp[eé]s?|juices?|lemonades?)\b/, "glass"],
  [/\b(coffees?|lattes?|espressos?|teas?|chais?|matchas?|mochas?|cappuccinos?|americanos?)\b/, "mug"],
  [/\b(soups?|broths?|bisques?|chowders?|ramens?|phos?)\b/, "soup"],
  [/\b(stir[\s-]?fries|stir[\s-]?fry|skillets?|hash(?:es)?|scrambles?|saut[eé]s?)\b/, "skillet"],
  [/\b(salads?|slaws?)\b/, "salad"],
  [/\b(curr(?:y|ies)|stews?|chilis?|chillis?|dals?|dahls?|risottos?|oatmeals?|oats|porridges?|pastas?|noodles?|bowls?)\b/, "bowl"],
  [/\b(plates?|platters?)\b/, "plate"],
];

const INGREDIENT_RULES: readonly (readonly [FormKey, (names: readonly string[]) => boolean])[] = [
  ["wrap", (n) => namesInclude(n, ["Flour tortilla", "Whole-wheat tortilla", "Tortilla"])],
  ["taco", (n) => namesInclude(n, ["Corn tortillas", "Taco shells"])],
  ["sandwich", (n) => namesInclude(n, ["Burger bun", "Bread roll", "Vegan patty", "Veggie burger"])],
  ["pizza", (n) => namesInclude(n, ["Pizza dough", "Pizza base"])],
  ["mug", (n) => namesInclude(n, ["Coffee", "Espresso", "Cold brew", "Chai", "Black tea"])],
  ["glass", (n) => namesInclude(n, ["Orange juice", "Lemonade"])],
  ["cookie", (n) => namesInclude(n, ["All-purpose flour", "Flour", "Whole-wheat flour", "Oat flour"])
    && namesInclude(n, ["Granulated sugar", "Sugar", "Brown sugar", "Powdered sugar", "Cane sugar", "Coconut sugar", "Maple syrup"])],
];

/** Deterministic form from the recipe's own signals; `bowl` when unsure. */
export function deriveForm(input: PlateInput): FormKey {
  const vessel = input.art?.vessel;
  if (vessel && VESSEL_FORMS[vessel]) return VESSEL_FORMS[vessel];
  const name = (input.name ?? "").toLowerCase();
  for (const [pattern, form] of NAME_RULES) if (pattern.test(name)) return form;
  const names = (input.ingredients ?? []).map((i) => i.name);
  for (const [form, test] of INGREDIENT_RULES) if (test(names)) return form;
  return "bowl";
}

/** The form to draw: an explicit valid `art.form`, else inference. */
export function resolveForm(input: PlateInput): FormKey {
  const explicit = input.art?.form;
  if (explicit && (FORM_KEYS as readonly string[]).includes(explicit)) return explicit as FormKey;
  return deriveForm(input);
}

/** Everything a renderer needs, derived once per drawing. */
export function buildContext(input: PlateInput, options: { state?: PlateState; tick?: boolean } = {}): PlateContext {
  const state = options.state ?? "full";
  const art = input.art ?? {};
  const form = resolveForm(input);
  const vessel = FORM_VESSEL[form] ?? art.vessel ?? "bowl";
  const ingredients = resolveIngredients(input);
  const base = deriveBase(input, ingredients, vessel);
  const items = deriveItems(input, ingredients, base);
  return {
    input, art, state, tick: options.tick !== false, form,
    id: `np-${hashStr(`${input.seed}|${state}`).toString(36)}`,
    random: rng(`${input.seed}|plate`),
    ingredients, base, items,
  };
}
