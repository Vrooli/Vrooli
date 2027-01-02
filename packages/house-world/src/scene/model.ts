/** A house description turned into boxes in house units: x to the right, y down, the ground at 0. */
import { HOUSES } from '../art/houses.js';
import { roofHeight } from './roof.js';
import { CABIN, COLUMN, FLOOR_HEIGHT, OWN_ROOMS, gaps, planRooms, planRow, streetRooms } from '../layout.js';
import type { HousePlan, HouseSpec, PlannedRoom, RoomSpec } from '../types.js';

export interface Box {
  x: number;
  y: number;
  w: number;
  h: number;
}

export interface Room extends Box {
  id: string;
  /** Width in columns. */
  columns: number;
  column: number;
  floor: number;
  /** Absent for the two rooms of the house itself and for empty stretches. */
  spec?: RoomSpec;
}

export interface Model {
  spec: HouseSpec;
  plan: HousePlan;
  /** Size of the walls. */
  width: number;
  height: number;
  /** How high the roof stands over the walls, and the room it needs left and right. */
  roof: number;
  pad: [number, number];
  /** Rooms of the apps. */
  rooms: Room[];
  /** The hall and your own room, then the empty stretches. */
  own: Room[];
  bare: Room[];
  /** The room that is not here yet. */
  preview?: Room;
  /** The preview floats over the roof. */
  over?: boolean;
}

/** Above this many rooms a house is read from close up. */
export const MANY = 24;

/** The machine beside the house, in house units. The roof overhangs the walls by ten. */
export const ANNEX = { gap: 70, width: 92, overhang: 10 } as const;

export const roomBox = (q: PlannedRoom): Room => ({
  id: q.id,
  columns: q.width,
  column: q.column,
  floor: q.floor,
  x: q.column * COLUMN,
  y: -(q.floor + 1) * FLOOR_HEIGHT,
  w: q.width * COLUMN,
  h: FLOOR_HEIGHT,
});

const plan = (spec: HouseSpec): HousePlan => {
  if (spec.shape === 'house') return planRooms(spec.rooms, spec.size);
  if (spec.shape === 'cabin') return planRow(spec.rooms);
  return { columns: 8, floors: 3, rooms: [] };
};

export function buildModel(spec: HouseSpec, from: 'near' | 'street' = 'near'): Model {
  if (from === 'street' && (spec.shape === 'house' || spec.shape === 'cabin'))
    spec = { ...spec, size: undefined, rooms: streetRooms(spec.rooms) };
  const planned = plan(spec);
  const full = spec.shape === 'house';
  const width = full ? planned.columns * COLUMN : spec.shape === 'cabin' ? Math.max(CABIN, planned.columns) * COLUMN : spec.shape === 'shop' ? 300 : 430;
  const height = full ? planned.floors * FLOOR_HEIGHT : spec.shape === 'cabin' ? FLOOR_HEIGHT : 200;
  const style = HOUSES[spec.world.house] ?? HOUSES.town;
  const byId = new Map(spec.rooms.map((r) => [r.id, r]));
  const rooms = planned.rooms.map((q) => ({ ...roomBox(q), spec: byId.get(q.id)! }));
  const model: Model = {
    spec,
    plan: planned,
    width,
    height,
    roof: roofHeight(spec.world.house, width, height / FLOOR_HEIGHT),
    pad: style.pad,
    rooms,
    own: full ? OWN_ROOMS.map(roomBox) : [],
    bare: full ? gaps(planned).map(roomBox) : [],
  };
  const preview = spec.preview;
  if (preview && !byId.has(preview.id)) {
    // Outlined where it would go; over the roof when the house would first have to grow.
    const grown = planRooms([...planned.rooms, preview], planned);
    const next = grown.rooms.find((q) => q.id === preview.id)!;
    const over = !full || grown.floors > planned.floors || grown.columns > planned.columns;
    const box = roomBox(next);
    model.preview = {
      ...box,
      x: over ? width / 2 - box.w / 2 : box.x,
      y: over ? -(height + model.roof + 22) - 104 : box.y + 4,
      h: 104,
      spec: preview,
    };
    model.over = over;
  }
  return model;
}
