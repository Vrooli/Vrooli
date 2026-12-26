import { useCallback, useLayoutEffect, useRef } from "react";
import type { Point, Size } from "../api/surfaces";

// The live cursor is a local presentation aid. Its position never depends on
// network acknowledgements or the rate at which remote pictures are painted.
type Phase = "hover" | "press" | "click" | "tap";
function place(target: HTMLElement, point: Point, size: Size) {
  const x = (point.x + 0.5) / size.width;
  const y = (point.y + 0.5) / size.height;
  target.style.left = String(x * 100) + "%";
  target.style.top = String(y * 100) + "%";
  return { x, y };
}

export function usePresenter(size?: Size) {
  const cursor = useRef<HTMLSpanElement>(null);
  const pulse = useRef<HTMLSpanElement>(null);
  const position = useRef<Point>();
  const contact = useRef<{ x: number; y: number; still: boolean; animation: Animation }>();
  useLayoutEffect(() => {
    const target = cursor.current;
    return () => {
      if (target) delete target.dataset.state;
      contact.current?.animation.cancel();
      contact.current = undefined;
      position.current = undefined;
    };
  }, [size]);
  const mark = useCallback(
    (point?: Point, phase: Phase = "hover", input: "direct" | "pad" = "direct") => {
      const target = cursor.current;
      if (!target) return;
      if (!point || !size) {
        delete target.dataset.state;
        delete target.dataset.input;
        return;
      }
      position.current = point;
      if (target.dataset.input !== input) target.dataset.input = input;
      place(target, point, size);
      if (phase === "tap") delete target.dataset.state;
      else target.dataset.state = phase === "press" ? "press" : "hover";
      if (phase !== "click" && phase !== "tap") return;
      const hit = pulse.current;
      if (!hit?.animate || (input === "direct" && target.classList.contains("hidden"))) return;

      // Anchor feedback to the actual contact point, even if the pointer
      // immediately moves away. Reduced motion uses a brief stationary mark.
      const center = place(hit, point, size);
      contact.current?.animation.cancel();
      const still =
        document.documentElement.hasAttribute("data-reduce-motion") ||
        window.matchMedia("(prefers-reduced-motion: reduce)").matches;
      const animation = still
        ? hit.animate([{ opacity: 1 }, { opacity: 1 }], 180)
        : hit.animate(
            [
              { opacity: 1, transform: "translate(-50%, -50%) scale(.55)" },
              { opacity: 0, transform: "translate(-50%, -50%) scale(1.35)" },
            ],
            { duration: 360, easing: "ease-out" },
          );
      contact.current = { ...center, still, animation };
    },
    [size],
  );
  return { cursor, pulse, position, contact, mark };
}
