import { AudioFormat } from "@vrooli/proto-types/audio-tools/v1/common/common_pb";

const filenameFormats = new Map([
  ["wav", AudioFormat.WAV],
  ["mp3", AudioFormat.MP3],
  ["flac", AudioFormat.FLAC],
  ["ogg", AudioFormat.OGG],
  ["oga", AudioFormat.OGG],
  ["webm", AudioFormat.WEBM],
  ["opus", AudioFormat.OPUS],
  ["aac", AudioFormat.AAC],
  ["m4a", AudioFormat.AAC],
  ["mp4", AudioFormat.AAC],
]);
const recordingFormats = new Set<AudioFormat>(filenameFormats.values());

const mediaTypes = new Map([
  ["audio/wav", AudioFormat.WAV],
  ["audio/wave", AudioFormat.WAV],
  ["audio/x-wav", AudioFormat.WAV],
  ["audio/vnd.wave", AudioFormat.WAV],
  ["audio/mpeg", AudioFormat.MP3],
  ["audio/mp3", AudioFormat.MP3],
  ["audio/flac", AudioFormat.FLAC],
  ["audio/x-flac", AudioFormat.FLAC],
  ["audio/ogg", AudioFormat.OGG],
  ["application/ogg", AudioFormat.OGG],
  ["audio/webm", AudioFormat.WEBM],
  ["video/webm", AudioFormat.WEBM],
  ["audio/opus", AudioFormat.OPUS],
  ["audio/aac", AudioFormat.AAC],
  ["audio/mp4", AudioFormat.AAC],
  ["audio/m4a", AudioFormat.AAC],
  ["audio/x-m4a", AudioFormat.AAC],
  ["video/mp4", AudioFormat.AAC],
]);

type RecordingSource = Blob & { name?: string };

// Compare the recognizable container header before relying on OS-provided
// MIME metadata or a filename, which may change when a file is renamed.
export function recordingContainerFormat(audio: Uint8Array): AudioFormat | undefined {
  function signature(offset: number, ascii: string) {
    for (let i = 0; i < ascii.length; i++) {
      if (audio[offset + i] !== ascii.charCodeAt(i)) return false;
    }
    return true;
  }
  if (signature(0, "RIFF") && signature(8, "WAVE")) return AudioFormat.WAV;
  if (signature(0, "fLaC")) return AudioFormat.FLAC;
  if (signature(0, "OggS")) return AudioFormat.OGG;
  if (signature(0, "ID3")) return AudioFormat.MP3;
  if (signature(4, "ftyp")) return AudioFormat.AAC;
  if (audio[0] === 0x1a && audio[1] === 0x45 && audio[2] === 0xdf && audio[3] === 0xa3) return AudioFormat.WEBM;
}

function recordingAudioFormat(input: RecordingSource, audio: Uint8Array, fallback: AudioFormat): AudioFormat {
  const [type = ""] = input.type.split(";", 1);
  const mediaType = type.trim().toLowerCase();
  const extension = input.name?.match(/\.([^.]+)$/)?.[1]?.toLowerCase() ?? "";
  return recordingContainerFormat(audio) ?? mediaTypes.get(mediaType) ?? filenameFormats.get(extension) ?? fallback;
}

export function isRecordingAudioFormat(value: unknown): value is AudioFormat {
  return typeof value === "number" && recordingFormats.has(value);
}

export async function readRecordingAudioFormat(file: File): Promise<AudioFormat> {
  const header = new Uint8Array(await file.slice(0, 12).arrayBuffer());
  return recordingAudioFormat(file, header, AudioFormat.WAV);
}

export async function recordingTranscriptionInput(file: RecordingSource, fallback = AudioFormat.WAV) {
  const audio = new Uint8Array(await file.arrayBuffer());
  return { audio, format: recordingAudioFormat(file, audio, fallback) };
}
