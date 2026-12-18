import { createClient } from "@connectrpc/connect";
import type { MessageInitShape } from "@bufbuild/protobuf";
import { CalendarService, ChangeAllocationRequestSchema, type ListAllocationsResponse, type ListTodayAllocationsResponse, type Allocation, type Routine, type RoutineOccurrence, type PlacementProposal, type ScheduleProposal, type SchedulePreviewJob } from "@vrooli/proto-types/personal-planner/v1/calendar/calendar_pb";

import type { MealOrigin } from "../lib/mealBlock";
import { API_BASE, plannerFetch, transport } from "./client";
import { invalidResponse, isArrayOf, isCount, isRecord, readResponseJson } from "./privateResponse";

export type CalendarEvent = {
  id: string;
  title: string;
  subject: string;
  notes: string;
  event_kind?: "personal" | "meal" | "prep" | "cook" | "shopping" | "fast";
  meal_origin?: MealOrigin;
  nutrition_origin?: NutritionOrigin;
  availability: "busy" | "free";
  timezone: string;
  all_day: boolean;
  start_date: string;
  end_date_exclusive: string;
  start_at: string;
  end_at: string;
  provider: string;
  provider_calendar_id: string;
  provider_event_id: string;
  occurrence_id: string;
  revision: number;
  canceled?: boolean;
  created_at: string;
  updated_at: string;
};

export type NutritionOrigin = {
  contract_version: 1;
  workspace_id: string;
  source_event_id: string;
  event_kind: "meal" | "prep" | "cook" | "shopping" | "fast";
  plan_revision: string;
  recipe_id?: string;
  recipe_revision?: string;
};

export type CalendarEventInput = Omit<CalendarEvent, "id" | "meal_origin" | "revision" | "canceled" | "created_at" | "updated_at" | "provider" | "provider_calendar_id" | "provider_event_id" | "occurrence_id">;

export class CalendarEventRequestError extends Error {
  constructor(message: string, readonly status: number, readonly code?: string) {
    super(message);
    this.name = "CalendarEventRequestError";
  }
}

function isMealOrigin(value: unknown): value is MealOrigin {
  return isRecord(value) && typeof value.workspace_id === "string" && typeof value.planned_date === "string"
    && typeof value.slot === "string" && (value.purpose === "prep" || value.purpose === "cook")
    && typeof value.plan_revision === "string" && typeof value.recipe_id === "string"
    && typeof value.recipe_revision === "string" && typeof value.timezone === "string"
    && (value.method_id === undefined || typeof value.method_id === "string");
}

function isCalendarEvent(value: unknown): value is CalendarEvent {
  return isRecord(value) && typeof value.id === "string" && typeof value.title === "string"
    && typeof value.subject === "string" && typeof value.notes === "string"
    && (value.event_kind === undefined || ["personal", "meal", "prep", "cook", "shopping", "fast"].includes(value.event_kind as string))
    && (value.availability === "busy" || value.availability === "free")
    && typeof value.timezone === "string" && typeof value.all_day === "boolean"
    && typeof value.start_date === "string" && typeof value.end_date_exclusive === "string"
    && typeof value.start_at === "string" && typeof value.end_at === "string"
    && typeof value.provider === "string" && typeof value.provider_calendar_id === "string"
    && typeof value.provider_event_id === "string" && typeof value.occurrence_id === "string"
    && isCount(value.revision) && typeof value.created_at === "string" && typeof value.updated_at === "string"
    && (value.canceled === undefined || typeof value.canceled === "boolean")
    && (value.meal_origin === undefined || isMealOrigin(value.meal_origin))
    && (value.nutrition_origin === undefined || isNutritionOrigin(value.nutrition_origin));
}

function isNutritionOrigin(value: unknown): value is NutritionOrigin {
  return isRecord(value) && value.contract_version === 1 && typeof value.workspace_id === "string"
    && typeof value.source_event_id === "string" && typeof value.plan_revision === "string"
    && ["meal", "prep", "cook", "shopping", "fast"].includes(String(value.event_kind))
    && (value.recipe_id === undefined || typeof value.recipe_id === "string")
    && (value.recipe_revision === undefined || typeof value.recipe_revision === "string");
}

