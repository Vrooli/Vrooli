/**
 * Press, drag and pinch on the canvas. A vertical swipe still scrolls the page:
 * the canvas only keeps sideways drags and two fingers.
 */
export interface PointerHooks {
  press(x: number, y: number): void;
  /** The pointer is over (x, y), or has left when null. Returns true over something pressable. */
  hover(at: [number, number] | null): boolean;
  drag(dx: number, dy: number): void;
  release(): void;
  /** Magnify by `factor` about (x, y), and move by (dx, dy). */
  pinch(factor: number, x: number, y: number, dx: number, dy: number): void;
}

const SLOP = 7;

export function listen(canvas: HTMLCanvasElement, hooks: PointerHooks): () => void {
  const down = new Map<number, { x: number; y: number }>();
  let start: { x: number; y: number } | null = null;
  let dragging = false;
  const before = { touch: canvas.style.touchAction, cursor: canvas.style.cursor };
  canvas.style.touchAction = 'pan-y';

  const at = (e: PointerEvent | WheelEvent): { x: number; y: number } => {
    const box = canvas.getBoundingClientRect();
    return { x: e.clientX - box.left, y: e.clientY - box.top };
  };
  const two = () => {
    const [a, b] = [...down.values()] as [{ x: number; y: number }, { x: number; y: number }];
    return { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2, d: Math.hypot(a.x - b.x, a.y - b.y) };
  };

  const onDown = (e: PointerEvent) => {
    if (e.pointerType === 'mouse' && e.button !== 0) return;
    const p = at(e);
    down.set(e.pointerId, p);
    start = down.size === 1 ? p : null;
    dragging = false;
  };
  const onMove = (e: PointerEvent) => {
    const p = at(e);
    const last = down.get(e.pointerId);
    if (!last) {
      canvas.style.cursor = hooks.hover([p.x, p.y]) ? 'pointer' : '';
      return;
    }
    if (down.size === 2) {
      const a = two();
      down.set(e.pointerId, p);
      const b = two();
      if (a.d > 0) hooks.pinch(b.d / a.d, b.x, b.y, b.x - a.x, b.y - a.y);
      return;
    }
    if (!dragging && start && Math.hypot(p.x - start.x, p.y - start.y) > SLOP) {
      dragging = true;
      canvas.setPointerCapture?.(e.pointerId);
    }
    if (dragging) hooks.drag(p.x - last.x, p.y - last.y);
    down.set(e.pointerId, p);
  };
  const end = (e: PointerEvent, press: boolean) => {
    if (!down.delete(e.pointerId)) return;
    if (press && start && !dragging && !down.size) {
      const p = at(e);
      hooks.press(p.x, p.y);
    }
    if (!down.size) {
      if (dragging) hooks.release();
      start = null;
      dragging = false;
    }
  };
  const onUp = (e: PointerEvent) => end(e, true);
  const onCancel = (e: PointerEvent) => end(e, false);
  const onLeave = () => {
    hooks.hover(null);
  };
  // A trackpad pinch arrives as a wheel with ctrl held. A plain wheel scrolls the page.
  const onWheel = (e: WheelEvent) => {
    if (!e.ctrlKey) return;
    e.preventDefault();
    const p = at(e);
    hooks.pinch(Math.exp(-e.deltaY * 0.01), p.x, p.y, 0, 0);
  };

  canvas.addEventListener('pointerdown', onDown);
  canvas.addEventListener('pointermove', onMove);
  canvas.addEventListener('pointerup', onUp);
  canvas.addEventListener('pointercancel', onCancel);
  canvas.addEventListener('pointerleave', onLeave);
  canvas.addEventListener('wheel', onWheel, { passive: false });
  return () => {
    canvas.removeEventListener('pointerdown', onDown);
    canvas.removeEventListener('pointermove', onMove);
    canvas.removeEventListener('pointerup', onUp);
    canvas.removeEventListener('pointercancel', onCancel);
    canvas.removeEventListener('pointerleave', onLeave);
    canvas.removeEventListener('wheel', onWheel);
    canvas.style.touchAction = before.touch;
    canvas.style.cursor = before.cursor;
  };
}
