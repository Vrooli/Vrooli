/**
 * Places. A place is ground, plants, sky, weather and light. Any house can stand in any place.
 * To add one: one entry in PLACES. x and z are measured from the middle of the house; hw is half its width.
 */
import { blend, linear, tone, type Vec3 } from '../color.js';
import { Geo, MAT, MOVE, type Block } from '../gl/geo.js';
import { M4 } from '../gl/matrix.js';
import { fbm, h2, noise, rng, step, type Rng } from '../hash.js';
import type { Light, PlaceId } from '../types.js';
import { flag, lantern } from './houses.js';
import { INK, LAMP, LIN, MINT, WOOD, WOOD2 } from './palette.js';
import { G1, LEAF, LOGM, MET } from './props.js';
import { RD } from './room.js';

/** The light of one hour in one place, ready for the shader. */
export interface Sky {
  zen: Vec3;
  mid: Vec3;
  hor: Vec3;
  sun: Vec3;
  /** Where the sun or moon light comes from. */
  dir: Vec3;
  /** Light from above and from below. */
  as: Vec3;
  ag: Vec3;
  fog: Vec3;
  /** Stars, clouds, northern lights, spare. */
  sky: number[];
  /** Where the sun or moon hangs on screen, its size, its phase. */
  orb: number[];
  orbc: Vec3;
  grade: Vec3;
}

export interface Mover {
  g: Block;
  at: (t: number) => Float32Array;
}

export interface PlaceStyle {
  /** Height of the ground. */
  h: (x: number, z: number, hw: number) => number;
  /** Colour of the ground. */
  c: (x: number, z: number, y: number, hw: number) => string;
  night: Sky;
  dusk: Sky;
  day: Sky;
  /** Instances of a plant: eight numbers each. */
  plants: (hw: number) => [string, Float32Array][];
  /** Small things in the air: eight numbers each. */
  air: (hw: number, light: Light) => number[];
  airc: string;
  extra: (b: Geo, hw: number) => void;
  movers?: (hw: number) => Mover[];
  water?: { level: number; shore: number; a: string; b: string };
  /** Reach of the floating island this place stands on. */
  isle?: (hw: number) => number;
  sea?: (hw: number) => Float32Array;
  under?: number;
  blur?: number;
  look?: Vec3;
  earth?: number;
  ground?: number;
}

export const L3 = linear;
export const mulv = (a: Vec3, k: number): Vec3 => [a[0] * k, a[1] * k, a[2] * k];
export const nrm = (a: number[]): Vec3 => {
  const l = Math.hypot(...a);
  return [a[0]! / l, a[1]! / l, a[2]! / l];
};

/* zenith, middle, horizon, sun colour, sun strength, sun direction, light from above, light from below, fog, [stars, clouds, aurora], where the sun or moon hangs, its size, its colour, grade */
export const sky = (z: string, m: string, h: string, s: string, si: number, d: number[], a: string, ai: number, g: string, gi: number, f: string, sc: number[], o: number[], os: number, oc: string, gr = '#ffffff'): Sky => ({
  zen: L3(z),
  mid: L3(m),
  hor: L3(h),
  sun: mulv(L3(s), si),
  dir: nrm(d),
  as: mulv(L3(a), ai),
  ag: mulv(L3(g), gi),
  fog: L3(f),
  sky: [...sc, 0],
  orb: [...o, os, 0],
  orbc: mulv(L3(oc), 1.7),
  grade: gr === '#ffffff' ? [1, 1, 1] : L3(gr),
});

export const NIGHT = sky('#0B0E2E', '#262A63', '#7B4A86', '#8FA8FF', .52, [-.55, .62, .62], '#6E78C8', .5, '#4A3F78', .42, '#3A2F68', [1, .45, 0], [.62, .86], .045, '#FFF1C9');

export const DUSK = sky('#3D4E9C', '#E0788A', '#FFC58A', '#FFAE70', 2.1, [-.78, .34, .5], '#A79BD8', .72, '#A88890', .46, '#E9A0A0', [.12, .75, 0], [.9, .36], .05, '#FFE3A8');

export const DAY = sky('#2F86D6', '#86C3F0', '#E3F2F4', '#FFEBC4', 2.05, [-.5, .72, .52], '#BCCBE4', .74, '#C4A98A', .46, '#C4DDEA', [0, .8, 0], [.66, .9], .035, '#FFF6D8');

type Spot = (q: Rng, i: number) => number[] | null;

/** Scatter instances: x, y, z, size, turn, shade, phase, spare. */
export const scat = (seed: number, n: number, f: Spot): Float32Array => {
  const q = rng(seed);
  const o: number[] = [];
  for (let i = 0; i < n; i++) {
    const s = f(q, i);
    if (s) o.push(s[0]!, s[1]!, s[2]!, s[3]!, s[4] ?? q() * 6.28, s[5] ?? q(), q(), s[6] || 0);
  }
  return new Float32Array(o);
};

export const plantGeo = (draw: (b: Geo) => void): Block => {
  const b = new Geo(600);
  draw(b);
  return b.done();
};

