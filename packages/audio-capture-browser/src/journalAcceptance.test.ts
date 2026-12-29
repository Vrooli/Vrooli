import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { FakeVoiceTransport as Socket } from "../test/fakeVoiceTransport";
import { createPcmProviderFixture, makeStream } from "../test/pcmProviderFixture";
import { IndexedDBTurnJournalStore, MemoryTurnJournalStore, TurnJournal, type JournalSnapshot, type TurnJournalStore } from "./turnJournal";
import { MAX_RETAINED_TURN_AUDIO_BYTES, type PcmVoiceStreamProvider } from "./pcmVoiceStreamProvider";
import { loadUnfinishedSession, rememberUnfinishedSession } from "./sessionIdentity";
import { subscribeMicLeases } from "./voice/micOwnership";

function deferred<T = void>() {
  let resolve!: (value: T) => void;
  let reject!: (error: Error) => void;
  const promise = new Promise<T>((yes, no) => { resolve = yes; reject = no; });
  return { promise, resolve, reject };
}
const chunk = (sequence = 0n) => ({ sequence, startSample: sequence * 2n, endSample: sequence * 2n + 2n, audio: new ArrayBuffer(4), sha256: new ArrayBuffer(32) });
class DeferredStore implements TurnJournalStore {
  pending = deferred();
  save = vi.fn(async (_key: string, _value: JournalSnapshot) => this.pending.promise);
  load = async (): Promise<JournalSnapshot | undefined> => undefined;
  remove = async () => {};
}
async function settle() { for (let i = 0; i < 128; i++) await Promise.resolve(); }

