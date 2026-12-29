/** The same house for a computer that cannot draw in three dimensions: one flat drawing, the same places. */
import { PLACES, type Sky } from '../art/places.js';
import { blend } from '../color.js';
import { skyArt, groundArt } from './landscape.js';
import { FLOOR_HEIGHT } from '../layout.js';
import { hash, pickOf } from '../hash.js';
import { itemAwake, partX, pipedParts } from '../scene/cellar.js';
import { framing, frameRect, skyWords, subject, toScreen, type Framing } from '../scene/camera.js';
import { ANNEX, MANY, type Model, type Room } from '../scene/model.js';
import { starsAt } from '../scene/stars.js';
import { frontGable } from '../scene/roof.js';
import type { SceneState } from '../scene/state.js';
import type { Glow, HouseId, Light, Shape, WorldChoice } from '../types.js';
import { safeIcon } from '../icons.js';
import { drawRoom, OWN } from './furniture.js';

const FRONT: Record<HouseId | 'shop' | 'door', [wall: string, roof: string]> = {
  town: ['#A8503F', '#5A5FA6'],
  log: ['#8A5E3C', '#4B5B66'],
  tree: ['#7A5236', '#4E9A5C'],
  castle: ['#9C98B8', '#4466B0'],
  burrow: ['#6E4A34', '#5E9A4C'],
  light: ['#D9D6E6', '#4A76B4'],
  rocket: ['#E4E6F0', '#D9573F'],
  pagoda: ['#A83A34', '#2E6E73'],
  shop: ['#3F7E86', '#33305C'],
  door: ['#8D87B4', '#6F6A96'],
};
const BLOCKS = ['#6FB7D6', '#E8694F', '#E4AE45', '#57AD7F', '#E29A94', '#C9BCE6'];
const OPACITY: Record<Glow, number> = { on: 1, starting: 0.7, asleep: 0.42, stopped: 0.12 };
/** How long the narrow art of a room is drawn: its height in the picture. */
const ART_HEIGHT = 104;

const dim = (light: Light): number => (light === 'day' ? 1 : light === 'dusk' ? 0.8 : 0.55);
const rect = (x: number, y: number, w: number, h: number, fill: string, extra = ''): string =>
  `<rect x="${x.toFixed(1)}" y="${y.toFixed(1)}" width="${Math.max(0, w).toFixed(1)}" height="${Math.max(0, h).toFixed(1)}" fill="${fill}" ${extra}/>`;
const group = (x: number, y: number, s: number, body: string): string => `<g transform="translate(${x.toFixed(1)} ${y.toFixed(1)}) scale(${s.toFixed(4)})">${body}</g>`;

type Shade = (colour: string) => string;
const shader = (light: Light): Shade => (colour) => blend('#17132F', colour, dim(light));

function machine(shade: Shade): string {
  const { width, overhang } = ANNEX;
  const blades = Array.from({ length: 9 }, (_, i) => rect(50, -49, 24, 8, '#8DF0DC', `transform="rotate(${i * 40} 46 -46)"`));
  return rect(0, -92, width, 92, shade('#E2694F')) + rect(8, -84, 76, 76, '#201936') +
    `<path d="M${-overhang} -88L46 -122L${width + overhang} -88Z" fill="${shade('#6F5B9E')}"/>` +
    '<circle cx="46" cy="-46" r="30" fill="#3A3160"/>' + blades.join('') + '<circle cx="46" cy="-46" r="7" fill="#FFCF70"/>';
}

function constellation(width: number, height: number, apex?: number): string {
  const stars = starsAt(width, height, apex);
  return `<g fill="#FFE7B5"><path d="M${stars.join('L')}Z M${stars[1]}L${stars[3]}" stroke="currentColor" color="#FFE7B5" opacity=".5" fill="none"/>` +
    stars.map(([x, y]) => `<circle cx="${x}" cy="${y}" r="6" opacity=".18"/><circle cx="${x}" cy="${y}" r="2.25"/>`).join('') + '</g>';
}

