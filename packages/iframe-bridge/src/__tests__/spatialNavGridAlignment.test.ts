import { afterEach, expect, it } from 'vitest';
import { SpatialNavManager } from '../spatialNav.js';

function button(id: string, left: number, top: number): HTMLButtonElement {
  const el = document.createElement('button');
  el.id = id;
  el.textContent = id;
  Object.assign(el.dataset, { left: String(left), top: String(top) });
  el.getBoundingClientRect = () => {
    const x = Number(el.dataset.left);
    const y = Number(el.dataset.top);
    return { x, y, left: x, top: y, right: x + 40, bottom: y + 40, width: 40, height: 40, toJSON: () => ({}) };
  };
  return el;
}

afterEach(() => {
  document.body.innerHTML = '';
  document.documentElement.removeAttribute('data-spatial-active');
});

it('moves vertically to the nearest visual column in a ragged grid', () => {
  const grid = document.createElement('div');
  const left = button('left', 350, 60);
  const right = button('right', 410, 60);
  const upper = button('upper', 300, 0);
  grid.append(left, right, button('far-left', 0, 0), upper, button('far-right', 400, 0));
  document.body.append(grid);

  const manager = new SpatialNavManager({ rootElement: grid, injectDefaultFocusStyle: false, isVisible: () => true });
  manager.registerGroup(grid, 'grid');
  manager.enterSpatialMode();
  upper.focus();
  upper.setAttribute('data-spatial-focus', 'true');

  expect(manager.moveFocus('down')).toBe(true);
  expect(document.activeElement).toBe(left);
  manager.dispose();
});
