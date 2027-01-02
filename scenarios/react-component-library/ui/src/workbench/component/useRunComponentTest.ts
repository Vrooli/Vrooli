import {
  useIsMutating,
  useMutation,
  useMutationState,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";

import {
  getComponentTestQueue,
  runComponentTest,
  type ComponentTestQueue,
  type ComponentTestRun,
} from "../../api/componentTests";
import { wbKeys } from "../data";

interface RunTarget {
  componentId: string;
  version: string;
  includeClosure: boolean;
  /** The source the page was showing; kept so an outcome expires when it changes. */
  sourceKey: string;
}

/** The latest settled run for the component, with the version it ran against. */
export interface RunOutcome extends ComponentTestRun {
  version: string;
}

/** How often a waiting run asks the API where it stands in the browser queue. */
const QUEUE_POLL_MS = 3_000;

/** Where a run that has been asked for stands, when the API said. */
export type RunQueueState = { state: "running" } | { state: "waiting"; position: number } | null;

/** Read from the API's queue, never inferred: absent means the API did not mark this run. */
export function queueStateOf(queue: ComponentTestQueue | undefined): RunQueueState {
  const mine = queue?.entries.find((entry) => entry.yours);
  if (!mine) return null;
  return mine.running ? { state: "running" } : { state: "waiting", position: mine.position };
}

const runKey = (componentId: string) => ["wb", "run-component-test", componentId] as const;

/**
 * The one way to run a component test.
 *
 * The header, the inline "Run tests" link and the Tests drawer all call this,
 * so they share one pending state and one result: a second click while a run is
 * in flight is ignored instead of starting a second browser run. State lives in
 * the mutation cache, keyed by component, which is what lets separate mounted
 * hooks agree.
 *
 * An outcome (or failure) is shown only for the version and source revision it
 * ran against; editing the source or switching version clears it.
 *
 * `run()` resolves once the component bundle has been refetched, so a caller
 * that opens the drawer next sees the new report. It never rejects: a failure is
 * exposed as `error`.
 */
export function useRunComponentTest(componentId: string, version: string, sourceKey = "") {
  const queryClient = useQueryClient();
  const mutationKey = runKey(componentId);
  const mutation = useMutation({
    mutationKey,
    mutationFn: (target: RunTarget) =>
      runComponentTest({
        componentId: target.componentId,
        version: target.version,
        includeClosure: target.includeClosure,
      }),
    // The bundle is cached under whatever the route called the component (its
    // library name or its id), not under the id this hook is keyed by, so every
    // cached bundle is refreshed rather than guessing which one is on screen.
    // Settled, not just succeeded: a run the client gave up on may still finish
    // on the server, and its report must show without a manual reload.
    onSettled: () => queryClient.invalidateQueries({ queryKey: wbKeys.componentBundles }),
  });
  const isPending = useIsMutating({ mutationKey }) > 0;
  const queue = useQuery({
    queryKey: ["wb", "component-test-queue", componentId, version],
    queryFn: () => getComponentTestQueue({ componentId, version }),
    enabled: isPending,
    refetchInterval: isPending ? QUEUE_POLL_MS : false,
    retry: 0,
  });
  const latest = useMutationState({
    filters: { mutationKey },
    select: (entry) => ({
      status: entry.state.status,
      error: entry.state.error,
      data: entry.state.data as ComponentTestRun | undefined,
      version: (entry.state.variables as RunTarget | undefined)?.version,
      sourceKey: (entry.state.variables as RunTarget | undefined)?.sourceKey,
    }),
  }).at(-1);

  const run = async (
    target?: Partial<Omit<RunTarget, "componentId">> & { componentId?: string },
  ) => {
    if (queryClient.isMutating({ mutationKey }) > 0) return undefined;
    try {
      return await mutation.mutateAsync({
        componentId: target?.componentId ?? componentId,
        version: target?.version ?? version,
        includeClosure: target?.includeClosure ?? false,
        sourceKey,
      });
    } catch {
      return undefined;
    }
  };

  // A run for another version, or before the source on screen was edited, says
  // nothing about what is on screen now: "reused, no change" must not outlive
  // the change.
  const settled =
    latest?.version === version && latest.sourceKey === sourceKey ? latest : undefined;
  const outcome: RunOutcome | null =
    settled?.status === "success" && settled.data ? { ...settled.data, version } : null;
  return {
    run,
    isPending,
    queue: isPending ? queueStateOf(queue.data) : null,
    error: settled?.status === "error" ? settled.error : null,
    outcome,
  };
}
