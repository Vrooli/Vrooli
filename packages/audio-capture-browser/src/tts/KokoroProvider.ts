import type { TTSPlaybackCapabilities, TTSPlaybackProgressCallback, TTSPlaybackState, TTSProvider, TTSSpeakOptions } from "./types";
import { isLocalPresetVoice } from "./types";
import type { TTSCacheControl, TTSSynthesisMetrics } from "./runtime";

type PreparedSpeech = { blob: Blob; metrics: TTSSynthesisMetrics | null };

export type KokoroSynthesizeFn = (
  input: string,
  voice?: string,
  speed?: number,
  signal?: AbortSignal,
  cache?: TTSCacheControl,
) => Promise<Blob>;

export type KokoroSynthesizeWithMetricsFn = (
  input: string,
  voice?: string,
  speed?: number,
  signal?: AbortSignal,
  cache?: TTSCacheControl,
) => Promise<{ blob: Blob; metrics: TTSSynthesisMetrics }>;

export interface KokoroProviderOptions {
  /**
   * Override the synthesize implementation. Tests pass their own mock
   * here. Defaults to the web-console AudioRuntimeService same-origin
   * Connect client.
   *
   * When provided without `synthesizeWithMetrics`, calls are wrapped to
   * skip telemetry (no requestId is tracked).
   */
  synthesize?: KokoroSynthesizeFn;
  /**
   * Timing-aware synthesize override. When provided, takes precedence over
   * `synthesize` and enables play-start telemetry correlation. Production
   * defaults to `synthesizeTTSWithMetrics`.
   */
  synthesizeWithMetrics?: KokoroSynthesizeWithMetricsFn;
  reportTTSPlayStart?: (metrics: TTSSynthesisMetrics) => void;
  /** Called when the server identifies the provider that synthesized audio. */
  onProviderResolved?: (providerId: string, providerTier?: string) => void;
}

/**
 * TTS provider backed by the Kokoro synthesis API.
 *
 * Playback pipeline:
 *   MP3 blob → URL.createObjectURL() → HTMLAudioElement.play()
 *
 * A single reusable HTMLAudioElement is created in the constructor.
 * Blob URLs are revoked on stop / dispose / next speak call to prevent leaks.
 */
// Minimal valid silent WAV: 46 bytes, 16-bit mono, 8 kHz, 1 sample of silence.
// Used once per session to activate the reusable HTMLAudioElement inside a
// user gesture so subsequent programmatic play() calls bypass the browser
// autoplay policy. Must contain at least one sample of real PCM data —
// earlier 0-byte variants caused Chrome to fire MEDIA_ERR_DECODE on every
// `src=` assignment, storming the provider with spurious 'error' events.
const SILENT_WAV_DATA_URL =
  "data:audio/wav;base64,UklGRiYAAABXQVZFZm10IBAAAAABAAEAQB8AAIA+AAACABAAZGF0YQIAAAAAAA==";

/**
 * Non-fatal outcome for a single paragraph inside speakSequence when its
 * primary synth+play failed but the sequence continued: it was recovered by a
 * retry, recovered via the browser voice, or skipped after all recovery failed.
 * Surfaced through KokoroProvider.onParagraphOutcome for observability; it never
 * affects whether the remaining paragraphs play.
 */
export type TTSParagraphOutcome = "retried" | "fell-back" | "skipped";

/** True for an intentional stop/dispose abort (as opposed to a paragraph
 *  synth-reject or decode error, which must NOT halt the whole sequence). */
function isAbortError(err: unknown): boolean {
  return (
    err instanceof DOMException
      ? err.name === "AbortError"
      : typeof err === "object" && err !== null && (err as { name?: string }).name === "AbortError"
  );
}

type PlaybackTrack = {
  pause: () => void;
  resume: () => void;
} & ({ kind: "media"; settle: (error?: Error) => void } | { kind: "browser" });

export class KokoroProvider implements TTSProvider {
  private _isSpeaking = false;
  private _isPaused = false;
  private abortController: AbortController | null = null;
  private audio: HTMLAudioElement;
  private blobUrl: string | null = null;
  private track: PlaybackTrack | null = null;
  private progressCallback: TTSPlaybackProgressCallback | null = null;
  private unlocked = false;

  /**
   * Optional non-fatal per-paragraph outcome hook, fired when a paragraph in
   * speakSequence was retried, fell back to the browser voice, or was skipped.
   * Wired by the observability layer; it never blocks or halts playback.
   */
  onParagraphOutcome: ((info: { index: number; outcome: TTSParagraphOutcome; text: string }) => void) | null = null;

