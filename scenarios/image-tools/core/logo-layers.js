import { createLogoLayers } from "./logo-layer-core.js";

// One analysis worker keeps large icons and slider updates off the UI thread.
// The caller owns the URLs, including any authenticated proxy prefix.
let worker;
let sequence = 0;
const pending = new Map();

function stopAnalysis() {
  worker?.terminate();
  worker = null;
  for (const entry of pending.values()) entry.reject(new Error("Logo analysis stopped"));
  pending.clear();
}

function analyze(image, options) {
  return new Promise((resolve, reject) => {
    if (!worker) {
      worker = new Worker(new URL("./logo-layer-worker.js", import.meta.url), { type: "module" });
      worker.onerror = stopAnalysis;
      worker.onmessage = ({ data: { id, result, error } }) => {
        const job = pending.get(id);
        if (!job) return;
        pending.delete(id);
        if (error) job.reject(new Error(error));
        else job.resolve(result);
      };
    }
    // Draw SVG sources on the main thread so browser font and viewport
    // handling match the fallback path. Only transfer the decoded pixels.
    const canvas = layers.mk(layers.N);
    canvas.getContext("2d").drawImage(image, 0, 0, layers.N, layers.N);
    const id = ++sequence;
    createImageBitmap(canvas)
      .then((bitmap) => {
        if (!worker) {
          bitmap.close();
          reject(new Error("Logo analysis stopped"));
          return;
        }
        worker.postMessage({ id, bitmap, options }, [bitmap]);
        pending.set(id, { resolve, reject });
      })
      .catch(reject);
  });
}

const layers = createLogoLayers({
  resolve: (src) => globalThis.assetURL?.(src) ?? src,
  separate: async (image, options) => {
    if (
      typeof Worker !== "undefined" &&
      typeof OffscreenCanvas !== "undefined" &&
      typeof createImageBitmap !== "undefined"
    ) {
      try {
        return await analyze(image, options);
      } catch (error) {
        console.warn("Using inline logo analysis", error);
      }
    }
    return layers.split(image, options);
  },
});
globalThis.LogoLayers = layers;
if (import.meta.hot) import.meta.hot.dispose(stopAnalysis);
