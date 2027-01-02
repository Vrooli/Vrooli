import { type CallOptions, createClient, type Transport } from "@connectrpc/connect";
import { type Decision, FirstJobService, type GetJobRunResponse } from "@vrooli/proto-types/vrooli-onboarding/v1/firstjob/firstjob_pb";

/** What was asked for: the answers in the paragraph, by the name of each rule. */
export type Choices = Record<string, string>;

export interface Schedule {
  /** Local time, "02:00". */
  at: string;
  /** No days means every day. */
  days: string[];
}

/** Ready-made jobs: they work on a copy, show what they did, and can be kept, thrown away or undone. */
export function jobsApi(transport: Transport, target: string) {
  const jobs = createClient(FirstJobService, transport);
  const there = ({ run }: { run?: GetJobRunResponse }): GetJobRunResponse => {
    if (!run) throw new Error("no answer about this job");
    return run;
  };
  return {
    form: (appId: string, options?: CallOptions) => jobs.getJobForm({ target, appId }, options),
    start: async (jobId: string, choices: Choices, idempotencyKey: string) => (await jobs.startJob({ target, jobId, choices, idempotencyKey })).runId,
    run: (runId: string, options?: CallOptions) => jobs.getJobRun({ target, runId }, options),
    decide: async (runId: string, decision: Decision) => there(await jobs.decideJob({ target, runId, decision })),
    stop: async (runId: string) => there(await jobs.stopJob({ target, runId })),
    repeats: async (appId: string, options?: CallOptions) => (await jobs.listRepeats({ target, appId }, options)).repeats,
    repeat: async (jobId: string, choices: Choices, { at, days }: Schedule) => (await jobs.saveRepeat({ target, jobId, choices, at, days, on: true })).repeat,
    forget: async (id: string) => { await jobs.removeRepeat({ target, id }); },
  };
}
