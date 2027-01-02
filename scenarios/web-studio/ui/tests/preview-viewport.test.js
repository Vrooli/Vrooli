import { expect, it } from 'vitest';
import { measureViewport, nextZoom, screenById, viewportControlsHtml } from '../src/preview-viewport.js';

const phone = { stageWidth: 370, stageHeight: 560 };

it('gives a desktop page its true size on a phone and only scales the picture', () => {
  const view = measureViewport({ screen: screenById('desktop'), zoom: 'fit', tall: false, ...phone });
  expect([view.width, view.height]).toEqual([1440, 900]);
  expect(view.width * view.scale).toBeCloseTo(370);
  expect(view.height * view.scale).toBeLessThanOrEqual(560);
});

it('fits by height when the panel is wide and short', () => {
  const view = measureViewport({ screen: screenById('phone'), zoom: 'fit', tall: false, stageWidth: 1000, stageHeight: 422 });
  expect(view.scale).toBeCloseTo(.5);
});

it('fits desktop to width on a rotated phone without changing its layout height', () => {
  const room = { screen: screenById('desktop'), tall: false, stageWidth: 800, stageHeight: 283, compact: true };
  const view = measureViewport({ ...room, zoom: 'fit' });
  expect([view.width, view.height]).toEqual([1440, 900]);
  expect(view.width * view.scale).toBeCloseTo(800);
  expect(view.height * view.scale).toBeCloseTo(500);
  expect(measureViewport({ ...room, zoom: 'panel' }).scale).toBeCloseTo(283 / 900);
  expect(measureViewport({ ...room, zoom: 1.25 }).scale).toBe(1.25);
  expect(measureViewport({ ...room, compact: false, zoom: 'fit' }).scale).toBeCloseTo(283 / 900);
});

it('fills the panel in tall view without changing the page width', () => {
  const view = measureViewport({ screen: screenById('desktop'), zoom: 'fit', tall: true, ...phone });
  expect(view.width).toBe(1440);
  expect(view.height * view.scale).toBeCloseTo(560, 0);
});

it('never enlarges a page to fill space, but obeys a chosen zoom', () => {
  const room = { stageWidth: 3000, stageHeight: 3000, tall: false, screen: screenById('desktop') };
  expect(measureViewport({ ...room, zoom: 'fit' }).scale).toBe(1);
  expect(measureViewport({ ...room, zoom: 2 })).toMatchObject({ width: 1440, scale: 2 });
});

it('steps zoom from any pinched value and stops at the ends', () => {
  expect(nextZoom(.257, 1)).toBe(.33);
  expect(nextZoom(.257, -1)).toBe(.25);
  expect(nextZoom(3, 1)).toBeUndefined();
  expect(nextZoom(.1, -1)).toBeUndefined();
});

it('falls back to this screen for an unknown saved size and names every control', () => {
  expect(screenById('nope').id).toBe('fit');
  const html = viewportControlsHtml({ screen: 'desktop', zoom: 'fit', tall: false });
  for (const name of ['Screen size', 'Zoom out', 'Zoom in', 'Fit to panel']) expect(html).toContain(`aria-label="${name}"`);
  expect(html).toContain('value="desktop" selected');
});