  /**
   * Fired whenever the provider settles to idle (a terminal speak call finished,
   * was stopped, or errored). Used by the playback registry to dispose an
   * orphaned provider once its tail completes. Non-fatal; never gates playback.
   */
  onSettled: (() => void) | null = null;

  readonly capabilities: TTSPlaybackCapabilities = {
    canPause: true,
    canSeek: true,
    canAdjustSpeed: true,
    canAdjustVolume: true,
  };

	private readonly synthesizeWithMetrics: KokoroSynthesizeWithMetricsFn;
	private readonly reportTTSPlayStart?: (metrics: TTSSynthesisMetrics) => void;
	private readonly onProviderResolved?: (providerId: string, providerTier?: string) => void;

	constructor(options: KokoroProviderOptions = {}) {
		this.reportTTSPlayStart = options.reportTTSPlayStart;
		this.onProviderResolved = options.onProviderResolved;
    if (options.synthesizeWithMetrics) {
      this.synthesizeWithMetrics = options.synthesizeWithMetrics;
    } else if (options.synthesize) {
      const synth = options.synthesize;
      this.synthesizeWithMetrics = async (input, voice, speed, signal, cache) => ({
        blob: await synth(input, voice, speed, signal, cache),
        // Test-injected synthesize: no requestId, telemetry sentinel only.
        metrics: { requestId: "test-no-rid", synthStartMs: 0, totalChars: input.length },
      });
    } else {
		this.synthesizeWithMetrics = async () => {
			throw new Error("Kokoro runtime is not configured; pass a TTSRuntime adapter");
		};
    }
    this.audio = new Audio();
    this.audio.addEventListener("timeupdate", this.handleTimeUpdate);
    this.audio.addEventListener("ended", this.handleEnded);
    this.audio.addEventListener("error", this.handleError);
  }

  async unlock(force = false): Promise<boolean> {
    if (this.unlocked && !force) return true;
    // Never disturb an active playback by reassigning `src` — Chrome's
    // sticky activation must already exist if we're actively playing, and
    // a stray gesture-handler unlock call mid-playback would otherwise
    // interrupt the audio and spray MEDIA_ERR_DECODE events.
    if (this._isSpeaking && (this.track || !this.audio.paused)) {
      this.unlocked = true;
      return true;
    }
    try {
      this.audio.src = SILENT_WAV_DATA_URL;
      this.audio.muted = true;
      await this.audio.play();
      this.audio.pause();
      this.audio.removeAttribute("src");
      this.audio.load();
      this.audio.muted = false;
      this.unlocked = true;
      return true;
    } catch {
      this.audio.muted = false;
      return false;
    }
  }

  isUnlocked(): boolean {
    return this.unlocked;
  }

  /** Build server cache-control for a paragraph. Only meaningful when the
   *  caller supplied an eventId (Kokoro auto/replay path); undefined otherwise,
   *  so one-off / test speech is never cached. */
  private cacheControl(opts: TTSSpeakOptions | undefined, chunkIndex: number): TTSCacheControl | undefined {
    if (!opts?.eventId) return undefined;
    return { eventId: opts.eventId, version: opts.version, chunkIndex };
  }

  private async prepareSpeech(text: string, index: number, opts: TTSSpeakOptions | undefined, signal: AbortSignal): Promise<PreparedSpeech> {
    if (opts?.loadCachedParagraph) {
      let cached: Blob | null = null;
      try {
        cached = await opts.loadCachedParagraph(index, signal);
      } catch {
        // A failed cache lookup uses this paragraph's synthesis.
      }
      this.throwIfAborted(signal);
      if (cached !== null) return { blob: cached, metrics: null };
    }
    return this.synthesizeWithMetrics(text, opts?.voice, opts?.rate, signal, this.cacheControl(opts, index));
  }

  async speak(text: string, opts?: TTSSpeakOptions): Promise<void> {
    const controller = this.beginPlayback();
    const { signal } = controller;

    try {
      await this.playPrepared(this.prepareSpeech(text, 0, opts, signal), signal);
    } finally {
      this.finishPlayback(controller);
    }
  }

