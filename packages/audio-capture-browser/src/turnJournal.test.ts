import { describe, expect, it } from "vitest";
import { IndexedDBTurnJournalStore, MemoryTurnJournalStore, TurnJournal, type JournalRecord } from "./turnJournal";

const chunk = (sequence: bigint) => ({
  sequence,
  startSample: sequence * 2n,
  endSample: sequence * 2n + 2n,
  audio: new ArrayBuffer(4),
  sha256: new ArrayBuffer(32),
});

describe("TurnJournal acknowledgement bounds", () => {
  it("retires the existing journal if a complete copy exceeds quota", async () => {
    class LimitedStore extends MemoryTurnJournalStore {
      attempts: string[] = [];
      async markRetired(key: string, complete?: unknown) {
        this.attempts.push(key);
        if (complete) throw new DOMException("full", "QuotaExceededError");
      }
    }
    const store = new LimitedStore();
    const journal = new TurnJournal(store, "quota", 2n, 32, "persistent");
    await journal.append(chunk(0n));
    await journal.retire(new Int16Array([1, 2]));
    expect(store.attempts).toEqual(["quota:2", "quota:2"]);
  });

  it("rejects a future processed cursor without deleting retained audio", async () => {
    const journal = new TurnJournal(new MemoryTurnJournalStore(), "bounded-ack", 0n, 32, "memory");
    await journal.append(chunk(0n));

    await expect(journal.acknowledgeProcessed(1_000n)).rejects.toThrow("outside captured sequence range");
    expect(journal.read()).toMatchObject({
      nextSequence: 1n,
      retainedBytes: 4,
      chunks: [{ sequence: 0n }],
    });
  });

  it("compacts the inclusive acknowledged sequence when it was captured", async () => {
    const journal = new TurnJournal(new MemoryTurnJournalStore(), "valid-ack", 0n, 32, "memory");
    await journal.append(chunk(0n));
    await journal.append(chunk(1n));

    expect(journal.retainedBytes).toBe(8);
    expect(journal.nextSequence).toBe(2n);

    await journal.acknowledgeProcessed(0n);
    expect(journal.read()).toMatchObject({
      nextSequence: 2n,
      retainedBytes: 4,
      chunks: [{ sequence: 1n }],
    });
    expect(journal.retainedBytes).toBe(4);
    expect(journal.nextSequence).toBe(2n);
  });

  it("skips disk writes for a replayed processed prefix and persists new progress", async () => {
    const store = new MemoryTurnJournalStore();
    const key = TurnJournal.key("replayed-ack", 0n);
    const journal = new TurnJournal(store, "replayed-ack", 0n, 32, "persistent");
    for (const sequence of [0n, 1n, 2n]) await journal.append(chunk(sequence));
    await journal.acknowledgeProcessed(1n);

    for (let replay = 0; replay < 100; replay += 1) {
      await journal.acknowledgeProcessed(0n);
      await journal.acknowledgeProcessed(1n);
    }
    expect((await store.loadRecords(key)).filter(({ kind }) => kind === "ack")).toEqual([
      { kind: "ack", sequence: 1n },
    ]);
    expect(journal.read().chunks.map(({ sequence }) => sequence)).toEqual([2n]);

    await journal.acknowledgeProcessed(2n);
    expect((await store.loadRecords(key)).filter(({ kind }) => kind === "ack")).toEqual([
      { kind: "ack", sequence: 1n },
      { kind: "ack", sequence: 2n },
    ]);
    expect(journal.read().chunks).toEqual([]);
  });

  it("rejects negative cursors", async () => {
    const journal = new TurnJournal(new MemoryTurnJournalStore(), "negative-ack", 0n, 32, "memory");
    await journal.append(chunk(0n));

    await expect(journal.acknowledgeProcessed(-1n)).rejects.toThrow("outside captured sequence range");
    expect(journal.read().chunks.map(({ sequence }) => sequence)).toEqual([0n]);
  });
});

