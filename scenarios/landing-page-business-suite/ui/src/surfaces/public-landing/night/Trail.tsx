import { useEffect, useRef, type RefObject } from 'react';
import type { NightProduct } from './nightModel';
import { clamp, perFrame, sectionHref, watchSize } from './browser';
import { Rabbit } from './Marks';

/** One scene on the page: where it is, and the hours that pass while it is on screen. */
export interface NightStop { id: string; product: NightProduct; time: string }

const PAD = 40;
const SPOTS = [0.24, 0.48, 0.72];
type Pair = readonly [number, number];

/** Reads a value off a line of points, in either direction. */
function along(points: readonly Pair[], value: number, from: 0 | 1, to: 0 | 1): number {
  let i = 0;
  while (i < points.length - 2 && value > (points[i + 1]?.[from] ?? Infinity)) i++;
  const a = points[i], b = points[i + 1] ?? a;
  if (!a || !b) return 0;
  return a[to] + (b[to] - a[to]) * clamp((value - a[from]) / Math.max(1e-6, b[from] - a[from]), 0, 1);
}

export function clockText(hour: number): string {
  const minutes = Math.round((hour % 24) * 60);
  return `${String(Math.floor(minutes / 60) % 24).padStart(2, '0')}:${String(minutes % 60).padStart(2, '0')}`;
}

/**
 * The rabbit runs along the night. Scroll is the clock: sections carry
 * `data-from` and `data-to`, and this turns the scroll position into an hour.
 */
