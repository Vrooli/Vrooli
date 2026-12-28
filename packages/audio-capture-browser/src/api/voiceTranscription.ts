import type { RetainedTranscription, RetainedTranscriptionRoute } from "../transport";
import { providerTierLabel } from "./protomap";

export interface TranscriptionReply {
  repetitionSuppressed?: boolean;
  filtered?: boolean;
  text: string;
  policyDetails?: Record<string, string>;
  speakerPolicy?: string;
  providerTier?: number;
  providerId?: string;
  modelId?: string;
}

class RetainedRouteMismatch extends Error {
  constructor() {
    super("Retained transcription route could not be verified.");
  }
}

export function retainedTranscriptionOptions(route?: RetainedTranscriptionRoute) {
  if (!route) return undefined;
  return {
    headers: {
      "X-Audio-Provider-Tier": route.providerTier,
      "X-Audio-Model-ID": route.modelId,
      ...(route.providerId ? { "X-Audio-Provider-ID": route.providerId } : {}),
    },
  };
}

export function readTranscriptionReply(reply: TranscriptionReply, route?: RetainedTranscriptionRoute): RetainedTranscription {
  const tier = providerTierLabel(reply.providerTier);
  const providerTier = tier === "local" || tier === "byok" || tier === "vrooli" ? tier : undefined;
  const providerId = reply.providerId || undefined;
  const modelId = reply.modelId || undefined;
  const hasIdentity = Boolean(providerTier || providerId || modelId);
  // A strict speaker filter can return an empty result before calling any
  // speech provider. Any reported identity or transcript must match the pin.
  if (route && (hasIdentity || reply.text.trim()) && (
    providerTier !== route.providerTier || modelId !== route.modelId ||
    (route.providerId && providerId !== route.providerId)
  )) {
    throw new RetainedRouteMismatch();
  }
  // Audio Tools reports the policy rule. The Web Console relay exposes
  // only the corresponding boolean, never the complete policy details.
  const repetition = reply.repetitionSuppressed ||
    (reply.filtered && reply.policyDetails?.suppression_rule === "dominant_repetition");
  return {
    text: reply.text,
    ...(repetition && !reply.text.trim()
      ? { repetitionSuppressed: true as const } : {}),
    speakerPolicy: reply.policyDetails?.speaker_policy ?? reply.speakerPolicy,
    providerIdentity: hasIdentity ? { providerId, modelId, providerTier } : undefined,
  };
}

export async function retryTranscription<Result>(run: () => Promise<Result>, maxAttempts: number): Promise<Result> {
  let lastError: unknown;
  for (let attempt = 0; attempt < maxAttempts; attempt++) {
    try {
      return await run();
    } catch (err) {
      // Another request cannot repair a successful response with the wrong
      // route. Retrying would resend the same retained audio.
      if (err instanceof RetainedRouteMismatch) throw err;
      lastError = err;
      if (attempt < maxAttempts - 1) {
        await new Promise((resolve) => setTimeout(resolve, 500 * (attempt + 1)));
      }
    }
  }
  throw lastError;
}
