/**
 * Small pictures of rooms and houses for lists, drawn by the same code as the big one.
 * A few are drawn each frame, so a long list never stalls the page.
 */
import { buildRoom } from '../art/room.js';
import { L3, mulv, DAY, PLACES } from '../art/places.js';
import type { Renderer, Frame } from '../gl/renderer.js';
import { M4 } from '../gl/matrix.js';
import { FLOOR_HEIGHT } from '../layout.js';
import type { ThumbSpec } from '../types.js';
import type { IconSheet } from './icons.js';
import { NIGHTNESS, envOf, evenCells, viewOf, type Env } from './shared.js';
import { buildHouse, buildPlace, lerp, roomMesh } from './scenery.js';

/** Milliseconds of drawing per frame. */
const BUDGET = 24;
const WARM = [1, 0.62, 0.3] as const;

export interface Pictures {
  make(thumb: ThumbSpec, width: number, height: number): Promise<string>;
  /** Draw into a buffer of our own and hand back what came out. */
  capture(width: number, height: number, draw: (into: WebGLFramebuffer) => void, format?: 'image/png' | 'image/jpeg'): Promise<string>;
  dispose(): void;
}

export function createPictures(R: Renderer, doc: Document, icons: IconSheet, drawn: () => void): Pictures {
  const win = doc.defaultView!;
  const g = R.g;
  const queue: (() => void)[] = [];
  let timer = 0;
  let gone = false;

  const capture: Pictures['capture'] = async (width, height, draw, format = 'image/png') => {
    const out = R.tex(width, height, R.RGBA8);
    const fb = R.fbo(out);
    const raw = new Uint8ClampedArray(width * height * 4);
    try {
      draw(fb);
      g.bindFramebuffer(g.FRAMEBUFFER, fb);
      g.readPixels(0, 0, width, height, g.RGBA, g.UNSIGNED_BYTE, raw);
    } finally {
      g.deleteFramebuffer(fb);
      g.deleteTexture(out);
    }
    const flipped = new Uint8ClampedArray(raw.length);
    const row = width * 4;
    for (let y = 0; y < height; y++) flipped.set(raw.subarray((height - 1 - y) * row, (height - y) * row), y * row);
    for (let i = 3; i < flipped.length; i += 4) flipped[i] = 255;
    const canvas = Object.assign(doc.createElement('canvas'), { width, height });
    canvas.getContext('2d')!.putImageData(new win.ImageData(flipped, width, height), 0, 0);
    // WebKit can substitute pixels from the live stage when an ImageBitmap crosses into
    // another canvas. Freeze this exact frame while we own it, just as the SVG painter does.
    return canvas.toDataURL(format, 0.92);
  };

  /** The camera that fits a box (house units, y down) into the picture. */
  const camera = (box: [number, number, number, number], w: number, h: number, yaw: number, pitch: number) => {
    const s = Math.min(w / (box[2] - box[0]), h / (box[3] - box[1]));
    return viewOf({ x: (box[0] + box[2]) / 2, y: -(box[1] + box[3]) / 2, s, sx: 0, sy: 0 }, w, h, yaw, pitch, (20 * Math.PI) / 180);
  };

  interface Extra {
    earth?: number;
    blur?: number;
    lift?: number;
    water?: Frame['water'];
    air?: Frame['air'];
  }

  const snap = (w: number, h: number, v: ReturnType<typeof viewOf>, e: Env, night: number, draw: Frame['solids'], light: { at: [number, number, number]; reach: number }, extra: Extra = {}) => {
    const T = R.target(w, h);
    const L = e.dir;
    const eye: [number, number, number] = [light.at[0] + L[0]! * 3000, light.at[1] + L[1]! * 3000, light.at[2] + L[2]! * 3000];
    const inv = M4.inv(v.vp);
    const a = e.orb[0]! * 2 - 1;
    const b = e.orb[1]! * 2 - 1;
    const q = [0, 1, 2, 3].map((k) => inv[k]! * a + inv[4 + k]! * b + inv[8 + k]! + inv[12 + k]!);
    const d = [0, 1, 2].map((k) => q[k]! / q[3]! - v.eye[k]!);
    const length = Math.hypot(...d);
    const bitmap = capture(w, h, (fb) => {
      R.frame(
        {
          t: 4,
          out: fb,
          ow: w,
          oh: h,
          cam: v,
          shadow: 1,
          sun: M4.mul(M4.ortho(light.reach, light.reach, 200, 6400), M4.look(eye, light.at)),
          env: {
            uL: L, uSun: e.sun, uAmbS: e.as, uAmbG: e.ag, uFog: e.fog, uZen: e.zen, uMid: e.mid, uHor: e.hor,
            uGlowC: d.map((x) => x / length), uSky: e.sky, uF: [v.D, e.under[0] ? 0.00085 : 0.00021, e.under[0]!, night],
          },
          sky: { uOrb: [e.orb[0]!, e.orb[1]!, e.orb[2]! * 1.3, extra.earth ? 2 : 0], uOrbC: e.orbc, uLines: 0 },
          solids: draw,
          water: extra.water,
          air: extra.air,
          post: { uP: [v.near, v.far, v.D, extra.blur ?? 0.4], uG: [lerp(0.35, 0.7, night), 0.35, 0, 0], uGrade: e.grade.map((c) => c * (extra.lift || 1)) },
        },
        T,
      );
    });
    T.free();
    return bitmap;
  };

  const plain = () => {
    R.set('uM', M4.id());
    R.set('uIsle', [0, 0, 1e6, 0]);
    R.set('uCut', [9e9, 9999, 0, 0]);
    R.set('uTint', [1, 1, 1]);
    R.set('uLook', [0, 0, 0, 0]);
  };

  function room(spec: Extract<ThumbSpec, { type: 'room' }>['room'], width: number, height: number): Promise<string> {
    // The room is as wide as the picture's shape asks, at the height rooms are.
    const w = Math.max(104, Math.round((104 * width) / height));
    const mesh = roomMesh(R, [{ g: buildRoom({ id: spec.id, kind: spec.kind }, w, false, icons.slot(spec.iconUrl)), x: 0, y: 0, room: 0 }]);
    const st = R.state(1);
    st.put(new Float32Array([1, 0, 0, 0.3, 0, 1, 0, 0, 0, 0, w, 0]));
    const day = envOf('hills', 'day');
    const e: Env = { ...day, sun: mulv(DAY.sun, 0.62) };
    const zoom = height < 100 ? 4 : 0;
    const v = camera([zoom + 3, -(104 - zoom * 2), w - zoom - 3, -zoom], width, height, -0.1, 0.07);
    const bitmap = snap(width, height, v, e, 0.35, () => {
      plain();
      R.set('uSpill', [0, 0, 0, 1 / 2048]);
      R.set('uKind', 3);
      R.bind(1, st.t);
      R.draw(mesh);
    }, { at: [w / 2, 50, -40], reach: 130 }, { blur: 0 });
    mesh.free();
    st.free();
    return bitmap;
  }

  function world(spec: Extract<ThumbSpec, { type: 'world' }>, width: number, height: number): Promise<string> {
    const { house, place, light } = spec.world;
    const built = spec.shape === 'shop' || spec.shape === 'door' ? spec.shape : null;
    const hw = spec.shape === 'cabin' ? 156 : 208;
    const floors = spec.shape === 'cabin' ? 1 : 2;
    const hs = buildHouse(R, built ?? house, built ? 300 : hw, floors, evenCells(hw, floors, 2), false);
    const wd = built ? (built === 'door' ? 430 : 300) : hw;
    const p = buildPlace(R, place, wd / 2);
    const style = PLACES[place] ?? PLACES.hills;
    const e = envOf(place, light);
    const night = place === 'moon' ? 0.9 : NIGHTNESS[light];
    const top = (built ? 180 : floors * FLOOR_HEIGHT) + hs.top;
    const wide = hs.kind === 'burrow' ? 250 : hs.kind === 'rocket' ? 140 : 80;
    const v = camera(built === 'door' ? [120, -215, 380, 40] : [-wide, -top - 8, wd + wide, 52], width, height, -0.42, 0.1);
    const air = p.air(light);
    const smoke = hs.air();
    const mid = wd / 2;
    const look = style.look ?? [0, 0, 0];
    const bitmap = snap(
      width,
      height,
      v,
      e,
      night,
      (_R, shadow) => {
        R.bind(1, R.icons);
        R.set('uSpill', [0, wd, night, 1 / 2048]);
        R.set('uAll', 0.95);
        R.set('uHinge', [0, wd, 0, 1]);
        const isle = style.isle ? style.isle(mid) + 40 : mid + 5400;
        R.set('uM', M4.make(mid, 0, 0));
        R.set('uBase', 0);
        R.set('uTint', [1, 1, 1]);
        R.set('uIsle', [mid, 0, isle, 0]);
        R.set('uCut', [9e9, 9999, 0, 0]);
        R.set('uLook', [0, look[1], look[2], 0]);
        if (!shadow) {
          R.set('uKind', 1);
          R.draw(p.ground);
        }
        R.set('uKind', 2);
        R.set('uLook', [look[0], look[1], look[2], 0]);
        for (const m of p.plants) R.draw(m);
        if (p.extra) {
          R.set('uKind', 0);
          R.draw(p.extra);
        }
        R.set('uIsle', [mid, 0, 1e6, 0]);
        R.set('uKind', 0);
        R.set('uM', M4.id());
        R.draw(hs.walls);
        if (hs.front) R.draw(hs.front);
      },
      { at: [mid, top * 0.4, -20], reach: top * 0.62 + 200 },
      {
        lift: night > 0.6 && place !== 'moon' ? 1.5 : 1.08,
        earth: style.earth,
        blur: style.blur || 0.5,
        water: p.water
          ? () => {
              const wa = style.water!;
              R.set('uIsle', [mid, 0, mid + 5400, 0]);
              R.set('uLevel', wa.level);
              R.set('uShore', wa.shore);
              R.set('uWat', L3(wa.a).map((c) => c * 1.4));
              R.set('uWat2', L3(wa.b).map((c) => c * 1.4));
              R.set('uHouse', [0, wd, top, 0]);
              R.set('uCut', [9e9, 0, 0, 0]);
              R.draw(p.water!);
            }
          : null,
        air: () => {
          R.set('uIsle', [mid, 0, 6000, 0]);
          R.set('uAir', [...L3(style.airc), 1]);
          R.drawAir(air);
          R.set('uAir', [...WARM.map((c) => c * lerp(0.12, 0.75, night)), 1]);
          R.drawAir(smoke);
        },
      },
    );
    hs.free();
    p.free();
    return bitmap;
  }

  const fill = () => {
    timer = 0;
    const start = win.performance.now();
    while (queue.length && win.performance.now() - start < BUDGET) queue.shift()!();
    drawn();
    if (queue.length) timer = win.setTimeout(fill, 16);
  };

  return {
    async make(thumb, width, height) {
      if (thumb.type === 'room') await icons.ready(thumb.room.iconUrl);
      return new Promise<string>((done, fail) => {
        if (gone) return;
        queue.push(() => {
          (thumb.type === 'room' ? room(thumb.room, width, height) : world(thumb, width, height)).then(done, fail);
        });
        timer ||= win.setTimeout(fill, 0);
      });
    },
    capture,
    dispose() {
      gone = true;
      if (timer) win.clearTimeout(timer);
      // Pictures still waiting are never drawn; their lists are going away with the house.
      queue.length = 0;
    },
  };
}
