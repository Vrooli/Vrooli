import type { SurfaceSize } from "./remoteSurface";
import { fetchTarget, route } from "./workspaceTargetAPI";

const headerSize = 21;
const maxPicture = 8 * 1024 * 1024;
const maxDecodeQueue = 6;

// Keep dependent pictures in order while allowing short server-side batches.
// A decoder that stays behind is abandoned rather than building latency.
export async function waitForH264Decoder(decoder: VideoDecoder, signal: AbortSignal): Promise<void> {
  if (signal.aborted || decoder.state !== "configured") throw new Error("Video decoder closed");
  if (decoder.decodeQueueSize < maxDecodeQueue) return;
  await new Promise<void>((resolve, reject) => {
    let timer: number;
    const cleanup = () => {
      window.clearTimeout(timer);
      decoder.removeEventListener("dequeue", check);
      signal.removeEventListener("abort", aborted);
    };
    const aborted = () => { cleanup(); reject(new Error("Video decoder stopped")); };
    const check = () => {
      if (signal.aborted || decoder.state !== "configured") { aborted(); return; }
      if (decoder.decodeQueueSize < maxDecodeQueue) { cleanup(); resolve(); }
    };
    decoder.addEventListener("dequeue", check);
    signal.addEventListener("abort", aborted, { once: true });
    timer = window.setTimeout(() => { cleanup(); reject(new Error("Video decoder is behind")); }, 750);
    check();
  });
}

// Android's screenrecord emits Annex B; the first IDR must carry its SPS.
export function h264Codec(data: Uint8Array): string | undefined {
  for (let i = 0; i + 7 < data.length; i++) {
    const prefix = data[i] === 0 && data[i + 1] === 0 && data[i + 2] === 1 ? 3 :
      data[i] === 0 && data[i + 1] === 0 && data[i + 2] === 0 && data[i + 3] === 1 ? 4 : 0;
    if (prefix && (data[i + prefix]! & 31) === 7 && i + prefix + 3 < data.length) {
      return `avc1.${Array.from(data.subarray(i + prefix + 1, i + prefix + 4), (b) => b.toString(16).padStart(2, "0")).join("")}`;
    }
  }
}

export interface H264ViewerMetrics {
  parseToPaintMs?: number;
  viewerSkipped: number;
}

interface Options {
  signal: AbortSignal;
  onFrame: (frame: VideoFrame, viewport: SurfaceSize) => boolean;
  onStreamingChange: (active: boolean) => void;
  onFailure: () => void;
  onMetrics?: (metrics: H264ViewerMetrics) => void;
}

