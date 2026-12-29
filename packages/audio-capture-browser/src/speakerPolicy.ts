const speakerPolicyCauses = [
  "insufficient_speech",
  "verification_unavailable",
  "speaker_mismatch",
  "separation_unavailable",
] as const;

/** Explanatory metadata only. The speaker policy controls delivery. */
export type SpeakerPolicyCause = typeof speakerPolicyCauses[number];

export function parseSpeakerPolicyCause(value: unknown): SpeakerPolicyCause | undefined {
  return speakerPolicyCauses.find(cause => cause === value);
}

/** An absent, future or successful verdict cannot substantiate a warning. */
export function speakerPolicyCauseFor(policy: string | undefined, value: unknown): SpeakerPolicyCause | undefined {
  return policy === "degraded" || policy === "rejected" ? parseSpeakerPolicyCause(value) : undefined;
}
