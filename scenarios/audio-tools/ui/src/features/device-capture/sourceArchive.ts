import {
  concatInt16,
  createCanonicalPcmCapture,
  encodeWavFromPcm16,
  floatTo16BitPCM,
  getSharedAudioContext,
  type PcmCaptureFactory,
} from "@vrooli/audio-capture-browser";

// Keep the browser input rate before speech resampling. Each file stands
// alone, with a sample offset so gaps can be identified without a transcript.
export function archiveSource(
  save: (name: string, audio: Blob) => Promise<void>,
  failed: (reason: unknown) => void,
) {
  return async (stream: MediaStream, forward: Parameters<PcmCaptureFactory>[1]) => {
    const start = new Date().toISOString();
    let frames: Int16Array[] = [];
    let length = 0;
    let offset = 0;
    let rate = 0;
    let closed = false;

    function flush() {
      if (!length) return;
      const name = start + "-sample-" + String(offset).padStart(10, "0") + ".wav";
      const wav = encodeWavFromPcm16(concatInt16(frames), rate);
      offset += length;
      frames = [];
      length = 0;
      void save(name, wav).catch(failed);
    }

    const capture = await createCanonicalPcmCapture(getSharedAudioContext(), stream, (samples, sampleRate) => {
      if (closed) return;
      rate = sampleRate;
      frames.push(floatTo16BitPCM(samples));
      length += samples.length;
      if (length >= 10 * rate) flush();
      forward(samples, sampleRate);
    });
    return {
      stop() {
        if (closed) return;
        closed = true;
        capture.stop();
        flush();
      },
    };
  };
}
