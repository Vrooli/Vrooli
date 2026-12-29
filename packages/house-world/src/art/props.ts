/**
 * The same objects as in flat/furniture.ts, as solid models. The width and height there decide where
 * things stand; this file only gives them depth. Every object stands in a space x: 0 to its width,
 * y: up from the floor, z: 0 at the back to about 40 at the front.
 */
import { Geo, MAT } from '../gl/geo.js';
import { pickOf, type Rng } from '../hash.js';
import { tone } from '../color.js';
import { robot } from './robot.js';
import { INK, LAMP, LIN, MINT, WOOD, WOOD2 } from './palette.js';

export type Prop = (b: Geo, A: string[], q: Rng) => void;

/* The same objects as in 02-rooms.js, as solid models. The width and height there decide where things stand; this file only gives them depth.
   Every object stands in a space x: 0 to its width, y: up from the floor, z: 0 at the back to about 40 at the front. */
export const G1 = { m: MAT.glow };

export const SCR = { m: MAT.screen };

export const PUL = { m: MAT.pulse };

export const MET = { m: MAT.metal };

export const GLS = { m: MAT.glass };

export const LEAF = { m: MAT.leaf };

export const LOGM = { m: MAT.log };

export const T3 = (b: Geo, w: number, t = 27, d = 30) => { b.box(0, t - 4, 0, w, 4, d, WOOD, LOGM); for (const x of [2, w - 6]) {
  for (const z of [2, d - 6]) {
    b.box(x, 0, z, 4, t - 4, 4, WOOD2);
  }
} };

export const bk3 = (b: Geo, x: number, y: number, z: number, w: number, q: Rng, A: string[], up = 15, d = 11) => { let k = x; while (k < x + w - 3) {
  const t = 2.600 + q() * 2.400, h = up - q() * 4.500;
  b.box(k, y, z + q() * 1.500, t, h, d, pickOf(q, A), { r: .5 });
  k += t + .35;
} };

export const fern = (b: Geo, x: number, z: number, s = 1, pot = '#E8694F') => b.at(x, 0, z, (g: Geo) => { g.scale(s); g.cyl(0, 0, 0, 6, 12, pot, { r2: 8.500 }); g.cyl(0, 11, 0, 7.300, 1, '#4A3328'); const n = g.lo ? 4 : 8; for (let i = 0; i < n; i++) {
  const a = i * 2.400, t = .35 + (i % 3) * .22, L = 20 + (i * 7 % 11);
  g.push().move(0, 12, 0).ry(a).rx(t);
  g.blob(0, L * .5, 0, 3.600, L * .55, 1.100, ['#3E8E6A', '#57AD7F', '#2F7657'][i % 3], { ...LEAF, mv: 0, n: 8 });
  g.pop();
} });

export const wheel = (b: Geo, x: number, y: number, z: number, r: number, k: string) => { b.disc(x, y, z, r, 3, INK); b.disc(x, y, z + 1, r * .45, 3, k || LIN); };

