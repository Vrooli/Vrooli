import { Code, ConnectError, createClient } from "@connectrpc/connect";
import {
  JobLane,
  JobQueue,
  JobsService,
  JobState,
  type Job,
  type JobRating,
  type ListJobsResponse,
  type CancelJobResponse,
  type ProgressEvent,
} from "@vrooli/proto-types/image-tools/v1/jobs/jobs_pb";

import { transport } from "./client";

export const jobsClient = createClient(JobsService, transport);

export { JobLane, JobQueue, JobState };
export type { Job, JobRating, ListJobsResponse, CancelJobResponse, ProgressEvent };

/** Highest rating an operator can give; the lowest is 1. Mirrors the API contract. */
export const MAX_RATING = 5;

/** The longest note the API accepts. */
export const MAX_RATING_NOTE = 1000;

/**
 * Who the UI records as the rater. The API trusts the local caller, so this is
 * a label for the record (the CLI sends the agent or user name instead).
 */
export const RATING_ACTOR = "operator";

/** rateJob stores (or replaces) the operator's rating of a succeeded job. */
export async function rateJob(jobId: string, score: number, note: string): Promise<JobRating | undefined> {
  const resp = await jobsClient.rateJob({ jobId, score, note: note.trim(), actor: RATING_ACTOR });
  return resp.rating;
}

/** clearJobRating removes a job's rating. */
export async function clearJobRating(jobId: string): Promise<void> {
  await jobsClient.clearJobRating({ jobId });
}

const terminal = (state: JobState) =>
  state === JobState.SUCCEEDED || state === JobState.FAILED || state === JobState.CANCELED;

function canRecover(error: unknown) {
  return (
    (error instanceof TypeError && /network|fetch|stream|load failed/i.test(error.message)) ||
    (error instanceof ConnectError &&
      [Code.Unavailable, Code.Unknown, Code.DeadlineExceeded, Code.Unimplemented, Code.DataLoss].includes(error.code))
  );
}

/** Observe a submitted job. A lost stream reattaches to the same id once.
 * Neither leaving the view nor recovering the connection mutates the work. */
export async function followJob(
  id: string,
  signal: AbortSignal,
  onProgress?: (event: ProgressEvent) => void,
): Promise<Job> {
  signal.throwIfAborted();
  const request = { id };
  let finished = false;
  try {
    for await (const event of jobsClient.watchJob(request, { signal })) {
      signal.throwIfAborted();
      if (event.jobId !== id) throw new Error("The job update did not match this request.");
      onProgress?.(event);
      if (terminal(event.state)) {
        finished = true;
        break;
      }
    }
    signal.throwIfAborted();
    if (finished) {
      const { job } = await jobsClient.getJob(request, { signal });
      signal.throwIfAborted();
      if (job?.id === id && terminal(job.state)) return job;
    }
  } catch (error) {
    signal.throwIfAborted();
    if (!canRecover(error)) throw error;
  }
  // Never poll GetJob or resubmit after a truncated stream.
  const { job } = await jobsClient.waitJob(request, { signal });
  signal.throwIfAborted();
  if (job?.id !== id || !terminal(job.state)) throw new Error("The wait ended early. Check Activity for this job.");
  return job;
}
