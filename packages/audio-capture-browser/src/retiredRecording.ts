import { concatInt16, encodeWavFromPcm16, TARGET_SAMPLE_RATE } from "./pcm";
import { MAX_RETAINED_TURN_AUDIO_BYTES } from "./pcmVoiceStreamProvider";
import { IndexedDBTurnJournalStore, TurnJournal, type RetiredTurn } from "./turnJournal";

/** Export only retained local PCM, with the same deadline as durable recovery. */
export async function readRetiredRecordingWav(
  store: IndexedDBTurnJournalStore,
  turn: RetiredTurn,
  signal?: AbortSignal,
): Promise<Blob | undefined> {
  signal?.throwIfAborted();
  const restored = await TurnJournal.restoreRetired(store, turn, MAX_RETAINED_TURN_AUDIO_BYTES);
  signal?.throwIfAborted();
  if (!restored?.chunks.length || turn.expiresAt <= Date.now()) return;

  let nextSample = restored.chunks[0]!.startSample;
  let bytes = 0;
  const buffers = restored.chunks.map(({ startSample, endSample, audio }) => {
    bytes += audio.byteLength;
    if (startSample !== nextSample || endSample - startSample <= 0n ||
      (endSample - startSample) * 2n !== BigInt(audio.byteLength) || bytes > MAX_RETAINED_TURN_AUDIO_BYTES) {
      throw new Error("retired audio contains an invalid sample range");
    }
    nextSample = endSample;
    return new Int16Array(audio);
  });
  return encodeWavFromPcm16(concatInt16(buffers), TARGET_SAMPLE_RATE);
}
