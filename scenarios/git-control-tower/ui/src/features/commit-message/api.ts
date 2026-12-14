import { advisoryClient } from "../../lib/connect";
import { observeQueueAdmission } from "../../lib/experience";
import { QueuedWorktreeSelectionState, StagedMessageMode, WorktreeSelectionSource, WorktreeSuggestionQueueDisposition, WorktreeSuggestionQueueState } from "@vrooli/proto-types/git-control-tower/v1/advisory/advisory_pb";
export type {
  StagedMessageCollection,
  StagedMessageJob,
  StagedMessageSuggestion,
  StagedMessageContext,
  StagedMessageProviderReadiness,
  StagedMessageContinuation,
  WorktreeSuggestionQueue,
  WorktreeSuggestionQueueEntry,
  QueuedWorktreeSelection,
} from "@vrooli/proto-types/git-control-tower/v1/advisory/advisory_pb";
export { QueuedWorktreeSelectionState, StagedMessageMode, WorktreeSelectionSource, WorktreeSuggestionQueueDisposition, WorktreeSuggestionQueueState };

export function collectMessage(repositoryId: string, signal: AbortSignal) {
  return advisoryClient.collectStagedMessage({ repositoryId }, { signal });
}

export function checkMessage(repositoryId: string, snapshotDigest: string) {
  return advisoryClient.checkStagedMessage({ repositoryId, snapshotDigest });
}

export function startMessage(input: {
  repositoryId: string;
  collectionId: string;
  snapshotDigest: string;
  selectedContextIds: string[];
  requestKey: string;
  operatorNote: string;
  continuationOfJobId?: string;
  mode?: StagedMessageMode;
}) {
  // Admission is durable by request key. Bound the acknowledgement wait so a
  // stalled transport returns control to the UI's existing reconnect path;
  // the owner can still finish admission after this client deadline.
  return advisoryClient.startStagedMessage({ ...input, mode: input.mode ?? StagedMessageMode.QUICK }, { timeoutMs: 15_000 });
}

export function retryMessage(input: { repositoryId: string; jobId: string; snapshotDigest: string; requestKey: string; mode: StagedMessageMode }) {
  return advisoryClient.retryStagedMessage(input);
}

export function getMessageProviderReadiness(signal?: AbortSignal) {
  return advisoryClient.getStagedMessageProviderReadiness({}, { signal });
}

export function startWorktreeMessage(input: {
  repositoryId: string;
  paths: string[];
  requestKey: string;
  operatorNote?: string;
  mode: StagedMessageMode;
  replaceQueueEntryId?: string;
  expectedQueueRevision?: bigint;
}) {
  return advisoryClient.startWorktreeStagedMessage({
    repositoryId: input.repositoryId,
    paths: input.paths,
    requestKey: input.requestKey,
    operatorNote: input.operatorNote ?? "",
    mode: input.mode,
    replaceQueueEntryId: input.replaceQueueEntryId ?? "",
    expectedQueueRevision: input.expectedQueueRevision ?? 0n,
  });
}

export function queueWorktreeSelection(input: {
  repositoryId: string;
  selectionId: string;
  source: WorktreeSelectionSource;
  paths: string[];
  preserveStagedCommitHead?: boolean;
  authorizeBackgroundStage?: boolean;
  startSuggestionMode?: StagedMessageMode;
  operatorActionAt?: number;
}) {
  return observeQueueAdmission(input.selectionId, (options) => advisoryClient.queueWorktreeSelection({
    repositoryId: input.repositoryId,
    selectionId: input.selectionId,
    source: input.source,
    paths: input.paths,
    preserveStagedCommitHead: input.preserveStagedCommitHead ?? false,
    authorizeBackgroundStage: input.authorizeBackgroundStage ?? false,
    startSuggestionMode: input.startSuggestionMode ?? StagedMessageMode.UNSPECIFIED,
  }, options), input.operatorActionAt);
}

