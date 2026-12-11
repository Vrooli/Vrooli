import { create } from "@bufbuild/protobuf";
import type { Client } from "@connectrpc/connect";
import {
  AllocationSchema,
  ApplyAllocationProposalResponseSchema,
  ApplyScheduleProposalResponseSchema,
  CalendarService,
  CarryForwardAllocationResponseSchema,
  CreateAllocationResponseSchema,
  CreateRoutineResponseSchema,
  ListAllocationsResponseSchema,
  ListRoutineOccurrencesResponseSchema,
  ListRoutinesResponseSchema,
  ListTodayAllocationsResponseSchema,
  PlacementProposalSchema,
  PreviewAllocationResponseSchema,
  PreviewScheduleResponseSchema,
  RescheduleRoutineOccurrenceResponseSchema,
  RoutineOccurrenceSchema,
  RoutineSchema,
  SchedulePreviewJobResponseSchema,
  SchedulePreviewJobSchema,
  ScheduleProposalSchema,
  SkipRoutineOccurrenceResponseSchema,
} from "@vrooli/proto-types/personal-planner/v1/calendar/calendar_pb";
import { afterEach, describe, expect, it, vi } from "vitest";

const client = vi.hoisted(() => ({
  listTodayAllocations: vi.fn<Client<typeof CalendarService>["listTodayAllocations"]>(),
  listAllocations: vi.fn<Client<typeof CalendarService>["listAllocations"]>(),
  createAllocation: vi.fn<Client<typeof CalendarService>["createAllocation"]>(),
  previewAllocation: vi.fn<Client<typeof CalendarService>["previewAllocation"]>(),
  applyAllocationProposal: vi.fn<Client<typeof CalendarService>["applyAllocationProposal"]>(),
  previewSchedule: vi.fn<Client<typeof CalendarService>["previewSchedule"]>(),
  applyScheduleProposal: vi.fn<Client<typeof CalendarService>["applyScheduleProposal"]>(),
  carryForwardAllocation: vi.fn<Client<typeof CalendarService>["carryForwardAllocation"]>(),
  listRoutines: vi.fn<Client<typeof CalendarService>["listRoutines"]>(),
  createRoutine: vi.fn<Client<typeof CalendarService>["createRoutine"]>(),
  listRoutineOccurrences: vi.fn<Client<typeof CalendarService>["listRoutineOccurrences"]>(),
  skipRoutineOccurrence: vi.fn<Client<typeof CalendarService>["skipRoutineOccurrence"]>(),
  rescheduleRoutineOccurrence: vi.fn<Client<typeof CalendarService>["rescheduleRoutineOccurrence"]>(),
  startSchedulePreview: vi.fn<Client<typeof CalendarService>["startSchedulePreview"]>(),
  getSchedulePreviewJob: vi.fn<Client<typeof CalendarService>["getSchedulePreviewJob"]>(),
  cancelSchedulePreviewJob: vi.fn<Client<typeof CalendarService>["cancelSchedulePreviewJob"]>(),
}));
vi.mock("@connectrpc/connect", () => ({ createClient: () => client }));

