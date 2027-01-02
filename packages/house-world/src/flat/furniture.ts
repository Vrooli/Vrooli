/** Rooms drawn flat, as SVG. The solid rooms use the same widths and heights to decide where things stand. */
import { INK, LAMP, LIN, MINT, PAL, ROOM, WOOD, WOOD2, type Hat, type Pose } from '../art/palette.js';
import { hash, mix, pickOf, rng, type Rng } from '../hash.js';
import { HALL, YOURS } from '../layout.js';
import type { KindId } from '../types.js';

export interface Furniture { w: number; h: number; d: (x: number, y: number, A: string[], q: Rng) => string }
export interface Hanging { w: number; h: number; d: (x: number, y: number, A: string[], q: Rng) => string }
/** What a room needs to know about its app. */
export interface Tenant { id: string; kind: KindId; icon?: string; sockets?: number }

/* Rooms are built, not drawn. room(app) is a pure function of the app's record: the same app gets the same room on every computer.
   To add a kind of room: one row in ROOM. To add an object: one entry in FLOOR or WALL. No app is named in this file. */
type N = number | string;

const r = (x: N, y: N, w: N, h: N, f: string, q = 0, e = '') => `<rect x="${x}" y="${y}" width="${w}" height="${h}" fill="${f}"${q ? ` rx="${q}"` : ''} ${e}/>`;

const c = (x: N, y: N, q: N, f: string, e = '') => `<circle cx="${x}" cy="${y}" r="${q}" fill="${f}" ${e}/>`;

const p = (d: string, f = 'none', e = '') => `<path d="${d}" fill="${f}" ${e}/>`;

const l = (d: string, s: string, w = 2, e = '') => `<path d="${d}" fill="none" stroke="${s}" stroke-width="${w}" stroke-linecap="round" stroke-linejoin="round" ${e}/>`;

export const PAPER = [() => '', (w: number, h: number) => Array.from({ length: Math.ceil(w / 14) }, (_, i) => r(i * 14, 0, 6, h - 36, '#fff', 0, 'opacity=".07"')).join(''), (w: number, h: number) => Array.from({ length: Math.ceil(w / 16) * 4 }, (_, i) => c(8 + (i % Math.ceil(w / 16)) * 16 + (Math.floor(i / Math.ceil(w / 16)) % 2 ? 8 : 0), 9 + Math.floor(i / Math.ceil(w / 16)) * 16, 1.800, '#fff', 'opacity=".16"')).join(''), (w: number, h: number) => l(Array.from({ length: 4 }, (_, i) => `M0 ${14 + i * 15}H${w}`).join(''), '#fff', 1, 'opacity=".14"') + l(Array.from({ length: Math.ceil(w / 20) * 4 }, (_, i) => { const n = Math.ceil(w / 20), y = Math.floor(i / n); return `M${(i % n) * 20 + (y % 2 ? 10 : 0)} ${y * 15 - 1}v15`; }).join(''), '#fff', 1, 'opacity=".14"'), (w: number, h: number) => Array.from({ length: Math.floor(w / 34) }, (_, i) => `<rect x="${5 + i * (w - 6) / Math.floor(w / 34)}" y="6" width="${(w - 6) / Math.floor(w / 34) - 6}" height="${h - 50}" rx="3" fill="none" stroke="#fff" stroke-width="1.500" opacity=".16"/>`).join(''), (w: number, h: number) => l(Array.from({ length: 4 }, (_, j) => 'M0 ' + (14 + j * 15) + Array.from({ length: Math.ceil(w / 9) }, (_, i) => `L${(i + 1) * 9} ${14 + j * 15 + (i % 2 ? 0 : -6)}`).join('')).join(''), '#fff', 1.300, 'opacity=".14"'), (w: number, h: number) => l(Array.from({ length: Math.ceil((w + h) / 18) }, (_, i) => `M${i * 18} 0L${i * 18 - h + 36} ${h - 36}`).join(''), '#fff', 1.200, 'opacity=".12"')];

/* A resident. shape: 0 to 2, eyes: 0 to 2, hat from the kind of room */
const HAT: Record<Hat, (k: string) => string> = { mast: () => l('M0 -43V-48', INK, 2) + c(0, -49.500, 2.500, LAMP), two: () => l('M-6 -43L-9 -49M6 -43L9 -49', INK, 2) + c(-9, -50, 2, LAMP) + c(9, -50, 2, LAMP), chef: () => r(-8, -50, 16, 8, '#fff', 1) + c(-6, -52, 5, '#fff') + c(1, -54, 6, '#fff') + c(7, -51, 4.500, '#fff'), phones: k => l('M-13 -33V-36A13 13 0 0 1 13 -36V-33', INK, 3) + r(-16, -37, 5, 11, k, 2.500) + r(11, -37, 5, 11, k, 2.500), cap: k => p('M-12 -41a12 9 0 0 1 24 0Z', k) + r(8, -43, 11, 3, k, 1.500), hard: k => p('M-13 -40a13 11 0 0 1 26 0Z', '#FFCF70') + r(-16, -42, 32, 3.500, '#E4AE45', 1.500), leaf: () => l('M0 -43V-47', INK, 2) + p('M0 -47q-10 -2 -10 -9q9 0 10 9q1 -9 10 -9q0 7 -10 9', '#57AD7F'), bow: k => p('M0 -44l-9 -5v10Zl9 -5v10Z', k), beret: k => p('M-13 -41q2 -11 15 -10t11 9Z', k) + c(1, -52, 2, k), visor: () => r(-14, -44, 28, 4, '#2F7657', 2), star: () => p('M0 -58l2.500 5 5.500 .8-4 3.900 1 5.500-5-2.600-5 2.600 1-5.500-4-3.900 5.500-.8Z', LAMP) };

function bot(x: number, y: number, k: string, pose: Pose = 'stand', s = 1, shape = 0, eyes = 0, hat: Hat = 'mast', k2 = '#E8694F') {
  const arm = pose === 'wave' ? l('M9 -17Q17 -22 16 -32', k, 4, 'class="wave"') : pose === 'type' ? l('M8 -16Q15 -13 19 -17', k, 4, 'class="tap"') : pose === 'hold' ? l('M8 -16Q15 -13 18 -20', k, 4) + r(13, -29, 11, 9, k2, 2) : l('M9 -17Q14 -12 12 -6', k, 4);
  const legs = pose === 'type' || pose === 'sit' ? l('M-3 -5H7V0', INK, 4) : l('M-4 -4V0M4 -4V0', INK, 4);
  const face = [c(-4, -32.500, 2.200, MINT) + c(5, -32.500, 2.200, MINT), r(-6, -35, 4, 5, MINT, 1) + r(3, -35, 4, 5, MINT, 1), l('M-7 -32q3 -4 6 0M2 -32q3 -4 6 0', MINT, 2)][eyes];
  return `<g transform="translate(${x} ${y}) scale(${s})"><g class="bob">${legs}${r(-9, -21, 18, 17, k, [7, 3, 9][shape])}${pose === 'type' ? '' : l('M-9 -17Q-14 -12 -12 -6', k, 4)}${arm}${r(-13, -43, 26, 22, '#F7F3FF', [9, 4, 11][shape])}${r(-10, -39, 20, 13, INK, [6, 2.500, 6.500][shape])}<g class="blink">${face}</g>${HAT[hat](k2)}</g></g>`;
}

const pend = (x: number, q = 26, k = '#E8694F') => l(`M${x} 0V${q}`, INK, 1.500) + p(`M${x - 13} ${q + 11}Q${x - 12} ${q} ${x} ${q}T${x + 13} ${q + 11}Z`, k) + c(x, q + 12, 4, LAMP);

