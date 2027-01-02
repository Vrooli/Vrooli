import { useCallback, useLayoutEffect, useRef, useState } from "react";

export function readDraft(key: string): string {
  try {
    return localStorage.getItem(key) ?? "";
  } catch {
    return "";
  }
}

export function writeDraft(key: string, text: string): boolean {
  try {
    if (text) localStorage.setItem(key, text);
    else localStorage.removeItem(key);
    return true;
  } catch {
    return false;
  }
}

/** One mounted composer owns one key. Route changes remount the owner. */
export function useComposerDraft(key: string) {
  const [value, setValue] = useState(() => readDraft(key));
  const pending = useRef<string | null>(null);
  const timer = useRef<number>();
  const mounted = useRef(false);

  const flush = useCallback(() => {
    window.clearTimeout(timer.current);
    if (pending.current !== null && writeDraft(key, pending.current)) pending.current = null;
  }, [key]);

  useLayoutEffect(() => {
    mounted.current = true;
    window.addEventListener("pagehide", flush);
    return () => {
      mounted.current = false;
      window.removeEventListener("pagehide", flush);
      flush();
    };
  }, [flush]);

  const change = useCallback((text: string) => {
    if (!mounted.current) return;
    setValue(text);
    pending.current = text;
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(flush, 250);
  }, [flush]);

  const stage = useCallback(() => {
    // The blank field during delivery is not a user edit. Keep the last
    // draft recoverable until the corresponding operation succeeds.
    flush();
    setValue("");
    return () => {
      if (pending.current === value) pending.current = null;
      if (value && readDraft(key) === value) writeDraft(key, "");
    };
  }, [flush, key, value]);

  return { value, change, stage };
}
