import { reviewKeys } from "./recordingReview";
import { voiceProtobufEvent } from "./voiceProtobufEvent";
import { readTranscriptionReply } from "./api/voiceTranscription";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { FakeVoiceTransport as FakeWebSocket } from "../test/fakeVoiceTransport";
import { createPcmProviderFixture, makeStream, type FakeTrack } from "../test/pcmProviderFixture";
import { MemoryTurnJournalStore, TurnJournal } from "./turnJournal";
import { FALLBACK_MIN_DELAY_MS, MAX_RETAINED_TURN_AUDIO_BYTES, PCM_WIRE_BATCH_SAMPLES, type PcmVoiceStreamProvider } from "./pcmVoiceStreamProvider";
import { readStreamDiagnosticTelemetry } from "./streamDiagnostic";
import { loadUnfinishedSession, rememberUnfinishedSession } from "./sessionIdentity";
import { getActiveMicLeases } from "./voice/micOwnership";

async function settle(): Promise<void> {
  for (let index = 0; index < 6; index += 1) await Promise.resolve();
}

async function settleLong(): Promise<void> {
  for (let index = 0; index < 128; index += 1) await Promise.resolve();
}

function identifyLocalRoute(socket: { onmessage: ((event: { data: string }) => void) | null }): void {
  socket.onmessage?.({ data: JSON.stringify({
    type: "status",
    code: "provider_identity",
    providerId: "whisper-local",
    modelId: "whisper-medium",
    providerTier: "local",
  }) });
}

const BASELINE_FRAME_SECONDS = 60;
const BASELINE_SIMULATED_SECONDS = 60 * 60;
const BASELINE_FRAME_SAMPLES = 16_000 * BASELINE_FRAME_SECONDS;

// This file used to publish conformance evidence into
// scenarios/audio-tools/coverage/phase-1-accelerated-baseline.json behind an
// environment variable, shallow-merging its keys over whatever two other
// processes had written there. The merged artifact read as one end-to-end
// proof; it was three partial observations with no shared run identity, and
// several of its fields were literals nothing computed.
//
// These are good unit tests and they stay. They no longer publish evidence:
// conformance evidence comes from a run that observed the whole chain in one
// process and reports `not_measured` for anything it could not see. See
// scenarios/audio-tools/api/internal/conformance.

