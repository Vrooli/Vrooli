/** What the live picture and the small ones share: the camera, the light of an hour, stand-in openings. */
import type { Cell } from '../art/houses.js';
import { PLACES, type Sky } from '../art/places.js';
import { M4, type Mat4 } from '../gl/matrix.js';
import { COLUMN } from '../layout.js';

/** How much each hour counts as night. */
export const NIGHTNESS = { night: 1, dusk: 0.55, day: 0 } as const;
const FOV = (22 * Math.PI) / 180;
export interface Cam {
  x: number;
  /** Up is positive here. */
  y: number;
  s: number;
  sx: number;
  sy: number;
}

export interface View3 {
  D: number;
  eye: [number, number, number];
  near: number;
  far: number;
  rt: [number, number, number];
  up: [number, number, number];
  vp: Mat4;
}

export function viewOf(c: Cam, width: number, height: number, yaw: number, pitch: number, fov = FOV): View3 {
  const D = height / 2 / c.s / Math.tan(fov / 2);
  const flat = Math.cos(pitch);
  const eye: [number, number, number] = [c.x + D * Math.sin(yaw) * flat, c.y + D * Math.sin(pitch), D * Math.cos(yaw) * flat];
  const l = M4.look(eye, [c.x, c.y, 0]);
  const near = Math.max(8, D - 1900 / Math.min(1, Math.max(0.3, c.s)));
  const far = D + 15000;
  return { D, eye, near, far, rt: [l[0]!, l[4]!, l[8]!], up: [l[1]!, l[5]!, l[9]!], vp: M4.mul(M4.persp(fov, width / height, near, far, c.sx, c.sy), l) };
}

/** The light of a place at one hour, as numbers that can be faded into another. */
export type Env = Record<keyof Sky | 'look' | 'night' | 'under' | 'blur', number[]>;

export const envOf = (place: keyof typeof PLACES, light: 'night' | 'dusk' | 'day'): Env => {
  const p = PLACES[place] ?? PLACES.hills;
  return {
    ...p[light],
    look: p.look ?? [0, 0, 0],
    night: [place === 'moon' ? 0.9 : NIGHTNESS[light]],
    under: [p.under ?? 0],
    blur: [p.blur ?? 0.62],
  };
};

/** Stand-in openings for a house seen from far off. */
export const evenCells = (width: number, floors: number, across: number): Cell[] =>
  Array.from({ length: floors }, (_, f) => Array.from({ length: Math.max(1, Math.round(width / COLUMN / across)) }, (_, j) => ({ x: j * across * COLUMN, cx: j * across, f, n: across }))).flat();
