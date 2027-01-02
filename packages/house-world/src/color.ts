/** Colours as `#rgb` or `#rrggbb` text. */

const cache = new Map<string, number>();

/** Packed as 0x00BBGGRR, the order the graphics chip reads bytes in. */
export const rgb = (hex: string): number => {
  let v = cache.get(hex);
  if (v === undefined) {
    const s = hex.length === 4 ? hex.replace(/[0-9a-f]/gi, '$&$&') : hex;
    v = (parseInt(s.slice(5, 7), 16) << 16) | (parseInt(s.slice(3, 5), 16) << 8) | parseInt(s.slice(1, 3), 16);
    if (cache.size < 4000) cache.set(hex, v);
  }
  return v;
};

const channel = (v: number): string => Math.max(0, Math.min(255, Math.round(v))).toString(16).padStart(2, '0');

export const tone = (hex: string, k: number): string => {
  const v = rgb(hex);
  return '#' + channel((v & 255) * k) + channel(((v >> 8) & 255) * k) + channel(((v >> 16) & 255) * k);
};

export const blend = (a: string, b: string, t: number): string => {
  const x = rgb(a);
  const y = rgb(b);
  const f = (i: number): string => channel(((x >> (i * 8)) & 255) * (1 - t) + ((y >> (i * 8)) & 255) * t);
  return '#' + f(0) + f(1) + f(2);
};

export type Vec3 = [number, number, number];

/** From screen colour to light. */
export const linear = (hex: string): Vec3 => {
  const v = rgb(hex);
  const f = (i: number): number => {
    const c = ((v >> (i * 8)) & 255) / 255;
    return c < 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  };
  return [f(0), f(1), f(2)];
};
