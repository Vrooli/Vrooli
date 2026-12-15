import { Download } from "lucide-react";
import { useMemo } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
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
const recordingCopy = strings.diagnostics.recordingJobs;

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
  const { text, wordTimestamps, durationSeconds, diarizationTurns, speakerAttributionUnavailable, speakerAttributionPartial, speakerAttributionAvailable, wordTimingPartial, speakerExtraction } = result;
  const labeledText = useMemo(() => {
    if (!speakerAttributionAvailable || !wordTimestamps?.length) return text;
    const expected = text.normalize("NFKC").toLowerCase().replace(/[^\p{L}\p{M}\p{N}]+/gu, "");
    const actual = wordTimestamps.map(({ word }) => word).join("").normalize("NFKC").toLowerCase().replace(/[^\p{L}\p{M}\p{N}]+/gu, "");
    if (!expected || actual !== expected) return text;
    let previous: string | undefined;
    let output = "";
    for (const word of wordTimestamps) {
      const speakerChanged = word.speakerId !== previous;
      if (speakerChanged) {
        if (output) output += "\n";
        const speaker = /^speaker_(\d+)$/u.exec(word.speakerId)?.[1];
        output += `${speaker ? `Speaker ${speaker}` : "Speaker unclear"}: `;
        previous = word.speakerId;
      }
      output += speakerChanged ? word.word.replace(/^\s+/u, "") : word.word;
    }
    return output;
  }, [speakerAttributionAvailable, text, wordTimestamps]);
  const speakerStatus = speakerExtraction && t(speakerExtractionCopy[speakerExtraction]);
  const captions = useMemo(() => speakerExtraction === "rejected" || wordTimingPartial ? null :
    transcriptWebVtt(text, wordTimestamps ?? [], durationSeconds ?? 0, speakerAttributionUnavailable, speakerAttributionAvailable, speakerAttributionPartial),
  [text, wordTimestamps, durationSeconds, speakerAttributionUnavailable, speakerAttributionAvailable, speakerAttributionPartial, speakerExtraction]);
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
      <p className="whitespace-pre-wrap font-mono text-sm">{labeledText}</p>
      {speakerAttributionAvailable && diarizationTurns && diarizationTurns.length > 0 && (
        <div className="mt-2 border-t border-app-border pt-2">
          <p className="mb-1 text-xs font-semibold">{t(recordingCopy.speakerTurns)}</p>
          <ul className="space-y-0.5 text-xs text-app-muted-foreground">
            {diarizationTurns.map((turn, index) => {
              const speaker = /^speaker_(\d+)$/u.exec(turn.speakerId)?.[1];
              return <li key={`${turn.speakerId}-${turn.startSeconds}-${index}`}>
                {t(recordingCopy.speakerTurn, {
                  speaker: speaker ? t(recordingCopy.speakerNamed, { number: speaker }) : t(recordingCopy.speakerUnclear),
                  start: turn.startSeconds.toFixed(2), end: turn.endSeconds.toFixed(2),
                })}
              </li>;
            })}
          </ul>
        </div>
      )}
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
      {speakerAttributionPartial && (
        <p role="status" className="mt-2 text-xs text-app-muted-foreground">
          {t(strings.diagnostics.recordingJobs.speakerAttributionPartial)}
        </p>
      )}
      <div className="mt-3 flex flex-wrap gap-2">
        <Button type="button" size="sm" variant="secondary" onClick={() => downloadText(result.text, "text/plain;charset=utf-8", baseName + ".txt")}>
          <Download className="h-4 w-4" aria-hidden="true" />
          {t(partial ? strings.diagnostics.recordingJobs.downloadPartialTranscript : strings.diagnostics.downloadTranscript)}
        </Button>
        {captions && (
          <Button type="button" size="sm" variant="secondary" onClick={() => downloadText(captions, "text/vtt;charset=utf-8", baseName + ".vtt")}>
            <Download className="h-4 w-4" aria-hidden="true" />
            {t(partial ? strings.diagnostics.recordingJobs.downloadPartialCaptions : strings.diagnostics.downloadCaptions)}
          </Button>
        )}
      </div>
      {!captions && <p className="mt-2 text-xs text-app-muted-foreground">{t(wordTimingPartial ? strings.diagnostics.captionTimingPartial : strings.diagnostics.captionTimingUnavailable)}</p>}
    </div>
  );
}
