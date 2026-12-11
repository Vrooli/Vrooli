import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { FakeVoiceTransport as FakeWebSocket, type FakeVoiceConnection } from "../test/fakeVoiceTransport";
import { createPcmProviderFixture } from "../test/pcmProviderFixture";
import { loadUnfinishedSession } from "./sessionIdentity";
import { MemoryTurnJournalStore, TurnJournal, type JournalRecord } from "./turnJournal";
import { fallbackDelayMs, type PcmVoiceStreamProvider } from "./pcmVoiceStreamProvider";
import {
  _resetMicOwnershipForTesting,
  acquireMicStream,
  getActiveMicLeases,
  installMicLifecycleCleanup,
  releaseAllMicLeases,
} from "./voice/micOwnership";

class FailOnceJournalStore extends MemoryTurnJournalStore {
  private failed = false;

  override async appendRecord(key: string, record: JournalRecord): Promise<void> {
    if (!this.failed) {
      this.failed = true;
      throw new Error("poisoned journal write chain");
    }
    await super.appendRecord(key, record);
  }
}

async function settle(): Promise<void> {
  for (let index = 0; index < 8; index += 1) await Promise.resolve();
}

describe("ported capture-path behavior", () => {
  let provider: PcmVoiceStreamProvider;
  let fixture: ReturnType<typeof createPcmProviderFixture>;
  let transcribeRetained: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    transcribeRetained = vi.fn(async () => "recovered");
    fixture = createPcmProviderFixture({ transport: new FakeWebSocket(transcribeRetained) });

    provider = fixture.createProvider();
  });

  afterEach(() => fixture.dispose());

  async function start(): Promise<FakeVoiceConnection> {
    await provider.start();
    await settle();
    return FakeWebSocket.instances.at(-1)!;
  }

  function pushFrame(samples = 128): void {
    fixture.onFrame?.(new Float32Array(samples).fill(0.5), 16_000);
  }

  it("surfaces a poisoned journal write and keeps the promise chain usable", async () => {
    provider.dispose();
    const onError = vi.fn();
    const onDiagnostic = vi.fn();
    const store = new FailOnceJournalStore();
    provider = fixture.createProvider({
      journalFactory: () => new TurnJournal(store, "poisoned", 0n, 16 * 1024 * 1024, "memory"),
    });
    provider.onError = onError;
    provider.onDiagnostic = onDiagnostic;
    await start();
    pushFrame(1_600);
    await settle();

    await vi.waitFor(() => expect(onError).toHaveBeenCalledWith(expect.objectContaining({
      source: "capture",
      code: "audio_recovery_storage_failed",
      category: "internal",
      retry: true,
      message: expect.any(String),
    })));
    expect(provider.getDiagnostic()).toMatchObject({ state: "failed", terminalReason: "capture_write_failed" });
    expect(provider.getDiagnostic().errorCodes).toContain("capture_write_failed");
    expect(onDiagnostic).toHaveBeenCalled();

    pushFrame(1_600);
    await settle();
    expect(onError).toHaveBeenCalledOnce();
  });

  it("continues a turn with bounded memory when persistent journal storage is lost", async () => {
    provider.dispose();
    const onError = vi.fn();
    const onStatus = vi.fn();
    const store = new FailOnceJournalStore();
    provider = fixture.createProvider({
      journalFactory: () => new TurnJournal(store, "persistent-poisoned", 0n, 16 * 1024 * 1024, "persistent"),
    });
    provider.onError = onError;
    provider.onStatus = onStatus;
    await start();
    expect(provider.getDiagnostic().durability).toBe("persistent");
    const socket = FakeWebSocket.instances.at(-1)!;
    pushFrame(1_600);
    await settle();

    expect(provider.getDiagnostic()).toMatchObject({ durability: "reduced" });
    await vi.waitFor(() => expect(onStatus).toHaveBeenCalledWith(expect.objectContaining({ code: "durability_reduced" })));
    expect(onError).not.toHaveBeenCalled();

    pushFrame(1_600);
    await vi.waitFor(() => {
      expect(socket.send.mock.calls.filter(([payload]) => typeof payload === "object" && payload !== null && "sequence" in payload).length).toBe(2);
    });
  });

  it("rebases only a stale next-sample cursor after storage recovery", async () => {
    const journal = new TurnJournal(new MemoryTurnJournalStore(), "rebase", 0n, 16 * 1024 * 1024, "reduced");
    await journal.append({ sequence: 0n, startSample: 0n, endSample: 1_600n, audio: new ArrayBuffer(3_200), sha256: new ArrayBuffer(32) });
    await journal.acknowledgeProcessed(0n);
    journal.rebaseNextSample(1_700n);
    await journal.append({ sequence: 1n, startSample: 1_700n, endSample: 3_300n, audio: new ArrayBuffer(3_200), sha256: new ArrayBuffer(32) });
    expect(journal.read()).toMatchObject({ nextSequence: 2n, nextSample: 3_300n });
  });

  it("scales fallback time with captured duration and write backlog", () => {
    expect(fallbackDelayMs(0n, 0)).toBe(10_000);
    expect(fallbackDelayMs(16_000n * 60n, 3)).toBe(60_300);
    expect(fallbackDelayMs(16_000n * 60n * 60n, 0)).toBe(3_600_000);
  });

  it("subtracts the committed prefix from an interim hypothesis", async () => {
    const { uncommittedRemainder } = await import("./voice/trailingPartial");
    expect(uncommittedRemainder({ committedText: "committed words", latestPartial: "committed words final tail" })).toBe(" final tail");
    expect(uncommittedRemainder({ committedText: "committed words", latestPartial: "final tail" })).toBe(" final tail");
    expect(uncommittedRemainder({ committedText: "committed words", latestPartial: "committed words" })).toBeNull();
  });

  it("sends typed PCM chunks in capture order", async () => {
    const socket = await start();
    pushFrame(128);
    pushFrame(64);
    await vi.advanceTimersByTimeAsync(100);
    await vi.waitFor(() => {
      const sentFrames = socket.send.mock.calls.filter(([payload]) => typeof payload === "object" && payload !== null && "sequence" in payload);
      expect(sentFrames).toHaveLength(1);
    });

    expect(socket.sendAudio).toHaveBeenCalledOnce();
    expect(socket.sendAudio.mock.calls[0]![0]).toMatchObject({ sequence: 0n, startSample: 0n, endSample: 192n });
  });

  it("flushes buffered PCM before done when the socket opens after stop", async () => {
    FakeWebSocket.autoOpen = false;
    await provider.start();
    const socket = FakeWebSocket.instances.at(-1)!;
    pushFrame();
    provider.stop();
    expect(socket.send).not.toHaveBeenCalled();

    socket.readyState = FakeWebSocket.OPEN;
    socket.onopen?.();
    await vi.waitFor(() => expect(socket.send).toHaveBeenCalledWith({ type: "end" }));
    const payloads = socket.send.mock.calls.map(([payload]) => payload);
    expect(payloads[0]).toMatchObject({ sequence: 0n });
    expect(payloads.at(-1)).toEqual({ type: "end" });
  });

  it("replays journaled frames after reconnect without changing their identity", async () => {
    const first = await start();
    pushFrame();
    await vi.advanceTimersByTimeAsync(100);
    await settle();
    const original = first.send.mock.calls.find(([payload]) => typeof payload === "object" && payload !== null && "sequence" in payload)?.[0];

    first.readyState = FakeWebSocket.CLOSED;
    first.onclose?.();
    await vi.advanceTimersByTimeAsync(1_000);
    await settle();
    const second = FakeWebSocket.instances.at(-1)!;
    const replay = second.send.mock.calls.find(([payload]) => typeof payload === "object" && payload !== null && "sequence" in payload)?.[0];
    expect(replay).toEqual(original);
  });

  it("compacts acknowledged journal coverage on reconnect", async () => {
    const first = await start();
    pushFrame(1_600);
    pushFrame(1_600);
    await settle();
    first.onmessage?.({ data: JSON.stringify({ type: "status", code: "processed_acknowledgement", text: "processed", processedSequence: 0 }) });
    await settle();

    first.readyState = FakeWebSocket.CLOSED;
    first.onclose?.();
    await vi.advanceTimersByTimeAsync(1_000);
    await settle();
    const second = FakeWebSocket.instances.at(-1)!;
    const replay = second.send.mock.calls.find(([payload]) => typeof payload === "object" && payload !== null && "sequence" in payload)?.[0];
    expect(replay).toMatchObject({ sequence: 1n });
    expect(second.send.mock.calls.filter(([payload]) => typeof payload === "object" && payload !== null && "sequence" in payload)).toHaveLength(1);
  });

  it("retains the journal and fails visibly when coverage is incomplete", async () => {
    const socket = await start();
    pushFrame();
    await settle();
    const onError = vi.fn();
    provider.onError = onError;
    socket.onmessage?.({ data: JSON.stringify({ type: "error", code: "incomplete_coverage", text: "coverage intentionally withheld" }) });
    socket.onmessage?.({ data: JSON.stringify({ type: "final", text: "must not commit" }) });
    await settle();

    expect(onError).toHaveBeenCalledOnce();
    expect(provider.getDiagnostic()).toMatchObject({ state: "failed", terminalReason: "incomplete_coverage" });
    expect(loadUnfinishedSession()).toMatchObject({ sessionId: expect.any(String), resumeToken: expect.any(String) });
  });

  it("stops on a selected model mismatch without retrying or changing to batch", async () => {
    const socket = await start();
    const onError = vi.fn();
    provider.onError = onError;
    socket.onmessage?.({ data: JSON.stringify({ type: "error", code: "composition_mismatch", text: "Attach the selected model." }) });
    socket.onclose?.();
    await vi.advanceTimersByTimeAsync(60_000);

    expect(onError).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({
      source: "transcription",
      code: "composition_mismatch",
      category: "validation",
      retry: false,
      message: expect.any(String),
    }));
    expect(provider.getDiagnostic()).toMatchObject({ state: "failed", terminalReason: "composition_mismatch" });
    expect(provider.getStream()).toBeNull();
    expect(FakeWebSocket.instances).toHaveLength(1);
    expect(transcribeRetained).not.toHaveBeenCalled();
  });

  it("maps unknown stream failures to a safe transcription error", async () => {
    const socket = await start();
    const onError = vi.fn();
    provider.onError = onError;
    socket.onmessage?.({ data: JSON.stringify({ type: "error", code: "unreviewed_provider_code", text: "private backend payload" }) });

    expect(onError).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({
      source: "transcription",
      code: "transcription_failed",
      category: "dependency",
      retry: true,
      message: expect.any(String),
    }));
    expect(JSON.stringify(onError.mock.calls[0]?.[0])).not.toContain("private backend payload");
    expect(provider.getDiagnostic().errorCodes).toContain("transcription_failed");
    expect(JSON.stringify(provider.getDiagnostic())).not.toContain("unreviewed_provider_code");
    expect(JSON.stringify(provider.getDiagnostic())).not.toContain("private backend payload");
  });

  it("forgets recovery state only after a committed terminal final", async () => {
    const socket = await start();
    pushFrame();
    await settle();
    provider.stop();
    socket.onmessage?.({ data: JSON.stringify({ type: "final", text: "committed" }) });
    await settle();

    await vi.waitFor(() => expect(provider.getDiagnostic()).toMatchObject({ state: "completed", terminalReason: "final" }));
    expect(loadUnfinishedSession()).toBeNull();
    socket.readyState = FakeWebSocket.CLOSED;
    socket.onclose?.();
    expect(transcribeRetained).not.toHaveBeenCalled();
  });

  it("accepts an empty terminal final after durable segment text", async () => {
    const socket = await start();
    pushFrame();
    await settle();
    const result = vi.fn();
    provider.onResult = result;
    provider.stop();
    socket.onmessage?.({ data: JSON.stringify({ type: "segment-final", text: "committed segment", segmentId: "segment-1", segmentIndex: 0 }) });
    socket.onmessage?.({ data: JSON.stringify({ type: "final", text: "" }) });
    await settle();

    await vi.waitFor(() => expect(result).toHaveBeenCalledWith(""));
    await vi.waitFor(() => expect(provider.getDiagnostic()).toMatchObject({ state: "completed", terminalReason: "final" }));
    expect(transcribeRetained).not.toHaveBeenCalled();
  });

  it("retains a WAV turn snapshot until the consumer disposes it", async () => {
    await start();
    pushFrame(256);
    provider.stop();
    const retained = provider.getLastTurnAudio();
    expect(retained).toMatchObject({ mimeType: "audio/wav" });
    expect(retained?.blob.size).toBeGreaterThan(44);
    provider.disposeLastTurn();
    expect(provider.getLastTurnAudio()).toBeNull();
  });

  it("persists and sends the last canonical sample before the end marker", async () => {
    const socket = await start();
    fixture.onFrame?.(Float32Array.of(0.25, 0.5, 0.75, -0.5), 48_000);
    const lastCaptureAtMs = provider.getDiagnostic().lastCaptureAtMs;
    await vi.advanceTimersByTimeAsync(1);

    provider.stop();

    await vi.waitFor(() => expect(socket.end).toHaveBeenCalledOnce());
    const chunk = socket.sendAudio.mock.calls[0]?.[0];
    expect(chunk).toMatchObject({ startSample: 0n, endSample: 2n });
    expect(Array.from(chunk?.audio ?? [])).toEqual([0, 32, 0, 192]);
    expect(socket.send.mock.calls.map(([frame]) => "sequence" in frame ? "audio" : frame.type)).toEqual(["audio", "end"]);
    expect(provider.getDiagnostic().capturedSamples).toBe(2);
    expect(provider.getDiagnostic().lastCaptureAtMs).toBe(lastCaptureAtMs);
    expect(provider.getLastTurnAudio()?.blob.size).toBe(48);
  });

  it("keeps the final canonical sample local on permission revocation", async () => {
    const socket = await start();
    fixture.onFrame?.(Float32Array.of(0.25, 0.5, 0.75, -0.5), 48_000);

    provider.revokeMicrophonePermission();
    await settle();

    expect(socket.sendAudio).not.toHaveBeenCalled();
    expect(socket.end).not.toHaveBeenCalled();
    expect(provider.getDiagnostic()).toMatchObject({ capturedSamples: 2, state: "cancelled" });
    expect(provider.getLastTurnAudio()?.blob.size).toBe(48);
  });

  it("stops the capture seam exactly once when a turn stops", async () => {
    const captureStop = vi.fn();
    provider.dispose();
    provider = fixture.createProvider({
      captureFactory: () => ({ stop: captureStop }),
    });
    await start();
    provider.stop();
    provider.stop();
    expect(captureStop).toHaveBeenCalledOnce();
  });

  it("reports acknowledgement and finalization watchdog states", async () => {
    const status = vi.fn();
    provider.onStatus = status;
    const socket = await start();
    await vi.advanceTimersByTimeAsync(1_000);
    expect(status).toHaveBeenCalledWith(expect.objectContaining({ code: "server_ack_pending" }));
    pushFrame();
    provider.stop();
    await vi.advanceTimersByTimeAsync(3_000);
    expect(status).toHaveBeenCalledWith(expect.objectContaining({ code: "final_pending" }));
    socket.onmessage?.({ data: JSON.stringify({ type: "final", text: "done" }) });
  });
});

