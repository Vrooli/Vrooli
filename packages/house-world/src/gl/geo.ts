/**
 * Everything in the scene is built from a few solid shapes. Geo collects them into one block of
 * memory for the graphics chip. One corner is 28 bytes: place (3 floats), direction, colour,
 * what it is made of, and which room it belongs to.
 */
import { rgb, type Vec3 } from '../color.js';

/** What a surface is made of. The numbers are read by the shader. 20 to 26 are wall papers. */
export const MAT = {
  matte: 0, glow: 1, screen: 2, pulse: 3, glass: 4, metal: 5, flow: 6, fire: 7,
  brick: 10, plank: 11, stone: 12, tile: 13, log: 14, plaster: 15, hull: 16, earth: 17, rock: 18, thatch: 19,
  paper: 20, boards: 30, terrain: 31, leaf: 32, icon: 40, beam: 41,
} as const;

/** How a corner moves. */
export const MOVE = { bob: 1, wind: 2, left: 3, right: 4, flag: 5, sway: 6, spin: 7, roll: 8, swim: 9, fly: 10 } as const;

/** A finished block: corners, triangles. */
export interface Block {
  v: Uint8Array;
  i: Uint32Array;
  nv: number;
  ni: number;
}

export interface Look {
  /** Material. */
  m?: number;
  /** Movement. */
  mv?: number;
  /** Radius of softened edges (box). */
  r?: number;
  /** Radius at the far end (cylinder, rod). */
  r2?: number;
  /** Sides. */
  n?: number;
  sx?: number;
  sz?: number;
  a0?: number;
  a1?: number;
  /** 1 is a ball, 0.4 almost a box. */
  e?: number;
  /** Casts no soft shadow on its neighbours. */
  free?: number;
  side?: string;
  ms?: number;
}

/** One colour, or one for each step round and along. */
export type Paint = string | ((i: number, j: number) => string);
export type Point = [number, number, number];
/** x, y, z, then the far corner. */
type Solid = [number, number, number, number, number, number];
type Transform = number[];

const signed = (v: number): number => (v > 127 ? v - 256 : v);

export class Geo {
  private b: ArrayBuffer;
  private f: Float32Array;
  private u: Uint32Array;
  private x: Uint32Array;
  nv = 0;
  ni = 0;
  private t: Transform = [1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0];
  private st: Transform[] = [];
  /** 1: fewer corners. */
  lo = 0;
  /** Room number written into each corner. */
  room = 0;
  solids: Solid[] = [];
  /** 1: remember shapes, so that {@link Geo.settle} can darken the corners near them. */
  keep = 0;
  private par = 0;
  /** Small things in the air that belong to this block: eight numbers each. */
  air: number[] = [];

  constructor(n = 4096) {
    this.b = new ArrayBuffer(n * 28);
    this.f = new Float32Array(this.b);
    this.u = new Uint32Array(this.b);
    this.x = new Uint32Array(n * 2);
  }

  v(x: number, y: number, z: number, a: number, b: number, c: number, col: string, mat: number, mv = 0, ao = 255): number {
    if ((this.nv + 1) * 28 > this.b.byteLength) {
      const n = new ArrayBuffer(this.b.byteLength * 2);
      new Uint8Array(n).set(new Uint8Array(this.b));
      this.b = n;
      this.f = new Float32Array(n);
      this.u = new Uint32Array(n);
    }
    const t = this.t as [number, number, number, number, number, number, number, number, number, number, number, number];
    const o = this.nv * 7;
    const f = this.f;
    const u = this.u;
    f[o] = t[0] * x + t[1] * y + t[2] * z + t[3];
    f[o + 1] = t[4] * x + t[5] * y + t[6] * z + t[7];
    f[o + 2] = t[8] * x + t[9] * y + t[10] * z + t[11];
    const p = t[0] * a + t[1] * b + t[2] * c;
    const q = t[4] * a + t[5] * b + t[6] * c;
    const r = t[8] * a + t[9] * b + t[10] * c;
    const l = 127 / (Math.hypot(p, q, r) || 1);
    u[o + 3] = ((p * l) & 255) | (((q * l) & 255) << 8) | (((r * l) & 255) << 16);
    u[o + 4] = rgb(col);
    u[o + 5] = mat | (ao << 8) | (mv << 16) | (this.par << 24);
    u[o + 6] = this.room;
    return this.nv++;
  }

