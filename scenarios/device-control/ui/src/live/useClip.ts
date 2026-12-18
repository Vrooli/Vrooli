import { useEffect, useRef, useState } from "react";
import type { Viewer } from "./useViewer";

export interface Clip {
  source?: string;
  extension?: "mp4" | "webm";
  failed?: boolean;
  limited?: boolean;
}

const durationLimit = 180_000;
const byteLimit = 48 * 1024 * 1024;
const codecs = ["video/webm;codecs=vp8", "video/mp4", "video/webm"];

export function canCaptureClip() {
  return (
    typeof MediaRecorder !== "undefined" &&
    typeof HTMLCanvasElement.prototype.captureStream === "function" &&
    codecs.some((code) => MediaRecorder.isTypeSupported(code))
  );
}

type ClipViewer = Pick<Viewer, "canvas" | "cursor" | "contact">;

function drawCursor(
  ctx: CanvasRenderingContext2D,
  cursor: HTMLSpanElement | null,
  hit: Viewer["contact"]["current"],
  displayedWidth: number,
  width: number,
  height: number,
) {
  if (!cursor || (cursor.classList.contains("hidden") && cursor.dataset.input !== "pad")) return;
  const scale = Math.min(2.5, Math.max(0.65, width / Math.max(displayedWidth, 1)));

  // The detached canvas cannot see the CSS overlay. Sample the actual
  // animation so a short tap stays visible after the pointer has left.
  const progress = hit?.animation.effect?.getComputedTiming().progress;
  if (hit && progress != null) {
    ctx.save();
    ctx.translate(hit.x * width, hit.y * height);
    const factor = (hit.still ? 1 : 0.55 + progress * 0.8) * scale;
    ctx.scale(factor, factor);
    ctx.globalAlpha = hit.still ? 1 : 1 - progress;
    ctx.beginPath();
    ctx.arc(0, 0, 18, 0, 2 * Math.PI);
    ctx.fillStyle = "#06876c66";
    ctx.fill();
    ctx.strokeStyle = "#0b6158";
    ctx.lineWidth = 5;
    ctx.stroke();
    ctx.strokeStyle = "#fff";
    ctx.lineWidth = 2;
    ctx.stroke();
    ctx.restore();
  }
  if (!cursor.dataset.state) return;
  const x = (parseFloat(cursor.style.left) / 100) * width;
  const y = (parseFloat(cursor.style.top) / 100) * height;
  const down = cursor.dataset.state === "press";
  ctx.save();
  ctx.translate(x, y);
  ctx.scale(scale, scale);
  ctx.lineWidth = 2;
  ctx.strokeStyle = "#fff";
  ctx.shadowColor = "#05201e";
  ctx.shadowBlur = 4;
  if (cursor.classList.contains("pointer")) {
    const arrow = new Path2D("M0 0 L7 24 L11 14 L21 10 Z");
    ctx.fillStyle = down ? "#08b881" : "#116254";
    ctx.fill(arrow);
    ctx.stroke(arrow);
  } else {
    ctx.beginPath();
    ctx.arc(0, 0, down ? 11 : 14, 0, 2 * Math.PI);
    ctx.fillStyle = down ? "#12ad82de" : "#20b68655";
    ctx.fill();
    ctx.stroke();
    ctx.fillStyle = "#fff";
    ctx.beginPath();
    ctx.arc(0, 0, 3, 0, 2 * Math.PI);
    ctx.fill();
  }
  ctx.restore();
}

