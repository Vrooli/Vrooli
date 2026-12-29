import './SignalMotion.css';
import { useEffect, useRef, useState } from 'react';
import type { mountSignal } from './signal';

export function SignalMotion({ percent, elevated }: { percent: number; elevated: boolean }) {
  const canvas = useRef<HTMLCanvasElement>(null);
  const player = useRef<ReturnType<typeof mountSignal> | undefined>(undefined);
  const active = useRef(elevated);
  const [visible, setVisible] = useState(false);

  useEffect(() => {
    const element = canvas.current;
    if (!element || !window.IntersectionObserver || !window.ResizeObserver || !window.crypto?.subtle) return;
    const reduced = window.matchMedia('(prefers-reduced-motion: reduce), (forced-colors: active)');
    let onscreen = false;
    const sync = () => { setVisible(onscreen && !document.hidden && !reduced.matches); };
    const observer = new IntersectionObserver(entries => {
      onscreen = entries.at(-1)?.isIntersecting ?? false;
      sync();
    });
    observer.observe(element);
    reduced.addEventListener('change', sync);
    document.addEventListener('visibilitychange', sync);
    return () => {
      observer.disconnect();
      reduced.removeEventListener('change', sync);
      document.removeEventListener('visibilitychange', sync);
    };
  }, []);

  useEffect(() => {
    active.current = elevated;
    player.current?.update(elevated);
  }, [elevated]);

  useEffect(() => {
    const element = canvas.current;
    if (!visible || !element) return;
    let cancelled = false;
    void import('./signal').then(async module => {
      if (cancelled) return;
      const art = await module.loadSignal();
      if (!cancelled) player.current = module.mountSignal(element, art, active.current);
    }).catch(() => {
      if (!cancelled) element.dataset.motionError = 'unavailable';
    });
    return () => {
      cancelled = true;
      player.current?.dispose();
      player.current = undefined;
      delete element.dataset.motionError;
    };
  }, [visible]);

  return <canvas ref={canvas} className="signal-motion" aria-hidden="true"
    style={{ maskImage: `conic-gradient(black ${percent}%, transparent ${percent}%)` }} />;
}