describe("retention-aware restore", () => {
  it("recovers acknowledged frames still present on disk only for explicit retired export", async () => {
    const first = { ...chunk(0n), audio: new Int16Array([251, -47]).buffer };
    const second = { ...chunk(1n), audio: new Int16Array([7, -912]).buffer };
    const records: JournalRecord[] = [
      { kind: "append", chunk: first },
      { kind: "ack", sequence: 0n },
      { kind: "append", chunk: second },
    ];
    const replayStore = new MemoryTurnJournalStore();
    const key = TurnJournal.key("interrupted", 0n);
    for (const record of records) await replayStore.appendRecord(key, record);
    const replay = new TurnJournal(replayStore, "interrupted", 0n, 32, "persistent");
    expect((await replay.restore()).chunks).toEqual([second]);

    class RetiredStore extends IndexedDBTurnJournalStore {
      async readRetired() { return { snapshot: undefined, records }; }
    }
    const archived = await TurnJournal.restoreRetired(new RetiredStore(), { key, expiresAt: Date.now() + 1000 }, 32);
    expect(archived?.chunks).toEqual([first, second]);
  });

  it("records retirement after accepted writes under the original identity", async () => {
    let releaseAppend!: () => void;
    const appendGate = new Promise<void>((resolve) => { releaseAppend = resolve; });
    class ExpiringStore extends MemoryTurnJournalStore {
      retired: { key: string; records: JournalRecord[] }[] = [];
      async appendRecord(key: string, record: JournalRecord): Promise<void> {
        await appendGate;
        await super.appendRecord(key, record);
      }
      async markRetired(key: string): Promise<void> {
        this.retired.push({ key, records: await this.loadRecords(key) });
      }
    }
    const store = new ExpiringStore();
    const journal = new TurnJournal(store, "interrupted", 0n, 32, "persistent");
    const accepted = chunk(0n);
    const append = journal.append(accepted);
    const retire = journal.retire();
    await Promise.resolve();
    expect(store.retired).toEqual([]);
    releaseAppend();
    await Promise.all([append, retire]);
    expect(store.retired).toEqual([{
      key: TurnJournal.key("interrupted", 0n),
      records: [{ kind: "append", chunk: accepted }],
    }]);
  });

  it("does not treat a never-used journal as expired", async () => {
    class EmptyStore extends MemoryTurnJournalStore {
      async prepareRestore(_key: string): Promise<boolean> { return true; }
    }
    const journal = new TurnJournal(new EmptyStore(), "fresh-session", 0n, 32, "persistent");
    await journal.restore();
    expect(journal.wasExpiredOnRestore()).toBe(false);
  });

  it("recovers audio before expiry and refuses it after the store expires it", async () => {
    class RetentionStore extends MemoryTurnJournalStore {
      expired = false;
      async prepareRestore(key: string): Promise<boolean> {
        if (!this.expired) return true;
        await this.remove(key);
        return false;
      }
    }
    const store = new RetentionStore();
    const original = new TurnJournal(store, "retention", 0n, 32, "persistent");
    await original.append(chunk(0n));

    const recoverable = new TurnJournal(store, "retention", 0n, 32, "persistent");
    expect((await recoverable.restore()).retainedBytes).toBe(4);

    store.expired = true;
    const expired = new TurnJournal(store, "retention", 0n, 32, "persistent");
    expect((await expired.restore()).retainedBytes).toBe(0);
    expect(await store.load(TurnJournal.key("retention", 0n))).toBeUndefined();
  });
});

describe("incremental recovery integrity", () => {
  it.each([
    ["duplicate sequence", { ...chunk(0n), startSample: 0n, endSample: 2n }],
    ["sample gap", { ...chunk(1n), startSample: 3n, endSample: 5n }],
  ])("rejects a %s instead of replaying ambiguous audio", async (_label, second) => {
    const store = new MemoryTurnJournalStore();
    const key = TurnJournal.key("corrupt-replay", 0n);
    await store.appendRecord(key, { kind: "append", chunk: chunk(0n) });
    await store.appendRecord(key, { kind: "append", chunk: second });
    const journal = new TurnJournal(store, "corrupt-replay", 0n, 32, "persistent");

    await expect(journal.restore()).rejects.toThrow("non-contiguous append");
    expect(journal.read()).toMatchObject({ nextSequence: 0n, nextSample: 0n, retainedBytes: 0, chunks: [] });
  });

  it("rejects a processed record that claims uncaptured audio", async () => {
    const store = new MemoryTurnJournalStore();
    const key = TurnJournal.key("future-replay-ack", 0n);
    await store.appendRecord(key, { kind: "ack", sequence: 0n });
    const journal = new TurnJournal(store, "future-replay-ack", 0n, 32, "persistent");

    await expect(journal.restore()).rejects.toThrow("processed cursor outside captured range");
    expect(journal.read()).toMatchObject({ nextSequence: 0n, retainedBytes: 0, chunks: [] });
  });
});