describe("selected journal acceptance", () => {
  let provider: PcmVoiceStreamProvider | undefined;
  let fixture: ReturnType<typeof createPcmProviderFixture>;
  beforeEach(() => { fixture = createPcmProviderFixture({ autoOpen: false }); });
  afterEach(() => { fixture.dispose(); provider = undefined; });
  async function start(store: DeferredStore, durability: "persistent" | "memory" = "persistent") {
    const journal = new TurnJournal(store, "acceptance", 0n, MAX_RETAINED_TURN_AUDIO_BYTES, durability);
    provider = fixture.createProvider({
      journalFactory: () => journal, wireBatchSamples: 2,
    });
    await provider.start();
    return { journal, socket: Socket.instances.at(-1)! };
  }
  it("keeps provisional appends out of committed snapshots and preserves cursors on rejection", async () => {
    const store = new DeferredStore();
    const journal = new TurnJournal(store, "test", 0n, 16, "persistent");
    const pending = journal.append(chunk());
    const rejected = expect(pending).rejects.toThrow("aborted");
    await settle();
    expect(journal.read()).toMatchObject({ nextSequence: 0n, nextSample: 0n, retainedBytes: 0, chunks: [] });
    store.pending.reject(new Error("transaction aborted"));
    await rejected;
    expect(journal.read().nextSequence).toBe(0n);
    store.pending = deferred();
    const retry = journal.append(chunk());
    await settle(); store.pending.resolve(); await retry;
    expect(journal.read()).toMatchObject({ nextSequence: 1n, nextSample: 2n, retainedBytes: 4 });
  });
  it("captures before journal restore and sends new PCM after the recovered interval", async () => {
    const restore = deferred<JournalSnapshot | undefined>();
    const store: TurnJournalStore = {
      load: vi.fn(() => restore.promise),
      save: vi.fn(async () => {}),
      remove: vi.fn(async () => {}),
    };
    const saved = chunk();
    const snapshot: JournalSnapshot = {
      sessionId: "restore-gate",
      generation: 0n,
      durability: "persistent",
      chunks: [saved],
      retainedBytes: saved.audio.byteLength,
      nextSequence: 1n,
      nextSample: saved.endSample,
    };
    const journal = new TurnJournal(store, "restore-gate", 0n, 32, "persistent");
    provider = fixture.createProvider({
      journalFactory: () => journal,
      wireBatchSamples: 2,
    });
    rememberUnfinishedSession({ sessionId: "restore-gate", resumeToken: "resume-gate" });

    const starting = provider.start();
    await settle();
    expect(Socket.instances).toHaveLength(1);
    const socket = Socket.instances[0]!;
    socket.open();
    await settle();
    expect(fixture.onFrame).toBeTypeOf("function");
    const capturedAtMs = performance.now();
    fixture.onFrame!(new Float32Array([0.5, -0.5]), 16_000);
    await vi.advanceTimersByTimeAsync(500);
    expect(socket.sendAudio).not.toHaveBeenCalled();

    restore.resolve(snapshot);
    await starting;
    await settle();
    expect(provider.getDiagnostic().firstCaptureAtMs).toBeCloseTo(capturedAtMs, 0);
    expect(socket.sendAudio).toHaveBeenCalledTimes(2);
    expect(socket.sendAudio).toHaveBeenNthCalledWith(1, expect.objectContaining({ sequence: 0n, startSample: 0n, endSample: 2n }));
    expect(socket.sendAudio).toHaveBeenNthCalledWith(2, expect.objectContaining({
      sequence: 1n, startSample: 2n, endSample: 4n, audio: new Uint8Array([0, 64, 0, 192]),
    }));
    await journal.acknowledgeProcessed(1n);
    provider.stop();
    expect(provider.getLastTurnAudio()?.blob.size).toBe(44 + 4 * 2);
  });
  it.each(["restore rejection", "missing durable snapshot"])("fails closed for an unfinished identity when restore has %s", async (failure) => {
    const restore = deferred<JournalSnapshot | undefined>();
    const store: TurnJournalStore = {
      load: vi.fn(() => restore.promise),
      save: vi.fn(async () => {}),
      remove: vi.fn(async () => {}),
    };
    const identity = { sessionId: "unfinished-session", resumeToken: "unfinished-resume" };
    const trackStop = vi.fn();
    const stopCapture = vi.fn();
    const captureFactory = vi.fn(() => ({ stop: stopCapture }));
    const onError = vi.fn();
    provider = fixture.createProvider({
      getUserMedia: async () => ({ getTracks: () => [{ readyState: "live", stop: trackStop }] }) as unknown as MediaStream,
      captureFactory,
      journalFactory: () => new TurnJournal(store, identity.sessionId, 0n, 32, "persistent"),
    });
    provider.onError = onError;
    rememberUnfinishedSession(identity);

    const starting = provider.start();
    await settle();
    const socket = Socket.instances[0]!;
    socket.open();
    await settle();
    expect(captureFactory).toHaveBeenCalledOnce();
    expect(socket.sendAudio).not.toHaveBeenCalled();

    if (failure === "restore rejection") restore.reject(new Error("IndexedDB unavailable"));
    else restore.resolve(undefined);
    await expect(starting).rejects.toThrow("The previous voice session's recovery journal is unavailable");

    expect(socket.sendAudio).not.toHaveBeenCalled();
    expect(socket.send).not.toHaveBeenCalled();
    expect(socket.close).toHaveBeenCalledOnce();
    expect(trackStop).toHaveBeenCalledOnce();
    expect(stopCapture).toHaveBeenCalledOnce();
    expect(loadUnfinishedSession()).toEqual(identity);
    expect(provider.getDiagnostic()).toMatchObject({ state: "failed", terminalReason: "journal_restore_failed" });
    expect(provider.getDiagnostic().errorCodes).toContain("journal_restore_failed");
    expect(onError).not.toHaveBeenCalled();
  });
  it("preConnect reuses an unfinished identity and keeps it when its socket expires", async () => {
    const identity = { sessionId: "unfinished-preconnect", resumeToken: "unfinished-preconnect-token" };
    rememberUnfinishedSession(identity);
    provider = fixture.createProvider({ captureFactory: undefined });

    provider.preConnect("en");
    expect(Socket.instances[0]!.start.sessionId).toBe(identity.sessionId);
    expect(loadUnfinishedSession()).toEqual(identity);

    await vi.advanceTimersByTimeAsync(30_000);
    expect(loadUnfinishedSession()).toEqual(identity);
  });
  it.each(["fresh", "recovering"])("closes a denied %s start without persisting an empty session", async (mode) => {
    const unfinished = mode === "recovering" ? { sessionId: "recoverable", resumeToken: "resume" } : null;
    if (unfinished) rememberUnfinishedSession(unfinished);
    const microphone = vi.fn()
      .mockRejectedValueOnce(new DOMException("Permission denied", "NotAllowedError"))
      .mockResolvedValue({ getTracks: () => [{ readyState: "live", stop: vi.fn() }] });
    const captureFactory = vi.fn(() => ({ stop: vi.fn() }));
    provider = fixture.createProvider({
      getUserMedia: microphone,
      captureFactory,
      journalFactory: () => new TurnJournal(new MemoryTurnJournalStore(), "denial", 0n, 32, "memory"),
    });

    provider.preConnect("en");
    const denied = Socket.instances[0]!;
    await expect(provider.start()).rejects.toMatchObject({ name: "NotAllowedError" });
    expect(denied.sendAudio).not.toHaveBeenCalled();
    expect(denied.close).toHaveBeenCalledOnce();
    expect(loadUnfinishedSession()).toEqual(unfinished);
    expect(captureFactory).not.toHaveBeenCalled();
    expect(provider.getDiagnostic()).toMatchObject({ state: "failed", terminalReason: "capture_start_failed" });

    if (!unfinished) {
      provider.preConnect("en");
      const retry = Socket.instances[1]!;
      expect(retry.start.sessionId).not.toBe(denied.start.sessionId);
      await provider.start();
      expect(captureFactory).toHaveBeenCalledOnce();
      expect(loadUnfinishedSession()?.sessionId).toBe(retry.start.sessionId);
    }
  });
  it("stops an abandoned microphone result before publishing a lease", async () => {
    const microphone = deferred<MediaStream>();
    const captureFactory = vi.fn(() => ({ stop: vi.fn() }));
    const { stream, track } = makeStream();
    const changed = vi.fn();
    provider = fixture.createProvider({ getUserMedia: () => microphone.promise, captureFactory });
    provider.preConnect("en");
    const socket = Socket.instances.at(-1);
    const unsubscribe = subscribeMicLeases(changed);
    try {
      const starting = provider.start();
      expect(loadUnfinishedSession()).toBeNull();
      provider.dispose();
      microphone.resolve(stream);
      await starting;
      expect(track.stop).toHaveBeenCalledOnce();
      expect(changed).not.toHaveBeenCalled();
      expect(captureFactory).not.toHaveBeenCalled();
      expect(socket?.close).toHaveBeenCalledOnce();
      expect(socket?.sendAudio).not.toHaveBeenCalled();
      expect(loadUnfinishedSession()).toBeNull();
    } finally {
      unsubscribe();
    }
  });
  it("leaves no fresh session to resume if it is disposed while journal restore is pending", async () => {
    const restore = deferred<JournalSnapshot | undefined>();
    const store: TurnJournalStore = {
      load: () => restore.promise,
      save: vi.fn(async () => {}),
      remove: vi.fn(async () => {}),
    };
    const stopCapture = vi.fn();
    const captureFactory = vi.fn(() => ({ stop: stopCapture }));
    provider = fixture.createProvider({
      captureFactory,
      journalFactory: (sessionId) => new TurnJournal(store, sessionId, 0n, 32, "persistent"),
    });

    const starting = provider.start();
    await settle();
    expect(provider.getStream()).not.toBeNull();
    provider.dispose();
    restore.resolve(undefined);
    await starting;
    expect(loadUnfinishedSession()).toBeNull();
    expect(captureFactory).toHaveBeenCalledOnce();
    expect(stopCapture).toHaveBeenCalledOnce();
  });
  it("fails closed when an expired preconnect cannot restore the unfinished journal", async () => {
    const identity = { sessionId: "unfinished-expired-preconnect", resumeToken: "unfinished-expired-preconnect-token" };
    rememberUnfinishedSession(identity);
    const store: TurnJournalStore = {
      load: vi.fn(async () => { throw new Error("IndexedDB unavailable"); }),
      save: vi.fn(async () => {}),
      remove: vi.fn(async () => {}),
    };
    const stopCapture = vi.fn();
    const captureFactory = vi.fn(() => ({ stop: stopCapture }));
    const trackStop = vi.fn();
    provider = fixture.createProvider({
      getUserMedia: async () => ({ getTracks: () => [{ readyState: "live", stop: trackStop }] }) as unknown as MediaStream,
      captureFactory,
      journalFactory: () => new TurnJournal(store, identity.sessionId, 0n, 32, "persistent"),
    });

    provider.preConnect("en");
    expect(Socket.instances[0]!.start.sessionId).toBe(identity.sessionId);
    await vi.advanceTimersByTimeAsync(30_000);
    expect(loadUnfinishedSession()).toEqual(identity);

    const starting = provider.start();
    await settle();
    const resumedSocket = Socket.instances.at(-1)!;
    resumedSocket.open();
    await expect(starting).rejects.toThrow("The previous voice session's recovery journal is unavailable");

    expect(resumedSocket.sendAudio).not.toHaveBeenCalled();
    expect(resumedSocket.send).not.toHaveBeenCalled();
    expect(resumedSocket.close).toHaveBeenCalled();
    expect(trackStop).toHaveBeenCalledOnce();
    expect(captureFactory).toHaveBeenCalledOnce();
    expect(stopCapture).toHaveBeenCalledOnce();
    expect(loadUnfinishedSession()).toEqual(identity);
    expect(provider.getDiagnostic()).toMatchObject({ state: "failed", terminalReason: "journal_restore_failed" });
  });
  it("starts both microphone acquisition and capture while restore is pending", async () => {
    const restore = deferred<JournalSnapshot | undefined>();
    const microphone = deferred<MediaStream>();
    const load = vi.fn(() => restore.promise);
    const getUserMedia = vi.fn(() => microphone.promise);
    const store: TurnJournalStore = {
      load,
      save: vi.fn(async () => {}),
      remove: vi.fn(async () => {}),
    };
    const journal = new TurnJournal(store, "overlap", 0n, 32, "persistent");
    const captureFactory = vi.fn(() => ({ stop: vi.fn() }));
    provider = fixture.createProvider({
      getUserMedia,
      captureFactory,
      journalFactory: () => journal,
    });

    const starting = provider.start();
    await settle();
    expect(load).toHaveBeenCalledOnce();
    expect(getUserMedia).toHaveBeenCalledOnce();
    expect(captureFactory).not.toHaveBeenCalled();

    microphone.resolve(makeStream().stream);
    await settle();
    expect(captureFactory).toHaveBeenCalledOnce();
    expect(provider.getDiagnostic().state).toBe("recording");

    restore.resolve(undefined);
    await starting;
    expect(captureFactory).toHaveBeenCalledOnce();
  });
  it("ends an overlong opening buffer with a visible error and releases capture", async () => {
    const restore = deferred<JournalSnapshot | undefined>();
    const store: TurnJournalStore = {
      load: () => restore.promise,
      save: vi.fn(async () => {}),
      remove: vi.fn(async () => {}),
    };
    const onError = vi.fn();
    provider = fixture.createProvider({ journalFactory: (id) => new TurnJournal(store, id, 0n, MAX_RETAINED_TURN_AUDIO_BYTES, "persistent") });
    provider.onError = onError;

    const starting = provider.start();
    const rejected = expect(starting).rejects.toThrow("This recording could not be saved");
    await settle();
    fixture.onFrame!(new Float32Array(160_001), 16_000);
    await rejected;
    expect(onError).toHaveBeenCalledOnce();
    expect(provider.getStream()).toBeNull();
    expect(provider.getDiagnostic().terminalReason).toBe("capture_startup_buffer_full");
    expect(Socket.instances[0]!.send).not.toHaveBeenCalled();
    expect(loadUnfinishedSession()).toBeNull();
    restore.resolve(undefined);
  });
  it("fresh socket open and stop cannot overtake an unresolved persistent append", async () => {
    const store = new DeferredStore(); const { socket } = await start(store);
    fixture.onFrame!(new Float32Array([0.5, 0.5]), 16_000); await settle();
    socket.open(); provider!.stop(); await settle();
    expect(socket.send).not.toHaveBeenCalled();
    store.pending.resolve(); await settle();
    expect(socket.send.mock.calls).toHaveLength(2);
    expect(socket.send.mock.calls[0]![0]).toMatchObject({ sequence: 0n, startSample: 0n, endSample: 2n });
    expect(socket.send.mock.calls[1]![0]).toEqual({ type: "end" });
  });
  it("drains the final durable batch when Stop races a reconnect becoming ready", async () => {
    const store = new DeferredStore();
    const { socket } = await start(store);
    socket.open();
    fixture.onFrame!(new Float32Array([0.5, 0.5]), 16_000);
    store.pending.resolve();
    await settle();
    expect(socket.sendAudio).toHaveBeenCalledOnce();

    socket.readyState = Socket.CLOSED;
    socket.onclose?.();
    await vi.advanceTimersByTimeAsync(1_000);
    const resumed = Socket.instances[1]!;
    store.pending = deferred();
    resumed.open();
    fixture.onFrame!(new Float32Array([0.25]), 16_000);
    provider!.stop();
    await settle();

    expect(resumed.sendAudio).toHaveBeenCalledOnce();
    expect(resumed.end).not.toHaveBeenCalled();
    store.pending.resolve();
    await settle();
    expect(resumed.sendAudio).toHaveBeenLastCalledWith(expect.objectContaining({ sequence: 1n, startSample: 2n, endSample: 3n }));
    expect(resumed.end).toHaveBeenCalledOnce();
    expect(resumed.end.mock.invocationCallOrder[0]).toBeGreaterThan(resumed.sendAudio.mock.invocationCallOrder.at(-1)!);
  });

  it("explicit memory mode also waits for acceptance and sends exactly once", async () => {
    const store = new DeferredStore(); const { socket } = await start(store, "memory"); socket.open();
    fixture.onFrame!(new Float32Array([0.5, 0.5]), 16_000); await settle(); expect(socket.send).not.toHaveBeenCalled();
    store.pending.resolve(); await settle(); expect(socket.send).toHaveBeenCalledOnce();
  });
  it("persistent failure receives bounded memory acceptance before one visibly reduced send", async () => {
    const store = new DeferredStore(); const { socket, journal } = await start(store); socket.open();
    const status = vi.fn(); provider!.onStatus = status;
    fixture.onFrame!(new Float32Array([0.5, 0.5]), 16_000); await settle(); expect(socket.send).not.toHaveBeenCalled();
    store.pending.reject(new Error("transaction aborted")); await settle();
    expect(journal.read().chunks).toEqual([]);
    expect(status).toHaveBeenCalledWith(expect.objectContaining({ code: "durability_reduced" }));
    expect(provider!.getDiagnostic().retainedBytes).toBe(4);
    expect(socket.send).toHaveBeenCalledOnce();
  });
  it("still retires the original durable key if storage failed on a later frame", async () => {
    class RetentionStore extends DeferredStore {
      markRetired = vi.fn(async (_key: string) => {});
    }
    const store = new RetentionStore();
    const { socket, journal } = await start(store);
    socket.open();
    fixture.onFrame!(new Float32Array([0.5, 0.5]), 16_000);
    await settle();
    store.pending.resolve();
    await settle();

    store.pending = deferred();
    fixture.onFrame!(new Float32Array([0.2, 0.2]), 16_000);
    await settle();
    store.pending.reject(new Error("transaction aborted"));
    await settle();
    expect(provider!.getDiagnostic().retainedBytes).toBe(8);
    expect(store.markRetired).not.toHaveBeenCalled();

    provider!.revokeMicrophonePermission();
    await settle();
    expect(store.markRetired).toHaveBeenCalledExactlyOnceWith(TurnJournal.key("acceptance", 0n));
    expect(journal.read().chunks.map(({ sequence }) => sequence)).toEqual([0n]);
  });
  it("commits the short departure tail before retiring the original key and forgetting its resume pointer", async () => {
    const commit = deferred();
    class RetentionStore extends MemoryTurnJournalStore {
      markRetired = vi.fn(async (_key: string) => {});
      async appendRecord(key: string, record: Parameters<MemoryTurnJournalStore["appendRecord"]>[1]) {
        await commit.promise;
        await super.appendRecord(key, record);
      }
    }
    const store = new RetentionStore();
    provider = fixture.createProvider({
      journalFactory: (sessionId) => new TurnJournal(store, sessionId, 0n, 128, "persistent"),
      wireBatchSamples: 8,
    });
    await provider.start();
    const identity = loadUnfinishedSession();
    expect(identity).not.toBeNull();
    const socket = Socket.instances.at(-1)!;
    socket.open();
    fixture.onFrame!(new Float32Array([0.25, -0.5]), 16_000);

    const saving = provider.retainForDeparture();
    await settle();
    expect(store.markRetired).not.toHaveBeenCalled();
    expect(loadUnfinishedSession()).toEqual(identity);
    expect(socket.close).toHaveBeenCalledOnce();
    expect(socket.sendAudio).not.toHaveBeenCalled();
    expect(socket.end).not.toHaveBeenCalled();

    commit.resolve();
    expect(await saving).toBe(true);
    const key = TurnJournal.key(identity!.sessionId, 0n);
    expect(store.markRetired).toHaveBeenCalledExactlyOnceWith(key);
    expect(await store.loadRecords(key)).toMatchObject([
      { kind: "append", chunk: { sequence: 0n, startSample: 0n, endSample: 2n } },
    ]);
    expect(loadUnfinishedSession()).toBeNull();
    expect(provider.getDiagnostic().terminalReason).toBe("saved_for_departure");
  });

  it.each([true, false])("saves a compacted prefix and the last frame on departure, quota available=%s", async available => {
    const stored: JournalSnapshot[] = [];
    const store = Object.assign(new MemoryTurnJournalStore(), {
      async markRetired(_key: string, complete?: JournalSnapshot) {
        if (complete && !available) throw new DOMException("full", "QuotaExceededError");
        if (complete) stored.push(complete);
      },
    });
    const journal = new TurnJournal(store, "departure", 0n, 128, "persistent");
    provider = fixture.createProvider({ journalFactory: () => journal, wireBatchSamples: 2 });
    await provider.start();
    fixture.onFrame!(new Float32Array([0.25, -0.5, 0.125]), 16_000);
    await settle();
    await journal.acknowledgeProcessed(0n);
    expect(journal.retainedBytes).toBe(0);
    expect(await provider.retainForDeparture()).toBe(available);
    expect(loadUnfinishedSession()).toBeNull();
    expect(provider.getLastTurnAudio()?.blob.size).toBe(44 + 3 * 2);
    if (available) {
      expect(stored).toHaveLength(1);
      expect(new Int16Array(stored[0]!.chunks[0]!.audio)).toEqual(Int16Array.of(8192, -16384, 4096));
    } else {
      expect(provider.getDiagnostic().terminalReason).toBe("incomplete_coverage");
    }
  });

  it("leaves the unsaved recovery pointer when departure persistence is unavailable", async () => {
    provider = fixture.createProvider();
    await provider.start();
    fixture.onFrame!(new Float32Array([0.25, -0.5]), 16_000);
    const identity = loadUnfinishedSession();

    expect(await provider.retainForDeparture()).toBe(false);
    expect(loadUnfinishedSession()).toEqual(identity);
    expect(provider.getLastTurnAudio()?.blob.size).toBe(48);
  });
  it("failed reduced writes never send frames or a successful done", async () => {
    const store = new DeferredStore(); const { socket } = await start(store, "memory"); socket.open();
    fixture.onFrame!(new Float32Array([0.5, 0.5]), 16_000); await settle();
    store.pending.reject(new Error("quota exhausted")); await settle(); provider!.stop(); await settle();
    expect(socket.send).not.toHaveBeenCalled(); expect(provider!.getDiagnostic().state).toBe("failed");
  });
  it("an early terminal response cannot complete or discard an unaccepted stopped frame", async () => {
    const store = new DeferredStore(); const { socket, journal } = await start(store); socket.open();
    const result = vi.fn(); provider!.onResult = result;
    fixture.onFrame!(new Float32Array([0.5, 0.5]), 16_000); await settle(); provider!.stop();
    socket.onmessage!({ data: JSON.stringify({ type: "final", text: "committed words" }) }); await settle();
    expect(result).not.toHaveBeenCalled(); expect(socket.send).not.toHaveBeenCalled();
    expect(journal.read().nextSequence).toBe(0n);
    store.pending.resolve(); await settle();
    expect(result).toHaveBeenCalledWith("committed words");
    expect(socket.send.mock.calls).toHaveLength(2);
  });
  it("dispose fences late accepted frames and done", async () => {
    const store = new DeferredStore(); const { socket } = await start(store); socket.open();
    fixture.onFrame!(new Float32Array([0.5, 0.5]), 16_000); await settle(); provider!.dispose();
    store.pending.resolve(); await settle(); expect(socket.send).not.toHaveBeenCalled();
  });
  it.each(["connecting", "open"])("reuses a %s permission-warmed socket while honoring acceptance and done", async (state) => {
    const store = new DeferredStore(); const { journal } = await start(store);
    provider!.dispose(); Socket.instances = [];
    store.load = async () => journal.read();
    provider!.preConnect("en");
    const socket = Socket.instances[0]!;
    if (state === "open") socket.open();
    await provider!.start();
    expect(Socket.instances).toHaveLength(1);
    fixture.onFrame!(new Float32Array([0.5, 0.5]), 16_000); await settle();
    provider!.stop(); if (state === "connecting") socket.open(); await settle();
    expect(socket.send).not.toHaveBeenCalled();
    store.pending.resolve(); await settle();
    expect(socket.send.mock.calls).toHaveLength(2);
    expect(socket.send.mock.calls[1]![0]).toEqual({ type: "end" });
  });
  it("a queued acknowledgement and old socket callback cannot compact the next turn", async () => {
    const store = new DeferredStore(); const { socket, journal } = await start(store); socket.open();
    const oldMessage = socket.onmessage!;
    const ack = deferred(); const acknowledged = vi.spyOn(journal, "acknowledgeProcessed").mockImplementationOnce(async () => ack.promise);
    socket.onmessage!({ data: JSON.stringify({ type: "status", code: "processed", processedSequence: 0 }) });
    await settle();
    socket.onmessage!({ data: JSON.stringify({ type: "status", code: "processed", processedSequence: 1 }) });
    store.load = async () => journal.read();
    await provider!.start();
    oldMessage({ data: JSON.stringify({ type: "status", code: "processed", processedSequence: 99 }) });
    ack.resolve(); await settle();
    expect(acknowledged).toHaveBeenCalledTimes(1);
    expect(provider!.getDiagnostic().processedSequence).not.toBe(99);
  });
  it("a stalled synchronous capture burst terminates at the unchanged 16 MiB budget", async () => {
    const store = new DeferredStore(); const { socket } = await start(store); socket.open();
    fixture.onFrame!(new Float32Array(MAX_RETAINED_TURN_AUDIO_BYTES / 2 + 1), 16_000); await settle();
    expect(store.save).not.toHaveBeenCalled(); expect(socket.send).not.toHaveBeenCalled();
    expect(provider!.getDiagnostic().state).toBe("failed");
  });
});

