import { afterEach, expect, it, vi } from "vitest";

import { applySourcePlacement, getSourceCapabilities, getSourceIntent, getSourceIntents, previewSourcePlacement, type SourceIntentEntry } from "./sourceIntake";

const entry: SourceIntentEntry = {
  id: "source-1", state: "marker", workItemId: "work-1",
  intent: {
    schemaVersion: 1, kind: "marker", title: "Review callback",
    source: { appId: "agent-work", objectId: "run-1", objectType: "run_marker", sourceRevision: "v1", sequence: 1 },
    timing: { zone: "UTC", eligibleWindows: [{ start: "2030-05-02T09:00:00Z", end: "2030-05-02T17:00:00Z" }] },
    constraints: { version: "v1", validatedAt: "2030-05-01T09:00:00Z", validUntil: "2030-05-05T09:00:00Z", allowedActions: null },
  },
};
const slot = { localDate: "2030-05-02", startMinutes: 540, durationMinutes: 30, digest: "a".repeat(64) };

afterEach(() => vi.unstubAllGlobals());

it("keeps literal source projections and rejects a different source or record on exact lookup", async () => {
  vi.stubGlobal("fetch", vi.fn()
    .mockResolvedValueOnce(Response.json([entry]))
    .mockResolvedValueOnce(Response.json(entry))
    .mockResolvedValueOnce(Response.json({ ...entry, id: "other" }))
    .mockResolvedValueOnce(Response.json([entry])));
  await expect(getSourceIntents("agent-work")).resolves.toEqual([entry]);
  await expect(getSourceIntent("agent-work", entry.id)).resolves.toEqual(entry);
  await expect(getSourceIntent("agent-work", entry.id)).rejects.toMatchObject({ code: "invalid_response" });
  await expect(getSourceIntents("agent-manager")).rejects.toMatchObject({ code: "invalid_response" });
});

it("rejects malformed capability lists and date fields before they reach rendering", async () => {
  vi.stubGlobal("fetch", vi.fn()
    .mockResolvedValueOnce(Response.json([{ id: "agent-work", allowedActions: null }]))
    .mockResolvedValueOnce(Response.json([{ ...entry, intent: { ...entry.intent, timing: { zone: "broken/timezone" } } }]))
    .mockResolvedValueOnce(Response.json([{ ...entry, intent: {
      ...entry.intent, timing: { ...entry.intent.timing, eligibleWindows: [{ start: "bad", end: "bad" }] },
    } }])));
  await expect(getSourceCapabilities()).rejects.toMatchObject({ code: "invalid_response", status: 502 });
  await expect(getSourceIntents("agent-work")).rejects.toMatchObject({ code: "invalid_response" });
  await expect(getSourceIntents("agent-work")).rejects.toMatchObject({ code: "invalid_response" });
});

it("accepts a civil Nooch meal date without inferring a timezone for other source timing", async () => {
  const prep: SourceIntentEntry = {
    ...entry, state: "pending", intent: {
      ...entry.intent, kind: "human_work",
      source: { ...entry.intent.source, appId: "nutrition-planner", objectType: "meal_prep" },
      timing: { preferredLocalDate: "2030-05-02" },
    },
  };
  const sourceWindow = { start: "2030-05-02T09:00:00Z", end: "2030-05-02T17:00:00Z" };
  const missingZone = { ...entry, intent: { ...entry.intent, timing: prep.intent.timing } };
  const unzonedWindow = { ...prep, intent: { ...prep.intent, timing: { ...prep.intent.timing, eligibleWindows: [sourceWindow] } } };
  vi.stubGlobal("fetch", vi.fn()
    .mockResolvedValueOnce(Response.json([prep]))
    .mockResolvedValueOnce(Response.json([missingZone]))
    .mockResolvedValueOnce(Response.json([unzonedWindow])));
  await expect(getSourceIntents("nutrition-planner")).resolves.toEqual([prep]);
  await expect(getSourceIntents("agent-work")).rejects.toMatchObject({ code: "invalid_response" });
  await expect(getSourceIntents("nutrition-planner")).rejects.toMatchObject({ code: "invalid_response" });
});

it("requires reviewed placement data and a matching reservation receipt", async () => {
  const applied: SourceIntentEntry = {
    ...entry, state: "scheduled", allocationId: "allocation", allocationRevision: 1,
    reservation: { ...slot, sourceRevision: "v1", constraintVersion: "v1", timezone: "UTC" },
  };
  vi.stubGlobal("fetch", vi.fn()
    .mockResolvedValueOnce(Response.json({ ...slot, startMinutes: 615 }))
    .mockResolvedValueOnce(Response.json(slot))
    .mockResolvedValueOnce(Response.json(entry))
    .mockResolvedValueOnce(Response.json(applied)));
  const request = { localDate: slot.localDate, startMinutes: slot.startMinutes };
  await expect(previewSourcePlacement(entry.id, request)).rejects.toMatchObject({ code: "invalid_response" });
  await expect(previewSourcePlacement(entry.id, request)).resolves.toEqual(slot);
  await expect(applySourcePlacement(entry.id, slot, "command")).rejects.toMatchObject({ code: "invalid_response" });
  await expect(applySourcePlacement(entry.id, slot, "command")).resolves.toEqual(applied);
});
