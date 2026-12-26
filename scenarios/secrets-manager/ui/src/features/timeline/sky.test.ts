import { describe, expect, it } from "vitest";
import type { ReplayStep } from "./replay";
import { skyForStep } from "./sky";

const STEPS: ReplayStep[] = [
  { id: "a", actor: "agent-echo", placeId: "item-1", place: "GitHub", verb: "was let in", refused: false, at: "2026-12-24T20:00:00Z", joined: 1, says: "" },
  { id: "b", actor: "agent-nova", placeId: "item-2", place: "Stripe", verb: "read a value", refused: true, at: "2026-12-24T21:00:00Z", joined: 1, says: "" }
];

describe("the sky at that hour", () => {
  // [REQ:SEC-PICTURE-004]
  it("gives a planet to every agent that moved, and lights the one in this step", () => {
    const sky = skyForStep(STEPS, 0, "fly");
    expect(sky?.planets.map((planet) => planet.id).sort()).toEqual(["agent-echo", "agent-nova"]);
    expect(sky?.planets.find((planet) => planet.id === "agent-echo")?.active).toBe(true);
    expect(sky?.planets.find((planet) => planet.id === "agent-nova")?.active).toBe(false);
  });

  // [REQ:SEC-PICTURE-004]
  it("carries the beat, the place, the refusal and the joined count", () => {
    expect(skyForStep(STEPS, 1, "door")).toMatchObject({ actor: "agent-nova", place: "Stripe", phase: "door", refused: true, joined: 1 });
  });

  // [REQ:SEC-PICTURE-004]
  it("keeps a planet's place fixed by who it is, whatever the order of the night", () => {
    const first = skyForStep(STEPS, 0, "fly");
    const reversed = skyForStep([...STEPS].reverse(), 0, "fly");
    expect(first?.planets.find((planet) => planet.id === "agent-echo")?.angle).toBe(reversed?.planets.find((planet) => planet.id === "agent-echo")?.angle);
  });

  // [REQ:SEC-PICTURE-004]
  it("has no sky past the end", () => {
    expect(skyForStep(STEPS, 5, "fly")).toBeNull();
    expect(skyForStep([], 0, "fly")).toBeNull();
  });
});
