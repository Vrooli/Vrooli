import { vi } from "vitest";
import { FakeVoiceTransport, stubCryptoWithoutSubtle } from "./fakeVoiceTransport";
import {
  PcmVoiceStreamProvider,
  type SharedPcmVoiceStreamProviderOptions,
} from "../src/pcmVoiceStreamProvider";
import { forgetUnfinishedSession } from "../src/sessionIdentity";
import { MemoryTurnJournalStore, TurnJournal } from "../src/turnJournal";

export function makeStream() {
  const track = {
    readyState: "live" as "live" | "ended",
    muted: false,
    onended: null as (() => void) | null,
    onmute: null as (() => void) | null,
    onunmute: null as (() => void) | null,
    stop: vi.fn(),
  };
  return { stream: { getTracks: () => [track] } as unknown as MediaStream, track };
}

export type FakeTrack = ReturnType<typeof makeStream>["track"];

/** Pin clocks, capture frames, and opened connections while running the real PCM provider. */
export function createPcmProviderFixture({ autoOpen = true, transport = new FakeVoiceTransport() } = {}) {
  vi.useFakeTimers();
  stubCryptoWithoutSubtle();
  FakeVoiceTransport.instances = [];
  FakeVoiceTransport.autoOpen = autoOpen;

  const streams = [makeStream(), makeStream(), makeStream()];
  const getUserMedia = vi.fn(async () => {
    const next = streams.shift();
    if (!next) throw new Error("No fixture microphone stream remains");
    return next.stream;
  });
  const providers: PcmVoiceStreamProvider[] = [];
  let onFrame: ((samples: Float32Array, sampleRate: number) => void) | undefined;
  return {
    streams,
    getUserMedia,
    get onFrame() {
      return onFrame;
    },
    createProvider(options: SharedPcmVoiceStreamProviderOptions = {}) {
      const provider = new PcmVoiceStreamProvider({
        getUserMedia,
        transport,
        captureFactory: async (_stream, captureFrame) => {
          onFrame = captureFrame;
          return { stop: vi.fn() };
        },
        journalFactory: () => new TurnJournal(new MemoryTurnJournalStore(), "fixture", 0n, 16 * 1024 * 1024, "memory"),
        ...options,
      });
      providers.push(provider);
      return provider;
    },
    dispose() {
      for (const provider of providers) provider.dispose();
      forgetUnfinishedSession();
      vi.unstubAllGlobals();
      vi.useRealTimers();
    },
  };
}
