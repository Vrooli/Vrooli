import { useId } from "react";

export const W = 336;
export const H = 96;

/** Unique gradient ids per drawing; several scenes can share a page. */
export function useDuskIds() {
  const base = useId().replace(/:/g, "");
  return { sky: `${base}-sky`, glow: `${base}-glow`, moon: `${base}-moon`, cone: `${base}-cone`, sun: `${base}-sun`, rise: `${base}-rise`, fill: `${base}-fill`, window: `${base}-window` };
}
export type DuskIds = ReturnType<typeof useDuskIds>;

