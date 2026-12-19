import type { IsoDate } from "./time";

/**
 * Handoffs: an app sends one piece of work to Planner as a link the owner
 * opens, `…?source=<app>#source-intent=<JSON {idempotencyKey, intent}>`.
 * Nothing is written until the owner accepts; the app's own delivery key
 * makes accepting twice harmless. The fragment never reaches a server log.
 */

/** Apps that hand work over by link (they mint their own delivery key). */
export const HANDOFF_SOURCES = ["nutrition-planner"] as const;
export type HandoffSource = (typeof HANDOFF_SOURCES)[number];

/** Longer fragments are refused unread. */
export const MAX_HANDOFF_CHARS = 16_384;
const FRAGMENT_KEY = "source-intent";

export type HandoffProblem = "unreadable" | "wrongSource" | "noKey" | "tooLong" | "unsupported";

export type Delivery = {
  source: HandoffSource;
  key: string;
  /** Sent to the server as given; the server validates it in full. */
  intent: Record<string, unknown>;
  objectType: string;
  objectId: string;
  occurrenceKey: string;
  sequence: number;
  removed: boolean;
  title?: string;
  minutes?: number;
  date?: IsoDate;
};

export type Handoff =
  | { status: "none" }
  | { status: "invalid"; source: string; problem: HandoffProblem }
  | { status: "ready"; delivery: Delivery };

const record = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null && !Array.isArray(v);
const text = (v: unknown) => (typeof v === "string" && v ? v : undefined);
const count = (v: unknown) => (typeof v === "number" && Number.isInteger(v) && v >= 0 ? v : undefined);
const isoDate = (v: unknown) => (typeof v === "string" && /^\d{4}-\d{2}-\d{2}$/.test(v) ? v : undefined);
const isHandoffSource = (s: string): s is HandoffSource => (HANDOFF_SOURCES as readonly string[]).includes(s);

/** Reads a handoff from a location's query and fragment. */
export function parseHandoff(search: string, hash: string): Handoff {
  const source = new URLSearchParams(search).get("source") ?? "";
  const raw = new URLSearchParams(hash.replace(/^#/, "")).get(FRAGMENT_KEY);
  if (raw === null) return { status: "none" };
  const invalid = (problem: HandoffProblem): Handoff => ({ status: "invalid", source, problem });
  if (!isHandoffSource(source)) return invalid("unsupported");
  if (raw.length > MAX_HANDOFF_CHARS) return invalid("tooLong");
  let envelope: unknown;
  try {
    envelope = JSON.parse(raw);
  } catch {
    return invalid("unreadable");
  }
  if (!record(envelope) || !record(envelope.intent)) return invalid("unreadable");
  const { intent } = envelope;
  const from = intent.source;
  if (!record(from) || from.appId !== source) return invalid("wrongSource");
  const key = text(envelope.idempotencyKey);
  if (!key) return invalid("noKey");
  const objectType = text(from.objectType);
  const objectId = text(from.objectId);
  const sequence = count(from.sequence);
  if (!objectType || !objectId || sequence === undefined) return invalid("unreadable");
  const effort = record(intent.effort) && record(intent.effort.remaining) ? intent.effort.remaining : {};
  const timing = record(intent.timing) ? intent.timing : {};
  return {
    status: "ready",
    delivery: {
      source, key, intent, objectType, objectId, occurrenceKey: text(from.occurrenceKey) ?? "", sequence,
      removed: intent.removed === true,
      title: text(intent.title),
      minutes: count(effort.centralMinutes) || undefined,
      date: isoDate(timing.preferredLocalDate) ?? isoDate(timing.wantedByDate),
    },
  };
}

/** What Planner holds for the delivered item, as the server reports it. */
export type SourceRecord = {
  id: string;
  state: "pending" | "ready" | "stale" | "scheduled" | "needs_review" | "withdrawn" | "marker";
  sequence: number;
  objectType: string;
  objectId: string;
  occurrenceKey: string;
  title?: string;
  allocationId?: string;
  allocationRevision?: number;
  reservation?: { date: IsoDate; start: number; minutes: number };
};

export type HandoffOutcome =
  | { kind: "waiting" }
  | { kind: "scheduled"; date: IsoDate; start: number; minutes: number }
  | { kind: "removed" }
  /** Removed at the source, but the time you booked is still held. */
  | { kind: "removedHeld"; date: IsoDate; start: number; minutes: number; id: string; revision: number }
  | { kind: "noted" }
  /** Planner already holds a later copy than this link. */
  | { kind: "newer" };

/** The stored record for this delivery's item, if Planner has one. */
export const recordFor = (d: Delivery, records: readonly SourceRecord[]) =>
  records.find((r) => r.objectType === d.objectType && r.objectId === d.objectId && r.occurrenceKey === d.occurrenceKey);

/** Where the item stands once Planner holds this delivery (or a later one). */
export function outcomeOf(d: Delivery, r: SourceRecord): HandoffOutcome {
  if (r.sequence > d.sequence) return { kind: "newer" };
  const held = r.reservation;
  switch (r.state) {
    case "scheduled":
      return held ? { kind: "scheduled", ...held } : { kind: "waiting" };
    case "needs_review":
      return held && r.allocationId && d.removed
        ? { kind: "removedHeld", ...held, id: r.id, revision: r.allocationRevision ?? 0 }
        : held ? { kind: "scheduled", ...held } : { kind: "waiting" };
    case "withdrawn":
      return { kind: "removed" };
    case "marker":
      return { kind: "noted" };
    default:
      return { kind: "waiting" };
  }
}

/**
 * Before accepting: the outcome when Planner already holds this exact
 * delivery or a later one (so there is nothing to accept), else null.
 */
export function alreadyDelivered(d: Delivery, records: readonly SourceRecord[]): HandoffOutcome | null {
  const r = recordFor(d, records);
  return r && r.sequence >= d.sequence ? outcomeOf(d, r) : null;
}
