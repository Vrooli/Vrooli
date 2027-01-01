import { afterEach, expect, it, vi } from 'vitest';
import { createValley, lightAt } from './valley';

afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); });

it('keeps the storefront usable without the canvas painting API', () => {
  vi.stubGlobal('Path2D', undefined);
  expect(createValley(document.createElement('canvas'))).toBeNull();
  expect(lightAt(14)).toEqual(lightAt(18));
  expect(lightAt(38)).toEqual(lightAt(32));
  expect(lightAt(25).stars).toBeGreaterThan(lightAt(19).stars);
  expect(lightAt(31).stars).toBe(0);
});

it.each([false, true])('fits the night scene on phones and desktops without carrying cloud opacity into daylight (village %s)', (village) => {
  // Track the canvas state the browser would use on the next paint.
  const layers: number[] = [];
  const color = vi.fn();
  const gradient = () => ({ addColorStop: color });
  const brush = {
    globalAlpha: 1,
    createImageData: () => ({ data: new Uint8ClampedArray(128 * 128 * 4) }),
    createLinearGradient: gradient, createRadialGradient: gradient,
    putImageData: vi.fn(), createPattern: () => ({}),
    save() { layers.push(this.globalAlpha); },
    restore() { this.globalAlpha = layers.pop() ?? NaN; },
    beginPath: vi.fn(), fillRect: vi.fn(), lineTo: vi.fn(), arc: vi.fn(), fill: vi.fn(),
    translate: vi.fn(), scale: vi.fn(), clearRect: vi.fn(), setTransform: vi.fn(),
  };
  vi.stubGlobal('Path2D', class { moveTo() {} lineTo() {} closePath() {} });
  vi.stubGlobal('devicePixelRatio', 3);
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockImplementation(() => brush as unknown as CanvasRenderingContext2D);
  const canvas = document.createElement('canvas');
  const bounds = vi.spyOn(canvas, 'getBoundingClientRect').mockReturnValue(new DOMRect(0, 0, 390, 844));
  const scene = createValley(canvas, village ? { village: [[0.5, 0.58, 1]] } : {});
  expect(scene).not.toBeNull();
  expect([canvas.width, canvas.height]).toEqual([780, 1688]);
  for (const hour of [18.87, 25.3, 31.5]) {
    scene?.draw({ hour, travel: 0.4, lights: 2, cloud: 1 });
    expect(layers).toHaveLength(0);
    expect(brush.globalAlpha).toBe(1);
  }
  expect(color.mock.calls.flat().join(' ')).not.toContain('NaN');
  expect(brush.clearRect).toHaveBeenCalledTimes(3);
  bounds.mockReturnValue(new DOMRect(0, 0, 1280, 800));
  scene?.resize();
  scene?.draw({ hour: 30 });
  expect([canvas.width, canvas.height]).toEqual([1920, 1200]);
  expect(brush.clearRect).toHaveBeenLastCalledWith(0, 0, 1280, 800);
});
