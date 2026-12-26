export type Point = { x: number; y: number };
export const center: Point = { x: 0, y: 0 };
export const fit = { ...center, k: 1 };
export const distance = (a: Point, b: Point) => Math.hypot(a.x - b.x, a.y - b.y);

// Keep the same point under the finger as the distance between contacts changes.
export function zoomAround(old: typeof fit, k: number, at: Point, pan: Point, maxX: number, maxY: number) {
  const limit = (x: number, max: number) => Math.min(max, Math.max(-max, x));
  return {
    k,
    x: limit(((old.x - at.x) * k) / old.k + at.x + pan.x, maxX),
    y: limit(((old.y - at.y) * k) / old.k + at.y + pan.y, maxY),
  };
}
export function canUseViewerKeys(e: KeyboardEvent) {
  return (
    !e.ctrlKey &&
    !e.metaKey &&
    !e.altKey &&
    !document.querySelector("dialog[open]") &&
    !(e.target instanceof HTMLElement && e.target.closest("input,textarea,select,video,[contenteditable]"))
  );
}
