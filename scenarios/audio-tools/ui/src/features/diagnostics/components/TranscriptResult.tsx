import { Download } from "lucide-react";
import { useMemo } from "react";
import { Button } from "../../../components/ui/button";
import type { TranscribeResult } from "../../../services/diagnostics";
import { useTranslation } from "../../../i18n";
import { strings } from "../../../consts/strings";
import { transcriptWebVtt } from "../captions";

const speakerExtractionCopy = {
  rejected: strings.diagnostics.speakerExtractionRejected,
  separated: strings.diagnostics.speakerExtractionSeparated,
  original: strings.diagnostics.speakerExtractionOriginal,
  mixed: strings.diagnostics.speakerExtractionMixed,
  incomplete: strings.diagnostics.speakerExtractionIncomplete,
};

function downloadText(text: string, mime: string, filename: string) {
  const url = URL.createObjectURL(new Blob([text], { type: mime }));
  const link = document.createElement("a");
  link.href = url;
  link.download = filename;
  link.click();
  window.setTimeout(() => URL.revokeObjectURL(url), 0);
}

export function TranscriptResult({ result, baseName, partial = false }: {
  result: TranscribeResult;
  baseName: string;
  partial?: boolean;
}) {
  const { t } = useTranslation();
  const { text, wordTimestamps, durationSeconds, speakerAttributionUnavailable, speakerExtraction } = result;
  const speakerStatus = speakerExtraction && t(speakerExtractionCopy[speakerExtraction]);
  const captions = useMemo(() => speakerExtraction === "rejected" ? null :
    transcriptWebVtt(text, wordTimestamps ?? [], durationSeconds ?? 0, speakerAttributionUnavailable),
  [text, wordTimestamps, durationSeconds, speakerAttributionUnavailable, speakerExtraction]);
  if (!result.text || result.speakerExtraction === "rejected") {
    return speakerStatus ? (
      <p role="status" className="rounded-control border border-app-border bg-app-surface-muted p-3 text-sm">
        {speakerStatus}
      </p>
    ) : null;
  }
  return (
    <div className="rounded-control border border-app-border bg-app-surface-muted p-3 text-sm">
      <p className="mb-1 text-xs uppercase tracking-wide text-app-muted-foreground">
        {t(partial ? strings.diagnostics.recordingJobs.partialResult : strings.diagnostics.resultLabel)}
      </p>
      <p className="whitespace-pre-wrap font-mono text-sm">{result.text}</p>
      {speakerStatus && (
        <p role="status" className="mt-2 text-xs text-app-muted-foreground">
          {speakerStatus}
        </p>
      )}
      {result.speakerAttributionUnavailable && (
        <p className="mt-2 text-xs text-app-muted-foreground">
          {t(strings.diagnostics.recordingJobs.speakerAttributionUnavailable)}
        </p>
      )}
      <div className="mt-3 flex flex-wrap gap-2">
        <Button type="button" size="sm" variant="outline" onClick={() => downloadText(result.text, "text/plain;charset=utf-8", baseName + ".txt")}>
          <Download className="h-4 w-4" aria-hidden="true" />
          {t(partial ? strings.diagnostics.recordingJobs.downloadPartialTranscript : strings.diagnostics.downloadTranscript)}
        </Button>
        {captions && (
          <Button type="button" size="sm" variant="outline" onClick={() => downloadText(captions, "text/vtt;charset=utf-8", baseName + ".vtt")}>
            <Download className="h-4 w-4" aria-hidden="true" />
            {t(partial ? strings.diagnostics.recordingJobs.downloadPartialCaptions : strings.diagnostics.downloadCaptions)}
          </Button>
        )}
      </div>
      {!captions && <p className="mt-2 text-xs text-app-muted-foreground">{t(strings.diagnostics.captionTimingUnavailable)}</p>}
    </div>
  );
}
