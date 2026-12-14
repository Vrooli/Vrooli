import { BACKGROUND_CONCURRENCY, CONVERSATION_RETRY_DELAYS_MS } from "../lib/conversationLoad";
import { useConversationStore } from "../stores/useConversationStore";
import { refreshConversationSession, repairConversationSession } from "./useConversationSession";

// Leave room for the foreground conversation even when hundreds of panes
// reconnect. A second gap during a read needs one newer snapshot.
export type RepairReason = "live-progress" | "stream-gap";

export function createConversationRepairQueue(
  active: () => string | null,
  isLive: (id: string) => boolean = () => true,
) {
  const pending = new Map<string, { attempt: number; initial: boolean }>();
  let yieldTimer: ReturnType<typeof setTimeout> | undefined;
  function yieldBackground() {
    if (disposed || yieldTimer !== undefined) return;
    yieldTimer = setTimeout(() => {
      yieldTimer = undefined;
      pump();
    }, 50);
  }
  const retries = new Map<string, ReturnType<typeof setTimeout>>();
  const forgotten = new Set<string>();
  const running = new Set<string>();
  let disposed = false;

  function cancelRetry(id: string) {
    clearTimeout(retries.get(id));
    retries.delete(id);
  }

  function start(id: string) {
    const job = pending.get(id);
    if (!job) return;
    const { attempt, initial } = job;
    pending.delete(id);
    if (initial && useConversationStore.getState().sessions[id]?.hydrated) return;
    running.add(id);
    const load = initial ? refreshConversationSession : repairConversationSession;
    void load(id).then(result => {
      const delay = CONVERSATION_RETRY_DELAYS_MS[attempt];
      if (disposed || forgotten.has(id) || pending.has(id) || delay == null ||
          result.ok !== false || !result.error.retryable) return;
      retries.set(id, setTimeout(() => {
        retries.delete(id);
        pending.set(id, { attempt: attempt + 1, initial });
        pump();
      }, delay));
    }).finally(() => {
      forgotten.delete(id);
      running.delete(id);
      if (initial && pending.size) yieldBackground();
      pump();
    });
  }

  function pump() {
    if (disposed) return;
    const focus = active();
    if (focus && pending.has(focus) && !running.has(focus) && running.size < BACKGROUND_CONCURRENCY + 1) start(focus);
    const limit = BACKGROUND_CONCURRENCY + (focus && running.has(focus) ? 1 : 0);
    for (const [id, job] of pending) {
      if (running.size >= limit) break;
      if (!running.has(id) && !(job.initial && yieldTimer !== undefined)) start(id);
    }
  }

  return {
    seed(id: string) {
      if (!id || disposed || pending.has(id) || retries.has(id) ||
          useConversationStore.getState().sessions[id]?.hydrated) return;
      pending.set(id, { attempt: 0, initial: true });
      yieldBackground();
    },
    request(id: string, reason?: RepairReason) {
      if (disposed || !id) return;
      // The store also holds historical windows opened by Archive search.
      // Only a session-specific event warrants moving those toward the tail.
      if (reason === "stream-gap" && !isLive(id)) return;
      // New traffic can revive an exhausted repair. Unlike a server nudge,
      // it provides no reason to preempt backoff or queue a second snapshot.
      if (reason === "live-progress" && (running.has(id) || pending.has(id) || retries.has(id))) return;
      cancelRetry(id);
      pending.set(id, { attempt: 0, initial: false });
      pump();
    },
    forget(id: string) {
      if (running.has(id)) forgotten.add(id);
      cancelRetry(id);
      pending.delete(id);
    },
    pump,
    dispose() {
      disposed = true;
      clearTimeout(yieldTimer);
      pending.clear();
      for (const id of retries.keys()) cancelRetry(id);
    },
  };
}
