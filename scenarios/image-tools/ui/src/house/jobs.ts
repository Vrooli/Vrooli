import { useInfiniteQuery, useQuery, useQueryClient, type InfiniteData } from "@tanstack/react-query";
import { jobsClient, JobState, type Job, type ListJobsResponse } from "../api/jobs";
import { toolById } from "../api/tools.generated";

export const active = (job: Job) =>
  [JobState.QUEUED, JobState.RUNNING, JobState.ADMITTING, JobState.CANCELING].includes(job.state);
export const download = (job: Job) => job.operation === "model_install" || job.operation === "adapter_install";
export const setup = (job: Job) =>
  download(job) || job.operation === "model_provision" || job.operation === "backend_ensure";
export const jobPath = (id: string) => "/activity?job=" + encodeURIComponent(id);

// Live receipts can arrive before the worker supplies any metadata.
const metadata = ({ resultMeta = {} }: Partial<Job>) => resultMeta;

export function assetName(job: Job) {
  if (job.operation === "adapter_install") return job.request?.adapters[0];
  if (job.operation === "backend_ensure") return job.request?.backend;
  return job.request?.modelId || metadata(job).model_id;
}

export function ongoingSetup(jobs: Job[], id: string) {
  return jobs.find(
    (job) => active(job) && (job.operation === "model_install" || job.operation === "model_provision") && assetName(job) === id,
  );
}

export function taskName(job: Job) {
  if (download(job)) return "Download";
  if (job.operation === "model_provision") return "Model setup";
  if (job.operation === "backend_ensure") return "Tool setup";
  const key = job.request?.operation || job.operation;
  return toolById[key]?.name ?? key.replace(/_/g, " ");
}

export function heldUntil(job: Job) {
  const time = metadata(job).start_after;
  if (!active(job) || job.state === JobState.CANCELING || !time) return;
  // Date.parse alone also accepts truncated years and numeric strings.
  if (!/^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?(?:Z|[+-]\d\d:\d\d)$/.test(time)) return "paused";
  const at = Date.parse(time);
  // The scheduler also requires an explicit resume for an unreadable time.
  if (!Number.isFinite(at)) return "paused";
  return at > Date.now() ? time : undefined;
}

export const failureKind = (job: Job) => metadata(job).failure_kind;

export function jobFailure(job: Job) {
  switch (failureKind(job)) {
    case "interrupted":
      return "Interrupted by a restart";
    case "invalid_input":
      return "Check the input";
    case "capacity":
      return "Not enough memory";
    case "safety_unavailable":
      return "Safety check unavailable";
    case "refused":
      switch (metadata(job).refusal_reason) {
        case "backend_unavailable":
          return "Setup needed";
        case "spending":
          return "Spending limit";
        case "spending_unavailable":
          return "Spending could not be verified";
        case "consent":
          return "Permission needed";
        case "cooldown":
          return "Online work paused";
        default:
          return "This action is restricted";
      }
    default:
      return download(job) ? "Download failed" : setup(job) ? "Setup failed" : "Job failed";
  }
}

export const outcomeUnavailable = (job: Job) => metadata(job).outcome_unavailable === "true";

export function jobStatus(job: Job) {
  if (outcomeUnavailable(job)) return "Final status unavailable";
  const hold = heldUntil(job);
  if (hold && job.state !== JobState.QUEUED) return "Pausing…";
  if (hold === "paused") return "Paused";
  if (hold) return "Scheduled";
  switch (job.state) {
    case JobState.CANCELING:
      return "Canceling…";
    case JobState.CANCELED:
      return "Canceled";
    case JobState.FAILED:
      return jobFailure(job);
    case JobState.SUCCEEDED:
      return "Done";
    case JobState.ADMITTING:
      return metadata(job).capacity_wait === "true" ? "Waiting for capacity" : "Preparing";
    case JobState.RUNNING:
      return download(job) ? "Downloading" : "Running";
    case JobState.QUEUED:
      if (metadata(job).capacity_retries) return "Waiting for memory to try again";
      if (metadata(job).capacity_wait === "true") return "Waiting for capacity";
      return "Waiting its turn";
    default:
      return "Checking status…";
  }
}

export const activityKey = ["jobs", "activity"] as const;
export type Activity = InfiniteData<ListJobsResponse, string>;

// A single query serves the shell, Activity, Toolkit and This computer. Only
// the first page contains live work. Older pages are immutable except for
// ratings. Reuse them while the cursor still matches, even on refocus.
export function useJobs(enabled = true) {
  const client = useQueryClient();
  const query = useInfiniteQuery({
    queryKey: activityKey,
    enabled,
    initialPageParam: "",
    queryFn: async ({ pageParam, signal }) => {
      if (pageParam) {
        const cache = client.getQueryData<Activity>(activityKey);
        const cached = cache?.pages[cache.pageParams.indexOf(pageParam)];
        if (cached) return cached;
      }
      return jobsClient.listJobs({ limit: pageParam ? 50 : 20, cursor: pageParam, activity: true }, { signal });
    },
    getNextPageParam: (p) => p.nextCursor || undefined,
    staleTime: 1_000,
    refetchInterval: (q) => {
      if (q.state.error) return 15_000;
      const live = q.state.data?.pages[0]?.jobs.some(
        (job) => active(job) && (job.state !== JobState.QUEUED || !heldUntil(job)),
      );
      return live ? 2_000 : 20_000;
    },
    retry: false,
  });
  return { ...query, jobs: query.data?.pages.flatMap((page) => page.jobs) ?? [] };
}

// A handoff may name a job outside loaded history. Use the shared live
// snapshot when possible, with one targeted read for a missing id.
export function useJob(id?: string) {
  const activity = useJobs(!!id);
  const found = activity.jobs.find((job) => job.id === id);
  const direct = useQuery<Job>({
    queryKey: ["jobs", "detail", id],
    enabled: !!id && !found && !activity.isLoading,
    // A long download can roll off the first page before it finishes.
    refetchInterval: (q) => q.state.data && active(q.state.data) ? 2_000 : false,
    queryFn: async ({ signal }) => {
      const { job } = await jobsClient.getJob({ id }, { signal });
      if (!job || job.id !== id) throw new Error("This job is no longer available.");
      return job;
    },
    retry: false,
  });
  if (found) return { data: found, error: activity.error, isLoading: false, refetch: activity.refetch };
  return {
    data: direct.data,
    error: direct.error,
    isLoading: activity.isLoading || direct.isLoading,
    refetch: direct.refetch,
  };
}