export async function confirmWorktreeSelectionAdmission(repositoryId: string, selectionId: string): Promise<boolean> {
  try {
    return await observeQueueAdmission(selectionId, async () => {
      const receipt = await advisoryClient.getWorktreeSelectionTimeline({ repositoryId, selectionId }, { timeoutMs: 2_000 });
      if (receipt.selectionId !== selectionId || !receipt.entryId || !receipt.queueAcceptedAt || !receipt.suggestionAuthorizedAt) {
        throw new Error("No matching authorized queue receipt");
      }
      return true;
    }, undefined, "receipt_lookup");
  } catch {
    return false;
  }
}

export function extendQueuedSelection(input: {
  repositoryId: string;
  selectionId: string;
  expectedSnapshotDigest: string;
  paths: string[];
  startSuggestionMode?: StagedMessageMode;
  operatorActionAt?: number;
}) {
  return observeQueueAdmission(input.selectionId, (options) => advisoryClient.extendQueuedSelection({
    repositoryId: input.repositoryId,
    selectionId: input.selectionId,
    expectedSnapshotDigest: input.expectedSnapshotDigest,
    paths: input.paths,
    startSuggestionMode: input.startSuggestionMode ?? StagedMessageMode.UNSPECIFIED,
  }, options), input.operatorActionAt);
}

export function finalizeQueuedSelection(input: { repositoryId: string; selectionId: string; expectedSnapshotDigest: string }) {  return advisoryClient.finalizeQueuedSelection({
    repositoryId: input.repositoryId,
    selectionId: input.selectionId,
    expectedSnapshotDigest: input.expectedSnapshotDigest,
  });
}

export function startQueuedSelection(input: {
  repositoryId: string;
  selectionId: string;
  snapshotDigest: string;
  requestKey: string;
  mode: StagedMessageMode;
  operatorNote?: string;
}) {
  return advisoryClient.startQueuedSelection({
    repositoryId: input.repositoryId,
    selectionId: input.selectionId,
    snapshotDigest: input.snapshotDigest,
    requestKey: input.requestKey,
    mode: input.mode,
    operatorNote: input.operatorNote ?? "",
  });
}

export function listWorktreeSuggestionQueue(repositoryId: string) {
  return advisoryClient.listWorktreeSuggestionQueue({ repositoryId });
}

export function updateWorktreeSuggestionQueueEntry(input: {
  repositoryId: string;
  entryId: string;
  expectedHeadEntryId?: string;
  expectedRevision: bigint;
  state: WorktreeSuggestionQueueState;
  failureReason?: string;
}) {
  return advisoryClient.updateWorktreeSuggestionQueueEntry({
    repositoryId: input.repositoryId,
    entryId: input.entryId,
    expectedHeadEntryId: input.expectedHeadEntryId ?? "",
    expectedRevision: input.expectedRevision,
    state: input.state,
    failureReason: input.failureReason ?? "",
  });
}

export function retireWorktreeSuggestionQueueHead(input: { repositoryId: string; expectedHeadEntryId: string; expectedRevision: bigint }) {
  return advisoryClient.retireWorktreeSuggestionQueueHead({
    repositoryId: input.repositoryId,
    expectedHeadEntryId: input.expectedHeadEntryId,
    expectedRevision: input.expectedRevision,
    disposition: WorktreeSuggestionQueueDisposition.COMMITTED,
  });
}

export function removeWorktreeSuggestionQueueEntry(input: { repositoryId: string; entryId: string; expectedRevision: bigint }) {
  return advisoryClient.removeWorktreeSuggestionQueueEntry(input);
}

export function getMessageJob(repositoryId: string, jobId: string, requestKey = "") {
  return advisoryClient.getStagedMessageJob({ repositoryId, jobId, requestKey });
}

export function cancelMessageJob(repositoryId: string, jobId: string, requestKey = "") {
  return advisoryClient.cancelStagedMessageJob({ repositoryId, jobId, requestKey });
}

export function waitMessageJob(repositoryId: string, jobId: string, requestKey: string, signal: AbortSignal) {
  return advisoryClient.waitStagedMessageJob({ repositoryId, jobId, requestKey, timeoutSeconds: 30 }, { signal });
}