  /**
   * Play each paragraph as its cache lookup or synthesis resolves, with one
   * successor prepared during native playback.
   *
   * TTS twin of the event-durability contract: each paragraph is a DURABLE
   * ORDERED UNIT. A single-paragraph fault is isolated on that unit
   * (playParagraphResilient: retry → browser-voice fallback → skip-with-notice)
   * so the remaining paragraphs normally play to completion. An explicitly
   * selected local stock preset must keep its voice and language. When retry
   * fails for that selection, surface the error without a substitute voice.
   * This is the playback analogue of a durable STT segment.
   * See scenarios/audio-tools/docs/domains/stt/streaming-pipeline.md#event-durability-contract.
   */
  async speakSequence(texts: string[], opts?: TTSSpeakOptions): Promise<void> {
    if (texts.length === 0) return;
    if (texts.length === 1 && texts[0]) return this.speak(texts[0], opts);

    const controller = this.beginPlayback();
    const { signal } = controller;

    const prepare = (index: number) => {
      const pending = this.prepareSpeech(texts[index] ?? "", index, opts, signal);
      // Observe early lookahead failures. The original promise still rejects
      // when playback reaches this paragraph and applies its recovery policy.
      pending.catch(() => undefined);
      return pending;
    };
    let lookahead: ReturnType<typeof prepare> | undefined;

    try {
      for (let i = 0; i < texts.length; i++) {
        if (signal.aborted) throw this.createAbortError();
        const promise = lookahead ?? prepare(i);
        lookahead = undefined;
        const prefetchNext = () => {
          if (!lookahead && !signal.aborted && i + 1 < texts.length) {
            lookahead = prepare(i + 1);
          }
        };
        await this.playParagraphResilient(i, promise, texts[i] ?? "", opts, signal, prefetchNext);
      }
    } catch (err) {
      // Cancel any lookahead when the turn aborts or the chosen preset fails.
      controller.abort();
      throw err;
    } finally {
      this.finishPlayback(controller);
    }
  }

  async prewarm(texts: string[], opts?: TTSSpeakOptions): Promise<void> {
    if (texts.length === 0) return;
    const controller = new AbortController();
    await Promise.all(texts.map(async (text, index) => {
      try {
        await this.synthesizeWithMetrics(text, opts?.voice, opts?.rate, controller.signal, this.cacheControl(opts, index));
      } catch {
        // Prefetch is opportunistic. Playback performs its own retry and
        // fallback path when a paragraph is actually requested.
      }
    }));
  }

  /**
   * Play one paragraph of a sequence with graceful degradation. Attempts, in
   * order: (1) the already-pipelined synth + play; (2) one fresh re-synth +
   * play; (3) the browser speech voice; else skip. Every step short-circuits on
   * an abort. A selected local stock preset stops after a failed retry. For
   * other voices, report the outcome and move on.
   */
  private async playParagraphResilient(
    index: number,
    prepared: Promise<PreparedSpeech>,
    text: string,
    opts: TTSSpeakOptions | undefined,
    signal: AbortSignal,
    prefetchNext: () => void,
  ): Promise<void> {
    // Attempt 1: the pipelined cache lookup or synthesis.
    try {
      await this.playPrepared(prepared, signal, prefetchNext);
      return;
    } catch (err) {
      if (isAbortError(err) || signal.aborted || (err instanceof DOMException && err.name === "NotAllowedError")) throw err;
    }

    // Attempt 2: retry this paragraph once with a fresh synth.
    try {
      const retry = this.synthesizeWithMetrics(text, opts?.voice, opts?.rate, signal, this.cacheControl(opts, index));
      retry.catch(() => undefined); // bound the unhandled-rejection window
      await this.playPrepared(retry, signal, prefetchNext);
      this.reportParagraphOutcome(index, "retried", text);
      return;
    } catch (err) {
      if (isAbortError(err) || signal.aborted || isLocalPresetVoice(opts?.voice)) throw err;
    }

    // Attempt 3: per-paragraph browser-voice fallback.
    prefetchNext();
    const spoke = await this.speakViaBrowser(text, opts, signal);
    if (signal.aborted) throw this.createAbortError();
    if (spoke) {
      this.reportParagraphOutcome(index, "fell-back", text);
      return;
    }

    // All recovery failed: skip THIS paragraph only, keep the sequence going.
    this.reportParagraphOutcome(index, "skipped", text);
  }

  /** A 0-byte blob counts as a complete non-speakable paragraph. */
  private async playPrepared(
    prepared: Promise<PreparedSpeech>,
    signal: AbortSignal,
    prefetchNext?: () => void,
  ): Promise<void> {
    const { blob, metrics } = await prepared;
    this.throwIfAborted(signal);
    if (metrics?.providerId) this.onProviderResolved?.(metrics.providerId, metrics.providerTier);
    if (blob.size === 0) {
      prefetchNext?.();
      return;
    }
    await this.playBlobAndWait(blob, metrics, prefetchNext);
    if (signal.aborted) throw this.createAbortError();
  }