const plant = (x: number, y: number, s = 1, pot = '#E8694F') => `<g transform="translate(${x} ${y}) scale(${s})">${p('M0 -10Q-14 -16 -13 -32Q-3 -28 0 -10', '#3E8E6A')}${p('M0 -10Q14 -18 11 -36Q0 -28 0 -10', '#57AD7F')}${p('M0 -10Q-4 -28 2 -42Q8 -26 0 -10', '#2F7657')}${p('M-9 -13H9L6 0H-6Z', pot)}</g>`;

const legs2 = (x: number, y: number, w: number, t = 27) => r(x, y - t, w, 4.500, WOOD, 1) + r(x + 4, y - t + 4, 4, t - 4, WOOD2) + r(x + w - 8, y - t + 4, 4, t - 4, WOOD2);

const books = (x: number, y: number, w: number, q: Rng, A: string[], up = 17) => { let s = '', z = x; while (z < x + w - 3) {
  const b = 3.500 + q() * 2.500;
  s += r(z.toFixed(1), (y - (up - 5) - q() * 5).toFixed(1), b.toFixed(1), up, pickOf(q, A), 1).replace(/y="([\d.]+)" width="([\d.]+)" height="\d+"/, (m, a, b) => `y="${a}" width="${b}" height="${(y - a).toFixed(1)}"`);
  z += b + .8;
} return s; };