  tri(a: number, b: number, c: number): void {
    if (this.ni + 3 > this.x.length) {
      const n = new Uint32Array(this.x.length * 2);
      n.set(this.x);
      this.x = n;
    }
    const x = this.x;
    x[this.ni++] = a;
    x[this.ni++] = b;
    x[this.ni++] = c;
  }

  quad(a: number, b: number, c: number, d: number): void {
    this.tri(a, b, c);
    this.tri(a, c, d);
  }

  push(): this {
    this.st.push(this.t);
    return this;
  }

  pop(): this {
    this.t = this.st.pop()!;
    return this;
  }

  mul(m: number[]): this {
    const a = this.t;
    const r: number[] = [];
    for (let i = 0; i < 3; i++)
      for (let j = 0; j < 4; j++) r.push(a[i * 4]! * m[j]! + a[i * 4 + 1]! * m[4 + j]! + a[i * 4 + 2]! * m[8 + j]! + (j === 3 ? a[i * 4 + 3]! : 0));
    this.t = r;
    return this;
  }

  move(x: number, y: number, z: number): this {
    return this.mul([1, 0, 0, x, 0, 1, 0, y, 0, 0, 1, z]);
  }

  scale(x: number, y = x, z = x): this {
    return this.mul([x, 0, 0, 0, 0, y, 0, 0, 0, 0, z, 0]);
  }

  rx(a: number): this {
    const c = Math.cos(a);
    const s = Math.sin(a);
    return this.mul([1, 0, 0, 0, 0, c, -s, 0, 0, s, c, 0]);
  }

  ry(a: number): this {
    const c = Math.cos(a);
    const s = Math.sin(a);
    return this.mul([c, 0, s, 0, 0, 1, 0, 0, -s, 0, c, 0]);
  }

  rz(a: number): this {
    const c = Math.cos(a);
    const s = Math.sin(a);
    return this.mul([c, -s, 0, 0, s, c, 0, 0, 0, 0, 1, 0]);
  }

  /** Draw with the origin moved. */
  at(x: number, y: number, z: number, draw: (g: Geo) => void): this {
    this.push().move(x, y, z);
    draw(this);
    return this.pop();
  }

  /** A box with softened edges: 24 corners. The light runs round the edge, which is what makes it look made by hand. */
  box(x: number, y: number, z: number, w: number, h: number, d: number, col: string, o: Look = {}): this {
    const hx = w / 2;
    const hy = h / 2;
    const hz = d / 2;
    const cx = x + hx;
    const cy = y + hy;
    const cz = z + hz;
    const m = o.m || 0;
    const mv = o.mv || 0;
    const r = Math.min(o.r ?? 1.1, hx * 0.6, hy * 0.6, hz * 0.6);
    if (this.keep) this.solids.push([x, y, z, x + w, y + h, z + d]);
    if (this.lo || r < 0.15) {
      const sides: [number, number][] = [[0, 1], [0, -1], [1, 1], [1, -1], [2, 1], [2, -1]];
      const half = [hx, hy, hz];
      for (const [axis, s] of sides) {
        const n: Point = [0, 0, 0];
        n[axis] = s;
        const i = (axis + 1) % 3;
        const j = (axis + 2) % 3;
        const k = ([[-1, -1], [1, -1], [1, 1], [-1, 1]] as const).map(([p, q]) => {
          const c = [0, 0, 0];
          c[axis] = s * half[axis]!;
          c[i] = p * half[i]!;
          c[j] = q * half[j]!;
          return this.v(cx + c[0]!, cy + c[1]!, cz + c[2]!, n[0], n[1], n[2], col, m, mv);
        });
        this.quad(k[0]!, k[1]!, k[2]!, k[3]!);
      }
      return this;
    }
    const V: number[][] = [];
    for (const sx of [-1, 1])
      for (const sy of [-1, 1])
        for (const sz of [-1, 1])
          V.push([
            this.v(cx + sx * hx, cy + sy * (hy - r), cz + sz * (hz - r), sx, 0, 0, col, m, mv),
            this.v(cx + sx * (hx - r), cy + sy * hy, cz + sz * (hz - r), 0, sy, 0, col, m, mv),
            this.v(cx + sx * (hx - r), cy + sy * (hy - r), cz + sz * hz, 0, 0, sz, col, m, mv),
          ]);
    const face = (k: number, a: number, b: number, c: number, e: number) => this.quad(V[a]![k]!, V[b]![k]!, V[c]![k]!, V[e]![k]!);
    face(0, 0, 1, 3, 2);
    face(0, 4, 5, 7, 6);
    face(1, 0, 1, 5, 4);
    face(1, 2, 3, 7, 6);
    face(2, 0, 2, 6, 4);
    face(2, 1, 3, 7, 5);
    const edges: [number, number, number, number][] = [
      [0, 1, 0, 1], [2, 3, 0, 1], [4, 5, 0, 1], [6, 7, 0, 1], [0, 2, 0, 2], [1, 3, 0, 2],
      [4, 6, 0, 2], [5, 7, 0, 2], [0, 4, 1, 2], [1, 5, 1, 2], [2, 6, 1, 2], [3, 7, 1, 2],
    ];
    for (const [a, b, p, q] of edges) this.quad(V[a]![p]!, V[b]![p]!, V[b]![q]!, V[a]![q]!);
    for (const c of V) this.tri(c[0]!, c[1]!, c[2]!);
    return this;
  }

