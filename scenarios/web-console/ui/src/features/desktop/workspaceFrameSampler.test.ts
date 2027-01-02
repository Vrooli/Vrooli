import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { startWorkspaceFrameSampler } from "./workspaceFrameSampler";

describe("managed browser frame cadence", () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout", "performance"] });
    vi.spyOn(document, "hidden", "get").mockReturnValue(false);
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it("advances the next read immediately after applied input without starting competing captures", async () => {
    const owner = new AbortController();
    let finish!: (result: "unchanged") => void;
    const starts: number[] = [];
    const read = vi.fn(() => {
      starts.push(performance.now());
      return starts.length === 2
        ? new Promise<"unchanged">((resolve) => { finish = resolve; })
        : Promise.resolve("unchanged" as const);
    });
    const refresh = startWorkspaceFrameSampler(read, owner.signal);
    await vi.advanceTimersByTimeAsync(150);
    expect(starts).toEqual([0]);
    refresh();
    await vi.advanceTimersByTimeAsync(1);
    expect(starts).toEqual([0, 150]);
    refresh();
    await vi.advanceTimersByTimeAsync(190);
    expect(starts).toHaveLength(2);
    finish("unchanged");
    await vi.advanceTimersByTimeAsync(1);
    expect(starts).toEqual([0, 150, 341]);
    owner.abort();
    await vi.advanceTimersByTimeAsync(1000);
    expect(starts).toHaveLength(3);
  });

  it("backs off repeated capture failures and retries immediately when the network returns", async () => {
    const owner = new AbortController();
    const starts: number[] = [];
    startWorkspaceFrameSampler(async () => {
      starts.push(performance.now());
      return "failed";
    }, owner.signal);
    await vi.advanceTimersByTimeAsync(4000);
    expect(starts).toEqual([0, 500, 1500, 3500]);
    window.dispatchEvent(new Event("online"));
    await vi.advanceTimersByTimeAsync(1);
    expect(starts.at(-1)).toBe(4000);
    owner.abort();
  });

  it("stops polling in a hidden window and refreshes when it becomes visible", async () => {
    const owner = new AbortController();
    const read = vi.fn(async () => "changed" as const);
    startWorkspaceFrameSampler(read, owner.signal);
    await vi.advanceTimersByTimeAsync(200);
    expect(read).toHaveBeenCalledTimes(3);
    vi.spyOn(document, "hidden", "get").mockReturnValue(true);
    document.dispatchEvent(new Event("visibilitychange"));
    await vi.advanceTimersByTimeAsync(5000);
    expect(read).toHaveBeenCalledTimes(3);
    vi.spyOn(document, "hidden", "get").mockReturnValue(false);
    document.dispatchEvent(new Event("visibilitychange"));
    await vi.advanceTimersByTimeAsync(1);
    expect(read).toHaveBeenCalledTimes(4);
    owner.abort();
  });
});
