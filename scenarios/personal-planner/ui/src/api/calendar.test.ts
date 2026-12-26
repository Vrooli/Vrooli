import { create } from "@bufbuild/protobuf";
import type { Client } from "@connectrpc/connect";
import { CalendarService, ListTodayAllocationsResponseSchema } from "@vrooli/proto-types/personal-planner/v1/calendar/calendar_pb";
import { afterEach, describe, expect, it, vi } from "vitest";

const client = vi.hoisted(() => ({
  listTodayAllocations: vi.fn<Client<typeof CalendarService>["listTodayAllocations"]>(),
}));
vi.mock("@connectrpc/connect", () => ({ createClient: () => client }));

import { fetchTodayAllocations } from "./calendar";
import type { CalendarEvent, CalendarEventInput, CalendarEventRequestError } from "./calendar";
import { API_BASE } from "./client";

afterEach(() => { vi.unstubAllGlobals(); vi.clearAllMocks(); });

const allDayEventInput: CalendarEventInput = {
  title: "Synthetic trip", subject: "owner", notes: "", availability: "busy", timezone: "America/New_York",
  all_day: true, start_date: "2026-10-04", end_date_exclusive: "2026-10-07", start_at: "", end_at: "",
};

describe("calendar API transport", () => {
  it("preserves typed owner rejection status and code", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(JSON.stringify({ code: "unauthenticated", message: "verified calendar event owner required" }), { status: 401, headers: { "Content-Type": "application/json" } })));
    const { createCalendarEvent } = await import("./calendar");
    await expect(createCalendarEvent(allDayEventInput, "owner-key")).rejects.toMatchObject({
      name: "CalendarEventRequestError", status: 401, code: "unauthenticated", message: "verified calendar event owner required",
    } satisfies Partial<CalendarEventRequestError>);
  });

  it("keeps transport failures distinguishable from HTTP owner rejection", async () => {
    const transportFailure = new TypeError("Failed to fetch");
    vi.stubGlobal("fetch", vi.fn().mockRejectedValue(transportFailure));
    const { createCalendarEvent } = await import("./calendar");
    await expect(createCalendarEvent(allDayEventInput, "owner-key")).rejects.toBe(transportFailure);
  });

  it("looks up, creates, revision-edits and cancels native events through the scenario API", async () => {
    const event: CalendarEvent = {
      ...allDayEventInput, id: "event-1", provider: "native", provider_calendar_id: "", provider_event_id: "",
      occurrence_id: "", revision: 2, created_at: "2026-10-01T12:00:00Z", updated_at: "2026-10-01T12:00:00Z",
    };
    const request = vi.fn<typeof fetch>()
      .mockResolvedValueOnce(new Response("not found", { status: 404 }))
      .mockResolvedValueOnce(new Response(JSON.stringify(event), { status: 201 }))
      .mockResolvedValueOnce(new Response(JSON.stringify(event), { status: 200 }))
      .mockResolvedValueOnce(new Response(JSON.stringify({ ...event, canceled: true }), { status: 200 }));
    vi.stubGlobal("fetch", request);
    const { createCalendarEvent, lookupCalendarEventByIdempotencyKey, setCalendarEventCanceled, updateCalendarEvent } = await import("./calendar");
    expect(await lookupCalendarEventByIdempotencyKey("synthetic-key")).toBeNull();
    expect(await createCalendarEvent(allDayEventInput, "synthetic-key")).toEqual(event);
    expect(await updateCalendarEvent("event-1", allDayEventInput, 1)).toEqual(event);
    await setCalendarEventCanceled(event, true);
    expect(request.mock.calls.map(([url]) => url)).toEqual([
      `${API_BASE}/api/v1/calendar/event-commands/synthetic-key`,
      `${API_BASE}/api/v1/calendar/events`,
      `${API_BASE}/api/v1/calendar/events/event-1`,
      `${API_BASE}/api/v1/calendar/events/event-1/cancel`,
    ]);
    const bodies = request.mock.calls.slice(1).map(([, init]) => init?.body);
    if (!bodies.every((body): body is string => typeof body === "string")) throw new Error("Expected JSON event commands");
    expect(JSON.parse(bodies[0]!)).toMatchObject({ idempotency_key: "synthetic-key", end_date_exclusive: "2026-10-07" });
    expect(JSON.parse(bodies[1]!)).toMatchObject({ expected_revision: 1, start_date: "2026-10-04" });
    expect(JSON.parse(bodies[2]!)).toEqual({ expected_revision: 2, canceled: true });
  });

  it("surfaces calendar event revision conflicts instead of retrying a stale edit", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response("event changed; reload", { status: 409 })));
    const { updateCalendarEvent } = await import("./calendar");
    await expect(updateCalendarEvent("event-1", allDayEventInput, 1)).rejects.toThrow("event changed; reload");
  });

  it("rejects malformed event receipts", async () => {
    vi.stubGlobal("fetch", vi.fn<typeof fetch>().mockResolvedValueOnce(Response.json({ id: "event-1" })));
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
