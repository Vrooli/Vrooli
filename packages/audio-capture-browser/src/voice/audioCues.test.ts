import { describe, it, expect, vi } from "vitest";
import { playRecordingStartCue, playRecordingStopCue, playRecordingFaultCue } from "./audioCues";

function recordingContext() {
  const started: Array<{ freq: number; at: number }> = [];
  const stopped: number[] = [];
  const envelopes: ReturnType<typeof vi.fn>[] = [];
  const gain = () => {
    const envelope = {
      setValueAtTime: vi.fn(),
      linearRampToValueAtTime: vi.fn(),
      exponentialRampToValueAtTime: vi.fn(),
    };
    envelopes.push(envelope.setValueAtTime);
    return { gain: envelope, connect: vi.fn(() => ({ connect: vi.fn() })) };
  };
  const ctx = {
    state: "running",
    currentTime: 0,
    destination: {},
    createOscillator: () => {
      const osc = {
        type: "sine",
        frequency: { value: 0 },
        connect: vi.fn(() => ({ connect: vi.fn() })),
        start: (at: number) => started.push({ freq: osc.frequency.value, at }),
        stop: (at: number) => stopped.push(at),
      };
      return osc;
    },
    createGain: gain,
    resume: vi.fn(),
  };
  return { ctx, started, stopped, envelopes };
}

async function flushCue() {
  await Promise.resolve();
  await Promise.resolve();
  await Promise.resolve();
}

async function capture(play: typeof playRecordingStartCue) {
  const { ctx, started, stopped, envelopes } = recordingContext();
  play({ getContext: () => ctx as unknown as AudioContext, keepAudioContextAwake: () => {} });
  await flushCue();
  expect(ctx.resume).not.toHaveBeenCalled();
  expect(stopped).toHaveLength(started.length);
  expect(envelopes).toHaveLength(started.length);
  for (const [index, tone] of started.entries()) {
    expect(stopped[index]).toBeGreaterThan(tone.at);
    expect(envelopes[index]).toHaveBeenCalled();
  }
  return started.sort((a, b) => a.at - b.at).map((s) => s.freq);
}

describe("voice audio cues", () => {
  it("rises to signal that capture started", async () => {
    expect(await capture(playRecordingStartCue)).toEqual([523, 659]);
  });

  it("falls to signal that capture stopped normally", async () => {
    expect(await capture(playRecordingStopCue)).toEqual([659, 523]);
  });

  it("waits until a suspended context has resumed before scheduling notes", async () => {
    const { ctx, started } = recordingContext();
    ctx.state = "suspended";
    let unblock!: () => void;
    ctx.resume.mockReturnValue(new Promise<void>((resolve) => { unblock = resolve; }));
    playRecordingStartCue({ getContext: () => ctx as unknown as AudioContext, keepAudioContextAwake: () => {} });
    await flushCue();
    expect(ctx.resume).toHaveBeenCalledOnce();
    expect(started).toEqual([]);
    unblock();
    await flushCue();
    expect(started.map((tone) => tone.freq)).toEqual([523, 659]);
  });

  it("handles an unavailable context without rejecting the user action", async () => {
    const getContext = vi.fn(() => { throw new Error("device gone"); });
    expect(() => playRecordingStartCue({ getContext, keepAudioContextAwake: () => {} })).not.toThrow();
    await flushCue();
    expect(getContext).toHaveBeenCalledOnce();
  });

  // Regression: a turn that ended on a provider fault used to play nothing at
  // all, on the grounds that the "done" chime would misreport a failure. It
  // does — but silence misreports it worse: the mic is dead, the countdown ring
  // is gone, and a speaker who is not watching the screen keeps talking. The
  // fault cue must be audible AND distinguishable from a normal stop.
  it("plays a distinct cue when capture ends on a fault", async () => {
    const fault = await capture(playRecordingFaultCue);
    expect(fault.length).toBeGreaterThan(0);
    expect(fault).not.toEqual(await capture(playRecordingStopCue));
    expect(fault).not.toEqual(await capture(playRecordingStartCue));
  });
});
