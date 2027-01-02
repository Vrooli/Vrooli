/**
 * Houses. A house is a shell round the same grid of rooms, so a room keeps its floor and its
 * neighbours in every house. To add one: one entry in HOUSES. It gets the size and the openings,
 * and says how it looks. It never knows which rooms live inside.
 */
import { Geo, MAT, MOVE } from '../gl/geo.js';
import { h2, rng, pickOf } from '../hash.js';
import { blend, tone } from '../color.js';
import { COLUMN, FLOOR_HEIGHT } from '../layout.js';
import type { HouseId } from '../types.js';
import { INK, LAMP, LIN, MINT, WOOD, WOOD2 } from './palette.js';
import { RD } from './room.js';
import { G1, GLS, LEAF, LOGM, MET, PUL, fern } from './props.js';
import { robot } from './robot.js';

export interface Cell { x: number; cx: number; f: number; n: number }
export interface HouseStyle {
  open?: number;
  /** Room needed left and right. */
  pad: [number, number];
  slot?: (q: Cell) => { dy: number; rz: number; s: number };
  build: (this: HouseStyle, b: Geo, w: number, h: number, cells: Cell[]) => void;
  front: (b: Geo, w: number, h: number) => void;
}

/* Houses. A house is a shell round the same grid of rooms, so a room keeps its floor and its neighbours in every house.
   To add one: one entry in HOUSES. It gets the size and the openings, and says how it looks. It never knows which apps live inside. */
/* A wall with one opening for each room. r: how round the opening is, i: how far it is set in. */
/* Houses. A house is a shell round the same grid of rooms, so a room keeps its floor and its neighbours in every house.
   To add one: one entry in HOUSES. It gets the size and the openings, and says how it looks. It never knows which apps live inside. */
/* A wall with one opening for each room. r: how round the opening is, i: how far it is set in. */
interface Wall { col: string; m?: number; r?: number; i?: number; z?: number; lip?: number; edge?: string }
export function wall3(b: Geo, cells: Cell[], { col, m = 0, r = 5, i = 0, z = 3, lip = 9, edge }: Wall) {
  const n = b.lo ? 2 : 5;
  for (const q of cells) {
    const X = q.x, Y = q.f * FLOOR_HEIGHT, w = q.n * COLUMN, x0 = X + 3 + i, x1 = X + w - 3 - i, y0 = Y + 4 + i, y1 = Y + FLOOR_HEIGHT - 4 - i, rr = Math.min(r, (y1 - y0) / 2), P: [number, number, number, number][] = [], O: [number, number][] = [];
    for (const [cx, cy, ox, oy, a] of [[x1 - rr, y1 - rr, X + w, Y + FLOOR_HEIGHT, 0], [x0 + rr, y1 - rr, X, Y + FLOOR_HEIGHT, 1], [x0 + rr, y0 + rr, X, Y, 2], [x1 - rr, y0 + rr, X + w, Y, 3]] as const) {
      for (let k = 0; k <= n; k++) {
        const t = (a + k / n) * Math.PI / 2;
        P.push([cx + Math.cos(t) * rr, cy + Math.sin(t) * rr, -Math.cos(t), -Math.sin(t)]);
        O.push([ox, oy]);
      }
    }
    const F = P.map((p, k) => [b.v(p[0], p[1], z, 0, 0, 1, col, m), b.v(O[k][0], O[k][1], z, 0, 0, 1, col, m)]), L = P.map(p => [b.v(p[0], p[1], z + (edge ? 1.500 : 0), p[2], p[3], 0, edge || col, edge ? 0 : m), b.v(p[0], p[1], z - lip, p[2], p[3], 0, edge || tone(col, .86), edge ? 0 : m)]);
    for (let k = 0; k < P.length; k++) {
      const j = (k + 1) % P.length;
      b.quad(F[k][0], F[j][0], F[j][1], F[k][1]);
      b.quad(L[k][0], L[j][0], L[j][1], L[k][1]);
    }
    if (edge) {
      for (let k = 0; k < P.length; k++) {
        const j = (k + 1) % P.length, p = P[k], s = P[j], e = 2.600;
        b.quad(b.v(p[0], p[1], z + 1.500, 0, 0, 1, edge, 0), b.v(s[0], s[1], z + 1.500, 0, 0, 1, edge, 0), b.v(s[0] - s[2] * e, s[1] - s[3] * e, z + 1.500, 0, 0, 1, edge, 0), b.v(p[0] - p[2] * e, p[1] - p[3] * e, z + 1.500, 0, 0, 1, edge, 0));
      }
    }
  }
}

export const box3 = (b: Geo, w: number, h: number, col: string, m: number, t = 10, o: { top?: number } = {}) => { b.box(-t, 0, -RD - t - 2, t - .6, h, RD + t + 5, col, { m, r: 1 }); b.box(w + .6, 0, -RD - t - 2, t - .6, h, RD + t + 5, col, { m, r: 1 }); b.box(-t, 0, -RD - t - 2, w + t * 2, h, t, col, { m }); b.box(-t, h - 1, -RD - t, w + t * 2, o.top || 6, RD + t + 3, col, { m }); };

/* A roof plane: a line seen from the front, pulled back through the depth of the house. */
export const pitch = (b: Geo, x0: number, y0: number, x1: number, y1: number, t: number, col: string, m: number, z0 = -RD - 22, z1 = 22) => { const l = Math.hypot(x1 - x0, y1 - y0), nx = -(y1 - y0) / l * t, ny = (x1 - x0) / l * t, s = ny < 0 ? -1 : 1; b.slab([[x0, y0], [x1, y1], [x1 + nx * s, y1 + ny * s], [x0 + nx * s, y0 + ny * s]], z0, z1 - z0, col, { m }); };

export const smoke = (b: Geo, x: number, y: number, z: number, s = 1) => { for (let i = 0; i < 8; i++) {
  b.air.push(x, y, z, i / 8, 4, 13 * s, 0, 1);
} };

