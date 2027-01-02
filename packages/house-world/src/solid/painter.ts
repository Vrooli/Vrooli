/**
 * The house in three dimensions. Holds what is standing, eases it towards what the scene asks
 * for, and draws one picture at a time. It stops when hidden and when nothing moves.
 */
import { balloon, L3, PLACES, RABBIT3, type Sky } from '../art/places.js';
import { HOUSES, type Cell } from '../art/houses.js';
import { buildRoom } from '../art/room.js';
import { rng, hash } from '../hash.js';
import { createRenderer, type Air, type Frame, type Mesh, type Renderer, type Texels, type Uniforms } from '../gl/renderer.js';
import { M4, type Mat4 } from '../gl/matrix.js';
import { COLUMN, FLOOR_HEIGHT } from '../layout.js';
import { pipedParts } from '../scene/cellar.js';
import { frameRect, framing, subject, skyWords } from '../scene/camera.js';
import { reach, type Isle } from '../scene/isles.js';
import { ANNEX, type Model, type Room } from '../scene/model.js';
import { starsAt } from '../scene/stars.js';
import { pickAt } from '../scene/pick.js';
import type { Painter, PainterHooks, SceneState } from '../scene/state.js';
import type { Glow, Pick, ThumbSpec, View } from '../types.js';
import { createIconSheet } from './icons.js';
import { createPictures } from './pictures.js';
import { envOf, evenCells, viewOf, type Cam, type Env, type View3 } from './shared.js';
import {
  buildAnnex, buildCellar, buildHouse, buildOutline, buildPipes, buildPlace, ease, lerp, roomMesh,
  type CellarScene, type HouseScene, type PlaceScene,
} from './scenery.js';

const WARM = [1, 0.62, 0.3] as const;
const YAW = -0.27;
const TILT = 0.085;
const LEVEL: Record<Glow, number> = { on: 1, starting: 0.55, asleep: 0.1, stopped: -0.1 };
const mixEnv = (a: Env, b: Env, t: number): Env => {
  const out = {} as Env;
  for (const k in a) out[k as keyof Env] = a[k as keyof Env].map((v, i) => lerp(v, b[k as keyof Env][i]!, t));
  return out;
};

const near0 = (a: number, b: number, k: number, dt: number): number => (Math.abs(a - b) < 0.002 ? b : lerp(a, b, 1 - Math.exp(-k * dt)));

interface Chunk {
  key: string;
  mesh: Mesh;
  x0: number;
  x1: number;
  y0: number;
  y1: number;
}

interface Laid extends Room {
  /** An empty stretch. */
  bare?: boolean;
}

/** Cells as a house builds its openings. */
const cellsOf = (rooms: readonly Room[]): Cell[] => rooms.map((q) => ({ x: q.x, cx: q.column, f: q.floor, n: q.columns }));

export interface SolidPainter extends Painter {
  readonly kind: 'solid';
}

