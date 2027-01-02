/** Which part of the house a view looks at, and where on the canvas it goes. Shared by both ways of drawing. */
import { FLOOR_HEIGHT } from '../layout.js';
import type { Inset, View } from '../types.js';
import { ANNEX, MANY, type Model } from './model.js';
import { reach, type Isle } from './isles.js';

/** Left, top, right, bottom: house units for a subject, pixels for a frame. y points down in both. */
export type Rect = [number, number, number, number];

export interface Framing {
  /** Pixels per house unit. */
  s: number;
  /** The house point that lands on (px, py). */
  x: number;
  y: number;
  px: number;
  py: number;
}

export const isNarrow = (width: number): boolean => width < 700;

/** On a phone the screen's card has round corners and the picture runs on behind them: this much of
 * what `panel.bottom` calls free is not. */
const CORNER = 24;
/** A phone with no card: the screen's words stand in the sky, over the upper half unless it says where
 * they end. The house, the moon and the stars stay under them. */
export const skyWords = (width: number, height: number, panel: Inset): number | undefined =>
  isNarrow(width) && !panel.bottom && !panel.left ? (panel.top ?? height * 0.5) : undefined;

/** The lowest pixel a name may reach. */
export const clearBottom = (width: number, height: number, panel: Inset): number =>
  height - (panel.bottom > 0 ? panel.bottom + (isNarrow(width) ? CORNER : 0) : 6);

/** How many rows the names in the cellar are dealt into: more when there is less room side by side. */
export const nameRows = (count: number, narrow: boolean): number => (count > 7 ? (narrow ? 3 : 2) : narrow ? 2 : 1);

/** The part of the canvas the screen's panels leave free. `names` is how many stand in the cellar. */
export function frameRect(width: number, height: number, panel: Inset, view: View, names = 0): Rect {
  const narrow = isNarrow(width);
  const left = panel.left > 0 ? panel.left + 30 : narrow ? 10 : 24;
  const right = width - (narrow ? 10 : 24);
  const words = skyWords(width, height, panel) ?? panel.top;
  // On the street a name stands above each house, clear of the menu.
  const top = view.at === 'street' ? (narrow ? 130 : 140) : words !== undefined ? words + 6 : 74;
  let bottom = height - (panel.bottom || 10);
  // A phone hangs the cellar's names under the picture, so room is kept for them in pixels.
  if (narrow && view.at === 'cellar' && !view.whole) bottom = clearBottom(width, height, panel) - nameRows(names, true) * 23 - 8;
  // On short screens use less sky. Never extend the ground below a card or invert the frame.
  bottom = Math.max(1, bottom);
  const sky = words === undefined ? Math.max(top / 2, bottom - 150) : top;
  return [left, Math.min(top, sky, bottom - 1), Math.max(left + 1, right), bottom];
}

/** A little ground in front, for grass, water and the light that falls out of the windows. */
const low = (canvasWidth: number): number => (isNarrow(canvasWidth) ? 54 : 96);

const facade = (m: Model, canvasWidth: number): Rect => {
  const [pl, roofRight] = m.pad;
  const pr = m.spec.annex ? Math.max(roofRight, ANNEX.gap + ANNEX.width + ANNEX.overhang) : roofRight;
  const L = low(canvasWidth);
  switch (m.spec.shape) {
    case 'cabin':
      return [-Math.max(120, pl + 50), -FLOOR_HEIGHT - m.roof - 30, m.width + Math.max(120, pr + 50), L];
    case 'shop':
      return [-90, -300, 390, L];
    case 'door':
      return [90, -250, 400, L];
    default:
      return [-pl - 30, -m.height - m.roof - 20, m.width + pr + 30, L];
  }
};

// The room being considered can float above any kind of home, including a
// one-room cabin. Its bounds come from the same model as both renderers.
const front = (m: Model, canvasWidth: number): Rect => {
  const box = facade(m, canvasWidth);
  const p = m.preview;
  if (!m.over || !p) return box;
  return [Math.min(box[0], p.x - 30), Math.min(box[1], p.y - 38), Math.max(box[2], p.x + p.w + 30), box[3]];
};

const cellarBox = (m: Model, canvasWidth: number): Rect => [
  -34,
  -FLOOR_HEIGHT * (isNarrow(canvasWidth) ? 1.25 : 2.25),
  Math.min(m.width, 760) + 34,
  isNarrow(canvasWidth) ? 118 : 156,
];

export function streetBox(m: Model, isles: readonly Isle[]): Rect {
  const home = reach(m.spec.world.house, m.width);
  const centre = m.width / 2;
  const box: Rect = [centre - home, -(m.height + m.roof + 20), centre + home, home * 0.62];
  for (const q of isles) {
    const r = q.reach * q.scale;
    box[0] = Math.min(box[0], q.x - r);
    box[2] = Math.max(box[2], q.x + r);
    box[1] = Math.min(box[1], -(q.y + q.rise * q.scale + 30));
    box[3] = Math.max(box[3], -(q.y - r * 0.7));
  }
  return box;
}

export function subject(m: Model, view: View, canvasWidth: number, isles: readonly Isle[], cellarCount: number): Rect {
  const narrow = isNarrow(canvasWidth);
  switch (view.at) {
    case 'room': {
      const q = m.rooms.find((r) => r.id === view.id);
      return q ? [q.x - 46, q.y - 34, q.x + q.w + 46, q.y + q.h + 22] : front(m, canvasWidth);
    }
    case 'near': {
      const q = m.rooms.find((r) => r.id === view.id) ?? { x: 0, y: -FLOOR_HEIGHT, w: 5 * 52 };
      const s = narrow ? 130 : 230;
      const cx = q.x + q.w / 2;
      if (m.spec.shape !== 'house' || m.rooms.length <= MANY) return front(m, canvasWidth);
      return [Math.max(-60, cx - s * 1.3), q.y - FLOOR_HEIGHT, Math.min(m.width + 60, cx + s * 1.3), Math.min(24, q.y + 2 * FLOOR_HEIGHT)];
    }
    case 'cellar': {
      if (view.whole) {
        const house = front(m, canvasWidth);
        return [house[0], house[1], house[2], narrow ? 178 : 156];
      }
      const box: Rect =
        (view.part !== undefined || view.cut) && !narrow
          ? [-34, -Math.min(m.height * 0.86, FLOOR_HEIGHT * 3.2), Math.min(m.width, 760) + 34, 156]
          : cellarBox(m, canvasWidth);
      if (cellarCount > 7 && !narrow) box[3] += 20;
      return box;
    }
    case 'street':
      return streetBox(m, isles);
    default:
      return front(m, canvasWidth);
  }
}

export function framing(box: Rect, rect: Rect): Framing {
  const s = Math.min((rect[2] - rect[0]) / (box[2] - box[0]), (rect[3] - rect[1]) / (box[3] - box[1]), 2.7);
  const px = (rect[0] + rect[2]) / 2;
  const py = (rect[1] + rect[3]) / 2;
  // The bottom of the subject sits on the bottom of the frame: houses stand on the ground.
  return { s, x: (box[0] + box[2]) / 2, y: box[3] - (rect[3] - py) / s, px, py };
}

/** House point to canvas pixel, straight on. */
export const toScreen = (f: Framing, x: number, y: number): [number, number] => [f.px + (x - f.x) * f.s, f.py + (y - f.y) * f.s];
export const toHouse = (f: Framing, px: number, py: number): [number, number] => [f.x + (px - f.px) / f.s, f.y + (py - f.py) / f.s];
