import type { QueuedCommitTarget } from "./stageQueue";

export interface CommitAttemptReceipt {
  state: string;
  commitHash: string;
  errorCode?: string;
  failureStage?: string;
  safeSummary?: string;
  mutationDurationMs?: bigint | number;
}

export function commitAttemptFeedback(attempt: CommitAttemptReceipt): string | null {
  if (!attempt.safeSummary && !attempt.errorCode) return null;
  const category = attempt.errorCode || attempt.state;
  const duration = Number(attempt.mutationDurationMs ?? 0);
  const timing = Number.isFinite(duration) && duration > 0 ? ` Git mutation time: ${Math.round(duration)} ms.` : "";
  return `${category}: ${attempt.safeSummary || "Commit status is not terminal; inspect the durable attempt before retrying."}${timing}`;
}

/** Retire a reserved queue selection only when its durable attempt proves commit completion. */
export async function recoverCommittedQueueSelection(
  readAttempt: (intentId: string, repositoryId: string) => Promise<CommitAttemptReceipt>,
  intentId: string,
  repositoryId: string,
  target: QueuedCommitTarget | null,
  onCommitted: (hash: string, target: QueuedCommitTarget) => void,
  onUnresolved?: (attempt: CommitAttemptReceipt) => void,
): Promise<boolean> {
  if (!intentId || !target) return false;
  try {
    const attempt = await readAttempt(intentId, repositoryId);
    if (attempt.state !== "committed" || !attempt.commitHash) {
      onUnresolved?.(attempt);
      return false;
    }
    onCommitted(attempt.commitHash, target);
    return true;
  } catch {
    return false;
  }
}