/** Roof trim, chimney and attic stay in place as the rooms open. */
function roofArt(kind: HouseId | 'shop' | 'door', w: number, h: number, lit: boolean, shade: Shade): string {
  const [wall, roof] = FRONT[kind] ?? FRONT.town;
  const t = frontGable(w);
  const centre = w / 2;
  const r = Math.min(t * .15, 22);
  const cy = -h - t * .35;
  const trim = shade('#F4DAD5');
  const glass = lit ? '#FFDA8C' : '#322D5B';
  const stack = w * .8, peak = -h - t * .87;
  const chimney = kind === 'town' || kind === 'log' || kind === 'shop'
    ? rect(stack, peak, 26, t * .84, shade(wall)) + rect(stack + 19, peak, 7, t * .84, '#221738', 'opacity=".52"') +
      `<path d="M${stack} ${peak + 14}h26m0 10h-26m0 10h26m0 10h-26" stroke="#F2AC91" opacity=".38"/>` +
      rect(stack - 3, peak, 32, 7, shade('#392C52')) + rect(stack - 3, peak, 32, 2, trim)
    : '';
  const gable = `M-26 ${-h}L${centre} ${-h - t}L${w + 26} ${-h}`;
  const edge = shade(roof);
  return chimney +
    `<path d="${gable}Z" fill="${edge}"/>
     <path d="M${centre} ${-h - t + 12}L${w - 8} ${-h}H0Z" fill="${trim}" opacity=".54"/>
     <path d="${gable}" stroke="#120E28" stroke-opacity=".48" stroke-width="19" stroke-linejoin="round" fill="none"/>
     <path d="${gable}" stroke="${edge}" stroke-width="14" stroke-linejoin="round" fill="none"/>
     <path d="${gable}" transform="translate(0 -6)" stroke="${trim}" stroke-width="3" stroke-linejoin="round" fill="none"/>
     <ellipse cx="${centre}" cy="${cy}" rx="${r}" ry="${r}" fill="${glass}" stroke="${edge}" stroke-width="4"/>
     <path d="M${centre - r} ${cy}h${r * 2}M${centre} ${cy - r}v${r * 2}" stroke="${trim}" stroke-width="2"/>` +
    rect(-16, -h - 3, w + 32, 6, trim);
}

const columns = (width: number) => Math.max(2, Math.min(12, Math.round(width / 104)));

function houseLight(id: string): string {
  return `<defs>
    <radialGradient id="${id}-lamp">
      <stop stop-color="#FFF0A9" stop-opacity=".93"/><stop offset=".48" stop-color="#FFB947" stop-opacity=".4"/>
      <stop offset="1" stop-color="#FF7638" stop-opacity="0"/>
    </radialGradient>
    <linearGradient id="${id}-pane" x2="0" y2="1">
      <stop stop-color="#FFF7CE"/><stop offset="1" stop-color="#FFD185"/>
    </linearGradient>
    <pattern id="${id}-brick" patternUnits="userSpaceOnUse" width="36" height="18">
      <path d="M0 0H36M0 9H36M0 18H36M9 0V9M27 9V18" fill="none" stroke="#FFCC98" opacity=".17"/>
      <path d="M10 1H27V8H10Z" fill="#FFAA88" opacity=".08"/>
    </pattern>
  </defs>`;
}

