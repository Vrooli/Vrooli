import { useInfiniteQuery } from "@tanstack/react-query";
import { jobsClient, JobState, type Job } from "../api/jobs";
import { toolById } from "../api/tools.generated";

export const active = (job: Job) =>
  [JobState.QUEUED, JobState.RUNNING, JobState.ADMITTING, JobState.CANCELING].includes(job.state);
export const download = (job: Job) => job.operation === "model_install" || job.operation === "adapter_install";

export const assetName = (job: Job) =>
  job.operation === "adapter_install" ? job.request?.adapters[0] : job.request?.modelId;

export function useJobs() {
  const query = useInfiniteQuery({
    queryKey: ["jobs", "activity"],
    initialPageParam: "",
    queryFn: ({ pageParam, signal }) => jobsClient.listJobs({ limit: 50, cursor: pageParam }, { signal }),
    getNextPageParam: (p) => p.nextCursor || undefined,
    refetchInterval: (q) => (q.state.data?.pages.some((p) => p.jobs.some(active)) ? 2_000 : 15_000),
    retry: false,
  });
  return { ...query, jobs: query.data?.pages.flatMap((page) => page.jobs) ?? [] };
}

export function taskName(job: Job) {
  const key = job.request?.operation || job.operation;
  return download(job) ? "Download" : (toolById[key]?.name ?? key.replace(/_/g, " "));
}
