import { createClient } from "@connectrpc/connect";
import { CalendarService, type ListTodayAllocationsResponse } from "@vrooli/proto-types/personal-planner/v1/calendar/calendar_pb";

import { NUTRITION_KINDS, type MealOrigin, type NutritionKind, type NutritionOrigin } from "../observatory/model/nutritionOrigin";
import { API_BASE, plannerFetch, transport } from "./client";
import { isCount, isRecord, readResponseJson } from "./privateResponse";

export type CalendarEvent = {
  id: string;
  title: string;
  subject: string;
  notes: string;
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

const calendarClient = createClient(CalendarService, transport);
export async function setCalendarEventCanceled(event: CalendarEvent, canceled: boolean): Promise<void> {
  await eventRequest(`/api/v1/calendar/events/${encodeURIComponent(event.id)}/cancel`, isCalendarEvent, { method: "POST", body: JSON.stringify({ expected_revision: event.revision, canceled }) });
}
export async function fetchTodayAllocations(localDate = ""): Promise<ListTodayAllocationsResponse> { return calendarClient.listTodayAllocations({ localDate }); }
