import { type Size, fetchFrame } from "../api/surfaces";
import { DeviceControlApiError } from "../api/client";

export type FrameMode = "frame" | "frame-stream" | "h264-stream";
export type BitmapCodec = "JPEG" | "PNG";
type Paint = (
  image: ImageBitmap | VideoFrame,
  size: Size,
  bytes: number,
  revision?: string,
  codec?: BitmapCodec,
) => void;
interface Packet {
  body: Uint8Array<ArrayBuffer>;
  size: Size;
  key: boolean;
  timestamp: number;
}
const maxBytes = 8 * 1024 * 1024;

function validSize({ width, height }: Size) {
  return (
    Number.isInteger(width) &&
    Number.isInteger(height) &&
    width > 0 &&
    height > 0 &&
    width <= 16384 &&
    height <= 16384 &&
    width * height <= 64 * 1024 * 1024
  );
}

// Network boundaries may fall anywhere in the 12-byte JPEG or 21-byte
// H.264 record. Allocate one exact payload at a time and cap it before use.
export function packetReader(h264: boolean, consume: (packet?: Packet) => void) {
  const header = new Uint8Array(h264 ? 21 : 12);
  const fields = new DataView(header.buffer);
  let packet: Packet | undefined;
  let offset = 0;
  return (chunk: Uint8Array) => {
    for (let from = 0; from < chunk.byteLength; ) {
      const target = packet?.body ?? header;
      const count = Math.min(chunk.byteLength - from, target.byteLength - offset);
      target.set(chunk.subarray(from, from + count), offset);
      offset += count;
      from += count;
      if (offset < target.byteLength) continue;
      offset = 0;
      if (packet) {
        consume(packet);
        packet = undefined;
        continue;
      }
      const length = fields.getUint32(0);
      if (!length) {
        consume();
        continue;
      }
      const size = { width: fields.getUint32(h264 ? 13 : 4), height: fields.getUint32(h264 ? 17 : 8) };
      if (length > maxBytes || !validSize(size)) throw new Error("Invalid display record.");
      const timestamp = h264 ? Number(fields.getBigUint64(5)) : 0;
      if (!Number.isSafeInteger(timestamp)) throw new Error("Invalid display timestamp.");
      packet = {
        body: new Uint8Array(length),
        size,
        key: h264 && fields.getUint8(4) === 1,
        timestamp,
      };
    }
  };
}

function bitmapDecoder(paint: Paint, fail: () => void) {
  let pending: Packet | undefined;
  let busy = false;
  let closed = false;
  const active = () => !closed;
  async function decode() {
    if (busy) return;
    busy = true;
    try {
      // Coalesce while the previous bitmap is decoding, keeping memory
      // independent of source FPS. Never discard the final static screen.
      while (pending && active()) {
        const { body, size } = pending;
        pending = undefined;
        const png = body[0] === 0x89 && body[1] === 0x50 && body[2] === 0x4e && body[3] === 0x47;
        const bitmap = await createImageBitmap(new Blob([body], { type: png ? "image/png" : "image/jpeg" }));
        try {
          if (!closed) paint(bitmap, size, body.byteLength, undefined, png ? "PNG" : "JPEG");
        } finally {
          bitmap.close();
        }
      }
    } catch {
      fail();
    } finally {
      busy = false;
    }
  }
  return {
    push(packet: Packet) {
      pending = packet;
      void decode();
    },
    close() {
      closed = true;
      pending = undefined;
    },
  };
}

// Android sends Annex B. Derive the AVC profile from the parameter set
// instead of assuming a single hardware encoder or level.
function avcCodec(payload: Uint8Array) {
  for (let n = 2; n + 4 < payload.length; n++) {
    if (payload[n - 2] || payload[n - 1] || payload[n] !== 1 || ((payload[n + 1] ?? 0) & 31) !== 7) continue;
    return (
      "avc1." + [...payload.subarray(n + 2, n + 5)].map((byte) => byte.toString(16).padStart(2, "0")).join("")
    );
  }
  throw new Error("Missing AVC parameter set.");
}

