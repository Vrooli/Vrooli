import { JobState } from "@vrooli/proto-types/vrooli-onboarding/v1/firstjob/firstjob_pb";
import { ConnectError } from "@connectrpc/connect";
import { useQueries, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useApi } from "../api/context";
import { refusal } from "./useChange";
import { useKey } from "./useLibrary";
import { useNotice } from "./useNotice";

const LOOK_MS = 1_500;

export function useJobForm(appId: string) {
  const { jobs } = useApi();
  return useQuery({ queryKey: useKey("job", appId), queryFn: ({ signal }) => jobs.form(appId, { signal }) });
}

/** The first of these apps that has a ready-made job. Most have none, and simply open. */
export function useFirstWithJob(appIds: string[]): string | undefined {
  const { jobs } = useApi();
  const key = useKey("job");
  const forms = useQueries({ queries: appIds.map((appId) => ({ queryKey: [...key, appId], queryFn: ({ signal }: { signal: AbortSignal }) => jobs.form(appId, { signal }) })) });
  return appIds.find((_, at) => forms[at]?.data?.jobId);
}

/** A job at work. Asked again until it has an end. */
export function useJobRun(runId: string, /** Somebody may answer it elsewhere. */ awaited = false) {
  const { jobs, target } = useApi();
  return useQuery({
    queryKey: ["job run", target, runId],
    queryFn: ({ signal }) => jobs.run(runId, { signal }),
    refetchInterval: ({ state: { data } }) => (data?.state === JobState.WORKING || (awaited && data?.state === JobState.READY) ? LOOK_MS : false),
    staleTime: 0,
  });
}

export function useRepeats(appId: string) {
  const { jobs } = useApi();
  return useQuery({ queryKey: useKey("repeats", appId), queryFn: ({ signal }) => jobs.repeats(appId, { signal }) });
}

/** Doing one thing with a job. An error is said, and what is shown is asked again. */
export function useJobWork() {
  const { target } = useApi();
  const client = useQueryClient();
  const say = useNotice();
  const key = useKey("repeats");
  const [busy, setBusy] = useState(false);
  const during = async <T>(work: () => Promise<T>, /** Says true when it shows the error itself. */ own?: (error: ConnectError) => boolean): Promise<T | undefined> => {
    setBusy(true);
    try {
      return await work();
    } catch (error) {
      if (!own?.(ConnectError.from(error))) say(refusal(error));
      return undefined;
    } finally {
      await Promise.all([client.invalidateQueries({ queryKey: ["job run", target] }), client.invalidateQueries({ queryKey: key })]);
      setBusy(false);
    }
  };
  return { busy, during };
}
