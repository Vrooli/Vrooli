/** Replays a one-shot CSS animation class (bump, tick, pop) on an element. */
export function replayClass(el: Element, className: string): void {
  el.classList.remove(className);
  el.getBoundingClientRect(); // force a reflow so the animation starts again
  el.classList.add(className);
}
