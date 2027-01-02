import { useEffect, type RefObject } from "react";

/**
 * Selection behavior shared by reading surfaces (materialized markdown, source
 * code, message readers).
 *
 * A view with its own scroll is read as a document, but the browser still owns
 * Ctrl/⌘-A at the page level: with focus on the page it selects the whole
 * application, not the view the reader is looking at. These helpers scope that
 * key to the surface whose contents are on screen, while leaving the browser's
 * select-this-field behavior alone inside inputs.
 */

/** True when Ctrl/⌘-A on this target means "select the text in this field". */
export function isTextEntryTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  if (target.isContentEditable) return true;
  const tag = target.tagName;
  if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT") return true;
  // `isContentEditable` is the complete answer in a browser; the attribute
  // fallback also covers hosts (and test DOMs) where it is not implemented.
  return target.closest("[contenteditable=''], [contenteditable='true']") != null;
}

/** Selects everything inside `container`. Returns false when there is nothing to select. */
export function selectNodeContents(container: HTMLElement | null): boolean {
  if (!container || !container.isConnected) return false;
  const selection = typeof window === "undefined" ? null : window.getSelection();
  if (!selection) return false;
  const range = document.createRange();
  range.selectNodeContents(container);
  selection.removeAllRanges();
  selection.addRange(range);
  return true;
}

/**
 * Ctrl/⌘-A selects `container`'s contents instead of the whole application,
 * but only when the reader's attention is already in this surface: focus sits
 * inside it, or the current selection does. A keypress from elsewhere falls
 * through to the browser, so several reading surfaces can coexist without
 * fighting over the shortcut. Presses inside a text field keep their default.
 */
export function useSelectAllWithin(ref: RefObject<HTMLElement | null>): void {
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key.toLowerCase() !== "a" || !(event.ctrlKey || event.metaKey) || event.altKey) return;
      if (isTextEntryTarget(event.target)) return;
      const container = ref.current;
      if (!container) return;
      const active = document.activeElement;
      const focusInside = active != null && container.contains(active);
      let selectionInside = false;
      const selection = window.getSelection();
      if (selection && selection.rangeCount > 0) {
        selectionInside = container.contains(selection.getRangeAt(0).commonAncestorContainer);
      }
      if (!focusInside && !selectionInside) return;
      if (!selectNodeContents(container)) return;
      event.preventDefault();
    };
    window.addEventListener("keydown", onKeyDown, true);
    return () => { window.removeEventListener("keydown", onKeyDown, true); };
  }, [ref]);
}