/* Things that stand on the floor. w: width, h: how high they reach, d(x, floor, colours, chance) */
export const FLOOR: Record<string, Furniture> = {
  desk: { w: 62, h: 60, d: (x, y, A) => legs2(x, y, 62) + r(x + 14, y - 60, 38, 27, INK, 3) + r(x + 30, y - 34, 6, 7, INK) + `<g class="code">${[0, 1, 2, 3].map(i => r(x + 18 + (i % 2) * 4, y - 55 + i * 5, [20, 14, 22, 10][i], 2.500, [MINT, A[0], MINT, A[1]][i], 1, `style="animation-delay:${i * .35}s"`)).join('')}</g>` + r(x + 4, y - 37, 7, 10, A[1], 1.500) },
  screens: { w: 78, h: 66, d: (x, y, A, q) => p(`M${x} ${y}L${x + 6} ${y - 24}H${x + 72}L${x + 78} ${y}Z`, WOOD2) + r(x + 6, y - 24, 66, 5, WOOD) + [0, 1, 2].map(i => r(x + 3 + i * 25, y - 64 + (i % 2 ? -2 : 0), 22, 30, INK, 2) + (i === 1 ? `<g class="spin" style="transform-origin:${x + 39}px ${y - 51}px">${c(x + 39, y - 51, 8, 'none', `stroke="${MINT}" stroke-width="2"`)}${l(`M${x + 39} ${y - 51}V${y - 58}`, A[0], 2)}</g>` : l(`M${x + 6 + i * 25} ${y - 45}l4 -6l4 4l4 -${(4 + q() * 7).toFixed(0)}l3 3`, i ? A[0] : MINT, 2))).join('') + [0, 1, 2, 3, 4].map(i => c(x + 16 + i * 11, y - 13, 2.500, [A[0], A[1], MINT, A[0], A[1]][i], i % 2 ? 'class="pulse"' : '')).join('') },
  tele: { w: 54, h: 50, d: (x, y, A) => l(`M${x + 16} ${y}L${x + 26} ${y - 28}L${x + 38} ${y}M${x + 26} ${y - 28}V${y}`, WOOD2, 3) + `<g transform="rotate(-28 ${x + 26} ${y - 32})">${r(x + 8, y - 37, 38, 10, A[0], 2)}${r(x + 44, y - 39, 9, 14, A[1], 2)}${r(x + 2, y - 35, 8, 6, INK, 1)}</g>` },
  bigshelf: { w: 58, h: 74, d: (x, y, A, q) => r(x, y - 74, 58, 74, WOOD2, 2) + [0, 1, 2].map(i => r(x + 3, y - 71 + i * 24, 52, 20, '#5E3320') + books(x + 5, y - 51 + i * 24, i === 2 && q() > .5 ? 30 : 47, q, [...A, LIN, '#6FB7D6'], 16)).join('') },
  shelf: { w: 36, h: 74, d: (x, y, A, q) => r(x, y - 74, 36, 74, WOOD2, 2) + [0, 1, 2].map(i => r(x + 3, y - 71 + i * 24, 30, 20, '#5E3320') + (i === 1 && q() > .4 ? r(x + 8, y - 39, 12, 8, A[0], 2) + c(x + 26, y - 35, 4, A[1]) : books(x + 5, y - 51 + i * 24, 26, q, [...A, LIN], 16))).join('') },
  cubby: { w: 64, h: 76, d: (x, y, A, q) => r(x, y - 76, 64, 49, WOOD2, 2) + Array.from({ length: 9 }, (_, i) => { const a = x + 4 + (i % 3) * 19.500, b = y - 73 + Math.floor(i / 3) * 15; return r(a, b, 17, 12.500, '#5E3320') + (q() > .35 ? r(a + 2, b + 4, 12, 8, q() > .7 ? A[0] : '#fff', 1) + l(`M${a + 2} ${b + 4}l6 4l6 -4`, '#C9BBA6', 1) : ''); }).join('') + legs2(x, y, 64) },
  counter: { w: 52, h: 40, d: (x, y, A, q) => legs2(x, y, 52) + [0, 1, 2, 3].map(i => r(x + 5 + (i % 2) * 3, y - 31 - i * 3.500, 24, 3, i % 2 ? '#fff' : LIN, 1)).join('') + c(x + 42, y - 31, 4.500, '#fff') + l(`M${x + 40} ${y - 38}q-3 -4 0 -7M${x + 44} ${y - 38}q3 -4 0 -7`, '#fff', 1.500, 'class="steam"') },
  easel: { w: 46, h: 74, d: (x, y, A, q) => l(`M${x + 6} ${y}L${x + 18} ${y - 74}L${x + 34} ${y}M${x + 2} ${y - 22}H${x + 42}`, WOOD2, 3) + r(x + 1, y - 68, 44, 34, '#fff', 1.500) + (q() > .5 ? p(`M${x + 4} ${y - 37}V${y - 47}L${x + 14} ${y - 55}L${x + 22} ${y - 48}L${x + 30} ${y - 57}L${x + 42} ${y - 47}V${y - 37}Z`, A[0]) + c(x + 34, y - 60, 4, A[1]) : c(x + 16, y - 52, 9, A[0]) + r(x + 20, y - 58, 18, 18, A[1], 1, 'opacity=".85"') + p(`M${x + 8} ${y - 38}L${x + 18} ${y - 52}L${x + 28} ${y - 38}Z`, A[2])) },
  paints: { w: 30, h: 14, d: (x, y, A) => [0, 1, 2].map(i => r(x + i * 10, y - 10, 8, 10, A[i], 1.500) + r(x + i * 10 - .5, y - 12, 9, 3, LIN, 1)).join('') },
  camera: { w: 42, h: 66, d: (x, y, A) => l(`M${x + 6} ${y}L${x + 16} ${y - 34}L${x + 27} ${y}`, INK, 3) + r(x + 2, y - 52, 30, 19, INK, 3) + r(x + 31, y - 48, 9, 11, A[0], 1) + `<g class="spin" style="transform-origin:${x + 9}px ${y - 58}px">${c(x + 9, y - 58, 7, '#3A3160')}${r(x + 8, y - 63, 2, 10, A[1])}</g>${c(x + 25, y - 58, 7, '#3A3160')}${c(x + 25, y - 58, 2, A[1])}` },
  player: { w: 58, h: 58, d: (x, y, A) => legs2(x, y, 58) + r(x + 4, y - 37, 50, 10, INK, 2) + `<g class="spin" style="transform-origin:${x + 24}px ${y - 42}px">${c(x + 24, y - 42, 16, '#1B1733')}${c(x + 24, y - 42, 6, A[0])}${c(x + 18, y - 50, 2, '#8A84B0')}</g>` + l(`M${x + 48} ${y - 38}V${y - 56}L${x + 36} ${y - 50}`, LIN, 2.500) },
  speaker: { w: 26, h: 52, d: (x, y, A) => r(x, y - 52, 26, 52, INK, 4) + c(x + 13, y - 16, 9, A[0]) + c(x + 13, y - 16, 4, INK) + c(x + 13, y - 37, 6, A[1], 'class="pulse"') },
  mic: { w: 28, h: 52, d: (x, y) => l(`M${x + 14} ${y}V${y - 30}M${x + 4} ${y - 1}H${x + 24}`, INK, 3) + r(x + 6, y - 52, 16, 24, '#D9D3EA', 8) + l(`M${x + 7} ${y - 44}h14M${x + 7} ${y - 39}h14`, INK, 1.200) + l(`M${x + 2} ${y - 38}Q${x + 2} ${y - 23} ${x + 14} ${y - 23}T${x + 26} ${y - 38}`, INK, 2) },
  stove: { w: 46, h: 60, d: (x, y, A) => r(x, y - 36, 46, 36, '#F7F3FF', 2) + r(x + 7, y - 26, 32, 19, INK, 2) + r(x + 9, y - 24, 28, 15, A[0], 1, 'opacity=".7" class="pulse"') + r(x + 8, y - 49, 24, 12, A[1], 2) + l(`M${x + 14} ${y - 54}q-3 -5 0 -9M${x + 24} ${y - 54}q3 -5 0 -9`, '#fff', 2, 'class="steam"') },
  table: { w: 54, h: 36, d: (x, y, A) => p(`M${x} ${y - 26}h54l-7 7H${x + 7}Z`, WOOD) + r(x + 23, y - 20, 8, 20, WOOD2) + r(x + 15, y - 2, 24, 2.500, WOOD2) + p(`M${x + 10} ${y - 27}a9 7 0 0 0 18 0Z`, A[0]) + c(x + 15, y - 29, 3, A[1]) + c(x + 21, y - 30, 3.500, A[2]) + r(x + 38, y - 34, 6, 8, '#fff', 1) },
  safe: { w: 52, h: 58, d: (x, y, A) => r(x, y - 56, 52, 54, INK, 5) + r(x + 4, y - 52, 44, 46, '#5C6775', 3) + `<g class="spin slow" style="transform-origin:${x + 22}px ${y - 29}px">${c(x + 22, y - 29, 12, A[0])}${l(`M${x + 22} ${y - 39}v20M${x + 12} ${y - 29}h20`, INK, 2.500)}</g>${c(x + 22, y - 29, 3.500, INK)}${r(x + 40, y - 34, 4, 10, LIN, 1)}${r(x + 5, y - 3, 8, 3, INK)}${r(x + 39, y - 3, 8, 3, INK)}` },
  lab: { w: 62, h: 62, d: (x, y, A) => legs2(x, y, 62) + p(`M${x + 10} ${y - 28}L${x + 17} ${y - 46}V${y - 54}h7v8L${x + 31} ${y - 28}Z`, '#ffffffaa') + p(`M${x + 12.500} ${y - 29}L${x + 15} ${y - 36}H${x + 26}L${x + 28.500} ${y - 29}Z`, A[0]) + c(x + 20, y - 58, 2.500, A[0], 'class="steam"') + r(x + 38, y - 44, 18, 3, INK, 1) + [0, 1, 2].map(i => r(x + 39 + i * 6, y - 48, 4, 20, '#ffffffaa', 2) + r(x + 39 + i * 6, y - 48 + [10, 6, 13][i], 4, 20 - [10, 6, 13][i], A[(i + 1) % 3], 2)).join('') },
  greens: { w: 58, h: 46, d: (x, y, A) => r(x, y - 10, 58, 10, WOOD, 1) + l(`M${x} ${y - 5}h58`, WOOD2, 1.500) + plant(x + 12, y - 6, .8, A[0]) + plant(x + 30, y - 6, 1, A[1]) + plant(x + 47, y - 6, .7, A[2]) },
  plant: { w: 26, h: 46, d: (x, y, A, q) => plant(x + 13, y, 1 + q() * .15, A[0]) },
  globe: { w: 34, h: 46, d: (x, y, A) => c(x + 17, y - 29, 14, '#6FB7D6') + p(`M${x + 6} ${y - 33}q8 -6 12 0t9 4q-6 8 -12 6t-9 -10Z`, '#57AD7F') + l(`M${x + 29} ${y - 41}A17 17 0 0 1 ${x + 17} ${y - 12}V${y}M${x + 7} ${y}h20`, INK, 3) },
  press: { w: 72, h: 56, d: (x, y, A) => r(x, y - 52, 46, 40, A[0], 4) + r(x + 6, y - 46, 34, 12, INK, 2) + c(x + 12, y - 20, 6, A[1], 'class="pulse"') + c(x + 34, y - 20, 6, A[1]) + r(x + 4, y - 12, 6, 12, INK) + r(x + 36, y - 12, 6, 12, INK) + p(`M${x + 46} ${y - 34}H${x + 68}V${y - 24}H${x + 46}Z`, '#fff') + [0, 1, 2].map(i => r(x + 52, y - 7 - i * 4, 20, 3.500, i % 2 ? LIN : '#fff', 1)).join('') },
  papers: { w: 28, h: 26, d: (x, y, A) => [0, 1, 2, 3].map(i => r(x + (i % 2) * 2, y - 6 - i * 6, 25, 5.500, [A[0], A[1], LIN, A[2]][i], 1)).join('') },
  crates: { w: 56, h: 50, d: (x, y, A) => ([[0, 0, 27, 22, WOOD], [29, 0, 27, 22, '#D08A54'], [13, -23, 27, 20, A[0]]] as const).map(q => r(x + q[0], y + q[1] - q[3], q[2], q[3], q[4], 1.500) + l(`M${x + q[0]} ${y + q[1] - q[3] / 2}h${q[2]}`, '#00000033', 2) + r(x + q[0] + 9, y + q[1] - q[3] + 3, 9, 5, LIN, 1)).join('') },
  stacks: { w: 66, h: 74, d: (x, y, A, q) => l(`M${x + 1} ${y}V${y - 74}M${x + 65} ${y}V${y - 74}`, INK, 3) + [0, 1, 2].map(i => r(x, y - 3 - i * 25, 66, 3.500, INK, 1) + [0, 1, 2].map(j => { const h = 11 + q() * 8; return r(x + 4 + j * 20.500, (y - 3 - i * 25 - h).toFixed(1), 17, h.toFixed(1), pickOf(q, [...A, WOOD, '#D08A54']), 1.500) + r(x + 9 + j * 20.500, (y - i * 25 - h + 1).toFixed(1), 7, 4, LIN, .8); }).join('')).join('') },
  board: { w: 66, h: 72, d: (x, y, A, q) => r(x, y - 72, 66, 72, INK, 4) + Array.from({ length: 20 }, (_, i) => c(x + 9 + (i % 5) * 12, y - 63 + Math.floor(i / 5) * 11, 2.600, i % 3 ? '#5C6775' : A[0], i % 4 ? '' : 'class="pulse"')).join('') + [0, 1, 2].map(i => l(`M${x + 9 + Math.floor(q() * 2) * 12} ${y - 63 + i * 11}C${x + 14} ${y - 12} ${x + 50} ${y - 12} ${x + 33 + Math.floor(q() * 3) * 12} ${y - 63 + ((i + 1) % 4) * 11}`, A[i], 2.500)).join('') + r(x + 6, y - 14, 54, 4, WOOD, 1) },
  gears: { w: 66, h: 60, d: (x, y, A) => r(x, y - 20, 66, 20, INK, 3) + ([[22, -36, 16, A[0]], [47, -28, 11, A[1]]] as const).map((g, j) => `<g class="spin" style="transform-origin:${x + g[0]}px ${y + g[1]}px">${Array.from({ length: 8 }, (_, i) => `<rect x="${x + g[0] - 3}" y="${y + g[1] - g[2] - 4}" width="6" height="7" fill="${g[3]}" transform="rotate(${i * 45} ${x + g[0]} ${y + g[1]})"/>`).join('')}${c(x + g[0], y + g[1], g[2], g[3])}</g>${c(x + g[0], y + g[1], g[2] * .38, INK)}`).join('') + [0, 1, 2].map(i => c(x + 12 + i * 9, y - 9, 2.500, [MINT, A[0], A[1]][i], 'class="pulse"')).join('') },
  till: { w: 64, h: 78, d: (x, y, A) => r(x + 3, y - 28, 58, 28, WOOD, 2) + r(x + 7, y - 23, 50, 18, WOOD2, 1) + l(`M${x + 6} ${y - 28}V${y - 66}M${x + 58} ${y - 28}V${y - 66}`, WOOD2, 3) + [0, 1, 2, 3].map(i => p(`M${x + i * 16} ${y - 76}h16v13a8 6 0 0 1 -16 0Z`, i % 2 ? LIN : A[0])).join('') + r(x + 10, y - 38, 14, 10, A[1], 2) + c(x + 38, y - 32, 4, A[2]) + c(x + 46, y - 32, 4, A[1]) + c(x + 42, y - 37, 4, A[2]) },
  dock: { w: 50, h: 62, d: (x, y, A, q) => r(x, y - 62, 50, 62, INK, 5) + r(x + 5, y - 57, 40, 50, '#3A3160', 4) + bot(x + 25, y - 6, A[0], 'stand', .86, Math.floor(q() * 3), 2, 'two', A[1]) + r(x + 4, y - 6, 42, 6, A[1], 1) + c(x + 44, y - 54, 2.500, MINT, 'class="pulse"') },
  toys: { w: 52, h: 62, d: (x, y, A) => l(`M${x + 14} ${y}L${x + 24} ${y - 34}L${x + 34} ${y}`, WOOD2, 3) + `<g class="spin slow" style="transform-origin:${x + 24}px ${y - 38}px">${[0, 1, 2, 3, 4, 5].map(i => p(`M${x + 24} ${y - 38}L${(x + 24 + 22 * Math.cos(i * Math.PI / 3)).toFixed(1)} ${(y - 38 + 22 * Math.sin(i * Math.PI / 3)).toFixed(1)}A22 22 0 0 1 ${(x + 24 + 22 * Math.cos((i + 1) * Math.PI / 3)).toFixed(1)} ${(y - 38 + 22 * Math.sin((i + 1) * Math.PI / 3)).toFixed(1)}Z`, [A[0], LIN, A[1]][i % 3])).join('')}</g>${c(x + 24, y - 38, 3, INK)}${r(x + 40, y - 11, 11, 11, A[2], 1)}` },
  rack: { w: 44, h: 66, d: (x, y, A) => l(`M${x + 2} ${y}V${y - 66}M${x + 42} ${y}V${y - 66}`, WOOD2, 3) + [0, 1, 2].map(i => r(x, y - 4 - i * 23, 44, 3.500, WOOD, 1)).join('') + r(x + 7, y - 22, 10, 17, INK, 2) + r(x + 9, y - 20, 6, 12, A[0], 1) + r(x + 22, y - 18, 17, 13, INK, 1.500) + r(x + 24, y - 16, 13, 9, MINT, 1) + c(x + 13, y - 35, 7, A[1]) + r(x + 24, y - 40, 13, 12, A[2], 2) + r(x + 6, y - 60, 20, 9, INK, 2) + c(x + 34, y - 56, 5, A[0], 'class="pulse"') },
  server: { w: 32, h: 70, d: (x, y, A) => r(x, y - 70, 32, 70, INK, 3) + [0, 1, 2, 3, 4].map(i => r(x + 4, y - 65 + i * 13, 24, 9, '#3A3160', 1.500) + c(x + 9, y - 60.500 + i * 13, 1.800, [MINT, A[0]][i % 2], 'class="pulse"') + l(`M${x + 15} ${y - 60.500 + i * 13}h9`, '#6F6A96', 2)).join('') },
  sofa: { w: 72, h: 36, d: (x, y, A) => r(x + 4, y - 34, 64, 24, A[0], 8) + r(x, y - 25, 12, 23, A[0], 6, 'style="filter:brightness(.82)"') + r(x + 60, y - 25, 12, 23, A[0], 6, 'style="filter:brightness(.82)"') + r(x + 8, y - 15, 56, 13, A[0], 3, 'style="filter:brightness(.82)"') + r(x + 14, y - 30, 18, 13, A[1], 4, `transform="rotate(-8 ${x + 23} ${y - 24})"`) },
  chair: { w: 38, h: 44, d: (x, y, A) => p(`M${x + 2} ${y}V${y - 28}Q${x + 2} ${y - 42} ${x + 16} ${y - 42}T${x + 28} ${y - 28}V${y - 16}H${x + 38}V${y}Z`, A[0]) + r(x + 26, y - 18, 12, 5, A[1], 2) },
  lamp: { w: 26, h: 72, d: (x, y, A) => l(`M${x + 13} ${y}V${y - 56}M${x + 5} ${y}H${x + 21}`, INK, 2.500) + p(`M${x} ${y - 52}L${x + 6} ${y - 70}H${x + 20}L${x + 26} ${y - 52}Z`, LAMP) },
  coins: { w: 56, h: 48, d: (x, y, A) => legs2(x, y, 56) + ([[8, 3], [18, 5], [28, 2]] as const).map(q => Array.from({ length: q[1] }, (_, i) => r(x + q[0], y - 31 - i * 3.500, 9, 3, i % 2 ? '#E4AE45' : LAMP, 1)).join('')).join('') + l(`M${x + 46} ${y - 28}V${y - 44}M${x + 38} ${y - 42}H${x + 54}`, INK, 2) + p(`M${x + 35} ${y - 36}h7a3.500 3.500 0 0 1 -7 0ZM${x + 50} ${y - 36}h7a3.500 3.500 0 0 1 -7 0Z`, A[0]) },
  bin: { w: 22, h: 24, d: (x, y, A) => p(`M${x} ${y - 20}H${x + 22}L${x + 19} ${y}H${x + 3}Z`, A[1]) + l(`M${x + 4} ${y - 22}l4 -5l5 4l5 -4`, LIN, 2.500) },
  ladder: { w: 30, h: 76, d: (x, y) => l(`M${x + 3} ${y}L${x + 12} ${y - 76}M${x + 27} ${y}L${x + 18} ${y - 76}`, WOOD, 3) + l([0, 1, 2, 3, 4].map(i => `M${x + 5 + i * 1.700} ${y - 14 - i * 13}H${x + 25 - i * 1.700}`).join(''), WOOD2, 2.500) },
  bench: { w: 62, h: 46, d: (x, y, A) => legs2(x, y, 62) + r(x + 6, y - 37, 18, 10, INK, 1) + r(x + 2, y - 34, 6, 4, '#8A84B0') + l(`M${x + 34} ${y - 28}L${x + 42} ${y - 42}L${x + 54} ${y - 34}`, A[0], 4) + c(x + 42, y - 42, 3.500, INK) + r(x + 51, y - 36, 7, 6, A[1], 1) },
  radar: { w: 52, h: 66, d: (x, y, A) => p(`M${x + 8} ${y}L${x + 14} ${y - 20}H${x + 38}L${x + 44} ${y}Z`, WOOD2) + c(x + 26, y - 40, 26, INK) + c(x + 26, y - 40, 21, '#123B3C') + c(x + 26, y - 40, 13, 'none', `stroke="${MINT}" opacity=".5"`) + `<g class="spin" style="transform-origin:${x + 26}px ${y - 40}px">${p(`M${x + 26} ${y - 40}L${x + 26} ${y - 61}A21 21 0 0 1 ${x + 44} ${y - 51}Z`, MINT, 'opacity=".55"')}</g>` + c(x + 18, y - 46, 2, A[0], 'class="pulse"') + c(x + 34, y - 33, 2, A[1], 'class="pulse"') },
  lens: { w: 58, h: 58, d: (x, y, A) => legs2(x, y, 58) + r(x + 6, y - 30, 30, 3, '#fff', 1) + r(x + 10, y - 33, 22, 3, A[1], 1) + c(x + 38, y - 44, 12, INK) + c(x + 38, y - 44, 8.500, '#CDE8F2') + l(`M${x + 46} ${y - 35}L${x + 53} ${y - 28}`, A[0], 5) },
  lectern: { w: 46, h: 54, d: (x, y, A) => r(x + 19, y - 36, 8, 36, WOOD2) + r(x + 9, y - 4, 28, 4, WOOD2, 1) + p(`M${x} ${y - 38}L${x + 4} ${y - 34}H${x + 42}L${x + 46} ${y - 38}Z`, WOOD) + p(`M${x + 23} ${y - 38}Q${x + 12} ${y - 48} ${x + 1} ${y - 42}V${y - 52}Q${x + 12} ${y - 58} ${x + 23} ${y - 49}Q${x + 34} ${y - 58} ${x + 45} ${y - 52}V${y - 42}Q${x + 34} ${y - 48} ${x + 23} ${y - 38}Z`, '#fff') + l(`M${x + 23} ${y - 48}V${y - 39}M${x + 6} ${y - 49}l11 -1M${x + 29} ${y - 50}l11 1`, A[0], 1.500) },
  pillar: { w: 34, h: 66, d: (x, y, A) => r(x + 3, y - 56, 28, 56, A[0], 3) + p(`M${x} ${y - 54}Q${x + 17} ${y - 72} ${x + 34} ${y - 54}Z`, A[0]) + r(x, y - 55, 34, 4, INK, 1) + r(x + 8, y - 46, 18, 4, INK, 1) + r(x + 9, y - 36, 16, 12, LIN, 1) + l(`M${x + 9} ${y - 36}l8 6l8 -6`, '#C9BBA6', 1.200) + r(x + 1, y - 6, 32, 6, INK, 1) },
  draft: { w: 60, h: 62, d: (x, y, A) => l(`M${x + 10} ${y}L${x + 22} ${y - 30}M${x + 50} ${y}L${x + 38} ${y - 30}`, WOOD2, 4) + `<g transform="rotate(-20 ${x + 30} ${y - 38})">${r(x + 2, y - 56, 56, 32, '#fff', 2)}${r(x + 7, y - 51, 20, 14, A[0], 1)}${c(x + 42, y - 44, 7, A[1])}${l(`M${x + 8} ${y - 30}h34`, A[2], 2)}</g>` },
  projector: { w: 52, h: 54, d: (x, y, A) => legs2(x, y, 52) + r(x + 12, y - 42, 26, 15, INK, 3) + c(x + 11, y - 35, 5, A[0]) + c(x + 19, y - 48, 7, '#3A3160') + c(x + 34, y - 47, 6, '#3A3160') + p(`M${x + 6} ${y - 38}L${x - 4} ${y - 50}V${y - 22}Z`, LAMP, 'opacity=".45" class="pulse"') },
  piano: { w: 62, h: 52, d: (x, y, A) => r(x, y - 52, 62, 30, A[0], 2) + r(x - 1, y - 24, 64, 6, LIN, 1) + Array.from({ length: 9 }, (_, i) => r(x + 4 + i * 6.500, y - 24, 2.500, 3.500, INK)).join('') + r(x + 3, y - 18, 5, 18, INK) + r(x + 54, y - 18, 5, 18, INK) + r(x + 20, y - 46, 22, 14, '#fff', 1) + l(`M${x + 24} ${y - 42}h14M${x + 24} ${y - 38}h10`, INK, 1.200) },
  fridge: { w: 56, h: 70, d: (x, y, A) => r(x, y - 70, 28, 70, A[0], 4) + l(`M${x} ${y - 44}h28M${x + 23} ${y - 58}v8M${x + 23} ${y - 38}v12`, INK, 1.800) + r(x + 30, y - 28, 26, 28, WOOD, 1) + r(x + 29, y - 31, 28, 4, LIN, 1) + c(x + 38, y - 35, 4, A[1]) + c(x + 46, y - 36, 5, A[2]) },
  easelboard: { w: 58, h: 68, d: (x, y, A) => l(`M${x + 8} ${y}V${y - 62}M${x + 50} ${y}V${y - 62}`, INK, 3) + r(x, y - 66, 58, 40, '#fff', 2) + ([[5, -61, A[0]], [5, -48, A[1]], [22, -61, A[2]], [39, -61, A[0]], [39, -48, A[2]], [39, -35, A[1]]] as const).map(q => r(x + q[0], y + q[1], 14, 9, q[2], 1)).join('') },
  lockers: { w: 54, h: 70, d: (x, y, A) => r(x, y - 70, 54, 70, '#5C6775', 3) + [0, 1, 2, 3, 4, 5].map(i => r(x + 3 + (i % 3) * 16.500, y - 67 + Math.floor(i / 3) * 34, 15, 31, i === 2 ? A[0] : '#74808F', 1.500) + c(x + 14 + (i % 3) * 16.500, y - 50 + Math.floor(i / 3) * 34, 1.800, LAMP) + l(`M${x + 7 + (i % 3) * 16.500} ${y - 61 + Math.floor(i / 3) * 34}h6`, INK, 1.200)).join('') },
  scope: { w: 56, h: 60, d: (x, y, A) => legs2(x, y, 56) + l(`M${x + 14} ${y - 29}H${x + 36}M${x + 32} ${y - 30}Q${x + 42} ${y - 46} ${x + 28} ${y - 52}`, INK, 4) + `<g transform="rotate(24 ${x + 24} ${y - 46})">${r(x + 20, y - 60, 8, 24, A[0], 2)}${r(x + 21, y - 37, 6, 5, INK, 1)}</g>` + r(x + 43, y - 34, 7, 7, A[1], 1) },
  tank: { w: 58, h: 58, d: (x, y, A) => r(x + 3, y - 20, 52, 20, WOOD, 1) + r(x, y - 56, 58, 37, '#6FB7D6', 3) + r(x + 3, y - 26, 52, 6, '#E4AE45', 1) + l(`M${x + 12} ${y - 26}q-5 -8 0 -14t0 -8M${x + 46} ${y - 26}q4 -7 0 -12`, '#2F7657', 2.500) + `<g class="bob">${p(`M${x + 22} ${y - 40}q8 -7 14 0q-6 7 -14 0l-5 -4v8Z`, A[0])}</g>` + c(x + 38, y - 48, 1.500, '#fff', 'class="steam"') },
  maptable: { w: 66, h: 44, d: (x, y, A) => legs2(x, y, 66) + p(`M${x + 6} ${y - 27}L${x + 14} ${y - 40}H${x + 54}L${x + 60} ${y - 27}Z`, '#BFD8EA') + p(`M${x + 18} ${y - 30}l5 -7h10l4 7Z`, '#57AD7F') + ([[24, -36, A[0]], [46, -34, A[1]]] as const).map(q => l(`M${x + q[0]} ${y + q[1]}v-7`, INK, 1.500) + c(x + q[0], y + q[1] - 8, 2.800, q[2])).join('') },
  typer: { w: 58, h: 58, d: (x, y, A) => legs2(x, y, 58) + r(x + 18, y - 57, 22, 16, '#fff', 1) + l(`M${x + 22} ${y - 52}h14M${x + 22} ${y - 48}h9`, '#9A8F80', 1.300) + p(`M${x + 12} ${y - 28}L${x + 16} ${y - 43}H${x + 42}L${x + 46} ${y - 28}Z`, A[0]) + [0, 1, 2, 3, 4].map(i => c(x + 19 + i * 5, y - 33, 1.500, LIN)).join('') },
  drawers: { w: 50, h: 62, d: (x, y, A) => r(x, y - 62, 50, 62, WOOD2, 2) + Array.from({ length: 8 }, (_, i) => r(x + 3 + (i % 2) * 22.500, y - 59 + Math.floor(i / 2) * 15, 21, 12.500, [WOOD, A[0], WOOD, WOOD, A[1], WOOD, WOOD, WOOD][i], 1) + r(x + 10 + (i % 2) * 22.500, y - 54 + Math.floor(i / 2) * 15, 7, 3, LIN, 1)).join('') },
  mast: { w: 54, h: 76, d: (x, y, A) => l(`M${x + 12} ${y}L${x + 27} ${y - 60}L${x + 42} ${y}M${x + 16} ${y - 16}H${x + 38}M${x + 20} ${y - 32}H${x + 34}M${x + 16} ${y - 16}L${x + 34} ${y - 32}`, INK, 2.500) + c(x + 27, y - 62, 4, A[0]) + `<g class="pulse">${l(`M${x + 17} ${y - 70}a13 13 0 0 0 0 16M${x + 37} ${y - 70}a13 13 0 0 1 0 16M${x + 10} ${y - 75}a21 21 0 0 0 0 26M${x + 44} ${y - 75}a21 21 0 0 1 0 26`, A[1], 2)}</g>` },
  boiler: { w: 54, h: 72, d: (x, y, A) => r(x + 4, y - 52, 46, 48, A[0], 10) + r(x + 20, y - 72, 12, 22, INK) + c(x + 27, y - 24, 13, INK) + c(x + 27, y - 24, 9, '#FFB347', 'class="fire"') + l(`M${x + 20} ${y - 28}h14M${x + 20} ${y - 23}h14`, INK, 2) + c(x + 15, y - 44, 3, LIN) + c(x + 27, y - 45, 3, A[1]) + r(x + 8, y - 5, 8, 5, INK) + r(x + 38, y - 5, 8, 5, INK) },
  trolley: { w: 56, h: 54, d: (x, y, A) => l(`M${x} ${y - 46}h8l8 32h32`, INK, 3) + p(`M${x + 10} ${y - 38}H${x + 54}L${x + 49} ${y - 18}H${x + 15}Z`, A[0]) + r(x + 18, y - 50, 13, 14, A[1], 1) + r(x + 33, y - 46, 12, 10, A[2], 1) + c(x + 20, y - 5, 5, INK) + c(x + 45, y - 5, 5, INK) },
  meet: { w: 74, h: 50, d: (x, y, A, q) => bot(x + 14, y - 4, A[0], 'wave', .8, 0, 0, 'mast', A[1]) + bot(x + 60, y - 4, A[2] || A[1], 'stand', .8, 1, 1, 'two', A[1]) + p(`M${x + 4} ${y - 24}h66l-7 7H${x + 11}Z`, WOOD) + r(x + 33, y - 18, 8, 18, WOOD2) + r(x + 24, y - 27, 12, 3, '#fff', 1) + r(x + 44, y - 28, 5, 5, A[1], 1) },
  blocks: { w: 56, h: 62, d: (x, y, A) => ([[0, 0, A[0]], [18, 0, A[1]], [36, 0, A[2]], [9, -18, A[1]], [27, -18, A[0]]] as const).map(q => r(x + q[0], y + q[1] - 17, 17, 17, q[2], 2) + r(x + q[0] + 5, y + q[1] - 12, 7, 7, '#fff', 1, 'opacity=".5"')).join('') + p(`M${x + 18} ${y - 37}l9 -20l9 20Z`, A[2]) },
  phone: { w: 40, h: 70, d: (x, y, A) => r(x + 2, y - 70, 36, 66, INK, 6) + r(x + 6, y - 63, 28, 50, A[0], 2) + [0, 1, 2, 3, 4, 5].map(i => r(x + 9 + (i % 3) * 8, y - 58 + Math.floor(i / 3) * 9, 6, 6, [A[1], LIN, A[2], LIN, A[2], A[1]][i], 1.500)).join('') + r(x + 9, y - 36, 22, 4, LIN, 1, 'class="pulse"') + c(x + 20, y - 8.500, 2, LIN) + r(x + 8, y - 4, 24, 4, WOOD2, 1) },
};