  /**
   * Speak one paragraph with the browser SpeechSynthesis voice. Resolves true
   * when the utterance finished, false when the browser voice is unavailable or
   * errored. Honors the abort signal (cancels in-flight speech).
   */
  private speakViaBrowser(text: string, opts: TTSSpeakOptions | undefined, signal: AbortSignal): Promise<boolean> {
    const synth = typeof window !== "undefined" ? window.speechSynthesis : undefined;
    if (!synth || typeof SpeechSynthesisUtterance === "undefined" || !text.trim()) {
      return Promise.resolve(false);
    }
    if (signal.aborted) return Promise.resolve(false);
    return new Promise<boolean>((resolve) => {
      const finish = (ok: boolean): void => {
        if (this.track !== track) return;
        this.track = null;
        signal.removeEventListener("abort", onAbort);
        if (paused) synth.resume();
        resolve(ok);
      };
      const onAbort = (): void => {
        if (started) {
          try { synth.cancel(); } catch { /* ignore */ }
        }
        finish(false);
      };
      const utter = new SpeechSynthesisUtterance(text);
      if (opts?.rate) utter.rate = opts.rate;
      utter.onend = () => finish(true);
      utter.onerror = () => finish(false);
      let started = false;
      let paused = false;
      const track: PlaybackTrack = {
        kind: "browser",
        pause: () => {
          if (!started) return;
          paused = true;
          synth.pause();
        },
        resume: () => {
          if (paused) {
            paused = false;
            synth.resume();
            return;
          }
          started = true;
          try { synth.speak(utter); } catch { finish(false); }
        },
      };
      this.track = track;
      signal.addEventListener("abort", onAbort, { once: true });
      if (!this._isPaused) track.resume();
    });
  }

  private reportParagraphOutcome(index: number, outcome: TTSParagraphOutcome, text: string): void {
    try {
      this.onParagraphOutcome?.({ index, outcome, text });
    } catch {
      /* observability must never break playback */
    }
  }

  /**
   * Play a pre-fetched audio blob (from the TTS cache) without synthesis.
   * Reuses the same HTMLAudioElement and blob lifecycle as speak().
   */
  async speakFromBlob(blob: Blob): Promise<void> {
    const controller = this.beginPlayback();
    try {
      if (blob.size > 0) await this.playBlobAndWait(blob, null);
    } finally {
      this.finishPlayback(controller);
    }
  }

  /**
   * Play a sequence of pre-fetched cache blobs (one per paragraph) in order,
   * without any synthesis. The replay counterpart to speakSequence: a fully
   * cached message plays end-to-end from the byte cache. Each blob is its own
   * track (accurate per-paragraph boundaries); a real stop/dispose abort halts
   * the tail, mirroring speakSequence. Empty blobs (non-speakable paragraphs)
   * are skipped.
   */
  async speakFromBlobs(blobs: Blob[]): Promise<void> {
    if (blobs.length === 0) return;
    if (blobs.length === 1 && blobs[0]) return this.speakFromBlob(blobs[0]);

    const controller = this.beginPlayback();
    const { signal } = controller;

    try {
      for (const blob of blobs) {
        if (signal.aborted) throw this.createAbortError();
        if (!blob || blob.size === 0) continue;
        await this.playBlobAndWait(blob, null);
        if (signal.aborted) throw this.createAbortError();
      }
    } finally {
      this.finishPlayback(controller);
    }
  }

  private beginPlayback(): AbortController {
    this.stop();
    const controller = new AbortController();
    this.abortController = controller;
    this._isSpeaking = true;
    return controller;
  }

  private finishPlayback(controller: AbortController): void {
    if (this.abortController !== controller) return;
    this.abortController = null;
    this.cleanup();
  }

  stop(): void {
    this.abortController?.abort();
    this.abortController = null;

    if (this.track?.kind === "media") this.track.settle(this.createAbortError());
    if (!this.audio.paused) {
      this.audio.pause();
    }
    this.audio.removeAttribute("src");
    this.audio.load(); // reset the element

    this.revokeBlobUrl();
    this.cleanup();
  }

  get isSpeaking(): boolean {
    return this._isSpeaking;
  }