export const PLANTS: Record<string, (k?: string, k2?: string) => Block> = {
  pine: () => plantGeo((b: Geo) => { b.cyl(0, -3, 0, 4, 20, '#6B4636', { r2: 3 }); for (let i = 0; i < 4; i++) {
    b.at(0, 12 + i * 19, 0, (g: Geo) => g.lathe([[30 - i * 6.600, 0], [(30 - i * 6.600) * .55, 14], [i === 3 ? 0 : (30 - i * 6.600) * .2, 28]], 10, ['#3B7D62', '#45896B', '#4F9675', '#5BA380'][i], { ...LEAF, mv: MOVE.wind }));
  } }),
  round: () => plantGeo((b: Geo) => { b.cyl(0, -3, 0, 4.500, 34, '#7A5140', { r2: 3 }); ([[0, 52, 0, 27], [-16, 42, 6, 18], [17, 45, -4, 20], [3, 40, 14, 17], [4, 70, -3, 17]] as const).forEach((p, i) => b.blob(p[0], p[1], p[2], p[3], p[3] * .88, p[3], ['#5FA468', '#6DB37C', '#549B62', '#7ABE80', '#8ACA8C'][i], { ...LEAF, mv: MOVE.wind, n: 10 })); }),
  bush: () => plantGeo((b: Geo) => { ([[0, 8, 0, 14], [-11, 6, 3, 10], [12, 7, -2, 11]] as const).forEach((p, i) => b.blob(p[0], p[1], p[2], p[3], p[3] * .8, p[3], ['#5FA468', '#549B62', '#6DB37C'][i], { ...LEAF, mv: MOVE.wind, n: 9 })); }),
  tuft: () => plantGeo((b: Geo) => { for (let i = 0; i < 6; i++) {
    const a = i * 2.4, l = 8 + i % 3 * 4;
    b.push().ry(a).rx(.35 + .1 * (i % 3));
    b.tri(b.v(-1.300, 0, 0, 0, .6, 1, '#5FA468', MAT.leaf, 2), b.v(1.300, 0, 0, 0, .6, 1, '#5FA468', MAT.leaf, 2), b.v(0, l, 0, 0, 1, .6, '#9BD489', MAT.leaf, 2));
    b.pop();
  } }),
  flower: (k = '#fff') => plantGeo((b: Geo) => { b.rod([0, 0, 0], [0, 11, 0], .6, '#4E9560', { mv: MOVE.wind, n: 4 }); for (let i = 0; i < 5; i++) {
    const a = i * 1.257;
    b.blob(Math.cos(a) * 2.600, 12, Math.sin(a) * 2.600, 2, 1, 2, k, { mv: MOVE.wind, n: 5 });
  } b.ball(0, 12.600, 0, 1.500, '#FFCF70', { mv: MOVE.wind, n: 5 }); }),
  palm: () => plantGeo((b: Geo) => { let l = [0, -4, 0]; for (let i = 1; i <= 7; i++) {
    const n = [i * i * .75, i * 15, 0];
    b.rod(l, n, 5 - i * .35, i % 2 ? '#A87C55' : '#96694A', { n: 8, mv: 0 });
    l = n;
  } for (let i = 0; i < 9; i++) {
    const a = i * .698;
    b.push().move(l[0], l[1], 0).ry(a);
    const P: [number, number, number][] = [];
    for (let k = 0; k <= 6; k++) {
      const t = k / 6;
      P.push([t * 58, Math.sin(t * 2.2) * 17 - t * t * 30, Math.sin(t * 3.1) * 9 + 1]);
    }
    for (let k = 0; k < 6; k++) {
      for (const s of [-1, 1]) {
        b.quad(b.v(P[k]![0], P[k]![1], 0, 0, 1, s * .4, '#4E9A6A', MAT.leaf), b.v(P[k + 1]![0], P[k + 1]![1], 0, 0, 1, s * .4, '#4E9A6A', MAT.leaf), b.v(P[k + 1]![0], P[k + 1]![1] - 4, s * P[k + 1]![2], 0, 1, s * .4, '#6DB37C', MAT.leaf), b.v(P[k]![0], P[k]![1] - 4, s * P[k]![2], 0, 1, s * .4, '#6DB37C', MAT.leaf));
      }
    }
    b.pop();
  } for (let i = 0; i < 3; i++) {
    b.ball(l[0] + Math.cos(i * 2) * 5, l[1] - 6, Math.sin(i * 2) * 5, 4, '#7A5140', { n: 8 });
  } }),
  cherry: () => plantGeo((b: Geo) => { b.rod([0, -4, 0], [-4, 34, 0], 6, '#5A3F45', { r2: 4, n: 8 }); b.rod([-4, 30, 0], [20, 58, 5], 3.500, '#5A3F45', { r2: 1.500 }); b.rod([-4, 32, 0], [-28, 56, -4], 3.500, '#5A3F45', { r2: 1.500 }); b.rod([-4, 32, 0], [-2, 66, -6], 3, '#5A3F45', { r2: 1.500 }); ([[0, 74, -5, 24], [24, 64, 6, 21], [-31, 62, -3, 22], [-13, 60, 14, 18], [10, 56, -15, 18], [34, 54, -6, 13], [-42, 52, 7, 13]] as const).forEach((p, i) => b.blob(p[0], p[1], p[2], p[3], p[3] * .7, p[3], ['#F6B7CB', '#F9C9D8', '#F2A5BF', '#FBD9E3', '#EFA0BB', '#F9C9D8', '#F6B7CB'][i], { ...LEAF, mv: MOVE.wind, n: 11 })); }),
  rock: (k = '#888') => plantGeo((b: Geo) => { b.blob(0, 5, 0, 17, 11, 13, k, { e: .62, n: 9, m: MAT.rock }); b.blob(13, 3, 5, 8, 6, 7, tone(k, .9), { e: .6, n: 8, m: MAT.rock }); }),
  kelp: () => plantGeo((b: Geo) => { for (let s = 0; s < 3; s++) {
    let x = s * 9 - 9;
    for (let k = 0; k < 9; k++) {
      const y = k * 17, w = 5 - k * .35;
      b.sheet([x - w, y, s * 4], [w * 2, 0, 0], [0, 18, 0], 1, 1, [0, .4, 1], k % 2 ? '#3E8B5C' : '#57AD7F', MAT.leaf, MOVE.sway);
      if (k % 2) {
        b.sheet([x, y + 4, s * 4], [(k % 4 < 2 ? 1 : -1) * 15, 9, 0], [0, 6, 0], 1, 1, [0, .4, 1], '#6FC08B', MAT.leaf, MOVE.sway);
      }
    }
  } }),
  coral: (k = '#f77') => plantGeo((b: Geo) => { const g = (x: number, y: number, z: number, a: number, t: number, l: number, r: number, d: number) => { const n: [number, number, number] = [x + Math.sin(a) * l * Math.cos(t), y + Math.cos(a) * l, z + Math.sin(a) * l * Math.sin(t)]; b.rod([x, y, z], n, r, k, { r2: r * .75, n: 6 }); b.ball(...n, r * .82, tone(k, 1.180), { n: 6 }); if (d) {
    for (let i = 0; i < 3; i++) {
      g(...n, a + (i - 1) * .62, t + i * 1.1, l * .74, r * .72, d - 1);
    }
  } }; g(0, -3, 0, 0, 0, 18, 5, 2); }),
  fan: (k = '#c7e') => plantGeo((b: Geo) => { for (let i = 0; i < 9; i++) {
    const a = -1.100 + i * .275;
    b.rod([0, 0, 0], [Math.sin(a) * 34, Math.cos(a) * 40, 0], 1.700, k, { r2: .8, n: 5, mv: 0 });
    for (let j = 1; j < 4; j++) {
      i < 8 && b.rod([Math.sin(a) * 34 * j / 3.300, Math.cos(a) * 40 * j / 3.300, 0], [Math.sin(a + .275) * 34 * j / 3.300, Math.cos(a + .275) * 40 * j / 3.300, 0], .8, tone(k, 1.150), { n: 4 });
    }
  } }),
  brain: (k = '#5ca') => plantGeo((b: Geo) => { b.blob(0, 5, 0, 17, 13, 17, k, { n: 16, m: MAT.rock }); for (let i = 0; i < 16; i++) {
    const a = i * 2.4, t = .2 + i * .075;
    b.ball(Math.cos(a) * 17 * Math.sin(t * 1.2), 5 + 13 * Math.cos(t * 1.2), Math.sin(a) * 17 * Math.sin(t * 1.2), 2.600, tone(k, 1.250), { n: 6 });
  } }),
  fish: (k = '#f93', k2 = '#fff') => plantGeo((b: Geo) => { b.blob(0, 0, 0, 9, 5.500, 2.800, k, { mv: MOVE.swim, n: 12 }); b.blob(3, -.5, 0, 2, 5, 3, k2, { mv: MOVE.swim, n: 8 }); for (const s of [-1, 1]) {
    b.tri(b.v(-8, 0, 0, 0, 0, 1, k2, 0, 9), b.v(-15, s * 6, 0, 0, 0, 1, k2, 0, 9), b.v(-12, 0, 0, 0, 0, 1, k2, 0, 9));
  } b.tri(b.v(-3, 4, 0, 0, 0, 1, k2, 0, 9), b.v(4, 4.500, 0, 0, 0, 1, k2, 0, 9), b.v(-3, 10, 0, 0, 0, 1, k2, 0, 9)); for (const s of [-1, 1]) {
    b.ball(6, 1.200, s * 2.300, 1, INK, { mv: MOVE.swim, n: 6 });
  } }),
  bird: (k = '#fff') => plantGeo((b: Geo) => { b.blob(0, 0, 0, 7, 2.200, 2.200, k, { mv: MOVE.fly, n: 8 }); for (const s of [-1, 1]) {
    b.quad(b.v(3, 0, 0, 0, 1, 0, k, 0, 10), b.v(-3, 0, 0, 0, 1, 0, k, 0, 10), b.v(-5, 1, s * 13, 0, 1, 0, '#3A3160', 0, 10), b.v(0, 1, s * 13, 0, 1, 0, '#3A3160', 0, 10));
  } }),
  cloud: () => plantGeo((b: Geo) => { ([[0, 0, 0, 60, 30], [-52, -6, 8, 42, 22], [54, -5, -6, 46, 24], [18, 16, -14, 40, 26], [-22, 13, -12, 36, 22], [92, -9, 4, 26, 13], [-92, -10, 2, 27, 13]] as const).forEach(p => b.blob(p[0], p[1], p[2], p[3], p[4], p[3] * .7, '#FFFFFF', { ...LEAF, n: 14 })); }),
  reed: () => plantGeo((b: Geo) => { for (let i = 0; i < 4; i++) {
    const x = i * 4 - 6;
    b.rod([x, -6, 0], [x + i - 1.500, 34 + i * 5, 0], .8, '#6B9E5B', { mv: MOVE.wind, n: 4 });
    b.blob(x + i - 1.500, 35 + i * 5, 0, 1.700, 5, 1.700, '#7A5140', { mv: MOVE.wind, n: 6 });
  } }),
  lampS: () => plantGeo((b: Geo) => { b.box(-8, -2, -8, 16, 8, 16, '#9A93A8', { m: MAT.stone }); b.box(-4, 6, -4, 8, 20, 8, '#9A93A8', { m: MAT.stone }); b.box(-9, 26, -9, 18, 4, 18, '#8A84A0'); b.box(-6.500, 30, -6.500, 13, 11, 13, '#FFD98A', G1); b.at(0, 41, 0, (g: Geo) => g.lathe([[16, 0], [13, 4], [4, 10], [0, 15]], 4, '#8A84A0')); }),
};

