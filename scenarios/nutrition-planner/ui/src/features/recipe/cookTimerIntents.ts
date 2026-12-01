import { create } from "@bufbuild/protobuf";
import { TimerSchema } from "@vrooli/proto-types/nutrition-planner/v1/cooking/cooking_pb";
import type { CookingSession, Timer } from "../../api/cooking";

const updateKinds = ["pause", "resume", "extend", "reset", "dismiss"] as const;
type UpdateKind = typeof updateKinds[number];
export type TimerIntent =
  | { kind: "start"; timerId: string; stepId: string; seconds: number; at: number }
  | { kind: UpdateKind; timerId: string; stepId: string; at: number };

export type TimerDraft = {
  startedAt: string;
  baseVersion: string;
  eventId: string;
  uncertainClock: boolean;
  intents: TimerIntent[];
};

const maxIntents = 32;
export const sessionNoticeKey = "nooch.cooking-session-change.v1";
export const timerDraftKey = (workspaceId: string, sessionId: string) =>
  `nooch.cook-timer-draft.v1:${encodeURIComponent(workspaceId)}:${encodeURIComponent(sessionId)}`;

export function publishCookSession(session: CookingSession) {
  try {
    const notice = [timerDraftKey(session.workspaceId, session.id), session.startedAt, session.version.toString()];
    localStorage.setItem(sessionNoticeKey, JSON.stringify(notice));
  } catch { /* The next foreground, deadline, or reconnect still checks with the server. */ }
}

export function isCookSessionNotice(value: string | null, key: string): boolean {
  try {
    const parsed: unknown = value && JSON.parse(value);
    return Array.isArray(parsed) && parsed[0] === key;
  } catch { return false; }
}

function validIntent(value: unknown): value is TimerIntent {
  if (!value || typeof value !== "object" || !("kind" in value) || !("at" in value) ||
    !("timerId" in value) || !("stepId" in value) || typeof value.timerId !== "string" || !value.timerId ||
    typeof value.stepId !== "string" || !value.stepId || typeof value.at !== "number" || !Number.isFinite(value.at) || Math.abs(value.at) > 8.64e15) return false;
  return value.kind === "start"
    ? "seconds" in value && typeof value.seconds === "number" && Number.isSafeInteger(value.seconds) && value.seconds > 0
    : updateKinds.some((kind) => value.kind === kind);
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

export function readCookTimerDraft(key: string): TimerDraft | undefined {
  try {
    const raw = localStorage.getItem(key);
    if (!raw || raw.length > 32_768) return;
    const value: unknown = JSON.parse(raw);
    if (!isRecord(value)) return;
    const intents = Array.isArray(value.intents) ? value.intents.filter(validIntent) : [];
    if (typeof value.startedAt === "string" && typeof value.baseVersion === "string" &&
      /^[1-9]\d*$/.test(value.baseVersion) && typeof value.eventId === "string" && value.eventId &&
      typeof value.uncertainClock === "boolean" &&
      Array.isArray(value.intents) && intents.length > 0 && intents.length <= maxIntents && intents.length === value.intents.length) {
      return {
        startedAt: value.startedAt,
        baseVersion: value.baseVersion,
        eventId: value.eventId,
        uncertainClock: value.uncertainClock,
        intents,
      };
    }
  } catch { /* The live session remains usable when storage is unavailable. */ }
}

export function saveCookTimerDraft(key: string, draft?: TimerDraft): boolean {
  try {
    if (draft) {
      const value = JSON.stringify(draft);
      if (draft.intents.length > maxIntents || value.length > 32_768) return false;
      localStorage.setItem(key, value);
    } else localStorage.removeItem(key);
    return true;
  } catch { return false; }
}

export function sameTimerBase(draft: TimerDraft, session: CookingSession) {
  return draft.startedAt === session.startedAt && draft.baseVersion === session.version.toString() && session.status === "active";
}

export function timerSecondsElapsed(timer: Timer, now: number): number {
  const end = timer.pausedAt ? Date.parse(timer.pausedAt) : now;
  return Number(timer.elapsedSeconds) + Math.max(0, Math.floor((end - Date.parse(timer.startedAt)) / 1000));
}

export function timerOriginalDuration(timer: Timer): bigint {
  return timer.originalDurationSeconds > 0n ? timer.originalDurationSeconds : timer.durationSeconds;
}

export function applyTimerIntent(timers: Timer[], intent: TimerIntent): Timer[] | undefined {
  const timer = timers.find((item) => item.id === intent.timerId);
  const stamp = new Date(intent.at).toISOString();
  if (intent.kind === "start") {
    if (timer) return;
    const seconds = BigInt(intent.seconds);
    return [...timers, create(TimerSchema, { id: intent.timerId, stepId: intent.stepId, durationSeconds: seconds, originalDurationSeconds: seconds, startedAt: stamp })];
  }
  if (!timer || timer.stepId !== intent.stepId) return;
  if (intent.kind === "dismiss") return timers.filter((item) => item.id !== timer.id);
  let next: Timer;
  if (intent.kind === "reset") {
    next = { ...timer, expiredAt: "", durationSeconds: timerOriginalDuration(timer), startedAt: stamp, pausedAt: "", elapsedSeconds: 0n };
  } else {
    const elapsed = timerSecondsElapsed(timer, intent.at);
    if (timer.expiredAt || elapsed >= Number(timer.durationSeconds)) return;
    if (intent.kind === "extend") {
      next = { ...timer, durationSeconds: timer.durationSeconds + 60n };
    } else {
      if ((intent.kind === "resume") !== Boolean(timer.pausedAt)) return;
      next = { ...timer, elapsedSeconds: BigInt(elapsed), startedAt: stamp, pausedAt: intent.kind === "pause" ? stamp : "" };
    }
  }
  return timers.map((item) => item.id === timer.id ? next : item);
}

export function applyTimerIntents(timers: Timer[], intents: TimerIntent[]): Timer[] | undefined {
  return intents.reduce<Timer[] | undefined>((result, intent) => result && applyTimerIntent(result, intent), timers);
}

export async function withCookTimerLock<T>(key: string, task: () => T | Promise<T>): Promise<T> {
  const locks: LockManager | undefined = "locks" in navigator ? navigator.locks : undefined;
  return locks ? await locks.request(key, task) : task();
}

export function cookExpiryIdentity(session: CookingSession, timer: Timer) {
  return JSON.stringify([session.workspaceId, session.id, session.startedAt, timer.id, timer.startedAt, timer.expiredAt]);
}

export async function claimCookExpiry(identity: string): Promise<boolean> {
  const key = `nooch.cook-timer-expiry.v1:${identity}`;
  try {
    return await withCookTimerLock(key, () => {
      if (localStorage.getItem(key)) return false;
      localStorage.setItem(key, "announced");
      return true;
    });
  } catch {
    // The persisted elapsed state remains visible without a browser receipt.
    return false;
  }
}
