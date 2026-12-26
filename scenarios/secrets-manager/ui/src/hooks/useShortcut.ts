import { emitShortcutIntent } from "@vrooli/iframe-bridge/shortcut-intent";
import { useEffect } from "react";

export function useShortcut(handle: (event: KeyboardEvent) => void) {
  useEffect(() => {
    const listen = (event: KeyboardEvent) => {
      if (event.defaultPrevented || event.isComposing) return;
      handle(event);
      if (event.defaultPrevented) {
        const replay = event.key === " ";
        emitShortcutIntent({
          action: replay ? "replay.toggle" : "find.open",
          outcome: "handled",
          chord: replay ? "Space" : event.key === "/" ? "/" : event.metaKey ? "Meta+K" : "Ctrl+K",
          source: "keyboard",
        });
      }
    };
    window.addEventListener("keydown", listen);
    return () => window.removeEventListener("keydown", listen);
  }, [handle]);
}
