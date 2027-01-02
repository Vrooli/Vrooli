import { create } from "@bufbuild/protobuf";
import { Code, ConnectError, createClient } from "@connectrpc/connect";
import {
  HostedSpeechFeature, HostedSpeechService, type GetOptionsResponse,
} from "@vrooli/proto-types/audio-tools/v1/hosted/hosted_pb";
import { ErrorEnvelopeSchema } from "@vrooli/proto-types/audio-tools/v1/errors/errors_pb";
import { ApiError, transport } from "../api/client";
import { tryCall, type Result } from "./result";
import { normalizeConnectError } from "./settings";

const client = createClient(HostedSpeechService, transport);

export class HostedBatchPendingError extends ApiError {
  constructor(message: string) {
    super(create(ErrorEnvelopeSchema, { code: "unavailable", message }), 503);
  }
}

export function normalizeHostedSpeechError(error: unknown, operationId?: string): ApiError {
  if (operationId && error instanceof ConnectError && error.code === Code.Unavailable &&
    error.metadata.get("X-Vrooli-Batch-State") === "pending") {
    return new HostedBatchPendingError(error.rawMessage);
  }
  return normalizeConnectError(error);
}

export function hostedSpeechHeaders(operationId: string) {
  return {
    "X-Audio-Processing-Destination": "vrooli",
    "X-Audio-Operation-ID": operationId,
  };
}

export async function getHostedSpeechOptions(signal: AbortSignal): Promise<Result<GetOptionsResponse>> {
  return tryCall(async () => {
    try {
      return await client.getOptions({}, { signal });
    } catch (error) {
      throw normalizeConnectError(error);
    }
  });
}

export async function cancelHostedSpeech(
  feature: HostedSpeechFeature,
  operationId: string,
  signal: AbortSignal,
): Promise<Result<void>> {
  return tryCall(async () => {
    try {
      await client.cancelBatch({ operationId, feature }, { signal });
    } catch (error) {
      throw normalizeConnectError(error);
    }
  });
}
