/** The standing pieces of the picture, built for the graphics chip. Each can be freed. */
import { HOUSES, SHAPES3, pitch, type Cell } from '../art/houses.js';
import { MACH } from '../art/machines.js';
import { PLACES, PLANTS, type Mover, type PlaceStyle } from '../art/places.js';
import { G1, MET } from '../art/props.js';
import { RD } from '../art/room.js';
import { INK, LAMP } from '../art/palette.js';
import { blend } from '../color.js';
import { Geo, MAT, join, type Block } from '../gl/geo.js';
import type { Air, Mesh, Renderer } from '../gl/renderer.js';
import { roofHeight } from '../scene/roof.js';
import { FLOOR_HEIGHT } from '../layout.js';
import { itemAwake, itemTrouble, partX, type CellarItem } from '../scene/cellar.js';
import type { HouseId, PartSpec, PlaceId, Shape } from '../types.js';
import { ANNEX, type Room } from '../scene/model.js';

export const lerp = (a: number, b: number, t: number): number => a + (b - a) * t;
export const ease = (t: number): number => (t < 0.5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2);

function terrain(R: Renderer, P: PlaceStyle, hw: number, far: number, small: boolean): Mesh {
  const b = new Geo(9000);
  const n = small ? 56 : Math.min(300, 132 + Math.round(hw / 8));
  const radii = [0];
  const near = hw + (small ? 0 : 420);
  const k = small ? 9 : 24;
  for (let i = 1; i <= k; i++) radii.push((near * i) / k);
  const m = small ? 12 : 34;
  for (let i = 1; i <= m; i++) radii.push(near * Math.pow(far / near, i / m));
  const rows = radii.map((r) => {
    const row: number[] = [];
    for (let j = 0; j <= n; j++) {
      const a = (j / n) * Math.PI * 2;
      const x = Math.cos(a) * r;
      const z = Math.sin(a) * r;
      const y = P.h(x, z, hw);
      const e = Math.max(4, r * 0.012);
      row.push(b.v(x, y, z, (P.h(x - e, z, hw) - P.h(x + e, z, hw)) / e / 2, 1, (P.h(x, z - e, hw) - P.h(x, z + e, hw)) / e / 2, P.c(x, z, y, hw), P.ground ?? MAT.terrain));
    }
    return row;
  });
  for (let i = 0; i + 1 < rows.length; i++)
    for (let j = 0; j < n; j++) b.quad(rows[i]![j]!, rows[i + 1]![j]!, rows[i + 1]![j + 1]!, rows[i]![j + 1]!);
  return R.mesh(b.done());
}

export interface PlaceScene {
  id: PlaceId;
  style: PlaceStyle;
  /** Half the width of the house it was made for. */
  hw: number;
  ground: Mesh;
  plants: Mesh[];
  sea: Mesh | null;
  extra: Mesh | null;
  water: Mesh | null;
  movers: { mesh: Mesh; at: Mover['at'] }[];
  /** Small things in the air, by hour. */
  air(light: 'night' | 'dusk' | 'day'): Air | null;
  free(): void;
}

const shift = (a: number[], x: number): number[] => a.map((v, i) => (i % 8 === 0 ? v + x : v));

/** `island`: the reach of a small island standing for another computer; 0 for the place around home. */
export function buildPlace(R: Renderer, id: PlaceId, hw: number, island = 0): PlaceScene {
  const style = PLACES[id] ?? PLACES.hills;
  const limit = island || 1e9;
  const far = island ? island * 1.9 + 62 : hw + 5600;
  const all: Mesh[] = [];
  const keep = <T extends Mesh>(m: T): T => {
    all.push(m);
    return m;
  };
  const ground = keep(terrain(R, style, hw, far, island > 0));
  const shapes = new Map<string, Block>();
  const shape = (name: string): Block => {
    let made = shapes.get(name);
    if (!made) {
      const [plant, a, b] = name.split(':');
      made = PLANTS[plant!]!(a, b);
      shapes.set(name, made);
    }
    return made;
  };
  const standing = (name: string, d: Float32Array): Float32Array | null => {
    const out: number[] = [];
    const flies = /^(fish|bird)/.test(name);
    for (let i = 0; i < d.length; i += 8) {
      const x = d[i]!;
      const z = d[i + 2]!;
      if (island && (flies || Math.hypot(x, z) > limit - 14)) continue;
      out.push(x, d[i + 1]! + (flies ? 0 : style.h(x, z, hw)), z, d[i + 3]!, d[i + 4]!, d[i + 5]!, d[i + 6]!, d[i + 7]!);
    }
    return out.length ? new Float32Array(out) : null;
  };
  const plants: Mesh[] = [];
  for (const [name, d] of style.plants(hw)) {
    const where = standing(name, d);
    if (where) plants.push(keep(R.mesh(shape(name), where)));
  }
  const sea = style.sea && !island ? keep(R.mesh(shape('cloud'), style.sea(hw))) : null;
  let extra: Mesh | null = null;
  let ownAir: number[] = [];
  if (!island) {
    const b = new Geo(4000);
    style.extra(b, hw);
    extra = keep(R.mesh(b.done()));
    ownAir = b.air;
  }
  const movers = (!island && style.movers ? style.movers(hw) : []).map((q) => ({ mesh: keep(R.mesh(q.g)), at: q.at }));
  let water: Mesh | null = null;
  if (style.water) {
    const b = new Geo(3000);
    const n = island ? 40 : 72;
    const M = island ? 6 : 46;
    const rows: number[][] = [];
    for (let i = 0; i <= M; i++) {
      const r = island ? (island * i) / M : Math.pow(i / M, 2.2) * (hw + 5200);
      rows.push(
        Array.from({ length: n + 1 }, (_, j) => {
          const a = (j / n) * Math.PI * 2;
          return b.v(Math.cos(a) * r, island ? style.water!.level : 0, Math.sin(a) * r, 0, 1, 0, style.water!.b, MAT.glass);
        }),
      );
    }
    for (let i = 0; i < M; i++) for (let j = 0; j < n; j++) b.quad(rows[i]![j]!, rows[i + 1]![j]!, rows[i + 1]![j + 1]!, rows[i]![j + 1]!);
    water = keep(R.mesh(b.done()));
  }
  const air = new Map<string, Air | null>();
  return {
    id,
    style,
    hw,
    ground,
    plants,
    sea,
    extra,
    water,
    movers,
    air(light) {
      let made = air.get(light);
      if (made === undefined) {
        // Things in the air are placed about the middle; the house's middle is at hw.
        const list = [...style.air(hw, light), ...ownAir];
        made = list.length ? R.air(shift(list, hw)) : null;
        air.set(light, made);
      }
      return made;
    },
    free() {
      for (const m of all) m.free();
      for (const a of air.values()) a?.free();
    },
  };
}

