import { useSyncExternalStore } from "react";
import type { PresentationMode } from "@vrooli/surface-presentation";
import { clearPreviews, forgetPreview } from "./previews";

export type Cover = "art" | "private";
export type Cursor = "ring" | "pointer" | "hidden";
export const presentationModes = ["natural", "demonstration", "instant", "off"] as const satisfies readonly PresentationMode[];
export type AgentMotion = (typeof presentationModes)[number];
export type Quality = "auto" | "still";
export interface Personalization {
  name?: string;
  cover?: Cover;
}
export type Timing = 650 | 1200 | 2500;
export type Sensitivity = "slow" | "normal" | "fast";
export type GamepadLayout = "xbox" | "switch" | "wii";
export type TvRemoteStyle = "google" | "apple";

export interface Preferences {
  highContrast: boolean;
  reduceMotion: boolean;
  invertScroll: boolean;
  sensitivity: Sensitivity;
  deadzone: number;
  interval: Timing;
  compact: boolean;
  cursor: Cursor;
  agentMotion: AgentMotion;
  quality: Quality;
  privateCovers: boolean;
  devices: Record<string, Personalization>;
  mappings: Record<string, Record<string, string>>;
  gamepadLayout: GamepadLayout;
  tvRemoteStyle: TvRemoteStyle;
}

const defaults: Preferences = {
  highContrast: false,
  reduceMotion: false,
  invertScroll: false,
  sensitivity: "normal",
  deadzone: 18,
  interval: 650,
  compact: false,
  cursor: "ring",
  agentMotion: "natural",
  quality: "auto",
  privateCovers: false,
  devices: {},
  mappings: {},
  gamepadLayout: "xbox",
  tvRemoteStyle: "google",
};
const key = "device-control.settings.v1";
const listeners = new Set<() => void>();

function entries(value: unknown) {
  return value && typeof value === "object" && !Array.isArray(value)
    ? Object.entries(value as Record<string, unknown>)
    : [];
}

function read(): Preferences {
  try {
    const stored = JSON.parse(localStorage.getItem(key) ?? "null") as Partial<Preferences> | null;
    if (!stored) return defaults;
    const devices: Preferences["devices"] = Object.create(null) as Preferences["devices"];
    for (const [id, value] of entries(stored.devices)) {
      const item = value as Personalization | null;
      if (!item || typeof item !== "object") continue;
      devices[id] = {
        name: typeof item.name === "string" ? item.name.trim().slice(0, 90) : undefined,
        cover: item.cover === "private" ? "private" : "art",
      };
    }
    const mappings = Object.fromEntries(
      entries(stored.mappings).map(([id, items]) => [
        id,
        Object.fromEntries(entries(items).filter(([, action]) => typeof action === "string")),
      ]),
    ) as Preferences["mappings"];
    return {
      highContrast: stored.highContrast === true,
      reduceMotion: stored.reduceMotion === true,
      invertScroll: stored.invertScroll === true,
      sensitivity: stored.sensitivity === "slow" || stored.sensitivity === "fast" ? stored.sensitivity : "normal",
      deadzone:
        typeof stored.deadzone === "number" && stored.deadzone >= 0 && stored.deadzone <= 45
          ? stored.deadzone
          : 18,
      interval: stored.interval === 1200 || stored.interval === 2500 ? stored.interval : 650,
      compact: stored.compact === true,
      cursor: stored.cursor === "hidden" || stored.cursor === "pointer" ? stored.cursor : "ring",
      agentMotion: presentationModes.find(mode => stored.agentMotion === mode) ?? defaults.agentMotion,
      quality: stored.quality === "still" ? "still" : "auto",
      privateCovers: stored.privateCovers === true,
      devices,
      mappings,
      gamepadLayout: stored.gamepadLayout === "switch" || stored.gamepadLayout === "wii" ? stored.gamepadLayout : "xbox",
      tvRemoteStyle: stored.tvRemoteStyle === "apple" ? "apple" : "google",
    };
  } catch {
    return defaults;
  }
}

// Only explicit UI preferences belong in persistent storage. The tab owns
// transient controller state, recordings, URLs and decoded frames.
let current = read();
function publish(next: Preferences) {
  if (next.privateCovers) clearPreviews();
  else if (next.devices !== current.devices) {
    for (const [id, device] of Object.entries(next.devices)) {
      if (device.cover === "private") forgetPreview(id);
    }
  }
  current = next;
  listeners.forEach((notify) => notify());
}

function sync(event: StorageEvent) {
  if (event.key === key || event.key === null) publish(read());
}

export function updatePreferences(changes: Partial<Preferences>) {
  publish({ ...current, ...changes });
  try {
    localStorage.setItem(key, JSON.stringify(current));
  } catch {
    /* Private embeds keep preferences in memory. */
  }
}

export function saveDevice(id: string, details: Personalization) {
  updatePreferences({ devices: { ...current.devices, [id]: details } });
}

function subscribe(notify: () => void) {
  if (listeners.size === 0) window.addEventListener("storage", sync);
  listeners.add(notify);
  return () => {
    listeners.delete(notify);
    if (listeners.size === 0) window.removeEventListener("storage", sync);
  };
}

export function usePreferences() {
  return useSyncExternalStore(subscribe, () => current);
}
