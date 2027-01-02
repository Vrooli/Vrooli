/** One solid room, built from its id and kind. */
import { Geo, MAT, type Block } from '../gl/geo.js';
import { hash, mix, pickOf, rng } from '../hash.js';
import { tone } from '../color.js';
import { FLOOR, PAPER, WALL, type Tenant } from '../flat/furniture.js';
import { HALL, YOURS } from '../layout.js';
import { INK, LAMP, LIN, PAL, ROOM, WOOD, WOOD2, type Hat } from './palette.js';
import { G1, GLS, KIT, LOGM, MET, W3 } from './props.js';
import { robot } from './robot.js';

/* The app's own mark on a plate: its picture from the atlas, or a crest made from its id. */
function mark(b: Geo, tenant: Tenant, atlas: number | undefined, x: number, y: number, A: string[]) {
  b.box(x - 2, y - 2, 0, 28, 28, 2.5, INK, { r: 1.2 });
  if (atlas !== undefined) {
    const z = 3.1;
    const s = 24;
    // The colour of these four corners carries the slot and the position inside it.
    const code = (u: number, v: number) => '#' + [atlas, u * 255, v * 255].map((n) => n.toString(16).padStart(2, '0')).join('');
    const corners = ([[0, 0], [1, 0], [1, 1], [0, 1]] as const).map(([u, v]) => b.v(x + u * s, y + v * s, z, 0, 0, 1, code(u, v), MAT.icon));
    b.quad(corners[0]!, corners[1]!, corners[2]!, corners[3]!);
    return;
  }
  const q = rng(hash(tenant.id + 'crest'));
  const colours = A.filter((k) => !['#F6E9D2', '#FFCF70', '#8DF0DC'].includes(k)).concat('#35508F', '#C4574B').slice(0, 2);
  const u = 24 / 7;
  const [a, c] = mix(q, colours) as [string, string];
  b.box(x, y, 2, 24, 24, 0.8, LIN, { r: 0 });
  for (let j = 0; j < 5; j++) {
    for (let i = 0; i < 3; i++) {
      if (q() > 0.45) {
        const k = q() > 0.75 ? c : a;
        b.box(x + u * (1 + i), y + 24 - u * (2 + j), 2.7, u + 0.05, u + 0.05, 1, k, { r: 0 });
        if (i < 2) b.box(x + u * (5 - i), y + 24 - u * (2 + j), 2.7, u + 0.05, u + 0.05, 1, k, { r: 0 });
      }
    }
  }
}

/**
 * One finished room. `lo`: fewer corners, for a house with hundreds. `atlas`: the slot holding the
 * app's own picture, when it has one. The same id and kind give the same room on every computer.
 */
