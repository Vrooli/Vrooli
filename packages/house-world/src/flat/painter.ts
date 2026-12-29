/** Draws the flat picture as SVG laid over the canvas. Nothing moves except what the drawing itself animates. */
import { pickAt } from '../scene/pick.js';
import { toHouse, toScreen, type Framing } from '../scene/camera.js';
import type { Painter, SceneState } from '../scene/state.js';
import type { ThumbSpec } from '../types.js';
import { safeIcon } from '../icons.js';
import { drawRoom } from './furniture.js';
import { drawFlat, roomPicture, worldPicture } from './scene.js';

const SVG = 'http://www.w3.org/2000/svg';
const dataUrl = (svg: string): string => `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`;

export function flatThumbnail(thumb: ThumbSpec, width: number, height: number): string {
  if (thumb.type === 'world') return dataUrl(worldPicture(thumb.world, thumb.shape, width, height));
  const { id, kind, iconUrl } = thumb.room;
  // A drawing inside a picture cannot fetch, so only an inlined app picture shows.
  const icon = iconUrl?.startsWith('data:') ? safeIcon(iconUrl) : undefined;
  const wide = Math.max(104, Math.round((104 * width) / height));
  return dataUrl(roomPicture(drawRoom({ id, kind, icon }, wide, 104), width, height));
}

// Inline SVG paint servers share the document namespace.
let nextPicture = 0;

export function createFlatPainter(layer: HTMLElement): Painter {
  const id = `vhw-${++nextPicture}`;
  const svg = layer.ownerDocument.createElementNS(SVG, 'svg');
  svg.setAttribute('class', 'vhw-flat');
  svg.setAttribute('aria-hidden', 'true');
  layer.prepend(svg);
  let state: SceneState | null = null;
  let framing: Framing = { s: 1, x: 0, y: 0, px: 0, py: 0 };
  let drawn = '';
  return {
    kind: 'flat',
    show(next) {
      state = next;
      const drawing = drawFlat(next, id);
      framing = drawing.framing;
      svg.classList.toggle('vhw-still', next.reduced);
      if (drawing.markup !== drawn) {
        drawn = drawing.markup;
        svg.setAttribute('viewBox', `0 0 ${next.width} ${next.height}`);
        svg.innerHTML = drawing.markup;
      }
    },
    project: (x, y) => toScreen(framing, x, y),
    pick(px, py) {
      return state ? pickAt(state, ...toHouse(framing, px, py)) : null;
    },
    lean() {},
    setRunning(running) {
      svg.classList.toggle('vhw-paused', !running);
    },
    thumbnail: async (thumb, width, height) => flatThumbnail(thumb, width, height),
    async picture(width, height) {
      if (!state) return dataUrl(`<svg xmlns="${SVG}" width="${width}" height="${height}"/>`);
      const still = drawFlat({ ...state, width, height, panel: { left: 0, bottom: 0, top: 0 }, zoom: 1, panX: 0, panY: 0 });
      return dataUrl(`<svg xmlns="${SVG}" width="${width}" height="${height}" viewBox="0 0 ${width} ${height}">${still.markup}</svg>`);
    },
    send: async () => {},
    travel: async () => {},
    celebrate() {},
    stats: () => ({
      renderer: 'flat',
      fps: 0,
      scale: 1,
      width: state?.width ?? 0,
      height: state?.height ?? 0,
      triangles: 0,
      rooms: state?.model.rooms.length ?? 0,
      islands: state?.isles.length ?? 0,
      still: true,
      view: state?.view.at ?? 'front',
    }),
    dispose() {
      svg.remove();
    },
  };
}