/* Most of the ground: flat round the house, then rising into hills. */
export const land = (x: number, z: number, hw: number) => { const dx = Math.max(0, Math.abs(x) - hw - 150), dz = Math.max(0, z < 0 ? -z - 260 : z - 240); return Math.hypot(dx, dz * 1.050); };

/* In front the land stays low, because that is where the camera walks. */
export const behind = (z: number) => .07 + .93 * step(240, -560, z);

export const ridge = (x: number, z: number, hw: number, A: number, s = 520) => { const d = land(x, z, hw), back = behind(z); return step(0, 900, d) * A * back * (fbm(x / s + 3, z / s + 7) * 1.350 - .18) + step(700, 3200, d) * A * 1.300 * back * fbm(x / 1100 + 9, z / 1300); };

export const clear = (x: number, z: number, hw: number, p = 0) => Math.abs(x) < hw + 70 + p && z > -RD - 110 - p && z < 44;

export const pathX = (z: number, hw: number) => -hw + 50 + Math.sin(z * .009) * 46 * step(40, 400, z);

/* Things that stand about, a few of each, in rings round the house. */
export const ring = (hw: number, near: number, far: number, front = 0) => (q: Rng) => { for (let i = 0; i < 12; i++) {
  const a = q() * 6.283, d = near + Math.pow(q(), 1.600) * (far - near), x = Math.cos(a) * (hw * .9 + d), z = Math.sin(a) * d * .95 - 60;
  if (z > front || clear(x, z, hw)) {
    continue;
  }
  return [x, z, d];
} return null; };

const BALLOONS: [string, string][] = [['#E8694F', '#F6E9D2'], ['#FFCF70', '#80589A'], ['#5E8FD0', '#F6E9D2']];

