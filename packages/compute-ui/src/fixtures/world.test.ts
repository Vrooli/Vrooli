import { describe, expect, it } from 'vitest';
import { OFFERS, World, isSpot } from './world.js';

const asked = { cpu: 8, mem: 32, vram: 12, dur: 120, always: false, repeats: '' as const, who: 'You' };
const round = (n: number) => Math.round(n * 100) / 100;

describe('the invented world', () => {
  it('has the money the approved pictures show', () => {
    const world = new World();
    const { total, due, spare } = world.ledger();
    expect(round(total)).toBe(89);
    expect(round(due)).toBe(130.24);
    expect(round(spare)).toBe(37.8);
    expect(round(world.savings().reduce((n, s) => n + s.month, 0))).toBe(63);
  });

  it('counts each day of the chart toward the same total', () => {
    const { total, days } = new World().ledger();
    expect(round(days.reduce((n, d) => n + d.used + d.spare, 0))).toBe(round(total));
  });

  it('never double-books a computer', () => {
    const world = new World();
    const studio = world.machine('studio');
    if (!studio) throw new Error('no studio');
    const spot = world.place(studio, asked);
    if (!isSpot(spot)) throw new Error('expected room');
    // The photos hold its graphics card until 3:40 PM, and then the installers hold its processor until 5:50 PM.
    expect(spot.start).toBe(1020 + 50);
  });

  it('keeps a rental on for a task added to it, and says what that costs', () => {
    const world = new World();
    const box = world.machine('graphics');
    if (!box) throw new Error('no box');
    const spot = world.place(box, asked);
    if (!isSpot(spot)) throw new Error('expected room');
    expect(spot.cost).toBeGreaterThan(0);
    expect(spot.most).toBeGreaterThan(spot.cost);
  });

  it('bills whole hours where the provider does', () => {
    const world = new World();
    const large = OFFERS.find(o => o.id === 'large');
    if (!large) throw new Error('no offer');
    expect(world.billed(large, 61)).toBeCloseTo(2 * 0.61);
  });
});
