import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { follow, pause } from "./follow";

const START = new Date(2026, 11, 25, 12).getTime();

describe("following the library", () => {
  beforeEach(() => { vi.useFakeTimers({ now: START }); });
  afterEach(() => { vi.useRealTimers(); });

  it("releases the abort listener after every pause or cancellation", async () => {
    const controller = new AbortController();
    const removed = vi.spyOn(controller.signal, "removeEventListener");
    const added = vi.spyOn(controller.signal, "addEventListener");
    const first = pause(500, controller.signal);
    await vi.advanceTimersByTimeAsync(500);
    await first;
    expect(removed).toHaveBeenCalledWith("abort", added.mock.calls[0]?.[1]);
    const second = pause(500, controller.signal);
    controller.abort();
    await second;
    await pause(500, controller.signal);
    expect(added).toHaveBeenCalledTimes(2);
    expect(removed).toHaveBeenCalledWith("abort", added.mock.calls[1]?.[1]);
    expect(vi.getTimerCount()).toBe(0);
  });

  /** Answers one question after another, and notes the second in which each was asked. */
  const listen = (answer: (last: string, nth: number) => Promise<{ revision: string; changed: boolean }>) => {
    const asked: number[] = [];
    const ended = new AbortController();
    const news = vi.fn(() => Promise.resolve());
    const done = follow("1", (last) => { asked.push((Date.now() - START) / 1000); return answer(last, asked.length); }, news, ended.signal);
    return { asked, news, done, end: async () => { ended.abort(); await vi.advanceTimersByTimeAsync(60_000); await done; } };
  };
  const after = async <T>(ms: number, value: T): Promise<T> => new Promise((give) => { setTimeout(() => { give(value); }, ms); });

  it("asks again at once after a quiet answer", async () => {
    const { asked, news, end } = listen((last) => after(10_000, { revision: last, changed: false }));
    await vi.advanceTimersByTimeAsync(35_000);
    expect(asked).toEqual([0, 10, 20, 30]);
    expect(news).not.toHaveBeenCalled();
    await end();
  });

  it("does not run hot when the library answers without waiting", async () => {
    const { asked, end } = listen((last) => Promise.resolve({ revision: last, changed: false }));
    await vi.advanceTimersByTimeAsync(3_500);
    expect(asked).toEqual([0, 1, 2, 3]);
    await end();
  });

  it("tells the news, and goes on from there", async () => {
    const from: string[] = [];
    const { news, end } = listen((last, nth) => { from.push(last); return after(2_000, { revision: String(nth + 1), changed: nth === 1 }); });
    await vi.advanceTimersByTimeAsync(3_000);
    expect(news).toHaveBeenCalledTimes(1);
    expect(from).toEqual(["1", "2"]);
    await end();
  });

  it("waits longer after each failure, and not at all once it is answered again", async () => {
    const { asked, end } = listen((last, nth) => (nth <= 4 ? Promise.reject(new Error("away")) : after(10_000, { revision: last, changed: false })));
    await vi.advanceTimersByTimeAsync(26_000);
    expect(asked).toEqual([0, 1, 3, 7, 15, 25]);
    await end();
  });

  it("never waits longer than a minute, and stops when nobody looks", async () => {
    const { asked, end } = listen(() => Promise.reject(new Error("away")));
    await vi.advanceTimersByTimeAsync(400_000);
    const gaps = asked.slice(1).map((at, i) => at - (asked[i] ?? 0));
    expect(Math.max(...gaps)).toBe(60);
    const count = asked.length;
    await end();
    await vi.advanceTimersByTimeAsync(120_000);
    expect(asked).toHaveLength(count);
  });
});