export function buildRoom(tenant: Tenant, width: number, lo: boolean, atlas?: number): Block {
  const id = tenant.id;
  const w = width;
  const b = new Geo(lo ? 1500 : 9000);
  b.lo = lo ? 1 : 0;
  const own = id.startsWith('~bare') ? OWN_ROOMS.bare : OWN_ROOMS[id];
  if (own) {
    own(b, w);
    return b.done();
  }
  const h = 104, q = rng(hash(id)), K = ROOM[tenant.kind] || ROOM.study, [wa, wb, ...A0] = pickOf(q, PAL), A = mix(q, A0), y = h - 7, flip = q() > .5, paper = Math.floor(q() * PAPER.length), boards = pickOf(q, [WOOD2, '#6B4A3A', '#5C5478', '#A8653A']);
  if (flip) {
    b.push().mul([-1, 0, 0, w, 0, 1, 0, 0, 0, 0, 1, 0]);
  }
  shell3(b, w, wa, wb, paper, boards);
  b.keep = lo ? 0 : 1;
  const mu = pickOf(q, K.must.split(' ')), items = [mu];
  let used = FLOOR[mu]!.w + 34;
  for (const n of mix(q, [...K.may.split(' '), ...K.must.split(' ')].filter(n => n !== mu))) {
    if (used + FLOOR[n]!.w + 7 <= w - 16 && items.length < 4) {
      items.push(n);
      used += FLOOR[n]!.w + 7;
    }
  }
  const spare = Math.max(0, w - 14 - used), gap = spare / (items.length + 1), line = mix(q, items), at = Math.floor(q() * (line.length + 1));
  let x = 7 + gap * .5;
  const sky: number[] = Array(Math.ceil(w) + 1).fill(y), put: [string, number][] = [], who = () => { put.push(['', x + 17]); for (let i = 0 | x; i < Math.min(w, x + 34); i++) {
    sky[i] = y - 58;
  } x += 34 + gap * .35; };
  line.forEach((n, i) => { if (i === at) {
    who();
  } put.push([n, x]); for (let k = Math.max(0, x - 1 | 0); k < Math.min(w, x + FLOOR[n]!.w + 2); k++) {
    sky[k] = Math.min(sky[k], y - FLOOR[n]!.h);
  } x += FLOOR[n]!.w + 7 + gap * .65; });
  if (at === line.length) {
    who();
  }
  const hang = (W: number, H: number, f: (g: Geo) => void, top0 = 9) => { const n: [number, number][] = []; for (let i = 5; i + W < w - 4; i += 3) {
    const t = Math.min(...sky.slice(i, i + W + 1));
    if (t - H - 5 >= top0) {
      n.push([i, Math.min(top0 + (t - H - 5 - top0) * .45, 22)]);
    }
  } if (!n.length) {
    return;
  } const [i, t] = pickOf(q, n); for (let k = Math.max(0, i - 5); k < Math.min(w, i + W + 5); k++) {
    sky[k] = -99;
  } b.at(i, h - t - H, -RD, f); };
  hang(24, 24, g => { if (flip) {
    g.push().mul([-1, 0, 0, 24, 0, 1, 0, 0, 0, 0, 1, 0]);
  } mark(g, tenant, atlas, 0, 0, A); if (flip) {
    g.pop();
  } });
  for (const n of mix(q, K.wall.split(' '))) {
    hang(WALL[n]!.w, WALL[n]!.h, g => W3[n]!(g, A, q));
  }
  const free = [];
  for (let i = 14; i < w - 14; i++) {
    if (Math.min(...sky.slice(i - 13, i + 14)) > 40) {
      free.push(i);
    }
  }
  b.keep = 0;
  if (free.length) {
    pend3(b, pickOf(q, free), h - (12 + q() * 8), A[1]!);
  }
  b.keep = lo ? 0 : 1;
  if (q() > .35) {
    b.blob(w * .5, 1, -26, w * .3, 1.100, 17, A[0]!, { n: 22 });
  }
  const sh = Math.floor(q() * 3), ey = Math.floor(q() * 2), bk = pickOf(q, A), sc = .9 + q() * .16, hat = q() > .25 ? K.hat : pickOf<Hat>(q, ['mast', 'two', 'bow', 'cap']);
  for (const [n, X] of put) {
    if (n) {
      b.at(X, 0, -RD + 8 + q() * 7, (g: Geo) => KIT[n]!(g, A, q));
    }
    else {
      b.keep && b.solids.push([X - 11, 0, -37, X + 11, 45, -17]);
      b.at(X, 1, -27, (g: Geo) => { g.ry((flip ? -1 : 1) * (.15 + q() * .35) * (X > w / 2 ? -1 : 1)); robot(g, bk, K.pose === 'type' ? 'hold' : K.pose, sc, sh, ey, hat, A.find(k => k !== bk) || '#E8694F'); });
    }
  }
  if (!lo) b.settle();
  if (flip) b.pop();
  return b.done();
}

/** How deep a room is. */
export const RD = 84;

/* Walls, floor and ceiling. Cut fine enough to hold soft shadows. */
function shell3(b: Geo, w: number, wa: string, wb: string, paper: number, floor: string) {
  const n = b.lo ? 3 : Math.max(8, Math.round(w / 9)), h = 104, k = b.lo ? 2 : 8;
  b.sheet([0, 34, -RD], [w, 0, 0], [0, h - 34, 0], n, k, [0, 0, 1], wa, MAT.paper + paper);
  b.sheet([0, 0, -RD], [w, 0, 0], [0, 34, 0], n, k >> 1 || 1, [0, 0, 1], wb, MAT.matte);
  for (const [x, s] of [[0, 1], [w, -1]] as const) {
    b.sheet([x, 34, -RD], [0, 0, RD], [0, h - 34, 0], k, k, [s, 0, 0], wa, MAT.paper + paper);
    b.sheet([x, 0, -RD], [0, 0, RD], [0, 34, 0], k, k >> 1 || 1, [s, 0, 0], wb);
  }
  b.sheet([0, 0, -RD], [w, 0, 0], [0, 0, RD], n, k, [0, 1, 0], floor, MAT.boards);
  b.sheet([0, h, -RD], [w, 0, 0], [0, 0, RD], 2, 2, [0, -1, 0], tone(wa, .9));
  b.box(0, 33, -RD, w, 2.500, 1.800, '#F6EEE2', { r: .4 });
  b.box(0, 0, -RD, w, 4, 1.500, tone(wb, .8), { r: .4 });
}

