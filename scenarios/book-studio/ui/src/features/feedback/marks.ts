import type { Mark, MarkPoint, MarkRegion } from "../../api/studio";

/** A mark the operator has drawn but not sent yet. */
export interface DraftMark {
  key: string;
  leafId: string;
  mark: Mark;
  /** A small picture of the marked spot, drawn when the mark was made. */
  thumb: string | null;
  /** The stored copy of that picture, once a send has uploaded it; a retry reuses it. */
  cropId?: string;
}

/** The key that turns mark mode on and off when the operator is not typing. */
export const MARK_KEY = "m";
export const MARK_KEY_LABEL = MARK_KEY.toUpperCase();

export type MarkShape = "whole" | "box" | "pin";

export function markShape(mark: Mark): MarkShape {
  if (mark.region) return "box";
  if (mark.point) return "pin";
  return "whole";
}

function clamp01(value: number): number { return Math.min(1, Math.max(0, value)); }
function round(value: number): number { return Math.round(value * 10000) / 10000; }

/** Shorter than this, as a fraction of the image's shorter side, a drag is a tap. */
export const PIN_DRAG_LIMIT = 0.018;

/** Turn a drag between two points (fractions of the image) into a box, or a pin when it barely moved. */
export function shapeFromDrag(start: MarkPoint, end: MarkPoint): { region: MarkRegion } | { point: MarkPoint } {
  const x = clamp01(Math.min(start.x, end.x));
  const y = clamp01(Math.min(start.y, end.y));
  const width = clamp01(Math.max(start.x, end.x)) - x;
  const height = clamp01(Math.max(start.y, end.y)) - y;
  if (width < PIN_DRAG_LIMIT && height < PIN_DRAG_LIMIT) return { point: { x: round(clamp01(end.x)), y: round(clamp01(end.y)) } };
  return { region: { x: round(x), y: round(y), width: round(Math.max(width, PIN_DRAG_LIMIT)), height: round(Math.max(height, PIN_DRAG_LIMIT)) } };
}

const THUMB_WIDTH = 480;
/** How much of the page around a box is shown, as a share of the box. */
const BOX_CONTEXT = 0.35;
/** The least a thumbnail shows, as a fraction of each side, so a small box keeps its surroundings. */
const MIN_WINDOW = 0.3;

interface Window { x: number; y: number; width: number; height: number }

/** The part of the image a thumbnail shows: the mark with some of the page around it. */
export function thumbWindow(mark: Mark): Window {
  if (mark.region) {
    const { x, y, width, height } = mark.region;
    const w = Math.min(1, Math.max(MIN_WINDOW, width * (1 + BOX_CONTEXT * 2)));
    const h = Math.min(1, Math.max(MIN_WINDOW, height * (1 + BOX_CONTEXT * 2)));
    return { x: Math.min(1 - w, Math.max(0, x + width / 2 - w / 2)), y: Math.min(1 - h, Math.max(0, y + height / 2 - h / 2)), width: w, height: h };
  }
  if (mark.point) {
    const w = MIN_WINDOW;
    const h = MIN_WINDOW;
    return { x: Math.min(1 - w, Math.max(0, mark.point.x - w / 2)), y: Math.min(1 - h, Math.max(0, mark.point.y - h / 2)), width: w, height: h };
  }
  return { x: 0, y: 0, width: 1, height: 1 };
}

/**
 * Draw the marked spot of a loaded page image as a small JPEG. The same
 * picture is shown above the text box and sent with the message, so anyone
 * reading the feedback sees what was marked without opening the proof.
 * Returns null when the browser will not let the image be read back.
 */
export function renderMarkThumb(image: HTMLImageElement, mark: Mark, ink: string): string | null {
  const naturalWidth = image.naturalWidth;
  const naturalHeight = image.naturalHeight;
  if (!naturalWidth || !naturalHeight) return null;
  const view = thumbWindow(mark);
  const sourceWidth = view.width * naturalWidth;
  const sourceHeight = view.height * naturalHeight;
  const scale = Math.min(1, THUMB_WIDTH / sourceWidth);
  const canvas = document.createElement("canvas");
  canvas.width = Math.max(1, Math.round(sourceWidth * scale));
  canvas.height = Math.max(1, Math.round(sourceHeight * scale));
  const context = canvas.getContext("2d");
  if (!context) return null;
  try {
    context.imageSmoothingQuality = "high";
    context.drawImage(image, view.x * naturalWidth, view.y * naturalHeight, sourceWidth, sourceHeight, 0, 0, canvas.width, canvas.height);
    const line = Math.max(2, Math.round(canvas.width / 120));
    context.lineWidth = line;
    context.strokeStyle = ink;
    context.fillStyle = ink;
    if (mark.region) {
      const left = ((mark.region.x - view.x) / view.width) * canvas.width;
      const top = ((mark.region.y - view.y) / view.height) * canvas.height;
      context.strokeRect(left, top, (mark.region.width / view.width) * canvas.width, (mark.region.height / view.height) * canvas.height);
    } else if (mark.point) {
      const centerX = ((mark.point.x - view.x) / view.width) * canvas.width;
      const centerY = ((mark.point.y - view.y) / view.height) * canvas.height;
      const radius = Math.max(6, canvas.width / 28);
      context.beginPath();
      context.arc(centerX, centerY, radius, 0, Math.PI * 2);
      context.stroke();
      context.beginPath();
      context.arc(centerX, centerY, radius / 3, 0, Math.PI * 2);
      context.fill();
    }
    return canvas.toDataURL("image/jpeg", 0.82);
  } catch {
    return null;
  }
}

export function dataUrlToBlob(dataUrl: string): Blob | null {
  const match = /^data:([^;,]+);base64,(.*)$/.exec(dataUrl);
  if (!match?.[1] || match[2] === undefined) return null;
  const bytes = atob(match[2]);
  const buffer = new Uint8Array(bytes.length);
  for (let index = 0; index < bytes.length; index += 1) buffer[index] = bytes.charCodeAt(index);
  return new Blob([buffer], { type: match[1] });
}

export function newKey(): string {
  return typeof crypto.randomUUID === "function" ? crypto.randomUUID() : `${String(Date.now())}-${String(Math.random()).slice(2)}`;
}
