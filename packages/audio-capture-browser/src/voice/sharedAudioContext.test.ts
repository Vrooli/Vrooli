import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  armIdleSuspend,
  closeSharedAudioContext,
  ensureRunningSharedAudioContext,
  getSharedAudioContext,
  holdSharedAudioContext,
  keepAudioContextAwake,
  suspendSharedAudioContext,
} from "./sharedAudioContext";

class Context {
  state = "running";
  resume = vi.fn(() => { this.state = "running"; return Promise.resolve(); });
  suspend = vi.fn(() => { this.state = "suspended"; return Promise.resolve(); });
  close = vi.fn(() => { this.state = "closed"; return Promise.resolve(); });
}
beforeEach(() => { vi.useFakeTimers(); vi.stubGlobal("AudioContext", Context); });
afterEach(() => { closeSharedAudioContext(); vi.useRealTimers(); vi.unstubAllGlobals(); });
describe("continuous audio ownership", () => {
  it("keeps duplex playback alive when another capture path goes idle", () => {
    const context = getSharedAudioContext();
    const release = holdSharedAudioContext();
    armIdleSuspend(); vi.advanceTimersByTime(2000);
    expect(context.state).toBe("running");
    release(); vi.advanceTimersByTime(2000);
    expect(context.state).toBe("suspended");
  });
  it("waits for all owners and releases each hold idempotently", () => {
    const context = getSharedAudioContext();
    const first = holdSharedAudioContext(), second = holdSharedAudioContext();
    first(); first(); armIdleSuspend(); vi.advanceTimersByTime(2000);
    expect(context.state).toBe("running");
    second(); vi.advanceTimersByTime(2000);
    expect(context.state).toBe("suspended");
  });
  it("permits immediate background suspension even while a hold exists", () => {
    const context = getSharedAudioContext(), release = holdSharedAudioContext();
    suspendSharedAudioContext(); expect(context.state).toBe("suspended"); release();
  });
});

describe("shared audio context lifecycle", () => {
  it.each(["closed", "interrupted"])("reuses one context and rebuilds after %s", (terminalState) => {
    const initial = getSharedAudioContext() as unknown as Context;
    expect(getSharedAudioContext()).toBe(initial);
    initial.state = terminalState;
    const fresh = getSharedAudioContext() as unknown as Context;
    expect(fresh).not.toBe(initial);
    closeSharedAudioContext();
    expect(fresh.close).toHaveBeenCalledOnce();
    expect(() => closeSharedAudioContext()).not.toThrow();
    expect(getSharedAudioContext()).not.toBe(fresh);
  });

  it("resumes an existing context and rebuilds when resume cannot recover it", async () => {
    const initial = getSharedAudioContext() as unknown as Context;
    initial.state = "suspended";
    expect(await ensureRunningSharedAudioContext()).toBe(initial);
    expect(initial.resume).toHaveBeenCalledOnce();
    initial.state = "suspended";
    initial.resume.mockResolvedValue(undefined);
    const warning = vi.spyOn(console, "warn").mockImplementation(() => {});
    try {
      const fresh = await ensureRunningSharedAudioContext();
      expect(fresh).not.toBe(initial);
      expect(fresh.state).toBe("running");
      expect(initial.close).toHaveBeenCalledOnce();
      expect(getSharedAudioContext()).toBe(fresh);
    } finally {
      warning.mockRestore();
    }
  });

  it("only arms an idle timer for a running context and cancels it on activity", () => {
    const context = getSharedAudioContext() as unknown as Context;
    context.state = "suspended";
    armIdleSuspend(100);
    expect(vi.getTimerCount()).toBe(0);
    context.state = "running";
    armIdleSuspend(100);
    keepAudioContextAwake();
    vi.advanceTimersByTime(150);
    expect(context.suspend).not.toHaveBeenCalled();
    armIdleSuspend(100);
    vi.advanceTimersByTime(99);
    expect(context.suspend).not.toHaveBeenCalled();
    vi.advanceTimersByTime(1);
    expect(context.suspend).toHaveBeenCalledOnce();
  });
});
