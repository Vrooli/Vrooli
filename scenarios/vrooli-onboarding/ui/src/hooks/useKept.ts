import { useCallback, useState } from "react";
import { useHere } from "../lib/router";

const kept = new Map<string, unknown>();

/** State of one screen that is still there when you come back: what you typed, what you unfolded. */
export function useKept<T>(name: string, first: T): [T, (next: T) => void] {
  const { target, path } = useHere();
  const key = `${target} ${path} ${name}`;
  const [value, setValue] = useState<T>(() => (kept.has(key) ? (kept.get(key) as T) : first));
  const set = useCallback((next: T) => {
    kept.set(key, next);
    setValue(next);
  }, [key]);
  return [value, set];
}

export const forgetKept = (): void => { kept.clear(); };