describe("shared PCM long-session recovery harness", () => {
  let provider: PcmVoiceStreamProvider;
  let fixture: ReturnType<typeof createPcmProviderFixture>;
  let getUserMedia: ReturnType<typeof vi.fn>;
  let status: ReturnType<typeof vi.fn>;
  let result: ReturnType<typeof vi.fn>;
  let transcribeRetained: ReturnType<typeof vi.fn>;
  let journal: TurnJournal;

  beforeEach(() => {
    status = vi.fn();
    result = vi.fn();
    transcribeRetained = vi.fn(async () => "recovered");
    fixture = createPcmProviderFixture({ transport: new FakeWebSocket(transcribeRetained) });
    getUserMedia = fixture.getUserMedia;
    journal = new TurnJournal(new MemoryTurnJournalStore(), "test", 0n, 16 * 1024 * 1024, "memory");

    provider = fixture.createProvider({
      journalFactory: () => journal,
    });
    provider.onStatus = status;
    provider.onResult = result;
  });

  afterEach(() => {
    fixture.dispose();
    vi.restoreAllMocks();
  });

  it.each([
    { partial: false, dispose: false },
    { partial: true, dispose: false },
    { partial: true, dispose: true },
  ])("retains a repetition-filtered fallback with partial=$partial and dispose=$dispose", async ({ partial, dispose }) => {
    const detailed = vi.fn().mockResolvedValueOnce(readTranscriptionReply(partial
      ? { text: "", filtered: true, policyDetails: { suppression_rule: "dominant_repetition" } }
      : { text: "", repetitionSuppressed: true }))
      .mockResolvedValueOnce({ text: "recovered" });
    let finishRetiring = () => {};
    const retiring = new Promise<void>((resolve) => { finishRetiring = resolve; });
    const store = Object.assign(new MemoryTurnJournalStore(), { markRetired: vi.fn(() => retiring) });
    if (!partial) finishRetiring();
    journal = new TurnJournal(store, "suppression", 0n, 16 * 1024 * 1024, "persistent");
    const transport = new FakeWebSocket(transcribeRetained, detailed);
    provider = fixture.createProvider({ transport, journalFactory: () => journal });
    const failure = vi.fn();
    provider.onError = failure;
    provider.onResult = result;
    await provider.start();
    await settleLong();
    const socket = FakeWebSocket.instances.at(-1)!;
    identifyLocalRoute(socket);
    fixture.onFrame?.(new Float32Array(3200).fill(0.5), 16000);
    await settleLong();
    if (partial) socket.onmessage?.({ data: JSON.stringify({ type: "segment-final", segmentId: "one", text: "Only part" }) });
    provider.stop();
    await settleLong();
    socket.onmessage?.({ data: JSON.stringify({ type: "error", code: "incomplete_coverage" }) });
    await settleLong();
    expect(result).not.toHaveBeenCalled();
    expect(journal.read().retainedBytes).toBeGreaterThan(0);
    // Retain this turn for review, never merge it into the next recording.
    expect(loadUnfinishedSession()).toBeNull();
    expect(store.markRetired).toHaveBeenCalledOnce();
    if (partial) {
      expect(failure).not.toHaveBeenCalled();
      expect(provider.canRetryRetained()).toBe(false);
      if (dispose) provider.dispose();
      finishRetiring();
      await settleLong();
    }
    expect(reviewKeys()).toContain(journal.key);
    if (dispose) {
      expect(failure).not.toHaveBeenCalled();
      expect(provider.canRetryRetained()).toBe(false);
      return;
    }
    expect(failure).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ code: "repetition_suppressed" }));
    expect(provider.canRetryRetained()).toBe(true);
    expect(provider.retryRetained()).toBe(true);
    await settleLong();
    expect(detailed).toHaveBeenCalledTimes(2);
    expect(detailed.mock.calls[1]?.[2]).toEqual(detailed.mock.calls[0]?.[2]);
    expect(result).toHaveBeenCalledExactlyOnceWith("recovered");
    expect(reviewKeys()).not.toContain(journal.key);
    expect(journal.read().retainedBytes).toBe(0);
    expect(loadUnfinishedSession()).toBeNull();
  });

  it.each([
    ...["degraded", "rejected", "unrecognized", ""].flatMap(policy =>
      [true, false].map(withReview => ({ policy, withReview, text: "Unconfirmed words." }))),
    { policy: "degraded", withReview: true, text: "" },
  ])("withholds HTTP recovery for '$policy' with review=$withReview and text='$text'", async ({ policy, withReview, text }) => {
    const transport = Object.assign(new FakeWebSocket(transcribeRetained), {
      transcribeRetainedWithIdentity: async () => readTranscriptionReply({
        text, policyDetails: { speaker_policy: policy, speaker_policy_cause: "verification_unavailable" },
      }),
    });
    provider = fixture.createProvider({ transport, dictation: true, journalFactory: () => journal });
    const review = vi.fn();
    if (withReview) provider.onReview = review;
    const failure = vi.fn();
    provider.onError = failure;
    provider.onResult = result;
    await provider.start();
    await settleLong();
    const socket = FakeWebSocket.instances.at(-1)!;
    identifyLocalRoute(socket);
    fixture.onFrame?.(new Float32Array(40_000).fill(0.5), 16_000);
    await settleLong();
    if (policy === "") {
      socket.onmessage?.({ data: JSON.stringify({ type: "segment-final", segmentId: "one", text: "Partial.", speakerPolicy: "applied" }) });
    }
    provider.stop();
    await settleLong();
    socket.onmessage?.({ data: JSON.stringify({ type: "final", text: "", processedEndSample: 800, processedSequence: 0 }) });
    await settleLong();
    if (withReview && text && policy !== "rejected") {
      if (policy === "degraded") {
        expect(review).toHaveBeenCalledExactlyOnceWith("Unconfirmed words.", "degraded", "verification_unavailable");
      } else {
        expect(review).toHaveBeenCalledExactlyOnceWith("Unconfirmed words.", "degraded");
      }
      expect(failure).not.toHaveBeenCalled();
    } else {
      expect(failure).toHaveBeenCalledWith(expect.objectContaining({
        code: policy === "rejected" ? "speaker_rejected" : "speaker_review_required",
      }));
      expect(failure.mock.calls[0]![0].speakerPolicyCause)
        .toBe(policy === "degraded" || policy === "rejected" ? "verification_unavailable" : undefined);
      expect(loadUnfinishedSession()).toBeNull();
      expect(journal.retainedBytes).toBeGreaterThan(0);
      expect(review).not.toHaveBeenCalled();
    }
    expect(result).not.toHaveBeenCalled();
  });

  it.each(["failed", "verified but suppressed"])("requires a new verdict when retrying a %s HTTP request", async prior => {
    const detailed = vi.fn();
    if (prior === "failed") {
      detailed.mockRejectedValueOnce(new Error("transport unavailable"))
        .mockResolvedValueOnce({ text: "Review only.", speakerPolicy: "degraded", speakerPolicyCause: "insufficient_speech" });
    } else {
      detailed.mockResolvedValueOnce({ text: "", repetitionSuppressed: true, speakerPolicy: "applied" })
        .mockResolvedValueOnce({ text: "Check this.", speakerPolicyCause: "speaker_mismatch" });
    }
    provider = fixture.createProvider({ transport: new FakeWebSocket(transcribeRetained, detailed) });
    const review = vi.fn();
    provider.onReview = review;
    provider.onResult = result;
    await provider.start();
    const socket = FakeWebSocket.instances.at(-1)!;
    identifyLocalRoute(socket);
    fixture.onFrame?.(new Float32Array(1600).fill(0.5), 16000);
    provider.stop();
    await settleLong();
    socket.onmessage?.({ data: JSON.stringify({ type: "final", text: "" }) });
    await settleLong();
    expect(provider.retryRetained()).toBe(true);
    await settleLong();
    expect(detailed).toHaveBeenCalledTimes(2);
    expect(detailed.mock.calls[1]![2]).toEqual(detailed.mock.calls[0]![2]);
    if (prior === "failed") {
      expect(review).toHaveBeenCalledExactlyOnceWith("Review only.", "degraded", "insufficient_speech");
    } else {
      expect(review).toHaveBeenCalledExactlyOnceWith("Check this.", "degraded");
    }
    expect(result).not.toHaveBeenCalled();
    expect(provider.retryRetained()).toBe(false);
  });

  it("keeps a local dictionary out of preconnect and diagnostics and pins it through recovery", async () => {
    const transport = Object.assign(new FakeWebSocket(transcribeRetained), { localDictationVocabulary: true as const });
    provider = fixture.createProvider({ transport, dictation: true, vocabulary: "Zhenya, Qdrant.", journalFactory: () => journal });
    provider.preConnect("en");
    expect(FakeWebSocket.instances).toHaveLength(0);
    await provider.start();
    await settleLong();
    const socket = FakeWebSocket.instances.at(-1)!;
    expect(socket.start.initialPrompt).toBe("Zhenya, Qdrant.");
    expect(provider.exportDiagnostic()).not.toContain("Zhenya");
    identifyLocalRoute(socket);
    fixture.onFrame?.(new Float32Array(40_000).fill(0.5),16_000);
    await settleLong();
    provider.stop();
    await settleLong();
    socket.onmessage?.({data: JSON.stringify({type:"final",text:""})});
    await settleLong();
    expect(transcribeRetained.mock.calls[0]?.[2]).toMatchObject({providerTier:"local", initialPrompt:"Zhenya, Qdrant."});
  });

  it.each(["external stream", "restored recording"])("withholds a new dictionary from %s", async source => {
    const transport = Object.assign(new FakeWebSocket(transcribeRetained), { localDictationVocabulary: true as const });
    provider = fixture.createProvider({ transport, dictation: true, vocabulary: "Private", journalFactory: () => journal });
    if (source === "restored recording") {
      const store = new MemoryTurnJournalStore();
      journal = new TurnJournal(store, "test", 0n, 16 * 1024 * 1024, "persistent");
      await journal.append({ sequence: 0n, startSample: 0n, endSample: 2n, audio: new ArrayBuffer(4), sha256: new ArrayBuffer(0) });
      journal = new TurnJournal(store, "test", 0n, 16 * 1024 * 1024, "persistent");
      rememberUnfinishedSession({ sessionId: "test", resumeToken: "old" });
    }
    await provider.start(source === "external stream" ? await getUserMedia() : undefined);
    await settleLong();
    const socket = FakeWebSocket.instances.at(-1)!;
    if (source === "restored recording") expect(socket.start.resumeToken).toBe("old");
    expect(socket.start.initialPrompt).toBeUndefined();
  });

  it("withholds vocabulary from transports without local prompt support", async () => {
    provider = fixture.createProvider({ dictation: true, vocabulary: "private" });
    await provider.start();
    await settleLong();
    expect(FakeWebSocket.instances.at(-1)!.start.initialPrompt).toBeUndefined();
  });

  it("publishes recording state once capture is ready", async () => {
    provider.markStartRequested(1);
    await provider.start();
    await settle();

    expect(provider.getDiagnostic().state).toBe("recording");
    expect(provider.getDiagnostic()).toMatchObject({ startRequestedAtMs: 1 });
    expect(provider.getDiagnostic().captureReadyAtMs).not.toBeNull();
    expect(provider.getDiagnostic().startToCaptureReadyMs).not.toBeNull();
    expect(readStreamDiagnosticTelemetry()?.latest.state).toBe("recording");
  });

  it.each(["stop", "record", "cancel"])("keeps the first phrase across a cold admission timeout (%s)", async (action) => {
    FakeWebSocket.autoOpen = false;
    const failed = vi.fn();
    provider.onError = failed;
    await provider.start();
    const first = FakeWebSocket.instances[0]!;
    fixture.onFrame?.(new Float32Array(3200).fill(.5), 16000);
    if (action !== "record") provider.stop();
    await vi.advanceTimersByTimeAsync(5000);
    const error = voiceProtobufEvent({ event: { case: "error", value: {
      code: "stream_deadline_exceeded", message: "stream request failed",
    } } });
    first.onmessage?.({ data: JSON.stringify(error) });
    first.onclose?.();
    expect(failed).not.toHaveBeenCalled();
    expect(first.send).not.toHaveBeenCalled();
    if (action === "cancel") provider.dispose();
    // The server already waited through the first backoff. Reconnect on
    // the next tick, still allowing same-turn disposal to cancel replay.
    await vi.advanceTimersByTimeAsync(1);
    if (action === "cancel") {
      expect(FakeWebSocket.instances).toHaveLength(1);
      expect(result).not.toHaveBeenCalled();
      return;
    }
    expect(FakeWebSocket.instances).toHaveLength(2);
    const second = FakeWebSocket.instances[1]!;
    expect(second.start).toEqual(first.start);
    if (action === "record") {
      fixture.onFrame?.(new Float32Array(1600).fill(.25), 16000);
      provider.stop();
    }
    await vi.advanceTimersByTimeAsync(5399);
    expect(second.send).not.toHaveBeenCalled();
    second.open();
    await settleLong();
    const saved = journal.read().chunks;
    expect(saved.at(-1)?.endSample).toBe(action === "record" ? 4800n : 3200n);
    expect(second.sendAudio.mock.calls.map(([c]) => [c.sequence, c.startSample, c.endSample, c.audio]))
      .toEqual(saved.map(c => [c.sequence, c.startSample, c.endSample, new Uint8Array(c.audio)]));
    expect(second.end).toHaveBeenCalledOnce();
    second.onmessage?.({data: JSON.stringify({type: "final", text: "First phrase", processedSequence: saved.length - 1,
      processedEndSample: Number(saved.at(-1)!.endSample)})});
    await settleLong();
    expect(result).toHaveBeenCalledExactlyOnceWith("First phrase");
    expect(failed).not.toHaveBeenCalled();
    expect(transcribeRetained).not.toHaveBeenCalled();
  });

  it("credits only explicit admission deadlines and keeps the consecutive retry budget", async () => {
    FakeWebSocket.autoOpen = false;
    await provider.start();
    fixture.onFrame?.(new Float32Array(3200).fill(.5), 16000);
    await vi.advanceTimersByTimeAsync(5000);
    // An ordinary network close still gets the full first delay.
    FakeWebSocket.instances[0]!.onclose?.();
    await vi.advanceTimersByTimeAsync(999);
    expect(FakeWebSocket.instances).toHaveLength(1);
    await vi.advanceTimersByTimeAsync(1);
    const second = FakeWebSocket.instances[1]!;
    await vi.advanceTimersByTimeAsync(750);
    second.onmessage?.({ data: JSON.stringify({ type: "error", code: "stream_deadline_exceeded", message: "timeout" }) });
    second.onclose?.();
    await vi.advanceTimersByTimeAsync(1249);
    expect(FakeWebSocket.instances).toHaveLength(2);
    await vi.advanceTimersByTimeAsync(1);
    expect(FakeWebSocket.instances).toHaveLength(3);
    FakeWebSocket.instances[2]!.onclose?.();
    await vi.advanceTimersByTimeAsync(3999);
    expect(FakeWebSocket.instances).toHaveLength(3);
    await vi.advanceTimersByTimeAsync(1);
    expect(FakeWebSocket.instances).toHaveLength(4);
  });

  it("reconnects when admission fails before an asynchronous capture graph is installed", async () => {
    provider.dispose();
    let openCalls = 0;
    let finishCapture!: (capture: { stop: ReturnType<typeof vi.fn> }) => void;
    const captureStop = vi.fn();
    provider = fixture.createProvider({
      transport: {
        retainedRoutePolicy: "exact-model",
        transcribeRetained: async () => "recovered",
        openStream: (_start, handlers) => {
          openCalls += 1;
          let open = false;
          const connection = {
            isOpen: () => open,
            sendAudio: vi.fn(),
            end: vi.fn(),
            close: vi.fn(() => { open = false; }),
          };
          queueMicrotask(() => {
            if (openCalls === 1) {
              handlers.onClose(new Error("admission failed before capture"));
            } else {
              open = true;
              handlers.onReady();
            }
          });
          return connection;
        },
      },
      captureFactory: () => new Promise((resolve) => {
        finishCapture = resolve;
      }),
      journalFactory: () => journal,
    });

    const starting = provider.start();
    await settleLong();
    // Admission retries as soon as storage recovery is ready, even while the
    // asynchronous capture graph is still being installed.
    expect(openCalls).toBe(2);
    expect(finishCapture).toBeTypeOf("function");

    finishCapture({ stop: captureStop });
    await starting;
    await settleLong();

    expect(openCalls).toBe(2);
    expect(provider.isStreamConnected()).toBe(true);
    expect(provider.getDiagnostic().statusCodes).toContain("stream_admission_failed");
    provider.stop();
    expect(captureStop).toHaveBeenCalledOnce();
  });

  it("stops a capture graph that resolves after the turn was stopped", async () => {
    let finishCapture!: (capture: { stop: ReturnType<typeof vi.fn> }) => void;
    const lateStop = vi.fn();
    provider.captureFactory = () => new Promise((resolve) => {
      finishCapture = resolve;
    });

    const starting = provider.start();
    await settleLong();
    expect(finishCapture).toBeTypeOf("function");

    provider.stop();
    finishCapture({ stop: lateStop });
    await starting;

    expect(lateStop).toHaveBeenCalledOnce();
  });

  it("releases a microphone permission result that resolves after start was stopped", async () => {
    let finishPermission!: (stream: MediaStream) => void;
    getUserMedia.mockImplementationOnce(() => new Promise((resolve) => {
      finishPermission = resolve;
    }));

    const starting = provider.start();
    await settleLong();
    expect(finishPermission).toBeTypeOf("function");

    provider.stop();
    const late = makeStream();
    finishPermission(late.stream);
    await starting;

    expect(late.track.stop).toHaveBeenCalledOnce();
    expect(provider.getStream()).toBeNull();
    expect(FakeWebSocket.instances).toHaveLength(0);
  });

  it("stops a reacquired capture graph that resolves after the turn was stopped", async () => {
    await provider.start();
    await settleLong();
    let finishCapture!: (capture: { stop: ReturnType<typeof vi.fn> }) => void;
    const lateStop = vi.fn();
    provider.captureFactory = () => new Promise((resolve) => {
      finishCapture = resolve;
    });

    (provider.getStream()!.getTracks()[0] as unknown as FakeTrack).onended?.();
    await settleLong();
    expect(finishCapture).toBeTypeOf("function");

    provider.stop();
    finishCapture({ stop: lateStop });
    await settleLong();

    expect(lateStop).toHaveBeenCalledOnce();
  });

  it("does not let a stale microphone reacquisition replace a newer turn", async () => {
    await provider.start();
    await settleLong();
    let finishRecovery!: (stream: MediaStream) => void;
    getUserMedia.mockImplementationOnce(() => new Promise((resolve) => {
      finishRecovery = resolve;
    }));

    (provider.getStream()!.getTracks()[0] as unknown as FakeTrack).onended?.();
    await settleLong();
    expect(finishRecovery).toBeTypeOf("function");

    provider.stop();
    FakeWebSocket.instances.at(-1)?.onmessage?.({ data: JSON.stringify({ type: "final", text: "previous turn" }) });
    await settleLong();
    await provider.start();
    await settleLong();
    const newerStream = provider.getStream();
    expect(newerStream).not.toBeNull();

    const stale = makeStream();
    finishRecovery(stale.stream);
    await settleLong();

    expect(stale.track.stop).toHaveBeenCalledOnce();
    expect(provider.getStream()).toBe(newerStream);
    expect(provider.getDiagnostic().state).toBe("recording");
  });

  it("ignores late frames from the capture graph replaced by mic reacquisition", async () => {
    await provider.start();
    await settleLong();
    const staleCapture = fixture.onFrame!;
    expect(staleCapture).toBeTypeOf("function");

    (provider.getStream()!.getTracks()[0] as unknown as FakeTrack).onended?.();
    await settleLong();
    const activeCapture = fixture.onFrame!;
    expect(activeCapture).toBeTypeOf("function");
    expect(activeCapture).not.toBe(staleCapture);

    staleCapture(new Float32Array(160), 16_000);
    expect(provider.getDiagnostic().capturedSamples).toBe(0);
    activeCapture(new Float32Array(160), 16_000);
    expect(provider.getDiagnostic().capturedSamples).toBe(160);
  });

  it("exhausts reconnects when sockets repeatedly become ready without processing audio", async () => {
    await provider.start();
    await settleLong();
    const firstSocket = FakeWebSocket.instances.at(-1)!;
    identifyLocalRoute(firstSocket);
    fixture.onFrame?.(new Float32Array(PCM_WIRE_BATCH_SAMPLES).fill(0.5), 16_000);
    await settleLong();
    provider.stop();
    FakeWebSocket.autoOpen = false;

    firstSocket.readyState = FakeWebSocket.CLOSED;
    firstSocket.onclose?.();
    for (const delay of [1_000, 2_000, 4_000, 8_000, 8_000]) {
      await vi.advanceTimersByTimeAsync(delay);
      await settleLong();
      const socket = FakeWebSocket.instances.at(-1)!;
      socket.onopen?.();
      await settleLong();
      socket.readyState = FakeWebSocket.CLOSED;
      socket.onclose?.();
      await settleLong();
    }

    expect(status).toHaveBeenCalledWith(expect.objectContaining({ code: "reconnect_exhausted" }));
    await vi.waitFor(() => expect(transcribeRetained).toHaveBeenCalledOnce());
    await vi.waitFor(() => expect(result).toHaveBeenCalledWith("recovered"));
  });

  it("resets reconnect backoff only after a newly processed cursor is durable", async () => {
    await provider.start();
    await settleLong();
    const firstSocket = FakeWebSocket.instances.at(-1)!;
    identifyLocalRoute(firstSocket);
    fixture.onFrame?.(new Float32Array(PCM_WIRE_BATCH_SAMPLES).fill(0.5), 16_000);
    await settleLong();
    FakeWebSocket.autoOpen = false;

    firstSocket.readyState = FakeWebSocket.CLOSED;
    firstSocket.onclose?.();
    await vi.advanceTimersByTimeAsync(1_000);
    await settleLong();
    const secondSocket = FakeWebSocket.instances.at(-1)!;
    secondSocket.onopen?.();
    await settleLong();
    secondSocket.readyState = FakeWebSocket.CLOSED;
    secondSocket.onclose?.();

    await vi.advanceTimersByTimeAsync(2_000);
    await settleLong();
    const thirdSocket = FakeWebSocket.instances.at(-1)!;
    thirdSocket.onopen?.();
    await settleLong();
    thirdSocket.onmessage?.({ data: JSON.stringify({ type: "status", code: "processed_acknowledgement", processedSequence: 0 }) });
    await settleLong();
    thirdSocket.readyState = FakeWebSocket.CLOSED;
    thirdSocket.onclose?.();

    const beforeNextReconnect = FakeWebSocket.instances.length;
    await vi.advanceTimersByTimeAsync(999);
    expect(FakeWebSocket.instances).toHaveLength(beforeNextReconnect);
    await vi.advanceTimersByTimeAsync(1);
    await settleLong();
    expect(FakeWebSocket.instances).toHaveLength(beforeNextReconnect + 1);
  });

  it("reuses a preconnected socket when capture starts", async () => {
    provider.preConnect("en");
    await settle();
    expect(FakeWebSocket.instances).toHaveLength(1);

    await vi.advanceTimersByTimeAsync(4_000);

    await provider.start();
    await settle();

    expect(FakeWebSocket.instances).toHaveLength(1);
    expect(getUserMedia).toHaveBeenCalledOnce();
  });

  it("publishes a terminal diagnostic when microphone startup fails", async () => {
    const startupError = new Error("capture device disappeared");
    getUserMedia.mockRejectedValueOnce(startupError);
    const diagnostics = vi.fn();
    provider.onDiagnostic = diagnostics;

    await expect(provider.start()).rejects.toBe(startupError);

    const diagnostic = readStreamDiagnosticTelemetry()?.latest;
    expect(diagnostic?.state).toBe("failed");
    expect(diagnostic?.terminalReason).toBe("capture_start_failed");
    expect(diagnostic?.errorCodes).toContain("capture_start_failed");
    expect(diagnostic?.statusCodes).toContain("capture_starting");
    expect(diagnostics).toHaveBeenCalled();
  });

  it("releases the microphone and transport when capture graph startup fails", async () => {
    const captureError = new Error("audio graph unavailable");
    const acquiredStream = fixture.streams[0]!;
    provider.captureFactory = vi.fn(async () => { throw captureError; });
    const diagnostics = vi.fn();
    provider.onDiagnostic = diagnostics;

    await expect(provider.start()).rejects.toBe(captureError);

    expect(fixture.streams).toHaveLength(2);
    expect(FakeWebSocket.instances).toHaveLength(1);
    expect(provider.getStream()).toBeNull();
    expect(acquiredStream.track.stop).toHaveBeenCalledOnce();
    expect(FakeWebSocket.instances[0]!.readyState).toBe(FakeWebSocket.CLOSED);
    expect(provider.getDiagnostic()).toMatchObject({ state: "failed", terminalReason: "capture_start_failed" });
    expect(diagnostics).toHaveBeenCalled();
  });

  it("keeps recording through five failed reconnects and recovers the entire turn on release", async () => {
    await provider.start();
    await settle();
    identifyLocalRoute(FakeWebSocket.instances.at(-1)!);
    fixture.onFrame?.(new Float32Array(128).fill(0.5), 16_000);
    await settle();
    FakeWebSocket.autoOpen = false;
    for (const delay of [1_000, 2_000, 4_000, 8_000, 8_000]) {
      const socket = FakeWebSocket.instances.at(-1)!;
      socket.readyState = FakeWebSocket.CLOSED;
      socket.onclose?.();
      await vi.advanceTimersByTimeAsync(delay);
      await settle();
    }
    const exhausted = FakeWebSocket.instances.at(-1)!;
    exhausted.readyState = FakeWebSocket.CLOSED;
    exhausted.onclose?.();
    await settle();
    expect(status).toHaveBeenCalledWith(expect.objectContaining({ code: "reconnect_exhausted" }));
    expect(transcribeRetained).not.toHaveBeenCalled();
    expect(result).not.toHaveBeenCalled();
    expect(provider.getStream()).not.toBeNull();
    fixture.onFrame?.(new Float32Array(912).fill(-0.25), 16_000);
    provider.stop();
    await settleLong();
    expect(transcribeRetained.mock.calls[0]?.[0].size).toBe(44 + 2 * (128 + 912));
    expect(transcribeRetained).toHaveBeenCalledOnce();
    await vi.waitFor(() => expect(result).toHaveBeenCalledWith("recovered"));
  });

  it("never transcribes a journal suffix as the whole turn after compaction", async () => {
    const failure = vi.fn();
    provider = fixture.createProvider({
      maxRetainedTurnAudioBytes: PCM_WIRE_BATCH_SAMPLES * 2,
      journalFactory: () => journal, onError: failure, onResult: result,
    });
    await provider.start();
    await settle();
    const socket = FakeWebSocket.instances.at(-1)!;
    identifyLocalRoute(socket);
    fixture.onFrame?.(new Float32Array(3200).fill(0.5), 16000);
    await settleLong();
    await journal.acknowledgeProcessed(0n);
    expect(journal.read().chunks[0]?.startSample).toBe(1600n);
    provider.stop();
    socket.onmessage?.({ data: JSON.stringify({ type: "final", text: "" }) });
    await settleLong();
    expect(transcribeRetained).not.toHaveBeenCalled();
    expect(result).not.toHaveBeenCalled();
    expect(failure).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ code: "incomplete_coverage" }));
    expect(provider.getDiagnostic().state).toBe("failed");
    expect(journal.retainedBytes).toBe(3200);
  });

  it("seals once even if Stop is repeated before a terminal and disposal", async () => {
    await provider.start();
    await settle();
    const socket = FakeWebSocket.instances.at(-1)!;
    fixture.onFrame?.(new Float32Array(3200).fill(0.5), 16000);
    provider.stop();
    const turn = provider.getLastTurnAudio();
    provider.stop();
    expect(provider.getLastTurnAudio()).toBe(turn);
    await settleLong();
    expect(socket.end).toHaveBeenCalledOnce();
    socket.onmessage?.({ data: JSON.stringify({ type: "final", text: "once" }) });
    await settleLong();
    provider.dispose();
    await vi.advanceTimersByTimeAsync(12000);
    expect(result).toHaveBeenCalledExactlyOnceWith("once");
    expect(status).not.toHaveBeenCalledWith(expect.objectContaining({ code: "final_pending" }));
  });

  it("never resumes a cancelled turn during the next capture", async () => {
    await provider.start();
    await settle();
    const socket = FakeWebSocket.instances.at(-1)!;
    fixture.onFrame?.(new Float32Array(123).fill(0.5), 16000);
    provider.stop();
    provider.dispose({ cancel: true });
    expect(loadUnfinishedSession()).toBeNull();
    const next = fixture.createProvider();
    next.preConnect("en");
    await next.start();
    await settleLong();
    expect(FakeWebSocket.instances.at(-1)!.start.sessionId).not.toBe(socket.start.sessionId);
    socket.onmessage?.({ data: JSON.stringify({ type: "final", text: "stale" }) });
    expect(socket.end).not.toHaveBeenCalled();
    expect(result).not.toHaveBeenCalled();
  });

  it("recovers the unacknowledged journal tail after the bounded full-turn copy overflows", async () => {
    transcribeRetained.mockImplementation(async (audio: Blob) => {
      // Two 100 ms frames are present in the durable journal. The explicit
      // 3,200-byte whole-turn budget below overflows on the second frame, so
      // this proves fallback uses the journal rather than silently dropping
      // the long-session recovery tail.
      expect(audio.size).toBe(44 + (2 * PCM_WIRE_BATCH_SAMPLES * 2));
      return "recovered from journal tail";
    });
    provider = fixture.createProvider({
      maxRetainedTurnAudioBytes: PCM_WIRE_BATCH_SAMPLES * 2,
      // Keep the durable journal larger than the short-turn UX copy so the
      // test isolates the recovery-source boundary.
      journalFactory: () => new TurnJournal(new MemoryTurnJournalStore(), "journal-tail", 0n, 16 * 1024 * 1024, "memory"),
    });
    provider.onStatus = status;
    provider.onResult = result;
    const partial = vi.fn();
    provider.onPartial = partial;

    await provider.start();
    await settle();
    const firstSocket = FakeWebSocket.instances.at(-1)!;
    // This is the server's early ready status. The browser must retain the
    // selected catalog identity even if the connection dies before a segment.
    firstSocket.onmessage?.({ data: JSON.stringify({
      type: "status", code: "session_ready", providerId: "whisper-local",
      modelId: "whisper-medium", providerTier: "local",
    }) });
    const frame = new Float32Array(PCM_WIRE_BATCH_SAMPLES).fill(0.5);
    fixture.onFrame?.(frame, 16_000);
    fixture.onFrame?.(frame, 16_000);
    await settleLong();
    firstSocket.onmessage?.({ data: JSON.stringify({ type: "partial", text: "first visible partial" }) });
    await settle();
    expect(partial).toHaveBeenCalledWith("first visible partial");

    provider.stop();
    FakeWebSocket.autoOpen = false;
    for (const delay of [1_000, 2_000, 4_000, 8_000, 8_000]) {
      const socket = FakeWebSocket.instances.at(-1)!;
      socket.readyState = FakeWebSocket.CLOSED;
      socket.onclose?.();
      await vi.advanceTimersByTimeAsync(delay);
      await settle();
    }
    const exhausted = FakeWebSocket.instances.at(-1)!;
    exhausted.readyState = FakeWebSocket.CLOSED;
    exhausted.onclose?.();
    await settleLong();

    expect(status).toHaveBeenCalledWith(expect.objectContaining({ code: "reconnect_exhausted" }));
    expect(transcribeRetained).toHaveBeenCalledOnce();
    expect(transcribeRetained.mock.calls[0]?.[2]).toMatchObject({
      providerTier: "local",
      providerId: "whisper-local",
      modelId: "whisper-medium",
    });
    expect(result).toHaveBeenCalledWith("recovered from journal tail");
  });

  it("closes the revision window as soon as the terminal envelope arrives", async () => {
    const partial = vi.fn();
    const segment = vi.fn();
    const error = vi.fn();
    provider.onPartial = partial;
    provider.onSegmentFinal = segment;
    provider.onError = error;
    await provider.start();
    await settleLong();
    const socket = FakeWebSocket.instances.at(-1)!;
    const send = (event: object) => socket.onmessage?.({ data: JSON.stringify(event) });
    identifyLocalRoute(socket);
    fixture.onFrame?.(new Float32Array(PCM_WIRE_BATCH_SAMPLES).fill(0.5), 16_000);
    await settleLong();
    send({ type: "partial", text: "first" });
    provider.stop();
    await settleLong();
    send({ type: "final", text: "finished" });
    // All events in the same network read can be dispatched synchronously
    // while the terminal handler is still awaiting its journal writes.
    send({ type: "segment-final", segmentId: "late", text: "late" });
    send({ type: "partial", text: "late" });
    await settleLong();
    send({ type: "error", code: "composition_mismatch" });
    send({ type: "final", text: "again" });
    await settleLong();
    expect(partial).toHaveBeenCalledExactlyOnceWith("first");
    expect(segment).not.toHaveBeenCalled();
    expect(error).not.toHaveBeenCalled();
    expect(result).toHaveBeenCalledExactlyOnceWith("finished");
    expect(provider.getDiagnostic().state).toBe("completed");
  });

  it.each([{ type: "final", text: "" }, { type: "error", code: "backend_degraded" }])(
    "retries the same local turn once after $type without reopening capture or accepting a late stream final", async (event) => {
    transcribeRetained.mockRejectedValueOnce(new Error("offline"));
    await provider.start();
    await settleLong();
    const socket = FakeWebSocket.instances.at(-1)!;
    identifyLocalRoute(socket);
    fixture.onFrame?.(new Float32Array(PCM_WIRE_BATCH_SAMPLES).fill(0.5), 16_000);
    await settleLong();
    const errors = vi.fn();
    provider.onError = errors;
    socket.onmessage?.({ data: JSON.stringify({ type: "status", code: "session_retrying", text: "Retrying" }) });
    expect(errors).not.toHaveBeenCalled();
    expect(provider.getDiagnostic().state).toBe("recording");
    provider.stop();
    await settleLong();
    socket.onmessage?.({ data: JSON.stringify(event) });
    await settleLong();
    expect(errors).toHaveBeenCalledOnce();
    expect(provider.canRetryRetained()).toBe(true);
    expect(provider.retryRetained()).toBe(true);
    expect(provider.canRetryRetained()).toBe(false);
    expect(provider.retryRetained()).toBe(false);
    socket.onmessage?.({ data: JSON.stringify({ type: "final", text: "late" }) });
    await settleLong();
    expect(getUserMedia).toHaveBeenCalledOnce();
    expect(transcribeRetained).toHaveBeenCalledTimes(2);
    expect(transcribeRetained.mock.calls[1]![2]).toEqual(transcribeRetained.mock.calls[0]![2]);
    vi.useRealTimers(); // jsdom FileReader completes on a task, outside the simulated capture clock.
    const bytes = (audio: Blob) => new Promise<Uint8Array>((resolve, reject) => {
      const reader = new FileReader();
      reader.onload = () => resolve(new Uint8Array(reader.result as ArrayBuffer));
      reader.onerror = () => reject(reader.error);
      reader.readAsArrayBuffer(audio);
    });
    expect(await bytes(transcribeRetained.mock.calls[1]![0])).toEqual(await bytes(transcribeRetained.mock.calls[0]![0]));
    expect(result).toHaveBeenCalledExactlyOnceWith("recovered");
    expect(provider.retryRetained()).toBe(false);
    expect(journal.read().retainedBytes).toBe(0);
  });

  it("refuses retained-audio recovery when the selected stream route is not local", async () => {
    await provider.start();
    await settle();
    const socket = FakeWebSocket.instances.at(-1)!;
    socket.onmessage?.({ data: JSON.stringify({
      type: "status",
      code: "provider_identity",
      providerId: "openai-gpt-live",
      modelId: "gpt-live-1.1",
      providerTier: "byok",
    }) });
    fixture.onFrame?.(new Float32Array(128).fill(0.5), 16_000);
    await settle();

    provider.stop();
    FakeWebSocket.autoOpen = false;
    for (const delay of [1_000, 2_000, 4_000, 8_000, 8_000]) {
      FakeWebSocket.instances.at(-1)!.onclose?.();
      await vi.advanceTimersByTimeAsync(delay);
      await settleLong();
    }
    FakeWebSocket.instances.at(-1)!.onclose?.();
    await settleLong();

    expect(transcribeRetained).not.toHaveBeenCalled();
    expect(result).not.toHaveBeenCalled();
    expect(provider.getDiagnostic()).toMatchObject({
      state: "failed",
      errorCodes: expect.arrayContaining(["retained_route_unavailable"]),
    });
    expect(journal.read().retainedBytes).toBeGreaterThan(0);
  });

  it("keeps the primary streaming provider identity when fallback uses another provider", async () => {
    provider.dispose();
    const transcribeRetainedWithIdentity = vi.fn(async () => ({
      text: "recovered by fallback",
      providerIdentity: { providerId: "whisper-local", modelId: "whisper-medium" },
    }));
    provider = fixture.createProvider({
      transport: new FakeWebSocket(transcribeRetained, transcribeRetainedWithIdentity),
      journalFactory: () => new TurnJournal(new MemoryTurnJournalStore(), "provider-identity", 0n, 16 * 1024 * 1024, "memory"),
    });
    provider.onResult = result;

    await provider.start();
    await settle();
    const socket = FakeWebSocket.instances.at(-1)!;
    socket.onmessage?.({ data: JSON.stringify({
      type: "status",
      code: "provider_identity",
      providerId: "kyutai",
      modelId: "kyutai/stt-1b-en_fr",
      providerTier: "local",
    }) });
    fixture.onFrame?.(new Float32Array(128).fill(0.5), 16_000);
    await settle();

    provider.stop();
    FakeWebSocket.autoOpen = false;
    for (const delay of [1_000, 2_000, 4_000, 8_000, 8_000]) {
      const active = FakeWebSocket.instances.at(-1)!;
      active.readyState = FakeWebSocket.CLOSED;
      active.onclose?.();
      await vi.advanceTimersByTimeAsync(delay);
      await settle();
    }
    const exhausted = FakeWebSocket.instances.at(-1)!;
    exhausted.readyState = FakeWebSocket.CLOSED;
    exhausted.onclose?.();
    await settleLong();

    expect(transcribeRetainedWithIdentity).toHaveBeenCalledOnce();
    expect(result).toHaveBeenCalledWith("recovered by fallback");
    expect(provider.getDiagnostic()).toMatchObject({
      providerId: "kyutai",
      modelId: "kyutai/stt-1b-en_fr",
    });
  });

  it("measures terminal-tail lag for a non-segmenting streaming route", async () => {
    await provider.start();
    await settle();
    const socket = FakeWebSocket.instances.at(-1)!;
    fixture.onFrame?.(new Float32Array(128).fill(0.5), 16_000);
    await settle();
    provider.markStopRequested();
    provider.stop();
    socket.onmessage?.({ data: JSON.stringify({ type: "final", text: "terminal tail" }) });
    await settle();

    await vi.waitFor(() => expect(provider.getDiagnostic().stopToFinalTailMs).not.toBeNull());
    expect(provider.getDiagnostic().processedEndSample).toBeNull();
    expect(provider.getDiagnostic().committedSamples).toBeNull();
    expect(result).toHaveBeenCalledWith("terminal tail");
  });

  it.each([false, true])("settles committed journal cleanup after consumer disposal (storage failure: %s)", async (failRemoval) => {
    const store = new MemoryTurnJournalStore();
    const remove = store.remove.bind(store);
    let allowRemoval!: () => void;
    const removalGate = new Promise<void>((resolve) => { allowRemoval = resolve; });
    vi.spyOn(store, "remove").mockImplementation(async (key) => {
      await removalGate;
      if (failRemoval) throw new Error("cleanup transaction failed");
      await remove(key);
    });
    provider = fixture.createProvider({
      journalFactory: () => new TurnJournal(store, "cleanup", 0n, 16 * 1024 * 1024, "memory"),
    });
    provider.onStatus = status;
    provider.onResult = (text) => {
      result(text);
      provider.dispose();
    };
    const key = TurnJournal.key("cleanup", 0n);

    await provider.start();
    await settle();
    const socket = FakeWebSocket.instances.at(-1)!;
    fixture.onFrame?.(new Float32Array(128).fill(0.5), 16_000);
    await settleLong();
    provider.stop();
    await settleLong();
    expect(await store.loadRecords(key)).toHaveLength(1);
    socket.onmessage?.({ data: JSON.stringify({ type: "final", text: "committed" }) });
    await settleLong();

    expect(result).toHaveBeenCalledWith("committed");
    expect(store.remove).toHaveBeenCalledOnce();
    expect(provider.getDiagnostic()).toMatchObject({ state: "completed", retainedBytes: 256 });
    expect(await store.loadRecords(key)).toHaveLength(1);
    allowRemoval();
    await settleLong();
    if (failRemoval) {
      expect(await store.loadRecords(key)).toHaveLength(1);
      expect(provider.getDiagnostic()).toMatchObject({ state: "completed", retainedBytes: 256 });
      expect(status).toHaveBeenCalledWith(expect.objectContaining({ code: "durability_cleanup_failed" }));
      return;
    }
    expect(await store.loadRecords(key)).toEqual([]);
    expect(provider.getDiagnostic().retainedBytes).toBe(0);
    expect(readStreamDiagnosticTelemetry()?.latest.retainedBytes).toBe(0);
  });

  it("starts with a fresh session identity when retained audio has expired", async () => {
    class ExpiringStore extends MemoryTurnJournalStore {
      async prepareRestore(key: string): Promise<boolean> {
        await this.remove(key);
        return false;
      }
    }
    const store = new ExpiringStore();
    const oldSessionId = "expired-session";
    const oldJournal = new TurnJournal(store, oldSessionId, 0n, 16 * 1024 * 1024, "persistent");
    await oldJournal.append({ sequence: 0n, startSample: 0n, endSample: 2n, audio: new Uint8Array([1, 2]).buffer, sha256: new ArrayBuffer(0) });
    rememberUnfinishedSession({ sessionId: oldSessionId, resumeToken: "expired-token" });
    provider = fixture.createProvider({
      journalFactory: () => new TurnJournal(store, oldSessionId, 0n, 16 * 1024 * 1024, "persistent"),
    });
    provider.onStatus = status;

    await provider.start();
    await settle();

    expect(await store.load(TurnJournal.key(oldSessionId, 0n))).toBeUndefined();
    expect(FakeWebSocket.instances.at(-1)?.start.sessionId).not.toBe(oldSessionId);
    expect(status).toHaveBeenCalledWith(expect.objectContaining({ code: "retention_expired" }));
  });

  it("treats a mid-recording final as backend loss and reconnects", async () => {
    await provider.start();
    await settle();
    const socket = FakeWebSocket.instances[0]!;
    fixture.onFrame?.(new Float32Array(128).fill(0.5), 16_000);
    await settle();

    socket.onmessage?.({ data: JSON.stringify({ type: "final", text: "" }) });
    await settle();
    expect(result).not.toHaveBeenCalled();
    expect(status).toHaveBeenCalledWith(expect.objectContaining({ code: "backend_degraded" }));

    socket.readyState = FakeWebSocket.CLOSED;
    socket.onclose?.();
    await vi.advanceTimersByTimeAsync(1_000);
    await settle();
    expect(FakeWebSocket.instances).toHaveLength(2);
  });

  it("keeps a recoverable backend restart in the reconnect path", async () => {
    await provider.start();
    await settle();
    const socket = FakeWebSocket.instances[0]!;
    const onError = vi.fn();
    provider.onError = onError;
    fixture.onFrame?.(new Float32Array(128).fill(0.5), 16_000);
    await settle();

    socket.onmessage?.({ data: JSON.stringify({ type: "error", code: "backend_restart", text: "backend restarted" }) });
    await settle();

    expect(onError).not.toHaveBeenCalled();
    expect(status).toHaveBeenCalledWith(expect.objectContaining({ code: "backend_restart" }));
    expect(provider.getDiagnostic().state).not.toBe("failed");

    socket.readyState = FakeWebSocket.CLOSED;
    socket.onclose?.();
    await vi.advanceTimersByTimeAsync(1_000);
    await settle();
    expect(FakeWebSocket.instances).toHaveLength(2);
  });

  it("ignores a late close from a stale socket after reconnect ownership moves", async () => {
    await provider.start();
    await settle();
    const first = FakeWebSocket.instances[0]!;
    fixture.onFrame?.(new Float32Array(128).fill(0.5), 16_000);
    await settle();

    first.readyState = FakeWebSocket.CLOSED;
    first.onclose?.();
    await vi.advanceTimersByTimeAsync(1_000);
    await settle();

    expect(FakeWebSocket.instances).toHaveLength(2);
    const second = FakeWebSocket.instances[1]!;
    expect(second.readyState).toBe(FakeWebSocket.OPEN);

    expect(provider.getDiagnostic().statusCodes).toContain("replaying");

    // A browser can deliver the old socket's close callback after the
    // replacement has opened. It must not schedule a third replay socket.
    first.onclose?.();
    await vi.advanceTimersByTimeAsync(1_000);
    await settle();
    expect(FakeWebSocket.instances).toHaveLength(2);
  });

  it("does not reacquire a track after an intentional final", async () => {
    await provider.start();
    await settle();
    const stream = provider.getStream()!;
    const track = stream.getTracks()[0] as unknown as FakeTrack;
    provider.stop();
    track.readyState = "ended";
    track.onended?.();
    await settle();
    expect(getUserMedia).toHaveBeenCalledOnce();
  });

  it("clears the pending acknowledgement notice when the server reports progress", async () => {
    await provider.start();
    await settle();
    const socket = FakeWebSocket.instances[0]!;
    await vi.advanceTimersByTimeAsync(1_000);
    expect(status).toHaveBeenCalledWith(expect.objectContaining({ code: "server_ack_pending" }));

    socket.onmessage?.({ data: JSON.stringify({ type: "status", code: "processed_acknowledgement", text: "processed", processedSequence: 0 }) });
    await vi.advanceTimersByTimeAsync(1_000);
    expect(status.mock.calls.filter(([value]) => value.code === "server_ack_pending")).toHaveLength(1);
  });

  it("surfaces a clean backend error without leaking a dial string", async () => {
    await provider.start();
    await settle();
    const socket = FakeWebSocket.instances[0]!;
    const onError = vi.fn();
    provider.onError = onError;
    socket.onmessage?.({ data: JSON.stringify({ type: "error", code: "backend_unavailable", text: "dial tcp 127.0.0.1:19630: connect: connection refused" }) });
    expect(onError).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({
      source: "transcription",
      code: "transcription_failed",
      category: "dependency",
      retry: true,
      message: expect.any(String),
    }));
    expect(JSON.stringify(onError.mock.calls[0]?.[0])).not.toContain("127.0.0.1:19630");
  });

	it("delivers an empty final after an intentional stop", async () => {
    await provider.start();
    await settle();
    const socket = FakeWebSocket.instances[0]!;
    provider.stop();
    await settle();
    socket.onmessage?.({ data: JSON.stringify({ type: "final", text: "   " }) });
		await vi.waitFor(() => expect(result).toHaveBeenCalledWith(""));
	});

  it("recovers retained PCM when the socket closes after stop", async () => {
		await provider.start();
		await settle();
		identifyLocalRoute(FakeWebSocket.instances[0]!);
		fixture.onFrame?.(new Float32Array(128).fill(0.5), 16_000);
		await settle();
		FakeWebSocket.autoOpen = false;
		provider.stop();
		for (const delay of [1_000, 2_000, 4_000, 8_000, 8_000]) {
			FakeWebSocket.instances.at(-1)!.onclose?.();
			await vi.advanceTimersByTimeAsync(delay);
			await settleLong();
		}
		FakeWebSocket.instances.at(-1)!.onclose?.();
		await settleLong();
		expect(transcribeRetained).toHaveBeenCalledOnce();
		expect(result).toHaveBeenCalledWith("recovered");
	});

  it.each(["degraded", "unrecognized", "", "rejected"])(
    "keeps an uncertain streaming segment (%j) and its final echo out of text-only sinks", async (policy) => {
      const segment = vi.fn();
      const failure = vi.fn();
      provider.onSegmentFinal = segment;
      provider.onError = failure;
      await provider.start();
      await settle();
      const socket = FakeWebSocket.instances.at(-1)!;
      identifyLocalRoute(socket);
      fixture.onFrame?.(new Float32Array(1600).fill(0.5), 16_000);
      await settleLong();
      const send = (data: object) => socket.onmessage?.({ data: JSON.stringify(data) });
      send({ type: "speaker-status", enabled: true, profileConfigured: true });
      send({ type: "segment-final", text: "Send it.", segmentId: "one", speakerPolicy: policy });
      expect(loadUnfinishedSession()).toBeNull();
      send({ type: "segment-final", text: "Now.", segmentId: "two", speakerPolicy: "applied" });
      provider.stop();
      await settle();
      send({ type: "final", text: "Send it. Now.", processedEndSample: 1600, processedSequence: 0 });
      await settleLong();
      expect(segment).not.toHaveBeenCalled();
      expect(result).not.toHaveBeenCalled();
      expect(transcribeRetained).not.toHaveBeenCalled();
      expect(failure).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({
        code: policy === "rejected" ? "speaker_rejected" : "speaker_review_required",
      }));
      expect(journal.retainedBytes).toBeGreaterThan(0);
    },
  );

  it.each([true, false])("holds the whole revised final when a speaker needs review (review remains mounted=%s)", async mounted => {
    const review = vi.fn();
    const failure = vi.fn();
    provider.onReview = review;
    provider.onError = failure;
    provider.onSegmentFinal = vi.fn();
    await provider.start();
    await settle();
    const socket = FakeWebSocket.instances.at(-1)!;
    fixture.onFrame?.(new Float32Array(1600).fill(0.5), 16000);
    await settleLong();
    const send = (data: object) => socket.onmessage?.({ data: JSON.stringify(data) });
    send({ type: "segment-final", text: "Do not", segmentId: "one", speakerPolicy: "degraded" });
    send({ type: "segment-final", text: "send.", segmentId: "two", speakerPolicy: "applied" });
    if (!mounted) provider.onReview = null;
    provider.stop();
    await settle();
    send({ type: "final", text: "Do not send it.", processedEndSample: 1600, processedSequence: 0 });
    await settleLong();
    expect(result).not.toHaveBeenCalled();
    expect(provider.onSegmentFinal).not.toHaveBeenCalled();
    expect(transcribeRetained).not.toHaveBeenCalled();
    if (mounted) {
      expect(review).toHaveBeenCalledExactlyOnceWith("Do not send it.", "degraded");
      expect(failure).not.toHaveBeenCalled();
    } else {
      expect(review).not.toHaveBeenCalled();
      expect(failure).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ code: "speaker_review_required" }));
    }
  });

  it.each([
    ["speaker_mismatch", "speaker_mismatch", "speaker_mismatch"],
    ["speaker_mismatch", "separation_unavailable", undefined],
    ["speaker_mismatch", "unexpected details", undefined],
    [undefined, "speaker_mismatch", undefined],
  ])("only reports a common cause for withheld segments (%j, %j)", async (first, second, expected) => {
    const review = vi.fn();
    provider.onReview = review;
    provider.onSegmentFinal = vi.fn();
    await provider.start();
    const socket = FakeWebSocket.instances.at(-1)!;
    const send = (data: object) => socket.onmessage?.({ data: JSON.stringify(data) });
    fixture.onFrame?.(new Float32Array(1600).fill(0.5), 16000);
    const withheld = { type: "segment-final", text: "Do", segmentId: "one", speakerPolicy: "degraded" };
    send({ ...withheld, speakerPolicyCause: first });
    send({ ...withheld, speakerPolicyCause: "verification_unavailable" }); // Replayed ID.
    send({ ...withheld, text: "not", segmentId: "two", speakerPolicyCause: second });
    send({ ...withheld, text: "ever", segmentId: "three", speakerPolicyCause: "speaker_mismatch" });
    send({ type: "segment-final", text: "send.", segmentId: "four", speakerPolicy: "applied" });
    provider.stop();
    await settleLong();
    send({ type: "final", text: "Do not ever send.", processedEndSample: 1600, processedSequence: 0 });
    await settleLong();
    expect(provider.onSegmentFinal).not.toHaveBeenCalled();
    expect(result).not.toHaveBeenCalled();
    expect(review).toHaveBeenCalledExactlyOnceWith("Do not ever send.", "degraded", ...(expected ? [expected] : []));
  });

  it("clears a prior cause and treats a missing verdict after verification as generic review", async () => {
    const review = vi.fn();
    provider.onReview = review;
    for (const policy of ["degraded", undefined]) {
      journal = new TurnJournal(new MemoryTurnJournalStore(), "turn-" + policy, 0n, 16000, "memory");
      await provider.start();
      const socket = FakeWebSocket.instances.at(-1)!;
      const send = (data: object) => socket.onmessage?.({ data: JSON.stringify(data) });
      fixture.onFrame?.(new Float32Array(1600).fill(0.5), 16000);
      send({ type: "speaker-status", enabled: true, profileConfigured: true });
      send({ type: "segment-final", text: "Check", segmentId: "one", speakerPolicy: policy, speakerPolicyCause: "speaker_mismatch" });
      provider.stop();
      await settleLong();
      send({ type: "final", text: "Check.", processedEndSample: 1600, processedSequence: 0 });
      await settleLong();
    }
    expect(review.mock.calls).toEqual([["Check.", "degraded", "speaker_mismatch"], ["Check.", "degraded"]]);
    expect(result).not.toHaveBeenCalled();
  });

  it("keeps an early empty degraded interval through reconnect and holds any revised words for review", async () => {
    const review = vi.fn();
    provider.onReview = review;
    provider.onSegmentFinal = vi.fn();
    provider.preConnect("en");
    await settle();
    const first = FakeWebSocket.instances.at(-1)!;
    first.onmessage?.({ data: JSON.stringify({
      type: "segment-final", text: "", segmentId: "one", speakerPolicy: "degraded", speakerPolicyCause: "insufficient_speech",
    }) });
    await provider.start();
    fixture.onFrame?.(new Float32Array(1600).fill(0.5), 16000);
    await settleLong();
    expect(loadUnfinishedSession()).toBeNull();
    first.onclose?.();
    await vi.advanceTimersByTimeAsync(1000);
    const next = FakeWebSocket.instances.at(-1)!;
    expect(next).not.toBe(first);
    expect(next.start.sessionId).toBe(first.start.sessionId);
    provider.stop();
    await settleLong();
    next.onmessage?.({ data: JSON.stringify({
      type: "final", text: "Check.", processedEndSample: 1600, processedSequence: 0,
    }) });
    await settleLong();
    expect(provider.onSegmentFinal).not.toHaveBeenCalled();
    expect(review).toHaveBeenCalledExactlyOnceWith("Check.", "degraded", "insufficient_speech");
    expect(result).not.toHaveBeenCalled();
  });

  it("archives withheld speech before another provider can resume the old turn", async () => {
    class Store extends MemoryTurnJournalStore {
      markRetired = vi.fn(async (_key: string, _complete?: unknown) => {});
    }
    const store = new Store();
    const factory = (id: string) => new TurnJournal(store, id, 0n, 16000, "persistent");
    provider = fixture.createProvider({ journalFactory: factory });
    const error = vi.fn(() => {
      expect(loadUnfinishedSession()).toBeNull();
      provider.dispose();
    });
    provider.onError = error;
    await provider.start();
    await settleLong();
    const initial = loadUnfinishedSession()!;
    const socket = FakeWebSocket.instances.at(-1)!;
    fixture.onFrame?.(new Float32Array(1600).fill(0.5), 16000);
    await settleLong();
    provider.stop();
    await settleLong();
    const send = (data: object) => socket.onmessage?.({ data: JSON.stringify(data) });
    send({ type: "status", code: "processed_acknowledgement", processedSequence: 0 });
    send({ type: "segment-final", segmentId: "first", text: "Private words.", speakerPolicy: "degraded" });
    send({ type: "final", text: "Private words.", processedEndSample: 1600, processedSequence: 0 });
    await settleLong();
    expect(error).toHaveBeenCalledOnce();
    expect(store.markRetired).toHaveBeenCalledExactlyOnceWith(initial.sessionId + ":0", expect.objectContaining({
      sessionId: initial.sessionId, nextSample: 1600n, retainedBytes: 3200,
    }));
    provider = fixture.createProvider({ journalFactory: factory });
    await provider.start();
    await settleLong();
    expect(loadUnfinishedSession()?.sessionId).not.toBe(initial.sessionId);
    expect(FakeWebSocket.instances.at(-1)!.sendAudio).not.toHaveBeenCalled();
  });

  it.each(["", "Send the invoice."])("signals exclusion before a filtered final %j without retrying rejected audio", async text => {
    const excluded = vi.fn();
    provider.onSegmentRejected = excluded;
    const review = vi.fn();
    provider.onReview = review;
    await provider.start();
    await settle();
    const socket = FakeWebSocket.instances.at(-1)!;
    identifyLocalRoute(socket);
    fixture.onFrame?.(new Float32Array(1600).fill(0.5), 16_000);
    await settle();
    provider.stop();
    await settle();
    socket.onmessage?.({ data: JSON.stringify({ type: "segment-rejected", speakerPolicyCause: "verification_unavailable" }) });
    socket.onmessage?.({ data: JSON.stringify({
      type: "final", text, processedEndSample: 1600, processedSequence: 0,
    }) });
    await settleLong();
    expect(review).not.toHaveBeenCalled();
    expect(transcribeRetained).not.toHaveBeenCalled();
    expect(excluded).toHaveBeenCalledExactlyOnceWith(0, 0, 0, "verification_unavailable");
    expect(excluded).toHaveBeenCalledBefore(result);
    expect(result).toHaveBeenCalledExactlyOnceWith(text);
  });

  it("allows review on a fresh turn after a previous turn committed a segment", async () => {
    const review = vi.fn();
    provider.onReview = review;
    for (const text of ["Hello.", ""]) {
      journal = new TurnJournal(new MemoryTurnJournalStore(), "turn-" + text, 0n, 16 * 1024 * 1024, "memory");
      await provider.start();
      await settle();
      const socket = FakeWebSocket.instances.at(-1)!;
      identifyLocalRoute(socket);
      fixture.onFrame?.(new Float32Array(1600).fill(0.5), 16_000);
      await settle();
      provider.stop();
      await settle();
      if (text) socket.onmessage?.({ data: JSON.stringify({ type: "segment-final", segmentId: "one", text }) });
      socket.onmessage?.({ data: JSON.stringify({
        type: "final", text, reviewText: text ? "" : "Thanks.", processedEndSample: 1600, processedSequence: 0,
      }) });
      await settleLong();
    }
    expect(result).toHaveBeenCalledExactlyOnceWith("Hello.");
    expect(review).toHaveBeenCalledExactlyOnceWith("Thanks.");
  });

  it.each([true, false])("distinguishes confirmed no-speech from unknown empty finals (confirmed=%s)", async (confirmed) => {
    const failure = vi.fn();
    provider.onError = failure;
    await provider.start();
    await settle();
    const socket = FakeWebSocket.instances.at(-1)!;
    fixture.onFrame?.(new Float32Array(1600), 16000);
    await settle();
    provider.stop();
    await settle();
    const event = voiceProtobufEvent({ event: { case: "done", value: {
      finalText: "", terminalReason: "completed", processedSequence: 0n, processedEndSample: 1600n,
      noSpeechDetected: confirmed,
    } } });
    socket.onmessage?.({ data: JSON.stringify(event) });
    await settleLong();
    expect(transcribeRetained).not.toHaveBeenCalled();
    if (confirmed) {
      expect(result).toHaveBeenCalledExactlyOnceWith("");
      expect(failure).not.toHaveBeenCalled();
      expect(provider.getLastTurnAudio()?.blob.size).toBeGreaterThan(3200);
      expect(provider.getDiagnostic().noSpeechDetected).toBe(true);
    } else {
      expect(result).not.toHaveBeenCalled();
      expect(failure).toHaveBeenCalledWith(expect.objectContaining({ code: "retained_route_unavailable" }));
    }
  });

  it("delivers covered review text only to the review handler without replay", async () => {
    const review = vi.fn();
    provider.onReview = review;
    await provider.start();
    await settle();
    const socket = FakeWebSocket.instances.at(-1)!;
    identifyLocalRoute(socket);
    fixture.onFrame?.(new Float32Array(1_600).fill(0.5), 16_000);
    await settle();
    provider.stop();
    await settle();
    const data = JSON.stringify({
      type: "final", text: "", reviewText: "Thank you.", processedEndSample: 1600, processedSequence: 0,
    });
    socket.onmessage?.({ data });
    socket.onmessage?.({ data });
    await settleLong();
    expect(review).toHaveBeenCalledExactlyOnceWith("Thank you.");
    expect(result).not.toHaveBeenCalled();
    expect(transcribeRetained).not.toHaveBeenCalled();
  });

  it.each(["local", "cloud", "partial", "conflicting", "preconnected conflict"])("checks %s identity on an incomplete final", async mode => {
    const failure = vi.fn();
    provider.onError = failure;
    if (mode === "preconnected conflict") {
      provider.preConnect("en");
      await settle();
      identifyLocalRoute(FakeWebSocket.instances.at(-1)!);
    }
    await provider.start();
    await settleLong();
    const socket = FakeWebSocket.instances.at(-1)!;
    if (mode === "conflicting") identifyLocalRoute(socket);
    fixture.onFrame?.(new Float32Array(3200).fill(.5), 16000);
    await settleLong();
    provider.stop();
    const event = voiceProtobufEvent({ event: { case: "done", value: {
      finalText: "", terminalReason: "incomplete_coverage", providerTier: mode === "cloud" ? 2 : 1,
      providerId: mode === "partial" ? "" : "whisper-stt", modelId: "whisper-small",
    } } });
    socket.onmessage?.({data: JSON.stringify(event)});
    await settleLong();
    if (mode === "local") {
      expect(transcribeRetained).toHaveBeenCalledOnce();
      expect(transcribeRetained.mock.calls[0]![2]).toMatchObject({providerId: "whisper-stt", modelId: "whisper-small", providerTier: "local"});
      expect(result).toHaveBeenCalledExactlyOnceWith("recovered");
    } else {
      expect(transcribeRetained).not.toHaveBeenCalled();
      expect(failure).toHaveBeenCalledOnce();
      expect(result).not.toHaveBeenCalled();
    }
  });

  it("recovers a failed terminal with partial text once from the entire stopped local turn", async () => {
    const failure = vi.fn();
    provider.onError = failure;
    await provider.start();
    await settleLong();
    const socket = FakeWebSocket.instances.at(-1)!;
    identifyLocalRoute(socket);
    fixture.onFrame?.(new Float32Array(3200).fill(0.5), 16000);
    await settleLong();
    socket.onmessage?.({ data: JSON.stringify({ type: "segment-final", text: "Only part", segmentId: "one" }) });
    socket.onmessage?.({ data: JSON.stringify({ type: "status", code: "processed_acknowledgement", processedSequence: 0 }) });
    await settleLong();
    provider.stop();
    const event = voiceProtobufEvent({ event: { case: "done", value: {
      finalText: "Only part", terminalReason: "incomplete_coverage", processedSequence: 0n, processedEndSample: 1600n,
    } } });
    socket.onmessage?.({ data: JSON.stringify(event) });
    socket.onmessage?.({ data: JSON.stringify(event) });
    await settleLong();
    expect(failure).not.toHaveBeenCalled();
    expect(transcribeRetained).toHaveBeenCalledOnce();
    expect(transcribeRetained.mock.calls[0]![0].size).toBe(44 + 3200 * 2);
    expect(transcribeRetained.mock.calls[0]![2]).toMatchObject({ modelId: "whisper-medium", providerTier: "local" });
    expect(result).toHaveBeenCalledExactlyOnceWith("recovered");
    expect(provider.getDiagnostic().terminalReason).toBe("http_fallback");
  });

  it.each(["empty", "rejected", "unidentified", "degraded"])("does not finalize partial words after %s recovery", async (mode) => {
    const failure = vi.fn();
    provider.onError = failure;
    await provider.start();
    await settleLong();
    const socket = FakeWebSocket.instances.at(-1)!;
    if (mode !== "unidentified") identifyLocalRoute(socket);
    fixture.onFrame?.(new Float32Array(3200).fill(0.5), 16000);
    await settleLong();
    socket.onmessage?.({ data: JSON.stringify({ type: "segment-final", text: "Only part", segmentId: "one" }) });
    if (mode === "degraded") socket.onmessage?.({ data: JSON.stringify({ type: "segment-final", text: "Withheld", segmentId: "two", speakerPolicy: "degraded" }) });
    if (mode === "rejected") socket.onmessage?.({ data: JSON.stringify({ type: "segment-rejected", segmentIndex: 1 }) });
    if (mode === "empty") transcribeRetained.mockResolvedValueOnce("   ");
    provider.stop();
    await settleLong();
    socket.onmessage?.({ data: JSON.stringify({ type: "error", code: "incomplete_coverage" }) });
    await settleLong();
    expect(result).not.toHaveBeenCalled();
    expect(failure).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({
      code: mode === "rejected" ? "speaker_rejected" : mode === "degraded" ? "speaker_review_required" : "incomplete_coverage",
    }));
    if (mode === "rejected" || mode === "degraded") expect(loadUnfinishedSession()).toBeNull();
    else expect(loadUnfinishedSession()).toMatchObject({ sessionId: expect.any(String) });
    expect(provider.canRetryRetained()).toBe(mode === "empty");
    if (mode === "empty") {
      expect(transcribeRetained).toHaveBeenCalledOnce();
      expect(provider.retryRetained()).toBe(true);
      await settleLong();
      expect(result).toHaveBeenCalledExactlyOnceWith("recovered");
    } else {
      expect(transcribeRetained).not.toHaveBeenCalled();
      expect(provider.retryRetained()).toBe(false);
    }
  });

  it("does not accept final text when the server confirms only part of the captured audio", async () => {
    await provider.start();
    await settle();
    const socket = FakeWebSocket.instances.at(-1)!;
    identifyLocalRoute(socket);
    fixture.onFrame?.(new Float32Array(1_600).fill(0.5), 16_000);
    await settle();
    provider.stop();

    socket.onmessage?.({ data: JSON.stringify({
      type: "final", text: "missing the last word", processedEndSample: 800, processedSequence: 0,
    }) });
    await settleLong();

    expect(result).not.toHaveBeenCalledWith("missing the last word");
    expect(transcribeRetained).toHaveBeenCalledOnce();
    expect(provider.getDiagnostic()).toMatchObject({ processedEndSample: 800, terminalReason: "http_fallback" });
  });

	it("replays a stopped stream before trying unary recovery", async () => {
		await provider.start();
		await settle();
		const first = FakeWebSocket.instances.at(-1)!;
		first.onmessage?.({ data: JSON.stringify({
			type: "status", code: "provider_identity", providerId: "sherpa-stt",
			modelId: "sherpa-onnx/streaming-zipformer-en-2023-06-26", providerTier: "local",
		}) });
		fixture.onFrame?.(new Float32Array(1_600).fill(0.5), 16_000);
		await settle();
		provider.stop();
		first.readyState = FakeWebSocket.CLOSED;
		first.onclose?.();
		await settle();

		// Stop fences further microphone capture, but the bounded reconnect
		// budget still owns the retained, unacknowledged journal tail.
		await vi.advanceTimersByTimeAsync(1_000);
		await settleLong();
		const replay = FakeWebSocket.instances.at(-1)!;
		expect(FakeWebSocket.instances).toHaveLength(2);
		expect(replay.sendAudio).toHaveBeenCalledOnce();
		expect(replay.end).toHaveBeenCalledOnce();
		expect(transcribeRetained).not.toHaveBeenCalled();

		replay.onmessage?.({ data: JSON.stringify({ type: "final", text: "complete recovered tail", processedEndSample: 1_600, processedSequence: 0 }) });
		await settleLong();
		expect(result).toHaveBeenCalledWith("complete recovered tail");
		expect(provider.getDiagnostic()).toMatchObject({ state: "completed", processedEndSample: 1_600 });
	});

  it.each(["terminal", "watchdog"])("reissues a lost End after replay and handles %s", async (outcome) => {
    await provider.start();
    await settleLong();
    const first = FakeWebSocket.instances[0]!;
    identifyLocalRoute(first);
    const captured = PCM_WIRE_BATCH_SAMPLES + 128;
    fixture.onFrame?.(new Float32Array(captured).fill(0.25), 16_000);
    await settleLong();
    provider.stop();
    await settleLong();
    expect(first.end).toHaveBeenCalledOnce();
    const tail = first.sendAudio.mock.calls.at(-1)?.[0];
    expect(tail).toMatchObject({
      sequence: 1n, startSample: BigInt(PCM_WIRE_BATCH_SAMPLES), endSample: BigInt(captured),
    });
    first.readyState = FakeWebSocket.CLOSED;
    first.onclose?.();
    await vi.advanceTimersByTimeAsync(1_000);
    await settleLong();
    const resumed = FakeWebSocket.instances[1]!;
    expect(resumed.start.sessionId).toBe(first.start.sessionId);
    expect(resumed.sendAudio).toHaveBeenLastCalledWith(tail);
    expect(resumed.end).toHaveBeenCalledOnce();
    expect(resumed.end.mock.invocationCallOrder[0]).toBeGreaterThan(resumed.sendAudio.mock.invocationCallOrder.at(-1)!);
    expect(result).not.toHaveBeenCalled();

    if (outcome === "terminal") {
      resumed.onmessage?.({ data: JSON.stringify({
        type: "final", text: "complete retained turn", processedEndSample: captured, processedSequence: 1,
      }) });
    }
    await vi.advanceTimersByTimeAsync(FALLBACK_MIN_DELAY_MS);
    await settleLong();
    if (outcome === "terminal") {
      expect(result).toHaveBeenCalledExactlyOnceWith("complete retained turn");
      expect(transcribeRetained).not.toHaveBeenCalled();
    } else {
      expect(transcribeRetained).toHaveBeenCalledOnce();
      expect(result).toHaveBeenCalledExactlyOnceWith("recovered");
    }
  });

	it("recovers retained PCM when a stopped turn receives an empty final", async () => {
    await provider.start();
    await settle();
    identifyLocalRoute(FakeWebSocket.instances[0]!);
    fixture.onFrame?.(new Float32Array(128).fill(0.5), 16_000);
    await settle();
    const socket = FakeWebSocket.instances[0]!;
    provider.stop();
    await settle();
    socket.onmessage?.({ data: JSON.stringify({ type: "final", text: "" }) });
    await settle();
    expect(transcribeRetained).toHaveBeenCalledOnce();
    await vi.waitFor(() => expect(result).toHaveBeenCalledWith("recovered"));
  });

  it("announces bounded recovery before using the retained-audio path", async () => {
    await provider.start();
    await settle();
    identifyLocalRoute(FakeWebSocket.instances[0]!);
    fixture.onFrame?.(new Float32Array(128).fill(0.5), 16_000);
    await settle();
    const socket = FakeWebSocket.instances[0]!;
    provider.stop();
    FakeWebSocket.autoOpen = false;
    socket.readyState = FakeWebSocket.CLOSED;
    socket.onclose?.();
    for (const delay of [1_000, 2_000, 4_000, 8_000, 8_000]) {
      await vi.advanceTimersByTimeAsync(delay);
      FakeWebSocket.instances.at(-1)!.onclose?.();
      await settleLong();
    }
    await settleLong();
    expect(status).toHaveBeenCalledWith(expect.objectContaining({
      code: "buffered_recovery",
      message: "Streaming degraded; recovering retained audio through bounded batch transcription.",
    }));
    await vi.waitFor(() => expect(result).toHaveBeenCalledWith("recovered"));
  });

  it("clears the final-pending notice when the final arrives", async () => {
    await provider.start();
    await settle();
    const socket = FakeWebSocket.instances[0]!;
    fixture.onFrame?.(new Float32Array(128).fill(0.5), 16_000);
    await settle();
    provider.stop();
    await vi.advanceTimersByTimeAsync(3_000);
    const pendingCount = status.mock.calls.filter(([value]) => value.code === "final_pending").length;
    expect(pendingCount).toBe(1);
    socket.onmessage?.({ data: JSON.stringify({ type: "final", text: "done" }) });
    await vi.advanceTimersByTimeAsync(3_000);
    expect(status.mock.calls.filter(([value]) => value.code === "final_pending")).toHaveLength(pendingCount);
  });

  it("measures the shared stop marker through the 120 ms settle window to a real stream final", async () => {
    // Vitest 2 (the Audio Tools UI runner) advances timers but does not fake
    // performance.now by default. Drive the monotonic clock explicitly so
    // this assertion verifies the 120 ms settle plus the 80 ms final wait in
    // both the package's Vitest 3 runner and consumer Vitest 2 bridges.
    let monotonicMs = 0;
    vi.spyOn(globalThis.performance, "now").mockImplementation(() => monotonicMs);
    await provider.start();
    await settle();
    const socket = FakeWebSocket.instances[0]!;
    fixture.onFrame?.(new Float32Array(128).fill(0.5), 16_000);
    await settle();

    // The shared capture action marks stop before its user-tap encoder settle.
    provider.markStopRequested();
    monotonicMs += 120;
    await vi.advanceTimersByTimeAsync(120);
    provider.stop();
    await settle();
    monotonicMs += 80;
    await vi.advanceTimersByTimeAsync(80);
    socket.onmessage?.({ data: JSON.stringify({ type: "final", text: "done" }) });
    await settle();

    expect(provider.getDiagnostic()).toMatchObject({
      stopToFinalTailMs: 200,
      terminalReason: "final",
    });
  });

  it("uses retained-audio recovery even when the fallback transcript is empty", async () => {
    transcribeRetained.mockResolvedValueOnce("   ");
    await provider.start();
    await settle();
    identifyLocalRoute(FakeWebSocket.instances.at(-1)!);
    fixture.onFrame?.(new Float32Array(128).fill(0.5), 16_000);
    await settle();
    provider.stop();
    FakeWebSocket.autoOpen = false;
    for (const delay of [1_000, 2_000, 4_000, 8_000, 8_000]) {
      const socket = FakeWebSocket.instances.at(-1)!;
      socket.readyState = FakeWebSocket.CLOSED;
      socket.onclose?.();
      await vi.advanceTimersByTimeAsync(delay);
      await settle();
    }
    const exhausted = FakeWebSocket.instances.at(-1)!;
    exhausted.readyState = FakeWebSocket.CLOSED;
    exhausted.onclose?.();
    await settle();
    expect(result).toHaveBeenCalledWith("");
  });

  it("reacquires an ended track without replacing the socket or journal", async () => {
    await provider.start();
    await settle();
    const active = provider.getStream()!;
    const track = active.getTracks()[0] as unknown as FakeTrack;
    track.readyState = "ended";
    track.onended?.();
    await settle();
    expect(getUserMedia).toHaveBeenCalledTimes(2);
    expect(provider.getStream()).not.toBe(active);
    expect(FakeWebSocket.instances).toHaveLength(1);
    expect(status).toHaveBeenCalledWith(expect.objectContaining({ code: "mic_reacquired" }));
  });

  it("cuts off a revoked microphone and preserves the interrupted PCM outside the next turn", async () => {
    await provider.start();
    await settle();
    const socket = FakeWebSocket.instances[0]!;
    const capturedSamples = PCM_WIRE_BATCH_SAMPLES * 2 + 123;
    const oldFrame = fixture.onFrame!;
    oldFrame(new Float32Array(capturedSamples).fill(0.5), 16_000);
    await settleLong();
    expect(socket.sendAudio).toHaveBeenCalled();
    const previouslySent = socket.sendAudio.mock.calls.length;

    vi.stubGlobal("navigator", { permissions: { query: async () => ({ state: "denied" }) } });
    const track = provider.getStream()!.getTracks()[0] as unknown as FakeTrack;
    track.readyState = "ended";
    track.onended?.();
    await settleLong();
    expect(getUserMedia).toHaveBeenCalledOnce();
    expect(socket.close).toHaveBeenCalledOnce();
    expect(loadUnfinishedSession()).toBeNull();
    expect(provider.getDiagnostic()).toMatchObject({ state: "cancelled", terminalReason: "mic_permission_revoked" });
    expect(journal.read().nextSample).toBe(BigInt(capturedSamples));
    expect(journal.retainedBytes).toBe(capturedSamples * 2);
    expect(provider.getLastTurnAudio()?.blob.size).toBe(44 + capturedSamples * 2);

    oldFrame(new Float32Array(800).fill(0.9), 16_000);
    socket.onmessage?.({ data: JSON.stringify({ type: "final", text: "stale" }) });
    socket.onclose?.();
    await vi.advanceTimersByTimeAsync(30_000);
    expect(socket.sendAudio).toHaveBeenCalledTimes(previouslySent);
    expect(socket.end).not.toHaveBeenCalled();
    expect(result).not.toHaveBeenCalled();
    expect(transcribeRetained).not.toHaveBeenCalled();
    expect(FakeWebSocket.instances).toHaveLength(1);

    const next = fixture.createProvider();
    next.preConnect("en");
    await next.start();
    const nextSocket = FakeWebSocket.instances[1]!;
    expect(nextSocket.start.sessionId).not.toBe(socket.start.sessionId);
    expect(nextSocket.sendAudio).not.toHaveBeenCalled();
    expect(journal.read().nextSample).toBe(BigInt(capturedSamples));
  });

  it("reports mute and unmute without closing the active socket", async () => {
    await provider.start();
    await settle();
    const socket = FakeWebSocket.instances[0]!;
    const track = provider.getStream()!.getTracks()[0] as unknown as FakeTrack;
    track.onmute?.();
    track.onunmute?.();
    expect(socket.readyState).toBe(FakeWebSocket.OPEN);
    expect(status).toHaveBeenCalledWith(expect.objectContaining({ code: "mic_muted" }));
    expect(status).toHaveBeenCalledWith(expect.objectContaining({ code: "mic_unmuted" }));
  });

  it("terminates with mic_source_lost while retaining the recovery journal when reacquisition fails", async () => {
    await provider.start();
    await settle();
    fixture.onFrame?.(new Float32Array(301).fill(0.5), 48000);
    getUserMedia.mockRejectedValueOnce(new Error("permission revoked"));
    const track = provider.getStream()!.getTracks()[0] as unknown as FakeTrack;
    const onError = vi.fn();
    provider.onError = onError;
    track.readyState = "ended";
    track.onended?.();
    await settle();
    expect(status).toHaveBeenCalledWith(expect.objectContaining({ code: "mic_reacquiring" }));
    expect(status).toHaveBeenCalledWith(expect.objectContaining({ code: "mic_source_lost" }));
    expect(onError).toHaveBeenCalledOnce();
    await settleLong();
    expect(provider.getLastTurnAudio()?.blob.size).toBe(44 + 101 * 2);
    expect(journal.nextSample).toBe(101n);
    expect(loadUnfinishedSession()).toBeNull();
    expect(FakeWebSocket.instances[0]!.sendAudio).not.toHaveBeenCalled();
    expect(provider.getDiagnostic()).toMatchObject({ state: "failed", terminalReason: "mic_source_lost" });
  });

  it("releases a reacquired stream when its capture graph cannot be created", async () => {
    await provider.start();
    await settle();
    const originalTrack = provider.getStream()!.getTracks()[0] as unknown as FakeTrack;
    const reacquired = fixture.streams[0]!;
    const onError = vi.fn();
    provider.onError = onError;
    provider.captureFactory = vi.fn(async () => {
      throw new Error("AudioWorklet and ScriptProcessor setup failed");
    });

    originalTrack.readyState = "ended";
    originalTrack.onended?.();
    await settle();

    expect(getUserMedia).toHaveBeenCalledTimes(2);
    expect(reacquired.track.stop).toHaveBeenCalledOnce();
    expect(provider.getStream()).toBeNull();
    expect(getActiveMicLeases().some((lease) => lease.owner === "voice-stream")).toBe(false);
    expect(status).toHaveBeenCalledWith(expect.objectContaining({ code: "mic_source_lost" }));
    expect(onError).toHaveBeenCalledOnce();
    expect(provider.getDiagnostic()).toMatchObject({ state: "failed", terminalReason: "mic_source_lost" });
  });

  it("drops PCM frames after tail-drop is armed", async () => {
    await provider.start();
    await settle();
    const socket = FakeWebSocket.instances[0]!;
    fixture.onFrame?.(new Float32Array(128).fill(0.5), 16_000);
    await settle();
    const beforeDrop = socket.send.mock.calls.length;
    provider.dropTail();
    fixture.onFrame?.(new Float32Array(128).fill(0.5), 16_000);
    await settle();
    expect(socket.send.mock.calls.length).toBe(beforeDrop);
  });

  it("clears tail-drop on the next start", async () => {
    await provider.start();
    await settle();
    provider.dropTail();
    provider.stop();
    FakeWebSocket.instances.at(-1)?.onmessage?.({ data: JSON.stringify({ type: "final", text: "" }) });
    await settleLong();
    await provider.start();
    await settle();
    fixture.onFrame?.(new Float32Array(128).fill(0.5), 16_000);
    await settle();
    expect(provider.getDiagnostic().capturedSequence).toBe(0);
  });

  it("drops the whole-turn retry copy at its fixed recovery budget", async () => {
    provider.dispose();
    provider = fixture.createProvider({
      maxRetainedTurnAudioBytes: 512,
      journalFactory: () => new TurnJournal(new MemoryTurnJournalStore(), "bounded-retry", 0n, 16 * 1024 * 1024, "memory"),
    });
    await provider.start();
    await settle();
    fixture.onFrame?.(new Float32Array(1_600).fill(0.5), 16_000);
    await settle();
    provider.stop();

    expect(provider.getLastTurnAudio()).toBeNull();
    expect(MAX_RETAINED_TURN_AUDIO_BYTES).toBe(16 * 1024 * 1024);
  });

  it("captures and acknowledges a 60-minute session with bounded journal retention", async () => {
    vi.useRealTimers();
    const startedAt = performance.now();
    await provider.start();
    await settleLong();
    const socket = FakeWebSocket.instances[0]!;
    socket.sendAudio.mockImplementation((value) => {
      const sequence = Number(value.sequence);
      queueMicrotask(() => socket.onmessage?.({ data: JSON.stringify({ type: "status", code: "processed_acknowledgement", text: "processed", processedSequence: sequence }) }));
    });
    const frame = new Float32Array(BASELINE_FRAME_SAMPLES).fill(0.25);
    for (let index = 0; index < BASELINE_SIMULATED_SECONDS / BASELINE_FRAME_SECONDS; index += 1) {
      fixture.onFrame?.(frame, 16_000);
      // Pace each virtual minute through its real journal/transport chain.
      // A synchronous 115 MiB burst is outside bounded capture support.
      await (provider as unknown as { writes: Promise<void> }).writes;
    }
    const internals = provider as unknown as { writes: Promise<void> };
    await internals.writes;
    await internals.writes;
    const journal = (provider as unknown as { journal: TurnJournal | null }).journal;
    const snapshot = journal?.read();
    const wireIntervals = socket.sendAudio.mock.calls.map(([value]) => ({
      sequence: Number(value.sequence),
      startSample: Number(value.startSample),
      endSample: Number(value.endSample),
    }));
    const expectedIntervalCount = BASELINE_SIMULATED_SECONDS * 16_000 / PCM_WIRE_BATCH_SAMPLES;
    const intervalAccounting = wireIntervals.length === expectedIntervalCount && wireIntervals.every((interval, index) => (
      interval.sequence === index
      && interval.startSample === index * PCM_WIRE_BATCH_SAMPLES
      && interval.endSample === (index + 1) * PCM_WIRE_BATCH_SAMPLES
    ));
    const wallClockMs = performance.now() - startedAt;
    const wireRate = wireIntervals.length / BASELINE_SIMULATED_SECONDS;
    const retainedBytes = snapshot?.retainedBytes ?? Number.POSITIVE_INFINITY;
    expect(intervalAccounting).toBe(true);
    expect(wireIntervals).toHaveLength(expectedIntervalCount);
    expect(wallClockMs).toBeLessThan(60_000);
    expect(retainedBytes).toBeLessThanOrEqual(2 * PCM_WIRE_BATCH_SAMPLES * 2);
    expect(wireIntervals.length).toBe(BASELINE_SIMULATED_SECONDS * 16_000 / PCM_WIRE_BATCH_SAMPLES);
    expect(wireRate).toBeLessThanOrEqual(15);
    const telemetry = readStreamDiagnosticTelemetry()?.latest;
    expect(telemetry?.capturedSamples).toBe(BASELINE_SIMULATED_SECONDS * 16_000);
    expect(telemetry?.retainedBytes).toBeLessThanOrEqual(2 * PCM_WIRE_BATCH_SAMPLES * 2);
    provider.stop();
    await settleLong();
    socket.onmessage?.({ data: JSON.stringify({ type: "final", text: "completed terminal" }) });
    await settleLong();
    expect(result).toHaveBeenCalledWith("completed terminal");
    expect(provider.getDiagnostic().state).toBe("completed");
    expect(provider.getDiagnostic().terminalReason).toBe("final");
    // The budget for a simulated hour is 60 s of wall clock, asserted above.
    // The runner timeout sits above that budget on purpose: when it sat below,
    // a run that exceeded the budget under parallel load reported "timed out"
    // instead of the measurement, which is the difference between a signal and
    // a shrug. Let the assertion be the thing that fails.
  }, 90_000);

  // ── Browser-edge interval accounting ────────────────────────────────────
  //
  // `interval_accounting_exactly_once` in the soak harness reads
  // `sentSequence` and `processedSequence` off the published telemetry global,
  // not off the provider. Nothing asserted that those two fields ever leave
  // their -1 sentinel, so every published soak artifact has reported
  // `sent=-1 processed=-1` and the assertion has failed as "not collected"
  // while reading like "frames were dropped". These tests hold the seam the
  // soak depends on.
  it("coalesces worklet-rate status updates without delaying capture counters", async () => {
    const observed = vi.fn();
    provider.onDiagnostic = observed;
    await provider.start();
    await settleLong();
    observed.mockClear();

    const frame = new Float32Array(128).fill(0.5);
    for (let index = 0; index < 100; index += 1) fixture.onFrame?.(frame, 16_000);

    // The synchronous capture callback has no need to rerender the consumer
    // for each small quantum. Actual send and final status still publish.
    expect(observed).toHaveBeenCalledOnce();
    expect(provider.getDiagnostic().capturedSamples).toBe(12_800);
    await settleLong();
    expect(readStreamDiagnosticTelemetry()?.latest.capturedSamples).toBe(12_800);
  });

  it("advances the published sent cursor as batches reach the wire", async () => {
    await provider.start();
    await settle();
    const frame = new Float32Array(PCM_WIRE_BATCH_SAMPLES).fill(0.5);
    for (let index = 0; index < 4; index += 1) fixture.onFrame?.(frame, 16_000);
    await settleLong();

    const published = readStreamDiagnosticTelemetry()?.latest;
    expect(published?.capturedSequence).toBe(3);
    expect(published?.sentSequence).toBe(3);
  });

  it("advances the published processed cursor when the server acknowledges", async () => {
    await provider.start();
    await settle();
    const socket = FakeWebSocket.instances.at(-1)!;
    const frame = new Float32Array(PCM_WIRE_BATCH_SAMPLES).fill(0.5);
    for (let index = 0; index < 3; index += 1) fixture.onFrame?.(frame, 16_000);
    await settleLong();

    socket.onmessage?.({ data: JSON.stringify({ type: "status", code: "processed_acknowledgement", text: "processed", processedSequence: 2 }) });
    await settleLong();

    expect(readStreamDiagnosticTelemetry()?.latest.processedSequence).toBe(2);
  });

  it("still reports a sent cursor when frames are captured before the socket opens", async () => {
    FakeWebSocket.autoOpen = false;
    await provider.start();
    await settle();
    const frame = new Float32Array(PCM_WIRE_BATCH_SAMPLES).fill(0.5);
    for (let index = 0; index < 3; index += 1) fixture.onFrame?.(frame, 16_000);
    await settleLong();
    // Nothing has reached the wire yet; the sentinel is still honest here.
    expect(readStreamDiagnosticTelemetry()?.latest.sentSequence).toBe(-1);

    FakeWebSocket.instances.at(-1)!.onopen?.();
    await settleLong();

    expect(readStreamDiagnosticTelemetry()?.latest.sentSequence).toBe(2);
    expect(provider.getDiagnostic().statusCodes).toContain("stream_connected");
    expect(provider.getDiagnostic().statusCodes).not.toContain("replaying");
  });
});
