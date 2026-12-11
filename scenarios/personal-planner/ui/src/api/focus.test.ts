import { create } from "@bufbuild/protobuf";
import type { Client } from "@connectrpc/connect";
import {
  ActualResponseSchema,
  ActualCorrectionSchema,
  ActualSchema,
  FocusService,
  FocusSessionResponseSchema,
  FocusSessionSchema,
  GetCurrentSessionResponseSchema,
  ListActualCorrectionsResponseSchema,
  ListActualsResponseSchema,
} from "@vrooli/proto-types/personal-planner/v1/focus/focus_pb";
import { afterEach, describe, expect, it, vi } from "vitest";

const client = vi.hoisted(() => ({
  getCurrentSession: vi.fn<Client<typeof FocusService>["getCurrentSession"]>(),
  startFocus: vi.fn<Client<typeof FocusService>["startFocus"]>(),
  pauseFocus: vi.fn<Client<typeof FocusService>["pauseFocus"]>(),
  startBreak: vi.fn<Client<typeof FocusService>["startBreak"]>(),
  resumeFocus: vi.fn<Client<typeof FocusService>["resumeFocus"]>(),
  endFocus: vi.fn<Client<typeof FocusService>["endFocus"]>(),
  listActuals: vi.fn<Client<typeof FocusService>["listActuals"]>(),
  listActualCorrections: vi.fn<Client<typeof FocusService>["listActualCorrections"]>(),
  recordManualActual: vi.fn<Client<typeof FocusService>["recordManualActual"]>(),
  correctActual: vi.fn<Client<typeof FocusService>["correctActual"]>(),
}));
vi.mock("@connectrpc/connect", () => ({ createClient: () => client }));

import { correctActual, endFocus, fetchActualCorrections, fetchFocusLedger, fetchCurrentFocus, fetchPauseReasons, fetchSessionNotes, pauseFocus, recordManualActual, recordPauseReason, resumeFocus, saveSessionNote, startBreak, startFocus } from "./focus";

afterEach(() => vi.clearAllMocks());

