import { clamp } from './browser';

/**
 * The valley: one layered landscape, relit for any hour between 18:00 and
 * 32:00 (08:00 the next morning). `draw` paints one frame and nothing runs on
 * its own, so the page decides what moves.
 */
type Rgb = readonly [number, number, number];
/** x and y as a share of the canvas, then size. */
export type House = readonly [number, number, number];
export interface ValleyOptions {
  horizon?: number; sunX?: number; moonDrop?: number; moonY?: number;
  /** Large houses in the foreground, lit one by one. Without them, small cabins dot the ridges. */
  village?: readonly House[];
}
export interface ValleyFrame { hour: number; travel?: number; lights?: number; cloud?: number }
export interface Valley { draw: (frame: ValleyFrame) => void; resize: () => void }

interface Light { top: Rgb; mid: Rgb; low: Rgb; far: Rgb; near: Rgb; stars: number; glow: Rgb }

const hex = (value: string): Rgb => [parseInt(value.slice(1, 3), 16), parseInt(value.slice(3, 5), 16), parseInt(value.slice(5, 7), 16)];
const key = (hour: number, top: string, mid: string, low: string, far: string, near: string, stars: number, glow: string) =>
  ({ hour, light: { top: hex(top), mid: hex(mid), low: hex(low), far: hex(far), near: hex(near), stars, glow: hex(glow) } satisfies Light });

const DUSK = key(18, '#2b5b86', '#c98f86', '#ffd08a', '#d58a6d', '#15283b', 0, '#fff3bf');
const HOURS = [
  DUSK,
  key(18.87, '#17304f', '#75466f', '#f58f5c', '#c9685c', '#0d1b30', 0.25, '#fff0b8'),
  key(20, '#0d1c38', '#3a2d5f', '#b9586a', '#74425f', '#0a1628', 0.6, '#ffd59a'),
  key(21.2, '#081329', '#14264d', '#443f79', '#2f3763', '#071020', 0.9, '#cdd8ff'),
  key(26.2, '#040a18', '#0a1834', '#17315b', '#132746', '#030811', 1, '#cdd8ff'),
  key(29, '#0b1c3c', '#2c3f72', '#b0708a', '#4a4a7c', '#0a1628', 0.5, '#ffe0b0'),
  key(30.1, '#4f8fc0', '#a5c9dc', '#ffd3a0', '#c59a96', '#1f4648', 0, '#fff3c9'),
  key(30.8, '#68bfe2', '#b4e2ec', '#fff0cf', '#9fcabf', '#2b6350', 0, '#fffbe6'),
  key(32, '#74cbe9', '#c2eaf0', '#fff6df', '#a9d3bd', '#33735a', 0, '#fffdf0'),
];

const between = (a: number, b: number, k: number) => a + (b - a) * k;
const mix = (a: Rgb, b: Rgb, k: number): Rgb => [between(a[0], b[0], k), between(a[1], b[1], k), between(a[2], b[2], k)];
const css = (color: Rgb, alpha = 1) => `rgba(${color.map(channel => String(Math.round(channel))).join(',')},${String(alpha)})`;
const smooth = (k: number) => k * k * (3 - 2 * k);

export function lightAt(hour: number): Light {
  const h = clamp(hour, 18, 32);
  const next = Math.max(1, HOURS.findIndex(entry => entry.hour >= h));
  const a = HOURS[next - 1] ?? DUSK;
  const b = HOURS[next] ?? DUSK;
  const k = smooth(clamp((h - a.hour) / (b.hour - a.hour), 0, 1));
  return {
    top: mix(a.light.top, b.light.top, k), mid: mix(a.light.mid, b.light.mid, k), low: mix(a.light.low, b.light.low, k),
    far: mix(a.light.far, b.light.far, k), near: mix(a.light.near, b.light.near, k), glow: mix(a.light.glow, b.light.glow, k),
    stars: between(a.light.stars, b.light.stars, k),
  };
}

