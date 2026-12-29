/** Still scenery for the house, using the light and colours of the selected place. */
import type { Sky } from '../art/places.js';
import { blend, type Vec3 } from '../color.js';
import { rng } from '../hash.js';
import type { PlaceId } from '../types.js';

// Keep the hue of lights brighter than white in the shader.
function css(c: Vec3): string {
  const peak = Math.max(1, ...c);
  return `rgb(${c.map((v) => Math.round(255 * Math.pow(Math.max(0, v) / peak, 1 / 2.2))).join()})`;
}

// Draw the stars in a single path with a fixed upper limit on large screens.
function starlight(width: number, height: number, strength: number): string {
  if (!strength) return '';
  const random = rng(87);
  const count = Math.min(240, Math.round(width * height / 6000));
  let points = '';
  for (let i = 0; i < count; i++) points += `M${Math.round(random() * width)} ${Math.round(random() * height * .78)}h.1`;
  return `<path d="${points}" stroke="#FFEDCE" stroke-width="1.6" stroke-linecap="round" opacity="${strength * .72}"/>`;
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
      <stop stop-color="${css(sky.zen)}"/><stop offset=".42" stop-color="${css(sky.mid)}"/><stop offset=".82" stop-color="${css(sky.hor)}"/>
    </linearGradient>
    <radialGradient id="${id}-light">
      <stop stop-color="${fill}" stop-opacity=".88"/><stop offset=".32" stop-color="${fill}" stop-opacity=".35"/><stop offset="1" stop-color="${fill}" stop-opacity="0"/>
    </radialGradient>
    </defs><rect width="${width}" height="${height}" fill="url(#${id}-sky)"/>` + starlight(width, height, sky.sky[0]) + glow;
}

function pines(width: number, y: number, size: number, colour: string): string {
  const random = rng(247);
  const count = Math.min(60, Math.ceil(2.2 * width / size));
  let d = '';
  for (let i = 0; i <= count; i++) {
    const x = Math.round((i + random() * .3) * width / count);
    const h = Math.round(size * (.38 + random()));
    for (let j = 0; j < 3; j++) {
      const base = Math.round(y - j * h * .24);
      const w = Math.round(h * (.27 - j * .05));
      d += `M${x - w} ${base}l${w} -${Math.round(h * .52)}l${w} ${Math.round(h * .52)}Z`;
    }
  }
  return `<path d="${d}" fill="${colour}"/>`;
}

export function groundArt(place: PlaceId, colour: string, width: number, height: number, y: number, k: number): string {
  const size = Math.max(18, Math.min(145 * k, .17 * height));
  const forest = place === 'hills' || place === 'snow';
  const far = blend(colour, '#7169A9', .48);
  const near = blend(colour, '#182653', .54);
  const top = y - 6 * k;
  let out = '';
  if (place !== 'desk') {
    out += `<path d="M0 ${top - size}q${width * .12} ${-size * 1.2} ${width * .25} 0t${width * .25} 0t${width * .25} 0t${width * .25} 0V${top}H0Z" fill="${far}"/>`;
    out += `<path d="M0 ${top - size * .52}q${width * .24} ${size * .6} ${width * .48} 0t${width * .52} 0V${top}H0Z" fill="${near}"/>`;
    if (forest) out += pines(width, top, size, blend(near, '#112841', .6));
  }
  if (top < height) out += `<path d="M0 ${top}H${width}V${height}H0Z" fill="${colour}"/>`;
  if (forest && y < height) out += `<path d="M0 ${y + size * .4}q${width * .3} ${-size * .65} ${width * .6} 0t${width * .4} 0V${height + size}H0Z" fill="${near}" opacity=".4"/>`;
  return out;
}
