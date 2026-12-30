import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { Code, ConnectError, type Client } from "@connectrpc/connect";
import {
  CalendarEventSchema,
  CalendarService,
  CreateEventResponseSchema,
  GetEventCommandStatusResponseSchema,
  GetEventResponseSchema,
  ListEventsResponseSchema,
  ListTodayAllocationsResponseSchema,
  MealOriginSchema,
  NutritionOriginSchema,
  SetEventCanceledResponseSchema,
  UpdateEventResponseSchema,
} from "@vrooli/proto-types/personal-planner/v1/calendar/calendar_pb";
import { afterEach, describe, expect, it, vi } from "vitest";

const client = vi.hoisted(() => ({
  listTodayAllocations: vi.fn<Client<typeof CalendarService>["listTodayAllocations"]>(),
  getEventCommandStatus: vi.fn<Client<typeof CalendarService>["getEventCommandStatus"]>(),
  createEvent: vi.fn<Client<typeof CalendarService>["createEvent"]>(),
  getEvent: vi.fn<Client<typeof CalendarService>["getEvent"]>(),
  listEvents: vi.fn<Client<typeof CalendarService>["listEvents"]>(),
  updateEvent: vi.fn<Client<typeof CalendarService>["updateEvent"]>(),
  setEventCanceled: vi.fn<Client<typeof CalendarService>["setEventCanceled"]>(),
}));
vi.mock("@connectrpc/connect", async (importOriginal) => ({
  ...await importOriginal<typeof import("@connectrpc/connect")>(),
  createClient: () => client,
}));

import { fetchTodayAllocations } from "./calendar";
import type { CalendarEvent, CalendarEventInput, CalendarEventRequestError } from "./calendar";

afterEach(() => { vi.unstubAllGlobals(); vi.clearAllMocks(); });

const allDayEventInput: CalendarEventInput = {
  title: "Synthetic trip", subject: "owner", notes: "", availability: "busy", timezone: "America/New_York",
  all_day: true, start_date: "2026-10-04", end_date_exclusive: "2026-10-07", start_at: "", end_at: "",
};

const wireEvent = (over: MessageInitShape<typeof CalendarEventSchema> = {}) => create(CalendarEventSchema, {
  id: "event-1", title: "Synthetic trip", subject: "owner", notes: "", eventKind: "personal",
  availability: "busy", timezone: "America/New_York", allDay: true,
  startDate: "2026-10-04", endDateExclusive: "2026-10-07", startAt: "", endAt: "",
  provider: "native", providerCalendarId: "", providerEventId: "", occurrenceId: "",
  revision: 2n, canceled: false,
  createdAt: { seconds: 1790856000n, nanos: 0 }, updatedAt: { seconds: 1790856000n, nanos: 0 },
  ...over,
} as MessageInitShape<typeof CalendarEventSchema>);

const mappedEvent: CalendarEvent = {
  ...allDayEventInput, id: "event-1", event_kind: "personal", provider: "native", provider_calendar_id: "",
  provider_event_id: "", occurrence_id: "", revision: 2, created_at: "2026-10-01T12:00:00Z", updated_at: "2026-10-01T12:00:00Z",
};

