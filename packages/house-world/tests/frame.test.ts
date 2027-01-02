import { describe, expect, it } from 'vitest';
import { HOUSES } from '../src/art/houses.js';
import { houses } from '../src/catalog.js';
import { frontGable } from '../src/scene/roof.js';
import { Geo } from '../src/gl/geo.js';
import { frameRect, framing, subject, toScreen } from '../src/scene/camera.js';
import { layIsles } from '../src/scene/isles.js';
import { buildModel, type Model } from '../src/scene/model.js';
import type { HouseId, HouseSpec, Inset, View } from '../src/types.js';

const SCREENS: [number, number, Inset][] = [
  [1440, 900, { left: 0, bottom: 0 }],
  [1440, 900, { left: 450, bottom: 0 }],
  [1280, 720, { left: 420, bottom: 0 }],
  [390, 844, { left: 0, bottom: 0 }],
  [390, 844, { left: 0, bottom: 420 }],
];
/** The menu ends here. */
const MENU = 66;

const spec = (house: HouseId, apps: number, others: number[] = []): HouseSpec => ({
  shape: 'house',
  name: 'Here',
  world: { house, place: 'hills' },
  rooms: Array.from({ length: apps }, (_, i) => ({ id: `app-${i}`, name: `App ${i}`, kind: 'study', glow: 'on' })),
  parts: [],
  islands: others.map((rooms, i) => ({ id: `other-${i}`, name: `Other ${i}`, rooms, world: { house, place: 'hills' } })),
});

/** The highest corner of everything the house draws, above the ground, read here from the drawing itself. */
function highest(house: HouseId, m: Model): number {
  const b = new Geo(9000);
  HOUSES[house].build(b, m.width, m.height, []);
  HOUSES[house].front(b, m.width, m.height);
  const { v, nv } = b.done();
  const corners = new Float32Array(v.buffer, v.byteOffset, nv * 7);
  let top = m.height + frontGable(m.width);
  for (let i = 0; i < nv; i++) top = Math.max(top, corners[i * 7 + 1]!);
  return top;
}

describe.each(houses.map((h) => h.id))('the whole %s house is under the menu', (house) => {
  it('keeps a proposed second room fully visible above a cabin', () => {
    const m = buildModel({ ...spec(house, 1), shape: 'cabin', preview: { id: 'another', name: 'A second app', kind: 'study', glow: 'on' } });
    const view: View = { at: 'front' };
    const p = m.preview;
    if (!p || !m.over) throw new Error('second room was not proposed above the roof');
    for (const [width, height, panel] of SCREENS) {
      const rect = frameRect(width, height, panel, view);
      const f = framing(subject(m, view, width, [], 0), rect);
      expect(toScreen(f, p.x, p.y)[1], `${width}×${height}`).toBeGreaterThanOrEqual(rect[1] + 2);
      expect(toScreen(f, 0, 0)[1]).toBeLessThan(rect[3]);
    }
  });

  it.each([6, 100])('with %i apps', (apps) => {
    const m = buildModel(spec(house, apps));
    for (const [width, height, panel] of SCREENS) {
      const rect = frameRect(width, height, panel, { at: 'front' });
      const f = framing(subject(m, { at: 'front' }, width, [], 0), rect);
      expect(toScreen(f, 0, -highest(house, m))[1], `${width}x${height}`).toBeGreaterThanOrEqual(MENU);
    }
  });
});

describe('the clear part of the screen', () => {
  it.each([...SCREENS, [640, 320, { left: 330, bottom: 0 }], [320, 568, { left: 0, bottom: 420 }]] as typeof SCREENS)(
    'keeps the machine roof and the ground in view at %i×%i',
    (width, height, panel) => {
      const m = buildModel({ ...spec('town', 6), annex: true });
      const view: View = { at: 'front' };
      const f = framing(subject(m, view, width, [], 0), frameRect(width, height, panel, view));
      expect(toScreen(f, m.width + 70 + 102, 0)[0]).toBeLessThan(width);
      expect(toScreen(f, 0, 0)[1]).toBeLessThan(height - panel.bottom);
      expect(toScreen(f, 0, -m.height - m.roof)[1]).toBeGreaterThan(0);
      expect(f.s).toBeGreaterThan(0);
    },
  );
});

describe('the street', () => {
  it.each([6, 100, 500])('gives a computer with %i apps a house like the others', (apps) => {
    for (const house of ['town', 'castle'] as const) {
      const home = buildModel(spec(house, 6, [3, apps, 6, 2]), 'street');
      const isles = layIsles(home, false);
      expect(new Set(isles.map((q) => q.floors))).toEqual(new Set([3]));
      expect(new Set(isles.map((q) => q.width))).toEqual(new Set([home.width]));
      const big = buildModel(spec(house, apps, [3, 3, 3, 3]), 'street');
      expect([big.width, big.height]).toEqual([home.width, home.height]);
    }
  });

  it.each([6, 500])('keeps every name under the menu with %i apps here', (apps) => {
    for (const { id } of houses) {
      const m = buildModel(spec(id, apps, [3, 100, 6, 500]), 'street');
      for (const [width, height, panel] of SCREENS) {
        const isles = layIsles(m, width < 700);
        const view: View = { at: 'street' };
        const f = framing(subject(m, view, width, isles, 0), frameRect(width, height, panel, view));
        // A name is a bubble about 46 pixels high over the roof.
        for (const roof of [-(m.height + m.roof), ...isles.map((q) => -(q.y + q.rise * q.scale))])
          expect(toScreen(f, 0, roof)[1] - 46, `${id} ${width}x${height}`).toBeGreaterThanOrEqual(MENU);
      }
    }
  });
});