  /** Turn an outline round an upright line. Outline: pairs of [distance out, height]. */
  lathe(P: number[][], n: number, col: Paint, o: Look = {}): this {
    n = this.lo ? Math.max(5, Math.ceil(n * 0.6)) : n;
    const m = o.m || 0;
    const mv = o.mv || 0;
    const sx = o.sx || 1;
    const sz = o.sz || 1;
    const R: number[][] = [];
    const a0 = o.a0 || 0;
    const a1 = o.a1 || Math.PI * 2;
    for (let i = 0; i < P.length; i++) {
      const a = P[Math.max(0, i - 1)]!;
      const b = P[Math.min(P.length - 1, i + 1)]!;
      let nr = b[1]! - a[1]!;
      let ny = a[0]! - b[0]!;
      const l = Math.hypot(nr, ny) || 1;
      nr /= l;
      ny /= l;
      const k: number[] = [];
      for (let j = 0; j <= n; j++) {
        const q = a0 + ((a1 - a0) * j) / n;
        const c = Math.cos(q);
        const s = Math.sin(q);
        k.push(this.v(P[i]![0]! * c * sx, P[i]![1]!, P[i]![0]! * s * sz, (nr * c) / sx, ny, (nr * s) / sz, typeof col === 'function' ? col(i, j) : col, m, mv));
      }
      R.push(k);
    }
    for (let i = 0; i + 1 < P.length; i++) {
      if (P[i]![2]) continue;
      for (let j = 0; j < n; j++) this.quad(R[i]![j]!, R[i]![j + 1]!, R[i + 1]![j + 1]!, R[i + 1]![j]!);
    }
    return this;
  }

  cyl(x: number, y: number, z: number, r: number, h: number, col: Paint, o: Look = {}): this {
    const r2 = o.r2 ?? r;
    const n = o.n || (r < 3 ? 8 : r < 9 ? 12 : 18);
    const e = Math.min(0.9, r * 0.25, h * 0.25);
    if (this.keep) this.solids.push([x - r, y, z - r, x + r, y + h, z + r]);
    const outline = r < 1.4 ? [[r, 0], [r2, h]] : [[0, 0], [Math.max(0, r - e), 0], [r, e], [r2, h - e], [Math.max(0, r2 - e), h], [0, h]];
    return this.at(x, y, z, (g) => g.lathe(outline, n, col, o));
  }

  disc(x: number, y: number, z: number, r: number, t: number, col: Paint, o: Look = {}): this {
    return this.at(x, y, z, (g) => {
      g.rx(Math.PI / 2);
      g.cyl(0, 0, 0, r, t, col, o);
    });
  }