export interface HouseScene {
  kind: HouseId | 'shop' | 'door';
  width: number;
  /** Height of the walls, and how high the roof stands over them. */
  height: number;
  top: number;
  walls: Mesh;
  /** The front with its doors, which opens. */
  front: Mesh | null;
  air(): Air | null;
  free(): void;
}

export function buildHouse(R: Renderer, kind: HouseId | Exclude<Shape, 'house' | 'cabin'>, width: number, floors: number, cells: Cell[], small: boolean): HouseScene {
  const b = new Geo(9000);
  b.lo = small ? 1 : 0;
  const built = kind === 'shop' || kind === 'door';
  const style = built ? null : (HOUSES[kind] ?? HOUSES.town);
  if (style) style.build(b, width, floors * FLOOR_HEIGHT, cells);
  else SHAPES3[kind as 'shop' | 'door'](b);
  const walls = R.mesh(b.done());
  let front: Mesh | null = null;
  if (style) {
    const c = new Geo(3000);
    c.lo = width > 900 ? 1 : 0;
    style.front(c, width, floors * FLOOR_HEIGHT);
    front = R.mesh(c.done());
  }
  let air: Air | null = null;
  return {
    kind,
    width,
    height: style ? floors * FLOOR_HEIGHT : 180,
    top: style ? roofHeight(kind as HouseId, width, floors) : 240,
    walls,
    front,
    air() {
      if (!air && b.air.length) air = R.air(b.air);
      return air;
    },
    free() {
      walls.free();
      front?.free();
      air?.free();
    },
  };
}

export interface CellarScene {
  mesh: Mesh;
  air: Air;
  free(): void;
}

/** The ground cut open under the house. */
export function buildCellar(R: Renderer, items: readonly CellarItem[], width: number): CellarScene {
  const b = new Geo(6000);
  const w = width;
  const D = FLOOR_HEIGHT;
  const E = '#8A5E48';
  const ex = 5200;
  b.sheet([-ex, -1500, 2], [ex, 0, 0], [0, 1500, 0], 20, 8, [0, 0, 1], E, MAT.earth);
  b.sheet([w, -1500, 2], [ex, 0, 0], [0, 1500, 0], 20, 8, [0, 0, 1], E, MAT.earth);
  b.sheet([0, -1500, 2], [w, 0, 0], [0, 1500 - D - 30 + 18, 0], 10, 6, [0, 0, 1], E, MAT.earth);
  b.box(-6, -12, -RD, w + 12, 12, RD + 5, '#8A84B0', { m: MAT.stone });
  b.box(-6, -D - 12, -RD, w + 12, 9, RD + 5, '#6F6A96', { m: MAT.stone });
  for (const x of [-6, w - 3]) b.box(x, -D - 6, -RD, 9, D - 4, RD + 5, '#8A84B0', { m: MAT.stone });
  b.sheet([3, -D - 3, -RD + 1], [w - 6, 0, 0], [0, D - 9, 0], 14, 5, [0, 0, 1], '#5C5478', MAT.stone);
  b.sheet([3, -D - 3, -RD + 1], [w - 6, 0, 0], [0, 0, RD], 14, 4, [0, 1, 0], '#4A4268', MAT.stone);
  b.rod([4, -22, -30], [w - 4, -22, -30], 3, '#8A84B0', { ...MET, n: 8 });
  for (const item of items) {
    const on = itemAwake(item);
    const bad = itemTrouble(item);
    const colour = on ? item.colour : blend(item.colour, '#3A3160', 0.66);
    const x = item.x;
    b.rod([x + 24, -22, -30], [x + 24, -48, -30], 2, '#8A84B0', { ...MET, n: 6 });
    b.at(x, -D - 3, -56, (g) => {
      (MACH[item.machine] ?? MACH.whole!)(g, colour, on);
      // A small red lamp over a machine that is in trouble.
      if (bad) g.ball(24, 82, 16, 5, '#FF5A45', { m: MAT.pulse });
    });
  }
  for (let x = 70; x < w; x += 170) {
    b.cyl(x, -30, -14, 0.7, 16, INK);
    b.at(x, -36, -14, (g) => g.lathe([[9, 0], [3, 9]], 12, '#2F8288'));
    b.ball(x, -36, -14, 3.4, '#FFF1C4', G1);
    b.air.push(x, -37, -12, 0.5, 6, 60, 0, 1);
  }
  const mesh = R.mesh(b.done());
  const air = R.air(b.air);
  return {
    mesh,
    air,
    free() {
      mesh.free();
      air.free();
    },
  };
}

