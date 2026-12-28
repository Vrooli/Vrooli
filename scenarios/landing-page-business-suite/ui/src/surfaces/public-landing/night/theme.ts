import { clamp, perFrame, prefersCalm, watchSize } from './browser';

/** Each app has its own world: type, colour, corners. `vrooli` is the night they share, `morning` is daylight. */
export type World = 'vrooli' | 'aquila' | 'vega' | 'worlds' | 'morning';

type Value = number | readonly [number, number, number, number];
interface Look {
  bar: Value; ink: Value; line: Value; act: Value; actInk: Value;
  /** Corner radius, bar radius and bar text size in pixels; veil is how much the bar blurs what is behind it. */
  round: Value; barRound: Value; barSize: Value; veil: Value;
}
const LOOKS: Record<World, Look> = {
  vrooli: { bar: [13, 27, 48, 0], ink: [255, 255, 255, 1], line: [255, 255, 255, 0], act: [255, 212, 124, 1], actInk: [34, 26, 12, 1], round: 14, barRound: 18, barSize: 17, veil: 0 },
  aquila: { bar: [10, 26, 49, 0.88], ink: [232, 240, 251, 1], line: [42, 69, 107, 1], act: [214, 255, 63, 1], actInk: [23, 36, 10, 1], round: 12, barRound: 16, barSize: 16, veil: 1 },
  vega: { bar: [9, 15, 24, 0.9], ink: [228, 238, 245, 1], line: [35, 58, 78, 1], act: [92, 233, 211, 1], actInk: [4, 33, 28, 1], round: 3, barRound: 4, barSize: 15.5, veil: 1 },
  worlds: { bar: [255, 253, 244, 0.96], ink: [34, 51, 74, 1], line: [34, 51, 74, 1], act: [255, 204, 86, 1], actInk: [34, 51, 74, 1], round: 24, barRound: 32, barSize: 18, veil: 0 },
  morning: { bar: [251, 245, 230, 0.94], ink: [28, 47, 61, 1], line: [217, 207, 182, 1], act: [255, 212, 124, 1], actInk: [34, 26, 12, 1], round: 14, barRound: 18, barSize: 17, veil: 1 },
};
const PROPERTIES: Record<keyof Look, `--${string}`> = {
  bar: '--bar', ink: '--bar-ink', line: '--bar-line', act: '--act', actInk: '--act-ink', round: '--round', barRound: '--bar-round', barSize: '--bar-size', veil: '--veil',
};
const KEYS = Object.keys(PROPERTIES) as (keyof Look)[];

function blend(a: Value, b: Value, k: number, unit: string): string {
  if (typeof a === 'number' || typeof b === 'number') return `${((a as number) + ((b as number) - (a as number)) * k).toFixed(2)}${unit}`;
  const at = (i: 0 | 1 | 2 | 3) => a[i] + (b[i] - a[i]) * k;
  return `rgba(${String(Math.round(at(0)))},${String(Math.round(at(1)))},${String(Math.round(at(2)))},${at(3).toFixed(3)})`;
}

/** The custom properties for a point between two worlds. */
export function lookStyle(from: World, to: World = from, k = 1): Record<string, string> {
  return Object.fromEntries(KEYS.map(key => [PROPERTIES[key], blend(LOOKS[from][key], LOOKS[to][key], k, key === 'veil' ? '' : 'px')]));
}

const apply = (root: HTMLElement, style: Record<string, string>) => { for (const [name, value] of Object.entries(style)) root.style.setProperty(name, value); };
const ease = (k: number) => k * k * (3 - 2 * k);
const asWorld = (value: string | undefined): World => value && value in LOOKS ? value as World : 'vrooli';

/** Theme follows scroll: sections name their world with `data-world`, and the theme crosses over between them. */
export function followScroll(root: HTMLElement): () => void {
  let edges: { top: number; world: World }[] = [];
  const paint = () => {
    const screen = window.innerHeight, line = window.scrollY + screen * 0.42, reach = screen * 0.3;
    let i = 0;
    while (i < edges.length - 1 && line > (edges[i + 1]?.top ?? Infinity) - reach) i++;
    const here = edges[i], before = edges[i - 1];
    if (!here) return;
    const k = before ? clamp((line - here.top + reach) / (reach * 2), 0, 1) : 1;
    const from = before?.world ?? here.world;
    apply(root, lookStyle(from, here.world, before ? ease(clamp((k - 0.34) / 0.32, 0, 1)) : 1));
    root.dataset.world = k < 0.5 ? from : here.world;
  };
  const measure = () => {
    edges = [...root.querySelectorAll<HTMLElement>('[data-world]')].map(section => ({ top: section.getBoundingClientRect().top + window.scrollY, world: asWorld(section.dataset.world) }));
    paint();
  };
  const frame = perFrame(paint);
  window.addEventListener('scroll', frame.ask, { passive: true });
  window.addEventListener('resize', measure);
  const unwatch = watchSize(root, measure);
  measure();
  return () => { window.removeEventListener('scroll', frame.ask); window.removeEventListener('resize', measure); unwatch(); frame.stop(); };
}

/** A page with one scene changes its world in place. */
export function changeWorld(root: HTMLElement, to: World): () => void {
  const from = asWorld(root.dataset.world);
  root.dataset.world = to;
  if (from === to || prefersCalm()) { apply(root, lookStyle(to)); return () => undefined; }
  const started = performance.now();
  let frame = 0;
  const step = (now: number) => {
    const k = clamp((now - started) / 420, 0, 1);
    apply(root, lookStyle(from, to, ease(k)));
    if (k < 1) frame = requestAnimationFrame(step);
  };
  frame = requestAnimationFrame(step);
  return () => { cancelAnimationFrame(frame); apply(root, lookStyle(to)); };
}
