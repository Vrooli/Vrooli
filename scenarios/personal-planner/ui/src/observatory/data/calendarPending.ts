import { useCallback, useSyncExternalStore } from "react";
import { createWorkspaceOutbox } from "@vrooli/api-base";
import type { CalendarEventInput } from "../../api/calendar";
import { sameCalendarEventInput } from "../model/calendarEvent";

/**
 * Reviewed manual event creates waiting for a connection. Entries live one key
 * per immutable event id under the verified auth workspace's own browser
 * namespace, so tabs writing different events cannot replace each other and
 * switching accounts cannot read another workspace's draft.
 */
export type PendingCalendarCreate = {
  key: string;
  workspace: string;
  input: CalendarEventInput;
  createdAt: string;
};

type WorkspaceView = {
  listeners: Set<() => void>;
  stop: (() => void) | null;
  snapshot: PendingCalendarCreate[];
  signature: string;
};

const NAMESPACE = "personal-planner:calendar-pending:v2";
const LEGACY_PREFIX = "personal-planner:calendar-pending:v1:";
const EMPTY: PendingCalendarCreate[] = [];
const views = new Map<string, WorkspaceView>();

/** The legacy whole-queue key, kept readable and retired only after durable migration. */
export const pendingCalendarStorageKey = (workspace: string) => `${LEGACY_PREFIX}${encodeURIComponent(workspace)}`;

function isString(value: unknown): value is string {
  return typeof value === "string";
}

function isInput(value: unknown): value is CalendarEventInput {
  if (typeof value !== "object" || value === null) return false;
  const v = value as Record<string, unknown>;
  return isString(v.title) && isString(v.subject) && isString(v.notes) && isString(v.timezone)
    && (v.availability === "busy" || v.availability === "free") && typeof v.all_day === "boolean"
    && isString(v.start_date) && isString(v.end_date_exclusive) && isString(v.start_at) && isString(v.end_at);
}

function isPending(value: unknown, workspace: string): value is PendingCalendarCreate {
  if (typeof value !== "object" || value === null) return false;
  const v = value as Record<string, unknown>;
  return isString(v.key) && v.key.startsWith("event:") && v.key.length > "event:".length
    && v.workspace === workspace && isInput(v.input) && isString(v.createdAt);
}

function compareEntries(a: PendingCalendarCreate, b: PendingCalendarCreate): number {
  return a.createdAt.localeCompare(b.createdAt) || a.key.localeCompare(b.key);
}

const outbox = createWorkspaceOutbox<PendingCalendarCreate>({
  namespace: NAMESPACE,
  key: (entry) => entry.key,
  accept: isPending,
  compare: compareEntries,
});

/** The per-entry storage key for a pending create in this workspace. */
export const pendingCalendarEntryStorageKey = (workspace: string, key: string) => outbox.storageKey(workspace, key);

function sameInput(a: CalendarEventInput, b: CalendarEventInput): boolean {
  return sameCalendarEventInput({
    ...a, id: "", provider: "", provider_calendar_id: "", provider_event_id: "", occurrence_id: "",
    revision: 0, created_at: "", updated_at: "",
  }, b);
}

function samePayload(a: PendingCalendarCreate, b: PendingCalendarCreate): boolean {
  return a.key === b.key && a.workspace === b.workspace && sameInput(a.input, b.input);
}

function sameEntry(a: PendingCalendarCreate, b: PendingCalendarCreate): boolean {
  return samePayload(a, b) && a.createdAt === b.createdAt;
}

function notify(view: WorkspaceView): void {
  for (const listener of [...view.listeners]) listener();
}

function publishEntries(workspace: string, entries: PendingCalendarCreate[]): void {
  const view = views.get(workspace);
  if (!view) return;
  const signature = JSON.stringify(entries);
  if (view.signature === signature) return;
  view.signature = signature;
  view.snapshot = entries;
  notify(view);
}

function viewFor(workspace: string): WorkspaceView {
  const existing = views.get(workspace);
  if (existing) return existing;
  const snapshot = readStorage(workspace, false);
  const view: WorkspaceView = { listeners: new Set(), stop: null, snapshot, signature: JSON.stringify(snapshot) };
  views.set(workspace, view);
  return view;
}

type LegacyRead = { entries: PendingCalendarCreate[]; clean: boolean; raw: string | null };

