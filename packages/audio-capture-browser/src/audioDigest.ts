import { digestAudioBlob } from "./streamIdentity";

/** Hash a staged recording without running SHA-256 compression on the browser UI thread. */
export async function digestAudioBlobInWorker(input: Blob, signal?: AbortSignal): Promise<ArrayBuffer> {
  signal?.throwIfAborted();
  if (typeof Worker === "undefined") {
    return digestAudioBlob(input, signal);
  }

  const worker = new Worker(new URL("./audioDigest.worker.js", import.meta.url), { type: "module" });
  return new Promise((resolve, reject) => {
    const cleanup = () => {
      signal?.removeEventListener("abort", abort);
      worker.onmessage = null;
      worker.onerror = null;
      worker.onmessageerror = null;
      worker.terminate();
    };
    const fail = (error: unknown) => {
      cleanup();
      reject(error);
    };
    const abort = () => fail(signal?.reason);

    worker.onmessage = ({ data }: MessageEvent<unknown>) => {
      if (!(data instanceof ArrayBuffer) || data.byteLength !== 32) {
        fail(new Error("Could not read recording for SHA-256"));
        return;
      }
      cleanup();
      resolve(data);
    };
    worker.onerror = () => fail(new Error("Could not run recording SHA-256 worker"));
    worker.onmessageerror = () => fail(new Error("Could not read recording SHA-256 result"));
    signal?.addEventListener("abort", abort, { once: true });
    if (signal?.aborted) {
      abort();
      return;
    }
    try {
      worker.postMessage(input);
    } catch (error) {
      fail(error);
    }
  });
}
