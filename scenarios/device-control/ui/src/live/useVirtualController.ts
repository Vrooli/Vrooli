import { useCallback, useEffect, useRef, useState, type PointerEvent, type MouseEvent } from "react";
import { holdMilliseconds, limitButtons, stickAxisValues, updateMilliseconds, type Profile } from "./controller";
import type { Send } from "./inputs";

type Side = "left" | "right";
type StickPosition = { x: number; y: number };
type Fallback = Partial<Record<"up" | "down" | "left" | "right", string>>;
type StickOptions = { click?: string; fallback?: Fallback };

const neutral = (): Record<Side, StickPosition> => ({
  left: { x: 0, y: 0 },
  right: { x: 0, y: 0 },
});

function round(value: number) {
  return Math.round(value * 50) / 50;
}

function stickPosition(rect: DOMRect, clientX: number, clientY: number): StickPosition {
  const radiusX = rect.width / 2;
  const radiusY = rect.height / 2;
  if (!radiusX || !radiusY) return { x: 0, y: 0 };
  let x = (clientX - (rect.left + radiusX)) / radiusX;
  let y = (clientY - (rect.top + radiusY)) / radiusY;
  const magnitude = Math.hypot(x, y);
  if (magnitude > 1) {
    x /= magnitude;
    y /= magnitude;
  }
  // A small deadzone keeps a resting thumb from sending jitter, while the
  // full travel still reaches the published axis endpoints.
  const deadzone = 0.12;
  const scaled = Math.max(0, Math.min(1, (Math.hypot(x, y) - deadzone) / (1 - deadzone)));
  const direction = Math.atan2(y, x);
  return {
    x: round(Math.cos(direction) * scaled),
    y: round(Math.sin(direction) * scaled),
  };
}