describe("focus API transport", () => {
  it("maps current and lifecycle calls through Connect", async () => {
    const session = create(FocusSessionSchema, { id: "s-1", revision: 1n });
    client.getCurrentSession.mockResolvedValue(create(GetCurrentSessionResponseSchema, { hasSession: true, session }));
    client.startFocus.mockResolvedValue(create(FocusSessionResponseSchema, { session }));
    client.pauseFocus.mockResolvedValue(create(FocusSessionResponseSchema, { session }));
    client.startBreak.mockResolvedValue(create(FocusSessionResponseSchema, { session }));
    client.resumeFocus.mockResolvedValue(create(FocusSessionResponseSchema, { session }));
    client.endFocus.mockResolvedValue(create(FocusSessionResponseSchema, { session }));
    expect(await fetchCurrentFocus()).toBe(session);
    expect(await startFocus({ workItemId: "w-1", title: "Draft", mode: "pomodoro", workSeconds: 1_500, breakSeconds: 300, cycleCount: 4, idempotencyKey: "start-1" })).toBe(session);
    expect(client.startFocus).toHaveBeenCalledWith({ workItemId: "w-1", title: "Draft", mode: "pomodoro", workSeconds: 1_500n, breakSeconds: 300n, cycleCount: 4n, idempotencyKey: "start-1" });
    await pauseFocus(session, { idempotencyKey: "pause-1", pauseReason: "rest" });
    await resumeFocus(session, "resume-1");
    await startBreak(session, "break-1");
    await endFocus(session, "end-1");
    expect(client.pauseFocus).toHaveBeenCalledWith({ sessionId: "s-1", expectedRevision: 1n, idempotencyKey: "pause-1", pauseReason: "rest" });
    expect(client.resumeFocus).toHaveBeenCalledWith({ sessionId: "s-1", expectedRevision: 1n, idempotencyKey: "resume-1" });
    expect(client.startBreak).toHaveBeenCalledWith({ sessionId: "s-1", expectedRevision: 1n, idempotencyKey: "break-1" });
    expect(client.endFocus).toHaveBeenCalledWith({ sessionId: "s-1", expectedRevision: 1n, idempotencyKey: "end-1" });
  });

  it("returns no current session honestly", async () => {
    client.getCurrentSession.mockResolvedValue(create(GetCurrentSessionResponseSchema, { hasSession: false }));
    expect(await fetchCurrentFocus()).toBeNull();
  });

  it("records, lists, and corrects manual actuals through Connect", async () => {
    const actual = create(ActualSchema, { id: "a-1", localDate: "2026-09-19", reportedMinutes: 45n, certainty: "user_reported_approximate", revision: 1n });
    client.listActuals.mockResolvedValue(create(ListActualsResponseSchema, { actuals: [actual], unconfirmedSessions: [] }));
    const correction = create(ActualCorrectionSchema, { id: "c-1", actualId: "a-1" });
    client.listActualCorrections.mockResolvedValue(create(ListActualCorrectionsResponseSchema, { corrections: [correction] }));
    client.recordManualActual.mockResolvedValue(create(ActualResponseSchema, { actual }));
    client.correctActual.mockResolvedValue(create(ActualResponseSchema, { actual }));
    expect(await fetchFocusLedger("2026-09-19")).toEqual({ actuals: [actual], unconfirmedSessions: [] });
    expect(await fetchActualCorrections({ localDate: "2026-09-19" })).toEqual([correction]);
    expect(await recordManualActual({ title: "Review", localDate: "2026-09-19", reportedMinutes: 45 })).toBe(actual);
    expect(await correctActual(actual, { reportedMinutes: 30, note: "Interrupted" })).toBe(actual);
    expect(client.recordManualActual).toHaveBeenCalledWith(expect.objectContaining({ reportedMinutes: 45n }));
    expect(client.correctActual).toHaveBeenCalledWith(expect.objectContaining({ id: "a-1", expectedRevision: 1n, reportedMinutes: 30n }));
  });

  it("persists and reads end-of-session notes through the REST seam", async () => {
    const fetchMock = vi.fn()
      .mockResolvedValueOnce(new Response(JSON.stringify({ session_id: "s-1", local_date: "2026-09-19", note: "Shipped the outline", updated_at: "2026-09-19T10:00:00Z" }), { status: 200 }))
      .mockResolvedValueOnce(new Response(JSON.stringify([{ session_id: "s-1", local_date: "2026-09-19", note: "Shipped the outline", updated_at: "2026-09-19T10:00:00Z" }]), { status: 200 }));
    vi.stubGlobal("fetch", fetchMock);
    await expect(saveSessionNote({ sessionId: "s/1", note: "Shipped the outline" })).resolves.toMatchObject({ sessionId: "s-1", note: "Shipped the outline" });
    await expect(fetchSessionNotes("2026-09-19")).resolves.toEqual([{ sessionId: "s-1", localDate: "2026-09-19", note: "Shipped the outline", updatedAt: "2026-09-19T10:00:00Z" }]);
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });

  it("persists and reads pause reasons through the REST seam", async () => {
    const fetchMock = vi.fn()
      .mockResolvedValueOnce(new Response(JSON.stringify({ id: "p-1", session_id: "s-1", local_date: "2026-09-19", reason: "distracted", recorded_at: "2026-09-19T10:00:00Z" }), { status: 200 }))
      .mockResolvedValueOnce(new Response(JSON.stringify([{ id: "p-1", session_id: "s-1", local_date: "2026-09-19", reason: "distracted", recorded_at: "2026-09-19T10:00:00Z" }]), { status: 200 }));
    vi.stubGlobal("fetch", fetchMock);
    await expect(recordPauseReason({ sessionId: "s/1", reason: "distracted" })).resolves.toMatchObject({ sessionId: "s-1", reason: "distracted" });
    await expect(fetchPauseReasons("2026-09-19")).resolves.toEqual([{ id: "p-1", sessionId: "s-1", localDate: "2026-09-19", reason: "distracted", recordedAt: "2026-09-19T10:00:00Z" }]);
  });
});