export const PLACES: Record<PlaceId, PlaceStyle> = {
  hills: { h: (x: number, z: number, hw: number) => ridge(x, z, hw, 330),
    c(x: number, z: number, y: number, hw: number) { const p = z > 30 ? step(34, 18, Math.abs(x - pathX(z, hw)) + noise(x * .1, z * .1) * 8) : 0, d = land(x, z, hw); return blend(blend(blend('#7FA653', '#A3BF62', noise(x * .01, z * .01)), '#4F8C78', step(300, 2400, d)), '#D9B98A', p); },
    night: NIGHT, dusk: DUSK, day: DAY,
    plants: (hw: number) => [['pine', scat(3, 190, (q: Rng) => { const r = ring(hw, 150, 2600, -60)(q); return r && [r[0], 0, r[1], .9 + q() * 1.300]; })], ['round', scat(8, 46, (q: Rng) => { const r = ring(hw, 110, 900, -20)(q); return r && [r[0], 0, r[1], .8 + q() * .8]; })], ['bush', scat(11, 60, (q: Rng) => { const s = q() < .5 ? -1 : 1, z = -150 + q() * 380; const x = s * (hw + 60 + q() * 420); return clear(x, z, hw) ? null : [x, 0, z, .7 + q() * .7]; })], ['tuft', scat(12, 1500, (q: Rng) => { const x = (q() - .5) * (hw * 2 + 1100), z = 20 + q() * q() * 560; return Math.abs(x - pathX(z, hw)) < 24 ? null : [x, 0, z, .6 + q() * .9]; })], ['flower:#F6E9D2', scat(13, 150, (q: Rng) => { const x = (q() - .5) * (hw * 2 + 800), z = 50 + q() * 320; return Math.abs(x - pathX(z, hw)) < 26 ? null : [x, 0, z, .8 + q() * .6]; })], ['flower:#E29A94', scat(14, 130, (q: Rng) => { const x = (q() - .5) * (hw * 2 + 800), z = 50 + q() * 320; return Math.abs(x - pathX(z, hw)) < 26 ? null : [x, 0, z, .8 + q() * .6]; })], ['bird:#FFFFFF', scat(15, 7, (q: Rng) => [(q() - .5) * 600, 330 + q() * 200, -300 - q() * 300, 1.200, 0, .8, 300 + q() * 260])]],
    air: (hw: number, t: Light) => t === 'night' || t === 'dusk' ? scat2(21, 90, (q: Rng) => [(q() - .5) * (hw * 2 + 900), 16 + q() * 70, 40 + q() * 330, q(), 0, 3.400, 26, .8 + q()]) : scat2(21, 40, (q: Rng) => [(q() - .5) * (hw * 2 + 900), 30 + q() * 200, 40 + q() * 250, q(), 5, 1.800, 60, 1]), airc: '#D8FF8A', extra(b: Geo, hw: number) { const p = pathX(120, hw); for (let i = 0; i < 9; i++) {
      for (const s of [-1]) {
        const x = -hw - 90 - i * 34;
        b.box(x, -4, 58 + i * 3, 5, 26, 5, '#F6E9D2');
        b.box(x, 8, 60 + i * 3, 36, 3.500, 2.500, '#F6E9D2');
        b.box(x, 15, 60 + i * 3, 36, 3.500, 2.500, '#F6E9D2');
      }
    } for (let i = 0; i < 9; i++) {
      const x = hw + 90 + i * 34;
      b.box(x, -4, 58 + i * 3, 5, 26, 5, '#F6E9D2');
      b.box(x, 8, 60 + i * 3, 36, 3.500, 2.500, '#F6E9D2');
      b.box(x, 15, 60 + i * 3, 36, 3.500, 2.500, '#F6E9D2');
    } for (let i = 0; i < 5; i++) {
      b.blob(pathX(56 + i * 46, hw) + (i % 2 ? 5 : -5), .6, 56 + i * 46, 15, 2, 11, '#CFC4B4', { e: .7, n: 12 });
    } b.at(p - 44, 0, 96, (g: Geo) => { g.cyl(0, -3, 0, 1.800, 30, WOOD2); g.box(-7, 26, -10, 14, 11, 20, '#5E8FD0', { r: 3 }); g.box(6.500, 32, 2, 1.500, 9, 3, '#E8694F'); }); } },
  shore: { h: (x: number, z: number, hw: number) => { const d = Math.hypot(Math.max(0, Math.abs(x) - hw - 70), Math.max(0, z < 0 ? -z - 190 : z - 96)); const isl = Math.max(0, fbm(x / 700 + 4, z / 500 + 2) - .60) * step(1300, 2400, -z) * 900; return 1 - step(0, 150, d) * 46 + Math.max(0, noise(x * .02, z * .02) - .5) * 8 * step(10, 80, d) + isl; },
    c: (x: number, z: number, y: number, hw: number) => y < -8 ? '#C9AE84' : blend(y > 30 ? '#6DA87C' : '#F0D9A8', '#8CC97F', step(4, -20, Math.hypot(Math.max(0, Math.abs(x) - hw - 20), Math.max(0, Math.abs(z + 40) - 90))) * (.5 + .5 * noise(x * .05, z * .05))),
    night: { ...NIGHT, hor: L3('#5A5AA0'), mid: L3('#232D66'), fog: L3('#2E3470') }, dusk: { ...DUSK, orb: [.80, .33, .075, 0] }, day: { ...DAY, zen: L3('#2B8FD9') }, water: { level: -9, shore: 62, a: '#0E4A66', b: '#1C7C8E' },
    plants: (hw: number) => [['palm', scat(4, 11, (q: Rng, i: number) => { const s = i % 2 ? -1 : 1; return [s * (hw + 58 + q() * 70), 0, -120 + q() * 150, .95 + q() * .5, s > 0 ? -.3 + q() * .5 : 2.600 + q()]; })], ['bush', scat(6, 18, (q: Rng) => { const s = q() < .5 ? -1 : 1; return [s * (hw + 30 + q() * 70), 0, -150 + q() * 170, .6 + q() * .5]; })], ['tuft', scat(5, 240, (q: Rng) => { const x = (q() - .5) * (hw * 2 + 170); return [x, 0, 14 + q() * 50, .7 + q() * .7]; })], ['rock:#A79BB0', scat(7, 14, (q: Rng) => { const a = q() * 6.28; return [Math.cos(a) * (hw + 170 + q() * 80), -10, Math.sin(a) * 150 + (Math.sin(a) > 0 ? 70 : -120), .7 + q() * 1.200]; })], ['bird:#FFFFFF', scat(9, 9, (q: Rng) => [(q() - .5) * 700, 240 + q() * 220, -120 - q() * 400, 1.100, 0, .9, 220 + q() * 300])]],
    air: (hw: number, t: Light) => t === 'night' ? scat2(5, 24, (q: Rng) => [(q() - .5) * (hw * 2 + 300), 14 + q() * 50, 40 + q() * 60, q(), 0, 3, 24, 1]) : [], airc: '#FFE08A', extra(b: Geo, hw: number) { const x = -hw + 50; for (let i = 0; i < 13; i++) {
      b.box(x - 22, -3, 70 + i * 17, 44, 4, 14.500, i % 2 ? '#C98A55' : '#B9713F', LOGM);
    } for (const s of [-26, 22]) {
      for (let i = 0; i < 4; i++) {
        b.cyl(x + s + 2, -34, 86 + i * 62, 3.500, 48, WOOD2);
        b.ball(x + s + 2, 15, 86 + i * 62, 4, LIN);
      }
    } lantern(b, x - 24, 20, 272); lantern(b, x + 24, 20, 272); b.at(hw * .3, 2, 82, (g: Geo) => { g.ry(.5); g.box(-22, 4, -8, 44, 4, 18, '#E8694F'); g.push().move(-20, 6, -8).rz(.7); g.box(-24, 0, 0, 26, 4, 18, '#F6E9D2'); g.pop(); g.rod([24, 0, 0], [18, 58, 0], 1.500, WOOD2); g.at(17, 54, 0, (k) => k.lathe([[36, 0], [20, 10], [0, 16]], 10, (i: number, j: number) => j % 2 ? '#E8694F' : '#F6E9D2')); }); }, movers: (hw: number) => [{ g: plantGeo((b: Geo) => { const p = [[-46, 16], [-34, -8], [30, -8], [52, 18]]; b.slab(p, -13, 26, '#C94F38'); b.box(-46, 14, -15, 98, 4, 30, '#F6E9D2'); b.cyl(0, 16, 0, 2, 104, WOOD2); b.slab([[4, 26], [4, 112], [52, 28]], -1, 2, '#F6E9D2', { m: 0 }); b.slab([[-4, 30], [-4, 98], [-36, 32]], -1, 2, '#FFCF70'); b.ball(0, 121, 0, 3, LAMP, G1); }), at: (t: number) => M4.make(hw + 250 + Math.sin(t * .05) * 120, -10 + Math.sin(t * 1.1) * 2.500, -260, 1.500, .25, Math.sin(t * .9) * .05) }] },
  snow: { h: (x: number, z: number, hw: number) => { const d = land(x, z, hw), m = step(700, 2500, d) * behind(z); return ridge(x, z, hw, 110) + m * Math.pow(1 - Math.abs(noise(x / 520 + 2, z / 700 + 5) * 2 - 1), 1.500) * 430 * (.55 + .6 * noise(x / 170, z / 170)); },
    c: (x: number, z: number, y: number, hw: number) => y > 200 ? '#EEF3FF' : blend('#E8EEFB', '#B9C9E8', noise(x * .012, z * .012)), night: sky('#071233', '#12305F', '#2F6F86', '#9FC4FF', .62, [-.5, .62, .62], '#6FA0D8', .55, '#5A6FA8', .45, '#1E4766', [1, .1, 1], [.88, .9], .03, '#EAF4FF'),
    dusk: { ...DUSK, zen: L3('#46589E'), mid: L3('#C983A8'), hor: L3('#FFC9A8'), fog: L3('#D9A3B8') }, day: { ...DAY, zen: L3('#4C93D0'), mid: L3('#A4CBEA'), hor: L3('#F2F6FA'), fog: L3('#DCE8F4') }, look: [.92, 0, 0],
    plants: (hw: number) => [['pine', scat(31, 230, (q: Rng) => { const r = ring(hw, 120, 1900, -50)(q); return r && [r[0], 0, r[1], .9 + q() * 1.500]; })], ['rock:#8A8FB0', scat(33, 18, (q: Rng) => { const s = q() < .5 ? -1 : 1; return [s * (hw + 110 + q() * 300), 0, 30 + q() * 160, .6 + q()]; })]],
    air: (hw: number) => scat2(34, 620, (q: Rng) => [(q() - .5) * (hw * 2 + 1300), q() * 760, -240 + q() * 560, q(), 1, 2 + q() * 2.200, 760, 1.300]), airc: '#FFFFFF', extra(b: Geo, hw: number) { b.at(hw * .55, 0, 110, (g: Geo) => { g.ball(0, 15, 0, 18, '#FFFFFF'); g.ball(0, 41, 0, 13, '#FFFFFF'); g.ball(0, 60, 0, 9.500, '#FFFFFF'); g.push().move(0, 60, 8).rx(Math.PI / 2); g.lathe([[2.400, 0], [0, 13]], 8, '#E8813F'); g.pop(); for (const x of [-3.500, 3.500]) {
      g.ball(x, 63, 8.500, 1.300, INK);
    } for (const y of [37, 44]) {
      g.ball(0, y, 12.600, 1.500, INK);
    } g.rod([-11, 44, 0], [-34, 58, 4], 1.200, WOOD2); g.rod([11, 44, 0], [33, 54, 6], 1.200, WOOD2); g.cyl(0, 49, 0, 11, 5, '#D9483B'); g.cyl(0, 67, 0, 12, 2, INK); g.cyl(0, 69, 0, 8, 12, INK); g.box(6, 36, 10, 6, 16, 3, '#D9483B'); }); for (const s of [-1, 1]) {
      for (let i = 0; i < 3; i++) {
        lantern(b, s * (hw + 40 + i * 70), 26, 70 + i * 18, '#FFB45A', 1.200);
        b.cyl(s * (hw + 40 + i * 70), -3, 70 + i * 18, 2, 27, WOOD2);
      }
    } } },
  deep: { h: (x: number, z: number, hw: number) => ridge(x, z, hw, 260, 360) + Math.sin(x * .035 + Math.sin(z * .02)) * 2.500 * step(20, 120, land(x, z, hw) + 40), c: (x: number, z: number, y: number) => blend('#E6D3A4', '#B9A98C', noise(x * .02, z * .02)),
    night: sky('#021026', '#06304F', '#0E6A84', '#6FD8FF', .55, [-.3, .85, .45], '#3FA8C8', .5, '#2A5A78', .45, '#07405C', [0, 0, 0], [.5, 1.6], .01, '#9FF0FF'), dusk: sky('#0A2A52', '#2A6A8E', '#F0A07A', '#FFB07A', 1.300, [-.4, .8, .45], '#6FB8C8', .7, '#5A6A88', .5, '#3F7C92', [0, 0, 0], [.5, 1.6], .01, '#FFE0B0'), day: sky('#0F6FB0', '#2FA6CC', '#9FE8E0', '#D8FFF4', 1.500, [-.3, .85, .45], '#8FE0EC', .9, '#6FA8B0', .55, '#3FA9C2', [0, 0, 0], [.5, 1.6], .01, '#E8FFFF'), look: [0, 0, .55], under: 1, plants: (hw: number) => [['kelp', scat(41, 110, (q: Rng) => { const r = ring(hw, 60, 900, 60)(q); if (r && r[1] > -130 && Math.abs(r[0]) < hw + 90) {
          return null;
        } return r && [r[0], 0, r[1], .9 + q() * 1.700]; })], ['coral:#FF7F6E', scat(42, 30, (q: Rng) => { const s = q() < .5 ? -1 : 1; return [s * (hw + 30 + q() * 330), -2, 30 + q() * 150, .6 + q() * .9]; })], ['coral:#FFC24F', scat(43, 24, (q: Rng) => [(q() - .5) * (hw * 2 + 700), -2, 74 + q() * 150, .4 + q() * .5])], ['fan:#C77BE0', scat(44, 26, (q: Rng) => { const s = q() < .5 ? -1 : 1; return [s * (hw + 30 + q() * 280), -2, 10 + q() * 140, .7 + q() * .8, (q() - .5)]; })], ['brain:#57C0A0', scat(45, 22, (q: Rng) => [(q() - .5) * (hw * 2 + 760), -3, 70 + q() * 170, .5 + q() * .8])], ['rock:#6A7A98', scat(46, 40, (q: Rng) => { const r = ring(hw, 120, 1100, 160)(q); if (r && r[1] > -100 && Math.abs(r[0]) < hw + 120) {
          return null;
        } return r && [r[0], -2, r[1], 1 + q() * 2.600]; })], ['fish:#FF9A3C:#FFFFFF', scat(47, 9, (q: Rng) => [(q() - .5) * (hw * 1.5), 70 + q() * 300, 130 + q() * 70, .8 + q() * .5, 0, .9, hw + 60 + q() * 170])], ['fish:#5FD0FF:#FFE066', scat(48, 70, (q: Rng) => [-hw * .4 + q() * 60, 250 + q() * 60, -230, .8, 0, .9, hw + 190 + q() * 70])], ['fish:#FF6FA8:#FFD0E4', scat(49, 16, (q: Rng) => [hw * .5, 90 + q() * 160, 150, 1.200, 0, .9, 170 + q() * 200])]], air: (hw: number) => scat2(50, 170, (q: Rng, i: number) => i < 120 ? [(q() - .5) * (hw * 2 + 800), q() * 560, -60 + q() * 260, q(), 3, 1.500 + q() * 3, 560, 1] : [(q() - .5) * (hw * 2 + 800), q() * 460, 100 + q() * 200, q(), 5, 1.500, 90, 1]), airc: '#9FF0FF', extra(b: Geo, hw: number) { b.at(hw + 150, 0, 70, (g: Geo) => { g.ry(-.5); g.rz(.12); g.box(-26, 0, -16, 52, 24, 32, '#8E5230', { m: MAT.plank }); g.push().move(0, 24, -16).rx(-.75); g.box(-26, 0, 0, 52, 12, 32, '#A9683C', { m: MAT.plank }); g.pop(); for (let i = 0; i < 14; i++) {
      g.cyl(-20 + i % 7 * 6.500, 22 + (i > 6 ? 3 : 0), -6 + (i % 3) * 7, 4.500, 2.500, LAMP, { ...G1 });
    } g.box(-28, 8, -18, 56, 4, 36, '#E4AE45', MET); }); }, movers: (hw: number) => [{ g: plantGeo((b: Geo) => { b.blob(0, 0, 0, 150, 48, 44, '#3F6E9E', { n: 26 }); b.blob(6, -14, 0, 134, 36, 40, '#C8DCEC', { n: 22 }); b.blob(-150, 8, 0, 50, 12, 14, '#3F6E9E', { n: 12 }); for (const s of [-1, 1]) {
          b.push().move(-190, 14, 0).ry(s * .7);
          b.blob(-24, 0, 0, 34, 5, 14, '#3F6E9E', { n: 12 });
          b.pop();
          b.push().move(46, -26, s * 36).rx(s * .6);
          b.blob(-14, -12, s * 8, 40, 5, 17, '#35608C', { n: 12 });
          b.pop();
          b.ball(112, -4, s * 30, 4, INK);
        } }), at: (t: number) => { const a = t * .035 + 1.2; return M4.make(Math.cos(a) * (hw + 900), 470 + Math.sin(t * .2) * 26, -820, 1.150, Math.sin(a) > 0 ? 0 : Math.PI, Math.sin(t * .4) * .05); } }] },
  moon: { h: (x: number, z: number, hw: number) => { const d = land(x, z, hw); let y = ridge(x, z, hw, 300, 420); const G = 360, gx = Math.floor(x / G), gz = Math.floor(z / G); for (let i = -1; i < 2; i++) {
      for (let j = -1; j < 2; j++) {
        const X = (gx + i + .2 + .6 * h2(gx + i, gz + j)) * G, Z = (gz + j + .2 + .6 * h2(gx + i + 9, gz + j)) * G, R = 50 + h2(gx + i, gz + j + 5) * 110, r = Math.hypot(x - X, z - Z) / R;
        if (r < 1.500 && land(X, Z, hw) > R * .8) {
          y += R * .26 * (r < 1 ? r * r * 1.300 - 1.050 : Math.max(0, (1.5 - r) * .5));
        }
      }
    } return y; }, c: (x: number, z: number) => blend('#B9B7C6', '#8F8DA3', noise(x * .013, z * .013)), night: sky('#020208', '#05050F', '#0B0B1C', '#FFF4E0', 2.1, [-.72, .42, .52], '#5A6FB0', .32, '#8A88A0', .24, '#08080F', [1.300, 0, 0], [.80, .76], .13, '#ffffff'), dusk: sky('#020208', '#05050F', '#0B0B1C', '#FFE9C8', 2.4, [-.86, .24, .45], '#5A6FB0', .32, '#8A88A0', .24, '#08080F', [1.300, 0, 0], [.80, .74], .13, '#ffffff'), day: sky('#03030A', '#070714', '#12122A', '#FFF8EC', 2.9, [-.45, .72, .52], '#7A8FD0', .42, '#A8A6BC', .36, '#0A0A18', [.8, 0, 0], [.80, .76], .13, '#ffffff'), earth: 1, plants: (hw: number) => [['rock:#8F8DA3', scat(51, 120, (q: Rng) => { const r = ring(hw, 80, 1700, 300)(q); if (r && r[1] > 0 && r[1] < 120 && Math.abs(r[0]) < hw + 90) {
          return null;
        } return r && [r[0], -2, r[1], .4 + q() * 1.600]; })]], air: (hw: number) => scat2(52, 60, (q: Rng) => [(q() - .5) * (hw * 2 + 700), 10 + q() * 190, 60 + q() * 220, q(), 5, 1.200, 40, .5]), airc: '#ffffff', extra(b: Geo, hw: number) { flag(b, -hw - 96, 0, 70, 46, 28, '#E8694F', '#F6E9D2'); for (let i = 0; i < 14; i++) {
      b.blob(-hw + 70 + i * 30, -.6, 86 + Math.sin(i * .8) * 16 + (i % 2 ? 6 : -6), 6, 1.200, 4, '#77758C', { n: 8 });
    } for (const s of [-1, 1]) {
      b.box(hw + 60, 0, 60 + s * 0, 0, 0, 0, INK);
    } },
    movers: (hw: number) => [{ g: plantGeo((b: Geo) => { b.box(-32, 18, -18, 64, 12, 36, '#EEF0F6', { r: 2.500 }); b.box(-20, 30, -14, 30, 14, 28, '#E4AE45', MET); b.box(14, 30, -10, 14, 6, 20, '#9DA6BF', MET); b.cyl(20, 36, 0, 1.500, 34, '#9DA6BF'); b.box(14, 66, -7, 12, 8, 14, INK); b.disc(20, 70, 7, 3, 1, MINT, G1); b.push().move(-22, 46, 0).rz(-.4); b.lathe([[0, 0], [9, 2], [17, 8]], 18, '#EEF0F6'); b.pop(); for (const x of [-26, 0, 26]) {
          for (const s of [-1, 1]) {
            b.disc(x, 11, s * 21 - (s < 0 ? 4 : 0), 11, 5, '#3A3160', { n: 14 });
          }
        } }), at: (t: number) => { const u = Math.sin(t * .06); return M4.make(hw * .2 + u * hw * .8, 0, 150, 1, Math.cos(t * .06) > 0 ? 0 : Math.PI); } }, { g: plantGeo((b: Geo) => { b.box(-14, -9, -9, 28, 18, 18, '#E4AE45', MET); for (const s of [-1, 1]) {
          b.box(s > 0 ? 18 : -62, -10, -1, 44, 20, 2, '#35508F', MET);
        } b.rod([0, 9, 0], [0, 24, 0], 1, LIN); }), at: (t: number) => { const u = (t * .012) % 1; return M4.make(-1100 + u * 2600, 640 + u * 160, -700, 1.200, .4, .3); } }] },
  clouds: { isle: (hw: number) => hw + 190, h: (x: number, z: number, hw: number) => Math.max(0, noise(x * .02, z * .02) - .4) * 14 * step(20, 90, land(x, z, hw) + 70), c: (x: number, z: number, y: number, hw: number) => PLACES.hills.c(x, z, y, hw),
    night: sky('#0C1440', '#2C3A86', '#8C7FC0', '#A9BCFF', .75, [-.5, .62, .62], '#8A94E0', .62, '#6A6FB8', .6, '#6F70B8', [1, .25, 0], [.66, .84], .06, '#FFF4D0'), dusk: sky('#4A5AB0', '#F08FA0', '#FFD9A0', '#FFA868', 2.4, [-.78, .3, .52], '#C9A0D8', .85, '#F0A8A0', .7, '#F6B0A8', [.1, .4, 0], [.86, .40], .07, '#FFEBC0'), day: sky('#2C7FD8', '#7FC0F4', '#F2FAFF', '#FFF4DC', 2.3, [-.5, .72, .52], '#B4D2F6', 1, '#D8E6F6', .8, '#E4F0FA', [0, .3, 0], [.66, .9], .035, '#FFF8E0'),
    plants: (hw: number) => [['round', scat(61, 9, (q: Rng) => { const s = q() < .5 ? -1 : 1; return [s * (hw + 70 + q() * 50), 0, -110 + q() * 110, .7 + q() * .5]; })], ['bush', scat(62, 22, (q: Rng) => { const a = q() * 6.28; const x = Math.cos(a) * (hw + 120), z = Math.sin(a) * (hw + 110) * .55; return clear(x, z, hw) || z > 150 ? null : [x, 0, z, .6 + q() * .6]; })], ['tuft', scat(63, 520, (q: Rng) => [(q() - .5) * (hw * 2 + 240), 0, 18 + q() * 150, .6 + q() * .9])], ['flower:#FFCF70', scat(64, 70, (q: Rng) => [(q() - .5) * (hw * 2 + 220), 0, 46 + q() * 110, .9 + q() * .5])], ['flower:#FFFFFF', scat(65, 70, (q: Rng) => [(q() - .5) * (hw * 2 + 220), 0, 46 + q() * 110, .9 + q() * .5])], ['bird:#FFFFFF', scat(66, 12, (q: Rng) => [(q() - .5) * 800, 120 + q() * 420, -200 - q() * 400, 1.200, 0, .9, 240 + q() * 340])]],
    sea: (hw: number) => scat(67, 150, (q: Rng) => { const z = 300 - q() * 3400, x = (q() - .5) * (2200 - z * 1.1); return [x, -330 - q() * 140 - (z > -200 && Math.abs(x) < hw + 200 ? 120 : 0), z, 1.200 + q() * 2.600 + (z < -900 ? 1.600 : 0), q() * .5]; }), air: (hw: number) => scat2(68, 50, (q: Rng) => [(q() - .5) * (hw * 2 + 500), 20 + q() * 200, 40 + q() * 200, q(), 5, 1.800, 60, 1]), airc: '#ffffff',
    extra(b: Geo, hw: number) { PLACES.hills.extra(b, hw * .98); }, movers: (hw: number) => [0, 1, 2].map(i => ({ g: balloon(BALLOONS[i]!), at: (t: number) => M4.make([-hw - 330, hw + 360, hw * .3][i] + Math.sin(t * .05 + i * 2) * 70, [210, 340, 470][i] + Math.sin(t * .3 + i) * 12, [-320, -520, -900][i], [1.100, 1, 1.200][i], i) })) },
  blossom: { h: (x: number, z: number, hw: number) => { const d = land(x, z, hw), f = Math.pow(Math.max(0, 1 - Math.hypot(x - hw - 500, z + 3900) / 1500), 1.900) * 860; const pond = step(74, 170, z) * step(640, 300, z) * step(hw + 560, hw + 240, Math.abs(x)) * 44; return ridge(x, z, hw, 220) + f * (z < -1000 ? 1 : 0) - pond; },
    c: (x: number, z: number, y: number, hw: number) => y > 400 ? '#F6F4FA' : y > 190 && z < -2300 ? blend('#6F7FA8', '#9AA6C8', step(190, 400, y)) : blend(blend('#86BC7C', '#A4D08C', noise(x * .012, z * .012)), '#E9C6D2', step(.56, .78, noise(x * .02 + 4, z * .02)) * .75),
    night: { ...NIGHT, hor: L3('#B0628C'), mid: L3('#3A2F72'), fog: L3('#5A3E78') }, dusk: { ...DUSK, mid: L3('#F09AB0'), hor: L3('#FFD6B0'), fog: L3('#F2B4B8'), orb: [.86, .42, .05, 0] }, day: { ...DAY, mid: L3('#A8D0F0'), hor: L3('#FBEAF0'), fog: L3('#E6D9EA') }, water: { level: -10, shore: 0, a: '#1C4A5A', b: '#3E8E8A' },
    plants: (hw: number) => [['cherry', scat(71, 46, (q: Rng, i: number) => { if (i < 8) {
          const s = i % 2 ? -1 : 1;
          return [s * (hw + 78 + (i >> 1) * 82 + q() * 24), 0, -70 + q() * 90, 1 + q() * .45];
        } const r = ring(hw, 150, 1100, -60)(q); return r && [r[0], 0, r[1], .9 + q() * .8]; })], ['pine', scat(72, 80, (q: Rng) => { const r = ring(hw, 500, 1900, -300)(q); return r && [r[0], 0, r[1], .9 + q() * .9]; })], ['tuft', scat(73, 560, (q: Rng) => [(q() - .5) * (hw * 2 + 640), 0, 18 + q() * 56, .6 + q() * .8])], ['reed', scat(74, 40, (q: Rng) => { const s = q() < .5 ? -1 : 1; return [s * (hw * .3 + q() * hw * 1.200), -8, 84 + q() * 20, .6 + q() * .5]; })], ['lampS', scat(75, 6, (q: Rng, i: number) => [(i % 2 ? -1 : 1) * (hw + 34 + (i >> 1) * 110), 0, 52, .95, 0])], ['rock:#8A84A0', scat(76, 24, (q: Rng) => [(q() - .5) * (hw * 2 + 560), -10, 92 + q() * 24, .5 + q() * .7])]],
    air: (hw: number) => scat2(77, 230, (q: Rng) => [(q() - .5) * (hw * 2 + 1200), q() * 640, -200 + q() * 520, q(), 2, 2.600 + q() * 1.800, 640, .9]), airc: '#F9BBD0', extra(b: Geo, hw: number) { const X = hw + 190, R = 95; b.at(X, -8, 150, (g: Geo) => { g.ry(.55); for (let i = 0; i < 16; i++) {
      const a = Math.PI * (i + .5) / 16, x = Math.cos(a) * R, y = Math.sin(a) * 34;
      g.push().move(x, y, 0).rz(a - Math.PI / 2);
      g.box(-10, 0, -22, 20, 4, 44, '#B9713F', LOGM);
      g.pop();
      if (i % 2 === 0) {
        for (const z of [-22, 20]) {
          g.cyl(x, y, z + 1, 1.800, 24, '#C4473D');
        }
      }
    } for (const z of [-21, 21]) {
      let l = null;
      for (let i = 0; i <= 16; i++) {
        const a = Math.PI * i / 16, n = [Math.cos(a) * R, Math.sin(a) * 34 + 24, z];
        l && g.rod(l, n, 2.600, '#C4473D');
        l = n;
      }
    } }); } },
  desk: { h: () => 0, c: () => '#A9683C', ground: MAT.boards,
    night: sky('#241A30', '#3A2838', '#6B4436', '#FFC48A', 2.3, [-.52, .62, .58], '#8A6E9A', .62, '#8A6048', .6, '#3A2A36', [0, 0, 0], [.5, 1.8], .01, '#ffffff'), dusk: sky('#5A4050', '#9A6A5C', '#E8B488', '#FFBE86', 2.4, [-.7, .42, .56], '#B8929E', .74, '#A8745A', .6, '#9A6E62', [0, 0, 0], [.5, 1.8], .01, '#ffffff'), day: sky('#B9CBD8', '#DCE4E4', '#F4EEE2', '#FFF4E2', 1.9, [-.55, .66, .5], '#D2DCE8', .72, '#C09A78', .5, '#E0DDD4', [0, 0, 0], [.5, 1.8], .01, '#ffffff'), blur: 2.6,
    plants: (hw: number) => [], air: (hw: number) => scat2(81, 70, (q: Rng) => [(q() - .5) * (hw * 2 + 900), 30 + q() * 500, -100 + q() * 340, q(), 5, 1.700, 80, .7]), airc: '#ffffff', extra(b: Geo, hw: number) {
      b.box(-hw - 150, -1, -RD - 130, hw * 2 + 300, 3, RD + 330, '#2F6F66', { r: 2 });
      for (let i = 0; i < (hw * 2 + 300) / 40; i++) {
        b.box(-hw - 148 + i * 40, 1.700, -RD - 128, .9, .6, RD + 326, '#5FA398', { r: 0 });
      }
      for (let i = 0; i < 10; i++) {
        b.box(-hw - 148, 1.700, -RD - 128 + i * 40, hw * 2 + 296, .6, .9, '#5FA398', { r: 0 });
      }
      /* The room it stands in: a wall, a tall window with the evening in it, a cup of tea and a pile of books. */
      b.box(-4200, -20, -1560, 9000, 3400, 30, '#7D6A8C', { m: MAT.plaster });
      b.box(-hw - 120, 360, -1528, 1180, 1060, 14, '#F0E3D0', { r: 3 });
      for (const [i, j] of [[0, 0], [1, 0], [2, 0], [0, 1], [1, 1], [2, 1]] as const) {
        b.box(-hw - 86 + i * 378, 394 + j * 506, -1512, 354, 482, 4, j ? '#22386F' : '#3E5AA0', { m: MAT.glow, r: 0 });
      }
      {
        const q = rng(31);
        for (let i = 0; i < 26; i++) {
          b.disc(-hw - 60 + q() * 1060, 560 + q() * 800, -1507, 2.500 + q() * 4, 2, '#FFF3C4', { m: MAT.glow, n: 6 });
        }
        b.disc(hw + 330, 1210, -1507, 62, 3, '#FFE9B0', { m: MAT.glow, n: 30 });
      }
      b.box(-hw - 170, 330, -1530, 1280, 34, 90, '#F0E3D0', { r: 4 });
      b.at(hw + 330, 0, -250, (g: Geo) => { g.lathe([[0, 0], [88, 0], [96, 8], [100, 190], [92, 190], [88, 168], [0, 168]], 40, '#E8694F'); g.cyl(0, 164, 0, 89, 3, '#8E5230', { n: 40 }); let l = null; for (let i = 0; i <= 12; i++) {
        const a = -1.3 + i * .217, n = [92 + Math.cos(a) * 52, 98 + Math.sin(a) * 60, 0];
        l && g.rod(l, n, 11, '#E8694F', { n: 12 });
        l = n;
      } for (let i = 0; i < 8; i++) {
        g.air.push(hw + 330 + (i % 3 - 1) * 30, 190, -250, i / 8, 4, 40, 0, .8);
      } });
      b.at(-hw - 250, 0, -420, (g: Geo) => { ([[290, 54, 360, '#35508F', .1], [270, 62, 340, '#E4AE45', -.12], [280, 46, 330, '#C4574B', .05], [240, 56, 310, '#2F8288', -.05], [220, 40, 290, '#80589A', .14]] as const).reduce((y, q) => { g.push().move(0, y, 0).ry(q[4]); g.box(-q[0] / 2, 0, -q[2] / 2, q[0], q[1], q[2], q[3], { r: 4 }); g.box(-q[0] / 2 + 6, 5, -q[2] / 2 + 8, q[0] - 2, q[1] - 10, q[2] - 2, '#F6EEE2', { r: 1 }); g.pop(); return y + q[1]; }, 0); });
      b.at(hw + 620, 0, -640, (g: Geo) => { g.lathe([[0, 0], [70, 0], [84, 20], [70, 130], [78, 150], [70, 150], [60, 130]], 30, '#6FB7D6'); for (let i = 0; i < 9; i++) {
        const a = i * .7;
        g.push().move(0, 140, 0).ry(a).rx(.25 + (i % 3) * .2);
        g.blob(0, 120, 0, 24, 130, 5, ['#3E8E6A', '#57AD7F'][i % 2], { ...LEAF, mv: 0, n: 12 });
        g.pop();
      } });
      b.at(hw * .2, 0, 220, (g: Geo) => { g.ry(.16); g.push().move(-190, 12, 0).rz(-Math.PI / 2); g.lathe([[11, 0], [11, 300]], 6, '#FFCF70'); g.lathe([[11, 300], [3, 334]], 6, '#F0DFC4'); g.lathe([[3, 334], [0, 344]], 6, INK); g.lathe([[11.500, -20], [11.500, 0]], 12, '#B4AFC4', MET); g.lathe([[0, -46], [11, -44], [11, -20]], 12, '#E29A94'); g.pop(); });
      b.at(-hw - 520, 0, -300, (g: Geo) => { g.cyl(0, 0, 0, 110, 18, '#2F7657', { n: 32 }); g.rod([0, 18, 0], [-60, 460, 0], 9, '#8A84B0', MET); g.rod([-60, 460, 0], [250, 690, 60], 9, '#8A84B0', MET); g.ball(-60, 460, 0, 16, '#2F7657'); g.push().move(290, 665, 80).rz(.75).rx(.2); g.lathe([[130, -60], [60, 70], [26, 84]], 36, '#2F7657'); g.ball(0, -20, 0, 44, '#FFF1C4', { m: MAT.glow }); g.pop(); g.air.push(-hw - 225, 630, -210, .5, 6, 260, 0, 1); });
      b.at(hw + 110, 0, 40, (g: Geo) => { g.ry(.35); g.box(-46, 0, -46, 92, 4, 92, '#FFE066', { r: .4 }); g.box(-44, 4, -47, 92, 3, 92, '#FFE98A', { r: .4 }); for (let i = 0; i < 4; i++) {
        g.box(-32, 7, -28 + i * 18, [60, 52, 64, 30][i], .6, 3, '#8A7A4A', { r: 0 });
      } });
    } },
};