type LifecycleTrack = MediaStreamTrack & { emit(type: string): void };

function makeLifecycleStream(): { stream: MediaStream; track: LifecycleTrack } {
  const listeners = new Map<string, Set<() => void>>();
  const track = {
    readyState: "live",
    stop: vi.fn(),
    addEventListener: (type: string, listener: EventListenerOrEventListenerObject) => {
      const callback = typeof listener === "function" ? listener : () => listener.handleEvent(new Event(type));
      const set = listeners.get(type) ?? new Set<() => void>();
      set.add(callback as () => void);
      listeners.set(type, set);
    },
    removeEventListener: (type: string, listener: EventListenerOrEventListenerObject) => {
      listeners.get(type)?.delete(listener as () => void);
    },
    emit: (type: string) => { for (const listener of listeners.get(type) ?? []) listener(); },
  } as unknown as LifecycleTrack;
  return { stream: { getTracks: () => [track] } as unknown as MediaStream, track };
}

describe("ported microphone readiness behavior", () => {
  beforeEach(() => {
    _resetMicOwnershipForTesting();
  });

  afterEach(() => {
    _resetMicOwnershipForTesting();
  });

  it("acquires through getUserMedia, exposes metadata-only readiness, and releases idempotently", async () => {
    const { stream, track } = makeLifecycleStream();
    const getUserMedia = vi.fn(async () => stream);
    Object.defineProperty(navigator, "mediaDevices", { configurable: true, value: { getUserMedia } });
    const lease = await acquireMicStream("voice-stream", { audio: true });
    expect(getUserMedia).toHaveBeenCalledOnce();
    expect(getActiveMicLeases()).toMatchObject([{ owner: "voice-stream", trackCount: 1, liveTrackCount: 1 }]);
    lease.release("manual-stop");
    lease.release("manual-stop");
    expect(track.stop).toHaveBeenCalledOnce();
    expect(getActiveMicLeases()).toEqual([]);
  });

  it("releases a passive lease on hidden while preserving an active recording lease", async () => {
    const passive = makeLifecycleStream();
    const active = makeLifecycleStream();
    let index = 0;
    Object.defineProperty(navigator, "mediaDevices", {
      configurable: true,
      value: { getUserMedia: vi.fn(async () => (index++ === 0 ? passive.stream : active.stream)) },
    });
    await acquireMicStream("passive-wake-word", { audio: true });
    await acquireMicStream("voice-stream", { audio: true });
    const uninstall = installMicLifecycleCleanup();
    Object.defineProperty(document, "visibilityState", { configurable: true, value: "hidden" });
    document.dispatchEvent(new Event("visibilitychange"));
    uninstall();
    expect(passive.track.stop).toHaveBeenCalledOnce();
    expect(active.track.stop).not.toHaveBeenCalled();
  });

  it("releases every lease on pagehide and cleanup removes future lifecycle listeners", async () => {
    const first = makeLifecycleStream();
    Object.defineProperty(navigator, "mediaDevices", { configurable: true, value: { getUserMedia: vi.fn(async () => first.stream) } });
    await acquireMicStream("whisper", { audio: true });
    const uninstall = installMicLifecycleCleanup();
    window.dispatchEvent(new Event("pagehide"));
    expect(first.track.stop).toHaveBeenCalledOnce();
    uninstall();
    const second = makeLifecycleStream();
    const lease = await import("./voice/micOwnership").then(({ registerMicStream }) => registerMicStream("passive-wake-word", second.stream));
    window.dispatchEvent(new Event("pagehide"));
    expect(second.track.stop).not.toHaveBeenCalled();
    lease.release("test-reset");
  });
});
