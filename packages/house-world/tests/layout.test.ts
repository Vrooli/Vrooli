import { describe, expect, it } from 'vitest';
import { planRooms, roomWidth, START_SIZE, type HousePlan, type PlannedRoom } from '../src/index.js';
import { planRow } from '../src/layout.js';

const ids = (n: number, from = 0) => Array.from({ length: n }, (_, i) => ({ id: `app-${i + from}` }));
/* The hall and your own room stand on the first five columns of the ground floor. */
const OWN_CELLS = [0, 1, 2, 3, 4].map((x) => `0.${x}`);

const expectSound = (plan: HousePlan) => {
  const taken = new Set(OWN_CELLS);
  for (const room of plan.rooms) {
    expect(room.width).toBe(roomWidth(room.id));
    expect(room.column + room.width).toBeLessThanOrEqual(plan.columns);
    expect(room.floor).toBeLessThan(plan.floors);
    for (let i = 0; i < room.width; i++) {
      const cell = `${room.floor}.${room.column + i}`;
      expect(taken.has(cell), `${room.id} overlaps at ${cell}`).toBe(false);
      taken.add(cell);
    }
  }
};
const byId = (rooms: PlannedRoom[]) => new Map(rooms.map((r) => [r.id, r]));

describe('where rooms stand', () => {
  it.each([6, 100, 500, 1000])('places %i rooms without overlap, and never moves one', (n) => {
    const first = planRooms(ids(n));
    expect(first.rooms).toHaveLength(n);
    expectSound(first);
    // More move in, some move out; the ones that stay keep their place.
    const stayed = first.rooms.filter((_, i) => i % 7 !== 3);
    const next = planRooms([...ids(Math.ceil(n / 5), n), ...stayed], first);
    expectSound(next);
    const after = byId(next.rooms);
    for (const room of stayed) expect(after.get(room.id)).toEqual(room);
    expect(next.columns).toBeGreaterThanOrEqual(first.columns);
    expect(next.floors).toBeGreaterThanOrEqual(first.floors);
  });

  it('gives the same house for the same ids', () => {
    expect(planRooms(ids(100))).toEqual(planRooms(ids(100)));
    expect(roomWidth('app-1')).toBe(roomWidth('app-1'));
  });

  it('starts at the start size and fills from the ground up', () => {
    const plan = planRooms(ids(1));
    expect(plan).toMatchObject(START_SIZE);
    expect(plan.rooms[0]!.floor).toBe(0);
  });

  it('grows a floor or a wing when full, keeping the house from getting flat or tall', () => {
    const plan = planRooms(ids(500));
    const shape = (plan.columns * 52) / (plan.floors * 112);
    expect(shape).toBeGreaterThan(0.6);
    expect(shape).toBeLessThan(1.8);
  });

  it('plans an id once, and ignores a kept place that is taken or nonsense', () => {
    const plan = planRooms([{ id: 'a', column: 0, floor: 0 }, { id: 'a' }, { id: 'b', column: -4, floor: 1.5 }]);
    expect(plan.rooms.map((r) => r.id)).toEqual(['a', 'b']);
    expectSound(plan);
  });
});

describe('a cabin with one room', () => {
  it.each(['a', 'b', 'c', 'pan', 'planner', 'mail'])('is that room, wall to wall: %s', (id) => {
    const plan = planRow([{ id }]);
    expect(plan.rooms).toEqual([{ id, column: 0, floor: 0, width: plan.columns }]);
    expect(plan.columns).toBeGreaterThanOrEqual(3);
  });
});
