import { describe, expect, it } from 'vitest';
import { buildModel } from '../src/scene/model.js';
import { tagsFor } from '../src/scene/tags.js';
import type { HouseSpec } from '../src/index.js';

const spec: HouseSpec = {
  shape: 'house',
  world: { house: 'town', place: 'hills', light: 'night' },
  rooms: [],
  parts: [],
  annex: true,
  notes: [
    { at: 'hall', title: 'Claude Code', line: 'Signed in' },
    { at: 'own', title: 'Your own 16 GB' },
    { at: 'annex', title: 'Graphics card' },
  ],
};
const titles = (house: HouseSpec, view: Parameters<typeof tagsFor>[1]) =>
  tagsFor(buildModel(house), view, '', [], [], 1440).map((tag) => tag.text);

describe('notes on the house', () => {
  it('hang from the front only', () => {
    expect(titles(spec, { at: 'front' })).toEqual(['Claude Code', 'Your own 16 GB', 'Graphics card']);
    expect(titles(spec, { at: 'front', blueprint: true })).toEqual([]);
    expect(titles(spec, { at: 'cellar', whole: true })).toEqual([]);
    expect(titles({ ...spec, closed: true }, { at: 'front' })).toEqual([]);
  });

  it('are left out where the house has no such place', () => {
    expect(titles({ ...spec, annex: false }, { at: 'front' })).toEqual(['Claude Code', 'Your own 16 GB']);
    expect(titles({ ...spec, shape: 'cabin' }, { at: 'front' })).toEqual(['Graphics card']);
  });
});