function pend3(b: Geo, x: number, h: number, k: string) { b.cyl(x, h, -34, .6, 104 - h, INK); b.at(x, h - 9, -34, (g: Geo) => g.lathe([[13, 0], [11, 5], [3, 11], [1, 12]], 16, k)); b.ball(x, h - 7.500, -34, 4.600, '#FFF1C4', { ...G1, free: 1 }); }

/* Rooms that belong to the house. */
const OWN_ROOMS: Record<string, (b: Geo, w: number) => void> = {
  [HALL](b, w) { shell3(b, w, '#F2C9A6', '#D9A27B', 1, WOOD2); b.keep = 1; for (let i = 0; i < 7; i++) {
    b.box(w - 10 - (6 - i) * 0 - (i + 1) * 9 + 0, 0, -RD + 4, 9, 11 * (7 - i), 34, i % 2 ? '#A8653A' : WOOD, LOGM);
  } b.box(8, 0, -RD, 32, 64, 3, INK); b.box(11, 2, -RD + 2, 26, 59, 2, '#2F8288'); b.box(16, 34, -RD + 3.500, 16, 18, 1, '#BFE4EA', GLS); b.ball(33, 28, -RD + 6, 2.200, LAMP, MET); b.blob(26, 1, -52, 20, 1, 12, '#7A5290', { n: 20 }); b.cyl(w - 14, 0, -20, 5, 20, '#2F8288', { r2: 6.500 }); b.rod([w - 14, 16, -20], [w - 10, 46, -24], 1.200, INK); b.rod([w - 15, 16, -21], [w - 20, 42, -18], 1.200, '#C94F38'); pend3(b, w * .5, 84, '#2F8288'); b.settle(); },
  [YOURS](b, w) { shell3(b, w, '#A9B4C9', '#8E9AB3', 3, WOOD2); b.keep = 1; const A = ['#5D7BA8', '#FFCF70', '#35508F'], q = rng(5); b.at(46, 0, -RD + 10, (g: Geo) => KIT.sofa(g, A, q)); b.at(w - 34, 0, -RD + 10, (g: Geo) => KIT.lamp(g, A, q)); b.at(8, 0, -RD + 12, (g: Geo) => KIT.plant(g, ['#E8694F'], q)); b.at(56, 58, -RD, (g: Geo) => W3.pic(g, ['#2F7657', '#FFCF70'], () => .9)); b.at(92, 56, -RD, (g: Geo) => W3.tall(g, ['#E8694F', '#FFCF70', '#80589A'], () => .9)); b.blob(w * .52, 1, -28, 44, 1.100, 17, '#E29A94', { n: 24 }); b.at(w * .5, 0, -32, (g: Geo) => { g.cyl(0, 10, 0, 15, 2.500, WOOD, { n: 20 }); g.cyl(0, 0, 0, 2.500, 10, WOOD2); g.cyl(-5, 12.500, 2, 3, 6, '#FFFFFF'); g.box(2, 12.500, -4, 10, 2, 8, '#E8694F'); }); b.settle(); },
  bare(b, w) { shell3(b, w, '#5A5580', '#4E4972', 0, '#403A63'); if (w > 70) {
    b.box(w / 2 - 14, 52, -RD, 28, 32, 2, '#6F6A96');
    b.box(w / 2 - 11.500, 54.500, -RD + 1.800, 23, 27, .6, '#26305C', GLS);
  } if (w > 100) {
    b.box(14, 0, -RD + 10, 22, 17, 18, '#8A84B0');
    b.box(18, 17, -RD + 13, 17, 13, 14, '#7C7699');
  } },
};

