// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest';
import { createWorld, THUMB_LIMIT, type HouseSpec, type HousePlan } from '../src/index.js';

const spec: HouseSpec = {
  shape: 'house',
  world: { house: 'town', place: 'hills', light: 'night' },
  rooms: [{ id: 'alpha', name: '<img src=x onerror=alert(1)>', kind: 'books', glow: 'on' }],
  parts: [{ id: 'p1', name: '<b>store</b>', job: 'store', glow: 'awake', users: ['alpha'] }],
};

const canvas = () => {
  const c = document.createElement('canvas');
  Object.defineProperty(c, 'clientWidth', { value: 1440 });
  Object.defineProperty(c, 'clientHeight', { value: 900 });
  document.body.append(c);
  return c;
};

describe('the flat drawing', () => {
  it.each(['SwiftShader', 'llvmpipe', 'Microsoft Basic Render Driver'])('keeps %s off the interactive path before compiling any shaders', (renderer) => {
    const c = canvas();
    const compileShader = vi.fn();
    const context = vi.fn(() => ({
      isContextLost: () => false,
      getExtension: (name: string) => name === 'WEBGL_debug_renderer_info' ? { UNMASKED_RENDERER_WEBGL: 1 } : null,
      getParameter: () => renderer, compileShader,
    }));
    Object.defineProperty(c, 'getContext', { value: context });
    const world = createWorld(c, { onPick: vi.fn() });
    world.setHouse(spec);
    expect(context).toHaveBeenCalledWith('webgl2', expect.objectContaining({ failIfMajorPerformanceCaveat: true }));
    expect(compileShader).not.toHaveBeenCalled();
    expect(world.stats()).toMatchObject({ renderer: 'flat', rooms: 1 });
    world.dispose();
    c.remove();
  });

  it('permits software contexts only on request', () => {
    const c = canvas();
    const context = vi.fn(() => null);
    Object.defineProperty(c, 'getContext', { value: context });
    const world = createWorld(c, { onPick: vi.fn(), allowSoftware3D: true });
    expect(context).toHaveBeenCalledWith('webgl2', expect.objectContaining({ failIfMajorPerformanceCaveat: false }));
    world.dispose();
    c.remove();
  });

  it('keeps each sky local and moves the light when the hour changes', () => {
    const first = createWorld(canvas(), { flat: true });
    const second = createWorld(canvas(), { flat: true });
    const day = { ...spec, world: { ...spec.world, light: 'day' as const } };
    first.setHouse(spec);
    second.setHouse(day);
    const [nightSky, daySky] = [...document.querySelectorAll('.vhw-flat')];
    expect(nightSky!.querySelector('linearGradient stop')!.getAttribute('stop-color')).not.toBe(
      daySky!.querySelector('linearGradient stop')!.getAttribute('stop-color'),
    );
    const ids = [...document.querySelectorAll('.vhw-flat [id]')].map((node) => node.id);
    expect(new Set(ids).size).toBe(ids.length);
    const moon = nightSky!.querySelector('radialGradient')!.outerHTML;
    first.setHouse(day);
    expect(nightSky!.querySelector('radialGradient')!.outerHTML).not.toBe(moon);
    for (const scene of [nightSky!, daySky!])
      for (const ref of scene.innerHTML.matchAll(/url\(#([\w-]+)\)/g))
        expect(scene.querySelector(`#${ref[1]}`)).not.toBeNull();
    first.dispose();
    second.dispose();
    document.body.replaceChildren();
  });

  it('keeps the welcome house lighting and landscape self-contained on each canvas', () => {
    const first = createWorld(canvas(), { flat: true });
    const second = createWorld(canvas(), { flat: true });
    for (const world of [first, second]) world.setHouse({ ...spec, closed: true, stars: true });
    const scenes = [...document.querySelectorAll('.vhw-flat')];
    const ids = scenes.flatMap((scene) => [...scene.querySelectorAll('[id]')].map((node) => node.id));
    expect(new Set(ids).size).toBe(ids.length);
    for (const scene of scenes) {
      expect(scene.querySelector('pattern')).not.toBeNull();
      expect(scene.querySelector('use')).not.toBeNull();
      expect(scene.innerHTML).not.toMatch(/NaN|Infinity|undefined/);
      for (const template of scene.querySelectorAll('use')) {
        const href = template.getAttribute('href')!;
        expect(href).toMatch(/^#[\w-]+$/);
        expect(scene.querySelector(href)).not.toBeNull();
      }
      for (const ref of scene.innerHTML.matchAll(/url\(#([\w-]+)\)/g))
        expect(scene.querySelector(`#${ref[1]}`)).not.toBeNull();
    }
    first.dispose();
    second.dispose();
    document.body.replaceChildren();
  });

  it('shows the five stars and the machine even without WebGL', () => {
    const c = canvas();
    const world = createWorld(c, { flat: true });
    world.setHouse({ ...spec, closed: true, stars: true, annex: true });
    const scene = document.querySelector('.vhw-flat')!;
    expect(scene.querySelectorAll('circle[r="2.25"]')).toHaveLength(5);
    expect(scene.querySelectorAll('rect[transform^="rotate"]')).toHaveLength(9);
    world.setHouse({ ...spec, closed: true });
    expect(scene.querySelector('circle, rect[transform]')).toBeNull();
    world.dispose();
    c.remove();
  });

  it('draws the house, reports the plan and leaves nothing behind', () => {
    const plans: HousePlan[] = [];
    const c = canvas();
    const world = createWorld(c, { onPick: vi.fn(), onPlan: (p) => plans.push(p) });
    world.setHouse(spec);
    world.setHouse(spec);
    expect(plans).toHaveLength(1);
    expect(document.querySelector('.vhw-flat')!.innerHTML).toContain('<svg');
    expect(world.stats()).toMatchObject({ renderer: 'flat', rooms: 1 });
    world.dispose();
    expect(document.body.children).toHaveLength(1);
    c.remove();
  });

  it('draws names as text only', () => {
    const world = createWorld(canvas(), { onPick: vi.fn() });
    world.setHouse(spec);
    world.look({ at: 'near', id: 'alpha' });
    const layer = document.querySelector('.vhw-layer')!;
    expect(layer.querySelector('.vhw-tag')!.textContent).toBe(spec.rooms[0]!.name);
    expect(layer.querySelector('img, b, [onerror]')).toBeNull();
    world.look({ at: 'cellar' });
    expect([...layer.querySelectorAll('.vhw-tag')].map((e) => e.textContent)).toContain('<b>store</b>');
    expect(layer.querySelector('b')).toBeNull();
    world.dispose();
    document.body.replaceChildren();
  });

  it('makes thumbnails as pictures without names', async () => {
    const world = createWorld(canvas(), { onPick: vi.fn() });
    const room = await world.thumbnail({ type: 'room', room: { id: 'alpha', kind: 'books', iconUrl: 'https://elsewhere.example/i.png' } }, 150, 84);
    expect(room).toMatch(/^data:image\/svg/);
    expect(decodeURIComponent(room as string)).not.toContain('elsewhere.example');
    const scene = await world.thumbnail({ type: 'world', world: spec.world }, 264, 184);
    expect(new DOMParser().parseFromString(decodeURIComponent((scene as string).split(',')[1]!), 'image/svg+xml').querySelector('parsererror')).toBeNull();
    world.dispose();
    document.body.replaceChildren();
  });
});

describe('thumbnails', () => {
  it('are remembered, up to a bound', async () => {
    const world = createWorld(canvas(), { onPick: vi.fn() });
    const of = (i: number) => ({ type: 'room' as const, room: { id: `r${i}`, kind: 'books' as const } });
    const first = world.thumbnail(of(0), 100, 60);
    expect(world.thumbnail(of(0), 100, 60)).toBe(first);
    for (let i = 1; i <= THUMB_LIMIT; i++) void world.thumbnail(of(i), 100, 60);
    expect(world.thumbnail(of(0), 100, 60)).not.toBe(first);
    world.dispose();
    document.body.replaceChildren();
  });
});
