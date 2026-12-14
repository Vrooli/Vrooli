import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Code, ConnectError } from "@connectrpc/connect";
import { isLimitedDraft } from "./message";
import { isMessageJobActive } from "./messageJobState";
import {
  cancelMessageJob, checkMessage, collectMessage, getMessageJob, getMessageProviderReadiness, retryMessage, startMessage, waitMessageJob,
  type StagedMessageCollection, type StagedMessageJob,
} from "./api";
import { StagedMessageMode } from "@vrooli/proto-types/git-control-tower/v1/advisory/advisory_pb";
import { initialSession, messageSessionKey, resetMessageSession, storageKey, type DraftSession } from "./messageSession";
import { experienceJobSignal } from "../../lib/experience";
import { transitionDraftSession, type DraftSessionPhaseEventType } from "./draft-session/flow/transition";
type AdmissionRequest = Parameters<typeof startMessage>[0];

const autoReconnectLimit = 8;
export { isMessageJobActive };
function retainOwnerProgress(current: StagedMessageJob | undefined, next: StagedMessageJob) {
  if (!current || current.id !== next.id) return next;
  if (["succeeded", "failed", "cancelled", "stale", "awaiting_provider"].includes(current.status) && current.status !== next.status) return current;
  if ((current.cancelRequested || current.status === "cancelling") && isMessageJobActive(next.status) && !next.cancelRequested) return current;
  return next;
}
const errorText = (value: unknown) => value instanceof Error ? value.message : "The suggestion request could not finish.";
function launchError(value: unknown) {
  const failure = ConnectError.from(value);
  const readiness = failure.code === Code.FailedPrecondition && `${failure.rawMessage} ${failure.message}`.toLowerCase().includes("provider readiness is not confirmed");
  const signIn = failure.code === Code.Unauthenticated || failure.code === Code.FailedPrecondition && failure.rawMessage === "Sign in through a trusted browser session before starting a drafting agent";
  const message = readiness ? "Workspace Sandbox readiness changed; retry is paused and your saved selection is unchanged."
    : signIn ? "Sign-in is required to confirm the drafting launch."
    : failure.code === Code.PermissionDenied ? "Your current access could not confirm the drafting launch."
    : "Could not confirm the drafting launch. Reconnect to check whether a job was created.";
  return { message, detail: errorText(value), readinessChanged: readiness };
}
function pauseObserver(milliseconds: number, signal: AbortSignal) {
  if (milliseconds <= 0 || signal.aborted) return Promise.resolve();
  return new Promise<void>(resolve => {
    const done = () => { clearTimeout(timer); signal.removeEventListener("abort", done); resolve(); };
    const timer = setTimeout(done, milliseconds);
    signal.addEventListener("abort", done, { once: true });
  });
}

/** Job ownership is server-side. Query cache preserves navigation, and the
 * repository-keyed handle reattaches after reload without another Start. */
