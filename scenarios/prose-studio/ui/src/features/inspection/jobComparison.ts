import { createContext, useCallback, useState } from "react";
import type { Opening } from "../../api/jobs";

// Review edits live only on this writing desk. They never mutate the saved
// opening or enter the generation request, document or external detector input.
export function useJobComparison(initial?: Opening) {
  const [opening, setOpening] = useState<Opening | undefined>(initial);
  const [override, setOverride] = useState<string>();
  const choose = useCallback((next?: Opening) => {
    setOpening(next);
    setOverride(undefined);
  }, []);
  const original = opening?.description?.trim() ?? "";
  return {
    opening,
    description: override ?? original,
    edited: override !== undefined && override !== original,
    choose,
    syncOpening: setOpening,
    edit: setOverride,
  };
}

export const JobComparison = createContext<
  ReturnType<typeof useJobComparison> | undefined
>(undefined);
