import { describe, expect, it, vi } from "vitest";
import type { Input } from "../api/surfaces";
import { pointer } from "./inputs";
import { InputQueue } from "./inputQueue";

const move = (x: number) => pointer("move", { x, y: 4 }, { width: 800, height: 600 });
const down = pointer("down", { x: 1, y: 4 }, { width: 800, height: 600 });
const up = pointer("up", { x: 3, y: 4 }, { width: 800, height: 600 });

describe("ordered input", () => {
  it("coalesces only adjacent moves, never a press or release", async () => {
    const received: Input[] = [];
    const queue = new InputQueue((input) => {
      received.push(input);
      return Promise.resolve();
    }, vi.fn());
    [down, move(1), move(2), up, move(3), move(4)].forEach((input) => queue.push(input));
    await queue.idle();
    expect(received).toEqual([down, move(2), up, move(4)]);
  });
  it("drops superseded held state when a controller disconnects", async () => {
    const received: Input[] = [];
    const queue = new InputQueue((input) => {
      received.push(input);
      return Promise.resolve();
    }, vi.fn());
    queue.push(down);
    queue.push({ type: "controller", buttons: ["A"], duration_ms: 140 });
    queue.push({ type: "controller", buttons: ["A", "B"], duration_ms: 140 });
    queue.push({ type: "clear" });
    await queue.idle();
    expect(received).toEqual([down, { type: "clear" }]);
  });
  it("finishes only the in-flight hold if the pad is released behind other input", async () => {
    const hold: Input = { type: "controller", buttons: ["A"], duration_ms: 250 };
    const received: Input[] = [];
    const queue = new InputQueue((input) => {
      received.push(input);
      return Promise.resolve();
    }, vi.fn());
    [hold, hold, down, hold, up].forEach((input) => queue.push(input));
    queue.push({ type: "clear" });
    await queue.idle();
    expect(received).toEqual([hold, down, up, { type: "clear" }]);
  });
  it("cancels queued effects immediately on release", async () => {
    const apply = vi.fn(() => Promise.resolve());
    const queue = new InputQueue(apply, vi.fn());
    queue.push(down);
    queue.push(move(3));
    queue.close();
    expect(queue.push(up)).toBe(false);
    await queue.idle();
    expect(apply).toHaveBeenCalledTimes(1);
  });
  it("never retries a failed effect or sends commands left behind it", async () => {
    const apply = vi.fn().mockRejectedValue(new Error("lost receipt"));
    const failure = vi.fn();
    const queue = new InputQueue(apply, failure);
    queue.push(down);
    queue.push(up);
    await queue.idle();
    expect(apply).toHaveBeenCalledTimes(1);
    expect(failure).toHaveBeenCalledTimes(1);
  });
});
