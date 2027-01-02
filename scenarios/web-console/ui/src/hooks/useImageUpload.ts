import { useCallback, useState } from "react";
import { uploadFile } from "../api/uploads";
import type { GateResult, InputIntent } from "../components/terminal/inputGate";
import { errorReference, logActionFailure } from "../lib/errors";

interface UseImageUploadResult {
  uploadAndInject: (file: File | Blob) => Promise<void>;
  uploading: boolean;
  error: string | null;
}

export function useImageUpload(
  sessionId: string,
  submitInput: (data: string, intent: Exclude<InputIntent, "control">) => GateResult,
): UseImageUploadResult {
  const [uploading, setUploading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const uploadAndInject = useCallback(
    async (file: File | Blob) => {
      setUploading(true);
      setError(null);
      try {
        const path = await uploadFile(sessionId, file);
        submitInput(path + "\n", "bulk_text");
      } catch (err) {
        const info = logActionFailure("sessions.attachment.upload", err, { session_id: sessionId });
        setError([info.message, info.recovery, errorReference(info)].filter(Boolean).join(" · "));
      } finally {
        setUploading(false);
      }
    },
    [sessionId, submitInput],
  );

  return { uploadAndInject, uploading, error };
}
