import type { Input, Point, Size, Surface } from "../api/surfaces";

import { acceptsAndroidKey } from "./transports";

export type Button = "left" | "middle" | "right";
export type Send = (event: Input) => void;

export function modifiers(keys: Pick<KeyboardEvent, "shiftKey" | "altKey" | "ctrlKey" | "metaKey">) {
  const result: string[] = [];
  if (keys.ctrlKey) result.push("Control");
  if (keys.altKey) result.push("Alt");
  if (keys.metaKey) result.push("Meta");
  if (keys.shiftKey) result.push("Shift");
  return result;
}

const keys: Record<string, string> = {
  ArrowLeft: "DPAD_LEFT",
  ArrowUp: "DPAD_UP",
  ArrowRight: "DPAD_RIGHT",
  ArrowDown: "DPAD_DOWN",
  Backspace: "DEL",
  Escape: "BACK",
  Enter: "ENTER",
  Tab: "TAB",
  " ": "SPACE",
  Delete: "FORWARD_DEL",
  Home: "HOME",
  End: "MOVE_END",
  PageUp: "PAGE_UP",
  PageDown: "PAGE_DOWN",
};

export function keyCommand(
  surface: Surface,
  key: string,
  mods: string[] = [],
  route?: string,
): Input | undefined {
  if (["Shift", "Alt", "Control", "Meta", "Dead", "Unidentified", "Process", "CapsLock"].includes(key))
    return;
  if (surface.capabilities.includes("keyboard")) {
    // KeyboardEvent.key already includes Shift. The shared tab accepts
    // printable text atomically and rejects modified key commands.
    const printable = [...key].length === 1 && (!mods.length ||
      (surface.capabilities.includes("atomic-pointer") && mods.every(mod => mod === "Shift")));
    return printable
      ? { type: "keyboard", text: key }
      : { type: "keyboard", key, modifiers: mods };
  }
  if (mods.some((modifier) => modifier !== "Shift")) return;
  if (surface.kind === "desktop" && surface.capabilities.includes("key")) {
    if (keys[key] || key.length === 1 || key === "Insert" || /^F([1-9]|1[0-2])$/.test(key)) {
      return { type: "key", key: key === " " ? "Space" : key };
    }
    return;
  }
  if (surface.capabilities.includes("key") && keys[key]) {
    const androidKey = surface.kind === "tv" && key === "Enter" ? "DPAD_CENTER" : keys[key];
    if (acceptsAndroidKey(surface, "KEYCODE_" + androidKey, route)) {
      return { type: "key", key: "KEYCODE_" + androidKey };
    }
  }
  if (surface.capabilities.includes("text") && key.length === 1) return { type: "text", text: key };
}

export function clampPoint(point: Point, size: Size): Point {
  return {
    x: Math.min(size.width - 1, Math.max(0, Math.floor(point.x))),
    y: Math.min(size.height - 1, Math.max(0, Math.floor(point.y))),
  };
}

export function logicalPoint(rect: DOMRect, size: Size, x: number, y: number) {
  return clampPoint(
    {
      x: ((x - rect.left) * size.width) / rect.width,
      y: ((y - rect.top) * size.height) / rect.height,
    },
    size,
  );
}

export function viewport({ width, height }: Size) {
  return { expected_viewport_width: width, expected_viewport_height: height };
}

export function isPhoneViewport({ width, height }: Size) {
  return width > 0 && height > 0 && Math.min(width, height) <= 480;
}

export function pointer(
  action: "move" | "down" | "up" | "click",
  point: Point,
  size: Size,
  button: Button = "left",
  mods: string[] = [],
  clickCount?: 2 | 3,
): Input {
  // A release must always reach the driver, even when a resize happened
  // while the pointer was down. Other events require the observed geometry.
  return {
    type: "pointer",
    action,
    button,
    ...point,
    modifiers: mods,
    ...(action === "click" && clickCount ? { click_count: clickCount } : {}),
    ...(action === "up" ? {} : viewport(size)),
  };
}

// Phone-class managed browsers use the same single-contact gestures as
// replay. Deliver one command after release so canceled presses do nothing.
export function touch(start: Point, point: Point, size: Size, elapsed: number, moved: boolean): Input | undefined {
  const input = { type: "touch" as const, ...start, ...viewport(size) };
  const duration_ms = Math.max(1, Math.min(4000, Math.round(elapsed)));
  if (moved) {
    if (start.x === point.x && start.y === point.y) return;
    return { ...input, action: "swipe", x2: point.x, y2: point.y, duration_ms };
  }
  return duration_ms >= 500
    ? { ...input, action: "long-press", duration_ms }
    : { ...input, action: "tap" };
}
