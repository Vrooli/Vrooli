/**
 * Which motion scenes may play, decided from data: the build manifest says
 * what each scene is and whether its export carries the Rive splash; the
 * viewer's settings and the operator's preference say the rest.
 *
 * Stage scenes are whole views (the bookshelf) and play on any export. Micro
 * scenes are small inline marks; they wait for a splash-free export, because
 * each Rive file plays the plan's splash for about two seconds when it loads
 * and a mark that small would be nothing but splash. Nothing here hides or
 * shortens the splash.
 */
import manifest from "./assets/manifest.json";

export type SceneId = keyof typeof manifest.scenes;
export type MotionPreference = "rive" | "standard";
export type MotionOverride = "off" | "all" | null;

const PREFERENCE_KEY = "book-studio.motion";

export interface SceneRecord {
  id: string;
  class: string;
  file: string;
  bytes: number;
  sha256: string;
  watermarked: boolean;
  artboard: string;
  stateMachine: string;
}

export function sceneRecord(id: SceneId): SceneRecord {
  return manifest.scenes[id];
}

export function readMotionPreference(): MotionPreference {
  try {
    return window.localStorage.getItem(PREFERENCE_KEY) === "standard" ? "standard" : "rive";
  } catch {
    return "rive";
  }
}

const listeners = new Set<() => void>();

export function writeMotionPreference(value: MotionPreference): void {
  try { window.localStorage.setItem(PREFERENCE_KEY, value); } catch { /* the choice then lasts for this visit only */ }
  for (const listener of listeners) listener();
}

export function subscribeMotionPreference(listener: () => void): () => void {
  listeners.add(listener);
  return () => { listeners.delete(listener); };
}

/** `?motion=off` plays no scene; `?motion=all` also plays micro scenes that still carry the splash, for evaluation. */
export function motionOverride(): MotionOverride {
  const value = new URLSearchParams(window.location.search).get("motion");
  return value === "off" || value === "all" ? value : null;
}

function mediaMatches(query: string): boolean {
  return typeof window.matchMedia === "function" && window.matchMedia(query).matches;
}

export function prefersReducedMotion(): boolean {
  return mediaMatches("(prefers-reduced-motion: reduce)");
}

export function sceneAllowed(id: SceneId, preference: MotionPreference = readMotionPreference()): boolean {
  // Unit tests run without a canvas implementation; the DOM layer is the subject there.
  if (import.meta.env.MODE === "test") return false;
  const override = motionOverride();
  if (override === "off" || preference === "standard") return false;
  if (prefersReducedMotion() || mediaMatches("(forced-colors: active)")) return false;
  const scene = sceneRecord(id);
  if (scene.class === "micro" && scene.watermarked && override !== "all") return false;
  return true;
}

export function anySceneWatermarked(): boolean {
  return Object.values(manifest.scenes).some((scene) => scene.watermarked);
}
