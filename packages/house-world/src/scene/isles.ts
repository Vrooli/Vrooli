/**
 * Other computers, as islands around home: two beside each other on each side, more further out,
 * and a small flock underneath once there are many. Their size follows from home's.
 */
import { HOUSES } from '../art/houses.js';
import { COLUMN, FLOOR_HEIGHT, planRooms, streetRooms } from '../layout.js';
import type { HouseId, IslandSpec } from '../types.js';
import type { Model } from './model.js';
import { roofHeight } from './roof.js';

export interface Isle {
  spec: IslandSpec;
  /** Walls, in house units. */
  width: number;
  floors: number;
  /** Ground to roof top. */
  rise: number;
  /** Reach of the land, and how much the whole thing is scaled. */
  reach: number;
  scale: number;
  /** Middle of the island; y is up. */
  x: number;
  y: number;
  z: number;
  fleet: boolean;
}

const NEAR = 8;

export const reach = (house: HouseId, width: number): number => width / 2 + Math.max(...(HOUSES[house]?.pad ?? [60, 60])) + 96;

export function layIsles(model: Model, narrow: boolean): Isle[] {
  const list = model.spec.islands ?? [];
  if (!list.length) return [];
  const sized = list.map((spec) => {
    const plan = planRooms(streetRooms(Array.from({ length: spec.rooms }, (_, i) => ({ id: `${spec.id}/${i}` }))));
    const width = plan.columns * COLUMN;
    const rise = plan.floors * FLOOR_HEIGHT + roofHeight(spec.world.house, width, plan.floors);
    return { spec, width, floors: plan.floors, rise };
  });
  const near = list.length > NEAR ? sized.slice(0, 4) : sized;
  const far = sized.slice(near.length);
  const home = reach(model.spec.world.house, model.width);
  const all = model.height + model.roof + home * 0.7;
  const middle = (model.height + model.roof - home * 0.7) / 2;
  const centre = model.width / 2;
  const sides = [home * 0.84, home * 0.84];
  const rows = near.map((q, i) => {
    const side = i % 4 === 0 || i % 4 === 2 ? 0 : 1;
    const low = i % 4 > 1;
    const r = reach(q.spec.world.house, q.width);
    const scale = Math.max(0.82, all / 1120);
    const gap = 24 * scale;
    const y = low ? middle - gap - q.rise * scale : middle + gap + r * scale * 0.7 + (side ? 70 * scale : 0);
    return { ...q, reach: r, scale, side, low, pair: i >> 2, x: 0, y, z: -200 - (i % 3) * 120, fleet: false };
  });
  for (let pair = 0; pair <= (near.length - 1) >> 2; pair++) {
    for (const side of [0, 1]) {
      const here = rows.filter((q) => q.pair === pair && q.side === side);
      if (!here.length) continue;
      const w = Math.max(...here.map((q) => q.reach * q.scale));
      for (const q of here) q.x = centre + (side ? 1 : -1) * (sides[side]! + w * (q.low ? 0.8 : 1.04));
      sides[side] = sides[side]! + w * 1.9;
    }
  }
  const out: Isle[] = rows.map(({ side: _side, low: _low, pair: _pair, ...q }) => q);
  if (far.length) {
    const span = sides[0]! + sides[1]!;
    const n = Math.min(far.length, narrow ? 7 : 10);
    const scale = (span / n / 2 / reach(far[0]!.spec.world.house, far[0]!.width)) * 0.8;
    const bottom = Math.min(-home * 0.7, ...rows.map((q) => q.y - q.reach * q.scale * 0.7));
    far.slice(0, narrow ? 14 : 24).forEach((q, i) => {
      const r = reach(q.spec.world.house, q.width);
      const line = Math.floor(i / n);
      const c = i % n;
      const m = Math.min(n, far.length - line * n);
      out.push({
        ...q,
        reach: r,
        scale,
        fleet: true,
        x: centre + (sides[1]! - sides[0]!) / 2 + ((c - (m - 1) / 2) * span) / n,
        y: bottom - (line + 0.55) * (q.rise * scale + r * scale * 0.8) - q.rise * scale * 0.5 + Math.sin(c * 1.9 + line) * 20 * scale,
        z: -120 - line * 60,
      });
    });
  }
  return out;
}