export const KIT: Record<string, Prop> = {
  desk(b, A) { T3(b, 62); b.box(12, 33, 7, 40, 27, 4, INK); b.box(14, 35, 10.500, 36, 23, .8, MINT, { ...SCR, r: 0 }); b.box(29, 27, 6, 6, 7, 5, INK); b.box(18, 27, 18, 27, 1.600, 9, LIN); b.cyl(7, 27, 20, 3.300, 8, A[1]); b.box(50, 27, 17, 6, 1.500, 9, A[0]); },
  screens(b, A) { b.box(3, 0, 4, 72, 20, 26, WOOD2, LOGM); b.box(0, 20, 2, 78, 4, 32, WOOD, LOGM); [0, 1, 2].forEach(i => b.at(14 + i * 25, 34, 12, (g: Geo) => { g.ry([.3, 0, -.3][i]); g.box(-12, 0, 0, 24, 30, 4, INK); g.box(-10, 2, 3.500, 20, 26, .8, [MINT, A[0], MINT][i], { ...SCR, r: 0 }); g.box(-2, -10, 0, 4, 11, 4, INK); })); for (let i = 0; i < 5; i++) {
    b.cyl(15 + i * 12, 24, 26, 2.400, 1.500, [A[0], A[1], MINT, A[0], A[1]][i], PUL);
  } },
  tele(b, A) { b.at(27, 0, 18, (g: Geo) => { for (let i = 0; i < 3; i++) {
    const a = i * 2.094 + .5;
    g.rod([0, 30, 0], [Math.sin(a) * 17, 0, Math.cos(a) * 15], 1.700, WOOD2);
  } g.push().move(0, 33, 0).ry(-.5).rx(0).rz(.5); g.push().rz(-Math.PI / 2); g.cyl(0, -20, 0, 5, 38, A[0], { n: 12 }); g.cyl(0, 16, 0, 6.800, 10, A[1], { n: 12 }); g.cyl(0, -26, 0, 3.200, 7, INK); g.pop(); g.pop(); }); },
  bigshelf(b, A, q) { b.box(0, 0, 0, 58, 74, 3, '#5E3320'); b.box(0, 0, 0, 3, 74, 18, WOOD2); b.box(55, 0, 0, 3, 74, 18, WOOD2); for (let i = 0; i < 4; i++) {
    b.box(1, i * 23.600, 0, 56, 3, 18, WOOD2);
  } for (let i = 0; i < 3; i++) {
    bk3(b, 4, 3 + i * 23.600, 3, i === 0 && q() > .5 ? 30 : 50, q, [...A, LIN, '#6FB7D6'], 17, 11);
  } },
  shelf(b, A, q) { b.box(0, 0, 0, 36, 74, 3, '#5E3320'); b.box(0, 0, 0, 3, 74, 18, WOOD2); b.box(33, 0, 0, 3, 74, 18, WOOD2); for (let i = 0; i < 4; i++) {
    b.box(1, i * 23.600, 0, 34, 3, 18, WOOD2);
  } for (let i = 0; i < 3; i++) {
    i === 1 && q() > .4 ? (b.cyl(11, 26.600, 9, 4, 10, A[0], { r2: 5 }), b.ball(25, 31.500, 9, 5, A[1])) : bk3(b, 4, 3 + i * 23.600, 3, 28, q, [...A, LIN], 17, 11);
  } },
  cubby(b, A, q) { T3(b, 64, 27, 24); b.box(0, 27, 0, 64, 49, 2, '#5E3320'); for (let i = 0; i < 4; i++) {
    b.box(0, 27 + i * 15.500, 0, 64, 2.500, 16, WOOD2);
    b.box(i * 20.500, 27, 0, 2.500, 49, 16, WOOD2);
  } for (let i = 0; i < 9; i++) {
    if (q() > .35) {
      b.box(4 + (i % 3) * 20.500, 30 + Math.floor(i / 3) * 15.500, 3, 14, 7, 10, q() > .7 ? A[0] : '#FFFFFF', { r: .4 });
    }
  } },
  counter(b, A) { T3(b, 52); for (let i = 0; i < 4; i++) {
    b.box(5 + (i % 2) * 3, 27 + i * 2.600, 8, 24, 2.400, 17, i % 2 ? '#FFFFFF' : LIN, { r: .4 });
  } b.cyl(42, 27, 20, 4.500, 8, '#FFFFFF'); b.cyl(42, 34, 20, 3.600, .7, '#6B4A3A'); },
  easel(b, A, q) { b.rod([6, 0, 24], [18, 74, 10], 1.600, WOOD2); b.rod([40, 0, 24], [28, 74, 10], 1.600, WOOD2); b.rod([23, 0, 0], [23, 70, 10], 1.600, WOOD2); b.at(1, 33, 13, (g: Geo) => { g.rx(-.12); g.box(0, 0, 0, 44, 34, 2.500, '#FFFFFF'); if (q() > .5) {
    g.slab([[3, 3], [3, 14], [14, 22], [22, 14], [30, 24], [41, 13], [41, 3]], 2.400, .7, A[0]);
    g.disc(33, 27, 2.400, 4, .8, A[1]);
  }
  else {
    g.disc(16, 18, 2.400, 9, .7, A[0]);
    g.box(20, 8, 2.400, 18, 18, 1, A[1]);
    g.slab([[8, 4], [18, 19], [28, 4]], 2.400, 1.400, A[2]);
  } }); b.box(0, 30, 14, 46, 2.500, 5, WOOD); },
  paints(b, A) { [0, 1, 2].forEach(i => { b.cyl(5 + i * 10, 0, 20 + (i % 2) * 6, 4.200, 10, A[i]); b.cyl(5 + i * 10, 9.700, 20 + (i % 2) * 6, 3.600, .8, tone(A[i], 1.200)); }); },
  camera(b, A) { b.at(19, 0, 20, (g: Geo) => { for (let i = 0; i < 3; i++) {
    const a = i * 2.094 + .4;
    g.rod([0, 34, 0], [Math.sin(a) * 15, 0, Math.cos(a) * 13], 1.500, INK);
  } g.push().move(0, 34, 0).ry(-.45); g.box(-16, 0, -7, 30, 19, 14, INK, { r: 2 }); g.push().move(14, 9.500, 0).rz(-Math.PI / 2); g.cyl(0, 0, 0, 5.500, 11, A[0], { r2: 7, n: 12 }); g.pop(); g.disc(-9, 27, -2, 8, 4, '#3A3160'); g.disc(6, 27, -2, 8, 4, '#3A3160'); g.disc(6, 27, 1.200, 2, 2, A[1]); g.disc(-9, 27, 1.200, 2, 2, A[1]); g.pop(); }); },
  player(b, A) { T3(b, 58); b.box(4, 27, 3, 50, 9, 24, INK, { r: 1.500 }); b.cyl(24, 36, 15, 11, 1.200, '#1B1733', { n: 20 }); b.cyl(24, 37, 15, 4, .7, A[0]); b.rod([47, 40, 8], [33, 39, 19], .9, LIN); b.cyl(47, 36, 8, 2.500, 5, LIN); },
  speaker(b, A) { b.box(0, 0, 4, 26, 52, 22, INK, { r: 2.500 }); b.disc(13, 16, 25, 9, 2, A[0]); b.disc(13, 16, 26, 4, 2, INK); b.disc(13, 37, 25, 6, 2, A[1], PUL); },
  mic(b) { b.cyl(14, 0, 20, 9, 2, INK); b.cyl(14, 2, 20, 1.500, 26, INK); b.blob(14, 40, 20, 8, 12, 8, '#D9D3EA', MET); b.cyl(14, 34, 20, 8.400, 2.500, INK); },
  stove(b, A) { b.box(0, 0, 2, 46, 34, 28, '#F7F3FF', { r: 1.500 }); b.box(0, 34, 2, 46, 2, 28, INK, { r: .5 }); b.box(6, 6, 29, 34, 20, 1.500, INK); b.box(8, 8, 30, 30, 16, .8, '#FF9A4A', { ...PUL, r: 0 }); b.box(6, 28.500, 30, 34, 1.500, 2, '#8A84B0', MET); b.cyl(19, 36, 15, 10, 11, A[1], { n: 14 }); b.cyl(19, 47, 15, 10.500, 1.500, tone(A[1], .8)); b.ball(19, 49.500, 15, 2, INK); b.cyl(37, 36, 12, 5, 5, A[0]); },
  table(b, A) { b.cyl(27, 22, 18, 25, 4, WOOD, { n: 22, ...LOGM }); b.cyl(27, 2, 18, 3.500, 20, WOOD2); b.cyl(27, 0, 18, 12, 2.500, WOOD2); b.cyl(19, 26, 18, 5, 6, A[0], { r2: 9 }); b.ball(16, 33, 18, 3.400, A[1]); b.ball(22, 33.500, 17, 3.600, A[2]); b.cyl(39, 26, 20, 3.300, 8, '#FFFFFF'); },
  safe(b, A) { b.box(0, 2, 2, 52, 54, 28, INK, { r: 3 }); b.box(4, 6, 29, 44, 46, 2, '#5C6775', { ...MET, r: 2 }); b.disc(22, 29, 30, 12, 3, A[0], MET); b.disc(22, 29, 32, 3.500, 4, INK); for (let i = 0; i < 4; i++) {
    const a = i * Math.PI / 2 + .4;
    b.rod([22, 29, 34], [22 + Math.cos(a) * 10, 29 + Math.sin(a) * 10, 34], 1.100, INK);
  } b.box(39, 24, 30.500, 4, 10, 2.500, LIN, MET); },
  lab(b, A) { T3(b, 62); b.at(20, 27, 15, (g: Geo) => { g.lathe([[0, 0], [10, 0], [10.500, 2], [3.600, 17], [3.600, 25]], 12, '#CDE8F2', GLS); g.lathe([[0, 1], [9.500, 1], [6.500, 9], [0, 9]], 12, A[0], PUL); }); b.box(37, 43, 12, 20, 2.500, 7, INK); [0, 1, 2].forEach(i => { b.cyl(40.500 + i * 6.500, 29, 15.500, 2.100, 18, '#CDE8F2', GLS); b.cyl(40.500 + i * 6.500, 29, 15.500, 2.400, [8, 12, 5][i], A[(i + 1) % 3], PUL); }); },
  greens(b, A) { b.box(0, 0, 4, 58, 10, 24, WOOD, LOGM); b.box(2, 8, 6, 54, 2.500, 20, '#4A3328'); ([[12, .75, 0], [30, .95, 1], [47, .68, 2]] as const).forEach(q => fern(b, q[0], 16, q[1], A[q[2]])); },
  plant(b, A, q) { fern(b, 13, 18, 1 + q() * .2, A[0]); },
  globe(b, A) { b.cyl(17, 0, 16, 9, 2.500, INK); b.cyl(17, 2, 16, 1.800, 12, INK); b.ball(17, 29, 16, 13.500, '#6FB7D6'); b.blob(12, 33, 25, 6, 5, 4, '#57AD7F', { free: 1 }); b.blob(23, 26, 25, 5, 6, 4, '#57AD7F', { free: 1 }); b.blob(15, 20, 24, 4, 3, 4, '#57AD7F', { free: 1 }); for (let i = 0; i < 9; i++) {
    const a = -1.200 + i * .34, c = -1.200 + (i + 1) * .34;
    b.rod([17 + Math.cos(a) * 16.500, 29 + Math.sin(a) * 16.500, 16], [17 + Math.cos(c) * 16.500, 29 + Math.sin(c) * 16.500, 16], 1.100, INK);
  } },
  press(b, A) { b.box(0, 10, 2, 46, 42, 28, A[0], { r: 3 }); b.box(5, 34, 29, 36, 13, 2, INK); b.box(7, 36, 30.500, 32, 9, .6, MINT, { ...SCR, r: 0 }); b.disc(12, 20, 29, 5.500, 3, A[1], PUL); b.disc(33, 20, 29, 5.500, 3, A[1]); b.box(4, 0, 6, 7, 11, 20, INK); b.box(35, 0, 6, 7, 11, 20, INK); b.at(46, 26, 16, (g: Geo) => { g.rz(-.35); g.box(0, 0, -9, 24, 1.500, 18, '#FFFFFF', { r: .3 }); }); for (let i = 0; i < 4; i++) {
    b.box(50, i * 3, 8, 20, 2.800, 17, i % 2 ? LIN : '#FFFFFF', { r: .4 });
  } },
  papers(b, A) { [0, 1, 2, 3].forEach(i => b.at(14, i * 5.500, 18, (g: Geo) => { g.ry((i % 2 ? -1 : 1) * .13); g.box(-12.500, 0, -9, 25, 5.200, 18, [A[0], A[1], LIN, A[2]][i], { r: .7 }); })); },
  crates(b, A) { ([[0, 0, 27, WOOD, 0], [29, 0, 27, '#D08A54', 2], [13, 22.500, 27, A[0], 1]] as const).forEach(q => { b.box(q[0], q[1], 4 + q[4], q[2], 22, 24, q[3], { m: q[1] ? 0 : MAT.plank }); b.box(q[0] + 8, q[1] + 9, 28 + q[4], 11, 6, .8, LIN); }); },
  stacks(b, A, q) { for (const x of [0, 63]) {
    for (const z of [3, 24]) {
      b.box(x, 0, z, 3, 74, 3, INK);
    }
  } for (let i = 0; i < 3; i++) {
    b.box(0, 2 + i * 25, 2, 66, 2.500, 26, INK);
    for (let j = 0; j < 3; j++) {
      const h = 11 + q() * 9;
      b.box(4 + j * 20.500, 4.500 + i * 25, 5, 17, h, 20, pickOf(q, [...A, WOOD, '#D08A54']));
      b.box(9 + j * 20.500, 7 + i * 25, 25, 7, 4, .7, LIN);
    }
  } },
  board(b, A, q) { b.box(0, 0, 4, 66, 72, 12, INK, { r: 2 }); for (let i = 0; i < 20; i++) {
    b.disc(9 + (i % 5) * 12, 63 - Math.floor(i / 5) * 11, 15.500, 2.500, 1.500, i % 3 ? '#5C6775' : A[0], i % 4 ? {} : PUL);
  } [0, 1, 2].forEach(i => { const x0 = 9 + Math.floor(q() * 2) * 12, y0 = 63 - i * 11, x1 = 33 + Math.floor(q() * 3) * 12, y1 = 63 - ((i + 1) % 4) * 11; let l = [x0, y0, 17]; for (let k = 1; k <= 7; k++) {
    const t = k / 7, n = [x0 + (x1 - x0) * t, y0 + (y1 - y0) * t - Math.sin(t * Math.PI) * 26, 17 + Math.sin(t * Math.PI) * 5];
    b.rod(l, n, 1.300, A[i]);
    l = n;
  } }); b.box(3, 8, 14, 60, 4, 12, WOOD); },
  gears(b, A) { b.box(0, 0, 3, 66, 20, 26, INK, { r: 2 }); ([[22, 36, 16, A[0]], [47, 28, 11, A[1]]] as const).forEach(g => { b.at(g[0], g[1], 14, (k) => { for (let i = 0; i < 8; i++) {
    k.push().rz(i * Math.PI / 4 + (g[2] < 12 ? .3 : 0));
    k.box(-3, g[2] - 2, 0, 6, 7, 6, g[3], MET);
    k.pop();
  } k.disc(0, 0, 0, g[2], 6, g[3], { ...MET, n: 20 }); k.disc(0, 0, 1, g[2] * .35, 7, INK); }); }); [0, 1, 2].forEach(i => b.disc(12 + i * 9, 9, 28.500, 2.500, 1.500, [MINT, A[0], A[1]][i], PUL)); },
  till(b, A) { b.box(3, 0, 6, 58, 28, 24, WOOD, LOGM); b.box(7, 5, 29.500, 50, 18, 1.500, WOOD2); for (const x of [4, 57]) {
    for (const z of [6, 28]) {
      b.box(x, 28, z, 2.500, 40, 2.500, WOOD2);
    }
  } for (let i = 0; i < 4; i++) {
    b.at(i * 16, 76, 4, (g: Geo) => { g.rx(.42); g.box(0, -1, 0, 16, 2, 34, i % 2 ? LIN : A[0]); g.box(.5, -7, 32, 15, 7, 2, i % 2 ? LIN : A[0], { r: .9 }); });
  } b.box(10, 28, 12, 14, 10, 12, A[1], { r: 1.500 }); b.box(12, 36, 14, 10, 5, 2, MINT, SCR); ([[38, 30], [46, 30], [42, 35.500]] as const).forEach((p, i) => b.ball(p[0], p[1] + 1.500, 18, 3.900, [A[2], A[1], A[2]][i])); },
  dock(b, A, q) { b.box(0, 0, 2, 50, 62, 3, INK); b.box(0, 0, 2, 4, 62, 28, INK); b.box(46, 0, 2, 4, 62, 28, INK); b.box(0, 58, 2, 50, 4, 28, INK); b.box(0, 0, 2, 50, 5, 30, A[1]); b.box(6, 54.500, 8, 38, 2, 18, MINT, G1); b.at(25, 5, 17, (g: Geo) => robot(g, A[0], 'stand', .86, Math.floor(q() * 3), 2, 'two', A[1])); },
  toys(b, A) { b.rod([14, 0, 20], [24, 36, 14], 1.700, WOOD2); b.rod([34, 0, 20], [24, 36, 14], 1.700, WOOD2); b.at(24, 38, 15, (g: Geo) => { for (let i = 0; i < 6; i++) {
    const p = [[0, 0]];
    for (let k = 0; k <= 4; k++) {
      const a = (i + k / 4) * Math.PI / 3;
      p.push([22 * Math.cos(a), 22 * Math.sin(a)]);
    }
    g.slab(p, 0, 3, [A[0], LIN, A[1]][i % 3]);
  } g.disc(0, 0, 2, 3, 3, INK); }); b.box(40, 0, 14, 11, 11, 11, A[2]); },
  rack(b, A) { for (const x of [0, 41]) {
    for (const z of [4, 24]) {
      b.box(x, 0, z, 3, 66, 3, WOOD2);
    }
  } [0, 1, 2].forEach(i => b.box(0, 3 + i * 23, 3, 44, 3, 25, WOOD, LOGM)); b.box(7, 6, 14, 10, 17, 4, INK); b.box(8.500, 8, 17.500, 7, 13, .8, A[0], { ...SCR, r: 0 }); b.box(22, 6, 12, 17, 13, 6, INK); b.box(24, 8, 17.500, 13, 9, .8, MINT, { ...SCR, r: 0 }); b.ball(13, 36, 15, 7, A[1]); b.box(24, 29, 9, 13, 12, 12, A[2], { r: 2 }); b.box(6, 52, 9, 20, 9, 13, INK); b.cyl(34, 52, 15, 5, 9, A[0], PUL); },
  server(b, A) { b.box(0, 0, 3, 32, 70, 26, INK, { r: 2 }); for (let i = 0; i < 5; i++) {
    b.box(3.500, 5 + i * 13, 28, 25, 9.500, 1.500, '#3A3160', MET);
    b.disc(9, 9.700 + i * 13, 29, 1.700, 1, [MINT, A[0]][i % 2], PUL);
    b.box(14, 9 + i * 13, 29, 11, 1.500, .8, '#6F6A96');
  } },
  sofa(b, A) { const d = tone(A[0], .85); b.box(6, 14, 2, 60, 22, 11, A[0], { r: 5 }); b.box(6, 5, 6, 60, 11, 27, d, { r: 4 }); b.box(0, 3, 4, 12, 22, 30, A[0], { r: 5 }); b.box(60, 3, 4, 12, 22, 30, A[0], { r: 5 }); b.at(24, 20, 16, (g: Geo) => { g.rz(.18); g.rx(-.25); g.blob(0, 2, 0, 9, 8, 3.500, A[1], { e: .55 }); }); b.at(50, 20, 16, (g: Geo) => { g.rz(-.2); g.rx(-.25); g.blob(0, 1, 0, 7.500, 7, 3.200, LIN, { e: .55 }); }); for (const x of [4, 64]) {
    b.box(x, 0, 26, 4, 4, 4, WOOD2);
  } },
  chair(b, A) { b.at(18, 0, 18, (g: Geo) => { g.ry(.35); const d = tone(A[0], .85); g.box(-15, 14, -13, 30, 28, 9, A[0], { r: 5 }); g.box(-15, 5, -12, 30, 12, 27, d, { r: 4 }); g.box(-18, 5, -12, 8, 20, 26, A[0], { r: 3.500 }); g.box(10, 5, -12, 8, 20, 26, A[0], { r: 3.500 }); for (const x of [-14, 10]) {
    for (const z of [-9, 10]) {
      g.box(x, 0, z, 4, 6, 4, WOOD2);
    }
  } }); },
  lamp(b) { b.cyl(13, 0, 16, 8, 2, INK); b.cyl(13, 2, 16, 1.200, 52, INK); b.at(13, 52, 16, (g: Geo) => g.lathe([[13, 0], [7, 18]], 16, LAMP, G1)); b.ball(13, 56, 16, 4, '#FFF1C4', G1); },
  coins(b) { T3(b, 56); ([[12, 3], [22, 6], [32, 2]] as const).forEach(q => { for (let i = 0; i < q[1]; i++) {
    b.cyl(q[0] + (i % 2) * .6, 27 + i * 2.700, 17, 4.800, 2.500, i % 2 ? '#E4AE45' : LAMP, MET);
  } }); b.cyl(46, 27, 17, 4, 2, INK); b.cyl(46, 28, 17, .9, 16, INK); b.box(36.500, 42.500, 16.500, 19, 1.500, 1.500, INK); for (const x of [37.500, 54.500]) {
    b.cyl(x, 34, 17, 4.500, 2, LAMP, { ...MET, r2: 5.500 });
  } },
  bin(b, A) { b.cyl(11, 0, 18, 8.500, 20, A[1], { r2: 10.500 }); b.ball(8, 20, 18, 4, LIN); b.ball(14, 20.500, 20, 4.400, '#FFFFFF'); b.ball(11, 22, 15, 3.600, LIN); },
  ladder(b) { b.rod([4, 0, 26], [8, 76, 4], 1.700, WOOD); b.rod([26, 0, 26], [22, 76, 4], 1.700, WOOD); for (let i = 0; i < 6; i++) {
    const t = (i + .6) / 6.300;
    b.rod([4 + 4 * t, 76 * t, 26 - 22 * t], [26 - 4 * t, 76 * t, 26 - 22 * t], 1.200, WOOD2);
  } },
  bench(b, A) { T3(b, 62); b.box(6, 27, 8, 18, 10, 14, INK, { r: 1.500 }); b.box(1, 29, 12, 6, 5, 6, '#8A84B0', MET); b.rod([36, 28, 15], [43, 43, 15], 1.900, A[0]); b.rod([43, 43, 15], [55, 35, 17], 1.900, A[0]); b.ball(43, 43, 15, 3.500, INK); b.cyl(36, 27, 15, 5, 2.500, INK); b.box(52, 30, 13, 7, 6, 8, A[1]); },
  radar(b, A) { b.at(26, 0, 16, (g: Geo) => { g.lathe([[17, 0], [11, 20]], 14, WOOD2, LOGM); g.push().move(0, 40, 0).rx(-.14); g.disc(0, 0, -4, 26, 8, INK, { n: 26 }); g.disc(0, 0, 3.500, 21, 1.200, '#123B3C', { n: 26 }); for (const r of [7, 14, 20]) {
    for (let i = 0; i < 18; i++) {
      const a = i / 18 * 6.283, c = (i + 1) / 18 * 6.283;
      g.rod([Math.cos(a) * r, Math.sin(a) * r, 4.800], [Math.cos(c) * r, Math.sin(c) * r, 4.800], .35, MINT, { ...G1, n: 4 });
    }
  } const p = [[0, 0]]; for (let k = 0; k <= 5; k++) {
    const a = .8 + k * .16;
    p.push([20 * Math.cos(a), 20 * Math.sin(a)]);
  } g.slab(p, 4.600, .5, MINT, PUL); g.ball(-8, 6, 5, 1.900, A[0], PUL); g.ball(8, -7, 5, 1.900, A[1], PUL); g.pop(); }); },
  lens(b, A) { T3(b, 58); b.box(5, 27, 9, 30, 1, 18, '#FFFFFF', { r: .2 }); b.box(9, 28, 11, 22, .8, 3, A[1], { r: .2 }); b.at(38, 44, 16, (g: Geo) => { g.ry(-.35); for (let i = 0; i < 14; i++) {
    const a = i / 14 * 6.283, c = (i + 1) / 14 * 6.283;
    g.rod([Math.cos(a) * 11.500, Math.sin(a) * 11.500, 0], [Math.cos(c) * 11.500, Math.sin(c) * 11.500, 0], 2, INK, { n: 6 });
  } g.disc(0, 0, -.5, 10.500, 1, '#CDE8F2', GLS); g.rod([8.500, -8.500, 0], [17, -17, 0], 2.400, A[0]); }); },
  lectern(b, A) { b.cyl(23, 0, 17, 14, 3, WOOD2); b.cyl(23, 3, 17, 3.500, 32, WOOD2); b.at(23, 36, 18, (g: Geo) => { g.rx(.5); g.box(-23, -2, -12, 46, 3, 25, WOOD); for (const s of [-1, 1]) {
    g.push().rz(s * .12);
    g.box(s > 0 ? .5 : -20.500, 1, -10, 20, 3, 20, '#FFFFFF', { r: .8 });
    for (let i = 0; i < 4; i++) {
      g.box(s > 0 ? 3 : -17, 4, -7 + i * 4, 14, .4, 1, A[0], { r: 0 });
    }
    g.pop();
  } }); },
  pillar(b, A) { b.cyl(17, 0, 17, 16, 6, INK); b.cyl(17, 6, 17, 14, 48, A[0], { n: 20 }); b.at(17, 54, 17, (g: Geo) => g.lathe([[16, 0], [15, 5], [10, 11], [0, 13]], 20, A[0])); b.cyl(17, 53, 17, 16, 3, INK); b.box(8, 43, 30, 18, 4, 3, INK); b.box(8.500, 24, 30.500, 17, 12, 1.200, LIN); },
  draft(b, A) { b.rod([10, 0, 24], [22, 30, 14], 2, WOOD2); b.rod([50, 0, 24], [38, 30, 14], 2, WOOD2); b.rod([22, 0, 4], [22, 30, 14], 2, WOOD2); b.rod([38, 0, 4], [38, 30, 14], 2, WOOD2); b.at(30, 38, 16, (g: Geo) => { g.rx(-.75); g.rz(.05); g.box(-29, -17, 0, 58, 34, 2.500, '#FFFFFF'); g.box(-24, -1, 2.400, 20, 13, .7, A[0]); g.disc(12, 4, 2.300, 7, .8, A[1]); g.box(-22, -10, 2.400, 36, 1.500, .6, A[2]); }); },
  projector(b, A) { T3(b, 52); b.box(12, 27, 7, 26, 15, 16, INK, { r: 2 }); b.push().move(12, 35, 15).rz(Math.PI / 2); b.cyl(0, 0, 0, 4, 8, A[0], { r2: 5 }); b.pop(); b.disc(19, 48, 10, 7, 4, '#3A3160'); b.disc(34, 47, 10, 6, 4, '#3A3160'); b.push().move(4, 35, 15).rz(Math.PI / 2); b.cyl(0, -1, 0, 4, 2, LAMP, G1); b.pop(); },
  piano(b, A) { b.box(0, 22, 2, 62, 30, 18, A[0], { r: 2 }); b.box(-1, 20, 16, 64, 5, 14, WOOD2); b.box(1, 24.500, 19, 60, 1.500, 10, '#FFFFFF', { r: .3 }); for (let i = 0; i < 9; i++) {
    b.box(4 + i * 6.500, 25.500, 19, 3, 1.300, 6, INK, { r: .3 });
  } b.box(2, 0, 4, 5, 22, 22, INK); b.box(55, 0, 4, 5, 22, 22, INK); b.at(31, 40, 20, (g: Geo) => { g.rx(-.2); g.box(-11, -7, 0, 22, 14, .8, '#FFFFFF', { r: .2 }); }); b.cyl(50, 52, 10, 2, 7, LIN); b.ball(50, 60.500, 10, 1.700, LAMP, G1); },
  fridge(b, A) { b.box(0, 0, 2, 28, 70, 26, A[0], { r: 3 }); b.box(1, 43.500, 27.500, 26, 1, 1.200, INK, { r: 0 }); b.box(22.500, 49, 28, 1.800, 10, 2.500, LIN, MET); b.box(22.500, 26, 28, 1.800, 14, 2.500, LIN, MET); b.box(30, 0, 2, 26, 28, 26, WOOD, LOGM); b.box(29, 28, 1, 28, 3.500, 28, LIN); b.ball(38, 35, 14, 3.800, A[1]); b.ball(46, 36, 15, 4.600, A[2]); b.ball(43, 34.500, 21, 3, '#57AD7F'); },
  easelboard(b, A) { for (const x of [7, 49]) {
    b.rod([x, 0, 22], [x, 64, 8], 1.500, INK);
  } b.at(0, 26, 9, (g: Geo) => { g.rx(-.1); g.box(0, 0, 0, 58, 40, 2.500, '#FFFFFF'); ([[5, 26, A[0]], [5, 13, A[1]], [22, 26, A[2]], [39, 26, A[0]], [39, 13, A[2]], [39, 3, A[1]], [22, 13, LIN]] as const).forEach(q => g.box(q[0], q[1], 2.300, 14, 9.500, .8, q[2], { r: .2 })); }); },
  lockers(b, A) { b.box(0, 0, 2, 54, 70, 24, '#5C6775', { ...MET, r: 2 }); for (let i = 0; i < 6; i++) {
    const x = 2.500 + (i % 3) * 16.700, y = 3 + (1 - Math.floor(i / 3)) * 33.500;
    b.box(x, y, 25.500, 15.500, 31, 1.500, i === 2 ? A[0] : '#74808F', MET);
    b.ball(x + 12.500, y + 15, 27.500, 1.500, LAMP);
    b.box(x + 4, y + 25, 26.500, 7, 1.200, .8, INK, { r: 0 });
  } },
  scope(b, A) { T3(b, 56); b.at(24, 27, 15, (g: Geo) => { g.box(-11, 0, -9, 22, 3, 20, INK); g.rod([7, 2, -3], [10, 18, -3], 2.600, INK); g.rod([10, 18, -3], [1, 27, -1], 2.600, INK); g.push().move(0, 18, 0).rz(.4); g.cyl(0, -10, 0, 2.600, 6, INK); g.cyl(0, -5, 0, 4.200, 22, A[0]); g.cyl(0, 17, 0, 3, 4, INK); g.pop(); g.box(-6, 4, 2, 12, 1.500, 9, LIN); }); b.box(43, 27, 13, 8, 8, 8, A[1]); },
  tank(b, A) { b.box(3, 0, 4, 52, 20, 24, WOOD, LOGM); b.box(1, 20, 3, 56, 3, 26, INK); b.box(3, 23, 5, 52, 5, 22, '#E4AE45', { m: MAT.rock }); b.box(2, 23, 4, 54, 32, 1.500, '#3F8FB5', G1); b.box(1, 54, 3, 56, 3, 26, INK); b.cyl(10, 28, 14, 1.300, 17, '#2F7657'); b.cyl(14, 28, 18, 1.300, 11, '#57AD7F'); b.cyl(47, 28, 14, 1.300, 14, '#2F7657'); b.blob(29, 40, 18, 7, 4, 2.600, A[0], { mv: 1 }); b.slab([[34, 40], [41, 45], [41, 35]], 17, 2, A[0], { mv: 1 }); b.blob(20, 48, 13, 4, 2.300, 1.600, A[1], { mv: 1 }); },
  maptable(b, A) { T3(b, 66, 27, 34); b.box(5, 27, 4, 56, 1.200, 27, '#BFD8EA', { r: .2 }); b.blob(23, 28.500, 14, 11, 1.700, 7, '#57AD7F'); b.blob(46, 28.500, 20, 9, 1.700, 7, '#57AD7F'); ([[23, 14, A[0]], [46, 20, A[1]]] as const).forEach(q => { b.cyl(q[0], 29, q[1], .7, 9, INK); b.ball(q[0], 40, q[1], 2.800, q[2]); }); },
  typer(b, A) { T3(b, 58); b.at(29, 27, 14, (g: Geo) => { g.box(-18, 0, -8, 36, 8, 24, A[0], { r: 2.500 }); g.box(-16, 8, -8, 32, 6, 9, A[0], { r: 2 }); g.push().move(0, 14, -3).rz(Math.PI / 2); g.cyl(0, -19, 0, 3, 38, INK); g.pop(); g.push().move(0, 15, -4).rx(-.15); g.box(-11, 0, 0, 22, 18, .7, '#FFFFFF', { r: .1 }); for (let i = 0; i < 4; i++) {
    g.box(-8, 13 - i * 3, .6, [14, 11, 15, 8][i], .8, .3, '#9A8F80', { r: 0 });
  } g.pop(); for (let j = 0; j < 3; j++) {
    for (let i = 0; i < 7; i++) {
      g.cyl(-13 + i * 4.300 + j * .8, 8, 3 + j * 4, 1.500, 1.600, LIN);
    }
  } }); },
  drawers(b, A) { b.box(0, 0, 2, 50, 62, 24, WOOD2); for (let i = 0; i < 8; i++) {
    const x = 2.500 + (i % 2) * 23, y = 3 + Math.floor(i / 2) * 14.700;
    b.box(x, y, 25, 22, 13, 2, [WOOD, A[0], WOOD, WOOD, A[1], WOOD, WOOD, WOOD][i], { r: .8 });
    b.box(x + 7.500, y + 5.500, 26.800, 7, 3, 1.500, LIN, MET);
  } },
  mast(b, A) { for (let i = 0; i < 4; i++) {
    const a = i * Math.PI / 2 + .78;
    b.rod([27 + Math.cos(a) * 15, 0, 17 + Math.sin(a) * 12], [27 + Math.cos(a) * 2, 60, 17 + Math.sin(a) * 2], 1.300, INK);
  } for (const y of [15, 31, 46]) {
    const k = 15 * (1 - y / 70);
    for (let i = 0; i < 4; i++) {
      const a = i * Math.PI / 2 + .78, c = a + Math.PI / 2;
      b.rod([27 + Math.cos(a) * k, y, 17 + Math.sin(a) * k * .8], [27 + Math.cos(c) * k, y, 17 + Math.sin(c) * k * .8], .9, INK);
    }
  } b.ball(27, 63, 17, 4.200, A[0], PUL); for (const s of [-1, 1]) {
    for (const r of [10, 17]) {
      for (let i = 0; i < 5; i++) {
        const a = (s > 0 ? 0 : Math.PI) - .6 + i * .24, c = a + .24;
        b.rod([27 + Math.cos(a) * r, 63 + Math.sin(a) * r * .9, 17], [27 + Math.cos(c) * r, 63 + Math.sin(c) * r * .9, 17], .9, A[1], PUL);
      }
    }
  } },
  boiler(b, A) { b.cyl(27, 5, 17, 22, 42, A[0], { n: 22, ...MET }); b.at(27, 47, 17, (g: Geo) => g.lathe([[22, 0], [17, 5], [0, 7]], 22, A[0], MET)); b.cyl(27, 52, 17, 5.500, 20, INK); b.disc(27, 24, 36, 11, 4, INK); b.disc(27, 24, 39.500, 8, 1.500, '#FFB347', { m: MAT.fire }); for (let i = 0; i < 3; i++) {
    b.box(19.500, 18 + i * 5, 41, 15, 1.600, 1.500, INK);
  } b.disc(16, 41, 33, 3, 3, LIN); b.disc(38, 41, 33, 3, 3, A[1]); for (let i = 0; i < 3; i++) {
    b.box(27 + Math.cos(i * 2.1 + .5) * 17 - 3, 0, 17 + Math.sin(i * 2.1 + .5) * 14 - 3, 6, 6, 6, INK);
  } b.cyl(27, 9, 17, 22.600, 2, INK, { n: 22 }); b.cyl(27, 41, 17, 22.600, 2, INK, { n: 22 }); },
  trolley(b, A) { b.rod([2, 46, 17], [10, 44, 17], 1.600, INK); b.box(12, 16, 6, 40, 18, 22, A[0], { r: 2 }); b.box(14, 31, 8, 36, 3, 18, tone(A[0], .7)); b.rod([10, 44, 17], [14, 14, 17], 1.600, INK); b.box(16, 33, 10, 13, 15, 13, A[1]); b.box(32, 33, 11, 13, 11, 13, A[2]); for (const x of [19, 45]) {
    for (const z of [7, 24]) {
      b.disc(x, 5, z, 5, 3, INK);
      b.disc(x, 5, z + .6, 2, 3, LIN);
    }
  } b.box(14, 9, 8, 36, 3, 18, INK); },
  meet(b, A) { b.at(13, 0, 12, (g: Geo) => { g.ry(.5); robot(g, A[0], 'wave', .8, 0, 0, 'mast', A[1]); }); b.at(61, 0, 12, (g: Geo) => { g.ry(-.5); robot(g, A[2] || A[1], 'stand', .8, 1, 1, 'two', A[1]); }); b.cyl(37, 19, 20, 22, 3.500, WOOD, { n: 22, ...LOGM }); b.cyl(37, 2, 20, 3.500, 17, WOOD2); b.cyl(37, 0, 20, 11, 2.500, WOOD2); b.box(27, 22.500, 15, 13, .7, 10, '#FFFFFF', { r: .2 }); b.cyl(46, 22.500, 20, 2.700, 6, A[1]); },
  blocks(b, A) { ([[0, 0, A[0], 0], [18.500, 0, A[1], .1], [37, 0, A[2], -.08], [9, 18, A[1], .12], [27.500, 18, A[0], -.05]] as const).forEach(q => b.at(q[0] + 8.700, q[1], 17, (g: Geo) => { g.ry(q[3]); g.box(-8.700, 0, -8.700, 17.500, 17.500, 17.500, q[2], { r: 1.500 }); g.disc(0, 8.700, 8.500, 4.500, 1, LIN); })); b.at(27, 36, 17, (g: Geo) => g.lathe([[10, 0], [9.500, 1], [0, 20]], 4, A[2])); },
  phone(b, A) { b.at(20, 4, 14, (g: Geo) => { g.rx(-.06); g.box(-18, 0, -3, 36, 66, 7, INK, { r: 3 }); g.box(-15.500, 7, 3.600, 31, 54, .8, A[0], { ...SCR, r: 0 }); for (let i = 0; i < 6; i++) {
    g.box(-11.500 + (i % 3) * 8.200, 47 - Math.floor(i / 3) * 9.500, 4.100, 6.600, 6.600, .8, [A[1], LIN, A[2], LIN, A[2], A[1]][i], G1);
  } }); b.box(6, 0, 6, 28, 4.500, 18, WOOD2); },
};

