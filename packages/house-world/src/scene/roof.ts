/**
 * How high a house stands over its walls, read off what is drawn: towers, flags, vanes and lamps
 * count without any house having to say how tall it is.
 */
import { HOUSES } from '../art/houses.js';
import { Geo } from '../gl/geo.js';
import { FLOOR_HEIGHT } from '../layout.js';
import type { HouseId } from '../types.js';

const known = new Map<string, number>();

/** How high the flat drawing's gable stands over the walls. */
export const frontGable = (width: number): number => Math.min(230, 60 + width * 0.2);

/** The highest corner of the solid house and of the flat drawing, above the top of the walls. */
export function roofHeight(house: HouseId, width: number, floors: number): number {
  const kind = HOUSES[house] ? house : 'town';
  const key = `${kind} ${width} ${floors}`;
  let roof = known.get(key);
  if (roof === undefined) {
    const style = HOUSES[kind];
    const height = floors * FLOOR_HEIGHT;
    const solid = new Geo(9000);
    solid.lo = 1;
    style.build(solid, width, height, []);
    style.front(solid, width, height);
    const { v, nv } = solid.done();
    const corners = new Float32Array(v.buffer, v.byteOffset, nv * 7);
    let top = height;
    for (let i = 0; i < nv; i++) top = Math.max(top, corners[i * 7 + 1]!);
    roof = Math.ceil(Math.max(top - height, frontGable(width)));
    known.set(key, roof);
  }
  return roof;
}
