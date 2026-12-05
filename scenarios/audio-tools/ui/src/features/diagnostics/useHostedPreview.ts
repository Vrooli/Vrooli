import { useEffect, useRef, useState } from "react";
import type { GetOptionsResponse, HostedSpeechFeature } from "@vrooli/proto-types/audio-tools/v1/hosted/hosted_pb";
import type { ApiError } from "../../api/client";
import { cancelHostedSpeech, getHostedSpeechOptions, HostedBatchPendingError } from "../../services/hostedSpeech";
import { usePreviewRequest } from "./usePreviewRequest";

const terminalErrors = new Set([
  "failed_precondition", "invalid_argument", "permission_denied", "resource_exhausted", "unauthenticated", "unimplemented",
]);

export function useHostedPreview(
  feature: HostedSpeechFeature,
  setError: (error: ApiError | null) => void,
  releasePreview?: () => void,
) {
  const request = usePreviewRequest(releasePreview);
  const cancellation = usePreviewRequest();
  const [options, setOptions] = useState<GetOptionsResponse>();
  const [pending, setPending] = useState(false);
  const [stillProcessing, setStillProcessing] = useState(false);
  const pendingId = useRef<string | null>(null);

  useEffect(() => {
    if (typeof crypto.randomUUID !== "function") return;
    const controller = new AbortController();
    void getHostedSpeechOptions(controller.signal).then((result) => {
      if (!controller.signal.aborted && result.ok) setOptions(result.data);
    });
    return () => controller.abort();
  }, []);

  function clearPending() {
    pendingId.current = null;
    setPending(false);
    setStillProcessing(false);
  }

  function start(hosted: boolean) {
    if (cancellation.busy) return;
    const signal = request.start();
    if (!signal) return;
    const operationId = hosted ? pendingId.current ?? crypto.randomUUID() : undefined;
    if (operationId) {
      pendingId.current = operationId;
      setPending(true);
    }
    return { signal, operationId };
  }

  function finish(signal: AbortSignal, error?: ApiError) {
    if (!request.finish(signal)) return false;
    if (pendingId.current && error instanceof HostedBatchPendingError) {
      setStillProcessing(true);
      return false;
    }
    if (pendingId.current && (!error || terminalErrors.has(error.code))) clearPending();
    else setStillProcessing(false);
    return true;
  }

  async function cancel() {
    const operationId = pendingId.current;
    if (!operationId) {
      request.cancel();
      return;
    }
    const signal = cancellation.start();
    if (!signal) return;
    setError(null);
    const result = await cancelHostedSpeech(feature, operationId, signal);
    if (!cancellation.finish(signal) || pendingId.current !== operationId) return;
    if (!result.ok) {
      setError(result.error);
      return;
    }
    clearPending();
    request.cancel();
    setError(null);
  }

  return { options, pending, stillProcessing, busy: request.busy, canceling: cancellation.busy, start, finish, cancel };
}