import { applyAllocationProposal, applyScheduleProposal, cancelSchedulePreviewJob, carryForwardAllocation, createAllocation, createRoutine, fetchAllocations, fetchRoutineOccurrences, fetchRoutines, fetchSchedulePreviewJob, fetchTodayAllocations, previewAllocation, previewSchedule, rescheduleRoutineOccurrence, skipRoutineOccurrence, startSchedulePreview } from "./calendar";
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

  it("lists, creates, reopens, and revision-edits native events through the scenario API", async () => {
    const event: CalendarEvent = {
      ...allDayEventInput, id: "event-1", provider: "native", provider_calendar_id: "", provider_event_id: "",
      occurrence_id: "", revision: 2, created_at: "2026-10-01T12:00:00Z", updated_at: "2026-10-01T12:00:00Z",
    };
    const request = vi.fn<typeof fetch>()
      .mockResolvedValueOnce(new Response(JSON.stringify({ events: [event] }), { status: 200 }))
      .mockResolvedValueOnce(new Response(JSON.stringify(event), { status: 201 }))
      .mockResolvedValueOnce(new Response(JSON.stringify(event), { status: 200 }))
      .mockResolvedValueOnce(new Response(JSON.stringify(event), { status: 200 }));
    vi.stubGlobal("fetch", request);
    const { createCalendarEvent, fetchCalendarEvent, fetchCalendarEvents, updateCalendarEvent } = await import("./calendar");
    expect(await fetchCalendarEvents("2026-10-01", "2026-10-31")).toEqual([event]);
    expect(await createCalendarEvent(allDayEventInput, "synthetic-key")).toEqual(event);
    expect(await fetchCalendarEvent("event-1")).toEqual(event);
    expect(await updateCalendarEvent("event-1", allDayEventInput, 1)).toEqual(event);
    expect(request.mock.calls.map(([url]) => url)).toEqual([
      `${API_BASE}/api/v1/calendar/events?start_local_date=2026-10-01&end_local_date=2026-10-31`,
      `${API_BASE}/api/v1/calendar/events`,
      `${API_BASE}/api/v1/calendar/events/event-1`,
      `${API_BASE}/api/v1/calendar/events/event-1`,
    ]);
    const createBody = request.mock.calls[1]?.[1]?.body;
    const updateBody = request.mock.calls[3]?.[1]?.body;
    if (typeof createBody !== "string" || typeof updateBody !== "string") throw new Error("Expected JSON event commands");
    expect(JSON.parse(createBody)).toMatchObject({ idempotency_key: "synthetic-key", end_date_exclusive: "2026-10-07" });
    expect(JSON.parse(updateBody)).toMatchObject({ expected_revision: 1, start_date: "2026-10-04" });
  });

  it("surfaces calendar event revision conflicts instead of retrying a stale edit", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response("event changed; reload", { status: 409 })));
    const { updateCalendarEvent } = await import("./calendar");
    await expect(updateCalendarEvent("event-1", allDayEventInput, 1)).rejects.toThrow("event changed; reload");
  });

  it("rejects malformed event receipts", async () => {
    vi.stubGlobal("fetch", vi.fn<typeof fetch>().mockResolvedValueOnce(Response.json({ id: "event-1" })));
    const { fetchCalendarEvent } = await import("./calendar");
    await expect(fetchCalendarEvent("event-1")).rejects.toMatchObject({ status: 502, code: "invalid_response" });
  });

  it("reads accepted allocations", async () => {
    const response = create(ListTodayAllocationsResponseSchema, { plannedMinutes: 45, allocations: [] });
    client.listTodayAllocations.mockResolvedValueOnce(response);
    expect(await fetchTodayAllocations()).toBe(response);
    expect(client.listTodayAllocations).toHaveBeenCalledWith({ localDate: "" });
  });

  it("reads a target day's capacity and carries one allocation", async () => {
    const response = create(ListTodayAllocationsResponseSchema, { availableMinutes: 360, breathingRoomMinutes: 315, allocations: [] });
    const allocation = create(AllocationSchema, { id: "a-2", carriedFromId: "a-1" });
    client.listTodayAllocations.mockResolvedValueOnce(response);
    client.carryForwardAllocation.mockResolvedValueOnce(create(CarryForwardAllocationResponseSchema, { allocation }));
    expect(await fetchTodayAllocations("2026-09-22")).toBe(response);
    expect(client.listTodayAllocations).toHaveBeenCalledWith({ localDate: "2026-09-22" });
    expect(await carryForwardAllocation({ allocationId: "a-1", targetLocalDate: "2026-09-22", startMinutes: 660 })).toBe(allocation);
    expect(client.carryForwardAllocation).toHaveBeenCalledWith({ allocationId: "a-1", targetLocalDate: "2026-09-22", startMinutes: 660 });
    client.carryForwardAllocation.mockResolvedValueOnce(create(CarryForwardAllocationResponseSchema));
    await expect(carryForwardAllocation({ allocationId: "a-1", targetLocalDate: "2026-09-22", startMinutes: 660 })).rejects.toThrow("carried allocation was not returned");
  });

  it("reads an explicit local-date range", async () => {
    const response = create(ListAllocationsResponseSchema, { allocations: [] });
    client.listAllocations.mockResolvedValueOnce(response);
    expect(await fetchAllocations("2026-09-21", "2026-09-27")).toBe(response);
    expect(client.listAllocations).toHaveBeenCalledWith({ startLocalDate: "2026-09-21", endLocalDate: "2026-09-27" });
  });

  it("creates an allocation and rejects an empty response", async () => {
    const allocation = create(AllocationSchema, { id: "a-1" });
    client.createAllocation.mockResolvedValueOnce(create(CreateAllocationResponseSchema, { allocation }));
    expect(await createAllocation({ workItemId: "w-1", localDate: "2026-09-19", startMinutes: 600, durationMinutes: 45 })).toBe(allocation);
    expect(client.createAllocation).toHaveBeenCalledWith({ workItemId: "w-1", localDate: "2026-09-19", startMinutes: 600, durationMinutes: 45 });
    client.createAllocation.mockResolvedValueOnce(create(CreateAllocationResponseSchema));
    await expect(createAllocation({ workItemId: "w-1", localDate: "2026-09-19", startMinutes: 600, durationMinutes: 45 })).rejects.toThrow("allocation was not returned");
  });

  it("previews a placement and rejects an empty proposal", async () => {
    const proposal = create(PlacementProposalSchema, { state: "feasible", startMinutes: 615, durationMinutes: 45, reason: "Moved" });
    client.previewAllocation.mockResolvedValueOnce(create(PreviewAllocationResponseSchema, { proposal }));
    expect(await previewAllocation({ workItemId: "w-1", localDate: "2026-09-19", startMinutes: 600, durationMinutes: 45 })).toBe(proposal);
    expect(client.previewAllocation).toHaveBeenCalledWith({ workItemId: "w-1", localDate: "2026-09-19", startMinutes: 600, durationMinutes: 45 });
    client.previewAllocation.mockResolvedValueOnce(create(PreviewAllocationResponseSchema));
    await expect(previewAllocation({ workItemId: "w-1", localDate: "2026-09-19", startMinutes: 600, durationMinutes: 45 })).rejects.toThrow("placement proposal was not returned");
  });

  it("applies a proposal and rejects an empty allocation", async () => {
    const allocation = create(AllocationSchema, { id: "a-1" });
    client.applyAllocationProposal.mockResolvedValueOnce(create(ApplyAllocationProposalResponseSchema, { allocation }));
    expect(await applyAllocationProposal({ proposalId: "p-1", expectedRevision: 1n, idempotencyKey: "p-1:apply" })).toBe(allocation);
    expect(client.applyAllocationProposal).toHaveBeenCalledWith({ proposalId: "p-1", expectedRevision: 1n, idempotencyKey: "p-1:apply" });
    client.applyAllocationProposal.mockResolvedValueOnce(create(ApplyAllocationProposalResponseSchema));
    await expect(applyAllocationProposal({ proposalId: "p-1", expectedRevision: 1n, idempotencyKey: "p-1:apply" })).rejects.toThrow("applied allocation was not returned");
  });

  it("previews and applies a multi-item schedule proposal", async () => {
    const proposal = create(ScheduleProposalSchema, { id: "sp-1", state: "partial", horizonEnd: "2026-09-25", baseRevision: 2n, placements: [{ workItemId: "w-1", localDate: "2026-09-21", state: "feasible" }] });
    const allocations = [create(AllocationSchema, { id: "a-1" })];
    client.previewSchedule.mockResolvedValueOnce(create(PreviewScheduleResponseSchema, { proposal }));
    client.applyScheduleProposal.mockResolvedValueOnce(create(ApplyScheduleProposalResponseSchema, { allocations }));
    const previewInput = { localDate: "2026-09-19", startMinutes: 540, horizonDays: 7, workItemIds: ["w-1", "w-2"] };
    const applyInput = { proposalId: "sp-1", expectedRevision: 2n, idempotencyKey: "sp-1:apply", selectedWorkItemIds: ["w-1"] };
    expect(await previewSchedule(previewInput)).toBe(proposal);
    expect(await applyScheduleProposal(applyInput)).toEqual(allocations);
    expect(client.previewSchedule).toHaveBeenCalledWith(previewInput);
    expect(client.applyScheduleProposal).toHaveBeenCalledWith(applyInput);
    client.previewSchedule.mockResolvedValueOnce(create(PreviewScheduleResponseSchema));
    await expect(previewSchedule({ localDate: "2026-09-19", startMinutes: 540, workItemIds: ["w-1"] })).rejects.toThrow("schedule proposal was not returned");
  });

  it("starts, restores, and cancels background previews through Calendar", async () => {
    const input = { localDate: "2026-12-02", startMinutes: 540, horizonDays: 90, workItemIds: ["w-1"], requestKey: crypto.randomUUID() };
    const queued = create(SchedulePreviewJobSchema, { id: "job-1", state: "queued" });
    const canceled = create(SchedulePreviewJobSchema, { id: "job-1", state: "canceled" });
    const signal = new AbortController().signal;
    client.startSchedulePreview.mockResolvedValueOnce(create(SchedulePreviewJobResponseSchema, { job: queued })).mockResolvedValueOnce(create(SchedulePreviewJobResponseSchema));
    client.getSchedulePreviewJob.mockResolvedValueOnce(create(SchedulePreviewJobResponseSchema, { job: queued })).mockResolvedValueOnce(create(SchedulePreviewJobResponseSchema));
    client.cancelSchedulePreviewJob.mockResolvedValueOnce(create(SchedulePreviewJobResponseSchema, { job: canceled })).mockResolvedValueOnce(create(SchedulePreviewJobResponseSchema));

    await expect(startSchedulePreview(input)).resolves.toEqual(queued);
    expect(client.startSchedulePreview).toHaveBeenCalledWith(input);
    await expect(fetchSchedulePreviewJob(signal)).resolves.toEqual(queued);
    expect(client.getSchedulePreviewJob).toHaveBeenCalledWith({}, { signal });
    await expect(fetchSchedulePreviewJob()).resolves.toBeNull();
    await expect(cancelSchedulePreviewJob("job-1")).resolves.toEqual(canceled);
    expect(client.cancelSchedulePreviewJob).toHaveBeenCalledWith({ jobId: "job-1" });
    await expect(startSchedulePreview(input)).rejects.toThrow("schedule preview job was not returned");
    await expect(cancelSchedulePreviewJob("job-1")).rejects.toThrow("schedule preview job was not returned");
  });

  it("reads, creates, and expands routines", async () => {
    const routine = create(RoutineSchema, { id: "routine-1", kind: "flexible" });
    const occurrence = create(RoutineOccurrenceSchema, { routineId: "routine-1", localDate: "2026-09-21" });
    client.listRoutines.mockResolvedValueOnce(create(ListRoutinesResponseSchema, { routines: [routine] }));
    client.createRoutine.mockResolvedValueOnce(create(CreateRoutineResponseSchema, { routine }));
    client.listRoutineOccurrences.mockResolvedValueOnce(create(ListRoutineOccurrencesResponseSchema, { occurrences: [occurrence] }));
    expect(await fetchRoutines()).toEqual([routine]);
    expect(await createRoutine({ title: "Runs", kind: "flexible", timezone: "UTC", startDate: "2026-09-21", endDate: "", weekdays: [1, 3, 5], startMinute: 540, durationMinutes: 30, frequencyPerWeek: 2 })).toBe(routine);
    expect(await fetchRoutineOccurrences("2026-09-21", "2026-09-27")).toEqual([occurrence]);
    expect(client.listRoutineOccurrences).toHaveBeenCalledWith({ startLocalDate: "2026-09-21", endLocalDate: "2026-09-27" });
  });

  it("skips one occurrence and rejects a false response", async () => {
    client.skipRoutineOccurrence.mockResolvedValueOnce(create(SkipRoutineOccurrenceResponseSchema, { skipped: true }));
    await expect(skipRoutineOccurrence({ routineId: "routine-1", localDate: "2026-09-23", expectedRevision: 1n })).resolves.toBeUndefined();
    expect(client.skipRoutineOccurrence).toHaveBeenCalledWith({ routineId: "routine-1", localDate: "2026-09-23", expectedRevision: 1n });
    client.skipRoutineOccurrence.mockResolvedValueOnce(create(SkipRoutineOccurrenceResponseSchema, { skipped: false }));
    await expect(skipRoutineOccurrence({ routineId: "routine-1", localDate: "2026-09-23", expectedRevision: 1n })).rejects.toThrow("not skipped");
  });

  it("reschedules one occurrence and rejects a false response", async () => {
    client.rescheduleRoutineOccurrence.mockResolvedValueOnce(create(RescheduleRoutineOccurrenceResponseSchema, { rescheduled: true }));
    await expect(rescheduleRoutineOccurrence({ routineId: "routine-1", localDate: "2026-09-23", startMinute: 570, expectedRevision: 1n })).resolves.toBeUndefined();
    expect(client.rescheduleRoutineOccurrence).toHaveBeenCalledWith({ routineId: "routine-1", localDate: "2026-09-23", startMinute: 570, expectedRevision: 1n });
    client.rescheduleRoutineOccurrence.mockResolvedValueOnce(create(RescheduleRoutineOccurrenceResponseSchema, { rescheduled: false }));
    await expect(rescheduleRoutineOccurrence({ routineId: "routine-1", localDate: "2026-09-23", startMinute: 570, expectedRevision: 1n })).rejects.toThrow("not rescheduled");
  });

  it("sends an explicit carry-forward reason through the governed REST seam", async () => {
    vi.stubGlobal("fetch", vi.fn<typeof fetch>().mockResolvedValueOnce(Response.json({
      id: "a-2", work_item_id: "w-1", title: "Write", source_label: "Planner", local_date: "2026-09-22",
      state: "accepted", carried_from_id: "a-1", start_minutes: 660, duration_minutes: 45,
    })));
    await expect(carryForwardAllocation({ allocationId: "a-1", targetLocalDate: "2026-09-22", startMinutes: 660, reasonCode: "underestimated" }))
      .resolves.toMatchObject({ id: "a-2", workItemId: "w-1", carriedFromId: "a-1", startMinutes: 660, durationMinutes: 45 });
    expect(fetch).toHaveBeenCalledWith(`${API_BASE}/api/v1/calendar/carry-forward`, expect.objectContaining({ method: "POST", body: JSON.stringify({ allocation_id: "a-1", target_local_date: "2026-09-22", start_minutes: 660, reason_code: "underestimated" }) }));
  });
});
