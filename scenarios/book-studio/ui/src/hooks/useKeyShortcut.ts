import { useEffect, useRef } from "react";

interface KeyShortcutOptions {
  /** Off while false; the listener is removed. */
  enabled?: boolean;
  /** Also fire while the operator is typing in a field. Off by default so a letter key never steals a keystroke. */
  whileTyping?: boolean;
}

function isTyping(target: EventTarget | null): boolean {
  return target instanceof HTMLElement && (target.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(target.tagName));
}

/**
 * Run a handler when one unmodified key is pressed anywhere in the window.
 * `key` is compared without case, so "m" also answers Shift-less "M" on caps
 * lock. Held keys do not repeat.
 */
export function useKeyShortcut(key: string, handler: () => void, { enabled = true, whileTyping = false }: KeyShortcutOptions = {}) {
  const latest = useRef(handler);
  latest.current = handler;
  useEffect(() => {
    if (!enabled) return undefined;
    const wanted = key.toLowerCase();
    function onKeyDown(event: KeyboardEvent) {
      if (event.key.toLowerCase() !== wanted || event.metaKey || event.ctrlKey || event.altKey || event.repeat) return;
      if (!whileTyping && isTyping(event.target)) return;
      event.preventDefault();
      latest.current();
    }
    window.addEventListener("keydown", onKeyDown);
    return () => { window.removeEventListener("keydown", onKeyDown); };
  }, [key, enabled, whileTyping]);
}
