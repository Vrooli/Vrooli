import { afterEach, expect, it, vi } from "vitest";

import { getSourceIntents, releaseSourcePlacement, submitSourceIntent, type SourceIntentEntry } from "./sourceIntake";

const entry: SourceIntentEntry = {
  id: "source-1", state: "marker", workItemId: "work-1",
  intent: {
    schemaVersion: 1, kind: "marker", title: "Review callback",
    source: { appId: "agent-work", objectId: "run-1", objectType: "run_marker", sourceRevision: "v1", sequence: 1 },
    timing: { zone: "UTC", eligibleWindows: [{ start: "2030-05-02T09:00:00Z", end: "2030-05-02T17:00:00Z" }] },
    constraints: { version: "v1", validatedAt: "2030-05-01T09:00:00Z", validUntil: "2030-05-05T09:00:00Z", allowedActions: null },
  },
};
const slot = { localDate: "2030-05-02", startMinutes: 540, durationMinutes: 30 };

afterEach(() => vi.unstubAllGlobals());

it("keeps literal source projections and rejects another source's records", async () => {
  vi.stubGlobal("fetch", vi.fn()
    .mockResolvedValueOnce(Response.json([entry]))
    .mockResolvedValueOnce(Response.json([entry])));
  await expect(getSourceIntents("agent-work")).resolves.toEqual([entry]);
  await expect(getSourceIntents("agent-manager")).rejects.toMatchObject({ code: "invalid_response" });
});

it("rejects malformed date fields before they reach rendering", async () => {
  vi.stubGlobal("fetch", vi.fn()
    .mockResolvedValueOnce(Response.json([{ ...entry, intent: { ...entry.intent, timing: { zone: "broken/timezone" } } }]))
    .mockResolvedValueOnce(Response.json([{ ...entry, intent: {
      ...entry.intent, timing: { ...entry.intent.timing, eligibleWindows: [{ start: "bad", end: "bad" }] },
    } }])));
  await expect(getSourceIntents("agent-work")).rejects.toMatchObject({ code: "invalid_response", status: 502 });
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

it("submits an intent and requires a release receipt without a reservation", async () => {
  const held: SourceIntentEntry = {
    ...entry, state: "scheduled", allocationId: "allocation", allocationRevision: 1,
    reservation: { ...slot, sourceRevision: "v1", constraintVersion: "v1", timezone: "UTC" },
  };
  const request = vi.fn()
    .mockResolvedValueOnce(Response.json(entry))
    .mockResolvedValueOnce(Response.json(held))
    .mockResolvedValueOnce(Response.json(entry));
  vi.stubGlobal("fetch", request);
  await expect(submitSourceIntent(entry.intent, "submit-key")).resolves.toEqual(entry);
  await expect(releaseSourcePlacement(entry.id, 1, "release-key")).rejects.toMatchObject({ code: "invalid_response" });
  await expect(releaseSourcePlacement(entry.id, 1, "release-key")).resolves.toEqual(entry);
  const [, init] = request.mock.calls[0] as [string, RequestInit];
  expect(JSON.parse(init.body as string)).toEqual({ idempotencyKey: "submit-key", intent: entry.intent });
});