export const lantern = (b: Geo, x: number, y: number, z: number, k = '#FFB45A', s = 1) => { b.at(x, y, z, (g: Geo) => { g.scale(s); g.cyl(0, -2, 0, 4, 2, INK); g.cyl(0, 0, 0, 4.200, 8, '#FFD98A', { ...G1, n: 8 }); g.cyl(0, 8, 0, 5, 2.500, INK, { r2: 1 }); }); b.air.push(x, y + 4 * s, z + 2, .5, 6, 15 * s, 0, 1); };

export const flag = (b: Geo, x: number, y: number, z: number, w: number, h: number, k: string, k2: string) => { b.cyl(x, y, z, 1.300, h + 34, WOOD2); b.ball(x, y + h + 35, z, 2.500, LAMP, MET); b.sheet([x + 1, y + 20, z], [w, 0, 0], [0, h, 0], 10, 4, [0, 0, 1], k2 ? (u: number, v: number) => v > .33 && v < .67 ? k2 : k : k, 0, MOVE.flag, (u: number) => Math.round(u * 255)); };

export const vane = (b: Geo, x: number, y: number, z: number) => { b.cyl(x, y, z, 1, 26, INK); b.box(x - 13, y + 17, z - .6, 26, 1.300, 1.300, INK); b.slab([[x + 13, y + 13], [x + 13, y + 22], [x + 20, y + 17.600]], z - 1, 2, LAMP, MET); b.blob(x - 1, y + 31, z, 7, 4.500, 2, '#FFFFFF'); b.ball(x + 6, y + 34, z, 3, '#FFFFFF'); b.rod([x + 5, y + 36, z], [x + 2, y + 43, z], 1.100, '#FFFFFF'); b.rod([x + 7, y + 36, z], [x + 6, y + 44, z], 1.100, '#FFFFFF'); };

/* The closed front: two doors that swing open like a doll's house. */
interface Front { col: string; m?: number; trim?: string; round?: number; door?: string; boxes?: number; shut?: string }
export function front3(b: Geo, w: number, h: number, { col, m = 0, trim = '#F6E9D2', round = 0, door = '#2F8288', boxes, shut }: Front) {
  const Z = 5, T = 7;
  for (const s of [0, 1]) {
    const mv = s ? MOVE.right : MOVE.left, x0 = s ? w / 2 : 0, o = { mv };
    b.box(x0 - (s ? 0 : 10), 0, Z, w / 2 + 10, h, T, col, { m, mv, r: 1.500 });
    for (let f = 1; f < h / FLOOR_HEIGHT; f++) {
      b.box(x0 - (s ? 0 : 10), f * FLOOR_HEIGHT - 3, Z + T, w / 2 + 10, 6, 2.500, trim, o);
    }
    b.box(s ? w / 2 + .5 : w / 2 - 4.500, 0, Z + T, 4, h, 2, trim, o);
    const n = Math.max(1, Math.round(w / 208)), W = w / 2 / n;
    for (let f = 0; f < h / FLOOR_HEIGHT; f++) {
      for (let i = 0; i < n; i++) {
        const cx = x0 + (i + .5) * W, cy = f * FLOOR_HEIGHT + 56;
        if (f === 0 && s === 0 && i === 0) {
          b.box(cx - 25, 0, Z + T, 50, 80, 3, trim, o);
          b.box(cx - 20, 0, Z + T + 2, 40, 75, 3, door, { ...o, r: 1.500 });
          b.box(cx - 13, 40, Z + T + 4.500, 26, 26, 1, '#FFE7A8', { mv, m: 8 });
          b.box(cx - 1, 40, Z + T + 5, 2, 26, 1.200, trim, o);
          b.ball(cx + 14, 34, Z + T + 6, 2.800, LAMP, { ...o, ...MET });
          b.box(cx - 32, 0, Z + T, 64, 4, 16, '#8A84B0', { mv, m: MAT.stone });
          b.box(cx - 30, 80, Z + T, 60, 5, 15, trim, o);
          b.push();
          b.cyl(cx + 34, 58, Z + T + 6, 3.600, 8, '#FFD98A', { ...G1, mv });
          b.box(cx + 30.500, 66, Z + T + 2, 7, 2.500, 8, INK, o);
          b.pop();
          continue;
        }
        if (round) {
          b.disc(cx, cy, Z + T, 27, 3, trim, { ...o, n: 28 });
          b.disc(cx, cy, Z + T + 2, 22, 1.500, '#FFE1A0', { mv, m: 8, n: 28 });
          b.box(cx - 1.500, cy - 22, Z + T + 3, 3, 44, 1.200, trim, o);
          b.box(cx - 22, cy - 1.500, Z + T + 3, 44, 3, 1.200, trim, o);
        }
        else {
          b.box(cx - 27, cy - 27, Z + T, 54, 54, 3, trim, o);
          b.box(cx - 23, cy - 23, Z + T + 2, 46, 46, 1.200, '#FFE1A0', { mv, m: 8, r: 0 });
          b.box(cx - 1.400, cy - 23, Z + T + 2.500, 2.800, 46, 1.300, trim, o);
          b.box(cx - 23, cy - 1.400, Z + T + 2.500, 46, 2.800, 1.300, trim, o);
          b.box(cx - 30, cy - 31, Z + T, 60, 5, 7, trim, o);
          if (shut) {
            for (const k of [-1, 1]) {
              b.box(cx + k * 34 - 6.500, cy - 27, Z + T, 13, 54, 2.500, shut, { ...o, m: MAT.plank });
            }
          }
          if (boxes) {
            b.box(cx - 26, cy - 39, Z + T, 52, 9, 11, WOOD2, o);
            for (let k = 0; k < 7; k++) {
              b.blob(cx - 22 + k * 7.300, cy - 28 + (k % 2) * 2, Z + T + 6, 4.600, 4.400, 4, ['#E8694F', '#FFCF70', '#E29A94', '#F6E9D2'][k % 4], { ...o, n: 7, free: 1 });
            }
          }
        }
      }
    }
  }
}

