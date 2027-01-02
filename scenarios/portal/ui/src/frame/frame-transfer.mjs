import { validateFrameImage } from "../../public/frame/frame-model.mjs";

const CHUNK_BYTES = 256 * 1024;
const MAX_FILE_BYTES = 64 * 1024 * 1024;
const encoder = new TextEncoder();

function digestHex(bytes) {
  return crypto.subtle.digest("SHA-256", bytes).then((digest) =>
    [...new Uint8Array(digest)].map((part) => part.toString(16).padStart(2, "0")).join(""),
  );
}

function sendControl(channel, message) {
  channel.send(JSON.stringify(message));
}

function decodeControl(data) {
  if (typeof data === "string" && encoder.encode(data).byteLength <= 2048) return JSON.parse(data);
  return null;
}

function isArrayBuffer(value) {
  return Object.prototype.toString.call(value) === "[object ArrayBuffer]";
}

function waitForBuffer(channel, signal) {
  if (channel.bufferedAmount < 1024 * 1024) return Promise.resolve();
  return new Promise((resolve, reject) => {
    const clear = () => {
      channel.removeEventListener("bufferedamountlow", resume);
      signal?.removeEventListener("abort", cancel);
    };
    const resume = () => { clear(); resolve(); };
    const cancel = () => { clear(); reject(signal.reason ?? new Error("transfer_cancelled")); };
    channel.bufferedAmountLowThreshold = 256 * 1024;
    channel.addEventListener("bufferedamountlow", resume, { once: true });
    signal?.addEventListener("abort", cancel, { once: true });
    if (signal?.aborted) cancel();
  });
}

function waitForPhotoResult(channel, id, signal) {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => { clear(); reject(new Error("photo_result_timeout")); }, 5 * 60_000);
    const clear = () => {
      clearTimeout(timer);
      channel.removeEventListener("message", onMessage);
      signal?.removeEventListener("abort", cancel);
    };
    const onMessage = (event) => {
      try {
        const message = decodeControl(event.data);
        if (message?.kind !== "photo-status" || message.id !== id) return;
        clear();
        if (message.state === "accepted") resolve(message);
        else reject(new Error(`photo_transfer_rejected:${message.reason ?? "unknown"}`));
      } catch { /* The receiver handles other protocol messages. */ }
    };
    const cancel = () => { clear(); reject(signal.reason ?? new Error("transfer_cancelled")); };
    channel.addEventListener("message", onMessage);
    signal?.addEventListener("abort", cancel, { once: true });
    if (signal?.aborted) cancel();
  });
}

export async function sendFramePhotos(channel, files, { signal, onProgress = () => {} } = {}) {
  if (channel?.readyState !== "open") throw new Error("photo_channel_not_open");
  if (!globalThis.crypto?.subtle) throw new Error("photo_transfer_crypto_unavailable");
  for (const file of files) {
    signal?.throwIfAborted();
    const valid = validateFrameImage(file);
    if (!valid.ok || file.size > MAX_FILE_BYTES) throw new Error(`photo_rejected:${valid.reason}`);
    const id = globalThis.crypto.randomUUID();
    const bytes = await file.arrayBuffer();
    const sha256 = await digestHex(bytes);
    sendControl(channel, { kind: "photo-start", id, name: file.name, type: file.type, size: file.size, sha256 });
    for (let offset = 0; offset < bytes.byteLength; offset += CHUNK_BYTES) {
      signal?.throwIfAborted();
      await waitForBuffer(channel, signal);
      const chunk = bytes.slice(offset, Math.min(offset + CHUNK_BYTES, bytes.byteLength));
      channel.send(chunk);
      onProgress({ id, sent: Math.min(offset + chunk.byteLength, bytes.byteLength), size: bytes.byteLength });
    }
    const result = waitForPhotoResult(channel, id, signal);
    sendControl(channel, { kind: "photo-end", id });
    await result;
  }
}