// Returns false when WebCodecs is unavailable, allowing the caller to use
// JPEG immediately. Inter-predicted pictures are never skipped before decode.
export function startWorkspaceH264Stream(targetId: string, options: Options): boolean {
  if (typeof VideoDecoder === "undefined" || typeof EncodedVideoChunk === "undefined" || options.signal.aborted) return false;
  const controller = new AbortController();
  let decoder: VideoDecoder | undefined;
  let active = false;
  let stopped = false;
  let viewport: SurfaceSize | undefined;
  let lastTimestamp = 0;
  let firstTimestamp: number | undefined;
  const receivedAt = new Map<number, number>();
  let viewerSkipped = 0;
  let paintTimeTotal = 0;
  let paintTimeCount = 0;
  const metricsTimer = window.setInterval(() => {
    options.onMetrics?.({ parseToPaintMs: paintTimeCount ? paintTimeTotal / paintTimeCount : undefined, viewerSkipped });
    paintTimeTotal = 0;
    paintTimeCount = 0;
  }, 1000);
  const stop = (failed: boolean) => {
    if (stopped) return;
    stopped = true;
    controller.abort();
    window.clearInterval(metricsTimer);
    receivedAt.clear();
    if (decoder && decoder.state !== "closed") decoder.close();
    if (active) options.onStreamingChange(false);
    if (failed && !options.signal.aborted) options.onFailure();
  };
  options.signal.addEventListener("abort", () => stop(false), { once: true });
  document.addEventListener("visibilitychange", () => { if (document.hidden) stop(true); }, { signal: controller.signal });
  void (async () => {
    try {
      const response = await fetchTarget("device", route(targetId, "h264-stream"), { signal: controller.signal });
      if (!response.ok || !response.body || response.headers.get("Content-Type")?.split(";")[0]?.trim() !== "application/vnd.vrooli.h264-pictures") throw new Error("Encoded stream unavailable");
      const reader = response.body.getReader();
      controller.signal.addEventListener("abort", () => { void reader.cancel().catch(() => {}); }, { once: true });
      let pending = new Uint8Array(0);
      try {
        while (!controller.signal.aborted) {
          const next = await reader.read();
          if (next.done) throw new Error("Encoded stream ended");
          if (pending.length + next.value.length > maxPicture + headerSize) throw new Error("Encoded stream buffer exceeded");
          const combined = new Uint8Array(pending.length + next.value.length);
          combined.set(pending); combined.set(next.value, pending.length); pending = combined;
          while (pending.length >= headerSize) {
            const fields = new DataView(pending.buffer, pending.byteOffset, headerSize);
            const length = fields.getUint32(0), key = fields.getUint8(4), received = Number(fields.getBigUint64(5));
            const width = fields.getUint32(13), height = fields.getUint32(17);
            if (!length || length > maxPicture || key > 1 || !width || !height || width > 16384 || height > 16384 || !Number.isSafeInteger(received)) throw new Error("Invalid encoded picture");
            if (pending.length < headerSize + length) break;
            const pictureReceivedAt = performance.now();
            const picture = pending.slice(headerSize, headerSize + length);
            pending = pending.slice(headerSize + length);
            if (!decoder) {
              const codec = h264Codec(picture);
              if (!key || !codec) throw new Error("Encoded stream has no initial codec configuration");
              let config: VideoDecoderConfig = { codec, optimizeForLatency: true, hardwareAcceleration: "prefer-hardware" };
              if (!(await VideoDecoder.isConfigSupported(config)).supported) {
                config = { codec, optimizeForLatency: true };
                if (!(await VideoDecoder.isConfigSupported(config)).supported) throw new Error("H.264 decoder unavailable");
              }
              if (controller.signal.aborted) return;
              decoder = new VideoDecoder({
                output: (frame) => {
                  const frameReceivedAt = receivedAt.get(frame.timestamp);
                  receivedAt.delete(frame.timestamp);
                  const frameViewport = viewport;
                  try {
                    if (stopped) return;
                    if (!frameViewport || !options.onFrame(frame, frameViewport)) { viewerSkipped++; return; }
                    if (frameReceivedAt !== undefined) {
                      paintTimeTotal += performance.now() - frameReceivedAt;
                      paintTimeCount++;
                    }
                    if (!active) { active = true; options.onStreamingChange(true); }
                  } catch { stop(true); } finally { frame.close(); }
                },
                error: () => stop(true),
              });
              decoder.configure(config);
            }
            await waitForH264Decoder(decoder, controller.signal);
            viewport = { width, height };
            firstTimestamp ??= received;
            lastTimestamp = Math.max(lastTimestamp + 1, received - firstTimestamp);
            // Starts when a complete picture is parsed, so it excludes time
            // already spent buffered as well as capture and network transit.
            receivedAt.set(lastTimestamp, pictureReceivedAt);
            if (receivedAt.size > 512) receivedAt.delete(receivedAt.keys().next().value!);
            decoder.decode(new EncodedVideoChunk({ type: key ? "key" : "delta", timestamp: lastTimestamp, data: picture }));
          }
          if (pending.length > maxPicture + headerSize) throw new Error("Encoded stream buffer exceeded");
        }
      } finally { void reader.cancel().catch(() => {}); reader.releaseLock(); }
    } catch { stop(true); }
  })();
  return true;
}