export const gab = (w: number) => 56 + w * .115;

export const HOUSES: Record<HouseId, HouseStyle> = {
  town: { pad: [44, 44], build(b, w, h, cells) {
      const K = '#E2694F', t = gab(w);
      wall3(b, cells, { col: K, m: MAT.brick, r: 4, edge: '#F6E9D2' });
      box3(b, w, h, K, MAT.brick);
      b.box(-14, -1, -RD - 14, w + 28, 7, RD + 34, '#8A84B0', { m: MAT.stone });
      b.slab([[-10, h + 4], [w / 2, h + t - 6], [w + 10, h + 4]], -RD - 8, RD + 10, '#F0DFC4', { m: MAT.plaster });
      pitch(b, -38, h - 10, w / 2 + 1, h + t + 1, 9, '#6F5B9E', MAT.tile);
      pitch(b, w + 38, h - 10, w / 2 - 1, h + t + 1, 9, '#6F5B9E', MAT.tile);
      for (const s of [0, 1]) {
        const l = ([[-38, h - 14], [w / 2, h + t - 4]] as const).map((p): [number, number] => s ? [w - p[0], p[1]] : [p[0], p[1]]);
        pitch(b, ...l[0], ...l[1], 5, '#F6E9D2', 0, 18, 24);
      }
      b.box(-6, h + t + 5, -RD - 20, 0, 0, 0, K);
      b.box(w / 2 - 5, h + t + 2, -RD - 20, 10, 7, RD + 40, '#5A4886');
      b.disc(w / 2, h + t * .42, 2, 20, 4, '#F6E9D2', { n: 28 });
      b.disc(w / 2, h + t * .42, 5, 15.500, 2, '#FFE1A0', { m: 8, n: 28 });
      b.box(w / 2 - 1.500, h + t * .42 - 15, 6, 3, 30, 2, '#F6E9D2');
      b.box(w / 2 - 15, h + t * .42 - 1.500, 6, 30, 3, 2, '#F6E9D2');
      const cx = w - 68;
      b.box(cx, h + t * .12, -RD * .7, 32, t * .62 + 52, 30, '#C4533C', { m: MAT.brick });
      b.box(cx - 4, h + t * .74 + 50, -RD * .7 - 4, 40, 8, 38, '#F6E9D2');
      b.cyl(cx + 16, h + t * .74 + 56, -RD * .7 + 15, 8, 10, '#8E3426');
      smoke(b, cx + 16, h + t * .74 + 68, -RD * .7 + 15);
      vane(b, w / 2, h + t + 8, -20);
      b.box(-12, 0, 3, 4, h, 4, '#5A4886');
      b.box(w + 8, 0, 3, 4, h, 4, '#5A4886');
      lantern(b, -18, 64, 8);
      lantern(b, w + 18, 64, 8);
      if (w > 700) {
        for (let x = w * .22; x < w * .8; x += w * .28) {
          const y = h + t * (x < w / 2 ? x / w * 2 : 2 - x / w * 2) * .55;
          b.box(x - 26, y, -46, 52, 46, 44, '#F0DFC4', { m: MAT.plaster });
          b.box(x - 15, y + 10, -3, 30, 26, 2, '#FFE1A0', { m: 8 });
          pitch(b, x - 34, y + 40, x, y + 70, 6, '#6F5B9E', MAT.tile, -60, 6);
          pitch(b, x + 34, y + 40, x, y + 70, 6, '#6F5B9E', MAT.tile, -60, 6);
        }
      }
    }, front: (b, w, h) => front3(b, w, h, { col: '#E2694F', m: MAT.brick, boxes: 1, shut: '#5A4886' }) },
  log: { pad: [56, 72], build(b, w, h, cells) {
      const K = '#A9683C', t = gab(w) * 1.35;
      wall3(b, cells, { col: K, m: MAT.log, r: 9, edge: '#7A4527' });
      box3(b, w, h, K, MAT.log);
      for (let y = 0; y < h; y += 16) {
        for (const x of [-10, w + 10]) {
          b.disc(x, y + 8, -RD - 20, 8.200, RD + 34, y / 16 % 2 ? '#B9713F' : '#A05F35', { ...LOGM, n: 10 });
        }
      }
      for (let f = 0; f <= h / FLOOR_HEIGHT; f++) {
        b.push().move(0, f * FLOOR_HEIGHT, 6).rz(-Math.PI / 2);
        b.cyl(0, -22, 0, 6.500, w + 44, '#8E5230', { ...LOGM, n: 12 });
        b.pop();
      }
      b.slab([[-8, h + 4], [w / 2, h + t - 10], [w + 8, h + 4]], -RD - 6, RD + 6, '#B9713F', { m: MAT.plank });
      pitch(b, -56, h - 26, w / 2 + 2, h + t + 2, 14, '#5E3E2C', MAT.thatch, -RD - 34, 40);
      pitch(b, w + 56, h - 26, w / 2 - 2, h + t + 2, 14, '#5E3E2C', MAT.thatch, -RD - 34, 40);
      for (const s of [0, 1]) {
        const p = ([[-56, h - 32], [w / 2 + 16, h + t + 12]] as const).map(q => s ? [w - q[0], q[1]] : q);
        b.rod([...p[0], 41], [...p[1], 41], 5, '#8E5230', { ...LOGM, n: 8 });
      }
      b.box(w / 2 - 22, h + t * .3, 2, 44, 40, 4, '#7A4527');
      b.box(w / 2 - 17, h + t * .3 + 5, 5, 34, 30, 1.500, '#FFE1A0', { m: 8 });
      b.box(w / 2 - 1.300, h + t * .3 + 5, 6, 2.600, 30, 1.500, '#7A4527');
      b.box(w / 2 - 17, h + t * .3 + 19, 6, 34, 2.600, 1.500, '#7A4527');
      b.box(w + 16, -2, -RD * .8, 46, h + t * .7, 52, '#9A93A8', { m: MAT.stone });
      b.box(w + 11, h + t * .7 - 4, -RD * .8 - 5, 56, 10, 62, '#7C7590', { m: MAT.stone });
      smoke(b, w + 39, h + t * .7 + 12, -RD * .8 + 26, 1.200);
      for (let r = 0; r < 4; r++) {
        for (let i = 0; i < 6 - r; i++) {
          b.disc(-62 + i * 11 + r * 5.500, 6 + r * 9.500, -30, 5.300, 34, i % 2 ? '#D08A54' : '#B9713F', { ...LOGM, n: 9 });
        }
      }
      lantern(b, -24, h - 46, 30);
      lantern(b, w + 24, h - 46, 30);
    }, front: (b, w, h) => front3(b, w, h, { col: '#A9683C', m: MAT.log, trim: '#7A4527', door: '#C94F38', shut: '#2F7657' }) },
  tree: { open: 1, pad: [96, 96], slot: q => ({ dy: ((q.cx * 7 + q.f * 5) % 5 - 2) * 2.600, rz: ((q.cx * 3 + q.f * 7) % 5 - 2) * .008, s: .93 }), build(b, w, h, cells) {
      const T = this, cx = w / 2, R = w * .17 + 18, q = rng(77);
      b.at(cx, 0, -RD - R * 1.550, (g: Geo) => { g.lathe([[R * 1.9, -14], [R * 1.35, 14], [R * 1.05, 60], [R * .92, h * .5], [R * .86, h], [R * .6, h + 90], [R * .3, h + 170]], b.lo ? 12 : 26, (i: number, j: number) => j % 2 ? '#7A5140' : '#8A5D48', { m: MAT.log }); for (let i = 0; i < 9; i++) {
        const a = i * .7 + .2;
        g.rod([Math.cos(a) * R * .7, 34, Math.sin(a) * R * .7], [Math.cos(a) * R * 2.500, -10, Math.sin(a) * R * 2.200], R * .24, '#7A5140', { ...LOGM, r2: 5, n: 8 });
      } });
      const n = Math.min(9, 3 + Math.round(w / 260));
      for (let i = 0; i < n; i++) {
        const s = i % 2 ? 1 : -1, y = h * (.32 + .7 * i / n), L = w * .4 + 40;
        b.rod([cx, y - 46, -RD - R * .3], [cx + s * L, y + 30, -RD - 10], 13, '#7A5140', { ...LOGM, r2: 5, n: 8 });
        b.rod([cx + s * L * .6, y, -RD - 18], [cx + s * L * 1.050, y + 74, -RD + 4], 7, '#7A5140', { ...LOGM, r2: 3, n: 7 });
      }
      for (const c of cells) {
        const s = T.slot!(c), X = c.x + c.n * COLUMN / 2, Y = c.f * FLOOR_HEIGHT + 56, k = c.n * COLUMN;
        b.at(X, Y + s.dy, 0, (g: Geo) => { g.rz(s.rz); g.scale(s.s); const c1 = ['#C98A55', '#B9713F', '#D79B63'][(c.cx + c.f) % 3]; wall3(b, [{ x: -k / 2, f: 0, n: c.n }].map(z => ({ ...z, cx: 0, f: -.5 })), { col: c1, m: MAT.plank, r: 12, z: 4, edge: tone(c1, .72) }); });
      }
      for (let i = 0; i < Math.min(34, cells.length * 2); i++) {
        const c = cells[i % cells.length], x = c.x + (i % 2 ? 8 : c.n * COLUMN - 8);
        if (i < cells.length && i % 3 === 0) {
          lantern(b, x, c.f * FLOOR_HEIGHT - 16, 18);
        }
      }
      const C = ['#4E9A6A', '#6DB37C', '#3E8560', '#86C48A'], m = b.lo ? 54 : 110, dome = Math.min(250, 90 + w * .18);
      for (let i = 0; i < m; i++) {
        const top = i % 5 < 3, u = q(), a = top ? Math.PI * (.02 + .96 * ((i * .618) % 1)) : 0, x = top ? cx + Math.cos(a) * (w * .5 + 54) * (.55 + .45 * u) : i % 5 === 3 ? -26 - q() * 56 : w + 26 + q() * 56, y = top ? h + 26 + Math.sin(a) * dome * (.35 + .65 * u) : h * (.42 + q() * .66), r = (26 + q() * 20) * (top ? 1 + w * .0006 : .85);
        b.blob(x, y, top ? -RD * .9 + q() * 84 : -RD + q() * 70, r * 1.150, r * .84, r, pickOf(q, C), { ...LEAF, mv: 0, n: 12 });
      }
      b.rod([14, 0, 26], [20, FLOOR_HEIGHT + 4, 10], 2, WOOD);
      b.rod([38, 0, 26], [40, FLOOR_HEIGHT + 4, 10], 2, WOOD);
      for (let i = 1; i < 8; i++) {
        b.rod([14.500 + i * .6, i * 14, 26 - i * 2], [37.500 + i * .3, i * 14, 26 - i * 2], 1.500, WOOD2);
      }
    }, front: (b, w, h) => front3(b, w, h, { col: '#C98A55', m: MAT.plank, round: 1, trim: '#8E5230' }) },
  castle: { pad: [104, 104], build(b, w, h, cells) {
      const K = '#B4AFC4';
      wall3(b, cells, { col: K, m: MAT.stone, r: 20, edge: '#8F89A6' });
      box3(b, w, h, K, MAT.stone, 10, { top: 16 });
      for (let x = -8; x < w - 4; x += 28) {
        b.box(x, h + 14, -9, 17, 17, 14, K, { m: MAT.stone });
      }
      b.box(-12, h + 4, -8, w + 24, 9, 16, '#8F89A6', { m: MAT.stone });
      const tower = (x: number, z: number, r: number, H: number, k: string) => { b.at(x, 0, z, (g: Geo) => { g.lathe([[r * 1.120, -4], [r, 18], [r * .96, H], [r * 1.180, H + 12], [r * 1.180, H + 26], [r * .9, H + 26]], b.lo ? 14 : 28, K, { m: MAT.stone }); for (let i = 0; i < 9; i++) {
        g.push().ry(i * Math.PI * 2 / 9);
        g.box(-6, H + 24, r * 1.180 - 9, 12, 13, 9, K, { m: MAT.stone });
        g.pop();
      } g.lathe([[r * 1.080, H + 30], [r * .52, H + 30 + r * 1.150], [0, H + 30 + r * 2.200]], b.lo ? 12 : 24, k, { m: MAT.tile }); for (let y = 62; y < H - 24; y += FLOOR_HEIGHT) {
        g.box(-8, y, r * .93, 16, 32, 5, '#8F89A6');
        g.disc(0, y + 32, r * .93, 8, 5, '#8F89A6');
        g.box(-5, y + 3, r * .93 + 4, 10, 28, 2, '#FFE1A0', { m: 8 });
        g.disc(0, y + 31, r * .93 + 4, 5, 2, '#FFE1A0', { m: 8 });
      } }); flag(b, x, H + 24 + r * 2.200, z, 52, 26, k, LAMP); };
      tower(-46, -26, 42, h + 44, '#3F5FA8');
      tower(w + 46, -26, 42, h + 44, '#3F5FA8');
      const n = Math.max(1, Math.round(w / 420));
      for (let i = 0; i < n; i++) {
        tower(w * (i + .5) / n, -RD - 60, 48, h + 96 + (i % 2) * 40, '#C4574B');
      }
      for (const x of [-46, w + 46]) {
        for (let i = 0; i < 9; i++) {
          b.blob(x + Math.sin(i * 2.3) * 26, 14 + i * 13, 14 + Math.cos(i * 3) * 5, 13 - i * .8, 11, 6, i % 2 ? '#4E9A6A' : '#3E8560', { ...LEAF, n: 8 });
        }
      }
      lantern(b, -6, 72, 18);
      lantern(b, w + 6, 72, 18);
    }, front: (b, w, h) => front3(b, w, h, { col: '#B4AFC4', m: MAT.stone, trim: '#8F89A6', door: '#8E5230', round: 1 }) },
  burrow: { pad: [140, 140], build(b, w, h, cells) {
      const K = '#9A6A4E', top = (x: number) => { const u = (x - w / 2) / (w / 2 + 160); return Math.max(-6, (h + 64 + w * .03) * Math.pow(Math.max(0, 1 - Math.pow(Math.abs(u), 2.700)), .72) + Math.sin(x * .021) * 7 + Math.sin(x * .053 + 1) * 4); };
      wall3(b, cells, { col: K, m: MAT.earth, r: 36, i: 1, edge: '#D9A871', lip: 12 });
      b.box(-4, -4, -RD - 6, w + 8, h + 6, 6, K, { m: MAT.earth });
      const X0 = -166, X1 = w + 166, st = b.lo ? 30 : 15, cols = [];
      for (let x = X0; x < X1; x += st) {
        cols.push(x);
      }
      cols.push(X1);
      const ins = (x: number) => x > 0 && x < w;
      for (const e of [0, w]) {
        const i = cols.findIndex(x => x > e);
        cols.splice(i, 0, e);
      }
      for (let i = 0; i + 1 < cols.length; i++) {
        const a = cols[i], c = cols[i + 1];
        if (c <= a) {
          continue;
        }
        const y = a >= 0 && c <= w ? h : 0, Y0 = top(a), Y1 = top(c), k = Math.max(1, Math.round((Math.max(Y0, Y1) - y) / 40));
        for (let j = 0; j < k; j++) {
          const f = (Y: number, t: number) => y + (Math.max(y, Y) - y) * t;
          b.quad(b.v(a, f(Y0, j / k), 3, 0, 0, 1, K, MAT.earth), b.v(c, f(Y1, j / k), 3, 0, 0, 1, K, MAT.earth), b.v(c, f(Y1, (j + 1) / k), 3, 0, 0, 1, K, MAT.earth), b.v(a, f(Y0, (j + 1) / k), 3, 0, 0, 1, K, MAT.earth));
        }
      }
      const V = 9, dz = 360, row = [];
      for (let j = 0; j <= V; j++) {
        const v = j / V, z = 9 - v * dz, fall = Math.cos(v * Math.PI / 2) ** .7;
        row.push(cols.map(x => { const y = (top(x) + 5) * fall + (j === 0 ? -3 : 0), e = 6, n: [number, number, number] = [(top(x - e) - top(x + e)) * fall / e / 2, 1, -v * .9 + (j === 0 ? 1.2 : 0)]; return b.v(x, y, z, ...n, blend('#5FA468', '#86C27A', h2(x * .1 | 0, j)), MAT.terrain); }));
      }
      for (let j = 0; j < V; j++) {
        for (let i = 0; i + 1 < cols.length; i++) {
          b.quad(row[j][i], row[j][i + 1], row[j + 1][i + 1], row[j + 1][i]);
        }
      }
      const q = rng(9);
      for (let x = X0 + 20; x < X1 - 20; x += b.lo ? 44 : 17) {
        const y = top(x);
        if (y < 4) {
          continue;
        }
        b.blob(x + q() * 8, y + 3, 6, 12, 6 + q() * 4, 8, pickOf(q, ['#5FA468', '#74B573', '#4E9560']), { ...LEAF, mv: 0, n: 8 });
        if (q() > .72) {
          b.cyl(x, y + 4, -10 - q() * 40, 1, 12 + q() * 8, '#3E8560');
          b.ball(x, y + 20 + q() * 8, -14, 4, pickOf(q, ['#FFCF70', '#E8694F', '#F6E9D2', '#E29A94']));
        }
      }
      for (let i = 0; i < 12; i++) {
        const x = i % 2 ? w + 30 + q() * 120 : -30 - q() * 120, y = top(x) * (.35 + q() * .5);
        b.rod([x, y + 16, 5], [x + (q() - .5) * 30, y - 16 - q() * 14, 7], 2.200, '#6B4636', { r2: .7 });
      }
      for (const [x, s] of [[-108, 1.200], [-86, .7], [w + 88, 1], [w + 116, 1.500]] as const) {
        b.at(x, 0, 46, (g: Geo) => { g.scale(s); g.cyl(0, 0, 0, 5, 16, LIN, { r2: 4 }); g.at(0, 14, 0, (k) => k.lathe([[15, 0], [13, 6], [7, 11], [0, 13]], 16, '#E8694F')); for (let i = 0; i < 5; i++) {
          g.ball(Math.cos(i * 1.3) * 9, 22 - i % 2 * 3, Math.sin(i * 1.3) * 9, 2, '#FFFFFF');
        } });
      }
      const cx = w * .76, cy = top(cx) - 6;
      b.cyl(cx, cy, -40, 11, 50, '#C4533C', { m: MAT.brick });
      b.cyl(cx, cy + 48, -40, 14, 7, '#F6E9D2');
      smoke(b, cx, cy + 60, -40);
      lantern(b, -20, 66, 12);
      lantern(b, w + 20, 66, 12);
    }, front: (b, w, h) => front3(b, w, h, { col: '#9A6A4E', m: MAT.earth, round: 1, trim: '#D9A871', door: '#57AD7F' }) },
  light: { pad: [40, 136], build(b, w, h, cells) {
      const K = '#F1EEE6', t = gab(w) * .72, X = w + 70, H = h + 130, R = 46;
      wall3(b, cells, { col: K, m: MAT.plank, r: 4, edge: '#2F6FA8' });
      box3(b, w, h, K, MAT.plank);
      b.slab([[-10, h + 4], [w / 2, h + t - 4], [w + 10, h + 4]], -RD - 8, RD + 10, K, { m: MAT.plank });
      pitch(b, -34, h - 10, w / 2 + 1, h + t, 8, '#2F6FA8', MAT.tile);
      pitch(b, w + 34, h - 10, w / 2 - 1, h + t, 8, '#2F6FA8', MAT.tile);
      b.disc(w / 2, h + t * .42, 2, 16, 3, '#2F6FA8', { n: 24 });
      b.disc(w / 2, h + t * .42, 4.600, 12.500, 2, '#FFE1A0', { m: 8, n: 24 });
      b.box(-16, -1, -RD - 16, w + 150, 7, RD + 40, '#9A93A8', { m: MAT.stone });
      b.at(X, 0, -34, (g: Geo) => { const n = 8, P = []; for (let i = 0; i <= n * 2; i++) {
        const u = i / (n * 2);
        P.push([R - 14 * u, H * u]);
      } for (let i = 0; i < n; i++) {
        g.lathe(P.slice(i * 2, i * 2 + 3), b.lo ? 14 : 30, i % 2 ? '#D9483B' : K, { m: MAT.plaster });
      } g.cyl(0, H, 0, 46, 7, '#3A3160', { n: 28 }); for (let i = 0; i < 16; i++) {
        const a = i * Math.PI / 8;
        g.rod([Math.cos(a) * 43, H + 6, Math.sin(a) * 43], [Math.cos(a) * 43, H + 22, Math.sin(a) * 43], 1, '#3A3160');
      } g.at(0, H + 22, 0, (k) => k.lathe([[44, 0], [44, 2.500], [42, 2.500], [42, 0]], 28, '#3A3160')); g.cyl(0, H + 7, 0, 20, 36, '#FFE9A8', { ...G1, n: 18 }); for (let i = 0; i < 6; i++) {
        const a = i * Math.PI / 3;
        g.rod([Math.cos(a) * 24, H + 6, Math.sin(a) * 24], [Math.cos(a) * 24, H + 45, Math.sin(a) * 24], 1.600, '#3A3160');
      } g.at(0, H + 44, 0, (k) => k.lathe([[33, 0], [29, 5], [13, 22], [0, 30]], 24, '#D9483B')); g.ball(0, H + 76, 0, 4, LAMP, MET); for (let y = 60; y < H - 30; y += 92) {
        g.box(-8, y, R - 14 * y / H - 3, 16, 24, 6, '#2F6FA8');
        g.box(-5, y + 3, R - 14 * y / H + 2, 10, 18, 2, '#FFE1A0', { m: 8 });
      } });
      b.air.push(X, H + 26, -34, .5, 6, 70, 0, 1);
      b.air.push(X, H + 26, -34, 0, 9, 90, 1500, 1);
      b.cyl(w * .2, h + t * .3, -50, 8, 40, '#D9483B');
      smoke(b, w * .2, h + t * .3 + 44, -50, .8);
      lantern(b, -18, 64, 8);
      for (let i = 0; i < 3; i++) {
        b.at(-34 - i * 4, 16 + i * 22, 10, (g: Geo) => { g.rx(Math.PI / 2); for (let k = 0; k < 12; k++) {
          const a = k * Math.PI / 6, c = (k + 1) * Math.PI / 6;
          g.rod([Math.cos(a) * 10, 0, Math.sin(a) * 10], [Math.cos(c) * 10, 0, Math.sin(c) * 10], 3, k % 3 ? '#FFFFFF' : '#E8694F', { n: 6 });
        } });
      }
    }, front: (b, w, h) => front3(b, w, h, { col: '#F1EEE6', m: MAT.plank, trim: '#2F6FA8', door: '#D9483B', boxes: 1 }) },
  rocket: { pad: [150, 150], build(b, w, h, cells) {
      const K = '#EEF0F6', rx = w / 2 + 30, rz = RD / 2 + 12, N = Math.min(430, 130 + w * .38), R = '#E8593F';
      wall3(b, cells, { col: K, m: MAT.hull, r: 24, z: 4, edge: '#9DA6BF' });
      b.box(-6, -2, -RD - 8, w + 12, h + 4, 8, K, { m: MAT.hull });
      b.box(-4, h - 2, -RD - 8, w + 8, 8, RD + 12, K, { m: MAT.hull });
      b.box(-4, -6, -RD - 8, w + 8, 8, RD + 12, '#9DA6BF', MET);
      for (const s of [-1, 1]) {
        b.at(s < 0 ? 0 : w, 0, -RD / 2 + 2, (g: Geo) => { g.lathe([[1, -4], [1, h + 4]], b.lo ? 10 : 20, K, { m: MAT.hull, sx: 30, sz: rz - 2, a0: s < 0 ? Math.PI / 2 : -Math.PI / 2, a1: s < 0 ? Math.PI * 1.5 : Math.PI / 2 }); });
      }
      b.at(w / 2, h + 2, -RD / 2, (g: Geo) => { const P = []; for (let i = 0; i <= 16; i++) {
        const u = i / 16;
        P.push([Math.pow(1 - u * u, .72), u * N]);
      } const c = 11; g.lathe(P.slice(0, c + 1), b.lo ? 18 : 40, K, { m: MAT.hull, sx: rx, sz: rz }); g.lathe(P.slice(c), b.lo ? 18 : 40, R, { sx: rx, sz: rz }); g.lathe([[1.010, 0], [1.020, 3], [1.020, 14], [1.004, 17]], b.lo ? 18 : 40, R, { sx: rx, sz: rz }); g.disc(0, N * .36, rz * .8, 34, 12, '#9DA6BF', { ...MET, n: 30 }); g.disc(0, N * .36, rz * .8 + 11, 27, 3, '#FFE1A0', { m: 8, n: 30 }); g.cyl(0, N - 4, 0, 1.500, 34, '#9DA6BF', MET); g.ball(0, N + 32, 0, 4, '#FF5A3C', PUL); });
      for (const s of [-1, 1]) {
        const x = s < 0 ? -84 : w + 84;
        b.at(x, 0, -RD / 2, (g: Geo) => { const L = h * .62; g.lathe([[30, 18], [34, 40], [34, L], [27, L + 30], [12, L + 66], [0, L + 76]], b.lo ? 12 : 26, (i: number) => i > 2 ? R : K, { m: MAT.hull }); g.lathe([[16, 18], [25, -6]], 20, '#5C6775', MET); g.lathe([[34.500, L * .5], [34.500, L * .5 + 12]], 24, R); g.box(s < 0 ? 20 : -60, L * .3, -6, 40, 10, 12, '#9DA6BF', MET); g.box(s < 0 ? 20 : -60, L * .75, -6, 40, 10, 12, '#9DA6BF', MET); });
        b.slab([[s < 0 ? -112 : w + 112, 0], [s < 0 ? -168 : w + 168, -4], [s < 0 ? -160 : w + 160, 62], [s < 0 ? -116 : w + 116, 150]], -RD / 2 - 5, 10, R);
      }
      b.at(w * .2, h + N * .5, 0, (g: Geo) => { g.rod([0, 0, -20], [-34, 34, 4], 2, '#9DA6BF', MET); g.push().move(-36, 38, 8).rz(.7).rx(.5); g.lathe([[0, 0], [12, 2], [22, 10]], 22, K); g.cyl(0, 2, 0, 1, 16, '#9DA6BF'); g.pop(); });
      lantern(b, -6, 66, 16, '#8DF0DC');
      lantern(b, w + 6, 66, 16, '#8DF0DC');
    }, front: (b, w, h) => front3(b, w, h, { col: '#EEF0F6', m: MAT.hull, trim: '#9DA6BF', round: 1, door: '#E8593F' }) },
  pagoda: { pad: [92, 92], build(b, w, h, cells) {
      const K = '#A83A34', G = '#2E6E73', eave = (y: number, ex: number, z1: number, t: number) => { for (const s of [-1, 1]) {
        const p: [number, number][] = [], n = 8;
        for (let i = 0; i <= n; i++) {
          const u = i / n;
          p.push([s < 0 ? -ex * u : w + ex * u, y + t - u * t * 1.100 + Math.pow(u, 3) * 26]);
        }
        for (let i = 0; i < n; i++) {
          pitch(b, ...p[i]!, ...p[i + 1]!, 7, G, MAT.tile, -RD - ex * .5, z1);
        }
        b.ball(...p[n]!, z1 - 4, 5, LAMP, MET);
        lantern(b, p[n][0] - s * 4, p[n][1] - 24, z1 - 8, '#FF6A4A', 1.150);
      } };
      wall3(b, cells, { col: K, m: MAT.plank, r: 3, z: 3, edge: '#E4AE45' });
      box3(b, w, h, K, MAT.plank);
      b.box(-26, -2, -RD - 26, w + 52, 9, RD + 58, '#9A93A8', { m: MAT.stone });
      for (let f = 1; f < h / FLOOR_HEIGHT; f++) {
        eave(f * FLOOR_HEIGHT - 6, 64, 30, 12);
        b.at(0, f * FLOOR_HEIGHT, 3, (g: Geo) => { g.rx(-.62); g.box(-6, -4, 0, w + 12, 5, 24, G, { m: MAT.tile }); });
      }
      for (let f = 0; f < h / FLOOR_HEIGHT; f++) {
        for (const x of new Set([0, w, ...cells.filter(c => c.f === f).map(c => c.x)])) {
          b.cyl(x, f * FLOOR_HEIGHT + 4, 7, 4.500, FLOOR_HEIGHT - 6, '#C4473D', { n: 12 });
        }
      }
      eave(h, 86, 46, 16);
      const t = w * .14 + 42;
      b.box(-4, h + 4, -RD - 6, w + 8, 10, RD + 34, G, { m: MAT.tile });
      const P = [];
      for (let i = 0; i <= 8; i++) {
        const u = i / 8;
        P.push([w * .5 * (1 - u * .72) + 20, h + 12 + t * Math.pow(u, 1.700)]);
      }
      for (let i = 0; i < 8; i++) {
        for (const s of [-1, 1]) {
          pitch(b, w / 2 + s * P[i][0], P[i][1], w / 2 + s * P[i + 1][0], P[i + 1][1], 8, G, MAT.tile, -RD - 20, 34);
        }
      }
      const pts = [...P.map(p => [w / 2 + p[0] - 8, p[1] - 2]), ...P.slice().reverse().map(p => [w / 2 - p[0] + 8, p[1] - 2])];
      b.slab(pts, -RD - 10, RD + 36, '#F0DFC4', { m: MAT.plaster });
      const T = P[8];
      b.box(w / 2 - T[0] - 8, T[1] + 2, -RD - 20, T[0] * 2 + 16, 9, RD + 54, '#E4AE45', MET);
      b.disc(w / 2, h + 12 + t * .36, 25, 17, 4, '#E4AE45', { n: 26 });
      b.disc(w / 2, h + 12 + t * .36, 28, 13, 2, '#FFE1A0', { m: 8, n: 26 });
      b.at(w / 2, T[1] + 8, -RD / 2, (g: Geo) => { g.cyl(0, 0, 0, 11, 8, '#E4AE45', MET); for (let i = 0; i < 5; i++) {
        g.cyl(0, 12 + i * 9, 0, 10 - i * 1.500, 3, '#E4AE45', MET);
      } g.cyl(0, 6, 0, 2, 58, '#E4AE45', MET); g.ball(0, 66, 0, 4.500, LAMP, MET); });
    }, front: (b, w, h) => front3(b, w, h, { col: '#A83A34', m: MAT.plank, trim: '#E4AE45', door: '#2E6E73' }) },
};

