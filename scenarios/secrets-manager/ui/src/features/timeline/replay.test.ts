import { lastNight } from "./replay";
import { describe, expect, it } from "vitest";
import type { AuditEvent } from "../../lib/passwordManagerApi";
import { JOIN_THRESHOLD, buildReplay, buildReplayForEvent, isRefused, verbForAction } from "./replay";
import type { Replay } from "./replay";

function event(overrides: Partial<AuditEvent> = {}): AuditEvent {
  return {
    id: "event-1",
    actor_id: "agent-echo",
    action: "item.reveal",
    outcome: "success",
    created_at: "2026-12-24T20:00:00Z",
    ...overrides,
  };
}

function stepAt(replay: Replay, index: number) {
  const step = replay.steps[index];
  if (!step) {
    throw new Error(`no step at ${index}`);
  }
  return step;
}

describe("the words of a replay", () => {
  // [REQ:SEC-REPLAY-001]
  it("says a known action in plain words, and opens up anything unlisted", () => {
    expect(verbForAction("item.reveal")).toBe("read a value");
    expect(verbForAction("grant.create")).toBe("was let in");
    expect(verbForAction("scenario.deploy")).toBe("scenario deploy");
  });

  // [REQ:SEC-REPLAY-001]
  it("calls a denied or failed outcome a refusal", () => {
    expect(isRefused(event({ outcome: "denied" }))).toBe(true);
    expect(isRefused(event({ outcome: "failure" }))).toBe(true);
    expect(isRefused(event({ outcome: "success" }))).toBe(false);
  });
});

describe("buildReplay", () => {
  // [REQ:SEC-REPLAY-001]
  it("goes from one thing to the next, in time order, and names the place", () => {
    const names = new Map([["item-1", "GitHub"]]);
    const replay = buildReplay(
      [
        event({ id: "b", created_at: "2026-12-24T21:00:00Z", item_id: "item-1" }),
        event({ id: "a", created_at: "2026-12-24T20:00:00Z", item_id: "item-1", action: "grant.create" }),
      ],
      names,
    );
    expect(replay.steps.map((step) => step.id)).toEqual(["a", "b"]);
    expect(stepAt(replay, 0).place).toBe("GitHub");
    expect(stepAt(replay, 0).verb).toBe("was let in");
    expect(replay.visits).toBe(2);
    expect(replay.refusals).toBe(0);
  });

  // [REQ:SEC-REPLAY-001]
  it("counts visits and refusals for 'That was the night'", () => {
    const replay = buildReplay(
      [event({ id: "1" }), event({ id: "2", outcome: "denied" }), event({ id: "3", outcome: "failure" })],
      new Map(),
    );
    expect(replay.visits).toBe(1);
    expect(replay.refusals).toBe(2);
  });

  // [REQ:SEC-REPLAY-001]
  it("keeps one step per visit on a short night", () => {
    const short = Array.from({ length: JOIN_THRESHOLD }, (_, index) =>
      event({ id: `e${index}`, item_id: "item-1" }),
    );
    expect(buildReplay(short, new Map()).steps).toHaveLength(JOIN_THRESHOLD);
  });

  // [REQ:SEC-REPLAY-001]
  it("joins visits by the same agent to the same place on a long night", () => {
    const long = Array.from({ length: JOIN_THRESHOLD + 1 }, (_, index) =>
      event({ id: `e${index}`, actor_id: "agent-echo", item_id: "item-1" }),
    );
    const replay = buildReplay(long, new Map([["item-1", "GitHub"]]));
    expect(replay.steps).toHaveLength(1);
    expect(stepAt(replay, 0).joined).toBe(JOIN_THRESHOLD + 1);
    expect(replay.visits).toBe(JOIN_THRESHOLD + 1);
  });

  // [REQ:SEC-REPLAY-001]
  it("keeps different agents or places apart even on a long night", () => {
    const events = [
      ...Array.from({ length: JOIN_THRESHOLD + 1 }, (_, index) =>
        event({ id: `a${index}`, actor_id: "agent-echo", item_id: "item-1" }),
      ),
      event({ id: "other", actor_id: "agent-nova", item_id: "item-2" }),
    ];
    const replay = buildReplay(events, new Map());
    expect(replay.steps).toHaveLength(2);
    expect(replay.steps.map((step) => step.joined)).toEqual([JOIN_THRESHOLD + 1, 1]);
  });

  // [REQ:SEC-REPLAY-001]
  it("shows only one event when a line is played on its own", () => {
    const replay = buildReplayForEvent(
      event({ id: "solo", item_id: "item-1" }),
      new Map([["item-1", "Stripe"]]),
    );
    expect(replay.steps).toHaveLength(1);
    expect(stepAt(replay, 0).place).toBe("Stripe");
    expect(replay.visits).toBe(1);
  });
});

it("cuts last night at 6pm and 8am in local time", () => {
  const times = ["2026-12-24T17:59", "2026-12-24T18:00", "2026-12-25T07:59", "2026-12-25T08:00"];
  const events = times.map((created_at) => ({ created_at }) as AuditEvent);
  expect(lastNight(events, new Date("2026-12-25T12:00"))).toEqual(events.slice(1, 3));
});