describe("IndexedDB transaction acceptance", () => {
  afterEach(() => vi.unstubAllGlobals());
  it.each(["complete", "abort", "error"])("request success remains provisional until transaction %s", async (outcome) => {
    const request = { result: 7, error: null, onsuccess: null, onerror: null } as unknown as IDBRequest;
    const transaction = { error: new Error("transaction failed"), objectStore: () => ({ put: () => request, get: () => request }) } as unknown as IDBTransaction;
    const database = { transaction: () => transaction } as unknown as IDBDatabase;
    const open = { result: database, onsuccess: null } as unknown as IDBOpenDBRequest;
    vi.stubGlobal("indexedDB", { open: () => { queueMicrotask(() => open.onsuccess?.({} as Event)); return open; } });
    const store = new IndexedDBTurnJournalStore();
    const completed = vi.fn(); const failed = vi.fn();
    const pending = store.save("test", {} as JournalSnapshot).then(completed, failed);
    await settle(); request.onsuccess?.({} as Event); await settle();
    expect(completed).not.toHaveBeenCalled(); expect(failed).not.toHaveBeenCalled();
    if (outcome === "complete") transaction.oncomplete?.({} as Event);
    else if (outcome === "abort") transaction.onabort?.({} as Event);
    else transaction.onerror?.({} as Event);
    await pending;
    expect(completed).toHaveBeenCalledTimes(outcome === "complete" ? 1 : 0);
    expect(failed).toHaveBeenCalledTimes(outcome === "complete" ? 0 : 1);
  });
});