/* Two shapes that are not houses: a workshop that lends its power, and a door that opens a house somewhere else. */
export const SHAPES3: Record<'shop' | 'door', (b: Geo) => void> = {
  shop(b) {
    const w = 300, h = 136, K = '#4A6C98';
    wall3(b, [], { col: K });
    b.box(-10, 0, -RD - 10, 10, h, RD + 13, K, { m: MAT.plank });
    b.box(w, 0, -RD - 10, 10, h, RD + 13, K, { m: MAT.plank });
    b.box(0, 0, -RD - 10, w, h, 8, '#3E5E86', { m: MAT.plank });
    b.box(0, -3, -RD, w, 6, RD + 4, WOOD2, { m: MAT.boards });
    for (let i = 0; i < 4; i++) {
      b.slab([[i * 76 - 6, h], [i * 76 + 70, h], [i * 76 + 70, h + 38], [i * 76 - 6, h + 4]], -RD - 12, RD + 20, '#E8694F', { m: MAT.tile });
    }
    b.at(63, 3, -46, (g: Geo) => { g.cyl(0, 0, 0, 42, 74, '#6A5FA6', { ...MET, n: 26 }); g.at(0, 74, 0, (k) => k.lathe([[42, 0], [30, 12], [0, 17]], 26, '#6A5FA6', MET)); g.disc(0, 34, 40, 24, 5, INK, { n: 24 }); g.disc(0, 34, 44, 18, 2, '#FFB347', { m: MAT.fire, n: 24 }); for (let i = 0; i < 3; i++) {
      g.box(-15, 26 + i * 8, 46, 30, 2.400, 2, INK);
    } g.cyl(0, 84, 0, 8, 70, INK); });
    [0, 1, 2].forEach(i => { b.box(194, 3 + i * 32, -60, 90, 28, 40, INK, { r: 2 }); for (let j = 0; j < 4; j++) {
      b.box(202 + j * 19, 13 + i * 32, -20.500, 12, 8, 1.500, (i + j) % 3 ? MINT : LAMP, PUL);
    } });
    b.at(150, 74, -30, (g: Geo) => { for (let i = 0; i < 8; i++) {
      g.push().rz(i * Math.PI / 4);
      g.box(-5, 18, 0, 10, 10, 8, '#FFCF70', MET);
      g.pop();
    } g.disc(0, 0, 0, 21, 8, '#FFCF70', { ...MET, n: 22 }); g.disc(0, 0, 1, 7, 9, '#314B6D'); });
    b.at(150, 0, -14, (g: Geo) => robot(g, '#FFCF70', 'wave', 1.150));
    smoke(b, 63, 160, -46);
    b.air.push(63, 38, 4, .5, 6, 60, 0, 1);
    lantern(b, -18, 66, 8);
    lantern(b, w + 18, 66, 8);
  },
  door(b) { b.box(192, 0, -14, 14, 176, 22, '#F6E9D2'); b.box(294, 0, -14, 14, 176, 22, '#F6E9D2'); b.box(186, 170, -14, 128, 14, 24, '#F6E9D2'); b.box(206, 2, -13, 88, 168, 2, '#FFE7A8', { m: 8, r: 0 }); b.box(180, -3, -16, 140, 7, 34, WOOD2); b.push().move(294, 4, 6).ry(1.150); b.box(0, 0, 0, 86, 164, 6, '#2F8288', { r: 1.500 }); b.box(14, 92, 5.500, 58, 56, 1.500, '#BFE4EA', GLS); b.box(14, 16, 5.500, 58, 60, 1.500, '#23686F'); b.ball(76, 78, 9, 4, LAMP, MET); b.pop(); b.at(240, 3, 12, (g: Geo) => robot(g, '#6FB7D6', 'wave', 1.200)); b.air.push(250, 80, 6, .5, 6, 130, 0, 1); for (const x of [168, 332]) {
    b.at(x, 0, 6, (g: Geo) => fern(g, 0, 0, 1.300, '#E8694F'));
  } },
};

