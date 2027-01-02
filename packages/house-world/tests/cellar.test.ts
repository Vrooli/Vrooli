// @vitest-environment jsdom
import { afterAll, beforeAll, describe, expect, it, vi } from 'vitest';
import { createWorld, jobs, type HouseSpec, type View } from '../src/index.js';
import { frameRect, framing, subject, toScreen } from '../src/scene/camera.js';
import { buildModel } from '../src/scene/model.js';

/* jsdom lays nothing out: give every name the size it has on a phone. */
const NAME = { width: 70, height: 16 };
beforeAll(() => {
  vi.spyOn(HTMLElement.prototype, 'offsetWidth', 'get').mockReturnValue(NAME.width);
  vi.spyOn(HTMLElement.prototype, 'offsetHeight', 'get').mockReturnValue(NAME.height);
});
afterAll(() => vi.restoreAllMocks());

const house = (parts: number): HouseSpec => ({
  shape: 'house',
  world: { house: 'town', place: 'hills', light: 'night' },
  rooms: Array.from({ length: 9 }, (_, i) => ({ id: `r${i}`, name: `Room ${i}`, kind: 'books', glow: 'on' })),
  parts: Array.from({ length: parts }, (_, i) => ({ id: `p${i}`, name: `Engine ${i}`, job: jobs[i % jobs.length]!.id, glow: 'awake', users: [] })),
});

/** The names on a picture of this size, under a card whose top edge is at `card`. */
function names(width: number, height: number, card: number, parts: number, view: View) {
  const canvas = document.createElement('canvas');
  Object.defineProperty(canvas, 'clientWidth', { value: width });
  Object.defineProperty(canvas, 'clientHeight', { value: height });
  document.body.append(canvas);
  // A phone's card is rounded: the screen calls 24px behind it free.
  const world = createWorld(canvas, { onPick: vi.fn(), flat: true, panel: { left: 0, bottom: height - card - 24 } });
  world.setHouse(house(parts));
  world.look(view);
  const found = [...document.querySelectorAll<HTMLElement>('.vhw-tag')].map((el) => ({ shown: el.style.visibility !== 'hidden', x: parseFloat(el.style.left), top: parseFloat(el.style.top) + 6 }));
  world.dispose();
  document.body.replaceChildren();
  return found;
}

describe('names in the cellar on a phone', () => {
  it.each([
    [390, 844, 385, 6],
    [390, 844, 330, 35],
    [360, 640, 290, 6],
    [360, 640, 290, 35],
  ])('all stay above the card at %ix%i with the card at %i and %i parts', (width, height, card, parts) => {
    const found = names(width, height, card, parts, { at: 'cellar' });
    expect(found.length).toBeGreaterThan(2);
    for (const name of found) {
      expect(name.shown).toBe(true);
      expect(name.top + NAME.height).toBeLessThanOrEqual(card);
      expect(name.x - NAME.width / 2).toBeGreaterThanOrEqual(0);
      expect(name.x + NAME.width / 2).toBeLessThanOrEqual(width);
    }
  });
});

describe('the whole house with the cellar', () => {
  it.each([
    ['wide', 1440, 900, { left: 460, bottom: 0 }],
    ['phone', 390, 844, { left: 0, bottom: 480 }],
  ])('has roof and cellar floor in the free part, %s', (_, width, height, panel) => {
    const model = buildModel(house(6));
    const view: View = { at: 'cellar', whole: true };
    const [left, top, right, bottom] = frameRect(width, height, panel, view);
    const f = framing(subject(model, view, width, [], 8), [left, top, right, bottom]);
    expect(toScreen(f, 0, -(model.height + model.roof))[1]).toBeGreaterThanOrEqual(top);
    expect(toScreen(f, 0, 120)[1]).toBeLessThanOrEqual(bottom);
    expect(toScreen(f, 0, 0)[0]).toBeGreaterThanOrEqual(left);
    expect(toScreen(f, model.width, 0)[0]).toBeLessThanOrEqual(right);
  });

  it('hangs no names', () => {
    expect(names(390, 844, 385, 6, { at: 'cellar', whole: true })).toEqual([]);
  });
});

describe('a phone with words in the sky', () => {
  it('stands the house in the lower half', () => {
    const model = buildModel(house(6));
    const view: View = { at: 'front' };
    for (const panel of [{ left: 0, bottom: 0 }, { left: 0, bottom: 0, top: 430 }]) {
      const rect = frameRect(390, 844, panel, view);
      expect(rect[1]).toBeGreaterThanOrEqual(panel.top ?? 422);
      const f = framing(subject(model, view, 390, [], 0), rect);
      expect(toScreen(f, 0, -(model.height + model.roof))[1]).toBeGreaterThanOrEqual(rect[1]);
    }
    expect(frameRect(390, 844, { left: 0, bottom: 450 }, view)[1]).toBeLessThan(100);
    expect(frameRect(1440, 900, { left: 0, bottom: 0 }, view)[1]).toBeLessThan(100);
  });
});