  dispose(): void {
    this.stop();
    this.audio.removeEventListener("timeupdate", this.handleTimeUpdate);
    this.audio.removeEventListener("ended", this.handleEnded);
    this.audio.removeEventListener("error", this.handleError);
  }

  pause(): void {
    if (this._isSpeaking && !this._isPaused) {
      this._isPaused = true;
      this.track?.pause();
    }
  }

  resume(): void {
    if (this._isSpeaking && this._isPaused) {
      this._isPaused = false;
      this.track?.resume();
    }
  }

  seek(seconds: number): void {
    if (this._isSpeaking && Number.isFinite(this.audio.duration)) {
      this.audio.currentTime = Math.max(0, Math.min(seconds, this.audio.duration));
    }
  }

  setPlaybackRate(rate: number): void {
    this.audio.playbackRate = rate;
  }

  setVolume(level: number): void {
    this.audio.volume = Math.max(0, Math.min(1, level));
  }

  getPlaybackState(): TTSPlaybackState {
    return {
      currentTime: this.audio.currentTime,
      duration: Number.isFinite(this.audio.duration) ? this.audio.duration : null,
      isPaused: this._isPaused,
      playbackRate: this.audio.playbackRate,
      volume: this.audio.volume,
      isMuted: false,
      capabilities: this.capabilities,
    };
  }

  onProgress(callback: TTSPlaybackProgressCallback | null): void {
    this.progressCallback = callback;
  }

  // --- Private helpers ---

  /**
   * Load a blob into the reusable HTMLAudioElement, start playback, and
   * resolve when the track ends. Emits a play-start timing event keyed to
   * the synthesis requestId (when metrics are available).
   */
  private playBlobAndWait(blob: Blob, metrics: TTSSynthesisMetrics | null, onStart?: () => void): Promise<void> {
    this.revokeBlobUrl();
    this.blobUrl = URL.createObjectURL(blob);
    this.audio.src = this.blobUrl;
    this.audio.currentTime = 0;
    return new Promise<void>((resolve, reject) => {
      let attempt: Promise<void> | null = null;
      let reportedStart = false;
      const track: Extract<PlaybackTrack, { kind: "media" }> = {
        kind: "media",
        pause: () => {
          // Pausing an outstanding play() may reject it with AbortError.
          attempt = null;
          this.audio.pause();
        },
        resume: () => {
          const current = this.audio.play();
          attempt = current;
          current.then(() => {
            if (this.track !== track || attempt !== current || reportedStart) return;
            reportedStart = true;
            if (metrics && metrics.requestId !== "test-no-rid") {
              try { this.reportTTSPlayStart?.(metrics); } catch { /* never block playback */ }
            }
            onStart?.();
          }, (error: unknown) => {
            if (attempt !== current) return;
            track.settle(error instanceof Error || error instanceof DOMException ? error : new Error(String(error)));
          });
        },
        settle: (error) => {
          if (this.track !== track) return;
          this.track = null;
          if (error) reject(error);
          else resolve();
        },
      };
      this.track = track;
      if (!this._isPaused) track.resume();
    });
  }

  private handleTimeUpdate = (): void => {
    if (this.progressCallback && Number.isFinite(this.audio.duration)) {
      this.progressCallback(this.audio.currentTime, this.audio.duration);
    }
  };

  private handleEnded = (): void => {
    // Per-track end: resolve the active promise but DO NOT cleanup() —
    // speakSequence chains multiple plays, and flipping _isSpeaking=false
    // between paragraphs would race external observers. The terminal
    // caller (speak/speakSequence/speakFromBlob) runs cleanup() itself.
    if (this.track?.kind === "media") this.track.settle();
  };

  private handleError = (): void => {
    const mediaError = this.audio.error;
    if (this.track?.kind === "media") {
      this.track.settle(new Error(mediaError?.message ?? "Audio playback error"));
    }
  };

  private cleanup(): void {
    this._isSpeaking = false;
    this._isPaused = false;
    // Notify the playback registry (if any) that this provider is now idle, so
    // a handed-off/orphaned provider can be disposed once its tail completes.
    this.onSettled?.();
  }

  private revokeBlobUrl(): void {
    if (this.blobUrl) {
      URL.revokeObjectURL(this.blobUrl);
      this.blobUrl = null;
    }
  }

  private throwIfAborted(signal: AbortSignal): void {
    if (signal.aborted) {
      throw this.createAbortError();
    }
  }

  private createAbortError(): DOMException {
    return new DOMException("The operation was aborted.", "AbortError");
  }
}
