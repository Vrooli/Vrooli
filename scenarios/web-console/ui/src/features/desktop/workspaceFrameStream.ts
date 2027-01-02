import type { SurfaceSize } from "./remoteSurface";
import { fetchTarget, route, type TargetProvider } from "./workspaceTargetAPI";

const headerLength = 12;
const maxJPEGLength = 8 * 1024 * 1024;
const firstBrowserFrameMs = 4_000;
const heartbeatTimeoutMs = 20_000;
const initialRetryMs = 250;
const maxRetryMs = 8_000;

interface EncodedFrame {
  jpeg: Uint8Array<ArrayBuffer>;
  viewport: SurfaceSize;
}

interface WorkspaceFrameStreamOptions {
  signal: AbortSignal;
  onFrame: (bitmap: ImageBitmap, viewport: SurfaceSize) => boolean;
  onStreamingChange: (active: boolean) => void;
  onInitialFailure?: () => void;
}

async function readFrames(
  reader: ReadableStreamDefaultReader<Uint8Array>,
  signal: AbortSignal,
  onRecord: (frame?: EncodedFrame) => void,
) {
  const header = new Uint8Array(headerLength);
  const fields = new DataView(header.buffer);
  let headerBytes = 0;
  let frame: EncodedFrame | undefined;
  let jpegBytes = 0;

  for (;;) {
    const { done, value } = await reader.read();
    if (done || signal.aborted) return;
    let offset = 0;
    while (offset < value.byteLength) {
      if (!frame) {
        const count = Math.min(headerLength - headerBytes, value.byteLength - offset);
        header.set(value.subarray(offset, offset + count), headerBytes);
        offset += count;
        headerBytes += count;
        if (headerBytes < headerLength) continue;
        headerBytes = 0;

        const length = fields.getUint32(0);
        const width = fields.getUint32(4);
        const height = fields.getUint32(8);
        if (length === 0) {
          onRecord();
          continue;
        }
        if (length > maxJPEGLength || width === 0 || height === 0) throw new Error("Invalid workspace frame header.");
        frame = { jpeg: new Uint8Array(length), viewport: { width, height } };
        jpegBytes = 0;
      }

      const count = Math.min(frame.jpeg.byteLength - jpegBytes, value.byteLength - offset);
      frame.jpeg.set(value.subarray(offset, offset + count), jpegBytes);
      offset += count;
      jpegBytes += count;
      if (jpegBytes === frame.jpeg.byteLength) {
        onRecord(frame);
        frame = undefined;
      }
    }
  }
}

/** Start an authorized workspace frame feed. The caller keeps its snapshot fallback
 * running until the first stream frame successfully paints. */
export function startWorkspaceFrameStream(provider: TargetProvider, targetId: string, options: WorkspaceFrameStreamOptions) {
  const { signal, onFrame, onStreamingChange, onInitialFailure } = options;
  if (signal.aborted) return;
  let attempt: AbortController | undefined;
  let pending: { frame: EncodedFrame; attempt: AbortController } | undefined;
  let decoding = false;
  let streaming = false;
  let retryDelay = initialRetryMs;
  let retryTimer: number | undefined;
  let watchdog: number | undefined;

  function finish(current: AbortController, reconnect: boolean) {
    if (attempt !== current) return;
    attempt = undefined;
    pending = undefined;
    window.clearTimeout(watchdog);
    current.abort();
    if (streaming) {
      streaming = false;
      if (!signal.aborted) onStreamingChange(false);
    } else if (reconnect && !signal.aborted && !document.hidden) {
      onInitialFailure?.();
    }
    if (reconnect && !signal.aborted && !document.hidden) {
      retryTimer = window.setTimeout(connect, retryDelay);
      retryDelay = Math.min(maxRetryMs, retryDelay * 2);
    }
  }

  async function decodeLatest() {
    if (decoding) return;
    decoding = true;
    try {
      while (pending) {
        const { frame, attempt: current } = pending;
        pending = undefined;
        try {
          const bitmap = await createImageBitmap(new Blob([frame.jpeg], { type: "image/jpeg" }));
          try {
            if (current !== attempt || !onFrame(bitmap, frame.viewport)) continue;
            retryDelay = initialRetryMs;
            if (!streaming) {
              streaming = true;
              armWatchdog(current, heartbeatTimeoutMs);
              onStreamingChange(true);
            }
          } finally {
            bitmap.close();
          }
        } catch {
          finish(current, true);
        }
      }
    } finally {
      decoding = false;
    }
  }

  async function read(current: AbortController, onRecord: (frame?: EncodedFrame) => void) {
    try {
      const response = await fetchTarget(provider, route(targetId, "frame-stream"), { signal: current.signal });
      if (!response.ok || !response.body || response.headers.get("Content-Type")?.split(";")[0]?.trim() !== "application/octet-stream") return;
      const reader = response.body.getReader();
      const cancel = () => { void reader.cancel().catch(() => {}); };
      try {
        current.signal.addEventListener("abort", cancel, { once: true });
        if (current.signal.aborted) cancel();
        await readFrames(reader, current.signal, onRecord);
      } finally {
        current.signal.removeEventListener("abort", cancel);
        cancel();
        reader.releaseLock();
      }
    } catch {
      // The snapshot fallback stays available while the stream reconnects.
    } finally {
      finish(current, true);
    }
  }

  function armWatchdog(current: AbortController, delay: number) {
    window.clearTimeout(watchdog);
    watchdog = window.setTimeout(() => { finish(current, true); }, delay);
  }

  function connect() {
    if (signal.aborted || document.hidden || attempt) return;
    const current = new AbortController();
    attempt = current;
    // A heartbeat proves transport liveness, not that a new tab ever
    // supplied pixels. Only a successful first paint switches deadlines.
    armWatchdog(current, provider === "browser" ? firstBrowserFrameMs : heartbeatTimeoutMs);
    void read(current, (frame) => {
      if (current !== attempt) return;
      if (streaming || provider === "device") armWatchdog(current, heartbeatTimeoutMs);
      if (!frame) return;
      pending = { frame, attempt: current };
      void decodeLatest();
    });
  }

  const stop = () => {
    window.clearTimeout(retryTimer);
    if (attempt) finish(attempt, false);
  };
  document.addEventListener("visibilitychange", () => {
    if (document.hidden) stop();
    else {
      retryDelay = initialRetryMs;
      connect();
    }
  }, { signal });
  window.addEventListener("online", () => {
    if (streaming) return;
    stop();
    retryDelay = initialRetryMs;
    connect();
  }, { signal });
  signal.addEventListener("abort", stop, { once: true });
  connect();
}