/** Null when this computer cannot draw in three dimensions. */
export function createSolidPainter(canvas: HTMLCanvasElement, hooks: PainterHooks, allowSoftware3D?: boolean): SolidPainter | null {
  const made = createRenderer(canvas, allowSoftware3D);
  if (!made) return null;
  const R: Renderer = made;
  const doc = canvas.ownerDocument;
  const win = doc.defaultView!;
  const bal = R.mesh(balloon(['#E8694F', '#F6E9D2']));
  const rabbit = R.mesh(RABBIT3());

  let state: SceneState | null = null;
  let model: Model | null = null;
  let target: ReturnType<Renderer['target']> | null = null;
  let res = R.soft ? 0.6 : 1;
  let raf = 0;
  let last = 0;
  let time = 0;
  let dirty = true;
  let stillFrames = 0;
  let running = true;
  let gone = false;
  let gaps: number[] = [];
  let slowRuns = 0;
  let seen = 0;
  let slowSoft = 0;
  let softened = 0;
  let stamps: number[] = [];

  let house: HouseScene | null = null;
  let houseOld: HouseScene | null = null;
  let houseKey = '';
  let place: PlaceScene | null = null;
  let placeOld: PlaceScene | null = null;
  let placeKey = '';
  let ht = 1;
  let pt = 1;
  let et = 1;
  let envKey = '';
  let env0: Env | null = null;
  let env1: Env | null = null;

  const eased = { fold: 0, hinge: 0, cut: 0, rise: 1, lines: 0 };
  const want = { fold: 0, hinge: 0, cut: 0, rise: 1, lines: 0 };
  let blueprint = false;
  let annexT = 0;
  let annexTo = 0;
  let annex: Mesh | null = null;
  let spill = 0;
  let spillTo = 0;

  const chunks = new Map<string, Chunk>();
  const slots = new Map<string, number>();
  const freeSlots: number[] = [];
  let texels: Texels | null = null;
  let now3 = new Float32Array(0);
  let to3 = new Float32Array(0);
  let laid: Laid[] = [];
  let settling = false;
  let uploaded = false;

  let ghost: { key: string; mesh: Mesh; frame: Mesh; st: Texels; x: number; y: number; w: number; over: boolean } | null = null;
  let ghostT = 0;
  let cellar: CellarScene | null = null;
  let cellarKey = '';
  let pipes: Mesh | null = null;
  let pipeKey = '';
  const isleKit = new Map<string, { free(): void }>();
  let isles: (Isle & { house: HouseScene; place: PlaceScene })[] = [];
  let isleKey = '';
  let rx = -64;
  let rx0 = -64;
  let rt = 1;
  let lanterns: Air | null = null;
  let lanternsFor = 0;
  let mail: { mesh: Mesh; st: Texels; a: number[]; b: number[]; s: number; t: number; room: string; done: () => void } | null = null;
  const moved = new Set<string>();
  let balloonPos: [number, number, number] | null = null;

  let cam: Cam = { x: 0, y: 200, s: 1, sx: 0, sy: 0 };
  let from: Cam = cam;
  let goal: Cam | null = null;
  let goalBase = '';
  let ct = 1;
  let cd = 1.15;
  let ty = 0;
  let tp = 0;
  let uy = 0;
  let up = 0;
  let leanX = 0;
  let leanY = 0;
  let held = false;
  let V: View3 | null = null;
  /** Set while flying to another computer: the next house arrives where the camera stands. */
  let flying: Isle | null = null;
  let arriving: Isle | null = null;
  const timers = new Set<ReturnType<typeof setTimeout>>();
  const later = (fn: () => void, ms: number) => {
    const t = setTimeout(() => {
      timers.delete(t);
      if (!gone) fn();
    }, ms);
    timers.add(t);
  };

  /* No graphics chip, or reduced motion: one still picture after each change instead of a film. */
  const quiet = (): boolean => R.soft || (state?.reduced ?? false);
  const width = () => Math.max(2, state?.width ?? 2);
  const height = () => Math.max(2, state?.height ?? 2);
  const view = (c: Cam, yaw: number, pitch: number) => viewOf(c, width(), height(), yaw, pitch);

  const icons = createIconSheet(R, doc, () => {
    if (state) {
      layRooms(state);
      dirty = true;
      wake();
    }
  });
  const pictures = createPictures(R, doc, icons, () => {
    dirty = true;
    wake();
  });

  const proj = (v: View3, x: number, y: number, z = 0): [number, number] => {
    const m = v.vp;
    const w = m[3]! * x + m[7]! * y + m[11]! * z + m[15]!;
    return [(((m[0]! * x + m[4]! * y + m[8]! * z + m[12]!) / w + 1) / 2) * width(), ((1 - (m[1]! * x + m[5]! * y + m[9]! * z + m[13]!) / w) / 2) * height()];
  };
  /** The house point under a canvas pixel, on the plane at depth z. Up is positive. */
  const ray = (v: View3, px: number, py: number, z: number): [number, number] => {
    const i = M4.inv(v.vp);
    const a = (px / width()) * 2 - 1;
    const b = 1 - (py / height()) * 2;
    const u = (c: number) => {
      const w = i[3]! * a + i[7]! * b + i[11]! * c + i[15]!;
      return [0, 1, 2].map((k) => (i[k]! * a + i[4 + k]! * b + i[8 + k]! * c + i[12 + k]!) / w);
    };
    const p = u(-1);
    const q = u(1);
    const t = (z - p[2]!) / (q[2]! - p[2]!);
    return [p[0]! + (q[0]! - p[0]!) * t, p[1]! + (q[1]! - p[1]!) * t];
  };

  const env = (): Env => (et < 1 ? mixEnv(env0!, env1!, ease(et)) : env1!);

  const slotOf = (id: string): number => {
    let i = slots.get(id);
    if (i === undefined) {
      i = freeSlots.pop() ?? slots.size;
      slots.set(id, i);
    }
    return i;
  };

  /** Rooms are built in blocks of two floors by twenty-four columns, so that one change rebuilds little. */
  function layRooms(s: SceneState): void {
    const m = s.model;
    const shape = m.spec.shape;
    const list: Laid[] = shape === 'house' || shape === 'cabin' ? [...m.own, ...m.rooms, ...m.bare.map((q) => ({ ...q, bare: true }))] : [];
    const many = m.rooms.length > 60;
    const wanted = new Set(list.map((q) => q.id));
    for (const [id, i] of [...slots]) {
      if (wanted.has(id)) continue;
      slots.delete(id);
      freeSlots.push(i);
    }
    const fresh = new Set(list.filter((q) => !slots.has(q.id)).map((q) => q.id));
    for (const q of list) slotOf(q.id);
    const top = Math.max(8, ...slots.values()) + 1;
    if (!texels || texels.n < top) {
      const n = Math.ceil(top / 64) * 64;
      const c = new Float32Array(n * 12);
      const t = new Float32Array(n * 12);
      c.set(now3);
      t.set(to3);
      texels?.free();
      texels = R.state(n);
      now3 = c;
      to3 = t;
    }
    const focus = s.view.at === 'near' || s.view.at === 'room' ? list.find((q) => q.id === (s.view as { id?: string }).id) : undefined;
    const fine = (q: Laid) => !many || (focus !== undefined && Math.abs(q.floor - focus.floor) < 2 && Math.abs(q.x - focus.x) < 460);
    const blocks = new Map<string, Laid[]>();
    for (const q of list) {
      const c = `${q.floor >> 1}.${Math.floor(q.column / 24)}`;
      const had = blocks.get(c);
      if (had) had.push(q);
      else blocks.set(c, [q]);
    }
    for (const [c, chunk] of [...chunks]) {
      if (blocks.has(c)) continue;
      chunk.mesh.free();
      chunks.delete(c);
    }
    for (const [c, here] of blocks) {
      const parts = here.map((q) => ({ q, atlas: icons.slot(q.spec?.iconUrl), fine: fine(q) }));
      const key = parts.map(({ q, atlas, fine }) => [q.id, q.spec?.kind, q.x, q.floor, fine, slotOf(q.id), atlas].join(' ')).join('|');
      const had = chunks.get(c);
      if (had?.key === key) continue;
      had?.mesh.free();
      const mesh = roomMesh(
        R,
        parts.map(({ q, atlas, fine }) => ({
          g: buildRoom({ id: q.id, kind: q.spec?.kind ?? 'study' }, q.w, !fine, atlas),
          x: q.x,
          y: q.floor * FLOOR_HEIGHT + 4,
          room: slotOf(q.id),
        })),
      );
      chunks.set(c, {
        key,
        mesh,
        x0: Math.min(...here.map((q) => q.x)),
        x1: Math.max(...here.map((q) => q.x + q.w)),
        y0: Math.min(...here.map((q) => q.floor)) * FLOOR_HEIGHT,
        y1: (Math.max(...here.map((q) => q.floor)) + 1) * FLOOR_HEIGHT,
      });
      dirty = true;
    }
    laid = list;
    lightRooms(s, fresh);
  }

  /** Three texels for each room: how it is lit, how it moves, where it stands. */
  function lightRooms(s: SceneState, fresh: ReadonlySet<string>): void {
    const m = s.model;
    const style = m.spec.shape === 'house' ? HOUSES[m.spec.world.house] : undefined;
    const piped = s.view.at === 'cellar' ? pipedParts(m.spec.parts, s.view.part) : [];
    const users = new Set(piped.flatMap((p) => p.users));
    let sum = 0;
    let count = 0;
    for (const q of laid) {
      const i = slotOf(q.id) * 12;
      const app = q.spec;
      const level = q.bare ? 0 : app ? LEVEL[app.glow] : 1;
      const sway = style?.slot?.({ x: q.x, cx: q.column, f: q.floor, n: q.columns }) ?? { dy: 0, rz: 0, s: 1 };
      const mute = app !== undefined && ((s.dimOthers && !s.lit.has(q.id)) || (!s.lit.size && piped.length > 0 && !users.has(q.id)));
      const ring = app?.glow === 'stopped' ? -1 : s.lit.has(q.id) ? 1 : s.hover === q.id && app ? 0.55 : 0;
      to3.set([Math.max(0, level), mute ? 1 : 0, ring, app?.glow === 'starting' ? 1 : 0, sway.dy, moved.has(q.id) ? 0 : sway.s, sway.rz, 0, q.x, q.floor * FLOOR_HEIGHT + 4, q.w, 0], i);
      for (let k = 8; k < 12; k++) now3[i + k] = to3[i + k]!;
      if (fresh.has(q.id)) {
        for (let k = 0; k < 8; k++) now3[i + k] = to3[i + k]!;
        // A newcomer drops into place.
        if (V && app && !quiet() && fresh.size < 40) {
          now3[i] = 0;
          now3[i + 4] = to3[i + 4]! + 46;
          now3[i + 5] = 0.72;
        }
      }
      if (!q.bare) {
        sum += to3[i]!;
        count++;
      }
    }
    uploaded = false;
    spillTo = count ? sum / count : 0;
  }

  function dropGhost(): void {
    ghost?.mesh.free();
    ghost?.frame.free();
    ghost?.st.free();
    ghost = null;
  }

  function layGhost(m: Model): void {
    const q = m.preview;
    const key = q ? [q.id, q.spec!.kind, q.x, q.y, m.over].join(' ') : '';
    if (key === (ghost?.key ?? '')) return;
    dropGhost();
    if (!q) return;
    const x = q.x;
    const y = -(q.y + q.h);
    ghost = {
      key,
      over: m.over ?? false,
      mesh: roomMesh(R, [{ g: buildRoom({ id: q.id, kind: q.spec!.kind }, q.w, false, icons.slot(q.spec!.iconUrl)), x, y, room: 0 }]),
      frame: buildOutline(R, x, y, q.w),
      st: R.state(1),
      x,
      y,
      w: q.w,
    };
    ghostT = 0;
  }

  function dropIsles(): void {
    for (const kit of isleKit.values()) kit.free();
    isleKit.clear();
    isles = [];
    isleKey = '';
  }

  function layIsleScenes(list: readonly Isle[]): void {
    const key = list.map((q) => [q.spec.id, q.spec.world.house, q.spec.world.place, q.width, q.floors, q.reach, q.x.toFixed(), q.y.toFixed()].join(' ')).join('|');
    if (key === isleKey) {
      for (let i = 0; i < isles.length; i++) isles[i] = { ...isles[i]!, ...list[i]! };
      return;
    }
    dropIsles();
    isleKey = key;
    const make = <T extends { free(): void }>(k: string, build: () => T): T => {
      let had = isleKit.get(k) as T | undefined;
      if (!had) {
        had = build();
        isleKit.set(k, had);
      }
      return had;
    };
    isles = list.map((q) => ({
      ...q,
      house: make(`h${q.spec.world.house}${q.width}.${q.floors}`, () => buildHouse(R, q.spec.world.house, q.width, q.floors, evenCells(q.width, q.floors, 3), true)),
      place: make(`p${q.spec.world.place}${q.width}.${q.reach}`, () => buildPlace(R, q.spec.world.place, q.width / 2, q.reach)),
    }));
  }

  /** Bring what is standing up to what the scene asks for. */
  function sync(s: SceneState): void {
    const changed = s.model !== model;
    if (changed) moved.clear();
    const swap = changed && arriving !== null;
    if (swap) {
      // Keep the island that was under the camera exactly where it was, now as home.
      const q = arriving!;
      arriving = null;
      flying = null;
      const ox = q.x - (q.width / 2) * q.scale;
      cam = { ...cam, x: (cam.x - ox) / q.scale, y: (cam.y - q.y) / q.scale, s: cam.s * q.scale };
      from = { ...cam };
      ct = 0;
      cd = 1.15;
      eased.fold = 0.82;
      eased.hinge = 0;
      dropIsles();
      goal = { ...cam };
      goalBase = '';
    }
    model = s.model;
    const m = s.model;
    const spec = m.spec;
    const full = spec.shape === 'house';
    const inside = full || spec.shape === 'cabin';
    const kind = inside ? spec.world.house : (spec.shape as 'shop' | 'door');
    const floors = full ? m.plan.floors : spec.shape === 'cabin' ? 1 : 0;
    const cells = [...m.own, ...m.rooms, ...m.bare];
    const smallHouse = cells.length > 70;
    const hk = `${kind} ${m.width} ${floors} ${inside ? cells.map((q) => `${q.column}.${q.floor}.${q.columns}`).join() : ''}`;
    if (hk !== houseKey) {
      const styled = house !== null && house.kind !== kind && V !== null && !quiet() && !swap;
      houseKey = hk;
      const next = buildHouse(R, kind, m.width, floors, cellsOf(cells), smallHouse);
      if (styled) {
        houseOld?.free();
        houseOld = house;
        ht = 0;
      } else house?.free();
      house = next;
      dirty = true;
    }
    const pk = `${spec.world.place} ${m.width}`;
    if (pk !== placeKey) {
      const change = place !== null && place.id !== spec.world.place && V !== null && !quiet() && !swap;
      placeKey = pk;
      const next = buildPlace(R, spec.world.place, m.width / 2);
      if (change) {
        placeOld?.free();
        placeOld = place;
        pt = 0;
      } else place?.free();
      place = next;
      dirty = true;
    }
    const ek = `${spec.world.place} ${spec.world.light}`;
    if (ek !== envKey) {
      envKey = ek;
      const next = envOf(spec.world.place, spec.world.light);
      if (!env1 || quiet() || !V) {
        env1 = next;
        et = 1;
      } else {
        env0 = env();
        env1 = next;
        et = 0;
      }
      dirty = true;
    }
    layRooms(s);
    layGhost(m);

    const v = s.view;
    want.cut = v.at === 'cellar' && full ? 1 : 0;
    if (want.cut) {
      const ck = [m.width, ...s.items.map((i) => [i.id, i.x, i.colour, i.parts.map((p) => p.glow).join()].join(' '))].join('|');
      if (ck !== cellarKey) {
        cellarKey = ck;
        cellar?.free();
        cellar = buildCellar(R, s.items, m.width);
      }
    }
    const piped = v.at === 'cellar' && full ? pipedParts(spec.parts, v.part) : [];
    const pik = piped.length ? JSON.stringify([piped, v.at === 'cellar' && v.cut, m.width, m.rooms.map((q) => [q.id, q.x, q.floor])]) : '';
    if (pik !== pipeKey) {
      pipeKey = pik;
      pipes?.free();
      pipes = piped.length ? buildPipes(R, piped, s.items, m.rooms, v.at === 'cellar' && (v.cut ?? false)) : null;
    }
    const street = v.at === 'street';
    want.fold = street ? 1 : 0;
    if (street || eased.fold > 0) layIsleScenes(s.isles);
    want.hinge = spec.closed || street ? 0 : 1;
    want.lines = spec.stars && spec.world.light !== 'day' ? 1 : 0;
    blueprint = v.at === 'front' && (v.blueprint ?? false);
    want.rise = v.at === 'rise' ? Math.max(0, Math.min(1, v.progress)) : 1;
    if (v.at === 'rise' && v.progress <= 0) eased.rise = 0;
    annexTo = spec.annex ? 1 : 0;
    if (annexTo && !annex) annex = buildAnnex(R);

    const rabbitX = spec.shape === 'door' ? -120 : spec.shape === 'shop' || street ? -330 : -64;
    if (rabbitX !== rx) {
      rx0 = rt < 1 ? lerp(rx0, rx, ease(rt)) : rx;
      rx = rabbitX;
      rt = V && !quiet() && !swap ? 0 : 1;
    }
    aim(s, v);
    if (!V) {
      Object.assign(eased, want);
      spill = spillTo;
      annexT = annexTo;
    }
  }

  /** Point the camera at what the view is about. */
  function aim(s: SceneState, v: View): void {
    held = s.turn !== 0 || s.tilt !== 0;
    if (held) {
      ty = s.turn;
      tp = s.tilt;
    }
    if (flying) return;
    const box = subject(s.model, v, width(), s.isles, s.items.length);
    const f = framing(box, frameRect(width(), height(), s.panel, v, s.items.length));
    const next: Cam = {
      s: f.s * s.zoom,
      x: f.x,
      y: -f.y,
      sx: ((f.px + s.panX) / width()) * 2 - 1,
      sy: 1 - ((f.py + s.panY) / height()) * 2,
    };
    if (goal && (Object.keys(next) as (keyof Cam)[]).every((k) => Math.abs(next[k] - goal![k]) < 1e-4)) return;
    const base = [...box, width(), height()].join();
    // Pinching moves the picture at once; a new subject is flown to.
    const jump = base === goalBase && (s.zoom !== 1 || s.panX !== 0);
    goalBase = base;
    goal = next;
    if (jump || quiet() || !V) {
      cam = { ...next };
      ct = 1;
    } else {
      from = { ...cam };
      ct = 0;
    }
    V = view(cam, YAW + ty + uy, TILT + tp + up);
    dirty = true;
  }

  function size(): void {
    const d = Math.min(win.devicePixelRatio || 1, 2) * res;
    const w = Math.max(2, Math.round(width() * d));
    const h = Math.max(2, Math.round(height() * d));
    if (!target || target.w !== w || target.h !== h) {
      target?.free();
      target = R.target(w, h);
      canvas.width = w;
      canvas.height = h;
    }
  }

  const part = (isle: [number, number, number, number], cut: number[], look: number[], tint: number[] = [1, 1, 1], base = 0) => {
    R.set('uBase', base);
    R.set('uIsle', isle);
    R.set('uCut', cut);
    R.set('uLook', look);
    R.set('uTint', tint);
  };

  function drawPlace(p: PlaceScene, M: Mat4, isle: [number, number, number, number], cz: number, look: number[], shadow: boolean): void {
    R.set('uM', M);
    part(isle, [cz, 9999, 0, 0], [0, look[1]!, look[2]!, 0]);
    if (!shadow) {
      R.set('uKind', 1);
      R.draw(p.ground);
    }
    R.set('uKind', 2);
    R.set('uLook', [look[0]!, look[1]!, look[2]!, 0]);
    for (const m of p.plants) R.draw(m);
    if (p.extra) {
      R.set('uKind', 0);
      if (isle[2] > isle[3] + 300) R.draw(p.extra);
    }
    if (shadow) return;
    if (p.sea) {
      R.set('uKind', 2);
      R.set('uIsle', [isle[0], isle[1], 1e5, isle[3]]);
      R.draw(p.sea);
      R.set('uIsle', isle);
    }
    if ((p.movers.length && isle[2] > 900) || p.style.isle) {
      R.set('uKind', 0);
      for (const q of p.movers) {
        R.set('uM', M4.mul(M, q.at(time)));
        R.draw(q.mesh);
      }
    }
  }

  const drawAir = (a: Air | null) => R.drawAir(a);

  /** Draw the home scene into `target`, or into `out` for a still. */
  function shot(T: ReturnType<Renderer['target']>, v: View3, out?: { fb: WebGLFramebuffer; w: number; h: number }): void {
    const s = state!;
    const m = s.model;
    const P = place!;
    const H = house!;
    const e = env();
    const nf = e.night[0]!;
    const w = H.width;
    const mid = w / 2;
    const fold = reach(m.spec.world.house, m.width) + (w - m.width) / 2;
    const big = P.style.isle ? P.style.isle(mid) + 40 : mid + 5400;
    const radius = Math.exp(lerp(Math.log(big), Math.log(fold), ease(eased.fold)));
    const change = pt < 1 ? ease(pt) : 1;
    const grow = lerp(mid + 40, mid + 4200, change * change);
    const L = e.dir;
    const hh = H.height + H.top;
    const ext = Math.max(w * 0.62, hh * 0.62) + 230;
    const centre: [number, number, number] = [mid, hh * 0.42, -20];
    const sun = M4.mul(M4.ortho(ext, ext, 200, 6400), M4.look([centre[0] + L[0]! * 3000, centre[1] + L[1]! * 3000, centre[2] + L[2]! * 3000], centre));
    const I = M4.id();
    const home = M4.make(mid, 0, 0);
    const cz = eased.cut > 0.001 ? lerp(520, 4, ease(eased.cut)) : 9e9;
    const orb = [...e.orb];
    // On a phone with words in the sky, the moon goes low beside the roof and the stars over the chimney.
    const words = skyWords(width(), height(), s.panel);
    const apex = words === undefined ? 0 : proj(v, mid, hh)[1];
    if (words !== undefined) {
      orb[0] = 0.16;
      orb[1] = 1 - (apex - 36) / height();
    }
    const inv = M4.inv(v.vp);
    const a = orb[0]! * 2 - 1;
    const b = orb[1]! * 2 - 1;
    const q = [0, 1, 2, 3].map((k) => inv[k]! * a + inv[4 + k]! * b + inv[8 + k]! + inv[12 + k]!);
    const d = [0, 1, 2].map((k) => q[k]! / q[3]! - v.eye[k]!);
    const len = Math.hypot(...d);
    orb[3] = P.style.earth ? 2 : 0;
    orb[0]! -= (ty + uy) * 0.5;
    orb[1]! += (tp + up) * 0.8;
    const base: Uniforms = {
      uL: L, uSun: e.sun, uAmbS: e.as, uAmbG: e.ag, uFog: e.fog, uZen: e.zen, uMid: e.mid, uHor: e.hor,
      uGlowC: d.map((x) => x / len), uSky: e.sky, uF: [v.D, e.under[0] ? 0.00085 : 0.00021, e.under[0]!, nf],
    };
    const rooms = (shadow: boolean) => {
      R.set('uKind', 3);
      R.set('uM', I);
      R.set('uCut', [9e9, eased.rise < 1 ? eased.rise * (hh + 30) : 9999, 0, 0]);
      R.bind(1, texels!.t);
      for (const c of chunks.values()) {
        if (!shadow && !out && cam.s > 1.2) {
          const lo = proj(v, c.x0, c.y0);
          const hi = proj(v, c.x1, c.y1);
          if (lo[0] > width() + 90 || hi[0] < -90 || hi[1] > height() + 90 || lo[1] < -90) continue;
        }
        R.draw(c.mesh);
      }
    };
    let lines: Float32Array | null = null;
    if (eased.lines > 0.01) {
      const stars = starsAt(width(), height(), words !== undefined ? apex : undefined).map(([x, y]) => [x / width(), 1 - y / height()]);
      const list: number[] = [];
      for (const [i, j] of [[0, 1], [1, 2], [2, 3], [3, 4], [4, 0], [1, 3], [0, 0]] as const) list.push(...stars[i]!, ...stars[j]!);
      lines = new Float32Array([...list, 0, 0, 0, 0]);
    }
    const look = e.look;
    const frame: Frame = {
      t: time,
      out: out?.fb ?? null,
      ow: out?.w,
      oh: out?.h,
      cam: v,
      env: base,
      shadow: dirty || ht < 1 || pt < 1 || eased.rise < 1 || et < 1,
      sun,
      sky: { uOrb: orb, uOrbC: e.orbc, uLines: eased.lines },
      lines,
      solids(_R, shadow) {
        R.set('uSpill', [0, w, nf > 0.3 ? spill * 1.5 * nf : 0, 1 / 2048]);
        R.set('uAll', H.kind === 'shop' || H.kind === 'door' ? 1 : 0.9);
        R.set('uHinge', [0, w, 0, 1]);
        R.set('uLook', [0, 0, 0, 0]);
        if (texels) R.bind(1, texels.t);
        // The old place opens like a ring while the new one grows out of it.
        if (placeOld) drawPlace(placeOld, M4.make(placeOld.hw, 0, 0), [mid, 0, radius, Math.min(radius, grow - 8)], cz, look, shadow);
        drawPlace(P, home, [mid, 0, placeOld ? Math.min(radius, grow) : radius, 0], cz, look, shadow);
        R.set('uIsle', [mid, 0, 1e6, 0]);
        R.set('uM', I);
        R.set('uKind', 0);
        const looked = [look[0]!, look[1]!, look[2]!, 0];
        const top = hh + 40;
        const cutH = eased.rise < 1 ? eased.rise * top : 9999;
        const stand = (h: HouseScene, y: number) => {
          part([mid, 0, 1e6, 0], [9e9, y, eased.rise < 1 ? 1 : 0, 0], looked);
          R.set('uKind', 0);
          R.set('uM', I);
          R.set('uHinge', [0, h.width, 0, 1]);
          R.draw(h.walls);
          if (h.front && eased.hinge < 0.995) {
            const angle = ease(Math.min(1, eased.hinge * 1.25)) * 2.05;
            R.set('uHinge', [0, h.width, angle, 1]);
            const sink = Math.max(0, (eased.hinge - 0.55) / 0.45);
            R.set('uCut', [9e9, Math.min(y, sink > 0 ? lerp(h.height + 20, -20, sink * sink) : 9999), 0, 0]);
            R.draw(h.front);
            R.set('uHinge', [0, h.width, 0, 1]);
          }
        };
        if (houseOld) {
          const old = houseOld.height + houseOld.top + 80;
          stand(houseOld, lerp(old, -30, ease(Math.min(1, ht * 1.9))));
          if (ht > 0.35) stand(H, lerp(-30, top + 60, ease((ht - 0.35) / 0.65)));
        } else stand(H, cutH);
        if (laid.length) rooms(shadow);
        R.set('uCut', [9e9, 9999, 0, 0]);
        R.set('uKind', 0);
        R.set('uM', I);
        if (cellar && eased.cut > 0.001 && !shadow) {
          R.set('uLook', [0, 0, 0, 0]);
          const g = lerp(1.15, 2.1, nf);
          R.set('uTint', [g, g * 0.96, g * 0.92]);
          R.draw(cellar.mesh);
          R.set('uTint', [1, 1, 1]);
        }
        if (pipes && !shadow) R.draw(pipes);
        if (ghost) {
          const bob = (ghost.over ? Math.sin(time * 1.7) * 5 : 0) + (1 - ease(ghostT)) * 30;
          R.set('uKind', 3);
          ghost.st.put(new Float32Array([1, 0, 0, 0, bob, 1, 0, 0, ghost.x, ghost.y, ghost.w, 0]));
          R.bind(1, ghost.st.t);
          R.set('uTint', ghost.over ? [1, 1, 1] : [0.9, 0.9, 0.9]);
          R.draw(ghost.mesh);
          R.set('uTint', [1, 1, 1]);
          R.set('uKind', 0);
          R.set('uM', M4.make(0, bob, 0));
          R.draw(ghost.frame);
          R.set('uM', I);
          if (texels) R.bind(1, texels.t);
        }
        if (annex && annexT > 0.01) {
          R.set('uCut', [9e9, annexT * 150, 0, 0]);
          R.set('uM', M4.make(w + ANNEX.gap, 0, -10));
          R.draw(annex);
          R.set('uCut', [9e9, 9999, 0, 0]);
          R.set('uM', I);
        }
        // The rabbit hops to its spot, and keeps out of close-ups and the cellar.
        if (s.view.at !== 'room' && cam.s <= 1.9 && eased.cut < 0.5) {
          const x = lerp(rx0, rx, ease(rt));
          const hop = rt < 1 ? Math.abs(Math.sin(rt * Math.PI * 5)) * 13 : 0;
          const facing = rx < rx0 && rt < 1 ? Math.PI : 0;
          R.set('uM', M4.make(x, hop, 54, 0.95, facing - 0.25, rt < 1 ? Math.cos(rt * Math.PI * 10) * 0.12 : 0));
          R.draw(rabbit);
          R.set('uM', I);
        }
        if (mail && !shadow) {
          const k = ease(mail.t);
          const arc = Math.sin(k * Math.PI);
          const M = M4.make(lerp(mail.a[0]!, mail.b[0]!, k), lerp(mail.a[1]!, mail.b[1]!, k) + arc * 380, lerp(mail.a[2]!, mail.b[2]!, k) + arc * 160, lerp(1, mail.s * 0.9, k) + arc * 1.3, arc * 0.5, Math.sin(k * Math.PI * 2) * 0.1);
          R.set('uKind', 3);
          R.bind(1, mail.st.t);
          R.set('uM', M);
          R.draw(mail.mesh);
          R.set('uKind', 0);
          R.set('uM', I);
          if (texels) R.bind(1, texels.t);
        }
        if (m.spec.balloon && eased.fold < 0.2 && !out) {
          balloonPos = [w + 40 + Math.sin(time * 0.11) * 70, hh + 10 + Math.sin(time * 0.5) * 14, -150];
          R.set('uIsle', [0, 0, 1e6, 0]);
          R.set('uKind', 0);
          R.set('uM', M4.make(...balloonPos, 0.95, time * 0.12, Math.sin(time * 0.6) * 0.04));
          R.draw(bal);
          R.set('uM', I);
        } else if (!out) balloonPos = null;
        if (shadow || eased.fold <= 0) return;
        for (const isle of isles) {
          const rising = ease(Math.min(1, Math.max(0, eased.fold * 1.6 - 0.35)));
          if (rising < 0.01) continue;
          const M = M4.make(isle.x - (isle.width / 2) * isle.scale, isle.y - (1 - rising) * 900, isle.z, isle.scale);
          const C: [number, number, number, number] = [isle.x, isle.z, isle.reach * isle.scale, 0];
          const asleep = isle.spec.glow === 'asleep';
          const tint = isle.spec.id === s.hover ? [1.35, 1.3, 1.2] : asleep ? [0.62, 0.64, 0.8] : [1, 1, 1];
          R.set('uAll', asleep ? 0.06 : 0.95);
          R.set('uSpill', [isle.x - (isle.width / 2) * isle.scale, isle.x + (isle.width / 2) * isle.scale, 0, 1 / 2048]);
          R.set('uM', M4.mul(M, M4.make(isle.width / 2, 0, 0)));
          part(C, [9e9, 9999, 0, 0], [0, 0, 0, 0], tint, M[13]);
          R.set('uKind', 1);
          R.draw(isle.place.ground);
          R.set('uKind', 2);
          for (const p of isle.place.plants) R.draw(p);
          R.set('uKind', 0);
          R.set('uIsle', [0, 0, 1e6, 0]);
          if (isle.place.water) R.draw(isle.place.water);
          R.set('uM', M);
          R.set('uHinge', [0, isle.width, 0, 1]);
          R.draw(isle.house.walls);
          if (isle.house.front) R.draw(isle.house.front);
          R.set('uTint', [1, 1, 1]);
        }
      },
      water:
        P.water && eased.cut < 0.999
          ? () => {
              const wa = P.style.water!;
              R.set('uIsle', [mid, 0, radius, 0]);
              R.set('uLevel', wa.level);
              R.set('uShore', wa.shore);
              R.set('uWat', L3(wa.a).map((c) => c * 1.4));
              R.set('uWat2', L3(wa.b).map((c) => c * 1.4));
              R.set('uHouse', [0, w, hh, 0]);
              R.set('uCut', [cz, 0, 0, 0]);
              if (pt > 0.55 || !placeOld) R.draw(P.water!);
            }
          : null,
      air() {
        R.set('uIsle', [mid, 0, radius, 0]);
        R.set('uAir', [...L3(P.style.airc), 1]);
        if (pt > 0.5) drawAir(P.air(m.spec.world.light));
        R.set('uAir', [...WARM.map((c) => c * lerp(0.12, 0.75, nf)), 1]);
        R.set('uIsle', [mid, 0, 1e6, 0]);
        if (eased.rise >= 1 && ht >= 1) drawAir(H.air());
        if (cellar && eased.cut > 0.6) drawAir(cellar.air);
        drawAir(lanterns);
      },
      post: {
        uP: [v.near, v.far, v.D, blueprint ? 0 : e.blur[0]! * (eased.fold > 0.5 ? 0.25 : 1) * Math.min(1.5, 0.6 + cam.s * 0.4)],
        uG: [lerp(0.38, 0.85, nf), 0.62, blueprint ? 1 : 0, e.under[0]!],
        uGrade: e.grade,
      },
    };
    R.frame(frame, T);
    dirty = false;
  }

  const wake = (): void => {
    stillFrames = 0;
    if (!raf && running && !gone && state && goal) raf = win.requestAnimationFrame(tick);
  };

  const moving = (): boolean =>
    ct < 1 || ht < 1 || pt < 1 || et < 1 || rt < 1 || settling || held || mail !== null ||
    (Object.keys(want) as (keyof typeof want)[]).some((k) => eased[k] !== want[k]);

  function tick(now: number): void {
    raf = 0;
    if (gone || !running || !state || !goal || !house || !place) return;
    const move = moving();
    const gap = now - last;
    const J = quiet();
    // A still house breathes at thirty pictures a second.
    if (!J && !move && gap < 30) {
      raf = win.requestAnimationFrame(tick);
      return;
    }
    const dt = Math.min(0.12, gap / 1000 || 0.016);
    last = now;
    time = J ? 4 : time + dt;
    const towards = (k: keyof typeof eased, seconds: number) => {
      eased[k] = J ? want[k] : eased[k] < want[k] ? Math.min(want[k], eased[k] + dt / seconds) : Math.max(want[k], eased[k] - dt / seconds);
    };
    towards('fold', 1.25);
    towards('hinge', 1.5);
    towards('cut', 0.9);
    towards('rise', 2.5);
    towards('lines', 1);
    annexT = J ? annexTo : near0(annexT, annexTo, 5, dt);
    spill = J ? spillTo : near0(spill, spillTo, 3, dt);
    if (eased.fold === 0 && want.fold === 0 && isles.length) dropIsles();
    if (ct < 1) {
      ct = J ? 1 : Math.min(1, ct + dt / cd);
      const k = ease(ct);
      cam = { x: lerp(from.x, goal.x, k), y: lerp(from.y, goal.y, k), s: Math.exp(lerp(Math.log(from.s), Math.log(goal.s), k)), sx: lerp(from.sx, goal.sx, k), sy: lerp(from.sy, goal.sy, k) };
    }
    if (et < 1) et = J ? 1 : Math.min(1, et + dt / 1.3);
    if (ht < 1) {
      ht = J ? 1 : Math.min(1, ht + dt / 2.2);
      if (ht >= 1) {
        houseOld?.free();
        houseOld = null;
        dirty = true;
      }
    }
    if (pt < 1) {
      pt = J ? 1 : Math.min(1, pt + dt / 1.9);
      if (pt >= 1) {
        placeOld?.free();
        placeOld = null;
        dirty = true;
      }
    }
    if (rt < 1) rt = J ? 1 : Math.min(1, rt + dt / 1.1);
    if (ghost) ghostT = J ? 1 : Math.min(1, ghostT + dt / 0.4);
    if (mail) {
      mail.t = J ? 1 : Math.min(1, mail.t + dt / 1.8);
      if (mail.t >= 1) land();
    }
    if (lanterns && time > lanternsFor) {
      lanterns.free();
      lanterns = null;
    }
    uy = J ? 0 : near0(uy, held ? uy : leanX * 0.05, 2.5, dt);
    up = J ? 0 : near0(up, leanY * 0.018, 2.5, dt);
    if (!held) {
      ty = J ? 0 : near0(ty, 0, 1.1, dt);
      tp = J ? 0 : near0(tp, 0, 1.1, dt);
    }
    let changed = false;
    for (const slot of slots.values()) {
      const i = slot * 12;
      for (let k = 0; k < 8; k++) {
        let t = to3[i + k]!;
        if (k === 3) {
          now3[i + 3] = slot * 0.37;
          continue;
        }
        // A room that is switching on flickers.
        if (k === 0 && to3[i + 3] && !J) t = 0.35 + 0.3 * Math.sin(time * 7 + slot);
        const v = J ? t : near0(now3[i + k]!, t, k < 3 ? 7 : 6, dt);
        if (v !== now3[i + k]) {
          now3[i + k] = v;
          changed = true;
          if (k === 4 || k === 5) dirty = true;
        }
      }
    }
    if (changed || !uploaded) {
      texels?.put(now3);
      uploaded = true;
    }
    settling = changed && !laid.some((q) => q.spec?.glow === 'starting');

    size();
    V = view(cam, YAW + ty + uy, TILT + tp + up);
    const t0 = win.performance.now();
    shot(target!, V);
    stamps.push(now);
    while (stamps.length && now - stamps[0]! > 1000) stamps.shift();
    hooks.moved();
    if (R.soft) {
      R.wait();
      if (win.performance.now() - t0 > 1600 && ++slowSoft > 3) {
        hooks.lost();
        return;
      }
    }
    // If pictures take too long, draw them a little smaller. Never the other way round.
    if (++seen > 40 && !R.soft) gaps.push(gap);
    if (gaps.length > 24) {
      gaps.sort((x, y) => x - y);
      const middle = gaps[12]!;
      gaps = [];
      slowRuns = middle > 46 ? slowRuns + 1 : 0;
      if (slowRuns > 1 && res > 0.5 && softened++ < 8) {
        res = Math.max(0.5, res * 0.82);
        slowRuns = 0;
      }
    }
    if (!J || ++stillFrames < 3 || move) raf = win.requestAnimationFrame(tick);
  }

  function land(): void {
    if (!mail) return;
    const flight = mail;
    mail = null;
    flight.mesh.free();
    flight.st.free();
    flight.done();
  }

  return {
    kind: 'solid',
    show(next) {
      state = next;
      sync(next);
      wake();
    },
    project(x, y, z) {
      return V ? proj(V, x, -y, z) : [0, 0];
    },
    pick(px, py): Pick | null {
      if (!V || !state) return null;
      const m = state.model;
      if (balloonPos) {
        const a = proj(V, balloonPos[0], balloonPos[1] + 100, balloonPos[2]);
        if (Math.hypot(px - a[0], py - a[1]) < cam.s * 75) return { kind: 'balloon', id: '' };
      }
      if (state.view.at === 'street') {
        if (eased.fold <= 0.6) return null;
        let best: Pick | null = null;
        let distance = 1e9;
        for (const q of isles) {
          const a = proj(V, q.x, q.y + (q.rise - 60) * 0.3 * q.scale, q.z);
          const b = proj(V, q.x + q.reach * q.scale, q.y, q.z);
          const r = Math.max(26, Math.hypot(b[0] - a[0], b[1] - a[1]) * 1.05);
          const d = Math.hypot(px - a[0], py - a[1]);
          if (d < r && d < distance) {
            distance = d;
            best = { kind: 'island', id: q.spec.id };
          }
        }
        if (best) return best;
        const a = proj(V, m.width / 2, m.height * 0.4);
        const b = proj(V, m.width / 2 + reach(m.spec.world.house, m.width), 0);
        return Math.hypot(px - a[0], py - a[1]) < Math.abs(b[0] - a[0]) ? { kind: 'home', id: '' } : null;
      }
      if (state.view.at === 'cellar') {
        const [x, y] = ray(V, px, py, -56);
        const found = pickAt(state, x, -y);
        if (found?.kind === 'part') return found;
      }
      if (eased.hinge <= 0.6) return null;
      const [x, y] = ray(V, px, py, -6);
      const found = pickAt(state, x, -y);
      return found?.kind === 'room' ? found : null;
    },
    lean(x, y) {
      leanX = x;
      leanY = y;
      wake();
    },
    setRunning(next) {
      running = next;
      if (!next && raf) {
        win.cancelAnimationFrame(raf);
        raf = 0;
      }
      if (next) wake();
    },
    thumbnail: (thumb: ThumbSpec, w, h) => pictures.make(thumb, w, h),
    async picture(w, h) {
      if (!state || !house || !place) return pictures.make({ type: 'world', world: { house: 'town', place: 'hills', light: 'night' } }, w, h);
      const m = state.model;
      const box: [number, number, number, number] = [-90, -m.height - m.roof - 60, m.width + 90, 90];
      const s = Math.min(w / (box[2] - box[0]), h / (box[3] - box[1]));
      const c: Cam = { x: (box[0] + box[2]) / 2, y: -(box[1] + box[3]) / 2, s, sx: 0, sy: 0 };
      const T = R.target(w, h);
      dirty = true;
      const bitmap = pictures.capture(w, h, (fb) => shot(T, viewOf(c, w, h, YAW, TILT), { fb, w, h }), 'image/jpeg');
      T.free();
      dirty = true;
      wake();
      return bitmap;
    },
    send(roomId, islandId) {
      const q = isles.find((i) => i.spec.id === islandId);
      const room = state?.model.rooms.find((r) => r.id === roomId);
      if (!q || !room || quiet()) return Promise.resolve();
      return new Promise<void>((done) => {
        land();
        const st = R.state(1);
        st.put(new Float32Array([1, 0, 1, 0, 0, 1, 0, 0, 0, 0, room.w, 0]));
        mail = {
          mesh: roomMesh(R, [{ g: buildRoom({ id: room.id, kind: room.spec!.kind }, room.w, false, icons.slot(room.spec!.iconUrl)), x: 0, y: 0, room: 0 }]),
          st,
          a: [room.x, room.floor * FLOOR_HEIGHT + 4, 40],
          b: [q.x - (room.w / 2) * q.scale, q.y + (q.rise - 60) * 0.4 * q.scale, q.z + 60],
          s: q.scale,
          t: 0,
          room: roomId,
          done,
        };
        moved.add(roomId);
        lightRooms(state!, new Set());
        wake();
      });
    },
    travel(islandId) {
      const q = isles.find((i) => i.spec.id === islandId);
      if (!q || quiet() || !state) return Promise.resolve();
      const box: [number, number, number, number] = [
        q.x - (q.width / 2) * q.scale - 70 * q.scale,
        -(q.y + (q.rise + 20) * q.scale),
        q.x + (q.width / 2) * q.scale + 70 * q.scale,
        -(q.y - 30 * q.scale),
      ];
      const f = framing(box, frameRect(width(), height(), state.panel, state.view, state.items.length));
      flying = q;
      from = { ...cam };
      goal = { s: f.s, x: f.x, y: -f.y, sx: (f.px / width()) * 2 - 1, sy: 1 - (f.py / height()) * 2 };
      goalBase = '';
      ct = 0;
      cd = 1;
      wake();
      return new Promise<void>((done) => {
        later(() => {
          arriving = q;
          done();
          // If the caller keeps this house after all, let the camera go back to it.
          later(() => {
            if (arriving !== q) return;
            arriving = null;
            flying = null;
            goal = null;
            if (state) aim(state, state.view);
            wake();
          }, 4000);
        }, 1000);
      });
    },
    celebrate() {
      if (quiet() || !state) return;
      const m = state.model;
      const q = rng(hash(String(Math.round(time))));
      const list: number[] = [];
      for (let i = 0; i < 70; i++)
        list.push(m.width / 2 + (q() - 0.5) * (m.width + 700), 6 + q() * 30, -260 + q() * 420, q(), 7, 7 + q() * 6, 620, 2.2 + q() * 1.6);
      lanterns?.free();
      lanterns = R.air(list);
      lanternsFor = time + 20;
      wake();
    },
    stats() {
      const tris = [...chunks.values()].reduce((n, c) => n + c.mesh.tris, 0) + (house?.walls.tris ?? 0) + (place ? [place.ground, ...place.plants].reduce((n, p) => n + p.tris, 0) : 0);
      return {
        renderer: 'solid',
        fps: stamps.length > 1 ? Math.round(((stamps.length - 1) * 1000) / Math.max(1, stamps[stamps.length - 1]! - stamps[0]!)) : 0,
        scale: res,
        width: target?.w ?? 0,
        height: target?.h ?? 0,
        triangles: Math.round(tris),
        rooms: state?.model.rooms.length ?? 0,
        islands: isles.length,
        still: !moving(),
        view: state?.view.at ?? 'front',
      };
    },
    dispose() {
      if (gone) return;
      gone = true;
      if (raf) win.cancelAnimationFrame(raf);
      for (const t of timers) clearTimeout(t);
      timers.clear();
      land();
      icons.dispose();
      pictures.dispose();
      for (const c of chunks.values()) c.mesh.free();
      chunks.clear();
      dropGhost();
      dropIsles();
      for (const piece of [house, houseOld, place, placeOld, cellar, pipes, annex, lanterns, texels, target, bal, rabbit]) piece?.free();
      R.dispose();
    },
  };
}

