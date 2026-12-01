import { useState } from "react";
import { Loader2, Upload } from "lucide-react";
import { Button } from "../../../components/ui/button";
import { Input } from "@vrooli/react-component-library/Input/1.3.6";
import { ApiErrorState } from "../../../components/composites/ApiErrorState";
import { transcribe, type ProviderTrace, type TranscribeResult } from "../../../services/diagnostics";
import type { ApiError } from "../../../api/client";
import { useTranslation } from "../../../i18n";
import { strings } from "../../../consts/strings";
import { TranscriptResult } from "./TranscriptResult";
import { RecordingJobs } from "./RecordingJobs";
import { INLINE_RECORDING_MAX_BYTES } from "../../../services/recordingUploads";

interface Props {
  onTrace: (t: ProviderTrace) => void;
}

// FileTry uploads a saved recording through the batch STT service.
export function FileTry({ onTrace }: Props) {
  const { t } = useTranslation();
  const [file, setFile] = useState<File | null>(null);
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<TranscribeResult | null>(null);
  const [error, setError] = useState<ApiError | null>(null);
  const needsStagedUpload = !!file && file.size > INLINE_RECORDING_MAX_BYTES;
  const baseName = file?.name.replace(/\.[^.]+$/u, "") || "transcript";

  const run = async () => {
    if (!file) return;
    setBusy(true);
    setError(null);
    setResult(null);
    const r = await transcribe(file);
    setBusy(false);
    if (!r.ok) {
      setError(r.error);
      return;
    }
    setResult(r.data);
    onTrace(r.data.trace);
  };

  return (
    <div className="flex flex-col gap-3">
      <Input
        type="file"
        accept="audio/*"
        disabled={busy}
        onChange={(e) => {
          setFile(e.currentTarget.files?.[0] ?? null);
          setError(null);
          setResult(null);
        }}
        aria-label={t(strings.diagnostics.audioFileLabel)}
      />
      <div>
        <Button onClick={() => void run()} disabled={!file || busy || needsStagedUpload}>
          {busy ? (
            <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" />
          ) : (
            <Upload className="h-4 w-4" aria-hidden="true" />
          )}
          {t(strings.diagnostics.transcribeAction)}
        </Button>
      </div>
      {error ? <ApiErrorState error={error} /> : null}
      {result && (result.text || result.speakerExtraction) ? (
        <TranscriptResult result={result} baseName={baseName} />
      ) : null}
      <RecordingJobs file={file} disabled={busy} onTrace={onTrace} />
    </div>
  );
}
