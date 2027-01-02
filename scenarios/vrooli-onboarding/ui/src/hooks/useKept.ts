import { useCallback, useState } from "react";
import { useHere } from "../lib/router";
import { isStrings } from "../lib/values";

type Value = string | number | boolean | string[];
type Field<T> = [T, (next: T) => void];
const kept = new Map<string, Value>();

/** State of one screen that is still there when you come back: what you typed, what you unfolded. */
export function useKept<T extends string>(name: string, first: T, choices: readonly T[]): Field<T>;
export function useKept(name: string, first: string): Field<string>;
export function useKept(name: string, first: boolean): Field<boolean>;
export function useKept(name: string, first: number): Field<number>;
export function useKept(name: string, first: string[]): Field<string[]>;
export function useKept<T extends Value>(name: string, first: T, choices?: readonly T[]): Field<T> {
  const { target, path } = useHere();
  const key = JSON.stringify([target, path, name]);
  const [value, setValue] = useState<T>(() => {
    const saved = kept.get(key);
    const matches = (entry: Value | undefined): entry is T => {
      if (choices) return choices.some((choice) => entry === choice);
      if (Array.isArray(first)) return isStrings(entry);
      return typeof entry === typeof first;
    };
    return matches(saved) ? saved : first;
  });
  const set = useCallback((next: T) => {
    kept.set(key, next);
    setValue(next);
  }, [key]);
  return [value, set];
}

export const forgetKept = (): void => { kept.clear(); };