function readLegacy(workspace: string): LegacyRead {
  if (typeof window === "undefined") return { entries: [], clean: false, raw: null };
  let raw: string | null;
  try {
    raw = window.localStorage.getItem(pendingCalendarStorageKey(workspace));
  } catch {
    return { entries: [], clean: false, raw: null };
  }
  if (raw === null) return { entries: [], clean: true, raw: null };
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return { entries: [], clean: false, raw };
  }
  if (!Array.isArray(parsed)) return { entries: [], clean: false, raw };
  const entries: PendingCalendarCreate[] = [];
  let clean = true;
  for (const item of parsed) {
    if (isPending(item, workspace)) entries.push(item);
    else clean = false;
  }
  return { entries, clean, raw };
}

/**
 * Copy every valid legacy entry into its immutable v2 key and verify the read
 * back before retiring the v1 blob. A malformed, foreign, conflicting or
 * blocked queue stays untouched; valid legacy entries remain readable.
 */
function migrateLegacy(workspace: string): PendingCalendarCreate[] {
  const legacy = readLegacy(workspace);
  if (legacy.raw === null) return legacy.entries;
  let retire = legacy.clean;
  const seen = new Set<string>();
  for (const entry of legacy.entries) {
    if (seen.has(entry.key)) {
      retire = false;
      continue;
    }
    seen.add(entry.key);
    try {
      const existing = outbox.get(workspace, entry.key);
      if (existing === undefined) {
        outbox.put(workspace, entry);
        const durable = outbox.get(workspace, entry.key);
        if (!durable || !sameEntry(durable, entry)) retire = false;
      } else if (!samePayload(existing, entry)) {
        retire = false;
      }
    } catch {
      retire = false;
    }
  }
  if (retire) {
    try {
      if (window.localStorage.getItem(pendingCalendarStorageKey(workspace)) === legacy.raw) {
        window.localStorage.removeItem(pendingCalendarStorageKey(workspace));
      }
    } catch {
      // The durable v2 copies remain; the legacy blob stays for the next attempt.
    }
  }
  return legacy.entries;
}

function readStorage(workspace: string, migrate: boolean): PendingCalendarCreate[] {
  if (!workspace || typeof window === "undefined") return EMPTY;
  const legacy = migrate ? migrateLegacy(workspace) : readLegacy(workspace).entries;
  let current: PendingCalendarCreate[] = [];
  try {
    current = outbox.list(workspace);
  } catch {
    current = [];
  }
  const byKey = new Map<string, PendingCalendarCreate>();
  for (const entry of current) byKey.set(entry.key, entry);
  for (const entry of legacy) {
    if (!byKey.has(entry.key)) byKey.set(entry.key, entry);
  }
  return byKey.size ? [...byKey.values()].sort(compareEntries) : EMPTY;
}

/**
 * Imperative read: migrate valid legacy entries and read the latest storage.
 * Active observers receive the refreshed snapshot, but nothing is cached when
 * no observer exists.
 */
export function pendingCalendarCreates(workspace: string | null | undefined): PendingCalendarCreate[] {
  if (!workspace) return EMPTY;
  const entries = readStorage(workspace, true);
  publishEntries(workspace, entries);
  return entries;
}

function snapshotFor(workspace: string | null | undefined): PendingCalendarCreate[] {
  if (!workspace || typeof window === "undefined") return EMPTY;
  return viewFor(workspace).snapshot;
}

export type PendingCalendarStoreResult =
  | { status: "pending"; entry: PendingCalendarCreate; entries: PendingCalendarCreate[] }
  | { status: "conflict"; existing: PendingCalendarCreate; entries: PendingCalendarCreate[] }
  | { status: "failed"; reason: "access" | "invalid" | "storage"; entries: PendingCalendarCreate[] };

export class PendingCalendarCreateError extends Error {
  constructor(readonly reason: "conflict" | "access" | "invalid" | "storage", readonly existing?: PendingCalendarCreate) {
    super(`Pending calendar create: ${reason}`);
    this.name = "PendingCalendarCreateError";
  }
}

function currentEntries(workspace: string): PendingCalendarCreate[] {
  const entries = readStorage(workspace, false);
  publishEntries(workspace, entries);
  return entries;
}

/** Keep one reviewed create under its exact key; a different payload under the same key fails without overwriting it. */
export function tryQueuePendingCalendarCreate(
  workspace: string, entry: Omit<PendingCalendarCreate, "workspace">,
): PendingCalendarStoreResult {
  if (!workspace) return { status: "failed", reason: "access", entries: EMPTY };
  if (!entry.key.startsWith("event:") || entry.key.length <= "event:".length) {
    return { status: "failed", reason: "invalid", entries: currentEntries(workspace) };
  }
  const candidate: PendingCalendarCreate = { ...entry, workspace };
  if (!isPending(candidate, workspace)) {
    return { status: "failed", reason: "invalid", entries: currentEntries(workspace) };
  }
  migrateLegacy(workspace);
  try {
    const existing = outbox.get(workspace, candidate.key);
    if (existing !== undefined) {
      if (!samePayload(existing, candidate)) {
        return { status: "conflict", existing, entries: currentEntries(workspace) };
      }
      return { status: "pending", entry: existing, entries: currentEntries(workspace) };
    }
    outbox.put(workspace, candidate);
    const durable = outbox.get(workspace, candidate.key);
    if (!durable || !sameEntry(durable, candidate)) {
      return { status: "failed", reason: "storage", entries: currentEntries(workspace) };
    }
    return { status: "pending", entry: durable, entries: currentEntries(workspace) };
  } catch {
    return { status: "failed", reason: "storage", entries: currentEntries(workspace) };
  }
}

