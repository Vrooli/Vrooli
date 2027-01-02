/** Small browser questions the night design asks. Each has a quiet answer where the API is missing. */

export type VisitorSystem = 'Windows' | 'macOS' | 'Linux' | '';

/** The server sets <base href="/"> for assets. A fragment must keep the current path and query. */
export function sectionHref(id: string): string {
  return new URL(`#${id}`, window.location.href).href;
}

export function prefersCalm(): boolean {
  return typeof window.matchMedia !== 'function' || window.matchMedia('(prefers-reduced-motion: reduce)').matches;
}

/** The desktop system in front of the visitor, or '' on a phone or tablet. */
export function visitorSystem(agent = navigator.userAgent, touchPoints = navigator.maxTouchPoints): VisitorSystem {
  if (agent.includes('Windows')) return 'Windows';
  if (agent.includes('Mac') && !/iPhone|iPad/.test(agent) && !(touchPoints > 1)) return 'macOS';
  if (agent.includes('Linux') && !agent.includes('Android')) return 'Linux';
  return '';
}

/** Calls back while `node` is near the screen. Without the API everything counts as visible. */
export function watchVisible(node: Element, onChange: (entry: { visible: boolean; above: boolean }) => void, options?: IntersectionObserverInit): () => void {
  if (typeof IntersectionObserver === 'undefined') { onChange({ visible: true, above: false }); return () => undefined; }
  const observer = new IntersectionObserver(entries => {
    const last = entries[entries.length - 1];
    if (last) onChange({ visible: entries.some(entry => entry.isIntersecting), above: last.boundingClientRect.top <= 0 });
  }, options);
  observer.observe(node);
  return () => { observer.disconnect(); };
}

export function watchSize(node: Element, onChange: () => void): () => void {
  if (typeof ResizeObserver === 'undefined') return () => undefined;
  const observer = new ResizeObserver(onChange);
  observer.observe(node);
  return () => { observer.disconnect(); };
}

/** One call per frame, however many times it is asked. */
export function perFrame(run: () => void): { ask: () => void; stop: () => void } {
  let queued = 0;
  return {
    ask: () => { if (!queued) queued = requestAnimationFrame(() => { queued = 0; run(); }); },
    stop: () => { cancelAnimationFrame(queued); queued = 0; },
  };
}

export const clamp = (value: number, low: number, high: number): number => Math.max(low, Math.min(high, value));