// Some Chromium builds expose WebCodecs without an AVC decoder. Avoid
// starting an exclusive Android encoder just to discover that after startup.
// The decoder still configures itself from the actual incoming SPS.
async function supportsAvc() {
  if (typeof VideoDecoder === "undefined") return false;
  let timer: number | undefined;
  try {
    const probes = Promise.all(
      ["avc1.42E01E", "avc1.640028"].map((codec) =>
        VideoDecoder.isConfigSupported({ codec, optimizeForLatency: true }),
      ),
    );
    const timedOut = new Promise<false>((resolve) => {
      timer = window.setTimeout(() => resolve(false), 400);
    });
    return await Promise.race([timedOut, probes.then((items) => items.some((probe) => probe.supported))]);
  } catch {
    return false;
  } finally {
    window.clearTimeout(timer);
  }
}

function h264Decoder(paint: Paint, fail: () => void) {
  const metadata = new Map<number, { size: Size; bytes: number }>();
  let decoder: VideoDecoder | undefined;
  let previous = 0;
  return {
    push({ body, size, timestamp, key }: Packet) {
      if (!decoder) {
        if (!key) return;
        decoder = new VideoDecoder({
          output(frame) {
            try {
              const entry = metadata.get(frame.timestamp);
              metadata.delete(frame.timestamp);
              if (entry) paint(frame, entry.size, entry.bytes);
            } finally {
              frame.close();
            }
          },
          error: fail,
        });
        decoder.configure({ codec: avcCodec(body), optimizeForLatency: true });
      }
      if (decoder.decodeQueueSize > 8 || metadata.size > 24) throw new Error("Display decoder fell behind.");
      previous = Math.max(previous + 1, timestamp);
      metadata.set(previous, { size, bytes: body.byteLength });
      decoder.decode(new EncodedVideoChunk({ type: key ? "key" : "delta", timestamp: previous, data: body }));
    },
    close() {
      metadata.clear();
      if (decoder && decoder.state !== "closed") decoder.close();
    },
  };
}

async function snapshot(response: Response, signal: AbortSignal, paint: Paint) {
  if (!/^image\/(jpeg|png)\b/i.test(response.headers.get("Content-Type") ?? ""))
    throw new Error("Unexpected display body.");
  const limit = 32 * 1024 * 1024;
  if (Number(response.headers.get("content-length")) > limit) throw new Error("Invalid display size.");
  const blob = await response.blob();
  signal.throwIfAborted();
  if (!blob.size || blob.size > limit) throw new Error("Invalid display size.");
  const bitmap = await createImageBitmap(blob);
  try {
    const dimension = (key: string, fallback: number) =>
      Number(
        response.headers.get("X-Browser-Frame-" + key) ??
          response.headers.get("X-Surface-Frame-" + key) ??
          fallback,
      );
    const size = { width: dimension("Width", bitmap.width), height: dimension("Height", bitmap.height) };
    if (!validSize(size)) throw new Error("Invalid display dimensions.");
    signal.throwIfAborted();
    paint(bitmap, size, blob.size, response.headers.get("X-Surface-Frame-Revision") ?? undefined);
  } finally {
    bitmap.close();
  }
}

async function stream(
  response: Response,
  mode: FrameMode,
  attempt: AbortController,
  paint: Paint,
  heartbeat: () => void,
) {
  const h264 = mode === "h264-stream";
  const media = h264 ? "application/vnd.vrooli.h264-pictures" : "application/octet-stream";
  if (!response.body || response.headers.get("content-type")?.split(";")[0]?.trim() !== media)
    throw new Error("Invalid stream format.");
  const reader = response.body.getReader();
  const fail = () => attempt.abort();
  const revision = response.headers.get("X-Surface-Frame-Revision") ?? undefined;
  // A revision names exactly one desktop geometry. Bind it to decoded pixels,
  // never to a pending connection or a heartbeat from a replacement stream.
  let geometry: Size | undefined;
  const decoder = h264
    ? h264Decoder(paint, fail)
    : bitmapDecoder((image, size, bytes, _, codec) => paint(image, size, bytes, revision, codec), fail);
  const push = packetReader(h264, (packet) => {
    heartbeat();
    if (!packet) return;
    if (revision) {
      geometry ??= packet.size;
      if (geometry.width !== packet.size.width || geometry.height !== packet.size.height)
        throw new Error("Display geometry changed without a new revision.");
    }
    decoder.push(packet);
  });
  try {
    while (!attempt.signal.aborted) {
      const { value, done } = await reader.read();
      if (done) break;
      push(value);
    }
  } finally {
    decoder.close();
    await reader.cancel().catch(() => undefined);
    reader.releaseLock();
  }
  throw new Error("Display stream ended.");
}