// Only a detached canvas is recorded. No microphone, desktop permission,
// browser tab capture, persistent storage or upload is involved.
function capture(
  source: HTMLCanvasElement,
  marker: Viewer["cursor"],
  contact: Viewer["contact"],
  update: (clip: Clip) => void,
) {
  const output = document.createElement("canvas");
  const scale = Math.min(1, 1600 / Math.max(source.width, source.height));
  output.width = Math.max(2, Math.floor((source.width * scale) / 2) * 2);
  output.height = Math.max(2, Math.floor((source.height * scale) / 2) * 2);
  const ctx = output.getContext("2d", { alpha: false });
  const mimeType = codecs.find((codec) => MediaRecorder.isTypeSupported(codec));
  if (!ctx || !mimeType) throw new Error("Clip unsupported");
  const stream = output.captureStream(20);
  const stopTracks = () => stream.getTracks().forEach((track) => track.stop());
  let recorder: MediaRecorder;
  try {
    recorder = new MediaRecorder(stream, { mimeType, videoBitsPerSecond: 2_000_000 });
  } catch (error) {
    stopTracks();
    throw error;
  }
  const chunks: Blob[] = [];
  let bytes = 0;
  let limited = false;
  let disposed = false;
  let finished = false;
  let interval: number;
  let timeout: number;
  let url: string | undefined;
  function finish(limit = false) {
    if (finished) return;
    finished = true;
    limited = limit;
    window.clearInterval(interval);
    window.clearTimeout(timeout);
    if (recorder.state !== "inactive") recorder.stop();
    stopTracks();
    output.width = 0;
  }
  function dispose() {
    disposed = true;
    finish();
    chunks.length = 0;
    if (url) URL.revokeObjectURL(url);
  }
  function draw() {
    if (document.hidden) {
      dispose();
      return;
    }
    if (!ctx || !source.width || !source.height) return;
    const fit = Math.min(output.width / source.width, output.height / source.height);
    const width = source.width * fit,
      height = source.height * fit;
    const x = (output.width - width) / 2,
      y = (output.height - height) / 2;
    ctx.fillStyle = "#10201f";
    ctx.fillRect(0, 0, output.width, output.height);
    ctx.drawImage(source, x, y, width, height);
    ctx.save();
    ctx.translate(x, y);
    drawCursor(ctx, marker.current, contact.current, source.clientWidth, width, height);
    ctx.restore();
  }
  recorder.ondataavailable = ({ data }) => {
    if (disposed || !data.size) return;
    if (bytes + data.size > byteLimit) {
      finish(true);
      return;
    }
    bytes += data.size;
    chunks.push(data);
  };
  recorder.onerror = () => {
    if (!disposed) {
      dispose();
      update({ failed: true });
    }
  };
  recorder.onstop = () => {
    if (disposed) return;
    if (!bytes) {
      update({ failed: true });
      return;
    }
    url = URL.createObjectURL(new Blob(chunks, { type: recorder.mimeType }));
    chunks.length = 0;
    update({ source: url, extension: mimeType.includes("mp4") ? "mp4" : "webm", limited });
  };
  try {
    recorder.start(1000);
    interval = window.setInterval(draw, 50);
    timeout = window.setTimeout(() => finish(true), durationLimit);
    draw();
  } catch (error) {
    dispose();
    throw error;
  }
  return { finish, dispose };
}

export function useClip(viewer: ClipViewer, allowed: boolean, recordingId?: string, review = false) {
  const { canvas, cursor, contact } = viewer;
  const [optIn, setOptIn] = useState(false);
  // Turning privacy back off must never restart this session's recorder.
  useEffect(() => {
    if (!allowed) setOptIn(false);
  }, [allowed]);
  const requested = allowed && optIn;
  const id = requested ? recordingId : undefined;
  const [clip, setClip] = useState<Clip>();
  const active = useRef<ReturnType<typeof capture>>();
  useEffect(() => {
    setClip(undefined);
    if (!id || !canvas.current || document.hidden) return;
    try {
      active.current = capture(canvas.current, cursor, contact, setClip);
    } catch {
      setClip({ failed: true });
    }
    const dispose = () => {
      active.current?.dispose();
      active.current = undefined;
      setClip(undefined);
    };
    const discard = () => {
      setOptIn(false);
      dispose();
    };
    const visibility = () => {
      if (document.hidden) discard();
    };
    document.addEventListener("visibilitychange", visibility);
    window.addEventListener("pagehide", discard);
    return () => {
      document.removeEventListener("visibilitychange", visibility);
      window.removeEventListener("pagehide", discard);
      dispose();
    };
  }, [canvas, cursor, contact, id]);
  useEffect(() => {
    if (review) active.current?.finish();
  }, [review]);
  return { clip: requested ? clip : undefined, requested, setOptIn };
}
