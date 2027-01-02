import { useEffect } from "react";

// The rail and margin stay in the desktop reading order. Only their compact
// overlays capture focus, returning it to the trigger when dismissed.
export function useDrawer(name: string) {
  useEffect(() => {
    if (!name) return;
    const rail = name === "rail";
    const panel = document.getElementById(rail ? "rail" : "aside");
    const trigger = document.querySelector<HTMLElement>(
      rail ? '[data-do="contents"]' : ".edOpen",
    );
    if (!panel || !trigger?.getClientRects().length) return;
    const controls = () =>
      Array.from(
        panel.querySelectorAll<HTMLElement>(
          "a[href],button:not(:disabled),select,textarea,input",
        ),
      ).filter((el) => el.getClientRects().length);
    controls()[0]?.focus({ preventScroll: true });
    function trap(e: KeyboardEvent) {
      if (e.key !== "Tab") return;
      const items = controls();
      const end = items[items.length - 1];
      const start = items[0];
      if (!start || !end) return;
      if (
        !panel?.contains(document.activeElement) ||
        document.activeElement === (e.shiftKey ? start : end)
      ) {
        e.preventDefault();
        (e.shiftKey ? end : start).focus();
      }
    }
    document.addEventListener("keydown", trap);
    return () => {
      document.removeEventListener("keydown", trap);
      trigger.focus({ preventScroll: true });
    };
  }, [name]);
}
