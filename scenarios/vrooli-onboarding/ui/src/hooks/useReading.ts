import type { PlanChangeResponse } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { useEffect, useState } from "react";
import { contentOf } from "../lib/plan";

/** Nobody reads a new plan in less. Until then the yes is off. */
const LOOK_MS = 700;

export interface Reading {
  /** What is on the screen now, as one text. Empty while there is no plan. */
  content: string;
  /** Another plan than the one that was read first. */
  changed: boolean;
  /** It stood still long enough to be read. */
  settled: boolean;
}

/**
 * A yes is only for what a person has read. A plan is made anew when it runs out, or when the library moves.
 * When it says the same, nobody notices. When it says something else, that is said, and an old press does not count.
 */
export function useReading(plan: PlanChangeResponse | undefined): Reading {
  const content = plan ? contentOf(plan) : "";
  const [read, setRead] = useState({ content, changed: false });
  const [settled, setSettled] = useState(true);
  if (content !== read.content) {
    // No plan in between means that the person asked for something else. That is no surprise.
    const changed = read.content !== "" && content !== "";
    setRead({ content, changed });
    if (changed) setSettled(false);
  }
  useEffect(() => {
    if (settled) return;
    const timer = setTimeout(() => { setSettled(true); }, LOOK_MS);
    return () => { clearTimeout(timer); };
  }, [settled, content]);
  return { content, changed: read.changed, settled };
}
