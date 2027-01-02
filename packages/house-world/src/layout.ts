/**
 * Where rooms stand. A room keeps its place; new rooms take the first free one,
 * bottom up; a full house grows a floor, or a wing. Pure: no drawing, no state.
 */
import { hash } from './hash.js';
import type { HousePlan, HouseSize, PlannedRoom } from './types.js';

/** House units: one column wide, one floor high. */
export const COLUMN = 52;
export const FLOOR_HEIGHT = 112;
/** The narrowest a cabin is built. */
export const CABIN = 3;
export const START_SIZE: Readonly<HouseSize> = { columns: 8, floors: 3 };

/** The two rooms that belong to the house. Their ids can never collide with an app's. */
export const HALL = '~hall';
export const YOURS = '~yours';
export const OWN_ROOMS: readonly PlannedRoom[] = [
  { id: HALL, column: 0, floor: 0, width: 2 },
  { id: YOURS, column: 2, floor: 0, width: 3 },
];

/** Width in columns. Size means nothing about the app; it only keeps the rows uneven. */
export const roomWidth = (id: string): number => [2, 3, 3, 3, 3, 4][hash(id + 'w') % 6]!;

export interface Placeable {
  id: string;
  column?: number;
  floor?: number;
}

const kept = (n: number | undefined): n is number => n !== undefined && Number.isInteger(n) && n >= 0;

/**
 * Give every room a place. Rooms that come with a free kept place stay there;
 * the others fill the first gaps from the ground up. Duplicate ids are planned once.
 */
export function planRooms(rooms: readonly Placeable[], size?: HouseSize): HousePlan {
  let columns = Math.max(START_SIZE.columns, size?.columns ?? 0);
  let floors = Math.max(START_SIZE.floors, size?.floors ?? 0);
  const out: PlannedRoom[] = [];
  const taken = new Set<number>();
  const at = (x: number, y: number): number => y * 65536 + x;
  const free = (x: number, y: number, n: number): boolean => {
    for (let i = 0; i < n; i++) if (taken.has(at(x + i, y))) return false;
    return true;
  };
  const put = (room: PlannedRoom): void => {
    out.push(room);
    for (let i = 0; i < room.width; i++) taken.add(at(room.column + i, room.floor));
  };
  for (const own of OWN_ROOMS) put({ ...own });

  const seen = new Set<string>([HALL, YOURS]);
  const waiting: { id: string; width: number }[] = [];
  for (const { id, column, floor } of rooms) {
    if (seen.has(id)) continue;
    seen.add(id);
    const width = roomWidth(id);
    if (kept(column) && kept(floor) && column + width <= 4096 && floor < 4096 && free(column, floor, width)) {
      put({ id, column, floor, width });
      columns = Math.max(columns, column + width);
      floors = Math.max(floors, floor + 1);
    } else waiting.push({ id, width });
  }

  // Per width, the lowest floor that may still have room.
  const low = new Map<number, number>();
  for (const { id, width } of waiting) {
    search: for (;;) {
      for (let floor = low.get(width) ?? 0; floor < floors; floor++) {
        for (let column = 0; column + width <= columns; column++) {
          if (free(column, floor, width)) {
            put({ id, column, floor, width });
            break search;
          }
        }
        low.set(width, floor + 1);
      }
      if ((columns * COLUMN) / (floors * FLOOR_HEIGHT) > 1.08) floors++;
      else {
        columns += 6;
        low.clear();
      }
    }
  }
  return { columns, floors, rooms: out.filter((r) => r.id !== HALL && r.id !== YOURS) };
}

/**
 * The rooms a house shows from the street. There it stands for a computer, not for how many apps
 * the computer has, so it is never bigger than a new house.
 */
export function streetRooms<T extends Placeable>(rooms: readonly T[]): T[] {
  const shown: T[] = [];
  // More than this never fit beside the house's own two rooms.
  for (const room of rooms.slice(0, START_SIZE.columns * START_SIZE.floors)) {
    const plan = planRooms([...shown, room].map(({ id }) => ({ id })));
    if (plan.floors === START_SIZE.floors && plan.columns === START_SIZE.columns)
      shown.push({ ...room, column: undefined, floor: undefined });
  }
  return shown;
}

/** Stretches of a house with no room in them, at most six columns each. */
export function gaps(plan: HousePlan): PlannedRoom[] {
  const taken = new Set<number>();
  for (const room of [...OWN_ROOMS, ...plan.rooms])
    for (let i = 0; i < room.width; i++) taken.add(room.floor * 65536 + room.column + i);
  const out: PlannedRoom[] = [];
  for (let floor = 0; floor < plan.floors; floor++) {
    let start = -1;
    for (let x = 0; x <= plan.columns; x++) {
      const used = x === plan.columns || taken.has(floor * 65536 + x);
      if (!used && start < 0) start = x;
      if (start >= 0 && (used || x - start === 6)) {
        out.push({ id: `~bare${floor}.${start}`, column: start, floor, width: x - start });
        start = used ? -1 : x;
      }
    }
  }
  return out;
}

/** A cabin is one row, as long as it needs to be and filled wall to wall: at least three columns. */
export function planRow(rooms: readonly Placeable[]): HousePlan {
  let column = 0;
  const seen = new Set<string>();
  const out: PlannedRoom[] = [];
  for (const { id } of rooms) {
    if (seen.has(id)) continue;
    seen.add(id);
    const width = roomWidth(id);
    out.push({ id, column, floor: 0, width });
    column += width;
  }
  const last = out[out.length - 1];
  if (last && column < CABIN) {
    last.width += CABIN - column;
    column = CABIN;
  }
  return { columns: column, floors: 1, rooms: out };
}