/* Things that hang on the wall. w, h, d(left, top, colours, chance) */
export const WALL: Record<string, Hanging> = {
  win: { w: 34, h: 34, d: (x, y) => r(x, y, 34, 34, LIN, 2) + r(x + 3, y + 3, 28, 28, '#BFDFF0', 1, 'class="sky"') + l(`M${x + 17} ${y + 3}v28M${x + 3} ${y + 17}h28`, LIN, 2.500) },
  round: { w: 36, h: 36, d: (x, y) => c(x + 18, y + 18, 18, LIN) + c(x + 18, y + 18, 14.500, '#BFDFF0', 'class="sky"') + l(`M${x + 18} ${y + 3}v30M${x + 3} ${y + 18}h30`, LIN, 2.500) },
  night: { w: 40, h: 40, d: (x, y) => c(x + 20, y + 20, 20, LIN) + c(x + 20, y + 20, 17, '#141B3C') + ([[-8, -6], [5, -9], [9, 3], [-4, 7], [1, -1]] as const).map(q => c(x + 20 + q[0], y + 20 + q[1], 1.300, '#FFF3C4')).join('') + p(`M${x + 26} ${y + 13}a6 6 0 1 0 4 10a7.500 7.500 0 0 1 -4 -10`, '#FFF3C4') },
  pic: { w: 28, h: 24, d: (x, y, A, q) => r(x, y, 28, 24, INK, 1.500) + r(x + 2.500, y + 2.500, 23, 19, LIN) + (q() > .5 ? p(`M${x + 2.500} ${y + 21.500}L${x + 11} ${y + 11}L${x + 17} ${y + 16}L${x + 21} ${y + 13}L${x + 25.500} ${y + 21.500}Z`, A[0]) + c(x + 20, y + 7.500, 2.500, A[1]) : c(x + 14, y + 12, 6, A[1]) + r(x + 6, y + 15, 16, 4, A[0], 1)) },
  tall: { w: 20, h: 30, d: (x, y, A, q) => r(x, y, 20, 30, A[2], 1.500) + r(x + 2.500, y + 2.500, 15, 25, LIN) + (q() > .5 ? p(`M${x + 10} ${y + 6}q7 8 0 17q-7 -9 0 -17`, A[0]) : l(`M${x + 5} ${y + 8}h10M${x + 5} ${y + 13}h7M${x + 5} ${y + 18}h9`, A[0], 2)) },
  clock: { w: 24, h: 24, d: (x, y, A) => c(x + 12, y + 12, 12, INK) + c(x + 12, y + 12, 9.500, LIN) + l(`M${x + 12} ${y + 12}V${y + 6}M${x + 12} ${y + 12}h4`, INK, 1.800) },
  chart: { w: 44, h: 28, d: (x, y, A, q) => r(x, y, 44, 28, INK, 2) + [0, 1, 2, 3, 4].map(i => { const h = 5 + q() * 15; return r(x + 6 + i * 7, (y + 24 - h).toFixed(1), 5, h.toFixed(1), [A[0], A[1], MINT][i % 3], 1); }).join('') },
  curve: { w: 46, h: 28, d: (x, y, A, q) => r(x, y, 46, 28, LIN, 2) + l('M' + [0, 1, 2, 3, 4].map(i => `${x + 6 + i * 8.500} ${(y + 22 - i * 2.500 - q() * 8).toFixed(1)}`).join('L'), A[0], 2.500) + l(`M${x + 5} ${y + 4}V${y + 24}H${x + 42}`, '#8A84B0', 1.300) },
  tube: { w: 58, h: 34, d: (x, y, A, q) => { const m = y + 17, u = q() > .5 ? -9 : 9; return r(x, y, 58, 34, '#1B1733', 3) + l(`M${x + 6} ${m}H${x + 52}`, A[0], 3) + l(`M${x + 14} ${m}C${x + 20} ${m} ${x + 20} ${m + u} ${x + 27} ${m + u}H${x + 48}`, MINT, 3) + l(`M${x + 22} ${m}C${x + 27} ${m} ${x + 27} ${m - u} ${x + 34} ${m - u}H${x + 42}`, A[1], 3) + ([[14, 0], [31, u], [45, 0], [40, -u]] as const).map(k => c(x + k[0], m + k[1], 3, '#fff')).join(''); } },
  calendar: { w: 32, h: 32, d: (x, y, A, q) => { const t = Math.floor(q() * 9); return r(x, y, 32, 32, '#fff', 2) + r(x, y, 32, 8, A[0], 2) + Array.from({ length: 12 }, (_, i) => r(x + 4 + (i % 4) * 6.500, y + 11 + Math.floor(i / 4) * 6.500, 4.500, 4.500, i === t ? A[1] : '#D9D3EA', 1)).join(''); } },
  notes: { w: 36, h: 28, d: (x, y, A) => r(x, y, 36, 28, '#D08A54', 2) + ([[3, 3, A[0]], [14, 5, LIN], [24, 3, A[1]], [5, 15, LIN], [17, 16, A[2]]] as const).map(n => r(x + n[0], y + n[1], 9, 9, n[2], .8)).join('') },
  list: { w: 22, h: 28, d: (x, y) => r(x, y, 22, 28, LIN, 1.500) + [0, 1, 2].map(i => l(`M${x + 4} ${y + 7 + i * 7}l2 2l3 -4`, i < 2 ? '#3E8E6A' : '#B9A98C', 1.500) + l(`M${x + 12} ${y + 7 + i * 7}h6`, '#9A8F80', 1.500)).join('') },
  pans: { w: 52, h: 26, d: (x, y, A) => l(`M${x} ${y + 2}H${x + 52}`, INK, 2) + [9, 26, 42].map((a, i) => l(`M${x + a} ${y + 2}v8`, INK, 2) + c(x + a, y + 16, 6 - i * .8, A[i])).join('') },
  flags: { w: 56, h: 16, d: (x, y, A) => l(`M${x} ${y + 1}Q${x + 28} ${y + 10} ${x + 56} ${y + 1}`, INK, 1.200) + [5, 16, 27, 38, 48].map((a, i) => p(`M${x + a - 4} ${y + [3, 5, 6, 5, 3][i]}h8l-4 9Z`, [A[0], A[1], A[2], LIN, A[0]][i])).join('') },
  ledge: { w: 44, h: 24, d: (x, y, A, q) => r(x, y + 20, 44, 3.500, WOOD2, 1) + books(x + 3, y + 20, 20, q, [...A, LIN], 14) + r(x + 29, y + 10, 9, 10, A[1], 2) },
  keys: { w: 38, h: 22, d: (x, y, A) => r(x, y, 38, 4, WOOD2, 1) + [6, 16, 26, 34].map((a, i) => c(x + a, y + 9, 2.600, 'none', `stroke="${[LAMP, A[0], LIN, LAMP][i]}" stroke-width="2"`) + l(`M${x + a} ${y + 12}v7h2.500`, [LAMP, A[0], LIN, LAMP][i], 2)).join('') },
  screen: { w: 62, h: 42, d: (x, y, A) => r(x, y, 62, 42, INK, 3) + r(x + 4, y + 4, 54, 34, '#6FB7D6', 1) + p(`M${x + 4} ${y + 38}V${y + 28}Q${x + 18} ${y + 14} ${x + 30} ${y + 28}T${x + 58} ${y + 25}V${y + 38}Z`, '#2F7657') + c(x + 46, y + 13, 5, A[0]) },
  wave: { w: 56, h: 28, d: (x, y, A) => `<g class="wavebar">${Array.from({ length: 7 }, (_, i) => { const q = 8 + 18 * Math.abs(Math.sin(i * 1.300 + .6)); return r(x + i * 8, (y + 14 - q / 2).toFixed(1), 4.500, q.toFixed(1), i % 3 ? A[0] : LIN, 2, `style="animation-delay:${(i % 6) * .12}s"`); }).join('')}</g>` },
  map: { w: 52, h: 32, d: (x, y, A) => r(x, y, 52, 32, '#BFD8EA', 2) + p(`M${x + 6} ${y + 12}q6 -7 13 -2t8 7q-8 5 -13 1t-8 -6ZM${x + 30} ${y + 7}q9 -4 16 1q3 9 -6 14q-11 1 -10 -15Z`, '#57AD7F') + c(x + 15, y + 14, 2, A[1]) + c(x + 38, y + 13, 2, A[1]) + l(`M${x + 15} ${y + 14}Q${x + 26} ${y + 4} ${x + 38} ${y + 13}`, A[1], 1.300) },
  tools: { w: 46, h: 26, d: (x, y, A) => r(x, y, 46, 26, '#D08A54', 2) + l(`M${x + 8} ${y + 5}v15M${x + 5} ${y + 5}h6`, INK, 2.500) + l(`M${x + 20} ${y + 21}V${y + 10}`, A[0], 3) + c(x + 20, y + 8, 3.500, 'none', `stroke="${INK}" stroke-width="2.500"`) + p(`M${x + 30} ${y + 6}h11l-11 14Z`, LIN) },
  sign: { w: 40, h: 18, d: (x, y, A) => r(x, y, 40, 18, INK, 9) + l(`M${x + 9} ${y + 9}q5 -8 10 0t10 0`, A[0], 2.500, 'class="pulse"') },
};

