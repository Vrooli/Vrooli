// Keep a deferred destination visible until it is ready or the operator moves on.
import { appShellMain, revealInMain } from './appShellScroll';

export function revealWorkspace(findTarget: () => HTMLElement | null, focusTarget = false): () => void {
  let frame = 0;
  let first = true;
  let stopped = false;
  let observedTarget: HTMLElement | null = null;
  const update = () => {
    frame = 0;
    const target = findTarget();
    if (!target) return;
    if (observedTarget !== target) {
      observedTarget = target;
      mutations.disconnect();
      mutations.observe(target, { childList: true, subtree: true });
      resize?.disconnect();
      resize?.observe(target);
    }
    target.querySelector(':scope > details:not([open])')?.setAttribute('open', '');
    if (first && focusTarget) target.focus({ preventScroll: true });
    const viewport = appShellMain()?.getBoundingClientRect();
    const top = target.getBoundingClientRect().top;
    if (first || (viewport && (top < viewport.top || top > viewport.bottom - 48))) revealInMain(target);
    first = false;
  };
  const schedule = () => { if (!stopped && !frame) frame = window.requestAnimationFrame(update); };
  const targetAtStart = findTarget();
  const observationRoot = targetAtStart
    ?? appShellMain()
    ?? document.body;
  const mutations = new MutationObserver(schedule);
  mutations.observe(observationRoot, { childList: true, subtree: true });
  const resize = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(schedule);
  resize?.observe(observationRoot);
  const stop = () => {
    if (stopped) return;
    stopped = true;
    mutations.disconnect();
    resize?.disconnect();
    if (frame) window.cancelAnimationFrame(frame);
    window.clearTimeout(timeout);
    for (const event of ['wheel', 'touchstart', 'pointerdown', 'keydown']) window.removeEventListener(event, stop);
  };
  for (const event of ['wheel', 'touchstart', 'pointerdown', 'keydown']) window.addEventListener(event, stop, { once: true, passive: true });
  const timeout = window.setTimeout(stop, 5000);
  schedule();
  return stop;
}