// The receiver does not write to IndexedDB itself: the caller can ask the
// frame owner to approve each incoming photo before handing it to frameStore.
export function installFramePhotoReceiver(channel, { approve, onPhoto, onStatus = () => {}, now = () => Date.now() }) {
  if (typeof approve !== "function" || typeof onPhoto !== "function") throw new Error("photo_receiver_requires_owner_gate");
  let pending = null;
  let closed = false;
  const report = (status) => {
    onStatus(status);
    if (status.id && channel.readyState === "open") {
      try { sendControl(channel, { kind: "photo-status", ...status }); } catch { /* The channel is closing. */ }
    }
  };
  const finish = async (message) => {
    const transfer = pending;
    pending = null;
    if (transfer?.timer) clearTimeout(transfer.timer);
    if (!transfer || message.id !== transfer.id || transfer.received !== transfer.size) {
      report({ state: "rejected", id: message.id, reason: "incomplete_or_unmatched" });
      return;
    }
    if (now() - transfer.startedAt > 5 * 60_000) {
      report({ state: "rejected", id: transfer.id, reason: "session_expired" });
      return;
    }
    const blob = new Blob(transfer.chunks, { type: transfer.type });
    if (await digestHex(await blob.arrayBuffer()) !== transfer.sha256) {
      report({ state: "rejected", id: transfer.id, reason: "integrity_mismatch" });
      return;
    }
    const photo = { id: transfer.id, name: transfer.name, type: transfer.type, size: transfer.size, addedAt: now(), blob };
    if (!await approve({ name: photo.name, type: photo.type, size: photo.size })) {
      report({ state: "rejected", id: photo.id, reason: "owner_declined" });
      return;
    }
    if (now() - transfer.startedAt > 5 * 60_000 || closed) {
      report({ state: "rejected", id: photo.id, reason: "session_expired" });
      return;
    }
    await onPhoto(photo);
    report({ state: "accepted", id: photo.id, name: photo.name, size: photo.size });
  };
  const onMessage = (event) => {
    if (closed) return;
    let message;
    try { message = decodeControl(event.data); } catch { report({ state: "rejected", reason: "invalid_control" }); return; }
    if (message?.kind === "photo-start") {
      if (pending?.timer) clearTimeout(pending.timer);
      pending = null;
      const valid = validateFrameImage({ type: message.type, size: message.size });
      if (!valid.ok || message.size > MAX_FILE_BYTES || typeof message.id !== "string" || message.id.length > 64 || typeof message.name !== "string" || message.name.length > 240 || !/^[a-f0-9]{64}$/.test(message.sha256)) {
        report({ state: "rejected", id: message.id, reason: "invalid_photo_metadata" });
        return;
      }
      pending = { id: message.id, name: message.name, type: message.type, size: message.size, sha256: message.sha256, chunks: [], received: 0, startedAt: now() };
      const active = pending;
      active.timer = setTimeout(() => {
        if (pending !== active) return;
        pending = null;
        report({ state: "rejected", id: active.id, reason: "session_expired" });
      }, 5 * 60_000);
      onStatus({ state: "receiving", id: message.id, name: message.name, size: message.size });
      return;
    }
    if (message?.kind === "photo-end") { void finish(message).catch(() => report({ state: "rejected", id: message.id, reason: "local_save_failed" })); return; }
    if (isArrayBuffer(event.data) || ArrayBuffer.isView(event.data)) {
      if (!pending) { onStatus({ state: "rejected", reason: "no_active_transfer" }); return; }
      if (now() - pending.startedAt > 5 * 60_000) {
        const id = pending.id;
        if (pending.timer) clearTimeout(pending.timer);
        pending = null;
        report({ state: "rejected", id, reason: "session_expired" });
        return;
      }
      const chunk = isArrayBuffer(event.data) ? event.data : event.data.buffer.slice(event.data.byteOffset, event.data.byteOffset + event.data.byteLength);
      if (chunk.byteLength === 0 || chunk.byteLength > CHUNK_BYTES || pending.received + chunk.byteLength > pending.size) { const id = pending.id; if (pending.timer) clearTimeout(pending.timer); pending = null; report({ state: "rejected", id, reason: "invalid_chunk" }); return; }
      pending.chunks.push(chunk);
      pending.received += chunk.byteLength;
      return;
    }
    report({ state: "rejected", reason: "unknown_message" });
  };
  channel.addEventListener("message", onMessage);
  channel.binaryType = "arraybuffer";
  return Object.freeze({ close() { closed = true; if (pending?.timer) clearTimeout(pending.timer); pending = null; channel.removeEventListener("message", onMessage); }, get pendingBytes() { return pending?.received ?? 0; } });
}
