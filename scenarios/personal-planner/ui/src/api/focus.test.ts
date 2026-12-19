import { create } from "@bufbuild/protobuf";
import type { Client } from "@connectrpc/connect";
import {
  ActualResponseSchema,
  ActualSchema,
  FocusService,
  FocusSessionResponseSchema,
  FocusSessionSchema,
  GetCurrentSessionResponseSchema,
} from "@vrooli/proto-types/personal-planner/v1/focus/focus_pb";
import { afterEach, describe, expect, it, vi } from "vitest";

const client = vi.hoisted(() => ({
  getCurrentSession: vi.fn<Client<typeof FocusService>["getCurrentSession"]>(),
  startFocus: vi.fn<Client<typeof FocusService>["startFocus"]>(),
  pauseFocus: vi.fn<Client<typeof FocusService>["pauseFocus"]>(),
  startBreak: vi.fn<Client<typeof FocusService>["startBreak"]>(),
  resumeFocus: vi.fn<Client<typeof FocusService>["resumeFocus"]>(),
  endFocus: vi.fn<Client<typeof FocusService>["endFocus"]>(),
  recordManualActual: vi.fn<Client<typeof FocusService>["recordManualActual"]>(),
}));
vi.mock("@connectrpc/connect", () => ({ createClient: () => client }));

import { endFocus, fetchCurrentFocus, fetchPauseReasons, pauseFocus, recordManualActual, recordPauseReason, resumeFocus, startBreak, startFocus } from "./focus";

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

  it("records a manual actual through Connect", async () => {
    const actual = create(ActualSchema, { id: "a-1", localDate: "2026-09-19", reportedMinutes: 45n, certainty: "user_reported_approximate", revision: 1n });
    client.recordManualActual.mockResolvedValue(create(ActualResponseSchema, { actual }));
    expect(await recordManualActual({ title: "Review", localDate: "2026-09-19", reportedMinutes: 45 })).toBe(actual);
    expect(client.recordManualActual).toHaveBeenCalledWith(expect.objectContaining({ reportedMinutes: 45n, certainty: "user_reported_approximate" }));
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