export function useMessageSuggestions(repo: string, statusVersion: number, updatingIndex: boolean, stagedCount = 1) {
  const client = useQueryClient();
  const key = useMemo(() => messageSessionKey(repo), [repo]);
  const { data: session } = useQuery({ queryKey: key, queryFn: () => initialSession(repo), initialData: () => initialSession(repo), enabled: false, gcTime: Infinity });
  const isCurrentSession = useCallback((generation = session.generation) =>
    client.getQueryData<DraftSession>(key)?.generation === generation, [client, key, session.generation]);
  const update = useCallback((patch: Partial<Omit<DraftSession, "phase">>, generation = session.generation, event?: DraftSessionPhaseEventType) => {
    client.setQueryData<DraftSession>(key, current => {
      if (current?.generation !== generation) return current;
      const phase = event ? transitionDraftSession({ status: current.phase }, { type: event }).status : current.phase;
      return { ...current, ...patch, phase };
    });
  }, [client, key, session.generation]);
  const controller = useRef<AbortController>();
  const requestSequence = useRef(0);
  const preparedCollection = useRef<{
    repo: string;
    statusVersion: number;
    sequence: number;
    controller: AbortController;
    promise: Promise<StagedMessageCollection>;
    claimed: boolean;
  }>();
  const invalidateCollection = useCallback(() => {
    ++requestSequence.current;
    controller.current?.abort();
    preparedCollection.current = undefined;
  }, []);
  const actionPending = useRef(false);
  const recordedTaskFinishes = useRef(new Set<string>());
  const mounted = useRef(true);
  const [action, setAction] = useState<"start" | "cancel" | "check" | "recheck" | null>(null);
  const [observerAttempt, setObserverAttempt] = useState(0);
  const [open, setOpen] = useState(false);
  const job = useQuery({
    queryKey: ["commit-message", "job", repo, session.jobID || session.requestKey],
    queryFn: async () => {
      const result = await getMessageJob(repo, session.jobID ?? "", session.requestKey);
      return retainOwnerProgress(client.getQueryData(["commit-message", "job", repo, session.jobID || session.requestKey]), result);
    },
    enabled: Boolean(session.jobID || session.requestKey),
    retry: false,
    // Discover the durable job by request key while the Start acknowledgement
    // is pending. Active jobs reconcile through Wait, which can clear a stale
    // persisted owner error; polling Get here would only replay that row.
    refetchInterval: (query) => action === "start" && !query.state.data ? 1000 : false,
    staleTime: Infinity,
    refetchOnWindowFocus: false,
  });
  const providerReadiness = useQuery({
    queryKey: ["commit-message", "provider-readiness"],
    queryFn: ({ signal }) => getMessageProviderReadiness(signal),
    enabled: job.data?.errorCode === "provider_admission_maintenance",
    retry: false,
    staleTime: 0,
    refetchOnWindowFocus: false,
    refetchInterval: 5000,
  });
  const maintenancePaused = job.data?.errorCode === "provider_admission_maintenance"
    && !(providerReadiness.data?.known && providerReadiness.data.state === "open");
  const hasHandle = Boolean(session.jobID || session.requestKey);
  const admissionState = job.data ? "confirmed" : action === "start" ? "starting"
    : !hasHandle ? "idle" : job.isFetching ? "recovering"
    : job.error && ConnectError.from(job.error).code === Code.NotFound ? "not_found" : "unknown";
  const unresolvedAdmission = hasHandle && !job.data;
  // The prior result stays at its durable owner. Browser storage retains only
  // the frozen admission, never a second potentially multi-megabyte snapshot.
  const previousJobID = job.data?.continuationOfJobId || session.admissionRequest?.continuationOfJobId;
  const previousJob = useQuery({
    queryKey: ["commit-message", "job", repo, previousJobID],
    queryFn: () => getMessageJob(repo, previousJobID ?? ""),
    enabled: Boolean(previousJobID), retry: false, staleTime: Infinity, refetchOnWindowFocus: false,
  });
  const pinnedDigest = job.data?.snapshotDigest || session.admissionRequest?.snapshotDigest;
  const previousMatches = previousJob.data?.repositoryId === repo && Boolean(pinnedDigest) && previousJob.data.snapshotDigest === pinnedDigest && previousJob.data.snapshot?.digest === pinnedDigest;
  const previousSuggestion = previousMatches && previousJob.data?.status === "succeeded" ? previousJob.data.result : undefined;
  useEffect(() => {
    if (job.data && session.launchError) update({ error: undefined, launchError: undefined });
  }, [job.data, session.launchError, update]);
  useEffect(() => {
    const current = job.data;
    if (!current || !session.requestKey || current.id !== session.jobID) return;
    if (!["succeeded", "failed", "cancelled", "interrupted", "awaiting_provider"].includes(current.status)) return;
    const key = `${session.requestKey}:${current.id}:${current.status}`;
    if (recordedTaskFinishes.current.has(key)) return;
    recordedTaskFinishes.current.add(key);
    const createdAt = Date.parse(current.createdAt);
    const updatedAt = Date.parse(current.updatedAt);
    const backendDurationMs = Number.isFinite(createdAt) && Number.isFinite(updatedAt)
      ? Math.max(0, updatedAt - createdAt)
      : undefined;
    experienceJobSignal("finish", session.requestKey, current.id, current.status, backendDurationMs);
  }, [job.data, session.jobID, session.requestKey]);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
      invalidateCollection();
      const current = client.getQueryData<DraftSession>(key);
      if (current?.phase === "collecting") client.setQueryData(key, {
        ...current,
        phase: transitionDraftSession({ status: current.phase }, { type: "cancel_collection" }).status,
      });
    };
  }, [client, key, invalidateCollection]);
  const observedGeneration = useRef(session.generation);
  useEffect(() => {
    if (observedGeneration.current === session.generation) return;
    observedGeneration.current = session.generation;
    if (session.phase !== "idle") return;
    invalidateCollection();
    verifiedEpoch.current = undefined;
    setOpen(false);
    setAction(null);
  }, [session.generation, session.phase, invalidateCollection]);
  useEffect(() => {
    if (!isMessageJobActive(job.data?.status)) return;
    const wait = new AbortController();
    const handle = session.jobID || session.requestKey;
    const follow = async () => {
      let unchanged = 0;
      let previous = "";
      let failures = 0;
      while (!wait.signal.aborted) {
        const began = Date.now();
        try {
          const result = await waitMessageJob(repo, session.jobID ?? "", session.requestKey ?? "", wait.signal);
          if (wait.signal.aborted || !isCurrentSession()) return;
          const observed = client.setQueryData<StagedMessageJob>(["commit-message", "job", repo, handle], current => retainOwnerProgress(current, result));
          if (!observed || !isMessageJobActive(observed.status)) return;
          if (observed.error) {
            failures++;
            update({ error: `Execution status is temporarily unavailable: ${observed.error}` });
          } else {
            failures = 0;
            update({ error: undefined });
          }
          const fingerprint = `${observed.status}\u0000${observed.phase}\u0000${observed.cancelRequested}`;
          unchanged = fingerprint === previous ? unchanged + 1 : 0;
          previous = fingerprint;
          // A healthy Wait blocks at the owner. Transient errors keep this
          // observer attached with bounded backoff instead of freezing the
          // active job behind a stale error receipt.
          const backoff = failures > 0
            ? Math.min(8000, 250 * 2 ** Math.min(failures - 1, 5))
            : Math.min(8000, 1000 * 2 ** Math.min(unchanged, 3));
          await pauseObserver(backoff - (Date.now() - began), wait.signal);
        } catch (error) {
          if (wait.signal.aborted) return;
          failures++;
          update({ error: `Could not follow the existing drafting job: ${errorText(error)}` });
          await pauseObserver(Math.min(8000, 250 * 2 ** Math.min(failures - 1, 5)), wait.signal);
        }
      }
    };
    void follow();
    // Cancels only the observer request. AM continues to own execution.
    return () => wait.abort();
  }, [client, repo, session.jobID, session.requestKey, job.data?.status, update, observerAttempt, isCurrentSession]);
  const snapshot = job.data?.snapshot ?? session.collection?.snapshot ?? (previousMatches ? previousJob.data?.snapshot : undefined);
  const digest = job.data?.snapshotDigest || snapshot?.digest || "";
  const standing = useQuery({
    queryKey: ["commit-message", "standing", repo, digest, statusVersion],
    queryFn: () => checkMessage(repo, digest),
    enabled: Boolean(digest) && !updatingIndex,
    retry: false,
    staleTime: 0,
  });
  const beginCollection = useCallback(() => {
    const abort = new AbortController();
    const sequence = ++requestSequence.current;
    const promise = collectMessage(repo, abort.signal);
    const prepared = { repo, statusVersion, sequence, controller: abort, promise, claimed: false };
    controller.current = abort;
    preparedCollection.current = prepared;
    return prepared;
  }, [repo, statusVersion]);
  // Prepare only after clear user intent (hover/focus). This keeps the modal
  // quiet while its expensive, read-only collection runs, and lets the click
  // consume the same request instead of starting duplicate Git/context work.
  const prefetch = useCallback(() => {
    if (updatingIndex || stagedCount === 0 || session.phase !== "idle" ||
      isMessageJobActive(job.data?.status) || actionPending.current || unresolvedAdmission) return;
    const existing = preparedCollection.current;
    if (existing && existing.repo === repo && !existing.controller.signal.aborted) return;
    controller.current?.abort();
    const prepared = beginCollection();
    void prepared.promise.catch(() => {
      if (preparedCollection.current === prepared && !prepared.claimed) preparedCollection.current = undefined;
    });
  }, [repo, stagedCount, updatingIndex, session.phase, job.data?.status, unresolvedAdmission, beginCollection]);
  useEffect(() => {
    const prepared = preparedCollection.current;
    if (!prepared || prepared.claimed) return;
    if (prepared.repo !== repo || updatingIndex || stagedCount === 0) {
      prepared.controller.abort();
      if (controller.current === prepared.controller) controller.current = undefined;
      preparedCollection.current = undefined;
    }
  }, [repo, statusVersion, updatingIndex, stagedCount]);
  // A true reply is only usable for the observation generation that requested
  // it. A complete stage/unstage cycle can occur while that reply is in flight.
  // A newer rejection invalidates an in-flight acceptance. A successful
  // background observation adds no new invalidation: its notification can
  // arrive during the direct check for the same staged subject.
  const standingRejection = useRef(0);
  if (standing.data?.applicable === false) standingRejection.current = standing.dataUpdatedAt;
  const standingVersion = standingRejection.current;
  const verificationGeneration = useRef({ repo, digest, statusVersion, standingVersion, updatingIndex, epoch: 0 });
  const verifiedEpoch = useRef<number>();
  const previous = verificationGeneration.current;
  if (previous.repo !== repo || previous.digest !== digest || previous.statusVersion !== statusVersion || previous.standingVersion !== standingVersion || previous.updatingIndex !== updatingIndex) {
    verificationGeneration.current = { repo, digest, statusVersion, standingVersion, updatingIndex, epoch: previous.epoch + 1 };
  }
  const staleReason = session.staleReason || (standing.data && !standing.data.applicable ? standing.data.reason || "The staged selection has changed." : "") || (job.data && !job.data.applicable ? job.data.applicabilityReason || "The staged selection has changed." : "");

  const collect = async (message: string) => {
    if (updatingIndex || isMessageJobActive(job.data?.status) || actionPending.current || unresolvedAdmission) return;
    let prepared = preparedCollection.current;
    if (!prepared || prepared.repo !== repo || prepared.controller.signal.aborted) {
      controller.current?.abort();
      prepared = beginCollection();
    }
    prepared.claimed = true;
    try { localStorage.removeItem(storageKey(repo)); } catch { /* Old terminal handle is no longer active. */ }
    // Every new investigation gets its own identity. A commit started against
    // the previous session must not retire evidence collected afterward.
    const previous = client.getQueryData<DraftSession>(key) ?? session;
    const generation = previous.generation + 1;
    client.setQueryData<DraftSession>(key, {
      generation, phase: transitionDraftSession({ status: previous.phase }, { type: "reset" }).status,
      initialMessage: "", selectedContextIDs: [], note: "",
    });
    setOpen(true);
    update({ initialMessage: message, error: undefined, launchError: undefined, staleReason: undefined, jobID: undefined, collection: undefined, requestKey: undefined, admissionRequest: undefined, selectedContextIDs: [], applied: false }, generation, "begin_collection");
    try {
      let collection = await prepared.promise;
      // Status refreshes include unstaged worktree changes. If one completed
      // while this prefetch was running, compare the staged digest itself so
      // harmless refreshes keep the warm result and a changed index gets a
      // fresh collection before it is presented for use.
      if (prepared.statusVersion !== statusVersion && collection.snapshot?.digest) {
        const applicability = await checkMessage(repo, collection.snapshot.digest);
        if (!applicability.applicable) {
          prepared = beginCollection();
          prepared.claimed = true;
          collection = await prepared.promise;
        }
      }
      if (prepared.sequence === requestSequence.current && !prepared.controller.signal.aborted) {
        const retained = new Set(collection.suggestions[0]?.sourceIds ?? []);
        const selectedContextIDs = collection.contexts.filter(context =>
          retained.has(context.id) && context.kind === "proposal" && context.fullMatch && context.status === "retained_edits_included",
        ).slice(0, 20).map(context => context.id);
        update({ collection, selectedContextIDs }, generation, "collection_complete");
      }
    } catch (error) {
      if (prepared.sequence === requestSequence.current && !prepared.controller.signal.aborted) update({ error: errorText(error) }, generation, "collection_failed");
    } finally {
      if (preparedCollection.current === prepared) preparedCollection.current = undefined;
    }
  };
  const cancelCollection = () => {
    invalidateCollection();
    update({}, session.generation, "cancel_collection");
  };
  const verify = async () => {
    if (!digest || updatingIndex) return false;
    verifiedEpoch.current = undefined;
    setAction("check");
    try {
      for (let attempt = 0; attempt < 2; attempt++) {
        const generation = verificationGeneration.current;
        if (!isCurrentSession() || generation.updatingIndex || generation.repo !== repo || generation.digest !== digest) return false;
        const result = await checkMessage(repo, digest);
        if (!mounted.current || !isCurrentSession()) return false;
        if (generation.epoch !== verificationGeneration.current.epoch) {
          // A status refresh may describe only working-tree changes. Recheck
          // the actual staged digest once instead of permanently staling it.
          continue;
        }
        verifiedEpoch.current = result.applicable ? generation.epoch : undefined;
        update({ staleReason: result.applicable ? undefined : result.reason || "The staged selection has changed.", error: undefined });
        return result.applicable;
      }
      update({ error: "Repository status changed while checking the staged selection. Review it and try again; your message is unchanged." });
      return false;
    } catch (error) {
      if (mounted.current) update({ error: `Could not confirm the staged selection: ${errorText(error)}` });
      return false;
    } finally { if (mounted.current && isCurrentSession()) setAction(null); }
  };
  const dispatch = async (request: AdmissionRequest, selected: DraftSession) => {
    actionPending.current = true;
    setAction("start");
    const requestKey = request.requestKey;
    experienceJobSignal("start", requestKey);
    // Dispatch can begin in the same event that creates a new generation
    // (startQuickNow). Use that generation explicitly: the callback's default
    // is captured by the render before the new session was installed.
    update({ requestKey, admissionRequest: request, jobID: undefined, error: undefined, launchError: undefined, applied: false }, selected.generation);
    try { localStorage.setItem(storageKey(repo), JSON.stringify({ requestKey, admissionRequest: request, initialMessage: selected.initialMessage })); } catch { /* Admission remains server-owned. */ }
    try {
      const created = await startMessage(request);
      if (!isCurrentSession(selected.generation)) return;
      client.setQueryData(["commit-message", "job", repo, created.id], created);
      update({ jobID: created.id }, selected.generation);
      try { localStorage.setItem(storageKey(repo), JSON.stringify({ jobID: created.id, requestKey, admissionRequest: request, initialMessage: selected.initialMessage })); } catch { /* Server job remains authoritative. */ }
    } catch (error) {
      const failure = launchError(error);
      update({ error: failure.message, launchError: failure }, selected.generation);
    }
    finally { actionPending.current = false; if (isCurrentSession(selected.generation)) setAction(null); }
  };
  const start = async (mode = StagedMessageMode.QUICK) => {
    // React Query batches notifications. Read the authoritative local selection
    // when the operator clicks so the final keystroke/checkbox is included.
    const selected = client.getQueryData<DraftSession>(key) ?? session;
    if ((!selected.collection?.snapshot && !selected.admissionRequest) || updatingIndex || actionPending.current || job.data || unresolvedAdmission && admissionState !== "not_found") return;
    // A NotFound read is a point-in-time observation, not cancellation proof.
    // Reuse the exact frozen intent even if the original admission arrives late.
    if (selected.requestKey && !selected.admissionRequest) {
      update({ error: "Reconnect to check the original drafting request. Its launch details are unavailable, so a new request has not been sent." });
      return;
    }
    const request = selected.admissionRequest ?? (selected.collection?.snapshot ? {
      repositoryId: repo, collectionId: selected.collection.id, snapshotDigest: selected.collection.snapshot.digest,
      selectedContextIds: [...selected.selectedContextIDs], operatorNote: selected.note, requestKey: crypto.randomUUID(), mode,
    } : undefined);
    if (request) await dispatch(request, selected);
  };
  const startQuickNow = async (message: string) => {
    if (updatingIndex || stagedCount === 0 || isMessageJobActive(job.data?.status) || actionPending.current || unresolvedAdmission) return;
    invalidateCollection();
    const previous = client.getQueryData<DraftSession>(key) ?? session;
    const generation = previous.generation + 1;
    const selected: DraftSession = {
      generation,
      phase: transitionDraftSession({ status: previous.phase }, { type: "direct_quick_admit" }).status,
      initialMessage: message, selectedContextIDs: [], note: "",
    };
    client.setQueryData<DraftSession>(key, selected);
    setOpen(true);
    await dispatch({ repositoryId: repo, collectionId: "", snapshotDigest: "", selectedContextIds: [], operatorNote: "", requestKey: crypto.randomUUID(), mode: StagedMessageMode.QUICK }, selected);
  };
  const retryDraft = async () => {
    const selected = client.getQueryData<DraftSession>(key) ?? session;
    const failedJob = job.data;
    if (!failedJob || !["failed", "cancelled", "awaiting_provider"].includes(failedJob.status) || updatingIndex || actionPending.current || unresolvedAdmission || maintenancePaused) return;
    if (failedJob.status === "failed" && !failedJob.retryable) return;
    actionPending.current = true;
    const requestKey = crypto.randomUUID();
    try {
      // The owner reuses the immutable failed-job input. Browser storage may
      // no longer contain the original collection or admission envelope.
      if (!await verify()) return;
      const mode = failedJob.evidenceFilesTotal ? StagedMessageMode.DEEP : selected.admissionRequest?.mode ?? StagedMessageMode.QUICK;
      experienceJobSignal("start", requestKey);
      setAction("start");
      update({ requestKey, jobID: undefined, admissionRequest: undefined, error: undefined, launchError: undefined, applied: false });
      try { localStorage.setItem(storageKey(repo), JSON.stringify({ requestKey, initialMessage: selected.initialMessage })); } catch { /* The request key can still reconnect in memory. */ }
      const created = await retryMessage({ repositoryId: repo, jobId: failedJob.id, snapshotDigest: failedJob.snapshotDigest, requestKey, mode });
      if (!isCurrentSession()) return;
      client.setQueryData(["commit-message", "job", repo, created.id], created);
      // A retry is a new owner job. Clear the previous job's failure before
      // switching the session so the active view does not inherit stale error
      // state and present a running job as an unknown/reconnect state.
      client.setQueryData<DraftSession>(key, current => current?.generation === selected.generation
        ? { ...current, jobID: created.id, requestKey, error: undefined, launchError: undefined }
        : current);
      setAction(null);
      try { localStorage.setItem(storageKey(repo), JSON.stringify({ jobID: created.id, requestKey, initialMessage: selected.initialMessage })); } catch { /* Durable owner remains authoritative. */ }
    } catch (error) {
      const failure = launchError(error);
      update({ jobID: failedJob.id, requestKey: selected.requestKey, error: failure.message, launchError: failure });
      setAction(null);
      if (failure.readinessChanged) void providerReadiness.refetch();
    } finally {
      actionPending.current = false;
    }
  };
  const continuationSource = job.data?.status === "succeeded" && job.data.result ? job.data : previousSuggestion ? previousJob.data : undefined;
  const canInvestigate = Boolean(isLimitedDraft(continuationSource?.result) && job.data && ["succeeded", "failed", "cancelled"].includes(job.data.status) && !unresolvedAdmission);
  const investigateRemaining = async () => {
    if (!canInvestigate || !continuationSource || updatingIndex || actionPending.current || staleReason) return;
    const selected = client.getQueryData<DraftSession>(key) ?? session;
    // The owner derives expanded evidence from this completed immutable job.
    // Never recollect the index or resubmit the original representative sample.
    await dispatch({ repositoryId: repo, collectionId: "", snapshotDigest: continuationSource.snapshotDigest,
      selectedContextIds: [], operatorNote: "", requestKey: crypto.randomUUID(), continuationOfJobId: continuationSource.id, mode: StagedMessageMode.DEEP }, selected);
  };
  const cancelAgent = async () => {
    if ((!session.jobID && !session.requestKey) || actionPending.current) return;
    actionPending.current = true;
    setAction("cancel");
    try {
      const cancelled = await cancelMessageJob(repo, session.jobID ?? "", session.requestKey);
      client.setQueryData<StagedMessageJob>(["commit-message", "job", repo, session.jobID || session.requestKey], current => retainOwnerProgress(current, cancelled));
      update({ error: undefined });
    } catch (error) { update({ error: errorText(error) }); }
    finally { actionPending.current = false; if (isCurrentSession()) setAction(null); }
  };
  const discard = () => {
    if (isMessageJobActive(job.data?.status) || actionPending.current || unresolvedAdmission) return;
    resetMessageSession(client, repo, session);
    setOpen(false);
  };
  const refetchJob = job.refetch;
  // After the operator narrows the index back to the suggestion's files, the
  // owner re-derives applicability; a retained stale verdict must not stick.
  const recheckApplicability = useCallback(async () => {
    update({ staleReason: undefined, error: undefined });
    if (hasHandle) await refetchJob();
  }, [update, refetchJob, hasHandle]);
  const canRecheckAgentStart = Boolean(job.data?.status === "failed" && job.data.errorCode === "agent_execution_failed" && job.data.executionId && !job.data.executionStartedKnown);
  const recheckAgentStart = async () => {
    const saved = job.data;
    if (!saved || !canRecheckAgentStart || actionPending.current) return;
    actionPending.current = true;
    setAction("recheck");
    update({ error: undefined });
    const request = new AbortController();
    try {
      const receipt = await waitMessageJob(repo, saved.id, "", request.signal);
      client.setQueryData<StagedMessageJob>(["commit-message", "job", repo, session.jobID || session.requestKey], receipt);
    } catch {
      update({ error: "Could not confirm whether the agent started. Check the connection and recheck; no replacement was started." });
    } finally {
      actionPending.current = false;
      if (mounted.current) setAction(null);
    }
  };
  const reconnect = useCallback(async () => {
    update({ error: undefined });
    // Always refresh the durable row before reattaching. Wait can be detached
    // or stale while the owner advances; a fresh GET may already show that the
    // job completed and prevents the browser from following an obsolete state.
    await refetchJob();
    setObserverAttempt(value => value + 1);
  }, [update, refetchJob]);
  // Reads are side-effect free, so a lost connection to an existing job is
  // retried automatically: on a bounded backoff, and immediately when the
  // operator returns to the page. The manual control remains a fallback.
  const lostConnection = hasHandle && action === null && !job.isFetching &&
    (admissionState === "unknown" || admissionState === "not_found" || Boolean(session.error || job.data?.error));
  const connected = !hasHandle || Boolean(job.data && !session.error && !job.data.error);
  const reconnectAttempt = useRef(0);
  if (connected) reconnectAttempt.current = 0;
  useEffect(() => {
    if (!lostConnection || reconnectAttempt.current >= autoReconnectLimit) return;
    const timer = setTimeout(() => { reconnectAttempt.current++; void reconnect(); }, Math.min(30_000, 2000 * 2 ** reconnectAttempt.current));
    return () => clearTimeout(timer);
  }, [lostConnection, reconnect, observerAttempt]);
  const following = isMessageJobActive(job.data?.status);
  useEffect(() => {
    if (!lostConnection && !following) return;
    const resume = () => {
      if (document.visibilityState !== "visible") return;
      reconnectAttempt.current = 0;
      // A suspended page can leave its long poll silently stalled. Reattach
      // the observer even when no error was reported.
      if (lostConnection) void reconnect();
      else setObserverAttempt(value => value + 1);
    };
    document.addEventListener("visibilitychange", resume);
    window.addEventListener("online", resume);
    return () => {
      document.removeEventListener("visibilitychange", resume);
      window.removeEventListener("online", resume);
    };
  }, [lostConnection, following, reconnect]);
  const canAdoptVerified = () => isCurrentSession() && mounted.current && !verificationGeneration.current.updatingIndex && !unresolvedAdmission && !isMessageJobActive(job.data?.status) && action !== "start" && action !== "cancel" && verifiedEpoch.current === verificationGeneration.current.epoch;
  const retryDraftMode = job.data?.evidenceFilesTotal ? StagedMessageMode.DEEP : session.admissionRequest?.mode ?? StagedMessageMode.QUICK;
  const retryableTerminal = job.data?.status === "failed"
    ? job.data.retryable && (Boolean(job.data.executionId) || job.data.executionStartedKnown && !job.data.executionStarted)
    : Boolean(job.data?.executionId && ["cancelled", "awaiting_provider"].includes(job.data?.status ?? ""));
  return { session, job: job.data, snapshot, previousSuggestion, previousSnapshot: previousMatches ? previousJob.data?.snapshot : undefined, canInvestigate, investigateRemaining, staleReason, error: session.error || job.data?.error || job.error?.message || standing.error?.message, action, admissionState, providerReadiness: providerReadiness.data, maintenancePaused, canRetryAdmission: admissionState === "not_found" && Boolean(session.admissionRequest), canRetryDraft: Boolean(job.data?.id && retryableTerminal && !maintenancePaused && !updatingIndex && !unresolvedAdmission), canRecheckAgentStart, recheckAgentStart, retryDraftMode, retryDraft, open, setOpen, update, collect, prefetch, cancelCollection, start, startQuickNow, cancelAgent, verify, canAdoptVerified, discard, reconnect, recheckApplicability, reconnecting: hasHandle && job.isPending };
}
