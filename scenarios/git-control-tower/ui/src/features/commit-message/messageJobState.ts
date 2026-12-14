const activeMessageJobStates = new Set(["queued", "dispatching", "running", "awaiting_input", "cancelling"]);
const settledMessageJobStates = new Set(["succeeded", "failed", "cancelled", "stale"]);

/** Statuses whose owner still has work or cancellation in progress. */
export function isMessageJobActive(status?: string) {
  return activeMessageJobStates.has(status ?? "");
}

/**
 * Preserve the selection for every state except known terminal outcomes.
 * Unknown future statuses must not silently make staging mutate a live job's
 * immutable input.
 */
export function holdsStagedMessageSelection(status?: string) {
  return !settledMessageJobStates.has(status ?? "");
}
