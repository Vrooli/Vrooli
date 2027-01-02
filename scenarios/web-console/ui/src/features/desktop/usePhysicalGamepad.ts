import { useCallback, useLayoutEffect, useRef, useState } from "react";

export interface PhysicalGamepad {
  index: number;
  id: string;
}

interface PhysicalGamepadOptions<ActionId extends string> {
  targetKey: string | undefined;
  enabled: boolean;
  allowedActionIds: readonly ActionId[];
  onAction: (action: ActionId) => void;
}

// Physical button positions follow the W3C Standard Gamepad layout.
const buttonBindings = [
  [12, "up"], [13, "down"], [14, "left"], [15, "right"],
  [0, "select"], [1, "back"], [16, "home"],
] as const;
const stickBindings = [
  { axis: 0, sign: -1, action: "left" }, { axis: 0, sign: 1, action: "right" },
  { axis: 1, sign: -1, action: "up" }, { axis: 1, sign: 1, action: "down" },
] as const;
const stickPressThreshold = 0.65;
const stickReleaseThreshold = 0.35;

function readGamepads() {
  try {
    if (typeof navigator !== "undefined" && typeof navigator.getGamepads === "function") {
      return Array.from(navigator.getGamepads()).filter((pad): pad is Gamepad =>
        Boolean(pad?.connected && pad.mapping === "standard"));
    }
  } catch {
    // The browser may expose the API while blocking it in an embedded page.
  }
  return undefined;
}

function sameGamepad(a: PhysicalGamepad, b?: PhysicalGamepad) {
  return a.index === b?.index && a.id === b.id;
}

export function usePhysicalGamepad<ActionId extends string>({
  targetKey, enabled, allowedActionIds, onAction,
}: PhysicalGamepadOptions<ActionId>) {
  const [supported, setSupported] = useState(() => typeof navigator !== "undefined" && typeof navigator.getGamepads === "function");
  const [gamepads, setGamepads] = useState<PhysicalGamepad[]>([]);
  const [binding, setBinding] = useState<{ targetKey: string; pad: PhysicalGamepad }>();
  const activeBinding = useRef(binding);
  const options = useRef({ allowedActionIds, onAction });
  const attached = binding?.targetKey === targetKey ? binding?.pad : undefined;
  const actionKey = JSON.stringify([...new Set(allowedActionIds)].sort());

  useLayoutEffect(() => {
    options.current = { allowedActionIds, onAction };
  }, [allowedActionIds, onAction]);

  const detach = useCallback(() => {
    activeBinding.current = undefined;
    setBinding(undefined);
  }, []);

  const refreshGamepads = useCallback(() => {
    const pads = readGamepads();
    setSupported(pads !== undefined);
    const found = (pads ?? []).map(({ index, id }) => ({ index, id }));
    const current = activeBinding.current;
    setGamepads(previous => previous.length === found.length && previous.every((pad, position) => sameGamepad(pad, found[position]))
      ? previous : found);
    if (current && !found.some(pad => sameGamepad(pad, current.pad))) detach();
    return found;
  }, [detach]);

  const attach = (index: number) => {
    if (!targetKey) return;
    const pad = refreshGamepads().find(candidate => candidate.index === index);
    if (!pad) return;
    const next = { targetKey, pad };
    activeBinding.current = next;
    setBinding(next);
  };

  useLayoutEffect(() => {
    if (!targetKey) return;
    refreshGamepads();
    const onDisconnect = (event: GamepadEvent) => {
      const current = activeBinding.current;
      if (current && event.gamepad?.index === current.pad.index) detach();
      refreshGamepads();
    };
    window.addEventListener("gamepadconnected", refreshGamepads);
    window.addEventListener("gamepaddisconnected", onDisconnect);
    window.addEventListener("focus", refreshGamepads);
    return () => {
      detach();
      window.removeEventListener("gamepadconnected", refreshGamepads);
      window.removeEventListener("gamepaddisconnected", onDisconnect);
      window.removeEventListener("focus", refreshGamepads);
    };
  }, [detach, refreshGamepads, targetKey]);

  useLayoutEffect(() => {
    if (!enabled || !attached || !binding) return;
    const allowed = new Map<string, ActionId>(options.current.allowedActionIds.map(action => [action, action]));
    let frame: number | undefined;
    let armed = false;
    let previous = new Set<string>();
    let stick: (typeof stickBindings)[number] | undefined;

    const foreground = () => document.visibilityState === "visible" && document.hasFocus();
    const pause = () => {
      if (frame !== undefined) window.cancelAnimationFrame(frame);
      frame = undefined;
      armed = false;
      previous.clear();
      stick = undefined;
    };
    const poll = () => {
      frame = undefined;
      if (activeBinding.current !== binding || !foreground()) {
        pause();
        return;
      }
      const pad = readGamepads()?.find(candidate => sameGamepad(candidate, attached));
      if (!pad) {
        refreshGamepads();
        return;
      }
      const pressed = new Set<string>();
      for (const [button, action] of buttonBindings) {
        if (pad.buttons[button]?.pressed) pressed.add(action);
      }
      if (!stick || (pad.axes[stick.axis] ?? 0) * stick.sign <= stickReleaseThreshold) {
        let strongest = stickPressThreshold;
        stick = undefined;
        for (const direction of stickBindings) {
          const strength = (pad.axes[direction.axis] ?? 0) * direction.sign;
          if (strength > strongest) {
            stick = direction;
            strongest = strength;
          }
        }
      }
      if (stick) pressed.add(stick.action);
      // Wait for neutral after attachment or suspension and consume at most one new action per sample.
      const next = armed ? [...pressed].find(action => !previous.has(action) && allowed.has(action)) : undefined;
      if (pressed.size === 0 && Math.abs(pad.axes[0] ?? 0) <= stickReleaseThreshold &&
          Math.abs(pad.axes[1] ?? 0) <= stickReleaseThreshold) armed = true;
      previous = pressed;
      frame = window.requestAnimationFrame(poll);
      const action = next === undefined ? undefined : allowed.get(next);
      if (action !== undefined) options.current.onAction(action);
    };
    const resume = () => {
      if (frame === undefined && foreground()) frame = window.requestAnimationFrame(poll);
    };
    const onVisibilityChange = () => foreground() ? resume() : pause();
    window.addEventListener("blur", pause);
    window.addEventListener("focus", resume);
    document.addEventListener("visibilitychange", onVisibilityChange);
    resume();
    return () => {
      pause();
      window.removeEventListener("blur", pause);
      window.removeEventListener("focus", resume);
      document.removeEventListener("visibilitychange", onVisibilityChange);
    };
  }, [actionKey, attached, binding, enabled, refreshGamepads]);

  return { supported, gamepads, attached, attach, detach };
}