function isCalendarEventList(value: unknown): value is { events: CalendarEvent[] } {
  return isRecord(value) && isArrayOf(value.events, isCalendarEvent);
}

async function eventRequest<T>(path: string, accepts: (value: unknown) => value is T, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers);
  if (!headers.has("Content-Type")) headers.set("Content-Type", "application/json");
  const response = await plannerFetch(`${API_BASE}${path}`, { ...init, headers });
  if (!response.ok) {
    const detail = (await response.text()).trim();
    let message = detail || `Calendar event request failed (${response.status})`;
    let code: string | undefined;
    try {
      const envelope: unknown = JSON.parse(detail);
      if (isRecord(envelope)) {
        if (typeof envelope.code === "string") code = envelope.code;
        if (typeof envelope.message === "string" && envelope.message) message = envelope.message;
      }
    } catch {
      // Existing plain-text REST failures remain readable at the API boundary.
    }
    throw new CalendarEventRequestError(message, response.status, code);
  }
  return readResponseJson(response, accepts);
}

export async function fetchCalendarEvents(startLocalDate: string, endLocalDate: string): Promise<CalendarEvent[]> {
  const query = new URLSearchParams({ start_local_date: startLocalDate, end_local_date: endLocalDate });
  const response = await eventRequest(`/api/v1/calendar/events?${query.toString()}`, isCalendarEventList);
  return response.events;
}

export async function fetchCalendarEvent(id: string): Promise<CalendarEvent> {
  return eventRequest(`/api/v1/calendar/events/${encodeURIComponent(id)}`, isCalendarEvent);
}

export async function lookupCalendarEventByIdempotencyKey(key: string): Promise<CalendarEvent | null> {
  try {
    return await eventRequest(`/api/v1/calendar/event-commands/${encodeURIComponent(key)}`, isCalendarEvent, { cache: "no-store" });
  } catch (error) {
    if (error instanceof CalendarEventRequestError && error.status === 404) return null;
    throw error;
  }
}

export async function createCalendarEvent(event: CalendarEventInput, idempotencyKey: string, mealOrigin?: MealOrigin, nutritionOrigin?: NutritionOrigin): Promise<CalendarEvent> {
  return eventRequest("/api/v1/calendar/events", isCalendarEvent, { method: "POST", body: JSON.stringify({ ...event, idempotency_key: idempotencyKey, meal_origin: mealOrigin, nutrition_origin: nutritionOrigin }) });
}

export async function updateCalendarEvent(id: string, event: CalendarEventInput, expectedRevision: number): Promise<CalendarEvent> {
  return eventRequest(`/api/v1/calendar/events/${encodeURIComponent(id)}`, isCalendarEvent, { method: "PUT", body: JSON.stringify({ ...event, expected_revision: expectedRevision }) });
}

