import { useCallback, useSyncExternalStore } from "react";

// The storage event only reaches other documents. Notify subscribers in this
// document too, without including private content in the event.
const changed = "audio-tools:local-snapshot";

export function useLocalSnapshot(key: string, normalize?: (raw: string | null) => string | null) {
  const read = useCallback(() => {
    try {
      const value = localStorage.getItem(key);
      return normalize ? normalize(value) : value;
    }
    catch { return undefined; }
  }, [key, normalize]);
  const subscribe = useCallback((refresh: () => void) => {
    const sync = (event: StorageEvent) => {
      if (event.key === null || event.key === key || normalize) refresh();
    };
    window.addEventListener("storage", sync);
    window.addEventListener(changed, refresh);
    return () => {
      window.removeEventListener("storage", sync);
      window.removeEventListener(changed, refresh);
    };
  }, [key, normalize]);
  const raw = useSyncExternalStore(subscribe, read, () => undefined);
  const write = useCallback((
    change: string | null | ((current: string | null) => string | null),
    expected = raw,
  ) => {
    const current = read();
    if (current === undefined || (typeof change !== "function" && current !== expected)) throw new Error("storage");
    const next = typeof change === "function" ? change(current) : change;
    if (next === null) localStorage.removeItem(key);
    else localStorage.setItem(key, next);
    window.dispatchEvent(new Event(changed));
  }, [key, raw, read]);
  return { raw, read, write };
}
