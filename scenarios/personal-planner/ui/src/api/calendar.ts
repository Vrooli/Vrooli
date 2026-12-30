import { Code, ConnectError, createClient } from "@connectrpc/connect";
import type { Timestamp } from "@bufbuild/protobuf/wkt";
import {
  CalendarService,
  type CalendarEvent as ProtoCalendarEvent,
  type ListTodayAllocationsResponse,
  type MealOrigin as ProtoMealOrigin,
  type NutritionOrigin as ProtoNutritionOrigin,
} from "@vrooli/proto-types/personal-planner/v1/calendar/calendar_pb";

import { NUTRITION_KINDS, type MealOrigin, type NutritionKind, type NutritionOrigin } from "../observatory/model/nutritionOrigin";
import { transport } from "./client";
import { invalidResponse, isCount, isRecord } from "./privateResponse";

export type CalendarEvent = {
  id: string;
  title: string;
  subject: string;
  notes: string;
  location?: string;
  event_kind?: "personal" | NutritionKind;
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

export type CalendarEventInput = Omit<CalendarEvent, "id" | "meal_origin" | "revision" | "canceled" | "created_at" | "updated_at" | "provider" | "provider_calendar_id" | "provider_event_id" | "occurrence_id">;

export class CalendarEventRequestError extends Error {
  constructor(message: string, readonly status: number, readonly code?: string) {
    super(message);
    this.name = "CalendarEventRequestError";
  }
}

const calendarClient = createClient(CalendarService, transport);

const CONNECT_EVENT_ERRORS: Partial<Record<Code, { status: number; code: string }>> = {
  [Code.InvalidArgument]: { status: 400, code: "invalid_request" },
  [Code.Unauthenticated]: { status: 401, code: "unauthenticated" },
  [Code.PermissionDenied]: { status: 403, code: "permission_denied" },
  [Code.NotFound]: { status: 404, code: "not_found" },
  [Code.Aborted]: { status: 409, code: "aborted" },
  [Code.AlreadyExists]: { status: 409, code: "already_exists" },
  [Code.Internal]: { status: 500, code: "internal" },
  [Code.Unavailable]: { status: 503, code: "unavailable" },
  [Code.DeadlineExceeded]: { status: 504, code: "deadline_exceeded" },
};

function throwCalendarEventError(error: unknown): never {
  if (!(error instanceof ConnectError)) throw error;
  const mapped = CONNECT_EVENT_ERRORS[error.code] ?? { status: 500, code: "internal" };
  throw new CalendarEventRequestError(error.rawMessage, mapped.status, mapped.code);
}

async function eventRpc<T>(call: () => Promise<T>): Promise<T> {
  try {
    return await call();
  } catch (error) {
    throwCalendarEventError(error);
  }
}

const isNutritionKind = (value: unknown): value is NutritionKind => (NUTRITION_KINDS as readonly unknown[]).includes(value);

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
    && (value.event_kind === undefined || (value.event_kind === "personal" || isNutritionKind(value.event_kind)))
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
    && isNutritionKind(value.event_kind)
    && (value.recipe_id === undefined || typeof value.recipe_id === "string")
    && (value.recipe_revision === undefined || typeof value.recipe_revision === "string");
}

/** Format a protobuf Timestamp as the canonical RFC3339 instant the REST event used to return. */
function timestampString(value: Timestamp | undefined): string {
  if (!value) return "";
  const date = new Date(Number(value.seconds) * 1000);
  if (Number.isNaN(date.getTime())) return "";
  const base = date.toISOString().replace(/\.\d{3}Z$/, "Z");
  if (!value.nanos) return base;
  const fraction = String(value.nanos).padStart(9, "0").replace(/0+$/, "");
  return base.replace(/Z$/, `.${fraction}Z`);
}

function mealOriginOf(value: ProtoMealOrigin): MealOrigin {
  return {
    workspace_id: value.workspaceId,
    planned_date: value.plannedDate,
    slot: value.slot,
    purpose: value.purpose as MealOrigin["purpose"],
    plan_revision: value.planRevision,
    recipe_id: value.recipeId,
    recipe_revision: value.recipeRevision,
    ...(value.methodId ? { method_id: value.methodId } : {}),
    timezone: value.timezone,
  };
}

function nutritionOriginOf(value: ProtoNutritionOrigin): NutritionOrigin {
  return {
    contract_version: value.contractVersion as 1,
    workspace_id: value.workspaceId,
    source_event_id: value.sourceEventId,
    event_kind: value.eventKind as NutritionKind,
    plan_revision: value.planRevision,
    ...(value.recipeId ? { recipe_id: value.recipeId } : {}),
    ...(value.recipeRevision ? { recipe_revision: value.recipeRevision } : {}),
  };
}