  rod(a: number[], b: number[], r: number, col: Paint, o: Look = {}): this {
    const d = [b[0]! - a[0]!, b[1]! - a[1]!, b[2]! - a[2]!] as const;
    const l = Math.hypot(...d);
    return this.at(a[0]!, a[1]!, a[2]!, (g) => {
      g.ry(Math.atan2(d[0], d[2]));
      g.rx(Math.acos(Math.max(-1, Math.min(1, d[1] / l))));
      g.lathe([[r, 0], [o.r2 ?? r, l]], o.n || 6, col, o);
    });
  }

  /** From a ball to a soft cube: e=1 is round, e=.4 is almost a box. */
  blob(x: number, y: number, z: number, rx: number, ry: number, rz: number, col: string, o: Look = {}): this {
    const e = o.e || 1;
    const U = this.lo ? 8 : o.n || 14;
    const V = this.lo ? 5 : Math.ceil((o.n || 14) * 0.6);
    const m = o.m || 0;
    const mv = o.mv || 0;
    const P = (s: number, k: number) => Math.sign(s) * Math.abs(s) ** k;
    const R: number[][] = [];
    if (this.keep && !o.free) this.solids.push([x - rx, y - ry, z - rz, x + rx, y + ry, z + rz]);
    for (let i = 0; i <= V; i++) {
      const p = -Math.PI / 2 + (Math.PI * i) / V;
      const cp = Math.cos(p);
      const sp = Math.sin(p);
      const k: number[] = [];
      for (let j = 0; j <= U; j++) {
        const q = (2 * Math.PI * j) / U;
        const c = Math.cos(q);
        const s = Math.sin(q);
        k.push(this.v(x + rx * P(cp, e) * P(c, e), y + ry * P(sp, e), z + rz * P(cp, e) * P(s, e), (P(cp, 2 - e) * P(c, 2 - e)) / rx, P(sp, 2 - e) / ry, (P(cp, 2 - e) * P(s, 2 - e)) / rz, col, m, mv));
      }
      R.push(k);
    }
    for (let i = 0; i < V; i++)
      for (let j = 0; j < U; j++) this.quad(R[i]![j]!, R[i]![j + 1]!, R[i + 1]![j + 1]!, R[i + 1]![j]!);
    return this;
  }

  ball(x: number, y: number, z: number, r: number, col: string, o?: Look): this {
    return this.blob(x, y, z, r, r, r, col, o);
  }

  /** A flat outline (seen from the front) given thickness. */
  slab(pts: number[][], z: number, d: number, col: string, o: Look = {}): this {
    const m = o.m || 0;
    const mv = o.mv || 0;
    const n = pts.length;
    const mx = pts.reduce((a, p) => a + p[0]!, 0) / n;
    const my = pts.reduce((a, p) => a + p[1]!, 0) / n;
    const side = o.side || col;
    const ms = o.ms ?? m;
    for (const [zz, s] of [[z + d, 1], [z, -1]] as const) {
      const c = this.v(mx, my, zz, 0, 0, s, col, m, mv);
      const k = pts.map((p) => this.v(p[0]!, p[1]!, zz, 0, 0, s, col, m, mv));
      for (let i = 0; i < n; i++) this.tri(c, k[i]!, k[(i + 1) % n]!);
    }
    for (let i = 0; i < n; i++) {
      const a = pts[i]!;
      const b = pts[(i + 1) % n]!;
      const l = Math.hypot(b[0]! - a[0]!, b[1]! - a[1]!) || 1;
      let p = (b[1]! - a[1]!) / l;
      let q = (a[0]! - b[0]!) / l;
      if (p * ((a[0]! + b[0]!) / 2 - mx) + q * ((a[1]! + b[1]!) / 2 - my) < 0) {
        p = -p;
        q = -q;
      }
      this.quad(
        this.v(a[0]!, a[1]!, z, p, q, 0, side, ms, mv),
        this.v(b[0]!, b[1]!, z, p, q, 0, side, ms, mv),
        this.v(b[0]!, b[1]!, z + d, p, q, 0, side, ms, mv),
        this.v(a[0]!, a[1]!, z + d, p, q, 0, side, ms, mv),
      );
    }
    return this;
  }

