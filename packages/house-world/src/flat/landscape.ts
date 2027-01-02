/** Still scenery for the house, using the light and colours of the selected place. */
import type { Sky } from '../art/places.js';
import { blend, type Vec3 } from '../color.js';
import { fbm, rng } from '../hash.js';
import type { PlaceId } from '../types.js';

// Keep the hue of lights brighter than white in the shader.
function css(c: Vec3): string {
  const peak = Math.max(1, ...c);
  return `rgb(${c.map((v) => Math.round(255 * Math.pow(Math.max(0, v) / peak, 1 / 2.2))).join()})`;
}

// Draw stars in two paths with a fixed upper limit on large screens.
function starlight(width: number, height: number, strength: number): string {
  if (!strength) return '';
  const random = rng(87);
  const count = Math.min(240, Math.round(width * height / 6000));
  let points = '', bright = '';
  for (let i = 0; i < count; i++) {
    const at = `M${Math.round(random() * width)} ${Math.round(random() * height * .6)}`;
    if (i % 11) points += at + 'h.1';
    else bright += at + 'm0 -3l.7 2.3 2.3 .7-2.3 .7-.7 2.3-.7-2.3-2.3-.7 2.3-.7Z';
  }
  return `<path d="${points}" stroke="#FFEDCE" stroke-width="1.6" stroke-linecap="round" opacity="${strength * .72}"/>
    <path d="${bright}" fill="#FFEDD3" opacity="${strength * .84}"/>`;
}

export function skyArt(id: string, sky: Sky, width: number, height: number): string {
  const [x, y, size] = sky.orb;
  // Keep the moon clear of the welcome text on portrait screens.
  const cx = Math.round((width < height ? Math.max(x, .84) : x) * width);
  const cy = Math.round((1 - y) * height);
  const r = Math.round(Math.min(width, height) * size);
  const fill = css(sky.orbc);
  const glow = r > 0 ? `<ellipse cx="${cx}" cy="${cy}" rx="${r * 5}" ry="${r * 5}" fill="url(#${id}-light)"/>
    <ellipse cx="${cx}" cy="${cy}" rx="${r}" ry="${r}" fill="${fill}"/>` : '';
  return `<defs>
    <linearGradient id="${id}-sky" x2="0" y2="1">
      <stop stop-color="${css(sky.zen)}"/><stop offset=".32" stop-color="${css(sky.mid)}"/><stop offset=".7" stop-color="${css(sky.hor)}"/>
    </linearGradient>
    <radialGradient id="${id}-light">
      <stop stop-color="${fill}" stop-opacity=".88"/><stop offset=".22" stop-color="${fill}" stop-opacity=".34"/><stop offset="1" stop-color="${fill}" stop-opacity="0"/>
    </radialGradient>
    </defs><rect width="${width}" height="${height}" fill="url(#${id}-sky)"/>` + starlight(width, height, sky.sky[0]) + glow;
}

// The ridge line and tree roots share a contour. The same seeded terrain
// noise as the solid scene keeps the hills still as the house changes.
function ridge(width: number, base: number, size: number, z: number, fill: string, trees = ''): string {
  const y = (x: number) => Math.round(base - size * (z + 1.35 * fbm(x / (size * 2), z * 31)));
  const n = Math.min(120, Math.max(24, Math.ceil(width / 14)));
  let d = '';
  for (let i = 0; i <= n; i++) {
    const x = Math.round(i * width / n);
    d += 'L' + x + ' ' + y(x);
  }
  let layer = `<path d="M0 ${base}${d}V${base}Z" fill="${fill}"/>`;
  if (trees) {
    const random = rng(247);
    const count = Math.min(72, Math.ceil(4 * width / size));
    let forest = '';
    for (let i = 0; i <= count; i++) {
      const x = Math.round((i + random() * .3) * width / count);
      const h = Math.round(size * (.2 + random() * .65));
      const w = Math.round(h * .16);
      const trunk = y(x) + 6;
      forest += `M${x} ${trunk - h}l-${w} ${h * .55}h${w * .52}l-${w} ${h * .45}h${w * 3}l-${w} -${h * .45}h${w * .52}Z`;
    }
    layer = `<path d="${forest}" fill="${trees}"/>` + layer;
  }
  return layer;
}