export function Trail({ page, stops, onHour }: { page: RefObject<HTMLElement>; stops: readonly NightStop[]; onHour: (hour: number, share: number) => void }) {
  const trail = useRef<HTMLDivElement>(null), runner = useRef<HTMLButtonElement>(null), clock = useRef<HTMLTimeElement>(null);
  const tell = useRef(onHour);
  tell.current = onHour;
  useEffect(() => {
    const root = page.current, line = trail.current, rabbit = runner.current;
    if (!root || !line || !rabbit) return;
    const html = document.documentElement;
    let hours: Pair[] = [], marks: Pair[] = [[0, 0], [1, 1]], range = 1, track = 1, last = -1, width = window.innerWidth, idle = 0, later = 0;
    const paint = (force = false) => {
      const y = clamp(window.scrollY, 0, range);
      if (!force && y === last) return;
      const share = y / range, hour = along(hours, y, 0, 1), q = along(marks, share, 0, 1), x = PAD + q * track;
      tell.current(hour, share);
      rabbit.style.transform = `translateX(${String(x)}px)`;
      line.style.setProperty('--p', q.toFixed(4));
      rabbit.style.setProperty('--nudge', `${String(Math.max(0, 44 - x) - Math.max(0, x - line.clientWidth + 44))}px`);
      rabbit.style.setProperty('--mh', `${(hour * 360).toFixed(1)}deg`);
      rabbit.style.setProperty('--hh', `${(hour * 30).toFixed(1)}deg`);
      const text = clockText(hour);
      if (clock.current) clock.current.textContent = text;
      rabbit.setAttribute('aria-valuenow', String(Math.round(share * 100)));
      rabbit.setAttribute('aria-valuetext', text);
      // Nothing may cover a buy button, so the rabbit steps aside while prices are on screen.
      const prices = root.querySelector('.cost')?.getBoundingClientRect();
      line.classList.toggle('aside', Boolean(prices && prices.top < window.innerHeight * 0.62 && prices.bottom > window.innerHeight * 0.8 && !line.contains(document.activeElement)));
      if (last >= 0 && Math.abs(y - last) > 1) {
        rabbit.classList.add('running'); rabbit.classList.remove('hint');
        window.clearTimeout(idle); idle = window.setTimeout(() => { rabbit.classList.remove('running'); }, 170);
      }
      last = y;
    };
    const measure = () => {
      const screen = window.innerHeight;
      hours = [...root.querySelectorAll<HTMLElement>('[data-from]')].flatMap((section): Pair[] => {
        const box = section.getBoundingClientRect(), middle = box.top + window.scrollY + box.height / 2 - screen / 2;
        const hold = Math.max(0, (box.height - screen) / 2), lead = Number(section.dataset.lead ?? 0.14) * screen;
        return [[Math.max(0, middle - hold - lead), Number(section.dataset.from)], [Math.max(0, middle + hold + 0.14 * screen), Number(section.dataset.to)]];
      });
      const first = hours[0];
      if (!first) return;
      hours[0] = [0, first[1]];
      range = Math.max(1, html.scrollHeight - screen);
      width = window.innerWidth; track = Math.max(1, line.clientWidth - PAD * 2);
      // The apps keep an even distance on the line, however long their parts of the page are.
      const signs = [...line.querySelectorAll<HTMLAnchorElement>('.stopat')];
      marks = [[0, 0], ...signs.map((sign, i): Pair => {
        const spot = SPOTS[i] ?? 0.9, top = document.getElementById(sign.hash.slice(1))?.getBoundingClientRect().top ?? 0;
        sign.style.left = `${String(PAD + spot * track)}px`;
        return [Math.min(0.97, (top + window.scrollY + screen * 0.3) / range), spot];
      }), [1, 1]];
      paint(true);
    };
    const remeasure = () => { window.clearTimeout(later); later = window.setTimeout(measure, 110); };
    // A phone's address bar changes the height all the time; only a new width is a new layout there.
    const resized = () => { if (window.innerWidth !== width || window.innerWidth > 860) remeasure(); };
    const frame = perFrame(() => { paint(); });
    let held: number | null = null;
    const down = (event: PointerEvent) => { held = event.pointerId; rabbit.setPointerCapture(held); rabbit.classList.remove('hint'); };
    const move = (event: PointerEvent) => {
      if (held !== null) window.scrollTo({ top: along(marks, clamp((event.clientX - line.getBoundingClientRect().left - PAD) / track, 0, 1), 1, 0) * range, behavior: 'instant' });
    };
    const up = () => { held = null; };
    const keys = (event: KeyboardEvent) => {
      const step = { ArrowRight: 0.04, ArrowUp: 0.04, ArrowLeft: -0.04, ArrowDown: -0.04, PageUp: 0.15, PageDown: -0.15 }[event.key];
      if (step) window.scrollBy({ top: step * range });
      else if (event.key === 'Home') window.scrollTo({ top: 0 });
      else if (event.key === 'End') window.scrollTo({ top: range });
      else return;
      event.preventDefault();
    };
    window.addEventListener('scroll', frame.ask, { passive: true });
    window.addEventListener('resize', resized);
    rabbit.addEventListener('pointerdown', down); rabbit.addEventListener('pointermove', move);
    rabbit.addEventListener('pointerup', up); rabbit.addEventListener('pointercancel', up); rabbit.addEventListener('keydown', keys);
    const unwatch = watchSize(root, () => { if (Math.abs(html.scrollHeight - window.innerHeight - range) > 2) remeasure(); });
    measure();
    return () => {
      window.removeEventListener('scroll', frame.ask); window.removeEventListener('resize', resized);
      rabbit.removeEventListener('pointerdown', down); rabbit.removeEventListener('pointermove', move);
      rabbit.removeEventListener('pointerup', up); rabbit.removeEventListener('pointercancel', up); rabbit.removeEventListener('keydown', keys);
      unwatch(); frame.stop(); window.clearTimeout(idle); window.clearTimeout(later);
    };
  }, [page, stops]);
  return <div className="trail" ref={trail}>
    <div className="line" aria-hidden="true"><i /></div>
    {stops.slice(0, SPOTS.length).map(stop => <a key={stop.id} className="stopat" href={sectionHref(stop.id)} data-for={stop.product.world} aria-label={`${stop.time}, ${stop.product.name}`}><img src={stop.product.icon} alt="" width={24} height={24} /></a>)}
    <button ref={runner} type="button" className="runner hint" role="slider" aria-label="Time of night" aria-valuemin={0} aria-valuemax={100} aria-valuenow={0} aria-valuetext="18:52">
      <span className="pill"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.3" strokeLinecap="round" aria-hidden="true"><circle cx="12" cy="12" r="10" /><path className="hh" d="M12 12V7.6" /><path className="mh" d="M12 12V5.2" /></svg><time ref={clock}>18:52</time></span>
      <Rabbit />
    </button>
  </div>;
}
