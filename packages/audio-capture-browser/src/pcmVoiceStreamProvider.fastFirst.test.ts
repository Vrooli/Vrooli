import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { FakeVoiceTransport } from "../test/fakeVoiceTransport";
import { createPcmProviderFixture } from "../test/pcmProviderFixture";

async function settle(): Promise<void> {
  for (let index = 0; index < 12; index += 1) await Promise.resolve();
}

describe("PCM first wire batch", () => {
  let fixture: ReturnType<typeof createPcmProviderFixture>;
  beforeEach(() => { fixture = createPcmProviderFixture(); });
  afterEach(() => fixture.dispose());

  it("sends the 20 ms first batch, then preserves contiguous 50 ms chunks", async () => {
    const provider = fixture.createProvider({
      wireBatchSamples: 800,
      fastFirstWireBatch: true,
    });

    await provider.start();
    await settle();
    fixture.onFrame?.(new Float32Array(1_920).fill(0.5), 16_000);
    await settle();
    await vi.advanceTimersByTimeAsync(100);
    await settle();

    const sent = FakeVoiceTransport.instances[0]!.sendAudio.mock.calls.map(([chunk]) => chunk);
    expect(sent.map(({ sequence, startSample, endSample, audio }) => ({ sequence, startSample, endSample, bytes: audio.byteLength }))).toEqual([
      { sequence: 0n, startSample: 0n, endSample: 320n, bytes: 640 },
      { sequence: 1n, startSample: 320n, endSample: 1_120n, bytes: 1_600 },
      { sequence: 2n, startSample: 1_120n, endSample: 1_920n, bytes: 1_600 },
    ]);
  });

  it("keeps the configured opening batch for engines without the opt-in", async () => {
    const provider = fixture.createProvider({
      wireBatchSamples: 800,
      fastFirstWireBatch: false,
    });

    await provider.start();
    await settle();
    fixture.onFrame?.(new Float32Array(800).fill(0.5), 16_000);
    await settle();

    const sent = FakeVoiceTransport.instances[0]!.sendAudio.mock.calls.map(([chunk]) => chunk);
    expect(sent).toHaveLength(1);
    expect(sent[0]).toMatchObject({ sequence: 0n, startSample: 0n, endSample: 800n });
    expect(sent[0]!.audio.byteLength).toBe(1_600);
  });
});