/** A seeded generator, so the same valley is drawn on every visit. */
function random(start: number) {
  let seed = start;
  return () => {
    seed = (seed + 0x6d2b79f5) | 0;
    let t = Math.imul(seed ^ (seed >>> 15), 1 | seed);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

const LAYERS = 6;
interface Ridge { path: Path2D; height: (x: number) => number }
interface Cabin { x: number; layer: number; drop: number; size: number }

export function createValley(canvas: HTMLCanvasElement, options: ValleyOptions = {}): Valley | null {
  const { horizon = 0.6, sunX = 0.7, moonDrop = 0.4, moonY, village } = options;
  if (typeof Path2D === 'undefined') return null;
  const context = canvas.getContext('2d');
  if (!context) return null;
  const ctx = context;
  let W = 1, H = 1, density = 1;
  let ridges: Ridge[] = [], stars: { x: number; y: number; r: number; a: number }[] = [], cabins: Cabin[] = [];
  let grain: CanvasPattern | null = null;

  /** The ridge line of one layer: a wide valley, hills, then rough ground. */
  function profile(layer: number) {
    const r = random(31 + layer * 17), p = [r() * 9, r() * 9, r() * 9] as const, d = layer / (LAYERS - 1);
    return (x: number) => {
      const u = x / Math.max(W, 700);
      const valley = Math.pow(Math.abs(u - 0.56) * 1.5, 1.7) * (0.2 - d * 0.05);
      const hills = Math.sin(u * 5.2 + p[0]) * 0.03 + Math.sin(u * 11 + p[1]) * 0.014 + Math.sin(u * 27 + p[2]) * 0.006;
      const base = horizon + 0.02 + Math.pow(d, 1.25) * (0.93 - horizon);
      return (base - valley * (1 - d * 0.6) - hills * (1 + d * 0.3)) * H;
    };
  }

  function ridge(layer: number): Ridge {
    const height = profile(layer), r = random(900 + layer), path = new Path2D();
    const pine = (3 + Math.pow(layer, 1.75) * 2.7) * clamp(H / 850, 0.62, 1.15), span = W * 1.16 + 80;
    path.moveTo(-60, H + 10);
    for (let x = -60; x < span;) {
      const w = pine * (0.5 + r() * 0.55), tall = pine * (0.9 + r() * r() * 2.4), g = height(x + w / 2);
      path.lineTo(x, height(x) + 1);
      if (layer > 1) {
        for (const [across, up] of [[0.28, 0.34], [0.2, 0.36], [0.4, 0.68], [0.34, 0.7], [0.5, 1], [0.66, 0.7], [0.6, 0.68], [0.8, 0.36], [0.72, 0.34]] as const) path.lineTo(x + w * across, g - tall * up);
      } else path.lineTo(x + w * 0.5, g - tall);
      x += w * (0.78 + r() * 0.25);
    }
    path.lineTo(span, H + 10);
    path.closePath();
    return { path, height };
  }

  function speckle(r: () => number): CanvasPattern | null {
    const tile = document.createElement('canvas');
    tile.width = tile.height = 128;
    const paint = tile.getContext('2d');
    if (!paint) return null;
    const pixels = paint.createImageData(128, 128);
    for (let i = 0; i < pixels.data.length; i += 4) {
      pixels.data[i] = pixels.data[i + 1] = pixels.data[i + 2] = r() > 0.5 ? 255 : 0;
      pixels.data[i + 3] = r() * 15;
    }
    paint.putImageData(pixels, 0, 0);
    return ctx.createPattern(tile, 'repeat');
  }

  function resize() {
    const box = canvas.getBoundingClientRect();
    W = Math.max(1, box.width); H = Math.max(1, box.height);
    density = Math.min(window.devicePixelRatio || 1, W < 600 ? 2 : 1.5);
    canvas.width = Math.round(W * density); canvas.height = Math.round(H * density);
    ridges = Array.from({ length: LAYERS }, (_, layer) => ridge(layer));
    const r = random(7), q = random(52);
    stars = Array.from({ length: Math.round(clamp((W * H) / 5200, 90, 260)) }, () => ({ x: r() * W, y: Math.pow(r(), 1.25) * H * 0.74, r: 0.35 + r() * r() * 1.35, a: 0.35 + r() * 0.65 }));
    cabins = Array.from({ length: 14 }, (_, i) => ({ x: (0.06 + ((i * 0.381 + 0.13) % 0.88)) * W, layer: 3 + (i % 2), drop: (0.03 + q() * 0.035) * H, size: 0.75 + q() * 0.5 }));
    grain = speckle(r);
  }

  function disc(x: number, y: number, radius: number, color: Rgb, halo: Rgb, strength: number) {
    const glow = ctx.createRadialGradient(x, y, radius * 0.6, x, y, radius * 5.4);
    glow.addColorStop(0, css(halo, 0.62 * strength)); glow.addColorStop(0.28, css(halo, 0.26 * strength)); glow.addColorStop(1, css(halo, 0));
    ctx.fillStyle = glow; ctx.fillRect(0, 0, W, H);
    ctx.fillStyle = css(color); ctx.beginPath(); ctx.arc(x, y, radius, 0, 7); ctx.fill();
  }

  function sky(light: Light, hour: number, travel: number, cloud: number) {
    const line = horizon * H;
    const air = ctx.createLinearGradient(0, 0, 0, line + H * 0.12);
    air.addColorStop(0, css(light.top)); air.addColorStop(0.55, css(light.mid)); air.addColorStop(1, css(light.low));
    ctx.fillStyle = air; ctx.fillRect(0, 0, W, H);
    if (light.stars > 0.02) {
      ctx.fillStyle = '#fff';
      for (const star of stars) { ctx.globalAlpha = light.stars * star.a; ctx.beginPath(); ctx.arc((star.x - travel * W * 0.05 + W) % W, star.y, star.r, 0, 7); ctx.fill(); }
      ctx.globalAlpha = 1;
    }
    const radius = clamp(Math.min(W, H * 1.1) * 0.115, 44, 118);
    if (hour < 21) disc(W * sunX, line - H * 0.055 + (hour - 18.87) * H * 0.2, radius, light.glow, light.low, 1);
    if (hour > 20.6 && hour < 30.2) {
      const k = (hour - 20.6) / 9.6, arc = Math.pow(1 - Math.sin(k * Math.PI), 1.4) * H * moonDrop;
      ctx.globalAlpha = 1 - cloud;
      disc(W * (0.95 - k * 0.12), H * (moonY ?? 0.12) + arc, radius * 0.34, [238, 240, 226], [150, 170, 225], 0.5);
      ctx.globalAlpha = 1;
    }
    if (hour > 29) disc(W * (W < 600 ? 0.84 : 0.9), line + H * 0.08 - (hour - 29) * H * 0.24, radius * 0.82, light.glow, [255, 226, 160], 0.95);
  }

  /** How lit the nth window is. Lights go out as the sun comes up. */
  const lit = (lights: number, index: number, hour: number) => clamp(lights - index, 0, 1) * clamp((30 - hour) / 0.9, 0, 1);

  function cabin({ x, layer, drop, size }: Cabin, ground: number, on: number, near: Rgb) {
    const y = ground + drop, s = size * clamp(H / 850, 0.7, 1.1) * (layer === 4 ? 1.25 : 0.9);
    const glow = ctx.createRadialGradient(x, y, 0, x, y, 40 * s);
    glow.addColorStop(0, `rgba(255,205,110,${String(0.5 * on)})`); glow.addColorStop(1, 'rgba(255,205,110,0)');
    ctx.fillStyle = glow; ctx.fillRect(x - 40 * s, y - 40 * s, 80 * s, 80 * s);
    ctx.fillStyle = css(near); ctx.beginPath();
    for (const [dx, dy] of [[-11, -6], [0, -15], [11, -6], [9, -6], [9, 7], [-9, 7], [-9, -6]] as const) ctx.lineTo(x + dx * s, y + dy * s);
    ctx.fill();
    ctx.fillStyle = `rgba(255,214,128,${String(on)})`; ctx.fillRect(x - 3 * s, y - 3.5 * s, 6 * s, 7 * s);
  }

  function house([x, y, size]: House, on: number, light: Light) {
    const k = size * clamp(Math.min(W, H) / 700, 0.62, 1.3);
    ctx.save(); ctx.translate(x * W, y * H); ctx.scale(k, k);
    if (on > 0.01) {
      const glow = ctx.createRadialGradient(0, 0, 4, 0, 0, 92);
      glow.addColorStop(0, `rgba(255,198,96,${String(0.55 * on)})`); glow.addColorStop(1, 'rgba(255,198,96,0)');
      ctx.fillStyle = glow; ctx.fillRect(-92, -92, 184, 184);
    }
    ctx.fillStyle = css(mix(light.near, [0, 0, 0], 0.25)); ctx.beginPath();
    for (const [dx, dy] of [[-31, -10], [0, -36], [12, -26], [12, -38], [19, -38], [19, -20], [31, -10], [25, -10], [25, 21], [-25, 21], [-25, -10]] as const) ctx.lineTo(dx, dy);
    ctx.fill();
    ctx.fillStyle = on > 0.01 ? `rgba(255,214,128,${String(0.12 + 0.88 * on)})` : css(mix(light.near, light.low, 0.16));
    for (const left of [-15, 3]) for (const [dx, dy] of [[0, -7], [6.8, -7], [0, 0.8], [6.8, 0.8]] as const) ctx.fillRect(left + dx, dy, 5.4, 6.4);
    ctx.restore();
  }

  function draw({ hour, travel = 0, lights = 0, cloud = 0 }: ValleyFrame) {
    const light = lightAt(hour), line = horizon * H;
    ctx.setTransform(density, 0, 0, density, 0, 0);
    ctx.clearRect(0, 0, W, H);
    sky(light, hour, travel, cloud);
    ridges.forEach((layer, i) => {
      const depth = i / (LAYERS - 1);
      ctx.save(); ctx.translate(-travel * W * 0.11 * (0.2 + depth), 0);
      ctx.fillStyle = css(mix(light.far, light.near, Math.pow(depth, 0.82)));
      ctx.fill(layer.path);
      if (!village) cabins.forEach((home, n) => {
        const on = lit(lights, n, hour);
        if (home.layer === i && on > 0) cabin(home, layer.height(home.x), on, light.near);
      });
      ctx.restore();
      if (i < LAYERS - 1) { // the air between the ridges
        const haze = ctx.createLinearGradient(0, line, 0, H);
        haze.addColorStop(0, css(light.low, 0)); haze.addColorStop(1, css(light.low, 0.055));
        ctx.fillStyle = haze; ctx.fillRect(0, line - H * 0.2, W, H);
      }
    });
    village?.forEach((home, n) => { house(home, lit(lights, n, hour), light); });
    if (grain) { ctx.fillStyle = grain; ctx.fillRect(0, 0, W, H); }
  }

  resize();
  return { draw, resize };
}
