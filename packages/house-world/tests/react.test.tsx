// @vitest-environment jsdom
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { describe, expect, it, vi } from 'vitest';
import { HouseWorld, Thumb } from '../src/react.js';
import type { World } from '../src/index.js';

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });

describe('the React pieces', () => {
  it('mounts a world, hands it over, and takes it away again', async () => {
    const box = document.createElement('div');
    document.body.append(box);
    const root = createRoot(box);
    const seen: (World | null)[] = [];
    const house = { shape: 'house' as const, world: { house: 'log' as const, place: 'shore' as const, light: 'day' as const }, rooms: [], parts: [] };
    await act(async () => root.render(<HouseWorld house={house} onPick={vi.fn()} onWorld={(w) => seen.push(w)} />));
    expect(box.querySelector('canvas')).not.toBeNull();
    await act(async () => root.render(<Thumb thumb={{ type: 'world', world: house.world }} width={132} height={92} />));
    expect(box.querySelector('img')!.getAttribute('src')).toMatch(/^data:image\/svg/);
    expect(seen.at(0)).not.toBeNull();
    expect(seen.at(-1)).toBeNull();
    await act(async () => root.unmount());
    box.remove();
  });
});
