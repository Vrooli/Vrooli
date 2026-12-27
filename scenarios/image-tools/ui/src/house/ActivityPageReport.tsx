import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Eye } from "lucide-react";
import { isMessage } from "@bufbuild/protobuf";
import {
  type AnalyzeResponse,
  OCRResultSchema,
  ProbeResultSchema,
  QualityResultSchema,
  NSFWResultSchema,
  FaceDetectionResultSchema,
  DuplicateResultSchema,
} from "@vrooli/proto-types/image-tools/v1/shared/reports_pb";
import { type Job } from "../api/jobs";
import { readReport } from "./ActivityPageReports";
import { useWords } from "../app/words";
import { formatNumber } from "../i18n/format";
import { bytes } from "./data";
import { InlineError } from "./fields";

// The report can contain the full text of a private image. Read it only
// on request and drop the query when the detail view closes.
export function JobReport({ job }: { job: Job }) {
  const w = useWords();
  const [show, reveal] = useState(false);
  const query = useQuery({
    queryKey: ["job-report", job.id, job.resultRef],
    enabled: show,
    retry: false,
    gcTime: 0,
    staleTime: Infinity,
    queryFn: ({ signal }) => readReport(job, signal),
  });
  if (!show)
    return (
      <button type="button" className="line" onClick={() => reveal(true)}>
        <Eye size={18} />
        {w("Show report")}
      </button>
    );
  if (query.error) return <InlineError error={query.error} retry={() => void query.refetch()} />;
  if (!query.data) return <p role="status">{w("Loading…")}</p>;
  return <Report result={query.data} />;
}

function Report({ result }: { result: AnalyzeResponse["result"]["value"] }) {
  const w = useWords();
  const percent = (n: number) => formatNumber(n, { style: "percent", maximumFractionDigits: 1 });

  if (isMessage(result, OCRResultSchema))
    return (
      <pre className="ht-code" dir="auto">
        {result.fullText || w("No text found")}
      </pre>
    );
  if (isMessage(result, FaceDetectionResultSchema))
    return (
      <p>
        {w("Faces")} · {formatNumber(result.faces.length)}
      </p>
    );
  if (isMessage(result, NSFWResultSchema))
    return (
      <p>
        {w("Safety check")} · {result.label} · {percent(result.score)}
      </p>
    );
  if (isMessage(result, QualityResultSchema)) {
    const { overallScore, sharpness, contrast, exposure } = result;
    return (
      <div className="work-report">
        <b>
          {w("Quality estimate")} · {percent(overallScore)}
        </b>
        <p>
          {w("Sharpness")} · {formatNumber(sharpness, { maximumFractionDigits: 1 })}
        </p>
        <p>
          {w("Contrast")} · {formatNumber(contrast, { maximumFractionDigits: 1 })}
        </p>
        <p>
          {w("Exposure")} · {w(exposure)}
        </p>
      </div>
    );
  }
  if (isMessage(result, DuplicateResultSchema))
    return (
      <pre className="ht-code" dir="ltr">
        {w("pHash")} · {result.phashHex}
        {"\n"}
        {w("aHash")} · {result.ahashHex}
      </pre>
    );
  if (isMessage(result, ProbeResultSchema)) {
    const { width, height, format, sizeBytes, dominantColors } = result;
    return (
      <div className="work-report">
        <b>
          <bdi dir="ltr">
            {width} × {height} · {format.toUpperCase()} · {bytes(Number(sizeBytes))}
          </bdi>
        </b>
        {dominantColors.map(
          (c, i) =>
            /^#[0-9a-f]{6}$/i.test(c.hex) && (
              <div key={i}>
                <i style={{ backgroundColor: c.hex }} />
                <bdi dir="ltr">{c.hex}</bdi> · {percent(c.fraction)}
              </div>
            ),
        )}
      </div>
    );
  }
  return null;
}