/** A house seen from outside with its doors shut. */
export function frontArt(kind: HouseId | 'shop' | 'door', w: number, h: number, lit: boolean, shade: Shade, id?: string): string {
  const [wall] = FRONT[kind] ?? FRONT.town;
  const trim = shade('#E5CCD3');
  const across = columns(w);
  const up = Math.max(1, Math.min(12, Math.round(h / FLOOR_HEIGHT)));
  const width = w / across;
  const height = h / up;
  let out = rect(-8, -h, w + 16, h, shade(wall));
  const glass = lit ? id ? `url(#${id}-pane)` : '#FFE1A0' : '#3A3568';
  if (id && kind === 'town') {
    out += rect(-8, -h, w + 16, h, `url(#${id}-brick)`);
    out += (across % 2 ? '' : rect(w / 2 - 4, -h, 8, h, trim)) + rect(-8, -h, 6, h, trim) + rect(w + 2, -h, 6, h, trim);
  }
  for (let j = 0; j < up; j++) {
    const y = -h + j * height;
    out += rect(-8, y, w + 16, 6, shade('#352742'), 'opacity=".48"');
    if (id) out += rect(-8, y, w + 16, 3, trim);
    for (let i = 0; i < across; i++) {
      const x = (i + .5) * width;
      if (i === 0 && j === up - 1) {
        if (id) {
          const pos = -height * .62;
          for (const side of [-1, 1]) {
            const lamp = x + width * .35 * side;
            if (lit) out += `<ellipse cx="${lamp}" cy="${pos}" rx="30" ry="37" fill="url(#${id}-lamp)"/>`;
            out += rect(lamp - 4, pos - 5, 8, 10, glass, 'rx="2"') + rect(lamp - 5, pos - 8, 10, 3, shade('#342541'));
          }
          out += rect(x - width * .35, -height * .82, width * .7, 6, trim);
          out += rect(x - width * .34, -3, width * .68, 6, shade('#AD8F93')) + rect(x - width * .39, 3, width * .78, 5, trim);
        }
        out += rect(x - width * .25, -height * .76, width * .5, height * .76, shade('#263B67'), `rx="5" stroke="${trim}" stroke-width="4"`);
        out += rect(x - width * .14, -height * .66, width * .28, height * .24, glass);
        if (id) out += rect(x - 1, -height * .66, 2, height * .24, trim) + rect(x - width * .14, -height * .36, width * .28, height * .27, shade('#49597E'));
        out += rect(x + width * .13, -height * .34, 6, 6, '#FFCE75', 'rx="3"');
        continue;
      }
      const pane = width * .42;
      const top = y + height * .24;
      const size = height * .5;
      if (lit && id) out += `<ellipse cx="${x}" cy="${top + size / 2}" rx="${pane * 1.15}" ry="${size}" fill="url(#${id}-lamp)"/>`;
      else if (lit) out += rect(x - pane * .76, top - 8, pane * 1.52, size + 16, '#FFBF6E', 'opacity=".16" rx="10"');
      out += rect(x - pane / 2, top, pane, size, glass, `rx="4" stroke="${trim}" stroke-width="4"`);
      out += rect(x - 1.5, top, 3, size, trim) + rect(x - pane / 2, top + size / 2, pane, 3, trim);
      out += rect(x - pane / 2 - 5, top + size, pane + 10, 6, trim);
      if (id && kind === 'town') {
        for (const side of [-1, 1]) {
          const shutter = x + (pane * .5 + 10) * side;
          out += rect(shutter - 5, top, 10, size, shade('#48467B'), 'rx="1"');
          out += `<path d="M${shutter - 3} ${top + 8}h6m0 8h-6m0 8h6m0 8h-6" stroke="#ADA0BC" opacity=".52"/>`;
        }
        const sill = top + size;
        out += `<path d="M${x - 20} ${sill}l-4-9 11 8 5-10 7 7 6-3 5 4 10-7-2 10-4 5h-31Z" fill="#487864"/>
          <path d="M${x - 14} ${sill - 5}h1m10 -2h1m17 2h1" stroke="#FC9888" stroke-linecap="round" stroke-width="4"/>`;
        out += rect(x - 18, sill + 2, 36, 6, shade('#B56855'));
      }
    }
  }
  return out + roofArt(kind, w, h, lit, shade);
}

export const roomArt = (room: Room, width: number, height: number): string => {
  const spec = room.spec;
  if (!spec) return room.id.startsWith('~bare') ? OWN.bare!(width, height) : OWN[room.id]!(width, height);
  return drawRoom({ id: spec.id, kind: spec.kind, icon: safeIcon(spec.iconUrl) }, width, height);
};

