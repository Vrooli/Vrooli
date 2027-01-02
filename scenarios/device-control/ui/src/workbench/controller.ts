import type { DeviceStep } from "./api";

type Axis = {name: string; value: number};
export type Hold = {buttons?: string[]; axes?: Axis[]; duration_ms: number};

const name = (s: unknown): s is string => typeof s === "string" && s.trim() === s && s !== "" && new TextEncoder().encode(s).length <= 64;
const axis = (a: unknown): a is Axis => !!a && typeof a === "object" && Object.keys(a).length === 2 && "name" in a && name(a.name) &&
  "value" in a && typeof a.value === "number" && a.value >= -1 && a.value <= 1;

// Validate the recording envelope before touching imported values. The device
// profile and current route still decide which controls a target can accept.
export function isHold(value: unknown): value is Hold {
  if (!value || typeof value !== "object" || !("duration_ms" in value)) return false;
  const duration = value.duration_ms;
  const buttons = "buttons" in value && value.buttons !== undefined ? value.buttons : [];
  const axes = "axes" in value && value.axes !== undefined ? value.axes : [];
  return typeof duration === "number" && Number.isInteger(duration) && duration > 0 && duration <= 10_000 &&
    Array.isArray(buttons) && buttons.length <= 16 && buttons.every(name) && new Set(buttons).size === buttons.length &&
    Array.isArray(axes) && axes.length <= 8 && axes.every(axis) && new Set(axes.map(a => a.name)).size === axes.length &&
    buttons.length + axes.length > 0;
}
export function holdFields(step: DeviceStep): Hold {
  if (isHold(step.arguments)) return step.arguments;
  const duration = step.arguments.duration_ms;
  return { duration_ms: typeof duration === "number" && duration > 0 && duration <= 10_000 ? duration : 250 };
}