describe("calendar API transport", () => {
  it("preserves typed owner rejection status and code", async () => {
    client.createEvent.mockRejectedValueOnce(new ConnectError("verified calendar event owner required", Code.Unauthenticated));
    const { createCalendarEvent } = await import("./calendar");
    await expect(createCalendarEvent(allDayEventInput, "owner-key")).rejects.toMatchObject({
      name: "CalendarEventRequestError", status: 401, code: "unauthenticated", message: "verified calendar event owner required",
    } satisfies Partial<CalendarEventRequestError>);
  });

  it("keeps transport failures distinguishable from HTTP owner rejection", async () => {
    const transportFailure = new TypeError("Failed to fetch");
    client.createEvent.mockRejectedValueOnce(transportFailure);
    const { createCalendarEvent } = await import("./calendar");
    await expect(createCalendarEvent(allDayEventInput, "owner-key")).rejects.toBe(transportFailure);
  });

  it("looks up, lists, gets, creates, revision-edits and cancels native events through typed Connect", async () => {
    const event = wireEvent();
    const fetchSpy = vi.fn();
    vi.stubGlobal("fetch", fetchSpy);
    client.getEventCommandStatus
      .mockRejectedValueOnce(new ConnectError("not found", Code.NotFound))
      .mockResolvedValueOnce(create(GetEventCommandStatusResponseSchema, { event }));
    client.listEvents.mockResolvedValueOnce(create(ListEventsResponseSchema, { events: [event] }));
    client.getEvent.mockResolvedValueOnce(create(GetEventResponseSchema, { event }));
    client.createEvent.mockResolvedValueOnce(create(CreateEventResponseSchema, { event }));
    client.updateEvent.mockResolvedValueOnce(create(UpdateEventResponseSchema, { event }));
    client.setEventCanceled.mockResolvedValueOnce(create(SetEventCanceledResponseSchema, {
      event: wireEvent({ canceled: true, revision: 3n }),
    }));
    const {
      createCalendarEvent, getCalendarEvent, listCalendarEvents, lookupCalendarEventByIdempotencyKey,
      setCalendarEventCanceled, updateCalendarEvent,
    } = await import("./calendar");

    expect(await lookupCalendarEventByIdempotencyKey("missing-key")).toBeNull();
    expect(await lookupCalendarEventByIdempotencyKey("synthetic-key")).toEqual(mappedEvent);
    expect(await listCalendarEvents("2026-10-04", "2026-10-04")).toEqual([mappedEvent]);
    expect(await getCalendarEvent("event-1")).toEqual(mappedEvent);
    expect(await createCalendarEvent(allDayEventInput, "synthetic-key")).toEqual(mappedEvent);
    expect(await updateCalendarEvent("event-1", allDayEventInput, 1)).toEqual(mappedEvent);
    await expect(setCalendarEventCanceled(mappedEvent, true)).resolves.toBeUndefined();

    expect(client.getEventCommandStatus.mock.calls).toEqual([
      [{ idempotencyKey: "missing-key" }],
      [{ idempotencyKey: "synthetic-key" }],
    ]);
    expect(client.listEvents).toHaveBeenCalledWith({ startLocalDate: "2026-10-04", endLocalDate: "2026-10-04" });
    expect(client.getEvent).toHaveBeenCalledWith({ eventId: "event-1" });
    expect(client.createEvent).toHaveBeenCalledWith({
      idempotencyKey: "synthetic-key",
      event: {
        id: "", title: "Synthetic trip", subject: "owner", notes: "", location: "", eventKind: "",
        availability: "busy", timezone: "America/New_York", allDay: true,
        startDate: "2026-10-04", endDateExclusive: "2026-10-07", startAt: "", endAt: "",
      },
    });
    expect(client.updateEvent).toHaveBeenCalledWith({
      expectedRevision: 1n,
      event: {
        id: "event-1", title: "Synthetic trip", subject: "owner", notes: "", location: "", eventKind: "",
        availability: "busy", timezone: "America/New_York", allDay: true,
        startDate: "2026-10-04", endDateExclusive: "2026-10-07", startAt: "", endAt: "",
      },
    });
    expect(client.setEventCanceled).toHaveBeenCalledWith({ eventId: "event-1", expectedRevision: 2n, canceled: true });
    expect(fetchSpy).not.toHaveBeenCalled();
  });

  it("maps origins, event kind, location and canonical timestamps from the typed wire", async () => {
    const nutritionOrigin = create(NutritionOriginSchema, {
      contractVersion: 1, workspaceId: "home", sourceEventId: "meal:2026-12-21:dinner", eventKind: "meal",
      planRevision: "12", recipeId: "tofu", recipeRevision: "4",
    });
    const mealOrigin = create(MealOriginSchema, {
      workspaceId: "home", plannedDate: "2026-12-21", slot: "dinner", purpose: "cook",
      planRevision: "7", recipeId: "tofu", recipeRevision: "4", methodId: "", timezone: "America/New_York",
    });
    const mealEvent = wireEvent({
      id: "event-meal", title: "Dinner", eventKind: "meal", location: "Kitchen",
      allDay: false, startDate: "", endDateExclusive: "", startAt: "2026-12-21T23:00:00Z", endAt: "2026-12-21T23:45:00Z",
      createdAt: { seconds: 1790856000n, nanos: 123000000 }, updatedAt: { seconds: 1790856000n, nanos: 0 },
      nutritionOrigin,
    });
    const prepEvent = wireEvent({ id: "event-prep", title: "Prep", eventKind: "prep", mealOrigin });
    client.listEvents.mockResolvedValueOnce(create(ListEventsResponseSchema, { events: [mealEvent, prepEvent] }));
    const { listCalendarEvents } = await import("./calendar");
    const events = await listCalendarEvents("2026-12-21", "2026-12-21");
    expect(events[0]).toMatchObject({
      id: "event-meal", event_kind: "meal", location: "Kitchen",
      created_at: "2026-10-01T12:00:00.123Z", updated_at: "2026-10-01T12:00:00Z",
      nutrition_origin: {
        contract_version: 1, workspace_id: "home", source_event_id: "meal:2026-12-21:dinner", event_kind: "meal",
        plan_revision: "12", recipe_id: "tofu", recipe_revision: "4",
      },
    });
    expect(events[1]).toMatchObject({
      id: "event-prep", event_kind: "prep",
      meal_origin: {
        workspace_id: "home", planned_date: "2026-12-21", slot: "dinner", purpose: "cook",
        plan_revision: "7", recipe_id: "tofu", recipe_revision: "4", timezone: "America/New_York",
      },
    });
    expect(events[1]?.meal_origin).not.toHaveProperty("method_id");
  });

  it("sends create and update provenance through the generated request fields", async () => {
    const nutritionOrigin = {
      contract_version: 1 as const, workspace_id: "home", source_event_id: "meal:2026-12-21:dinner", event_kind: "meal" as const,
      plan_revision: "12", recipe_id: "tofu", recipe_revision: "4",
    };
    const mealOrigin = {
      workspace_id: "home", planned_date: "2026-12-21", slot: "dinner", purpose: "cook" as const,
      plan_revision: "7", recipe_id: "tofu", recipe_revision: "4", timezone: "America/New_York",
    };
    const event = wireEvent({ eventKind: "meal", nutritionOrigin: create(NutritionOriginSchema, {
      contractVersion: 1, workspaceId: "home", sourceEventId: "meal:2026-12-21:dinner", eventKind: "meal",
      planRevision: "12", recipeId: "tofu", recipeRevision: "4",
    }) });
    client.createEvent
      .mockResolvedValueOnce(create(CreateEventResponseSchema, { event }))
      .mockResolvedValueOnce(create(CreateEventResponseSchema, { event: wireEvent({ eventKind: "cook" }) }));
    client.updateEvent.mockResolvedValueOnce(create(UpdateEventResponseSchema, { event }));
    const { createCalendarEvent, updateCalendarEvent } = await import("./calendar");
    const mealInput: CalendarEventInput = { ...allDayEventInput, event_kind: "meal" };

    await createCalendarEvent(mealInput, "meal-key", undefined, nutritionOrigin);
    await createCalendarEvent({ ...allDayEventInput, event_kind: "cook" }, "prep-key", mealOrigin);
    await updateCalendarEvent("event-1", { ...mealInput, nutrition_origin: nutritionOrigin }, 2);

    expect(client.createEvent.mock.calls[0]?.[0]).toMatchObject({
      idempotencyKey: "meal-key",
      event: { eventKind: "meal", nutritionOrigin: {
        contractVersion: 1, workspaceId: "home", sourceEventId: "meal:2026-12-21:dinner", eventKind: "meal",
        planRevision: "12", recipeId: "tofu", recipeRevision: "4",
      } },
    });
    expect(client.createEvent.mock.calls[0]?.[0].event).not.toHaveProperty("mealOrigin");
    expect(client.createEvent.mock.calls[1]?.[0]).toMatchObject({
      idempotencyKey: "prep-key",
      event: { eventKind: "cook", mealOrigin: {
        workspaceId: "home", plannedDate: "2026-12-21", slot: "dinner", purpose: "cook",
        planRevision: "7", recipeId: "tofu", recipeRevision: "4", timezone: "America/New_York",
      } },
    });
    expect(client.updateEvent.mock.calls[0]?.[0]).toMatchObject({
      expectedRevision: 2n,
      event: { id: "event-1", eventKind: "meal", nutritionOrigin: {
        contractVersion: 1, workspaceId: "home", sourceEventId: "meal:2026-12-21:dinner", eventKind: "meal",
        planRevision: "12", recipeId: "tofu", recipeRevision: "4",
      } },
    });
  });

  it("surfaces calendar event revision conflicts instead of retrying a stale edit", async () => {
    const message = "calendar event changed from revision 1 to 2; reload before editing";
    client.updateEvent.mockRejectedValueOnce(new ConnectError(message, Code.Aborted));
    const { updateCalendarEvent } = await import("./calendar");
    await expect(updateCalendarEvent("event-1", allDayEventInput, 1)).rejects.toMatchObject({
      name: "CalendarEventRequestError", status: 409, code: "aborted", message,
    } satisfies Partial<CalendarEventRequestError>);
  });

  it("rejects malformed event receipts", async () => {
    client.updateEvent.mockResolvedValueOnce(create(UpdateEventResponseSchema, {
      event: create(CalendarEventSchema, { id: "event-1" }),
    }));
    const { updateCalendarEvent } = await import("./calendar");
    await expect(updateCalendarEvent("event-1", allDayEventInput, 1)).rejects.toMatchObject({ status: 502, code: "invalid_response" });
  });

  it("reads accepted allocations", async () => {
    const response = create(ListTodayAllocationsResponseSchema, { plannedMinutes: 45, allocations: [] });
    client.listTodayAllocations.mockResolvedValueOnce(response);
    expect(await fetchTodayAllocations()).toBe(response);
    expect(client.listTodayAllocations).toHaveBeenCalledWith({ localDate: "" });
  });
});
