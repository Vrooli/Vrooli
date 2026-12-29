/**
 * One house on one canvas. Holds what was asked for (house, view, highlight), turns it into a
 * scene, and hands that to a painter. All state lives in the returned object.
 */
import { createFlatPainter } from './flat/painter.js';
import { createOverlay } from './overlay.js';
import { listen } from './pointer.js';
import { frameRect } from './scene/camera.js';
import { createSolidPainter } from './solid/painter.js';
import { cellarItems, type CellarItem } from './scene/cellar.js';
import { layIsles, type Isle } from './scene/isles.js';
import { buildModel, type Model } from './scene/model.js';
import type { Painter, SceneState } from './scene/state.js';
import { tagsFor } from './scene/tags.js';
import type { HouseSpec, Inset, ThumbSpec, View, World, WorldOptions } from './types.js';

/** How many thumbnails are remembered. */
export const THUMB_LIMIT = 200;

const EMPTY: HouseSpec = { shape: 'house', world: { house: 'town', place: 'hills', light: 'night' }, rooms: [], parts: [] };

const clamp = (v: number, a: number, b: number): number => Math.max(a, Math.min(b, v));

export function createWorld(canvas: HTMLCanvasElement, options: WorldOptions): World {
  const win = canvas.ownerDocument.defaultView!;
  const overlay = createOverlay(canvas, () => hang());
  const media = win.matchMedia?.('(prefers-reduced-motion: reduce)');
  let reducedAsked = options.reducedMotion;
  let panel: Inset = options.panel ?? { left: 0, bottom: 0 };
  let model: Model = buildModel(EMPTY);
  /** The same house as the street shows it. */
  let street: Model = model;
  let view: View = { at: 'front' };
  let lit: ReadonlySet<string> = new Set();
  let dimOthers = false;
  let hover = '';
  let turn = 0;
  let tilt = 0;
  let zoom = 1;
  let panX = 0;
  let panY = 0;
  let items: CellarItem[] = [];
  let isles: Isle[] = [];
  let planKey = '';
  let onScreen = true;
  let disposed = false;
  const thumbs = new Map<string, Promise<ImageBitmap | string>>();

  /* The best painter this computer can run; the flat drawing otherwise. */
  const draw3d = (): Painter | null =>
    options.flat ? null : createSolidPainter(canvas, { moved: () => hang(), lost: () => change(createFlatPainter(overlay.layer)) }, options.allowSoftware3D);
  let painter: Painter = draw3d() ?? createFlatPainter(overlay.layer);
  const change = (next: Painter) => {
    painter.dispose();
    painter = next;
    thumbs.clear();
    running();
    show();
  };
  const onLost = (e: Event) => {
    e.preventDefault();
    if (painter.kind === 'solid') change(createFlatPainter(overlay.layer));
  };
  const onRestored = () => {
    const next = draw3d();
    if (next) change(next);
  };
  canvas.addEventListener('webglcontextlost', onLost);
  canvas.addEventListener('webglcontextrestored', onRestored);

  const shown = (): Model => (view.at === 'street' ? street : model);

  const state = (): SceneState => ({
    model: shown(),
    view,
    panel,
    items,
    isles,
    lit,
    dimOthers,
    hover,
    reduced: reducedAsked ?? media?.matches ?? false,
    width: canvas.clientWidth,
    height: canvas.clientHeight,
    turn,
    tilt,
    zoom,
    panX,
    panY,
  });

  const hang = () => {
    overlay.names(tagsFor(shown(), view, hover, items, isles, canvas.clientWidth), painter.project, panel);
  };

  const show = () => {
    if (disposed || !canvas.clientWidth || !canvas.clientHeight) return;
    overlay.fit();
    items = cellarItems(model.spec.parts, model.width, options.labels);
    isles = layIsles(shown(), canvas.clientWidth < 700);
    painter.show(state());
    hang();
  };

  const steady = () => {
    turn = tilt = panX = panY = 0;
    zoom = 1;
  };

  const running = () => painter.setRunning(onScreen && canvas.ownerDocument.visibilityState !== 'hidden');
  canvas.ownerDocument.addEventListener('visibilitychange', running);
  const watch = win.IntersectionObserver
    ? new win.IntersectionObserver((entries) => {
        onScreen = entries[entries.length - 1]!.isIntersecting;
        running();
      })
    : null;
  watch?.observe(canvas);
  const resize = win.ResizeObserver ? new win.ResizeObserver(() => show()) : null;
  resize?.observe(canvas);
  media?.addEventListener?.('change', show);

  const unlisten = listen(canvas, {
    press(x, y) {
      const pick = painter.pick(x, y);
      if (pick) options.onPick(pick);
    },
    hover(point) {
      if (point) painter.lean((point[0] / canvas.clientWidth) * 2 - 1, (point[1] / canvas.clientHeight) * 2 - 1);
      const pick = point ? painter.pick(point[0], point[1]) : null;
      const id = pick?.id ?? '';
      if (id !== hover) {
        hover = id;
        options.onHover?.(pick);
        show();
      }
      return pick !== null;
    },
    drag(dx, dy) {
      turn = clamp(turn - dx * 0.0045, -0.62, 0.95);
      tilt = clamp(tilt + dy * 0.0032, -0.05, 0.42);
      show();
    },
    release() {
      turn = tilt = 0;
      show();
    },
    pinch(factor, x, y, dx, dy) {
      const next = clamp(zoom * factor, 1, 4);
      const k = next / zoom;
      // Keep the point between the fingers where it is. The picture grows about the middle of its frame.
      const [left, top, right, bottom] = frameRect(canvas.clientWidth, canvas.clientHeight, panel, view, items.length);
      const [cx, cy] = [(left + right) / 2, (top + bottom) / 2];
      panX = next === 1 ? 0 : x - cx - (x - cx - panX) * k + dx;
      panY = next === 1 ? 0 : y - cy - (y - cy - panY) * k + dy;
      zoom = next;
      show();
    },
  });

  return {
    setHouse(spec) {
      model = buildModel(spec);
      street = buildModel(spec, 'street');
      show();
      const key = JSON.stringify(model.plan);
      if (spec.shape === 'house' && key !== planKey) {
        planKey = key;
        options.onPlan?.(model.plan);
      }
    },
    look(next) {
      if (next.at !== view.at || ('id' in next && 'id' in view && next.id !== view.id)) steady();
      view = next;
      show();
    },
    highlight(ids, o) {
      lit = new Set(ids);
      dimOthers = o?.dimOthers ?? false;
      show();
    },
    setPanel(next) {
      panel = next;
      show();
    },
    setReducedMotion(reduced) {
      reducedAsked = reduced;
      show();
    },
    thumbnail(thumb: ThumbSpec, width, height) {
      const key = `${width}x${height}:${JSON.stringify(thumb)}`;
      let made = thumbs.get(key);
      if (made) thumbs.delete(key);
      else made = painter.thumbnail(thumb, width, height);
      thumbs.set(key, made);
      if (thumbs.size > THUMB_LIMIT) thumbs.delete(thumbs.keys().next().value!);
      return made;
    },
    plan: () => model.plan,
    stats: () => painter.stats(),
    picture: (width, height) => painter.picture(width, height),
    send: (roomId, islandId) => painter.send(roomId, islandId),
    async travel(islandId) {
      // From anywhere: step back first, then cross over.
      if (view.at !== 'street') {
        view = { at: 'street' };
        steady();
        show();
        if (painter.kind === 'solid' && !(reducedAsked ?? media?.matches)) await new Promise((done) => win.setTimeout(done, 1250));
      }
      if (!disposed) await painter.travel(islandId);
    },
    celebrate: () => painter.celebrate(),
    dispose() {
      if (disposed) return;
      disposed = true;
      unlisten();
      canvas.removeEventListener('webglcontextlost', onLost);
      canvas.removeEventListener('webglcontextrestored', onRestored);
      watch?.disconnect();
      resize?.disconnect();
      media?.removeEventListener?.('change', show);
      canvas.ownerDocument.removeEventListener('visibilitychange', running);
      painter.dispose();
      overlay.dispose();
      thumbs.clear();
    },
  };
}
