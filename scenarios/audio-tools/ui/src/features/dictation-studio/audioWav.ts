// audioWav — extract raw signed-16-bit little-endian PCM from a WAV blob.
//
// PcmVoiceStreamProvider.getLastTurnAudio() retains the completed turn as a
// canonical 16 kHz mono WAV (it wraps the captured PCM via
// encodeWavFromPcm16). The corpus stores raw PCM with a `format` hint, so we
// strip the RIFF container back down to its `data` chunk and read the real
// sample rate from the `fmt ` chunk. Parsing the chunk table (rather than
// assuming a fixed 44-byte header) allows extra chunks. The returned PCM
// view borrows the WAV buffer and excludes its headers and chunk padding.

export interface ExtractedPcm {
  pcm: Uint8Array;
  sampleRateHz: number;
}

function readTag(view: DataView, offset: number): string {
  return (
    String.fromCharCode(view.getUint8(offset)) +
    String.fromCharCode(view.getUint8(offset + 1)) +
    String.fromCharCode(view.getUint8(offset + 2)) +
    String.fromCharCode(view.getUint8(offset + 3))
  );
}

export function extractPcm16FromWav(buffer: ArrayBuffer): ExtractedPcm {
  if (buffer.byteLength < 12) {
    throw new Error("buffer too small to be a WAV file");
  }
  const view = new DataView(buffer);
  if (readTag(view, 0) !== "RIFF" || readTag(view, 8) !== "WAVE") {
    throw new Error("not a RIFF/WAVE buffer");
  }

  const end = view.getUint32(4, true) + 8;
  if (end < 12 || end > buffer.byteLength) throw new Error("invalid RIFF size");

  let sampleRateHz = 0;
  let pcm: Uint8Array | undefined;
  let offset = 12;
  while (offset < end) {
    const body = offset + 8;
    if (body > end) throw new Error("truncated WAV chunk header");
    const id = readTag(view, offset);
    const size = view.getUint32(offset + 4, true);
    offset = body + size + (size % 2);
    if (offset > end) throw new Error("truncated WAV chunk");

    if (id === "fmt ") {
      if (sampleRateHz > 0 || size < 16) throw new Error("invalid WAV format chunk");
      const rate = view.getUint32(body + 4, true);
      if (view.getUint16(body, true) !== 1 || view.getUint16(body + 2, true) !== 1 ||
          view.getUint16(body + 12, true) !== 2 || view.getUint16(body + 14, true) !== 16 ||
          rate === 0 || view.getUint32(body + 8, true) !== 2 * rate) {
        throw new Error("WAV must contain mono 16-bit PCM");
      }
      sampleRateHz = rate;
    } else if (id === "data") {
      if (pcm || size === 0 || size % 2 !== 0) throw new Error("invalid WAV PCM data chunk");
      pcm = new Uint8Array(buffer, body, size);
    }
  }

  if (!sampleRateHz || !pcm) throw new Error("WAV requires format and PCM data chunks");
  return { pcm, sampleRateHz };
}

/** Derive duration in ms from a signed-16-bit mono PCM byte length. */
export function pcm16DurationMs(byteLength: number, sampleRateHz: number): number {
  if (sampleRateHz <= 0) return 0;
  const samples = Math.floor(byteLength / 2);
  return Math.round((samples / sampleRateHz) * 1000);
}