function calendarEventOf(value: ProtoCalendarEvent | undefined): CalendarEvent {
  if (!value) throw invalidResponse();
  const created_at = timestampString(value.createdAt);
  const updated_at = timestampString(value.updatedAt);
  if (!created_at || !updated_at) throw invalidResponse();
  const event: CalendarEvent = {
    id: value.id,
    title: value.title,
    subject: value.subject,
    notes: value.notes,
    ...(value.location ? { location: value.location } : {}),
    ...(value.eventKind ? { event_kind: value.eventKind as CalendarEvent["event_kind"] } : {}),
    ...(value.mealOrigin ? { meal_origin: mealOriginOf(value.mealOrigin) } : {}),
    ...(value.nutritionOrigin ? { nutrition_origin: nutritionOriginOf(value.nutritionOrigin) } : {}),
    availability: value.availability as CalendarEvent["availability"],
    timezone: value.timezone,
    all_day: value.allDay,
    start_date: value.startDate,
    end_date_exclusive: value.endDateExclusive,
    start_at: value.startAt,
    end_at: value.endAt,
    provider: value.provider,
    provider_calendar_id: value.providerCalendarId,
    provider_event_id: value.providerEventId,
    occurrence_id: value.occurrenceId,
    revision: Number(value.revision),
    ...(value.canceled ? { canceled: true } : {}),
    created_at,
    updated_at,
  };
  if (!isCalendarEvent(event)) throw invalidResponse();
  return event;
}

function mealOriginMessage(origin: MealOrigin) {
  return {
    workspaceId: origin.workspace_id,
    plannedDate: origin.planned_date,
    slot: origin.slot,
    purpose: origin.purpose,
    planRevision: origin.plan_revision,
    recipeId: origin.recipe_id,
    recipeRevision: origin.recipe_revision,
    ...(origin.method_id ? { methodId: origin.method_id } : {}),
    timezone: origin.timezone,
  };
}

function nutritionOriginMessage(origin: NutritionOrigin) {
  return {
    contractVersion: origin.contract_version,
    workspaceId: origin.workspace_id,
    sourceEventId: origin.source_event_id,
    eventKind: origin.event_kind,
    planRevision: origin.plan_revision,
    ...(origin.recipe_id ? { recipeId: origin.recipe_id } : {}),
    ...(origin.recipe_revision ? { recipeRevision: origin.recipe_revision } : {}),
  };
}

function eventMessage(event: CalendarEventInput, id: string, origins: { mealOrigin?: MealOrigin; nutritionOrigin?: NutritionOrigin } = {}) {
  return {
    id,
    title: event.title,
    subject: event.subject,
    notes: event.notes,
    location: event.location ?? "",
    eventKind: event.event_kind ?? "",
    ...(origins.mealOrigin ? { mealOrigin: mealOriginMessage(origins.mealOrigin) } : {}),
    ...(origins.nutritionOrigin ? { nutritionOrigin: nutritionOriginMessage(origins.nutritionOrigin) } : {}),
    availability: event.availability,
    timezone: event.timezone,
    allDay: event.all_day,
    startDate: event.start_date,
    endDateExclusive: event.end_date_exclusive,
    startAt: event.start_at,
    endAt: event.end_at,
  };
}

export async function lookupCalendarEventByIdempotencyKey(key: string): Promise<CalendarEvent | null> {
  try {
    const response = await calendarClient.getEventCommandStatus({ idempotencyKey: key });
    return calendarEventOf(response.event);
  } catch (error) {
    if (error instanceof ConnectError && error.code === Code.NotFound) return null;
    throwCalendarEventError(error);
  }
}

export async function createCalendarEvent(event: CalendarEventInput, idempotencyKey: string, mealOrigin?: MealOrigin, nutritionOrigin?: NutritionOrigin): Promise<CalendarEvent> {
  const response = await eventRpc(() => calendarClient.createEvent({
    event: eventMessage(event, "", { mealOrigin, nutritionOrigin }),
    idempotencyKey,
  }));
  return calendarEventOf(response.event);
}

export async function getCalendarEvent(id: string): Promise<CalendarEvent> {
  const response = await eventRpc(() => calendarClient.getEvent({ eventId: id }));
  return calendarEventOf(response.event);
}

export async function listCalendarEvents(startLocalDate: string, endLocalDate: string): Promise<CalendarEvent[]> {
  const response = await eventRpc(() => calendarClient.listEvents({ startLocalDate, endLocalDate }));
  if (!Array.isArray(response.events)) throw invalidResponse();
  return response.events.map(calendarEventOf);
}

export async function updateCalendarEvent(id: string, event: CalendarEventInput, expectedRevision: number): Promise<CalendarEvent> {
  const response = await eventRpc(() => calendarClient.updateEvent({
    event: eventMessage(event, id, { nutritionOrigin: event.nutrition_origin }),
    expectedRevision: BigInt(expectedRevision),
  }));
  return calendarEventOf(response.event);
}

export async function setCalendarEventCanceled(event: CalendarEvent, canceled: boolean): Promise<void> {
  const response = await eventRpc(() => calendarClient.setEventCanceled({
    eventId: event.id,
    expectedRevision: BigInt(event.revision),
    canceled,
  }));
  calendarEventOf(response.event);
}

export async function fetchTodayAllocations(localDate = ""): Promise<ListTodayAllocationsResponse> { return calendarClient.listTodayAllocations({ localDate }); }