export function useVirtualController(
  enabled: boolean,
  stateful: boolean,
  profile: Profile | undefined,
  send: Send,
  dispatch: (name: string) => void,
) {
  const held = useRef(new Map<number, string>());
  const pointers = useRef(
    new Map<
      number,
      {
        side: Side;
        rect: DOMRect;
        startX: number;
        startY: number;
        moved: boolean;
        click?: string;
        fallback?: Fallback;
        keyTimer?: number;
        lastDirection?: string;
      }
    >(),
  );
  const sticks = useRef<Record<Side, StickPosition>>(neutral());
  const timer = useRef<number>();
  const active = useRef(false);
  const [selected, setSelected] = useState<string[]>([]);
  const [positions, setPositions] = useState<Record<Side, StickPosition>>(neutral());
  const hasAxes = !!profile?.axes?.length;

  const snapshot = useCallback(() => {
    const directionButtons: string[] = [];
    if (!hasAxes) {
      for (const pointer of pointers.current.values()) {
        const fallback = pointer.fallback;
        if (!fallback) continue;
        const current = sticks.current[pointer.side];
        if (current.y <= -0.55 && fallback.up) directionButtons.push(fallback.up);
        if (current.y >= 0.55 && fallback.down) directionButtons.push(fallback.down);
        if (current.x <= -0.55 && fallback.left) directionButtons.push(fallback.left);
        if (current.x >= 0.55 && fallback.right) directionButtons.push(fallback.right);
      }
    }
    const buttons = limitButtons(profile, [...held.current.values(), ...directionButtons]);
    const axes = hasAxes ? stickAxisValues(profile, sticks.current.left, sticks.current.right) : [];
    return { buttons, axes };
  }, [hasAxes, profile]);

  const clear = useCallback(() => {
    window.clearInterval(timer.current);
    timer.current = undefined;
    for (const pointer of pointers.current.values()) {
      if (pointer.keyTimer) window.clearInterval(pointer.keyTimer);
    }
    const left = sticks.current.left;
    const right = sticks.current.right;
    const had =
      held.current.size > 0 ||
      pointers.current.size > 0 ||
      active.current ||
      !!left.x ||
      !!left.y ||
      !!right.x ||
      !!right.y;
    held.current.clear();
    pointers.current.clear();
    sticks.current = neutral();
    const wasActive = active.current;
    active.current = false;
    if (!had) return false;
    setSelected([]);
    setPositions(neutral());
    if (wasActive) send({ type: "clear" });
    return true;
  }, [send]);

  useEffect(() => {
    if (!enabled) return;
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
  }, [enabled, clear]);

  function publish() {
    const state = snapshot();
    setSelected(state.buttons);
    setPositions({ left: { ...sticks.current.left }, right: { ...sticks.current.right } });
    if (!state.buttons.length && !state.axes.length) {
      window.clearInterval(timer.current);
      timer.current = undefined;
      if (active.current) {
        active.current = false;
        send({ type: "clear" });
      }
      return;
    }
    const refresh = () => {
      if (document.hidden || !document.hasFocus() || document.querySelector("dialog[open]")) {
        clear();
        return;
      }
      const latest = snapshot();
      if (!latest.buttons.length && !latest.axes.length) {
        window.clearInterval(timer.current);
        timer.current = undefined;
        if (active.current) {
          active.current = false;
          send({ type: "clear" });
        }
        return;
      }
      active.current = true;
      send({
        type: "controller",
        buttons: latest.buttons,
        ...(latest.axes.length ? { axes: latest.axes } : {}),
        duration_ms: holdMilliseconds,
      });
    };
    window.clearInterval(timer.current);
    timer.current = window.setInterval(refresh, updateMilliseconds);
    refresh();
  }

  function tap(name: string) {
    if (!enabled) return;
    if (!stateful) {
      dispatch(name);
      return;
    }
    send({ type: "controller", buttons: limitButtons(profile, [name]), duration_ms: 140 });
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

  function releaseStick(event: PointerEvent<HTMLButtonElement>, tapClick: boolean) {
    const pointer = pointers.current.get(event.pointerId);
    if (!pointer) return;
    stopKeyRepeat(pointer);
    pointers.current.delete(event.pointerId);
    const hasOther = [...pointers.current.values()].some((entry) => entry.side === pointer.side);
    if (!hasOther) sticks.current[pointer.side] = { x: 0, y: 0 };
    if (!stateful) {
      setPositions({ left: { ...sticks.current.left }, right: { ...sticks.current.right } });
      if (tapClick && !pointer.moved && pointer.click) dispatch(pointer.click);
      return;
    }
    publish();
    if (tapClick && !pointer.moved && pointer.click) tap(pointer.click);
  }

  function directionFor(position: StickPosition, fallback?: Fallback) {
    if (!fallback) return undefined;
    if (Math.abs(position.x) < 0.55 && Math.abs(position.y) < 0.55) return undefined;
    if (Math.abs(position.y) >= Math.abs(position.x)) return position.y < 0 ? fallback.up : fallback.down;
    return position.x < 0 ? fallback.left : fallback.right;
  }

  function stopKeyRepeat(pointer: {
    side?: Side;
    keyTimer?: number;
    lastDirection?: string;
  }) {
    if (pointer.keyTimer) window.clearInterval(pointer.keyTimer);
    pointer.keyTimer = undefined;
    pointer.lastDirection = undefined;
  }

  function repeatDirection(
    pointer: { side?: Side; keyTimer?: number; lastDirection?: string },
    direction: string | undefined,
  ) {
    if (!direction) {
      stopKeyRepeat(pointer);
      return;
    }
    if (pointer.lastDirection === direction) return;
    stopKeyRepeat(pointer);
    pointer.lastDirection = direction;
    dispatch(direction);
    pointer.keyTimer = window.setInterval(() => dispatch(direction), 220);
  }

  function bindStick(side: Side, options: StickOptions = {}) {
    return {
      disabled: !enabled,
      "data-active": !!options.click && selected.includes(options.click),
      onPointerDown(event: PointerEvent<HTMLButtonElement>) {
        if (!enabled || event.button !== 0) return;
        if (!stateful) {
          event.preventDefault();
          event.currentTarget.setPointerCapture(event.pointerId);
          const rect = event.currentTarget.getBoundingClientRect();
          const entry = {
            side,
            rect,
            startX: event.clientX,
            startY: event.clientY,
            moved: false,
            click: options.click,
            fallback: options.fallback,
          };
          pointers.current.set(event.pointerId, entry);
          const next = stickPosition(rect, event.clientX, event.clientY);
          sticks.current[side] = next;
          setPositions({ left: { ...sticks.current.left }, right: { ...sticks.current.right } });
          repeatDirection(entry, directionFor(next, options.fallback));
          return;
        }
        event.preventDefault();
        event.currentTarget.setPointerCapture(event.pointerId);
        const rect = event.currentTarget.getBoundingClientRect();
        pointers.current.set(event.pointerId, {
          side,
          rect,
          startX: event.clientX,
          startY: event.clientY,
          moved: false,
          click: options.click,
          fallback: options.fallback,
        });
        sticks.current[side] = stickPosition(rect, event.clientX, event.clientY);
        publish();
      },
      onPointerMove(event: PointerEvent<HTMLButtonElement>) {
        const pointer = pointers.current.get(event.pointerId);
        if (!pointer) return;
        if (!pointer.moved && Math.hypot(event.clientX - pointer.startX, event.clientY - pointer.startY) > 4) {
          pointer.moved = true;
        }
        const next = stickPosition(pointer.rect, event.clientX, event.clientY);
        const previous = sticks.current[side];
        if (next.x === previous.x && next.y === previous.y) return;
        sticks.current[side] = next;
        if (!stateful) {
          setPositions({ left: { ...sticks.current.left }, right: { ...sticks.current.right } });
          repeatDirection(pointer, directionFor(next, pointer.fallback));
          return;
        }
        publish();
      },
      onPointerUp(event: PointerEvent<HTMLButtonElement>) {
        releaseStick(event, true);
      },
      onPointerCancel(event: PointerEvent<HTMLButtonElement>) {
        releaseStick(event, false);
      },
      onLostPointerCapture(event: PointerEvent<HTMLButtonElement>) {
        releaseStick(event, false);
      },
      onClick(event: MouseEvent<HTMLButtonElement>) {
        if (enabled && options.click && event.detail === 0) tap(options.click);
      },
    };
  }
  return { bind, bindStick, clear, positions };
}