const attr = (v: string): string => v.replace(/[&<>"']/g, (ch) => '&#' + ch.charCodeAt(0) + ';');

/* The app's own mark: its icon if it has one, otherwise a crest made from its id. */
function crest({ id, icon }: Tenant, x: number, y: number, s: number, A: string[], flip: boolean) {
  const q = rng(hash(id + 'crest'));
  A = A.filter(k => !['#F6E9D2', '#FFCF70', '#8DF0DC'].includes(k)).concat('#35508F', '#C4574B').slice(0, 2);
  if (icon) {
    return r(x - 2, y - 2, s + 4, s + 4, INK, 5) + `<image href="${attr(icon)}" x="${flip ? -x - s : x}" y="${y}" width="${s}" height="${s}"${flip ? ' transform="scale(-1 1)"' : ''}/>`;
  }
  let g = '';
  const u = s / 7, [a, b] = mix(q, A) as [string, string];
  for (let j = 0; j < 5; j++) {
    for (let i = 0; i < 3; i++) {
      if (q() > .45) {
        const k = q() > .75 ? b : a;
        g += r((x + u * (1 + i)).toFixed(1), (y + u * (1 + j)).toFixed(1), (u + .3).toFixed(1), (u + .3).toFixed(1), k);
        if (i < 2) {
          g += r((x + u * (5 - i)).toFixed(1), (y + u * (1 + j)).toFixed(1), (u + .3).toFixed(1), (u + .3).toFixed(1), k);
        }
      }
    }
  }
  return r(x - 2, y - 2, s + 4, s + 4, INK, 3) + r(x, y, s, s, LIN, 1.500) + g;
}

/* Fit a room to any width. Everything is chosen by the id, so nothing moves between visits. */
export function drawRoom(tenant: Tenant, w: number, h: number): string {
  const id = tenant.id, q = rng(hash(id)), K = ROOM[tenant.kind] || ROOM.study, [wa, wb, ...A0] = pickOf(q, PAL), A = mix(q, A0), y = h - 7, flip = q() > .5;
  let s = r(0, 0, w, h, wa) + pickOf(q, PAPER)(w, h) + r(0, h - 34, w, 34, wb) + r(0, h - 36, w, 2.500, '#fff', 0, 'opacity=".3"');
  const boards = pickOf(q, [WOOD2, '#6B4A3A', '#5C5478', '#A8653A']);
  const mu = pickOf(q, K.must.split(' '));
  const items = [FLOOR[mu]!];
  let used = items[0].w + 34;
  for (const n of mix(q, [...K.may.split(' '), ...K.must.split(' ')].filter(n => n !== mu))) {
    if (used + FLOOR[n]!.w + 7 <= w - 16 && items.length < 4) {
      items.push(FLOOR[n]!);
      used += FLOOR[n]!.w + 7;
    }
  }
  const spare = Math.max(0, w - 14 - used), gap = spare / (items.length + 1), line = mix(q, items), at = Math.floor(q() * (line.length + 1));
  let x = 7 + gap * .5;
  const sky: number[] = Array(Math.ceil(w) + 1).fill(y), put: [Furniture | null, number][] = [];
  const who = () => { put.push([null, x + 17]); for (let i = 0 | x; i < Math.min(w, x + 34); i++) {
    sky[i] = y - 58;
  } x += 34 + gap * .35; };
  line.forEach((f, i) => { if (i === at) {
    who();
  } put.push([f, x]); for (let k = Math.max(0, x - 1 | 0); k < Math.min(w, x + f.w + 2); k++) {
    sky[k] = Math.min(sky[k]!, y - f.h);
  } x += f.w + 7 + gap * .65; });
  if (at === line.length) {
    who();
  }
  /* Hang what fits above what stands. The app's own mark goes first. */
  const hang = (W: number, H: number, draw: (left: number, top: number) => string, top0 = 9) => { const n: [number, number][] = []; for (let i = 5; i + W < w - 4; i += 3) {
    const t = Math.min(...sky.slice(i, i + W + 1));
    if (t - H - 5 >= top0) {
      n.push([i, Math.min(top0 + (t - H - 5 - top0) * .45, 22)]);
    }
  } if (!n.length) {
    return '';
  } const [i, t] = pickOf(q, n); for (let k = Math.max(0, i - 5); k < Math.min(w, i + W + 5); k++) {
    sky[k] = -99;
  } return draw(i, +t.toFixed(1)); };
  let hung = hang(24, 24, (i, t) => crest(tenant, i, t, 24, A, flip));
  for (const n of mix(q, K.wall.split(' '))) {
    hung += hang(WALL[n]!.w, WALL[n]!.h, (i, t) => WALL[n]!.d(i, t, A, q));
  }
  const free: number[] = [];
  for (let i = 14; i < w - 14; i++) {
    if (Math.min(...sky.slice(i - 13, i + 14)) > 40) {
      free.push(i);
    }
  }
  s += hung + (free.length ? pend(pickOf(q, free), 8 + q() * 8, A[1]!) : '') + r(0, h - 7, w, 7, boards);
  if (q() > .5) {
    s += r((w * .18).toFixed(0), y - 2, (w * .6).toFixed(0), 2.500, A[0]!, 1);
  }
  const sh = Math.floor(q() * 3), ey = Math.floor(q() * 2), bk = pickOf(q, A), sc = .88 + q() * .18;
  for (const [f, X] of put) {
    s += f === null ? bot(+X.toFixed(1), y, bk, K.pose === 'type' ? 'hold' : K.pose, +sc.toFixed(2), sh, ey, q() > .25 ? K.hat : pickOf<Hat>(q, ['mast', 'two', 'bow', 'cap']), A.find(k => k !== bk)) : f.d(+X.toFixed(1), y, A, q);
  }
  /* One socket for each shared part it needs. */
  s += Array.from({ length: Math.min(5, tenant.sockets ?? 0) }, (_, i) => r(w - 11 - i * 9, y - 9, 7, 7, INK, 1.500) + c(w - 7.500 - i * 9, y - 5.500, 1.800, LAMP, 'class="pulse"')).join('');
  return flip ? `<g transform="translate(${w} 0) scale(-1 1)">${s}</g>` : s;
}

/* Rooms that belong to the house, not to an app. */
export const OWN: Record<string, (w: number, h: number, i?: number) => string> = {
  [HALL]: (w, h) => { const y = h - 7; return r(0, 0, w, h, '#F2C9A6') + r(0, h - 34, w, 34, '#D9A27B') + r(0, h - 7, w, 7, WOOD2) + Array.from({ length: 7 }, (_, i) => r(w - 10 - i * 8, y - (7 - i) * 11, i * 8 + 10, 11, i % 2 ? '#A8653A' : WOOD)).reverse().join('') + r(8, y - 62, 32, 62, INK, 3) + r(11, y - 59, 26, 59, '#2F8288', 2) + r(16, y - 53, 16, 18, '#BFE4EA', 1) + c(33, y - 28, 2.200, LAMP) + r(6, y - 2, 38, 2.500, '#7A5290', 1) + pend(w * .52, 14, '#2F8288'); },
  [YOURS]: (w, h) => { const y = h - 7, x = 30, A = ['#5D7BA8', '#FFCF70', '#35508F']; return r(0, 0, w, h, '#A9B4C9') + r(0, h - 34, w, 34, '#8E9AB3') + r(0, h - 7, w, 7, WOOD2) + FLOOR.sofa!.d(x + 44, y, A, () => 0) + WALL.pic!.d(x + 48, 12, ['#2F7657', '#FFCF70'], () => .9) + WALL.tall!.d(x + 88, 8, ['#E8694F', '#FFCF70', '#80589A'], () => .9) + plant(x + 20, y, 1.150) + FLOOR.lamp!.d(w - 36, y, A, () => 0); },
  bare: (w, h, i = 0) => { const y = h - 7; return r(0, 0, w, h, '#5A5580') + r(0, y, w, 7, '#403A63') + Array.from({ length: Math.floor(w / 26) }, (_, j) => l(`M${j * 26 + 13} ${y}v7`, '#2F2A4E', 1.200)).join('') + Array.from({ length: Math.max(1, Math.floor(w / 130)) }, (_, j) => { const m = w * (j + .5) / Math.max(1, Math.floor(w / 130)); return w > 50 ? r(m - 13, 18, 26, 30, '#26305C', 1.500) + l(`M${m} 18v30M${m - 13} 33h26`, '#6F6A96', 2) : ''; }).join('') + (i % 2 && w > 120 ? FLOOR.ladder!.d(w - 40, y, [], () => 0) : w > 100 ? r(14, y - 17, 22, 17, '#8A84B0', 1) + l(`M14 ${y - 9}h22M25 ${y - 17}v17`, '#6F6A96', 1.500) : ''); },
};

