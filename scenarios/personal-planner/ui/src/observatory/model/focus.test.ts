import { describe, expect, it } from "vitest";
import { focusElapsed, focusFigures, type FocusSnapshot } from "./focus";

const base: FocusSnapshot = { state: "running", working: true, activeSeconds: 600, segmentStartedAt: 1_000, serverNow: 1_120, receivedAtMs: 50_000, capSeconds: 0 };

describe("focus clock", () => {
  it("adds the open segment and the time since the reply to the banked seconds", () => {
    expect(focusElapsed(base, 50_000)).toBe(720);
    expect(focusElapsed(base, 80_500)).toBe(750);
  });

  it("stands still while paused, whatever the local clock says", () => {
    const paused = { ...base, state: "paused" as const, working: false, segmentStartedAt: 0 };
    expect(focusElapsed(paused, 50_000)).toBe(600);
    expect(focusElapsed(paused, 9_999_999)).toBe(600);
  });

  it("ignores a local clock that runs behind the reply", () => {
    expect(focusElapsed(base, 10_000)).toBe(720);
  });

  it("stops a countdown session at its cap, as the server does", () => {
    expect(focusElapsed({ ...base, capSeconds: 700 }, 80_000)).toBe(700);
  });

  it("counts down from the target and turns to overtime past it", () => {
    expect(focusFigures(1_800, 3_600)).toEqual({ elapsed: 1_800, remaining: 1_800, over: false, progress: 0.5 });
    expect(focusFigures(3_660, 3_600)).toEqual({ elapsed: 3_660, remaining: -60, over: true, progress: 1 });
    expect(focusFigures(90, null)).toEqual({ elapsed: 90, remaining: null, over: false, progress: 0 });
  });
});
