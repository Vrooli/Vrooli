import { digestAudio, newSessionIdentity, encodeWavFromPcm16, TARGET_SAMPLE_RATE } from "@vrooli/audio-capture-browser";
import { withStudioFiles } from "../studio/studioFileStore";

export const corpusKey = ["dictation", "local-corpus"] as const;

// Compound keys cannot collide with Studio's string-keyed files. A single
// committed transaction owns both the annotation and the original WAV.
const key = (id: string) => ["corpus", id];
export type Clip = {
  id: string;
  revision: number;
  savedAt: number;
  source: "scripted" | "free";
  referenceText: string;
  transcript: string;
  tags: string[];
  durationMs: number;
  wav: Blob;
};

type Annotation = Pick<Clip, "referenceText" | "tags">;
type Capture = Annotation & Pick<Clip, "source" | "transcript"> & { audio: Uint8Array; sampleRateHz: number };

function annotation({ referenceText, tags }: Annotation): Annotation {
  if (!referenceText.trim()) throw new Error("A reference is required");
  return { referenceText: referenceText.trim(), tags: [...new Set(tags.map(t => t.trim()).filter(Boolean))] };
}

export function prepareClip(capture: Capture): Clip {
  const { audio, sampleRateHz, source, transcript } = capture;
  if (sampleRateHz !== TARGET_SAMPLE_RATE || !audio.length || audio.length % 2) throw new Error("Expected 16 kHz PCM16");
  const samples = new Int16Array(audio.buffer, audio.byteOffset, audio.byteLength / 2);
  const wav = encodeWavFromPcm16(samples, sampleRateHz);
  return { id: newSessionIdentity(), revision: 1, savedAt: Date.now(), source, transcript,
    ...annotation(capture), durationMs: samples.length * 1000 / sampleRateHz, wav };
}

export async function createClip(capture: Capture): Promise<void> {
  const clip = prepareClip(capture);
  await withStudioFiles("readwrite", store => store.add(clip, key(clip.id)));
}

function isClip(value: unknown): value is Clip {
  return !!value && typeof value === "object" &&
    "id" in value && typeof value.id === "string" && value.id.length > 0 &&
    "revision" in value && Number.isSafeInteger(value.revision) &&
    "source" in value && (value.source === "scripted" || value.source === "free") &&
    "savedAt" in value && typeof value.savedAt === "number" &&
    "durationMs" in value && typeof value.durationMs === "number" && Number.isFinite(value.durationMs) &&
    "referenceText" in value && typeof value.referenceText === "string" &&
    "transcript" in value && typeof value.transcript === "string" &&
    "tags" in value && Array.isArray(value.tags) && value.tags.every(tag => typeof tag === "string") &&
    "wav" in value && value.wav instanceof Blob && value.wav.size > 44 && value.wav.type === "audio/wav";
}

export async function listClips(): Promise<Clip[]> {
  const range = IDBKeyRange.bound(["corpus"], ["corpus", []], true, true);
  const clips: unknown[] = await withStudioFiles("readonly", store => store.getAll(range));
  if (!clips.every(isClip)) throw new Error("Invalid local clip");
  return clips.sort((a, b) => b.savedAt - a.savedAt || a.id.localeCompare(b.id));
}

// A second tab can edit or remove a clip while the first is open. Check the
// revision in the write transaction, and again before any explicit replay.
export function currentClip(clip: Clip, change?: Annotation | "delete"): Promise<Clip> {
  const edits = change && change !== "delete" ? annotation(change) : change;
  return withStudioFiles(change ? "readwrite" : "readonly", store => {
    const request = store.get(key(clip.id));
    request.onsuccess = () => {
      const found: unknown = request.result;
      if (!isClip(found) || found.id !== clip.id || found.revision !== clip.revision) {
        store.transaction.abort();
      } else if (edits === "delete") {
        store.delete(key(clip.id));
      } else if (edits) {
        store.put({ ...found, ...edits, revision: found.revision + 1 }, key(clip.id));
      }
    };
    return request;
  });
}

function base64(bytes: Uint8Array): string {
  // Only the final chunk may have base64 padding.
  const parts: string[] = [];
  const size = 3 * 8192;
  for (let i = 0; i < bytes.length; i += size) {
    parts.push(btoa(String.fromCharCode(...bytes.subarray(i, i + size))));
  }
  return parts.join("");
}

/** Explicit allowlist only. Exclude drafts, device information and model replies. */
export async function corpusExport(clips: readonly Clip[]): Promise<Blob> {
  if (!clips.length) throw new Error("No clips selected");
  const parts: BlobPart[] = ['{"schema":"audio-tools.local-corpus/v1","cases":['];
  for (const [index, clip] of clips.entries()) {
    const audio = await clip.wav.arrayBuffer();
    const sha = new Uint8Array(await digestAudio(audio));
    if (index) parts.push(",");
    parts.push(new Blob([JSON.stringify({
      case_key: clip.id, reference: clip.referenceText, tags: clip.tags,
      audio_sha256: Array.from(sha, n => n.toString(16).padStart(2, "0")).join(""),
      audio_wav_base64: base64(new Uint8Array(audio)),
    })]));
  }
  return new Blob([...parts, "]}"], { type: "application/json" });
}
