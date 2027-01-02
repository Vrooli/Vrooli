import { transcribeAudioDetailed } from "../../audio-integration/api/voice";
import { resolveModel } from "../../services/models";

export interface ReplayHints {
  language?: string;
  initialPrompt?: string;
}

/** The local-only batch route shared by quiet review and explicit Lab replay.
 * Both inputs and returned provider identity are pinned by the voice adapter. */
export async function localReplay(recording: () => Blob | Promise<Blob>, signal: AbortSignal, { language = "en", initialPrompt }: ReplayHints = {}) {
  const result = await resolveModel({
    capability: "stt", language, engineId: "whisper-local", requireLocalBatch: true,
  }, signal);
  signal.throwIfAborted();
  const model = result.ok && result.data.model;
  if (!model || model.readiness !== "available" || !model.id.trim() ||
      !model.engineIds.includes("whisper-local") || !model.providerIds.includes("whisper-stt")) {
    throw new Error("Local transcription unavailable");
  }
  const audio = await recording();
  signal.throwIfAborted();
  const reply = await transcribeAudioDetailed(audio, language, {
    providerTier: "local", providerId: "whisper-stt", modelId: model.id, initialPrompt,
  }, signal);
  signal.throwIfAborted();
  const policy = reply.speakerPolicy;
  if (policy === "rejected") return { rejected: true, cause: reply.speakerPolicyCause } as const;
  if (!reply.text.trim() || (policy && policy !== "applied" && policy !== "degraded")) {
    throw new Error("No usable local result");
  }
  return { rejected: false, model: model.id, text: reply.text.trim(), unverified: policy === "degraded", cause: reply.speakerPolicyCause } as const;
}
