import type { HTMLAttributes } from "react";
import { Slot } from "./Slot";

/**
 * Slot decorates an element it is given, and JSON args cannot carry an element.
 * The story's `children` text becomes the label of the one button the slot
 * merges the remaining props onto; no text leaves the slot nothing to merge.
 */
export function AsChild({ args }: { args: HTMLAttributes<HTMLElement> }) {
  const { children, ...merged } = args;
  return <Slot {...merged}>{children ? <button type="button">{children}</button> : children}</Slot>;
}