// Reuse one branching evergreen at different sizes across the near ridge.
function grove(id: string, width: number, base: number, size: number, fill: string, frost: boolean): string {
  const pine = `<defs><g id="${id}-pine">
    <path d="M-2 0V-53H2V0Z" fill="#342641"/>
    <path d="M0-100l-12 34 6-3-13 27 8-4-14 31 15-3-3 5 13-3 17 3-3-5 11 3-14-31 8 4-13-27 6 3Z"/>
    <path d="M0-100l-12 34 6-3-13 27 8-4-14 31 16-8 11-25-8 3 9-25-6 2Z" fill="${frost ? '#E7E7FF' : '#6DC5AB'}" opacity="${frost ? '.68' : '.22'}"/>
    <path d="M0-83L-7-60 6-69 1-56 12-45 1-48-7-26 4-34 10-19 21-21" fill="#06173B" opacity=".26"/>
  </g></defs>`;
  const random = rng(37);
  const count = Math.min(28, Math.ceil(2.4 * width / size));
  let out = '';
  for (let i = 0; i <= count; i++) {
    const x = Math.round((i + random() * .7 - .35) * width / count);
    const scale = size * (.55 + random() * 1.35) / 100;
    const colour = blend(fill, '#0B2341', random() * .55);
    out += `<use href="#${id}-pine" transform="translate(${x} ${Math.round(base + 5)}) scale(${scale.toFixed(2)})" fill="${colour}"/>`;
  }
  return pine + out;
}

/** A narrow path widens from the front door. It is scenery, never a target. */
function garden(id: string, width: number, depth: number, x: number, size: number, grass: boolean): string {
  const random = rng(103);
  const edge = x - size * .18;
  const bend = Math.min(depth * .7, size * .57);
  const bottom = edge - bend * 1.4;
  let path = `<path d="M${edge} 0C${edge} ${depth * .6} ${bottom} ${depth * .52} ${bottom} ${depth}
    h${size * .98}C${bottom + size * .98} ${depth * .56} ${x + size * .18} ${depth * .38} ${x + size * .18} 0Z" fill="#A68B82"/>`;
  for (let i = 0; i < 4; i++) {
    const t = (i + .8) / 5;
    const w = size * (.12 + t * .19);
    const left = x - t * bend * .55 - w / 2;
    path += `<path d="M${left} ${depth * t}l${w} -1 -.8 3 -${w} 1Z" fill="#54475F" opacity=".48"/>`;
  }
  if (!grass) return path;
  const petals = ['', '', ''];
  let blades = '';
  const count = Math.min(320, Math.ceil(width * depth / 430));
  for (let i = 0; i < count; i++) {
    const t = random(), a = Math.round(random() * width);
    if (a > bottom - 4 && a < x + size * .73) continue;
    const y = Math.round(t * depth), h = Math.round(size / 24 * (1 + t * random()));
    blades += `M${a} ${y}l-3 -${h} 4 3 2 -5`;
    if (i % 3 === 0) petals[(i / 3) % 3] += `M${a} ${y - h}h.7`;
  }
  return `<ellipse cx="${x}" cy="0" rx="${size * 2}" ry="${size}" fill="url(#${id}-yard)"/>` + path +
    `<path d="${blades}" stroke="#BDD285" opacity=".34" stroke-width="1.5" fill="none"/>` +
    ['#FFD26A', '#FDA2A7', '#AFB3FF'].map((fill, i) =>
      `<path d="${petals[i]}" stroke="${fill}" stroke-width="3.6" stroke-linecap="round"/>`).join('');
}

export function groundArt(id: string, place: PlaceId, colour: string, width: number, height: number, y: number, k: number, door?: number): string {
  const size = Math.max(18, Math.min(145 * k, .17 * height));
  const forest = place === 'hills' || place === 'snow';
  const far = blend(colour, '#514782', .74);
  const near = blend(colour, '#1E375A', .72);
  const top = Math.round(y - 6 * k);
  let out = '';
  if (place !== 'desk') {
    out = ridge(width, top, size, 1.82, far);
    out += ridge(width, top, size, 1, near, forest ? near : '');
    out += ridge(width, top, size, .22, blend(near, '#142D44', .44));
    if (forest) out += grove(id, width, top, size, blend(near, '#0E615E', .68), place === 'snow');
  }
  if (top >= height) return out;
  if (!forest) return out + `<path d="M0 ${top}H${width}V${height}H0Z" fill="${colour}"/>`;
  const lawn = place === 'snow' ? colour : blend(colour, '#276452', .72);
  out += `<defs>
    <linearGradient id="${id}-bank" x2="0" y2="1">
      <stop stop-color="${lawn}"/><stop offset="1" stop-color="${blend(lawn, '#122443', .62)}"/>
    </linearGradient>
    <radialGradient id="${id}-yard">
      <stop stop-color="#FFBC5B" stop-opacity=".6"/><stop offset="1" stop-color="#FFBE61" stop-opacity="0"/>
    </radialGradient>
  </defs><path d="M0 ${top}H${width}V${height}H0Z" fill="url(#${id}-bank)"/>`;
  if (door !== undefined && y < height) {
    out += `<g transform="translate(0 ${y})">` + garden(id, width, height - y, door, size, place === 'hills') + '</g>';
  }
  return out;
}
