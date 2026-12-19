import { useCallback, useEffect, useRef, type RefObject } from "react";

/** Below this scroll range the dolly still uses 700 px, so short pages move the camera gently. */
const MIN_RANGE = 700;
const SPRING = 0.14;
const SETTLE = 0.0008;

/**
 * Scroll is a camera, not a slide: the scroll position (0–1) scrubs a slow
 * dolly toward each scene's focal point. A light spring smooths wheel steps and
 * the camera settles exactly where scrolling stops. With `still`, it follows
 * scroll directly. Writes `--cam` straight onto the world element, so scrolling
 * never re-renders React.
 */
export function useScrollCamera(world: RefObject<HTMLElement | null>, still: boolean) {
  const cur = useRef(0);
  const target = useRef(0);
  const frame = useRef(0);

  const paint = useCallback((v: number) => world.current?.style.setProperty("--cam", v.toFixed(4)), [world]);

  const step = useCallback(() => {
    frame.current = 0;
    const d = target.current - cur.current;
    cur.current = Math.abs(d) < SETTLE ? target.current : cur.current + d * SPRING;
    paint(cur.current);
    if (cur.current !== target.current) frame.current = requestAnimationFrame(step);
  }, [paint]);

  const onScroll = useCallback((el: HTMLElement) => {
    const range = Math.max(MIN_RANGE, el.scrollHeight - el.clientHeight);
    target.current = Math.min(1, el.scrollTop / range);
    if (still) {
      cur.current = target.current;
      paint(cur.current);
      return;
    }
    if (!frame.current) frame.current = requestAnimationFrame(step);
  }, [still, step, paint]);

  const reset = useCallback(() => {
    cancelAnimationFrame(frame.current);
    frame.current = 0;
    cur.current = 0;
    target.current = 0;
    paint(0);
  }, [paint]);

  useEffect(() => () => cancelAnimationFrame(frame.current), []);
  return { onScroll, reset };
}
