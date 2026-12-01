import { useRef } from "react";

/**
 * A ref that always holds the latest value, so a long-lived listener (a
 * `message` handler, a timer) reads current props without being re-subscribed
 * on every render.
 */
export function useLatest<T>(value: T) {
  const ref = useRef(value);
  ref.current = value;
  return ref;
}
