import { AnalyzeResponseSchema } from "@vrooli/proto-types/image-tools/v1/shared/reports_pb";
import { toolById } from "../api/tools.generated";
import { type Job } from "../api/jobs";
import { blobUrl, decodeApiError, fromJson, PROTO_READ_OPTIONS, toJsonValue } from "../api/client";

const operation = {
  probe: toolById.probe?.id,
  quality: toolById.quality_assessment?.id,
  duplicate: toolById.duplicate_detect?.id,
  nsfw: toolById.nsfw_classify?.id,
  ocr: toolById.ocr?.id,
  faceDetection: toolById.face_detection?.id,
};

export function hasReport(job: Job) {
  return (
    /^[a-z0-9-]+$/i.test(job.id) &&
    job.resultRef === "out/analysis-" + job.id + ".json" &&
    Object.values(operation).includes(job.operation)
  );
}

export async function readReport(job: Job, signal: AbortSignal) {
  const response = await fetch(blobUrl(job.resultRef), { signal, cache: "no-store" });
  if (!response.ok) throw await decodeApiError(response);
  try {
    const report = fromJson(AnalyzeResponseSchema, toJsonValue(await response.json()), PROTO_READ_OPTIONS);
    if (report.jobId === job.id && report.result.case && operation[report.result.case] === job.operation)
      return report.result.value;
  } catch {
    signal.throwIfAborted();
  }
  throw new Error("This report does not match the job.");
}