interface ViewerCallbacks {
  paint: (mode: FrameMode, ...frame: Parameters<Paint>) => void;
  stale: (error?: unknown) => void;
  paused: () => void;
}

export function watchFrames(
  id: string,
  modes: FrameMode[],
  callbacks: ViewerCallbacks,
  { interval = 650, portal = false, desktop = false }: { interval?: number; portal?: boolean; desktop?: boolean } = {},
) {
  let active: AbortController | undefined;
  let upgrade: AbortController | undefined;
  let timer: number | undefined;
  let recheck: number | undefined;
  let staleAfter: number | undefined;
  let delay = 250;
  let closed = false;

  function stop() {
    const requests = [active, upgrade];
    active = upgrade = undefined;
    requests.forEach((request) => request?.abort());
    window.clearTimeout(timer);
    window.clearTimeout(staleAfter);
    window.clearTimeout(recheck);
    recheck = undefined;
  }

  // Keep working snapshots on screen while retrying the stream. Hand over
  // only once its decoder has produced an image with usable coordinates.
  function checkStream(snapshotIndex: number) {
    if (!snapshotIndex || recheck !== undefined || upgrade) return;
    recheck = window.setTimeout(() => {
      recheck = undefined;
      void connect(snapshotIndex - 1, true);
    }, 30_000);
  }

  async function connect(index = 0, probe = false) {
    const mode = modes[index];
    if (closed || !mode || document.hidden) return;
    const request = new AbortController();
    if (probe) upgrade = request;
    else active = request;
    let painted = false;
    const abort = () => request.abort();
    // The desktop portal grants 30 seconds for a local choice before it starts capture.
    let watchdog = window.setTimeout(abort, portal ? 40_000 : mode === "h264-stream" ? 4500 : 8500);
    const heartbeat = () => {
      if (!painted) return;
      window.clearTimeout(watchdog);
      watchdog = window.setTimeout(abort, 13_000);
    };
    const paint: Paint = (image, size, bytes, revision, codec) => {
      if (request.signal.aborted) return;
      if (request === upgrade) {
        upgrade = undefined;
        active?.abort();
        window.clearTimeout(timer);
        active = request;
      }
      if (request !== active) return;
      window.clearTimeout(staleAfter);
      callbacks.paint(mode, image, size, bytes, revision, codec);
      painted = true;
      delay = 250;
      if (mode === "frame") {
        staleAfter = window.setTimeout(() => callbacks.stale(), 4500);
      } else heartbeat();
    };

    try {
      if (mode === "h264-stream" && modes.length > 1) {
        const supported = await supportsAvc();
        request.signal.throwIfAborted();
        if (!supported) {
          modes = modes.filter((candidate) => candidate !== "h264-stream");
          void connect(index, probe);
          return;
        }
      }
      const response = await fetchFrame(id, mode, request.signal);
      if (mode === "frame") {
        await snapshot(response, request.signal, paint);
        if (request === active) {
          timer = window.setTimeout(() => void connect(index), interval);
          checkStream(index);
        }
      } else {
        await stream(response, mode, request, paint, heartbeat);
      }
    } catch (error) {
      if (request !== active && request !== upgrade) return;
      // Passive desktop renewal stays inside its signed stream. Losing it
      // can mean revocation. Never open a new grant via snapshot fallback.
      if (desktop || portal || (error instanceof DeviceControlApiError && [401, 403, 404].includes(error.status))) {
        closed = true;
        stop();
        callbacks.stale(error);
        return;
      }
      if (request === upgrade) {
        upgrade = undefined;
        return;
      }
      stop();
      callbacks.stale(error);
      const next = (index + 1) % modes.length;
      const pause = next ? 120 : delay;
      if (next === 0) delay = Math.min(8000, delay * 2);
      timer = window.setTimeout(() => void connect(next), pause);
    } finally {
      request.abort();
      window.clearTimeout(watchdog);
    }
  }

  function visibility() {
    if (closed) return;
    if (portal) closed = true;
    stop();
    callbacks.paused();
    if (!document.hidden) void connect();
  }
  document.addEventListener("visibilitychange", visibility);
  void connect();
  return () => {
    closed = true;
    document.removeEventListener("visibilitychange", visibility);
    stop();
  };
}
