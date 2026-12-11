import type { createWorkItem } from "../api/work";
import { isRecord } from "../api/privateResponse";

export type PendingWorkCapture = Parameters<typeof createWorkItem>[0] & { idempotencyKey: string };

export function isPendingWorkCapture(value: unknown): value is PendingWorkCapture {
  if (!isRecord(value)) return false;
  const { title, description, remainingMinutes, sourceLabel, idempotencyKey } = value;
  return typeof title === "string" && title.trim() !== ""
    && typeof idempotencyKey === "string" && idempotencyKey !== ""
    && (description === undefined || typeof description === "string")
    && (remainingMinutes === undefined || (typeof remainingMinutes === "number" && Number.isFinite(remainingMinutes)))
    && (sourceLabel === undefined || typeof sourceLabel === "string");
}

export function readCaptureStorage(key: string | null): unknown {
  if (!key) return null;
  try {
    const stored = sessionStorage.getItem(key);
    if (!stored) return null;
    const value: unknown = JSON.parse(stored);
    return value;
  } catch {
    return null;
  }
}

export function writeCaptureStorage(key: string | null, value: object | null): void {
  if (!key) return;
  try {
    if (value === null) sessionStorage.removeItem(key);
    else sessionStorage.setItem(key, JSON.stringify(value));
  } catch {
    // The current capture remains recoverable in memory if storage is denied.
  }
}
