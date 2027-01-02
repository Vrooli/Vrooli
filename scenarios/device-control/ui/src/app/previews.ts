import { useSyncExternalStore } from "react";
import { onOperatorChange, operatorScope } from "./operator";

interface Preview {
  at: Date;
  src: string;
}

// A preview is a deliberate snapshot, never the latest frame in a cache.
// Each tab owns a tiny gallery scoped to one authenticated server session.
const saved = new Map<string, Preview>();
const listeners = new Set<() => void>();
const pending = new Map<string, symbol>();
const publish = () => listeners.forEach((notify) => notify());

function subscribe(notify: () => void) {
  listeners.add(notify);
  return () => {
    listeners.delete(notify);
  };
}

export function forgetPreview(id: string) {
  pending.delete(id);
  const current = saved.get(id);
  if (!current) return;
  URL.revokeObjectURL(current.src);
  saved.delete(id);
  publish();
}

export function clearPreviews() {
  pending.clear();
  saved.forEach((_, id) => forgetPreview(id));
}

export function restrictPreviews(available: string[]) {
  if (!saved.size && !pending.size) return;
  const visible = new Set(available);
  pending.forEach((_, id) => {
    if (!visible.has(id)) pending.delete(id);
  });
  saved.forEach((_, id) => {
    if (!visible.has(id)) forgetPreview(id);
  });
}

onOperatorChange(clearPreviews);

export function usePreview(id: string) {
  return useSyncExternalStore(subscribe, () => saved.get(id));
}

export function usePreviewCount() {
  return useSyncExternalStore(subscribe, () => saved.size);
}

export async function savePreview(id: string, source: HTMLCanvasElement): Promise<boolean> {
  if (!operatorScope() || document.hidden || !source.width || !source.height) return false;
  const target = document.createElement("canvas");
  const scale = Math.min(1, 640 / source.width, 400 / source.height);
  target.width = Math.max(1, Math.round(source.width * scale));
  target.height = Math.max(1, Math.round(source.height * scale));
  const context = target.getContext("2d");
  if (!context) return false;
  context.drawImage(source, 0, 0, target.width, target.height);
  const request = Symbol();
  pending.set(id, request);
  const image = await new Promise<Blob | null>((resolve) => target.toBlob(resolve, "image/webp", 0.82)).catch(
    () => null,
  );
  if (pending.get(id) !== request) return false;
  pending.delete(id);
  if (!image) return false;
  forgetPreview(id);
  const oldest = saved.keys().next().value;
  if (saved.size >= 12 && oldest) forgetPreview(oldest);
  saved.set(id, { at: new Date(), src: URL.createObjectURL(image) });
  publish();
  return true;
}

window.addEventListener("pagehide", clearPreviews);
document.addEventListener("visibilitychange", () => {
  if (document.hidden) clearPreviews();
});
