import { describe, expect, it, vi } from 'vitest';
import type { Renderer } from '../src/gl/renderer.js';
import type { IconSheet } from '../src/solid/icons.js';
import { createPictures } from '../src/solid/pictures.js';

/** A two-row framebuffer. The bottom row comes first, as in WebGL. */
function camera() {
  const texture = {};
  const frame = {};
  const g = {
    bindFramebuffer: vi.fn(),
    deleteFramebuffer: vi.fn(),
    deleteTexture: vi.fn(),
    readPixels: vi.fn((_x, _y, _w, _h, _format, _type, out: Uint8ClampedArray) => {
      out.set([1, 2, 3, 100, 4, 5, 6, 200, 7, 8, 9, 0, 10, 11, 12, 255]);
    }),
  };
  const render = { g, tex: () => texture, fbo: () => frame } as unknown as Renderer;
  const putImageData = vi.fn();
  const doc = {
    defaultView: { ImageData: class { constructor(public data: Uint8ClampedArray) {} } },
    createElement: () => ({ getContext: () => ({ putImageData }), toDataURL: (format: string) => `data:${format},frame` }),
  } as unknown as Document;
  const pictures = createPictures(render, doc, {} as IconSheet, vi.fn());
  return { pictures, putImageData, g, frame, texture };
}

describe('offscreen pictures', () => {
  it('captures opaque, upright previews independently of the live canvas', async () => {
    const { pictures, putImageData } = camera();
    expect(await pictures.capture(2, 2, vi.fn())).toBe('data:image/png,frame');
    expect([...putImageData.mock.calls[0]![0].data]).toEqual([7, 8, 9, 255, 10, 11, 12, 255, 1, 2, 3, 255, 4, 5, 6, 255]);
    expect(await pictures.capture(2, 2, vi.fn(), 'image/jpeg')).toBe('data:image/jpeg,frame');
  });

  it('releases the framebuffer even when the drawing fails', async () => {
    const { pictures, g, frame, texture } = camera();
    await expect(pictures.capture(2, 2, () => { throw new Error('no picture'); })).rejects.toThrow('no picture');
    expect(g.deleteFramebuffer).toHaveBeenCalledWith(frame);
    expect(g.deleteTexture).toHaveBeenCalledWith(texture);
    expect(g.readPixels).not.toHaveBeenCalled();
  });
});