const nested = (x: number, y: number, w: number, h: number, opacity: number, body: string): string =>
  `<svg x="${x}" y="${y}" width="${w}" height="${h}" viewBox="0 0 ${w + 6} ${ART_HEIGHT}" preserveAspectRatio="xMidYMax slice" opacity="${opacity.toFixed(2)}">${body}</svg>`;

function interior(state: SceneState, shade: Shade): string {
  const m = state.model;
  const kind = m.spec.world.house;
  let out = rect(-10, -m.height - 4, m.width + 20, m.height + 8, shade((FRONT[kind] ?? FRONT.town)[0]));
  const blocks = m.rooms.length > MANY * 2.5;
  for (const q of [...m.own, ...m.rooms]) {
    const glow = q.spec?.glow ?? 'on';
    const quiet = state.dimOthers && q.spec && !state.lit.has(q.id) ? 0.3 : 1;
    const x = q.x + 3;
    const y = q.y + 4;
    const w = q.w - 6;
    const h = q.h - 8;
    out += rect(x, y, w, h, '#120E28');
    out += blocks && q.spec ? rect(x, y, w, h, pickOf(() => (hash(q.id) % 6) / 6, BLOCKS), `opacity="${(OPACITY[glow] * quiet * 0.8).toFixed(2)}"`) : nested(x, y, w, h, OPACITY[glow] * quiet, roomArt(q, q.w, ART_HEIGHT));
    const frame = glow === 'stopped' ? '#FF7A5C' : state.lit.has(q.id) ? '#FFCF70' : state.hover === q.id && q.spec ? '#FFE7B5' : '';
    if (frame) out += rect(x, y, w, h, 'none', `stroke="${frame}" stroke-width="5"`);
  }
  for (const [i, q] of m.bare.entries()) {
    out += rect(q.x + 3, q.y + 4, q.w - 6, q.h - 8, '#262047');
    if (!blocks) out += nested(q.x + 3, q.y + 4, q.w - 6, q.h - 8, .72, OWN.bare!(q.w, ART_HEIGHT, i));
  }
  return out;
}

function cellarArt(state: SceneState): string {
  const m = state.model;
  const view = state.view;
  if (view.at !== 'cellar') return '';
  let out = rect(-10, 6, m.width + 20, FLOOR_HEIGHT + 40, '#2C2550');
  for (const item of state.items) out += rect(item.x, FLOOR_HEIGHT - 26, 48, 44, itemAwake(item) ? item.colour : '#5C5478', 'rx="6"');
  for (const part of pipedParts(m.spec.parts, view.part)) {
    const off = view.cut || part.glow === 'off';
    const users = m.rooms.filter((q) => part.users.includes(q.id)).slice(0, 8);
    for (const q of users) {
      const colour = off ? '#8A84B0' : part.needs?.includes(q.id) ? '#FFC24F' : '#5FE8CF';
      out += `<path d="M${partX(state.items, part.id)} ${FLOOR_HEIGHT - 26}V18H${q.x + 9}V${q.y + FLOOR_HEIGHT - 14}H${q.x + 22}" fill="none" stroke="${colour}" stroke-width="5"/>`;
    }
  }
  return out;
}

export interface FlatDrawing {
  markup: string;
  framing: Framing;
}

