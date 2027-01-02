import { memo, useEffect, useMemo, useRef, useState, type CSSProperties } from "react";

import { renderPlate, type PlateArt, type PlateIngredient, type PlateState } from "./plate";

export type PlateProps = {
  /** Stable identity (recipe id or name) — the drawing's seed. */
  seed: string;
  name?: string;
  kcal?: number;
  ingredients?: readonly PlateIngredient[];
  art?: PlateArt;
  state?: PlateState;
  /**
   * CSS length for the plate's box. Omit to let the caller's class size it
   * (each surface sets `--s`); when omitted the box falls back to 48px.
   */
  size?: number | string;
  className?: string;
  /** Draw the eat tick for the `eaten` state (default on). */
  tick?: boolean;
  /** In long galleries, reserve the box and draw only near the viewport. */
  lazy?: boolean;
};

// One viewport observer for the whole gallery. Unsubscribe each plate as
// soon as it is drawn so revisiting a row does not restart its animation.
const pending = new WeakMap<Element, () => void>();
let viewport: IntersectionObserver | undefined;

function observePlate(element: Element, draw: () => void) {
  const observer = viewport ??= new IntersectionObserver((entries, source) => {
    for (const entry of entries) {
      if (!entry.isIntersecting) continue;
      source.unobserve(entry.target);
      pending.get(entry.target)?.();
      pending.delete(entry.target);
    }
  }, { rootMargin: "200px 0px" });
  pending.set(element, draw);
  observer.observe(element);
  return () => {
    pending.delete(element);
    observer.unobserve(element);
  };
}

/**
 * A meal's drawn plate — an SVG face built from the meal's own ingredients, so
 * a meal never needs a photo to look finished. Deterministic: the same seed and
 * ingredients always draw the same plate.
 */
export const Plate = memo(function Plate({ seed, name, kcal, ingredients, art, state = "full", size, className, tick, lazy }: PlateProps) {
  const box = useRef<HTMLSpanElement>(null);
  const [visible, setVisible] = useState(() => !lazy || typeof IntersectionObserver === "undefined");
  useEffect(() => {
    const element = box.current;
    if (!element || visible || !lazy) return;
    return observePlate(element, () => setVisible(true));
  }, [visible, lazy]);
  const ingredientKey = ingredients?.map((item) => `${item.name}:${item.quantity ?? ""}:${item.unit ?? ""}`).join("|") ?? "";
  const artKey = JSON.stringify(art);
  const markup = useMemo(
    () => lazy && !visible ? "" : renderPlate({ seed, name, kcal, ingredients, art }, { state, tick }),
    // The primitive inputs are flattened to stable strings so a fresh array
    // literal from the caller does not defeat memoisation.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [lazy, visible, seed, name, kcal, ingredientKey, artKey, state, tick],
  );
  const style = size === undefined ? undefined : ({ "--s": typeof size === "number" ? `${size}px` : size } as CSSProperties);
  return <span ref={box} className={`art${className ? ` ${className}` : ""}`} style={style} aria-hidden="true" dangerouslySetInnerHTML={{ __html: markup }} />;
});