export const scat2 = (seed: number, n: number, f: (q: Rng, i: number) => number[] | null) => { const q = rng(seed), o: number[] = []; for (let i = 0; i < n; i++) {
  const s = f(q, i);
  if (s) {
    o.push(...s);
  }
} return o; };

export function balloon([k1, k2]: [string, string]) { return plantGeo((b: Geo) => { const P: [number, number][] = []; for (let i = 0; i <= 16; i++) {
  const u = i / 16;
  P.push([Math.max(0, Math.sin(Math.pow(u, .72) * Math.PI) * 62 + (1 - u) * 9 * (i < 16 ? 1 : 0)), 46 + u * 142]);
} b.lathe(P, 24, (i: number, j: number) => Math.floor(j / 3) % 2 ? k1 : k2); for (let i = 0; i < 4; i++) {
  const a = i * Math.PI / 2 + .78;
  b.rod([Math.cos(a) * 10, 22, Math.sin(a) * 10], [Math.cos(a) * 17, 60, Math.sin(a) * 17], .8, INK);
} b.box(-13, 0, -13, 26, 22, 26, '#B9713F', { m: MAT.plank, r: 3 }); b.box(-14.500, 20, -14.500, 29, 4, 29, '#8E5230', { r: 1.500 }); b.ball(0, 32, 0, 5, '#FFB347', { m: MAT.fire }); }); }

/* The rabbit of Vrooli, white, always somewhere near. */
export const RABBIT3 = () => plantGeo((b: Geo) => { const W = '#FFFFFF'; b.blob(0, 15, 0, 19, 14, 12, W, { n: 16 }); b.blob(-9, 13, 0, 13, 12.500, 12.500, W, { n: 14 }); b.ball(-22, 15, 0, 5.500, W); b.blob(20, 27, 0, 10.500, 9.500, 9, W, { n: 14 }); b.ball(29, 25, 0, 4.500, W); b.ball(33, 26, 0, 1.600, '#E29A94'); for (const s of [-1, 1]) {
  b.push().move(17, 34, s * 4).rz(.22).rx(s * .16);
  b.blob(-2, 13, 0, 4, 14, 2.600, W);
  b.blob(-.6, 13, s * .9, 2.300, 10.500, 2, '#F2B8C0');
  b.pop();
  b.ball(24.500, 29, s * 7.400, 1.700, INK);
  b.blob(14, 3, s * 7, 8, 3.500, 4, W);
  b.blob(-9, 4, s * 9, 11, 4.500, 4.500, W);
} });

