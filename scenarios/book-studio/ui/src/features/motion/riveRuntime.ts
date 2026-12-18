/**
 * Loads the pinned Rive runtime and a scene's bytes, once each. Only the
 * exports named in the build manifest may enter the player: every scene is
 * fetched from this origin and checked against the manifest's length and
 * SHA-256 before it is handed over, and the runtime's remote and script
 * fetches stay off.
 */
import sealUrl from "./assets/seal.riv?url";
import shelfUrl from "./assets/shelf.riv?url";
import { sceneRecord, type SceneId } from "./policy";

export type RiveRuntime = typeof import("@rive-app/canvas");

const SCENE_URLS: Record<SceneId, string> = { shelf: shelfUrl, seal: sealUrl };
const FETCH_TIMEOUT_MS = 12000;

let runtime: Promise<RiveRuntime> | undefined;
const scenes = new Map<SceneId, Promise<ArrayBuffer>>();

async function prepareRuntime(): Promise<RiveRuntime> {
  const [module, wasm] = await Promise.all([import("@rive-app/canvas"), import("@rive-app/canvas/rive.wasm?url")]);
  module.RuntimeLoader.setWasmUrl(wasm.default);
  module.RuntimeLoader.setWasmFallbackUrl(null);
  module.RuntimeLoader.setWasmThreadsUrl(null);
  module.RuntimeLoader.setScriptFetch(false);
  await module.RuntimeLoader.awaitInstance();
  return module;
}

export function loadRiveRuntime(): Promise<RiveRuntime> {
  runtime ??= prepareRuntime().catch((error: unknown) => {
    runtime = undefined;
    throw error;
  });
  return runtime;
}

async function fetchVerified(id: SceneId): Promise<ArrayBuffer> {
  const record = sceneRecord(id);
  const response = await fetch(SCENE_URLS[id], { mode: "same-origin", redirect: "error", signal: AbortSignal.timeout(FETCH_TIMEOUT_MS) });
  if (!response.ok) throw new Error(`Motion scene ${id} is missing`);
  const bytes = await response.arrayBuffer();
  if (bytes.byteLength !== record.bytes) throw new Error(`Motion scene ${id} has an unexpected length`);
  const digest = new Uint8Array(await crypto.subtle.digest("SHA-256", bytes));
  const hex = Array.from(digest, (byte) => byte.toString(16).padStart(2, "0")).join("");
  if (hex !== record.sha256) throw new Error(`Motion scene ${id} is not the built revision`);
  return bytes;
}

export function loadScene(id: SceneId): Promise<ArrayBuffer> {
  let pending = scenes.get(id);
  if (!pending) {
    pending = fetchVerified(id).catch((error: unknown) => {
      scenes.delete(id);
      throw error;
    });
    scenes.set(id, pending);
  }
  return pending;
}
