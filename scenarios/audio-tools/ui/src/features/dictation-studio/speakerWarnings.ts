import { parseSpeakerPolicyCause, type SpeakerPolicyCause } from "@vrooli/audio-capture-browser";
import { strings } from "../../consts/strings";

// The flags still control review, including when an older peer omits the cause.
export type SpeakerWarnings = { unverified?: true; excluded?: true; speakerCause?: SpeakerPolicyCause };
type Warning = "unverified" | "excluded";

export function speakerWarning(kind: Warning, cause?: unknown): SpeakerWarnings {
  const speakerCause = parseSpeakerPolicyCause(cause);
  return { [kind]: true, ...(speakerCause && { speakerCause }) };
}

// Never project a single cause onto mixed evidence. This also covers undo,
// when the newer pending draft may already carry its own warning.
export function mergeWarnings<T extends SpeakerWarnings>(previous: T, next: T): T {
  const combined = { ...previous, ...next };
  if ((combined.unverified && combined.excluded) ||
      ((previous.excluded || previous.unverified) && (next.excluded || next.unverified)
        && previous.speakerCause !== next.speakerCause)) {
    delete combined.speakerCause;
  }
  return combined;
}

export function speakerMessage(kind: Warning, cause?: SpeakerPolicyCause) {
  const labels = strings.dictationStudio;
  const excluded = kind === "excluded";
  switch (cause) {
    case "insufficient_speech": return excluded ? labels.excludeShortSpeech : labels.reviewShortSpeech;
    case "verification_unavailable": return excluded ? labels.excludeVerificationUnavailable : labels.reviewVerificationUnavailable;
    case "speaker_mismatch": return excluded ? labels.excludeDifferentSpeaker : labels.reviewDifferentSpeaker;
    case "separation_unavailable": return excluded ? labels.speakerRejected : labels.reviewSeparationUnavailable;
    default: return excluded ? labels.speakerRejected : labels.unverifiedSpeech;
  }
}
