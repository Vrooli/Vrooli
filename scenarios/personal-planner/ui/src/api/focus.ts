import { createClient } from "@connectrpc/connect";
import { FocusService, type FocusSession } from "@vrooli/proto-types/personal-planner/v1/focus/focus_pb";

import { API_BASE, plannerFetch, transport } from "./client";
import { invalidResponse, isRecord, readResponseJson, readResponseList } from "./privateResponse";

const focusClient = createClient(FocusService, transport);

export type Actual = {
  id: string;
  workItemId: string;
  title: string;
  localDate: string;
  reportedMinutes: bigint;
  certainty: string;
  note: string;
  createdAtUnixSeconds: bigint;
  revision: bigint;
  overlapResolution?: string;
};

export async function fetchCurrentFocus(): Promise<FocusSession | null> {
  const response = await focusClient.getCurrentSession({});
  return response.hasSession ? response.session ?? null : null;
}

function requireSession(response: { session?: FocusSession }): FocusSession {
  if (!response.session) throw new Error("Focus service returned no session");
  return response.session;
}

export async function startFocus(input: {
  workItemId?: string;
  title: string;
  mode?: string;
  workSeconds?: number;
  breakSeconds?: number;
  cycleCount?: number;
  idempotencyKey?: string;
}): Promise<FocusSession> {
  return requireSession(await focusClient.startFocus({
    workItemId: input.workItemId ?? "",
    title: input.title,
    mode: input.mode ?? "open",
    workSeconds: BigInt(input.workSeconds ?? 0),
    breakSeconds: BigInt(input.breakSeconds ?? 0),
    cycleCount: BigInt(input.cycleCount ?? 0),
    idempotencyKey: input.idempotencyKey ?? "",
  }));
}

function focusTransition(session: FocusSession, idempotencyKey: string) {
  return { sessionId: session.id, expectedRevision: session.revision, idempotencyKey };
}

export async function pauseFocus(session: FocusSession, options: { idempotencyKey?: string; pauseReason?: string } = {}): Promise<FocusSession> {
  return requireSession(await focusClient.pauseFocus({
    ...focusTransition(session, options.idempotencyKey ?? ""),
    pauseReason: options.pauseReason ?? "",
  }));
}

export async function resumeFocus(session: FocusSession, idempotencyKey = ""): Promise<FocusSession> {
  return requireSession(await focusClient.resumeFocus(focusTransition(session, idempotencyKey)));
}

export async function startBreak(session: FocusSession, idempotencyKey = ""): Promise<FocusSession> {
  return requireSession(await focusClient.startBreak(focusTransition(session, idempotencyKey)));
}

export async function endFocus(session: FocusSession, idempotencyKey = ""): Promise<FocusSession> {
  return requireSession(await focusClient.endFocus(focusTransition(session, idempotencyKey)));
}

type RecordActual = {
  title: string;
  localDate: string;
  reportedMinutes: number;
  workItemId?: string;
  certainty?: string;
  note?: string;
  idempotencyKey?: string;
  session?: { id: string; revision: bigint };
  interval?: { start: bigint; end: bigint };
  overlapResolution?: "replace_session" | "duplicate" | "nonexclusive";
};

export async function recordManualActual(input: RecordActual): Promise<Actual> {
  const response = await focusClient.recordManualActual({
    workItemId: input.workItemId ?? "",
    title: input.title,
    localDate: input.localDate,
    reportedMinutes: BigInt(input.reportedMinutes),
    certainty: input.certainty ?? "user_reported_approximate",
    note: input.note ?? "",
    idempotencyKey: input.idempotencyKey ?? "",
    sessionId: input.session?.id ?? "",
    expectedSessionRevision: input.session?.revision ?? 0n,
    overlapResolution: input.overlapResolution ?? "",
    intervalStartUnixSeconds: input.interval?.start ?? 0n,
    intervalEndUnixSeconds: input.interval?.end ?? 0n,
  });
  if (!response.actual) throw new Error("Focus service returned no actual");
  return response.actual;
}

export type PauseEvent = { id: string; sessionId: string; localDate: string; reason: "interrupted" | "blocked" | "distracted" | "rest" | "other"; recordedAt: string };

function decodePauseEvent(value: unknown): PauseEvent {
  if (!isRecord(value) || typeof value.id !== "string" || typeof value.session_id !== "string"
    || typeof value.local_date !== "string" || typeof value.recorded_at !== "string") {
    throw invalidResponse();
  }
  const { reason } = value;
  if (reason !== "interrupted" && reason !== "blocked" && reason !== "distracted" && reason !== "rest" && reason !== "other") {
    throw invalidResponse();
  }
  return { id: value.id, sessionId: value.session_id, localDate: value.local_date, reason, recordedAt: value.recorded_at };
}

export async function recordPauseReason(input: { sessionId: string; reason: PauseEvent["reason"] }): Promise<PauseEvent> {
  const response = await plannerFetch(`${API_BASE}/api/v1/focus/${encodeURIComponent(input.sessionId)}/pause-reason`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ reason: input.reason }) });
  if (!response.ok) throw new Error("The pause reason could not be saved");
  return decodePauseEvent(await readResponseJson(response));
}

export async function fetchPauseReasons(localDate = ""): Promise<PauseEvent[]> {
  const response = await plannerFetch(`${API_BASE}/api/v1/focus/pause-reasons?date=${encodeURIComponent(localDate)}`, { cache: "no-store" });
  if (!response.ok) throw new Error("Pause reasons are unavailable");
  return readResponseList(response, decodePauseEvent);
}

export type { FocusSession };
