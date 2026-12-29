import { encodeWavFromPcm16, StreamingPcm16Resampler, TARGET_SAMPLE_RATE } from "../pcm";
import { createCanonicalPcmCapture, type AsyncPcmCaptureFactory, type PcmCapture } from "../pcmCapture";
import { RetainedPcmBuffer } from "../retainedPcmBuffer";
import { VOICE_CAPTURE_AUDIO_CONSTRAINTS } from "./audioConstraints";
import { acquireMicStream, releaseMicLease, type MicLease, type MicReleaseReason } from "./micOwnership";
import { ensureRunningSharedAudioContext, holdSharedAudioContext } from "./sharedAudioContext";
import { AUDIO_BITRATE, classifyMicFailure, createVoiceProviderFailure, type LastTurnAudio, type TranscriptionProvider } from "./types";
import type { WakeWordCaptureHandoff } from "./wakeword/passiveListener";
import { speakerDeliveryFailure } from "../api/voiceTranscription";
import { speakerPolicyCauseFor } from "../speakerPolicy";
import type { RetainedTranscription } from "../transport";

type TranscribeTurn = (blob: Blob, attempts: number, language: string) => Promise<RetainedTranscription>;

interface UnaryWhisperOptions {
  /** Host-owned raw microphone acquisition with support for pre-warmed streams. */
  acquireLegacyStream?: () => Promise<MediaStream>;
  acceptColdHandoff?: boolean;
  settleEmptyCapture?: boolean;
  discardOnDispose?: boolean;
}

/** WebM or canonical WAV recording with one unary request and retained retry audio. */
export class UnaryWhisperProvider implements TranscriptionProvider {
  private generation = 0;
  private releaseContext?: () => void;
  private recorder: MediaRecorder | null = null;
  private pcmCapture: PcmCapture | null = null;
  // Include the WAV header in the unary Audio Tools 10 MiB limit.
  private readonly pcm = new RetainedPcmBuffer((10 << 20) - 44);
  private stream: MediaStream | null = null;
  private lease: MicLease | null = null;
  private lastTurn: LastTurnAudio | null = null;
  language = "en";
  onResult: ((text: string) => void) | null = null;
  onError: TranscriptionProvider["onError"] = null;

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
    this.generation++;
    this.releaseContext?.();
    this.releaseContext = undefined;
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
    const generation = ++this.generation;
    const micStart = Date.now();
    try {
      if (this.options.acceptColdHandoff && input && "claim" in input) {
        const handoff = input.claim();
        if (!handoff) throw new Error("Voice capture handoff expired");
        this.lease = handoff.lease;
        this.stream = handoff.lease.stream;
        await this.startPcm(this.stream, handoff.captureFactory, generation);
        return;
      }

      const mimeType = typeof MediaRecorder === "function" &&
        ["audio/webm;codecs=opus", "audio/webm"].find(type => MediaRecorder.isTypeSupported?.(type));
      // Begin resume inside the initiating gesture, before the permission prompt.
      if (!mimeType) this.releaseContext = holdSharedAudioContext();
      const context = mimeType ? null : ensureRunningSharedAudioContext().catch(() => null);
      if (this.options.acquireLegacyStream) {
        const warm = input && !("claim" in input) && input.getTracks().every((track) => track.readyState === "live");
        const stream = warm ? input : await this.options.acquireLegacyStream();
        if (generation !== this.generation) {
          stream.getTracks().forEach(track => track.stop());
          return;
        }
        this.stream = stream;
      } else {
        const lease = await acquireMicStream("whisper", { audio: VOICE_CAPTURE_AUDIO_CONSTRAINTS });
        if (generation !== this.generation) {
          releaseMicLease(lease, "owner-replaced");
          return;
        }
        this.lease = lease;
        this.stream = lease.stream;
      }
      console.info("[voice] WhisperHTTP: microphone ready in %dms", Date.now() - micStart);
      if (mimeType) {
        this.startWebm(this.stream, mimeType);
      } else {
        const ctx = await context;
        if (generation !== this.generation) return;
        if (ctx?.state !== "running") throw new Error("Audio context unavailable");
        await this.startPcm(this.stream, (stream, onFrame) => createCanonicalPcmCapture(ctx, stream, onFrame, TARGET_SAMPLE_RATE), generation);
      }
    } catch (err) {
      if (generation !== this.generation) return;
      this.recorder = null;
      this.pcm.clear();
      this.releaseStream("setup-error");
      this.onError?.(classifyMicFailure(err));
    }
  }

  private startWebm(stream: MediaStream, mimeType: string): void {
    const startTime = Date.now();
    const chunks: Blob[] = [];
    this.recorder = new MediaRecorder(stream, { mimeType, audioBitsPerSecond: AUDIO_BITRATE });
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

  private async startPcm(stream: MediaStream, factory: AsyncPcmCaptureFactory, generation: number): Promise<void> {
    const resampler = new StreamingPcm16Resampler();
    const capture = await factory(stream, (samples, rate) => {
      if (generation !== this.generation || this.pcm.isOverflowed) return;
      this.pcm.append(resampler.process(samples, rate));
      if (this.pcm.isOverflowed) this.onError?.(createVoiceProviderFailure("retained_audio_budget_exceeded"));
    });
    if (generation !== this.generation) {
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
    const turn: LastTurnAudio = { blob, mimeType, durationMs, capturedAt };
    this.lastTurn = turn;
    const startedAt = Date.now();
    console.info("[voice] WhisperHTTP: recording=%dms, audioSize=%d bytes, sending POST", durationMs, blob.size);
    try {
      const reply = await this.transcribe(blob, 2, this.language);
      if (this.lastTurn !== turn) return;
      const failure = speakerDeliveryFailure(reply.speakerPolicy);
      if (failure) {
        this.onError?.(createVoiceProviderFailure(failure, speakerPolicyCauseFor(reply.speakerPolicy, reply.speakerPolicyCause)));
        return;
      }
      const text = reply.text.trim();
      if (!text && reply.repetitionSuppressed) {
        turn.repetitionSuppressed = true;
      }
      console.info("[voice] WhisperHTTP: transcription took %dms, %d chars", Date.now() - startedAt, text.length);
      this.onResult?.(text);
    } catch {
      if (this.lastTurn !== turn) return;
      console.warn("[voice] WhisperHTTP: transcription failed after %dms", Date.now() - startedAt);
      this.onError?.(createVoiceProviderFailure("transcription_failed"));
    }
  }

  stop(): void {
    if (this.pcmCapture) {
      this.pcmCapture.stop();
      this.pcmCapture = null;
      const samples = this.pcm.snapshot();
      this.pcm.clear();
      this.releaseStream("manual-stop");
      if (!samples?.length) {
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
