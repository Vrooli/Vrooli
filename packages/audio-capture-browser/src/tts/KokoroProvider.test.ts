import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { KokoroProvider } from "./KokoroProvider";

class FakeAudio extends EventTarget {
  static last: FakeAudio | null = null;
  src = "";
  muted = false;
  paused = true;
  currentTime = 0;
  duration = NaN;
  playbackRate = 1;
  volume = 1;
  play = vi.fn().mockResolvedValue(undefined);
  pause = vi.fn(() => { this.paused = true; });
  load = vi.fn();
  removeAttribute = vi.fn(() => { this.src = ""; });
  constructor() { super(); FakeAudio.last = this; }
}

const blob = () => new Blob([new Uint8Array([1])], { type: "audio/mpeg" });
const metrics = { requestId: "test", synthStartMs: 0, totalChars: 1 };

beforeEach(() => {
  FakeAudio.last = null;
  vi.stubGlobal("Audio", FakeAudio);
  Object.defineProperty(URL, "createObjectURL", { configurable: true, value: vi.fn(() => "blob:test") });
  Object.defineProperty(URL, "revokeObjectURL", { configurable: true, value: vi.fn() });
});

afterEach(() => {
  delete (URL as typeof URL & { createObjectURL?: unknown }).createObjectURL;
  delete (URL as typeof URL & { revokeObjectURL?: unknown }).revokeObjectURL;
  vi.unstubAllGlobals();
});

