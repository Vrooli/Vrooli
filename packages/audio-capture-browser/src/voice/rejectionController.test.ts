import { afterEach, describe, expect, it, vi } from "vitest";
import type { VoiceInputState, VoiceRejection } from "./types";
import { VoiceRejectionController } from "./rejectionController";

function harness() {
  let state = { rejectedAudio: null, error: null } as VoiceInputState;
  const audio = { blob: new Blob(["audio"]), mimeType: "audio/webm", durationMs: 250 };
  const provider = {
    getLastTurnAudio: vi.fn(() => audio),
    disposeLastTurn: vi.fn(),
  };
  const onTranscript = vi.fn();
  const bypass = vi.fn(async () => " recovered ");
  const controller = new VoiceRejectionController({
    getProvider: () => provider as never,
    setState: (update) => {
      state = typeof update === "function" ? update(state) : update;
    },
    getLanguage: () => "en-US",
    transcribeAudio: vi.fn(async () => " recovered "),
    transcribeAudioBypassFilter: bypass,
    onTranscript,
  });
  return { controller, provider, onTranscript, bypass, get state() { return state; } };
}

afterEach(() => vi.useRealTimers());

describe("VoiceRejectionController", () => {
  it("keeps known causes through a failed retry without exposing service details", async () => {
    vi.useFakeTimers();
    const h = harness();
    h.controller.markPending(0, 0, "verification_unavailable");
    h.controller.surfacePending();
    h.bypass.mockRejectedValueOnce(new Error("private backend detail"));
    await h.controller.retry();
    expect(h.state.rejectedAudio).toMatchObject({
      speakerPolicyCause: "verification_unavailable", status: "failed",
      errorMessage: "Could not transcribe the recording. Try again.",
    });
    expect(h.onTranscript).not.toHaveBeenCalled();
    h.controller.dismiss();
  });

  it("never labels an entire recording as a mismatch after a mixed rejection", () => {
    vi.useFakeTimers();
    const h = harness();
    h.controller.markPending(0, 0, "insufficient_speech");
    h.controller.markPending(0.2, 0.5, "speaker_mismatch");
    h.controller.markPending(0.1, 0.5, "speaker_mismatch");
    h.controller.surfacePending();
    expect(h.state.rejectedAudio).toMatchObject({ score: 0.1, threshold: 0.5 });
    expect(h.state.rejectedAudio?.speakerPolicyCause).toBeUndefined();
    h.controller.dismiss();
  });

  it("surfaces retained audio and expires only the currently displayed rejection", () => {
    vi.useFakeTimers();
    const h = harness();
    h.controller.markPending(0.2, 0.7);
    h.controller.surfacePending();
    const first = h.state.rejectedAudio as VoiceRejection;
    expect(first.kind).toBe("retryable");
    expect(h.controller.hasPending).toBe(false);

    h.controller.surfaceEmptyTranscript();
    const second = h.state.rejectedAudio as VoiceRejection;
    expect(second.id).not.toBe(first.id);
    vi.advanceTimersByTime(5 * 60 * 1000);
    expect(h.state.rejectedAudio).toBeNull();
    expect(h.provider.disposeLastTurn).toHaveBeenCalledOnce();
  });

  it.each(["dismiss", "expire", "retry"] as const)("leaves a newer recording intact on %s", async (action) => {
    vi.useFakeTimers();
    const h = harness();
    h.controller.surfaceEmptyTranscript();
    h.provider.getLastTurnAudio.mockReturnValue({
      blob: new Blob(["new"]), mimeType: "audio/webm", durationMs: 200,
    });
    if (action === "expire") vi.advanceTimersByTime(300000);
    else await h.controller[action]();
    expect(h.state.rejectedAudio).toBeNull();
    expect(h.provider.disposeLastTurn).not.toHaveBeenCalled();
  });

  it("does nothing on dismissal without a notice", () => {
    const h = harness();
    h.controller.dismiss();
    expect(h.provider.disposeLastTurn).not.toHaveBeenCalled();
  });

  it("invalidates a pending retry at capture start without losing the recording", async () => {
    vi.useFakeTimers();
    const h = harness();
    h.controller.surfaceEmptyTranscript();
    const notice = h.state.rejectedAudio;
    const prior = h.controller.retry();
    h.controller.beginTurn();
    const next = h.controller.retry();
    await Promise.all([prior, next]);
    expect(h.onTranscript).toHaveBeenCalledExactlyOnceWith("recovered");
    expect(h.state.rejectedAudio).toBeNull();
    expect(h.provider.disposeLastTurn).toHaveBeenCalledOnce();
    expect(notice?.kind).toBe("retryable");
  });

  it("keeps the original expiry when a new turn interrupts a retry", async () => {
    vi.useFakeTimers();
    const h = harness();
    h.controller.surfaceEmptyTranscript();
    vi.advanceTimersByTime(299999);
    const pending = h.controller.retry();
    h.controller.beginTurn();
    await pending;
    expect(h.onTranscript).not.toHaveBeenCalled();
    expect(h.state.rejectedAudio).toMatchObject({ status: "idle" });
    vi.advanceTimersByTime(1);
    expect(h.state.rejectedAudio).toBeNull();
  });

  it.each(["speaker", "empty"])("keeps %s recovery scoped to the original draft", async (cause) => {
    vi.useFakeTimers();
    const h = harness();
    const stage = vi.fn().mockReturnValueOnce(false).mockReturnValueOnce(true);
    if (cause === "speaker") {
      h.controller.markPending(0.2, 0.7);
      h.controller.surfacePending(stage);
    } else {
      h.controller.surfaceEmptyTranscript(stage);
    }
    await h.controller.retry();
    expect(h.state.rejectedAudio).toMatchObject({ status: "failed" });
    expect(h.provider.disposeLastTurn).not.toHaveBeenCalled();
    await h.controller.retry();
    expect(stage).toHaveBeenCalledTimes(2);
    expect(stage).toHaveBeenCalledWith("recovered");
    expect(h.onTranscript).not.toHaveBeenCalled();
    expect(h.state.rejectedAudio).toBeNull();
    expect(h.provider.disposeLastTurn).toHaveBeenCalledOnce();
  });

  it("does not deliver a retry result after the user dismisses its rejection", async () => {
    const h = harness();
    let resolveRetry!: (text: string) => void;
    const transcribeAudio = vi.fn(() => new Promise<string>((resolve) => { resolveRetry = resolve; }));
    const controller = new VoiceRejectionController({
      getProvider: () => h.provider as never,
      setState: (update) => {
        const current = h.state;
        Object.assign(current, typeof update === "function" ? update(current) : update);
      },
      getLanguage: () => "en",
      transcribeAudio,
      transcribeAudioBypassFilter: vi.fn(async () => ""),
      onTranscript: h.onTranscript,
    });
    controller.surfaceEmptyTranscript();
    const retry = controller.retry();
    controller.dismiss();
    resolveRetry("too late");
    await retry;
    expect(h.onTranscript).not.toHaveBeenCalled();
    expect(h.state.rejectedAudio).toBeNull();
  });
});