  /** A flat sheet cut into squares, so soft shadows have corners to live on. */
  sheet(o: number[], ax: number[], ay: number[], nx: number, ny: number, n: number[], col: string | ((u: number, v: number) => string), m = 0, mv = 0, par?: (u: number, v: number) => number): this {
    const k: number[] = [];
    for (let j = 0; j <= ny; j++)
      for (let i = 0; i <= nx; i++) {
        const u = i / nx;
        const v = j / ny;
        if (par) this.par = par(u, v);
        k.push(this.v(o[0]! + ax[0]! * u + ay[0]! * v, o[1]! + ax[1]! * u + ay[1]! * v, o[2]! + ax[2]! * u + ay[2]! * v, n[0]!, n[1]!, n[2]!, typeof col === 'function' ? col(u, v) : col, m, mv));
      }
    for (let j = 0; j < ny; j++)
      for (let i = 0; i < nx; i++) {
        const a = j * (nx + 1) + i;
        this.quad(k[a]!, k[a + 1]!, k[a + nx + 2]!, k[a + nx + 1]!);
      }
    this.par = 0;
    return this;
  }

  /** Which step of a flowing pipe the next shapes are. */
  flow(step: number): void {
    this.par = step;
  }

  /** Darken corners that sit close to other things. Done once, when a thing is built. */
  settle(from = 0, far = 13, most = 0.62): this {
    const S = this.solids;
    const f = this.f;
    const u = this.u;
    for (let i = from; i < this.nv; i++) {
      const o = i * 7;
      const nn = u[o + 3]!;
      const nx = signed(nn & 255) / 127;
      const ny = signed((nn >> 8) & 255) / 127;
      const nz = signed((nn >> 16) & 255) / 127;
      const x = f[o]! + nx * far * 0.55;
      const y = f[o + 1]! + ny * far * 0.55;
      const z = f[o + 2]! + nz * far * 0.55;
      let k = 0;
      for (const s of S) {
        const a = Math.max(s[0] - x, 0, x - s[3]);
        const b = Math.max(s[1] - y, 0, y - s[4]);
        const c = Math.max(s[2] - z, 0, z - s[5]);
        const d = a * a + b * b + c * c;
        if (d < far * far * 0.5) {
          k += 1 - Math.sqrt(d) / (far * 0.71);
          if (k > 1.6) break;
        }
      }
      const ao = Math.round(255 * (1 - most * Math.min(1, k * 0.62)));
      u[o + 5] = (u[o + 5]! & ~0xff00) | (ao << 8);
    }
    return this;
  }

  done(): Block {
    return { v: new Uint8Array(this.b, 0, this.nv * 28).slice(), i: this.x.slice(0, this.ni), nv: this.nv, ni: this.ni };
  }
}

export interface Placed {
  g: Block;
  x?: number;
  y?: number;
  z?: number;
  room?: number;
}

/** Put several finished blocks into one, each moved to its place and marked with its room number. */
export function join(list: Placed[]): Block {
  let nv = 0;
  let ni = 0;
  for (const q of list) {
    nv += q.g.nv;
    ni += q.g.ni;
  }
  const b = new ArrayBuffer(Math.max(1, nv) * 28);
  const f = new Float32Array(b);
  const u = new Uint32Array(b);
  const x = new Uint32Array(ni);
  let o = 0;
  let k = 0;
  for (const { g, x: X = 0, y: Y = 0, z: Z = 0, room } of list) {
    new Uint8Array(b, o * 28, g.nv * 28).set(g.v);
    for (let i = o; i < o + g.nv; i++) {
      f[i * 7] = f[i * 7]! + X;
      f[i * 7 + 1] = f[i * 7 + 1]! + Y;
      f[i * 7 + 2] = f[i * 7 + 2]! + Z;
      if (room !== undefined) u[i * 7 + 6] = room;
    }
    for (let i = 0; i < g.ni; i++) x[k + i] = g.i[i]! + o;
    o += g.nv;
    k += g.ni;
  }
  return { v: new Uint8Array(b), i: x, nv, ni };
}

export type { Vec3 };
