import { providerTierLabel } from "./api/protomap";
import { parseSpeakerPolicyCause, speakerPolicyCauseFor } from "./speakerPolicy";
import { safeSampleNumber, type StreamMessage } from "./streamMessages";

interface RouteIdentity {
  providerId?: string;
  modelId?: string;
  providerTier?: number;
}

type StreamEvent =
  | { case: "partial"; value: { text: string; segmentLocal?: boolean } }
  | { case: "segment"; value: RouteIdentity & { text: string; segmentId: string; startSample?: bigint; endSample?: bigint; speakerPolicy: string; speakerPolicyCause?: string } }
  | { case: "speakerRejection"; value: { score: number; threshold: number; speakerPolicyCause?: string } }
  | { case: "error"; value: { code: string; message: string } }
  | { case: "vadState"; value: { voiced: boolean; silenceElapsedMs: bigint; silenceTimeoutMs: bigint; tickSeq: bigint; silenceTimedOut: boolean } }
  | { case: "acknowledgement"; value: { processedSequence: bigint } }
  | { case: "sessionStatus"; value: RouteIdentity & { state: string; recoveryGuidance: string } }
  | { case: "done"; value: RouteIdentity & { finalText: string; reviewText?: string; noSpeechDetected?: boolean; terminalReason: string; processedEndSample?: bigint; processedSequence?: bigint } }
  | { case: "wakeWord" | undefined };

function identity(event: RouteIdentity) {
  return {
    providerId: event.providerId || undefined,
    modelId: event.modelId || undefined,
    providerTier: providerTierLabel(event.providerTier) || undefined,
  };
}

// Translates the v2 wire events shared by Audio Tools and consumer APIs.
export function voiceProtobufEvent({ event }: { event: StreamEvent }): StreamMessage | null {
  switch (event.case) {
    case "partial":
      return { type: "partial", text: event.value.text, segmentLocal: event.value.segmentLocal };
    case "segment": {
      const segment = event.value;
      const cause = speakerPolicyCauseFor(segment.speakerPolicy, segment.speakerPolicyCause);
      return {
        type: "segment-final", text: segment.text,
        segmentId: segment.segmentId || `${segment.startSample}:${segment.endSample}`,
        endSample: safeSampleNumber(segment.endSample), speakerPolicy: segment.speakerPolicy,
        ...(cause && { speakerPolicyCause: cause }),
        ...identity(segment),
      };
    }
    case "speakerRejection": {
      const { score, threshold, speakerPolicyCause } = event.value;
      const cause = parseSpeakerPolicyCause(speakerPolicyCause);
      return { type: "segment-rejected", score, threshold, ...(cause && { speakerPolicyCause: cause }) };
    }
    case "error":
      return { type: "error", code: event.value.code, text: event.value.message };
    case "vadState": {
      const state = event.value;
      return {
        type: "vad-state", voiced: state.voiced, silenceTimedOut: state.silenceTimedOut,
        silenceElapsedMs: Number(state.silenceElapsedMs), silenceTimeoutMs: Number(state.silenceTimeoutMs),
        tickSeq: Number(state.tickSeq),
      };
    }
    case "acknowledgement":
      return { type: "status", code: "processed_acknowledgement", processedSequence: safeSampleNumber(event.value.processedSequence) };
    case "sessionStatus":
      return { type: "status", code: `session_${event.value.state}`, text: event.value.recoveryGuidance, ...identity(event.value) };
    case "done": {
      if (event.value.terminalReason && event.value.terminalReason !== "completed") {
        return {
          type: "error", code: event.value.terminalReason, text: "The speech stream did not complete all captured audio.",
          ...(event.value.terminalReason === "incomplete_coverage" ? identity(event.value) : {}),
        };
      }
      const endSample = safeSampleNumber(event.value.processedEndSample);
      return {
        type: "final", text: event.value.finalText, ...identity(event.value),
        // Older servers omitted this proto3 scalar, which decodes to zero.
        ...(endSample ? {
          processedEndSample: endSample,
          ...(event.value.noSpeechDetected && event.value.terminalReason === "completed" ? { noSpeechDetected: true } : {}),
          processedSequence: safeSampleNumber(event.value.processedSequence),
          ...(event.value.reviewText && !event.value.finalText ? { reviewText: event.value.reviewText } : {}),
        } : {}),
      };
    }
    default:
      return null;
  }
}
