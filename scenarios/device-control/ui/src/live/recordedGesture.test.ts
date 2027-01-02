import { describe, expect, it } from "vitest";
import type { RecordedAction } from "../api/surfaces";
import { diagramFrames, recordedGesture } from "./recordedGesture";

const swipe: RecordedAction = {
  seq: 1, at: "2026-12-01T10:00:01Z", action: "swipe",
  width: 320, height: 640, x: 160, y: 520, x2: 0, y2: 170,
};
const hidden = { ...swipe, redacted: true, key: "never copy" };

describe("recorded gesture diagrams", () => {
  it("passes only the geometry and action to the renderer", () => {
    const size = { width: 320, height: 640 };
    expect(recordedGesture({ ...swipe, selector: "omit", key: "omit", url: "omit" })).toEqual({
      size, event: { kind: "swipe", at: { x: 160, y: 520 }, to: { x: 0, y: 170 }, size },
    });
    for (const step of [
      hidden, { ...swipe, width: undefined }, { ...swipe, x2: undefined },
      { ...swipe, x: 320 }, { ...swipe, y2: -1 }, { ...swipe, action: "type" },
    ]) expect(recordedGesture(step)).toBeNull();
  });

  it("leaves a blank space for a hidden step using only a known visible viewport", () => {
    expect(diagramFrames([hidden])).toEqual([undefined]);
    const frames = diagramFrames([hidden, swipe, { ...hidden, width: 240 }]);
    expect(frames[0]).toEqual({ size: { width: 320, height: 640 } });
    expect(frames[2]).toEqual(frames[0]);
    expect(frames[2]?.event).toBeUndefined();
    expect(frames[1]?.event?.to).toEqual({ x: 0, y: 170 });
  });
});
