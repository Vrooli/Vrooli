import { useEffect, useRef } from 'react';
import { prefersCalm } from './browser';
import { createValley, type Valley, type ValleyFrame, type ValleyOptions } from './valley';

type Light = Required<Pick<ValleyFrame, 'hour' | 'lights'>>;

/** The valley behind a page with one scene. When the hour or the lit windows change, it moves there. */
export function ValleyScene({ hour, lights = 0, options, className = '' }: { hour: number; lights?: number; options: (width: number) => ValleyOptions; className?: string }) {
  const canvas = useRef<HTMLCanvasElement>(null), valley = useRef<Valley | null>(null), now = useRef<Light>({ hour, lights });
  useEffect(() => {
    const node = canvas.current;
    if (!node) return;
    let width = 0;
    const fit = () => {
      if (window.innerWidth === width) valley.current?.resize();
      else { width = window.innerWidth; valley.current = createValley(node, options(width)); }
      valley.current?.draw({ ...now.current, travel: 0.2 });
    };
    fit();
    window.addEventListener('resize', fit);
    return () => { window.removeEventListener('resize', fit); valley.current = null; };
  }, [options]);
  useEffect(() => {
    const calm = prefersCalm();
    let frame = 0;
    const step = () => {
      const at = now.current;
      at.hour += (hour - at.hour) * (calm ? 1 : 0.045);
      at.lights += (lights - at.lights) * (calm ? 1 : 0.14);
      const there = Math.abs(hour - at.hour) < 0.01 && Math.abs(lights - at.lights) < 0.02;
      if (there) now.current = { hour, lights };
      valley.current?.draw({ ...now.current, travel: 0.2 });
      if (!there) frame = requestAnimationFrame(step);
    };
    step();
    return () => { cancelAnimationFrame(frame); };
  }, [hour, lights]);
  return <canvas ref={canvas} className={className} aria-hidden="true" />;
}