export function queuePendingCalendarCreate(workspace: string, entry: Omit<PendingCalendarCreate, "workspace">): PendingCalendarCreate[] {
  const result = tryQueuePendingCalendarCreate(workspace, entry);
  if (result.status === "pending") return result.entries;
  if (result.status === "conflict") throw new PendingCalendarCreateError("conflict", result.existing);
  throw new PendingCalendarCreateError(result.reason);
}

function removeFromLegacy(workspace: string, key: string, removed: PendingCalendarCreate | undefined): void {
  if (typeof window === "undefined") return;
  let raw: string | null;
  try {
    raw = window.localStorage.getItem(pendingCalendarStorageKey(workspace));
  } catch {
    throw new PendingCalendarCreateError("storage");
  }
  if (raw === null) return;
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return;
  }
  if (!Array.isArray(parsed)) return;
  const matches = parsed.filter((item): item is PendingCalendarCreate => isPending(item, workspace) && item.key === key);
  if (!matches.length) return;
  let kept: unknown[];
  if (removed) {
    kept = parsed.filter((item) => !(isPending(item, workspace) && item.key === key && samePayload(item, removed)));
  } else if (matches.length === 1) {
    kept = parsed.filter((item) => item !== matches[0]);
  } else {
    // Conflicting legacy copies of the same key are preserved, never silently destroyed.
    return;
  }
  if (kept.length === parsed.length) return;
  try {
    if (kept.length) window.localStorage.setItem(pendingCalendarStorageKey(workspace), JSON.stringify(kept));
    else window.localStorage.removeItem(pendingCalendarStorageKey(workspace));
  } catch {
    throw new PendingCalendarCreateError("storage");
  }
}

export function removePendingCalendarCreate(workspace: string, key: string): PendingCalendarCreate[] {
  if (!workspace || !key) return pendingCalendarCreates(workspace);
  const storageKey = outbox.storageKey(workspace, key);
  let raw: string | null;
  try {
    raw = typeof window === "undefined" ? null : window.localStorage.getItem(storageKey);
  } catch {
    throw new PendingCalendarCreateError("storage");
  }
  if (raw !== null) {
    let existing: PendingCalendarCreate | undefined;
    try {
      existing = outbox.get(workspace, key);
    } catch {
      throw new PendingCalendarCreateError("storage");
    }
    if (existing === undefined) {
      // Malformed records under this id are preserved instead of being destroyed.
      return currentEntries(workspace);
    }
    try {
      outbox.remove(workspace, key);
    } catch {
      throw new PendingCalendarCreateError("storage");
    }
    removeFromLegacy(workspace, key, existing);
  } else {
    try {
      outbox.remove(workspace, key);
    } catch {
      throw new PendingCalendarCreateError("storage");
    }
    removeFromLegacy(workspace, key, undefined);
  }
  return currentEntries(workspace);
}

function subscribe(listener: () => void, workspace: string | null | undefined): () => void {
  if (!workspace || typeof window === "undefined") return () => {};
  const view = viewFor(workspace);
  view.listeners.add(listener);
  if (!view.stop) {
    view.stop = outbox.subscribe(workspace, () => {
      if (views.get(workspace)) currentEntries(workspace);
    });
  }
  // Subscription is an explicit lifecycle operation: migrate legacy here, not in render.
  publishEntries(workspace, readStorage(workspace, true));
  return () => {
    const current = views.get(workspace);
    if (!current) return;
    current.listeners.delete(listener);
    if (current.listeners.size === 0) {
      current.stop?.();
      current.stop = null;
      views.delete(workspace);
    }
  };
}

/** Reactive view of the verified workspace's pending creates; another account sees its own empty list. */
export function usePendingCalendarCreates(workspace: string | null | undefined): PendingCalendarCreate[] {
  const get = useCallback(() => snapshotFor(workspace), [workspace]);
  const watch = useCallback((listener: () => void) => subscribe(listener, workspace), [workspace]);
  return useSyncExternalStore(watch, get, get);
}
