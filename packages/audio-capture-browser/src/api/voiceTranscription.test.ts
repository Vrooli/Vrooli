import { describe, expect, it, vi } from "vitest";
import { createRelayTranscription } from "./relayVoiceApi";
import { parseSpeakerPolicyCause, readTranscriptionReply } from "../index";

describe("speaker policy metadata", () => {
  it.each(["insufficient_speech", "verification_unavailable", "speaker_mismatch", "separation_unavailable"])(
    "recognizes %s from policy details and a same-origin relay", cause => {
      expect(parseSpeakerPolicyCause(cause)).toBe(cause);
      const details = { speaker_policy: "degraded", speaker_policy_cause: cause };
      expect(readTranscriptionReply({ text: "Review", policyDetails: details })).toMatchObject({
        speakerPolicy: "degraded", speakerPolicyCause: cause,
      });
      expect(readTranscriptionReply({ text: "", speakerPolicy: "rejected", speakerPolicyCause: cause }))
        .toMatchObject({ speakerPolicy: "rejected", speakerPolicyCause: cause });
    },
  );

  it.each(["", " speaker_mismatch", "speaker_mismatch\n", "backend details", null, undefined, 0, ["speaker_mismatch"]].map(value => ({ value })))(
    "discards unknown or malformed causes $value", ({ value }) => {
      expect(parseSpeakerPolicyCause(value)).toBeUndefined();
      expect(readTranscriptionReply({
        text: "Review", policyDetails: { speaker_policy: "degraded", speaker_policy_cause: value as string },
      }).speakerPolicyCause).toBeUndefined();
    },
  );

  it.each(["applied", "future", undefined])("does not attach a cause to an unrelated verdict %j", speakerPolicy => {
    const result = readTranscriptionReply({ text: "Words", speakerPolicy, speakerPolicyCause: "speaker_mismatch" });
    expect(result.speakerPolicy).toBe(speakerPolicy);
    expect(result.speakerPolicyCause).toBeUndefined();
  });
});

describe("text-only voice relay", () => {
  const clip = { type: "audio/wav", arrayBuffer: async () => new ArrayBuffer(8) } as Blob;

  it.each(["degraded", "rejected", "unknown"])("withholds %s words once per request, even on retry", async speakerPolicy => {
    const transcribe = vi.fn(async () => ({ text: "Private words", speakerPolicy }));
    const api = createRelayTranscription({ transcribe });
    await expect(api.transcribeAudio(clip)).rejects.toThrow(/speaker/i);
    await expect(api.transcribeAudioWithRetry(clip, 3)).rejects.toThrow(/speaker/i);
    expect(transcribe).toHaveBeenCalledTimes(2);
    await expect(api.transcribeAudioWithRetryDetailed(clip)).resolves.toMatchObject({ speakerPolicy, text: "Private words" });
  });

  it.each(["", "applied"])("allows direct delivery with policy %j", async speakerPolicy => {
    const api = createRelayTranscription({ transcribe: async () => ({ text: "Hello", speakerPolicy }) });
    await expect(api.transcribeAudio(clip)).resolves.toBe("Hello");
  });
});
