import { describe, expect, it } from "vitest";
import { alreadyDelivered, MAX_HANDOFF_CHARS, outcomeOf, parseHandoff, type Delivery, type SourceRecord } from "./handoff";

/** Nooch's handoff, as mealCalendar.ts prepHandoffURL builds it. */
const prep = {
  schemaVersion: 1,
  source: { appId: "nutrition-planner", objectType: "meal_prep", objectId: "meal-7", sourceRevision: "plan-1", sequence: 1 },
  title: "Meal preparation", kind: "human_work", attention: "exclusive",
  effort: { originalEstimateMinutes: 45, remaining: { centralMinutes: 45 }, basis: "source" },
  timing: { preferredLocalDate: "2026-12-20" },
  constraints: { version: "plan-1", validatedAt: "2026-12-18T17:00:00Z", validUntil: "2026-12-21T17:00:00Z", allowedActions: ["reserve_prep"] },
};
/** And its withdrawal (prepWithdrawalURL). */
const withdrawal = { schemaVersion: 1, source: { ...prep.source, sourceRevision: "plan-2", sequence: 2 }, removed: true };

const fragment = (envelope: unknown) => `#${new URLSearchParams({ "source-intent": typeof envelope === "string" ? envelope : JSON.stringify(envelope) })}`;
const NOOCH = "?source=nutrition-planner";

function ready(search: string, hash: string): Delivery {
  const h = parseHandoff(search, hash);
  if (h.status !== "ready") throw new Error(`expected a delivery, got ${JSON.stringify(h)}`);
  return h.delivery;
}

describe("parseHandoff", () => {
  it("is nothing without a fragment", () => {
    expect(parseHandoff(NOOCH, "")).toEqual({ status: "none" });
    expect(parseHandoff("", "#other=1")).toEqual({ status: "none" });
  });

  it("reads Nooch's prep with its own delivery key and the intent exactly as sent", () => {
    const d = ready(NOOCH, fragment({ idempotencyKey: "meal-7:plan-1", intent: prep }));
    expect(d).toMatchObject({ source: "nutrition-planner", key: "meal-7:plan-1", objectType: "meal_prep", objectId: "meal-7", sequence: 1,
      removed: false, title: "Meal preparation", minutes: 45, date: "2026-12-20" });
    expect(d.intent).toEqual(prep);
  });

  it("reads a withdrawal", () => {
    expect(ready(NOOCH, fragment({ idempotencyKey: "meal-7:plan-2", intent: withdrawal }))).toMatchObject({ removed: true, sequence: 2, title: undefined });
  });

  it("refuses damaged JSON, a source mismatch and a missing key, as the old page did", () => {
    expect(parseHandoff(NOOCH, fragment("{"))).toEqual({ status: "invalid", source: "nutrition-planner", problem: "unreadable" });
    expect(parseHandoff(NOOCH, fragment({ idempotencyKey: "k", intent: { ...prep, source: ["nutrition-planner"] } }))).toMatchObject({ problem: "wrongSource" });
    expect(parseHandoff(NOOCH, fragment({ idempotencyKey: "k", intent: { ...prep, source: { ...prep.source, appId: "another-source" } } })))
      .toMatchObject({ problem: "wrongSource" });
    expect(parseHandoff(NOOCH, fragment({ intent: prep }))).toMatchObject({ problem: "noKey" });
  });

  it("refuses apps that do not hand over by link, and oversized links unread", () => {
    expect(parseHandoff("?source=agent-manager", fragment({ idempotencyKey: "k", intent: prep }))).toMatchObject({ problem: "unsupported" });
    expect(parseHandoff(NOOCH, fragment("x".repeat(MAX_HANDOFF_CHARS + 1)))).toMatchObject({ problem: "tooLong" });
  });
});

describe("outcomes", () => {
  const d = ready(NOOCH, fragment({ idempotencyKey: "meal-7:plan-1", intent: prep }));
  const gone = ready(NOOCH, fragment({ idempotencyKey: "meal-7:plan-2", intent: withdrawal }));
  const rec = (over: Partial<SourceRecord> = {}): SourceRecord => ({
    id: "e1", state: "pending", sequence: 1, objectType: "meal_prep", objectId: "meal-7", occurrenceKey: "", ...over,
  });
  const held = { date: "2026-12-20", start: 600, minutes: 45 };

  it("a delivered prep waits in the Inbox, or shows its booked time", () => {
    expect(outcomeOf(d, rec())).toEqual({ kind: "waiting" });
    expect(outcomeOf(d, rec({ state: "scheduled", allocationId: "a1", reservation: held }))).toEqual({ kind: "scheduled", ...held });
  });

  it("a withdrawal with a booked time keeps it held until you free it", () => {
    expect(outcomeOf(gone, rec({ state: "needs_review", sequence: 2, allocationId: "a1", allocationRevision: 3, reservation: held })))
      .toEqual({ kind: "removedHeld", ...held, id: "e1", revision: 3 });
    expect(outcomeOf(gone, rec({ state: "withdrawn", sequence: 2 }))).toEqual({ kind: "removed" });
  });

  it("knows a link already delivered, or superseded, without writing", () => {
    expect(alreadyDelivered(d, [])).toBeNull();
    expect(alreadyDelivered(gone, [rec()])).toBeNull();
    expect(alreadyDelivered(d, [rec()])).toEqual({ kind: "waiting" });
    expect(alreadyDelivered(d, [rec({ sequence: 2, state: "withdrawn" })])).toEqual({ kind: "newer" });
    expect(alreadyDelivered(d, [rec({ objectId: "meal-8" })])).toBeNull();
  });
});