export const W3: Record<string, Prop> = {
  win(b) { b.box(0, 0, 0, 34, 34, 2, LIN); b.box(3, 3, 1.500, 28, 28, .8, '#BFDFF0', { m: MAT.glass, r: 0 }); b.box(15.700, 2, 2, 2.600, 30, 1.800, LIN); b.box(2, 15.700, 2, 30, 2.600, 1.800, LIN); b.box(-2, -2, 0, 38, 3, 5, LIN); },
  round(b) { b.disc(18, 18, 0, 18, 2.500, LIN, { n: 24 }); b.disc(18, 18, 2, 14.500, .8, '#BFDFF0', { m: MAT.glass, n: 24 }); b.box(16.800, 3, 2.500, 2.400, 30, 1.500, LIN); b.box(3, 16.800, 2.500, 30, 2.400, 1.500, LIN); },
  night(b) { b.disc(20, 20, 0, 20, 2.500, LIN, { n: 26 }); b.disc(20, 20, 2, 17, .8, '#141B3C', { n: 26 }); ([[-8, 6], [5, 9], [9, -3], [-4, -7], [1, 1]] as const).forEach(q => b.disc(20 + q[0], 20 + q[1], 2.700, 1.400, .6, '#FFF3C4', G1)); b.disc(27, 24, 2.700, 4, .6, '#FFF3C4', G1); },
  pic(b, A, q) { b.box(0, 0, 0, 28, 24, 2.200, INK); b.box(2.500, 2.500, 1.800, 23, 19, .8, LIN, { r: 0 }); if (q() > .5) {
    b.slab([[2.500, 2.500], [11, 13], [17, 8], [21, 11], [25.500, 2.500]], 2.500, .6, A[0]);
    b.disc(20, 16.500, 2.500, 2.500, .6, A[1]);
  }
  else {
    b.disc(14, 12, 2.500, 6, .6, A[1]);
    b.box(6, 5, 2.500, 16, 4, 1, A[0], { r: .2 });
  } },
  tall(b, A, q) { b.box(0, 0, 0, 20, 30, 2.200, A[2]); b.box(2.500, 2.500, 1.800, 15, 25, .8, LIN, { r: 0 }); q() > .5 ? b.blob(10, 14, 2.800, 4, 8.500, .8, A[0]) : [22, 17, 12].forEach((y, i) => b.box(5, y, 2.500, [10, 7, 9][i], 1.800, .5, A[0], { r: 0 })); },
  clock(b) { b.disc(12, 12, 0, 12, 3, INK, { n: 22 }); b.disc(12, 12, 2.600, 9.700, .8, LIN, { n: 22 }); b.box(11.200, 12, 3.300, 1.700, 6.500, .6, INK, { r: 0 }); b.box(12, 11.200, 3.300, 4.500, 1.700, .6, INK, { r: 0 }); },
  chart(b, A, q) { b.box(0, 0, 0, 44, 28, 2.500, INK); for (let i = 0; i < 5; i++) {
    b.box(6 + i * 7, 4, 2.200, 5, 5 + q() * 15, 1.200, [A[0], A[1], MINT][i % 3], { ...G1, r: .2 });
  } },
  curve(b, A, q) { b.box(0, 0, 0, 46, 28, 2, LIN); let l = null; for (let i = 0; i < 5; i++) {
    const p = [6 + i * 8.500, 6 + i * 2.500 + q() * 8, 2.500];
    l && b.rod(l, p, 1.100, A[0]);
    l = p;
  } b.box(5, 4, 1.800, 37, 1, .6, '#8A84B0', { r: 0 }); b.box(5, 4, 1.800, 1, 20, .6, '#8A84B0', { r: 0 }); },
  tube(b, A, q) { const m = 17, u = q() > .5 ? 9 : -9; b.box(0, 0, 0, 58, 34, 2, '#1B1733'); b.rod([6, m, 2.500], [52, m, 2.500], 1.500, A[0], G1); b.rod([14, m, 2.500], [26, m + u, 2.500], 1.500, MINT, G1); b.rod([26, m + u, 2.500], [48, m + u, 2.500], 1.500, MINT, G1); b.rod([22, m, 2.500], [34, m - u, 2.500], 1.500, A[1], G1); b.rod([34, m - u, 2.500], [42, m - u, 2.500], 1.500, A[1], G1); ([[14, 0], [31, u], [45, 0], [40, -u]] as const).forEach(k => b.disc(k[0], m + k[1], 3, 2.800, 1, '#FFFFFF')); },
  calendar(b, A, q) { const t = Math.floor(q() * 9); b.box(0, 0, 0, 32, 32, 1.800, '#FFFFFF'); b.box(0, 24, .4, 32, 8, 1.800, A[0]); for (let i = 0; i < 12; i++) {
    b.box(4 + (i % 4) * 6.500, 17 - Math.floor(i / 4) * 6.500, 1.600, 4.500, 4.500, .6, i === t ? A[1] : '#D9D3EA', { r: 0 });
  } },
  notes(b, A) { b.box(0, 0, 0, 36, 28, 1.800, '#D08A54'); ([[3, 16, A[0]], [14, 14, LIN], [24, 16, A[1]], [5, 4, LIN], [17, 3, A[2]]] as const).forEach(n => b.box(n[0], n[1], 1.600, 9, 9, .8, n[2], { r: .2 })); },
  list(b) { b.box(0, 0, 0, 22, 28, 1.600, LIN); [0, 1, 2].forEach(i => { b.box(4, 20 - i * 7, 1.500, 4, 3, .8, i < 2 ? '#3E8E6A' : '#B9A98C', { r: .2 }); b.box(11, 20.500 - i * 7, 1.500, 7, 1.500, .5, '#9A8F80', { r: 0 }); }); },
  pans(b, A) { b.box(0, 22, 0, 52, 2.500, 3, INK); [9, 26, 42].forEach((a, i) => { b.rod([a, 23, 3], [a, 14, 4], .8, INK); b.disc(a, 9, 2, 6.500 - i * .8, 3, A[i], MET); }); },
  flags(b, A) { let l = [0, 15, 2]; for (let i = 1; i <= 6; i++) {
    const t = i / 6, n = [56 * t, 15 - Math.sin(t * Math.PI) * 6, 2];
    b.rod(l, n, .5, INK, { n: 4 });
    l = n;
  } [5, 16, 27, 38, 48].forEach((a, i) => { const y = 15 - Math.sin(a / 56 * Math.PI) * 6; b.slab([[a - 4.500, y], [a + 4.500, y], [a, y - 10]], 1.700, .8, [A[0], A[1], A[2], LIN, A[0]][i]); }); },
  ledge(b, A, q) { b.box(0, 0, 0, 44, 3, 13, WOOD2); bk3(b, 3, 3, 1, 20, q, [...A, LIN], 14, 9); b.cyl(34, 3, 6, 4, 9, A[1], { r2: 5 }); },
  keys(b, A) { b.box(0, 17, 0, 38, 4.500, 2.500, WOOD2); [6, 16, 26, 34].forEach((a, i) => { const k = [LAMP, A[0], LIN, LAMP][i]; b.disc(a, 13, 2, 2.800, 1.200, k, MET); b.box(a - .7, 3.500, 2.200, 1.500, 8, .9, k, MET); b.box(a, 4, 2.200, 3.200, 1.500, .9, k, MET); }); },
  screen(b, A) { b.box(0, 0, 0, 62, 42, 3.500, INK, { r: 1.500 }); b.box(3.500, 3.500, 3, 55, 35, .8, '#6FB7D6', { m: MAT.glow, r: 0 }); b.slab([[3.500, 3.500], [3.500, 14], [16, 23], [30, 14], [44, 20], [58.500, 16], [58.500, 3.500]], 3.700, .4, '#2F7657'); b.disc(46, 29, 3.700, 5, .5, A[0], G1); },
  wave(b, A) { for (let i = 0; i < 7; i++) {
    const q = 8 + 18 * Math.abs(Math.sin(i * 1.3 + .6));
    b.box(i * 8, 14 - q / 2, 0, 4.800, q, 3.500, i % 3 ? A[0] : LIN, PUL);
  } },
  map(b, A) { b.box(0, 0, 0, 52, 32, 1.600, '#BFD8EA'); b.blob(17, 17, 1.700, 10, 6, 1, '#57AD7F'); b.blob(38, 19, 1.700, 8, 8, 1, '#57AD7F'); b.ball(15, 18, 3, 2, A[1]); b.ball(38, 19, 3, 2, A[1]); let l = [15, 18, 3.200]; for (let i = 1; i <= 5; i++) {
    const t = i / 5, n = [15 + 23 * t, 18 + t + Math.sin(t * Math.PI) * 6, 3.200];
    b.rod(l, n, .5, A[1], { n: 4 });
    l = n;
  } },
  tools(b, A) { b.box(0, 0, 0, 46, 26, 1.800, '#D08A54'); b.box(7, 5, 1.700, 2, 15, 1.500, INK); b.box(4, 19, 1.700, 8, 4, 2.500, '#8A84B0', MET); b.box(18.500, 5, 1.700, 3, 12, 1.500, A[0]); b.disc(20, 18.500, 1.700, 4, 1.600, A[0]); b.slab([[30, 20], [41, 20], [30, 6]], 1.700, 1.200, LIN); },
  sign(b, A) { b.box(0, 0, 0, 40, 18, 3, INK, { r: 1.500 }); let l = [8, 9, 3.600]; for (let i = 1; i <= 12; i++) {
    const n = [8 + i * 2, 9 + Math.sin(i * .9) * 4, 3.600];
    b.rod(l, n, 1.100, A[0], { ...G1, n: 5 });
    l = n;
  } },
};

