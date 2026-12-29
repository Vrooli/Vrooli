import { parseSpeakerPolicyCause, speakerPolicyCauseFor, type SpeakerPolicyCause } from "./speakerPolicy";

/** Provider-neutral messages emitted by Audio Tools' replay-safe stream. */
export interface StreamMessage {
  type: string;
  code?: string;
  text?: string;
  reviewText?: string;
  noSpeechDetected?: boolean;
  segmentLocal?: boolean;
  processedSequence?: number;
  processedEndSample?: number;
  providerId?: string;
  modelId?: string;
  providerTier?: "local" | "byok" | "vrooli" | string;
  segmentId?: string;
  segmentIndex?: number;
  startSample?: number;
  endSample?: number;
  speakerPolicy?: "applied" | "degraded" | "rejected" | string;
  speakerPolicyCause?: SpeakerPolicyCause;
  score?: number;
  threshold?: number;
  enabled?: boolean;
  profileConfigured?: boolean;
  voiced?: boolean;
  silenceElapsedMs?: number;
  silenceTimeoutMs?: number;
  tickSeq?: number;
  silenceTimedOut?: boolean;
}

/** Convert a generated 64-bit sample cursor without silently rounding it. */
export function safeSampleNumber(value: bigint | number | undefined): number | undefined {
  if (typeof value === "bigint") {
    return value >= 0n && value <= BigInt(Number.MAX_SAFE_INTEGER) ? Number(value) : undefined;
  }
  return Number.isSafeInteger(value) && (value ?? -1) >= 0 ? value : undefined;
}

/** Exact browser-facing message vocabulary stewarded by audio-tools. */
export const STREAM_MESSAGE_TYPES = {
  partial: "partial",
  final: "final",
  segmentFinal: "segment-final",
  segmentRejected: "segment-rejected",
  error: "error",
  done: "done",
  status: "status",
  vadState: "vad-state",
} as const;

export interface StreamMessageHandlers {
  onStatus(code: string, text: string, processedSequence?: bigint, providerIdentity?: { providerId?: string; modelId?: string; providerTier?: string }): void;
  onProviderIdentity?(identity: { providerId?: string; modelId?: string; providerTier?: string }): void;
  onPartial(text: string, segmentLocal?: boolean): void;
  onSegmentFinal(text: string, index: number, speakerPolicy?: string, endSample?: number, cause?: SpeakerPolicyCause): void;
  onSegmentAccepted(index: number, score: number, threshold: number): void;
  onSegmentRejected(index: number, score: number, threshold: number, cause?: SpeakerPolicyCause): void;
  onSpeakerStatus(enabled: boolean, profileConfigured: boolean): void;
  onVadState(state: { voiced: boolean; silenceElapsedMs: number; silenceTimeoutMs: number; tickSeq: number; silenceTimedOut: boolean }): void;
  onFinal(text: string, coverage?: { endSample: number; sequence?: number; reviewText?: string; noSpeechDetected?: boolean }): void;
  onError(code: string, text: string, route?: Pick<StreamMessage, "providerId" | "modelId" | "providerTier">): void;
}

/**
 * Parses and dispatches the shared v2 stream vocabulary. Segment identities
 * are de-duplicated here so every host gets identical reconnect semantics.
 * Malformed frames are ignored: they must not change capture or journal state.
 */
export function dispatchStreamMessage(raw: unknown, handlers: StreamMessageHandlers, deliveredSegmentIDs: Set<string>): void {
  let message: StreamMessage;
  try {
    message = JSON.parse(String(raw)) as StreamMessage;
  } catch {
    return;
  }
  dispatchStreamEvent(message, handlers, deliveredSegmentIDs);
}

/** Dispatches an already-decoded stream event from Connect or another typed transport. */
export function dispatchStreamEvent(message: StreamMessage, handlers: StreamMessageHandlers, deliveredSegmentIDs: Set<string>): void {
  switch (message.type) {
    case "status":
      handlers.onStatus(
        message.code ?? "stream_status",
        // No fabricated copy. Most status frames are protocol housekeeping —
        // `processed_acknowledgement` arrives per acknowledged wire batch,
        // several times a second — and inventing a sentence for them turned
        // every acknowledgement into a user-facing notice. A status carries
        // human-readable text only when its emitter meant a human to read it.
        message.text ?? "",
        typeof message.processedSequence === "number" && Number.isSafeInteger(message.processedSequence) && message.processedSequence >= 0
          ? BigInt(message.processedSequence)
          : undefined,
        ...(message.providerId || message.modelId || message.providerTier
          ? [{ providerId: message.providerId, modelId: message.modelId, providerTier: message.providerTier }]
          : []),
      );
      if (message.providerId || message.modelId || message.providerTier) {
        handlers.onProviderIdentity?.({ providerId: message.providerId, modelId: message.modelId, providerTier: message.providerTier });
      }
      return;
    case "partial":
      if (!message.text) return;
      if (message.segmentLocal === true) handlers.onPartial(message.text, true);
      else handlers.onPartial(message.text);
      return;
    case "segment-final": {
      if (message.providerId || message.modelId || message.providerTier) {
        handlers.onProviderIdentity?.({ providerId: message.providerId, modelId: message.modelId, providerTier: message.providerTier });
      }
      if (message.text === undefined) return;
      if (message.segmentId && deliveredSegmentIDs.has(message.segmentId)) return;
      if (message.segmentId) deliveredSegmentIDs.add(message.segmentId);
      const index = message.segmentIndex ?? (message.segmentId ? deliveredSegmentIDs.size - 1 : 0);
      const cause = speakerPolicyCauseFor(message.speakerPolicy, message.speakerPolicyCause);
      handlers.onSegmentFinal(message.text, index, message.speakerPolicy, message.endSample, ...(cause ? [cause] : []));
      return;
    }
    case "segment-accepted":
      handlers.onSegmentAccepted(message.segmentIndex ?? 0, message.score ?? 0, message.threshold ?? 0);
      return;
    case "segment-rejected": {
      const cause = parseSpeakerPolicyCause(message.speakerPolicyCause);
      handlers.onSegmentRejected(message.segmentIndex ?? 0, message.score ?? 0, message.threshold ?? 0, ...(cause ? [cause] : []));
      return;
    }
    case "speaker-status":
      handlers.onSpeakerStatus(Boolean(message.enabled), Boolean(message.profileConfigured));
      return;
    case "vad-state":
      handlers.onVadState({ voiced: Boolean(message.voiced), silenceElapsedMs: message.silenceElapsedMs ?? 0, silenceTimeoutMs: message.silenceTimeoutMs ?? 0, tickSeq: message.tickSeq ?? 0, silenceTimedOut: Boolean(message.silenceTimedOut) });
      return;
    case "final":
      if (message.providerId || message.modelId || message.providerTier) {
        handlers.onProviderIdentity?.({ providerId: message.providerId, modelId: message.modelId, providerTier: message.providerTier });
      }
      if (message.processedEndSample !== undefined) {
        handlers.onFinal(message.text?.trim() ?? "", {
          endSample: message.processedEndSample,
          sequence: message.processedSequence,
          ...(message.noSpeechDetected ? { noSpeechDetected: true } : {}),
          ...(message.reviewText ? { reviewText: message.reviewText } : {}),
        });
      } else {
        handlers.onFinal(message.text?.trim() ?? "");
      }
      return;
    case "error":
      handlers.onError(message.code ?? "stream_error", message.text ?? "Streaming transcription failed",
        ...(message.code === "incomplete_coverage" && (message.providerId || message.modelId || message.providerTier) ? [message] : []));
  }
}
