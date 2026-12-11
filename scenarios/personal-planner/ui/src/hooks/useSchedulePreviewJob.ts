import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Code, ConnectError } from "@connectrpc/connect";
import {
  cancelSchedulePreviewJob,
  fetchSchedulePreviewJob,
  startSchedulePreview,
  type SchedulePreviewInput,
  type SchedulePreviewJob,
} from "../api/calendar";
import { commandUuid } from "../lib/commandUuid";

const queryKey = ["schedule-preview-job"];
type Command =
  | { kind: "start"; input: SchedulePreviewInput & { requestKey: string } }
  | { kind: "cancel"; jobId: string };

function active(job: SchedulePreviewJob | null | undefined) {
  return job?.state === "queued" || job?.state === "running";
}

function startRejected(error: unknown) {
  return error instanceof ConnectError && [
    Code.InvalidArgument, Code.FailedPrecondition, Code.ResourceExhausted, Code.AlreadyExists,
    Code.PermissionDenied, Code.Unauthenticated, Code.Unimplemented,
  ].includes(error.code);
}

export function useSchedulePreviewJob(enabled: boolean) {
  const queryClient = useQueryClient();
  const command = useMutation({
    mutationFn: (value: Command) => value.kind === "start" ? startSchedulePreview(value.input) : cancelSchedulePreviewJob(value.jobId),
    onMutate: () => queryClient.cancelQueries({ queryKey }),
    onSuccess: (job, value) => queryClient.setQueryData<SchedulePreviewJob | null>(queryKey, (latest) =>
      value.kind === "start" || latest?.id === job.id ? job : latest),
    onError: (error, value) => {
      if (value.kind === "start" && startRejected(error)) void queryClient.invalidateQueries({ queryKey });
    },
  });
  const latest = useQuery({
    queryKey,
    queryFn: ({ signal }) => fetchSchedulePreviewJob(signal),
    enabled,
    retry: false,
    refetchOnWindowFocus: false,
    refetchInterval: ({ state }) => active(state.data) && !command.isPending ? 1000 : false,
  });
  const job = latest.data ?? null;
  const starting = command.isPending && command.variables.kind === "start";
  const retryStart = command.isError && command.variables.kind === "start" && !startRejected(command.error)
    ? command.variables : undefined;
  return {
    job,
    busy: active(job) || command.isPending || retryStart !== undefined,
    starting,
    canCancel: active(job),
    canceling: command.isPending && command.variables.kind === "cancel",
    statusError: latest.isError && active(job),
    commandError: command.isError ? command.error : undefined,
    commandKind: command.variables?.kind,
    start(input: SchedulePreviewInput) {
      command.mutate({ kind: "start", input: { ...input, requestKey: commandUuid() } });
    },
    retryStart: retryStart ? () => command.mutate(retryStart) : undefined,
    cancel: () => {
      if (job && active(job)) command.mutate({ kind: "cancel", jobId: job.id });
    },
    discard(jobId: string, onDiscarded: () => void) {
      command.mutate({ kind: "cancel", jobId }, { onSuccess: (result) => {
        if (result.state === "canceled") onDiscarded();
      } });
    },
    clearAccepted(proposalId: string) {
      if (job?.proposal?.id === proposalId) queryClient.setQueryData(queryKey, null);
    },
  };
}
