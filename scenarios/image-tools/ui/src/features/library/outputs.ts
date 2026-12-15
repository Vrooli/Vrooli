import { timestampDate } from "@bufbuild/protobuf/wkt";

import { JobState, type Job } from "../../api/jobs";
import { isSensitiveRef } from "../../lib/sensitiveMedia";
import { CAPABILITIES } from "../workspace/capabilityCatalog.generated";

/**
 * An image-library output — a succeeded image job that produced a result blob. Derived from
 * `JobsService.ListJobs` (no separate outputs backend, per the Stage-4 contract
 * decision); the result image is fetched via the blob-serve edge.
 */
export interface OutputItem {
  jobId: string;
  operation: string;
  resultRef: string;
  createdAtMs: number;
  /** The server flagged this output sensitive: show it blurred behind a tap-to-reveal. */
  sensitive: boolean;
}

/** Number of successful result jobs not declared as image outputs, including unknown operations. */
export function excludedResultCount(jobs: readonly Job[]): number {
  return jobs.filter((job) =>
    job.state === JobState.SUCCEEDED &&
    job.resultRef !== "" &&
    CAPABILITIES[job.operation]?.outputKind !== "image",
  ).length;
}

/** Succeeded jobs whose declared operation output is an image, newest first. */
export function imageOutputs(jobs: readonly Job[]): OutputItem[] {
  return jobs
    .filter((job) => job.state === JobState.SUCCEEDED && job.resultRef !== "" && CAPABILITIES[job.operation]?.outputKind === "image")
    .map((job) => ({
      jobId: job.id,
      operation: job.operation,
      resultRef: job.resultRef,
      createdAtMs: job.createdAt ? timestampDate(job.createdAt).getTime() : 0,
      sensitive: isSensitiveRef(job, job.resultRef),
    }))
    .sort((a, b) => b.createdAtMs - a.createdAtMs);
}
