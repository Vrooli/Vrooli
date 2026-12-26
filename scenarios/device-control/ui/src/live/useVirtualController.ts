import { useCallback, useEffect, useRef, useState, type PointerEvent, type MouseEvent } from "react";
import { holdMilliseconds, limitButtons, updateMilliseconds, type Profile } from "./controller";
import type { Send } from "./inputs";

export function useVirtualController(
  enabled: boolean,
  stateful: boolean,
  profile: Profile | undefined,
  send: Send,
  dispatch: (name: string) => void,
) {
  const held = useRef(new Map<number, string>());
  const timer = useRef<number>();
  const [selected, setSelected] = useState<string[]>([]);
  const clear = useCallback(() => {
    window.clearInterval(timer.current);
    timer.current = undefined;
    if (!held.current.size) return false;
    held.current.clear();
    setSelected([]);
    send({ type: "clear" });
    return true;
  }, [send]);

  useEffect(() => {
    if (!enabled || !stateful) return;
    const visibility = () => {
      if (document.hidden) clear();
    };
    window.addEventListener("blur", clear);
    document.addEventListener("visibilitychange", visibility);
    return () => {
      window.removeEventListener("blur", clear);
      document.removeEventListener("visibilitychange", visibility);
      clear();
    };
  }, [enabled, stateful, clear, profile]);

  function publish() {
    const buttons = limitButtons(profile, [...held.current.values()]);
    setSelected(buttons);
    const refresh = () => {
      if (document.hidden || !document.hasFocus() || document.querySelector("dialog[open]")) {
        clear();
        return;
      }
      send({ type: "controller", buttons, duration_ms: holdMilliseconds });
    };
    window.clearInterval(timer.current);
    timer.current = window.setInterval(refresh, updateMilliseconds);
    refresh();
  }

  function release(event: PointerEvent<HTMLButtonElement>) {
    if (!held.current.has(event.pointerId)) return;
    if (held.current.size === 1) clear();
    else {
      held.current.delete(event.pointerId);
      publish();
    }
  }

  function bind(name: string) {
    return {
      disabled: !enabled,
      "data-active": selected.includes(name),
      onPointerDown(event: PointerEvent<HTMLButtonElement>) {
        if (!enabled || !stateful || event.button !== 0) return;
        event.currentTarget.setPointerCapture(event.pointerId);
        held.current.set(event.pointerId, name);
        publish();
      },
      onPointerUp: release,
      onPointerCancel: release,
      onLostPointerCapture: release,
      onClick(event: MouseEvent<HTMLButtonElement>) {
        // Keyboard activation and assistive click events have no pointer pair.
        if (enabled && (!stateful || event.detail === 0)) dispatch(name);
      },
    };
  }

  return { bind, clear };
}
