// Keep a deferred destination visible until it is ready or the operator moves on.
import { appShellMain } from './appShellScroll';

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
    const top = target.getBoundingClientRect().top;
    const headerBottom = document.querySelector('header')?.getBoundingClientRect().bottom ?? 0;
    if (first || top < headerBottom || top > window.innerHeight - 48) {
      // Some embedded WebViews and test DOMs omit this optional browser method.
      const scrollIntoView = Reflect.get(target, 'scrollIntoView');
      if (typeof scrollIntoView === 'function') Reflect.apply(scrollIntoView, target, [{ block: 'start' }]);
    }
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