/** Pipes from one or more parts up to the rooms that use them. */
export function buildPipes(R: Renderer, parts: readonly PartSpec[], items: readonly CellarItem[], rooms: readonly Room[], cut: boolean): Mesh | null {
  if (!parts.length) return null;
  const b = new Geo(1500);
  type P = [number, number, number];
  for (const part of parts) {
    const off = cut || part.glow === 'off';
    const material = off ? 0 : MAT.flow;
    const from = partX(items, part.id);
    const line = (points: P[], colour: string) => {
      let n = 0;
      for (let i = 0; i + 1 < points.length; i++) {
        const a = points[i]!;
        const c = points[i + 1]!;
        const length = Math.hypot(c[0] - a[0], c[1] - a[1], c[2] - a[2]);
        const steps = Math.max(1, Math.round(length / 16));
        for (let j = 0; j < steps; j++) {
          const at = (t: number): P => [lerp(a[0], c[0], t), lerp(a[1], c[1], t), lerp(a[2], c[2], t)];
          b.flow((n++ * 2) % 16);
          b.rod(at(j / steps), at((j + 1) / steps), 3.2, colour, { m: material, n: 8 });
        }
        b.flow(0);
        b.ball(...c, 3.9, colour, { m: material, n: 8, free: 1 });
      }
    };
    const users = rooms.filter((q) => part.users.includes(q.id));
    if (users.length > 8) line([[from, -52, -28], [from, -6, 12], [from, 2, 12]], off ? '#8A84B0' : '#FFD777');
    else
      users.forEach((q, i) => {
        const colour = off ? '#8A84B0' : part.needs?.includes(q.id) ? '#FFC24F' : '#5FE8CF';
        const x = q.x + 7;
        const z = 9 + i * 0.6;
        const up = q.floor * FLOOR_HEIGHT + 18;
        line([[from, -52, -28], [from, -18, z], [from, -7, z], [x, -7, z], [x, up, z], [x + 13, up, z - 14]], colour);
        b.ball(x + 13, up, z - 14, 5.5, colour, { m: off ? 0 : MAT.pulse });
      });
  }
  return b.ni ? R.mesh(b.done()) : null;
}

/** The gadget house beside the house: what was found inside this computer. */
export function buildAnnex(R: Renderer): Mesh {
  const b = new Geo(2000);
  b.at(0, 0, -40, (g) => {
    g.box(0, 0, 0, ANNEX.width, 92, 60, '#E2694F', { m: MAT.brick });
    g.box(8, 8, 58, 76, 76, 4, INK);
    g.disc(46, 46, 62, 30, 3, '#3A3160', { n: 26 });
    for (let i = 0; i < 9; i++) {
      g.push().move(46, 46, 65).rz(i * 0.698);
      g.box(4, -3, 0, 24, 8, 2, '#8DF0DC', { m: MAT.pulse });
      g.pop();
    }
    g.disc(46, 46, 65, 7, 4, LAMP, MET);
    pitch(g, -ANNEX.overhang, 88, 47, 122, 7, '#6F5B9E', MAT.tile, -6, 72);
    pitch(g, ANNEX.width + ANNEX.overhang, 88, 45, 122, 7, '#6F5B9E', MAT.tile, -6, 72);
  });
  return R.mesh(b.done());
}

/** The glowing outline of a room that is not here yet. */
export function buildOutline(R: Renderer, x: number, y: number, width: number): Mesh {
  const b = new Geo(400);
  for (const [a, c, w, h] of [[-5, -5, width + 10, 5], [-5, 104, width + 10, 5], [-5, 0, 5, 104], [width, 0, 5, 104]] as const)
    b.box(x + a, y + c, 2, w, h, 5, '#FFCF70', { m: MAT.pulse });
  return R.mesh(b.done());
}

export const roomMesh = (R: Renderer, blocks: { g: Block; x: number; y: number; room: number }[]): Mesh => R.mesh(join(blocks));

