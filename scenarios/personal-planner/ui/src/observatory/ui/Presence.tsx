import { useEffect, useRef, useState, type ReactElement } from "react";

/** How long a closing layer keeps its exit animation before it unmounts (matches the CSS). */
export const EXIT_MS = 320;

/**
 * Keeps the last open content mounted while it plays its exit animation.
 * `render(closing)` receives true during the exit so it can add the closing class.
 */
export function Presence<T>({ value, render }: { value: T | null; render: (value: T, closing: boolean) => ReactElement }) {
  const [shown, setShown] = useState<T | null>(value);
  const [closing, setClosing] = useState(false);
  const last = useRef(value);
  useEffect(() => {
    if (value !== null) {
      last.current = value;
      setShown(value);
      setClosing(false);
      return;
    }
    if (last.current === null) return;
    setClosing(true);
    const timer = window.setTimeout(() => { last.current = null; setShown(null); setClosing(false); }, EXIT_MS);
    return () => window.clearTimeout(timer);
  }, [value]);
  return shown === null ? null : render(shown, closing);
}
