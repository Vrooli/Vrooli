/** Deterministic chance: the same input gives the same answer on every computer. */

export type Rng = () => number;

export const hash = (text: string): number => {
  let h = 2166136261;
  for (const ch of text) {
    h ^= ch.charCodeAt(0);
    h = Math.imul(h, 16777619);
  }
  h ^= h >>> 13;
  h = Math.imul(h, 1540483477);
  return (h ^ (h >>> 15)) >>> 0;
};

export const rng = (seed: number): Rng => {
  let n = seed >>> 0 || 1;
  return () => {
    n = (n + 0x6d2b79f5) >>> 0;
    let t = Math.imul(n ^ (n >>> 15), 1 | n);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
};

export const pickOf = <T>(q: Rng, from: readonly T[]): T => from[Math.floor(q() * from.length)]!;

/** A shuffled copy. */
export const mix = <T>(q: Rng, from: readonly T[]): T[] => {
  const a = [...from];
  for (let i = a.length - 1; i > 0; i--) {
    const j = Math.floor(q() * (i + 1));
    [a[i], a[j]] = [a[j]!, a[i]!];
  }
  return a;
};

/** Smooth random hills, the same on every computer. */
export const h2 = (x: number, y: number): number => {
  let h = (Math.imul(x | 0, 374761393) + Math.imul(y | 0, 668265263)) | 0;
  h = Math.imul(h ^ (h >>> 13), 1274126177);
  return ((h ^ (h >>> 16)) >>> 0) / 4294967296;
};

export const noise = (x: number, y: number): number => {
  const i = Math.floor(x);
  const j = Math.floor(y);
  const a = x - i;
  const b = y - j;
  const u = a * a * (3 - 2 * a);
  const v = b * b * (3 - 2 * b);
  return (h2(i, j) * (1 - u) + h2(i + 1, j) * u) * (1 - v) + (h2(i, j + 1) * (1 - u) + h2(i + 1, j + 1) * u) * v;
};

export const fbm = (x: number, y: number, octaves = 4): number => {
  let s = 0;
  let a = 0.5;
  for (let i = 0; i < octaves; i++) {
    s += a * noise(x, y);
    x = x * 2.03 + 17.1;
    y = y * 2.03 + 9.2;
    a *= 0.5;
  }
  return s;
};

/** 0 below `a`, 1 above `b`, smooth between. */
export const step = (a: number, b: number, x: number): number => {
  const t = Math.max(0, Math.min(1, (x - a) / (b - a)));
  return t * t * (3 - 2 * t);
};