describe("KokoroProvider", () => {
  it("requires an injected runtime and exposes rich playback capabilities", async () => {
    const provider = new KokoroProvider();
    expect(provider.capabilities).toEqual({
      canPause: true,
      canSeek: true,
      canAdjustSpeed: true,
      canAdjustVolume: true,
    });
    await expect(provider.speak("hello")).rejects.toThrow("runtime is not configured");
  });

  it("uses the injected synthesis runtime and completes after audio ends", async () => {
    const synthesizeWithMetrics = vi.fn().mockResolvedValue({ blob: blob(), metrics });
    const provider = new KokoroProvider({ synthesizeWithMetrics });
    const speaking = provider.speak("hello", { voice: "af_heart", rate: 1.1 });
    await vi.waitFor(() => expect(FakeAudio.last?.play).toHaveBeenCalled());
    FakeAudio.last?.dispatchEvent(new Event("ended"));
    await speaking;
    expect(synthesizeWithMetrics).toHaveBeenCalledWith(
      "hello",
      "af_heart",
      1.1,
      expect.any(AbortSignal),
      undefined,
    );
    expect(provider.isSpeaking).toBe(false);
  });

  it("continues a sequence after an isolated failed paragraph", async () => {
    const outcomes: string[] = [];
    const synthesizeWithMetrics = vi
      .fn()
      .mockRejectedValueOnce(new Error("first paragraph failed"))
      .mockResolvedValueOnce({ blob: new Blob(), metrics })
      .mockResolvedValueOnce({ blob: new Blob(), metrics });
    const provider = new KokoroProvider({ synthesizeWithMetrics });
    provider.onParagraphOutcome = ({ outcome }) => outcomes.push(outcome);
    await provider.speakSequence(["first", "second"]);
    expect(outcomes).toContain("retried");
    expect(provider.isSpeaking).toBe(false);
  });

  it("refuses to substitute a browser voice for a pinned local preset", async () => {
    const speak = vi.fn();
    vi.stubGlobal("speechSynthesis", { speak });
    const unavailable = new Error("the selected local voice is unavailable");
    const synthesizeWithMetrics = vi.fn().mockRejectedValue(unavailable);
    const provider = new KokoroProvider({ synthesizeWithMetrics });

    await expect(provider.speakSequence(["first", "second"], { voice: "local:kokoro:ff_siwis" }))
      .rejects.toBe(unavailable);
    expect(synthesizeWithMetrics.mock.calls.map(([text]) => text)).toEqual(["first", "first"]);
    expect(speak).not.toHaveBeenCalled();
  });

  it("synthesizes only one paragraph beyond the current playback position", async () => {
    const synthesizeWithMetrics = vi.fn().mockResolvedValue({ blob: blob(), metrics });
    let deliverHead: (audio: { blob: Blob; metrics: typeof metrics }) => void = () => {};
    synthesizeWithMetrics.mockImplementationOnce(() => new Promise((resolve) => { deliverHead = resolve; }));
    const provider = new KokoroProvider({ synthesizeWithMetrics });
    const audio = FakeAudio.last!;
    const reading = provider.speakSequence(["head", "next", "third", "tail"], { eventId: "reply" });
    try {
      expect(synthesizeWithMetrics.mock.calls.map(([text]) => text)).toEqual(["head"]);
      deliverHead({ blob: blob(), metrics });
      await vi.waitFor(() => expect(audio.play).toHaveBeenCalledTimes(1));
      expect(synthesizeWithMetrics.mock.calls.map(([text]) => text)).toEqual(["head", "next"]);

      audio.dispatchEvent(new Event("ended"));
      await vi.waitFor(() => expect(audio.play).toHaveBeenCalledTimes(2));
      expect(synthesizeWithMetrics.mock.calls.map(([text]) => text)).toEqual(["head", "next", "third"]);
      expect(synthesizeWithMetrics.mock.calls.map((call) => call[4]?.chunkIndex)).toEqual([0, 1, 2]);
    } finally {
      provider.stop();
      await expect(reading).rejects.toHaveProperty("name", "AbortError");
    }
    expect(synthesizeWithMetrics).toHaveBeenCalledTimes(3);
  });

  it("replays a batch of cached blobs without synthesis", async () => {
    const provider = new KokoroProvider({
      synthesizeWithMetrics: vi.fn(),
    });
    await provider.speakFromBlobs([new Blob(), new Blob()]);
    expect(provider.isSpeaking).toBe(false);
  });

  it("keeps the replacement synthesis active when the stopped turn settles", async () => {
    const signals = new Map<string, AbortSignal>();
    const synthesizeWithMetrics = vi.fn((text: string, _voice, _rate, signal: AbortSignal) => {
      signals.set(text, signal);
      return new Promise<{ blob: Blob; metrics: typeof metrics }>((resolve, reject) => {
        if (text === "replacement") {
          resolve({ blob: blob(), metrics });
        } else {
          signal.addEventListener("abort", () => reject(signal.reason), { once: true });
        }
      });
    });
    const provider = new KokoroProvider({ synthesizeWithMetrics });
    const prior = provider.speakSequence(["previous first", "previous second", "previous tail"]);
    const cancelled = expect(prior).rejects.toHaveProperty("name", "AbortError");
    provider.stop();
    const replacement = provider.speak("replacement");
    await cancelled;

    expect(signals.get("replacement")?.aborted).toBe(false);
    expect(signals.has("previous tail")).toBe(false);
    expect(provider.isSpeaking).toBe(true);
    FakeAudio.last?.dispatchEvent(new Event("ended"));
    await replacement;
    expect(provider.isSpeaking).toBe(false);
  });

  it("ignores a stale media play rejection after a cached track has been replaced", async () => {
    const provider = new KokoroProvider();
    const audio = FakeAudio.last!;
    let rejectPreviousPlay: (reason: unknown) => void = () => {};
    audio.play.mockImplementationOnce(() => new Promise((_resolve, reject) => {
      rejectPreviousPlay = reject;
    }));
    const prior = provider.speakFromBlob(blob());
    const cancelled = expect(prior).rejects.toHaveProperty("name", "AbortError");
    const replacement = provider.speakFromBlob(blob());
    rejectPreviousPlay(new Error("old media play failed"));
    await cancelled;

    expect(provider.isSpeaking).toBe(true);
    audio.dispatchEvent(new Event("ended"));
    await replacement;
    expect(provider.isSpeaking).toBe(false);
  });

  it("holds the next paragraph when paused during synthesis and plays it once on resume", async () => {
    let deliverNext: (audio: { blob: Blob; metrics: typeof metrics }) => void = () => {};
    const synthesizeWithMetrics = vi.fn()
      .mockResolvedValueOnce({ blob: blob(), metrics })
      .mockImplementationOnce(() => new Promise((resolve) => { deliverNext = resolve; }));
    const provider = new KokoroProvider({ synthesizeWithMetrics });
    const audio = FakeAudio.last!;
    const reading = provider.speakSequence(["first", "next"]);
    try {
      await vi.waitFor(() => expect(audio.play).toHaveBeenCalledTimes(1));
      audio.dispatchEvent(new Event("ended"));
      provider.pause();
      deliverNext({ blob: blob(), metrics });
      await vi.waitFor(() => expect(URL.createObjectURL).toHaveBeenCalledTimes(2));
      expect(provider.getPlaybackState().isPaused).toBe(true);
      expect(audio.play).toHaveBeenCalledTimes(1);

      provider.resume();
      expect(audio.play).toHaveBeenCalledTimes(2);
      audio.dispatchEvent(new Event("ended"));
      await reading;
      expect(synthesizeWithMetrics).toHaveBeenCalledTimes(2);
    } finally {
      provider.stop();
      await reading.catch(() => undefined);
    }
  });

  it("ignores a native play rejection caused by pause, then reports the successful resume once", async () => {
    const reportTTSPlayStart = vi.fn();
    const provider = new KokoroProvider({
      synthesizeWithMetrics: vi.fn().mockResolvedValue({ blob: blob(), metrics }),
      reportTTSPlayStart,
    });
    const audio = FakeAudio.last!;
    let rejectInterruptedPlay: (error: Error) => void = () => {};
    audio.play.mockImplementationOnce(() => new Promise((_resolve, reject) => {
      rejectInterruptedPlay = reject;
    }));
    const reading = provider.speak("first");
    const result = reading.then(() => "finished", (error: Error) => error.name);
    try {
      await vi.waitFor(() => expect(audio.play).toHaveBeenCalledTimes(1));
      provider.pause();
      provider.resume();
      rejectInterruptedPlay(new DOMException("Pause interrupted play", "AbortError"));
      await vi.waitFor(() => expect(reportTTSPlayStart).toHaveBeenCalledExactlyOnceWith(metrics));
      audio.dispatchEvent(new Event("ended"));
      await expect(result).resolves.toBe("finished");
    } finally {
      provider.stop();
      await result;
    }
  });

  it("settles a rejected resume through the same error path as the initial media play", async () => {
    const provider = new KokoroProvider();
    const audio = FakeAudio.last!;
    const blocked = new Error("resume was blocked");
    const reading = provider.speakFromBlob(blob());
    const result = reading.then(() => null, (error: unknown) => error);
    provider.pause();
    audio.play.mockRejectedValueOnce(blocked);
    provider.resume();
    try {
      await vi.waitFor(() => expect(provider.isSpeaking).toBe(false));
    } finally {
      provider.stop();
    }
    await expect(result).resolves.toBe(blocked);
  });

  it("keeps browser fallback paused and releases speech synthesis on stop", async () => {
    const speechSynthesis = {
      speak: vi.fn(),
      pause: vi.fn(),
      resume: vi.fn(),
      cancel: vi.fn(),
    };
    vi.stubGlobal("speechSynthesis", speechSynthesis);
    vi.stubGlobal("SpeechSynthesisUtterance", class {});
    const synthesizeWithMetrics = vi.fn().mockRejectedValue(new Error("local speech unavailable"));
    const provider = new KokoroProvider({ synthesizeWithMetrics });
    const reading = provider.speakSequence(["first", "next"]);
    const result = reading.then(() => null, (error: unknown) => error);
    try {
      provider.pause();
      await vi.waitFor(() => expect(synthesizeWithMetrics).toHaveBeenCalledTimes(3));
      expect(speechSynthesis.speak).not.toHaveBeenCalled();

      provider.resume();
      expect(speechSynthesis.speak).toHaveBeenCalledTimes(1);
      provider.pause();
      expect(speechSynthesis.pause).toHaveBeenCalledTimes(1);
    } finally {
      provider.stop();
    }
    await expect(result).resolves.toHaveProperty("name", "AbortError");
    expect(speechSynthesis.cancel).toHaveBeenCalledTimes(1);
    expect(speechSynthesis.resume).toHaveBeenCalledTimes(1);
  });

  it("prepares one successor from cache and synthesizes only the missed paragraph", async () => {
    const head = blob();
    const middle = blob();
    const tail = blob();
    let deliverMiss!: (cached: Blob | null) => void;
    const lookup = vi.fn()
      .mockResolvedValueOnce(head)
      .mockImplementationOnce(() => new Promise((resolve) => { deliverMiss = resolve; }))
      .mockResolvedValueOnce(new Blob())
      .mockResolvedValueOnce(tail);
    const synth = vi.fn().mockResolvedValue({ blob: middle, metrics });
    const provider = new KokoroProvider({ synthesizeWithMetrics: synth });
    const audio = FakeAudio.last!;
    const reading = provider.speakSequence(["head", "middle", "---", "tail"], {
      eventId: "reply", version: "original", loadCachedParagraph: lookup,
    });
    try {
      await vi.waitFor(() => expect(lookup).toHaveBeenCalledTimes(2));
      expect(audio.play).toHaveBeenCalledTimes(1);
      expect(lookup.mock.calls.map(([index]) => index)).toEqual([0, 1]);
      expect(synth).not.toHaveBeenCalled();

      deliverMiss(null);
      await vi.waitFor(() => expect(synth).toHaveBeenCalledTimes(1));
      expect(lookup).toHaveBeenCalledTimes(2);
      audio.dispatchEvent(new Event("ended"));
      await vi.waitFor(() => expect(lookup).toHaveBeenCalledTimes(3));
      audio.dispatchEvent(new Event("ended"));
      await vi.waitFor(() => expect(audio.play).toHaveBeenCalledTimes(3));
      audio.dispatchEvent(new Event("ended"));
      await reading;

      expect(URL.createObjectURL).toHaveBeenNthCalledWith(1, head);
      expect(URL.createObjectURL).toHaveBeenNthCalledWith(2, middle);
      expect(URL.createObjectURL).toHaveBeenNthCalledWith(3, tail);
      expect(synth).toHaveBeenCalledExactlyOnceWith("middle", undefined, undefined, expect.any(AbortSignal), {
        eventId: "reply", version: "original", chunkIndex: 1,
      });
    } finally {
      provider.stop();
      await reading.catch(() => undefined);
    }
  });

  it("does not synthesize or prepare a successor when the cached start is blocked", async () => {
    const lookup = vi.fn().mockResolvedValue(blob());
    const synth = vi.fn();
    const provider = new KokoroProvider({ synthesizeWithMetrics: synth });
    FakeAudio.last!.play.mockRejectedValueOnce(new DOMException("Autoplay blocked", "NotAllowedError"));

    await expect(provider.speakSequence(["head", "tail"], { loadCachedParagraph: lookup }))
      .rejects.toHaveProperty("name", "NotAllowedError");
    expect(lookup).toHaveBeenCalledTimes(1);
    expect(synth).not.toHaveBeenCalled();
  });

  it("discards a stopped cache lookup even when the runtime resolves it later", async () => {
    let finishLookup!: (cached: Blob | null) => void;
    const lookup = vi.fn(() => new Promise<Blob | null>((resolve) => { finishLookup = resolve; }));
    const synth = vi.fn();
    const provider = new KokoroProvider({ synthesizeWithMetrics: synth });
    const reading = provider.speak("first", { loadCachedParagraph: lookup });
    const cancelled = expect(reading).rejects.toHaveProperty("name", "AbortError");
    expect(lookup).toHaveBeenCalled();
    provider.stop();
    finishLookup(null);
    await cancelled;
    expect(synth).not.toHaveBeenCalled();
    expect(FakeAudio.last?.play).not.toHaveBeenCalled();
  });
});
