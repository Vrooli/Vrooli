import { useState } from "react";
import { Loader2, Upload } from "lucide-react";
import { HostedSpeechFeature } from "@vrooli/proto-types/audio-tools/v1/hosted/hosted_pb";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Select } from "@vrooli/react-component-library/Select/2";
import { Input } from "@vrooli/react-component-library/Input/1";
import { ApiErrorState } from "../../../components/composites/ApiErrorState";
import { transcribe, type ProviderTrace, type TranscribeResult } from "../../../services/diagnostics";
import type { ApiError } from "../../../api/client";
import { useTranslation } from "../../../i18n";
import { strings } from "../../../consts/strings";
import { useHostedPreview } from "../useHostedPreview";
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
  const [hosted, setHosted] = useState(false);
  const [denoiseEnabled, setDenoiseEnabled] = useState(false);
  const [result, setResult] = useState<TranscribeResult | null>(null);
  const [error, setError] = useState<ApiError | null>(null);
  const { options, pending, stillProcessing, busy, canceling, cancel, start, finish } =
    useHostedPreview(HostedSpeechFeature.TRANSCRIPTION, setError);
  const needsStagedUpload = !!file && file.size > INLINE_RECORDING_MAX_BYTES;
  const baseName = file?.name.replace(/\.[^.]+$/u, "") || "transcript";

  const run = async () => {
    if (!file || needsStagedUpload) return;
    const attempt = start(hosted);
    if (!attempt) return;
    const { signal, operationId } = attempt;
    setError(null);
    setResult(null);
    const r = operationId
      ? denoiseEnabled
        ? await transcribe(file, signal, operationId, true)
        : await transcribe(file, signal, operationId)
      : denoiseEnabled
        ? await transcribe(file, signal, undefined, true)
        : await transcribe(file, signal);
    if (!finish(signal, r.ok ? undefined : r.error)) return;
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
        disabled={busy || pending}
        onChange={(e) => {
          setFile(e.currentTarget.files?.[0] ?? null);
          setError(null);
          setResult(null);
        }}
        aria-label={t(strings.diagnostics.audioFileLabel)}
      />
      <div className="flex flex-wrap items-end gap-3">
        {options?.transcriptionAvailable ? (
          <label htmlFor="file-transcribe-destination" className="flex flex-col gap-1 text-xs text-app-muted-foreground">
            {t(strings.diagnostics.fileProcessingDestination)}
            <Select
              id="file-transcribe-destination"
              options={[
                { value: "standard", label: t(strings.diagnostics.processingStandard) },
                { value: "hosted", label: t(strings.diagnostics.processingHosted) },
              ]}
              value={hosted ? "hosted" : "standard"}
              disabled={busy || pending}
              onChange={(event) => {
                setHosted(event.currentTarget.value === "hosted");
                if (event.currentTarget.value === "hosted") setDenoiseEnabled(false);
                setError(null);
                setResult(null);
              }}
            />
          </label>
        ) : null}
        {!hosted ? (
          <label className="inline-flex items-center gap-2 text-xs text-app-muted-foreground">
            <input type="checkbox" checked={denoiseEnabled} disabled={busy || pending || !file}
              onChange={(event) => setDenoiseEnabled(event.currentTarget.checked)} />
            {t(strings.diagnostics.recordingJobs.enableDenoise)}
          </label>
        ) : null}
        {!hosted || !busy ? (
          <Button onClick={busy ? () => void cancel() : () => void run()}
            disabled={((!file || needsStagedUpload) && !busy) || canceling}>
            {busy ? (
              <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" />
            ) : (
              <Upload className="h-4 w-4" aria-hidden="true" />
            )}
            {t(busy ? strings.diagnostics.fileTranscribeCancel : pending
              ? strings.diagnostics.fileHostedRetry : strings.diagnostics.transcribeAction)}
          </Button>
        ) : null}
        {pending ? (
          <Button variant="secondary" onClick={() => void cancel()} disabled={canceling}>
            {canceling ? <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" /> : null}
            {t(canceling ? strings.diagnostics.fileHostedCanceling : strings.diagnostics.fileHostedCancel)}
          </Button>
        ) : null}
      </div>
      {hosted ? <p className="text-xs text-app-muted-foreground">{t(strings.diagnostics.fileHostedTerms)}</p> : null}
      {hosted && needsStagedUpload ? <p role="alert" className="text-sm text-app-muted-foreground">{t(strings.diagnostics.fileHostedTooLarge)}</p> : null}
      <p role="status" className={stillProcessing ? "text-sm text-app-muted-foreground" : "sr-only"}>
        {stillProcessing ? t(strings.diagnostics.hostedStillProcessing) : ""}
      </p>
      {error ? <ApiErrorState error={error} /> : null}
      {result && (result.text || result.speakerExtraction) ? (
        <TranscriptResult result={result} baseName={baseName} />
      ) : null}
      {hosted && result && !result.text && result.speakerExtraction !== "rejected" ? (
        <p role="status" className="text-sm text-app-muted-foreground">{t(strings.diagnostics.recordingJobs.noSpeech)}</p>
      ) : null}
      <RecordingJobs file={file} disabled={busy || hosted} onTrace={onTrace} />
    </div>
  );
}
