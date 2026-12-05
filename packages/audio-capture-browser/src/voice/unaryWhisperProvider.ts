import { encodeWavFromPcm16, StreamingPcm16Resampler, TARGET_SAMPLE_RATE } from "../pcm";
import type { PcmCapture } from "../pcmCapture";
import { RetainedPcmBuffer } from "../retainedPcmBuffer";
import { VOICE_CAPTURE_AUDIO_CONSTRAINTS } from "./audioConstraints";
import { acquireMicStream, releaseMicLease, type MicLease, type MicReleaseReason } from "./micOwnership";
import { AUDIO_BITRATE, classifyMicError, WHISPER_FAILED_SENTINEL, type LastTurnAudio, type TranscriptionProvider } from "./types";
import type { WakeWordCaptureHandoff } from "./wakeword/passiveListener";

type TranscribeTurn = (blob: Blob, attempts: number, language: string) => Promise<string>;

interface UnaryWhisperOptions {
  /** Host-owned raw microphone acquisition with support for pre-warmed streams. */
  acquireLegacyStream?: () => Promise<MediaStream>;
  acceptColdHandoff?: boolean;
  settleEmptyCapture?: boolean;
  discardOnDispose?: boolean;
}

/** MediaRecorder fallback with one unary request and retained retry audio. */
export class UnaryWhisperProvider implements TranscriptionProvider {
  private recorder: MediaRecorder | null = null;
  private pcmCapture: PcmCapture | null = null;
  // Include the WAV header in the unary Audio Tools 10 MiB limit.
  private readonly pcm = new RetainedPcmBuffer((10 << 20) - 44);
  private stream: MediaStream | null = null;
  private lease: MicLease | null = null;
  private lastTurn: LastTurnAudio | null = null;
  language = "en";
  onResult: ((text: string) => void) | null = null;
  onError: ((error: string) => void) | null = null;

  constructor(private readonly transcribe: TranscribeTurn, private readonly options: UnaryWhisperOptions = {}) {}

  getStream(): MediaStream | null {
    return this.stream;
  }

  getLastTurnAudio(): LastTurnAudio | null {
    return this.lastTurn;
  }

  disposeLastTurn(): void {
    this.lastTurn = null;
  }

  // Batch sends the entire turn on stop, so auto-stop has no separate tail.
  dropTail(): void {}

  private releaseStream(reason: MicReleaseReason): void {
    if (this.lease) {
      releaseMicLease(this.lease, reason);
      this.lease = null;
    } else if (this.options.acquireLegacyStream) {
      this.stream?.getTracks().forEach((track) => track.stop());
    }
    this.stream = null;
  }

  async start(input?: MediaStream | WakeWordCaptureHandoff): Promise<void> {
    this.lastTurn = null;
    if (this.options.acceptColdHandoff && input && "claim" in input) {
      await this.startColdCapture(input);
      return;
    }

    const micStart = Date.now();
    try {
      if (this.options.acquireLegacyStream) {
        const warm = input && !("claim" in input) && input.getTracks().every((track) => track.readyState === "live");
        this.stream = warm ? input : await this.options.acquireLegacyStream();
      } else {
        this.lease = await acquireMicStream("whisper", { audio: VOICE_CAPTURE_AUDIO_CONSTRAINTS });
        this.stream = this.lease.stream;
      }
    } catch (err) {
      this.onError?.(this.options.acquireLegacyStream ? "Microphone access denied" : classifyMicError(err));
      return;
    }
    console.info("[voice] WhisperHTTP: microphone ready in %dms", Date.now() - micStart);
    const startTime = Date.now();
    const mimeType = MediaRecorder.isTypeSupported("audio/webm;codecs=opus") ? "audio/webm;codecs=opus" : "audio/webm";
    const chunks: Blob[] = [];
    this.recorder = new MediaRecorder(this.stream, { mimeType, audioBitsPerSecond: AUDIO_BITRATE });
    this.recorder.ondataavailable = (event) => {
      if (event.data.size > 0) chunks.push(event.data);
    };
    this.recorder.onstop = async () => {
      const stopTime = Date.now();
      this.releaseStream("manual-stop");
      if (!chunks.length && !this.options.settleEmptyCapture) return;
      const blob = new Blob(chunks, { type: "audio/webm" });
      chunks.length = 0;
      await this.finish(blob, mimeType, stopTime - startTime, stopTime);
    };
    this.recorder.start();
  }

  private async startColdCapture(input: WakeWordCaptureHandoff): Promise<void> {
    const handoff = input.claim();
    if (!handoff) throw new Error("The first audio could not be retained while checking voice readiness. Try again.");
    this.lease = handoff.lease;
    this.stream = handoff.lease.stream;
    const resampler = new StreamingPcm16Resampler();
    const capture = await handoff.captureFactory(this.stream, (samples, rate) => {
      this.pcm.append(resampler.process(samples, rate));
      if (this.pcm.isOverflowed) this.onError?.("This recording exceeds the batch audio limit. Try a shorter turn.");
    });
    if (this.lease !== handoff.lease) {
      capture.stop();
      return;
    }
    this.pcmCapture = {
      stop: () => {
        capture.stop();
        this.pcm.append(resampler.finish());
      },
    };
  }

  private async finish(blob: Blob, mimeType: string, durationMs: number, capturedAt: number): Promise<void> {
    if (blob.size === 0) {
      this.onResult?.("");
      return;
    }
    this.lastTurn = { blob, mimeType, durationMs, capturedAt };
    const startedAt = Date.now();
    console.info("[voice] WhisperHTTP: recording=%dms, audioSize=%d bytes, sending POST", durationMs, blob.size);
    try {
      const text = (await this.transcribe(blob, 2, this.language)).trim();
      console.info("[voice] WhisperHTTP: transcription took %dms, %d chars", Date.now() - startedAt, text.length);
      this.onResult?.(text);
    } catch {
      console.warn("[voice] WhisperHTTP: transcription failed after %dms", Date.now() - startedAt);
      this.onError?.(WHISPER_FAILED_SENTINEL);
    }
  }

  stop(): void {
    if (this.pcmCapture) {
      this.pcmCapture.stop();
      this.pcmCapture = null;
      const samples = this.pcm.snapshot();
      this.pcm.clear();
      this.releaseStream("manual-stop");
      if (!samples) {
        this.onResult?.("");
        return;
      }
      const blob = encodeWavFromPcm16(samples, TARGET_SAMPLE_RATE);
      void this.finish(blob, "audio/wav", samples.length * 1000 / TARGET_SAMPLE_RATE, Date.now());
    } else if (this.recorder?.state === "recording") {
      // Wait for the final data event before releasing the microphone.
      this.recorder.stop();
    } else {
      this.releaseStream("manual-stop");
    }
  }

  dispose(): void {
    this.pcmCapture?.stop();
    this.pcmCapture = null;
    this.pcm.clear();
    const recorder = this.recorder;
    if (recorder && this.options.discardOnDispose) {
      recorder.onstop = null;
      recorder.ondataavailable = null;
      this.recorder = null;
    }
    if (recorder?.state === "recording") recorder.stop();
    this.releaseStream("unmount");
    this.lastTurn = null;
  }
}