export const calendarClient = createClient(CalendarService, transport);
export async function setCalendarEventCanceled(event: CalendarEvent, canceled: boolean): Promise<void> {
  await eventRequest(`/api/v1/calendar/events/${encodeURIComponent(event.id)}/cancel`, isCalendarEvent, { method: "POST", body: JSON.stringify({ expected_revision: event.revision, canceled }) });
}
export async function fetchTodayAllocations(localDate = ""): Promise<ListTodayAllocationsResponse> { return calendarClient.listTodayAllocations({ localDate }); }
export async function fetchAllocations(startLocalDate: string, endLocalDate: string): Promise<ListAllocationsResponse> {
  return calendarClient.listAllocations({ startLocalDate, endLocalDate });
}
export type AllocationMoveProposal = { id: string; allocationId: string; baseRevision: number; state: "feasible" | "blocked"; reason?: string; before: Allocation; after: Allocation };
export type AllocationMoveUndo = { restored: boolean; allocation?: Allocation; reversePreview?: Allocation; reason?: string };
async function moveRequest<T>(path: string, body: unknown, accept: (value: unknown) => value is T): Promise<T> {
  const response = await plannerFetch(`${API_BASE}${path}`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
  if (!response.ok) throw new Error((await response.text()).trim() || `Schedule change failed (${response.status})`);
  return readResponseJson(response, accept);
}
function isAllocationMoveProposal(value: unknown): value is AllocationMoveProposal {
  return isRecord(value) && typeof value.id === "string" && typeof value.allocationId === "string" && isCount(value.baseRevision)
    && (value.state === "feasible" || value.state === "blocked") && isRecord(value.before) && isRecord(value.after);
}
function isAllocationMoveUndo(value: unknown): value is AllocationMoveUndo {
  return isRecord(value) && typeof value.restored === "boolean"
    && (value.allocation === undefined || isRecord(value.allocation))
    && (value.reversePreview === undefined || isRecord(value.reversePreview))
    && (value.reason === undefined || typeof value.reason === "string");
}
function isAllocationEnvelope(value: unknown): value is { allocation: Allocation } {
  return isRecord(value) && isRecord(value.allocation);
}
export function previewAllocationMove(input: { allocationId: string; expectedRevision: number; targetLocalDate: string; startMinutes: number }) {
  return moveRequest("/api/v1/calendar/move-proposals", { allocation_id: input.allocationId, expected_revision: input.expectedRevision, target_local_date: input.targetLocalDate, start_minutes: input.startMinutes }, isAllocationMoveProposal);
}
export async function applyAllocationMove(input: { proposalId: string; expectedScheduleRevision: number; idempotencyKey: string }): Promise<Allocation> {
  const value = await moveRequest(`/api/v1/calendar/move-proposals/${encodeURIComponent(input.proposalId)}/apply`, { expected_schedule_revision: input.expectedScheduleRevision, idempotency_key: input.idempotencyKey }, isAllocationEnvelope);
  return value.allocation;
}
export function undoAllocationMove(input: { proposalId: string; idempotencyKey: string }) {
  return moveRequest(`/api/v1/calendar/move-proposals/${encodeURIComponent(input.proposalId)}/undo`, { idempotency_key: input.idempotencyKey }, isAllocationMoveUndo);
}
export async function createAllocation(input: {
  workItemId: string;
  localDate: string;
  startMinutes: number;
  durationMinutes: number;
  dated?: boolean;
  idempotencyKey?: string;
}): Promise<Allocation> {
  const response = await calendarClient.createAllocation(input);
  if (!response.allocation) throw new Error("allocation was not returned");
  return response.allocation;
}
export async function previewAllocation(input: { workItemId: string; localDate: string; startMinutes: number; durationMinutes: number }): Promise<PlacementProposal> {
  const response = await calendarClient.previewAllocation(input);
  if (!response.proposal) throw new Error("placement proposal was not returned");
  return response.proposal;
}
export async function applyAllocationProposal(input: { proposalId: string; expectedRevision: bigint; idempotencyKey: string }): Promise<Allocation> {
  const response = await calendarClient.applyAllocationProposal(input);
  if (!response.allocation) throw new Error("applied allocation was not returned");
  return response.allocation;
}
export type ScheduleWorkPolicy = { workItemId: string; minimumChunkMinutes: number; setupMinutes: number };
export type SchedulePreviewInput = { localDate: string; startMinutes: number; workItemIds: string[]; horizonDays?: number; workPolicies?: ScheduleWorkPolicy[] };
export async function previewSchedule(input: SchedulePreviewInput): Promise<ScheduleProposal> {
  const response = await calendarClient.previewSchedule(input);
  if (!response.proposal) throw new Error("schedule proposal was not returned");
  return response.proposal;
}
export async function startSchedulePreview(input: SchedulePreviewInput & { requestKey: string }): Promise<SchedulePreviewJob> {
  const { job } = await calendarClient.startSchedulePreview(input);
  if (!job) throw new Error("schedule preview job was not returned");
  return job;
}
export async function fetchSchedulePreviewJob(signal?: AbortSignal): Promise<SchedulePreviewJob | null> {
  const { job } = await calendarClient.getSchedulePreviewJob({}, { signal });
  return job ?? null;
}
export async function cancelSchedulePreviewJob(jobId: string): Promise<SchedulePreviewJob> {
  const { job } = await calendarClient.cancelSchedulePreviewJob({ jobId });
  if (!job) throw new Error("schedule preview job was not returned");
  return job;
}
export async function applyScheduleProposal(input: {
  proposalId: string;
  expectedRevision: bigint;
  idempotencyKey: string;
  selectedWorkItemIds?: string[];
}): Promise<Allocation[]> {
  const response = await calendarClient.applyScheduleProposal(input);
  return response.allocations;
}
export function undoProposal(input: { proposalId: string; idempotencyKey: string }) {
  return calendarClient.undoProposal(input);
}
export function changeAllocation(input: MessageInitShape<typeof ChangeAllocationRequestSchema>) {
  return calendarClient.changeAllocation(input);
}
type CarriedAllocation = Pick<Allocation, "id" | "workItemId" | "title" | "sourceLabel" | "localDate" | "state" | "carriedFromId" | "startMinutes" | "durationMinutes">;

export async function carryForwardAllocation(input: { allocationId: string; targetLocalDate: string; startMinutes: number; reasonCode?: "interrupted" | "underestimated" | "blocked" | "deprioritized" | "external" }): Promise<CarriedAllocation> {
  if (input.reasonCode) {
    const response = await plannerFetch(`${API_BASE}/api/v1/calendar/carry-forward`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ allocation_id: input.allocationId, target_local_date: input.targetLocalDate, start_minutes: input.startMinutes, reason_code: input.reasonCode }) });
    if (!response.ok) throw new Error("The allocation could not be carried forward");
    const value = await readResponseJson(response, isRecord);
    if (typeof value.id !== "string" || typeof value.work_item_id !== "string" || typeof value.title !== "string"
      || typeof value.source_label !== "string" || typeof value.local_date !== "string" || typeof value.state !== "string"
      || typeof value.carried_from_id !== "string" || !isCount(value.start_minutes) || !isCount(value.duration_minutes)) {
      throw invalidResponse();
    }
    return {
      id: value.id, workItemId: value.work_item_id, title: value.title, sourceLabel: value.source_label,
      localDate: value.local_date, state: value.state, carriedFromId: value.carried_from_id,
      startMinutes: value.start_minutes, durationMinutes: value.duration_minutes,
    };
  }
  const response = await calendarClient.carryForwardAllocation(input);
  if (!response.allocation) throw new Error("carried allocation was not returned");
  return response.allocation;
}
export async function fetchRoutines(): Promise<Routine[]> { const response = await calendarClient.listRoutines({}); return response.routines; }
export async function createRoutine(input: { title: string; kind: string; timezone: string; startDate: string; endDate: string; weekdays: number[]; startMinute: number; durationMinutes: number; frequencyPerWeek: number }): Promise<Routine> {
  const response = await calendarClient.createRoutine(input);
  if (!response.routine) throw new Error("routine was not returned");
  return response.routine;
}
export async function fetchRoutineOccurrences(startLocalDate: string, endLocalDate: string): Promise<RoutineOccurrence[]> {
  const response = await calendarClient.listRoutineOccurrences({ startLocalDate, endLocalDate });
  return response.occurrences;
}
export async function skipRoutineOccurrence(input: { routineId: string; localDate: string; expectedRevision: bigint }): Promise<void> {
  const response = await calendarClient.skipRoutineOccurrence(input);
  if (!response.skipped) throw new Error("routine occurrence was not skipped");
}
export async function rescheduleRoutineOccurrence(input: { routineId: string; localDate: string; startMinute: number; expectedRevision: bigint }): Promise<void> {
  const response = await calendarClient.rescheduleRoutineOccurrence(input);
  if (!response.rescheduled) throw new Error("routine occurrence was not rescheduled");
}
export type { Allocation, Routine, RoutineOccurrence, PlacementProposal, ScheduleProposal, SchedulePreviewJob };