export function drawFlat(state: SceneState, id = 'vhw'): FlatDrawing {
  const { model: m, view, width, height } = state;
  const { world, shape } = m.spec;
  const place = PLACES[world.place] ?? PLACES.hills;
  const sky: Sky = place[world.light];
  const shade = shader(world.light);
  const box = subject(m, view, width, state.isles, state.items.length);
  const base = framing(box, frameRect(width, height, state.panel, view, state.items.length));
  const f: Framing = { ...base, s: base.s * state.zoom, px: base.px + state.panX, py: base.py + state.panY };
  const [ox, oy] = toScreen(f, 0, 0);
  const k = f.s;
  const street = view.at === 'street';
  const land = place.c(0, 300, 4, m.width / 2);
  let out = skyArt(id, sky, width, height);
  if (m.spec.stars && world.light !== 'day') {
    const apex = skyWords(width, height, state.panel) === undefined ? undefined : oy - (m.height + m.roof) * k;
    out += constellation(width, height, apex);
  }
  if (!street) {
    const door = m.spec.closed && view.at !== 'cellar' ? ox + k * m.width / columns(m.width) / 2 : undefined;
    out += groundArt(id, world.place, shade(land), width, height, oy, k, door);
  }
  const inside = shape === 'house' || shape === 'cabin';
  const kind = inside ? world.house : shape;
  let body = '';
  if (street) body += `<path d="M-90 0H${m.width + 90}L${m.width / 2} ${Math.max(200, m.width * 0.55)}Z" fill="${shade(land)}"/>`;
  if (!street && view.at !== 'cellar') body += `<ellipse cx="${m.width / 2}" cy="2" rx="${m.width * .6}" ry="10" fill="#0E1430" opacity=".45"/>`;
  if (m.spec.closed || street || !inside) {
    if (!street) body += houseLight(id);
    body += frontArt(kind, m.width, m.height, !m.spec.closed || !!m.spec.stars, shade, street ? undefined : id);
  }
  else body += interior(state, shade) + roofArt(kind, m.width, m.height, true, shade);
  body += cellarArt(state);
  if (m.spec.annex && !street) body += group(m.width + ANNEX.gap, 0, 1, machine(shade));
  if (view.at === 'rise') {
    const top = -(m.height + m.roof) * Math.max(0, Math.min(1, view.progress));
    body = `<clipPath id="${id}-rise"><rect x="-400" y="${top}" width="${m.width + 800}" height="${-top + 200}"/></clipPath><g clip-path="url(#${id}-rise)">${body}</g>`;
  }
  out += group(ox, oy, k, body);
  if (street) {
    for (const q of state.isles) {
      const [x, y] = toScreen(f, q.x - (q.width / 2) * q.scale, -q.y);
      const ground = (PLACES[q.spec.world.place] ?? PLACES.hills).c(0, 200, 4, q.width / 2);
      out += group(x, y, k * q.scale, `<path d="M-90 0H${q.width + 90}L${q.width / 2} 260Z" fill="${shade(ground)}"/>` + frontArt(q.spec.world.house, q.width, q.floors * FLOOR_HEIGHT, q.spec.glow !== 'asleep', shade));
    }
  }
  const p = m.preview;
  if (p && !street && view.at !== 'cellar') {
    const [x, y] = toScreen(f, p.x, p.y);
    out += group(x, y, k, `<svg width="${p.w}" height="${p.h}">${roomArt(p, p.w, p.h)}</svg>${rect(0, 0, p.w, p.h, 'none', 'stroke="#FFCF70" stroke-width="5" stroke-dasharray="12 8"')}`);
  }
  return { markup: out, framing: f };
}

/** A small picture of a house in its place. */
export function worldPicture(world: WorldChoice, shape: Shape | undefined, width: number, height: number): string {
  const place = PLACES[world.place] ?? PLACES.hills;
  const sky: Sky = place[world.light];
  const shade = shader(world.light);
  const kind = shape === 'shop' || shape === 'door' ? shape : world.house;
  return (
    `<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="${height}" viewBox="0 0 264 184" preserveAspectRatio="xMidYMid slice">` +
    skyArt('vhw', sky, 264, 184) +
    rect(0, 150, 264, 34, shade(place.c(0, 300, 4, 200))) +
    `<g transform="translate(72 160) scale(.58)">${frontArt(kind, 208, shape === 'cabin' ? FLOOR_HEIGHT : 170, true, shade)}</g></svg>`
  );
}

export const roomPicture = (body: string, width: number, height: number): string => {
  const w = Math.max(104, Math.round((ART_HEIGHT * width) / height));
  return `<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="${height}" viewBox="0 0 ${w} ${ART_HEIGHT}" preserveAspectRatio="xMidYMid slice">${body}</svg>`;
};

/** How high the roof stands, for a balloon to pass by. */
export const balloonAt = (m: Model): [number, number] => [m.width + 40, -(m.height + m.roof * 0.6)];
