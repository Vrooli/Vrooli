import { useEffect, useRef } from "react";
import { createConversationRepairQueue } from "./conversationRepairQueue";

/** One workspace queue owns initial history, unread badges and stream repairs.
 * Keep in-flight work and backoff across pane reorderings and selection changes. */
export function useConversationHydration(sessionIds: string[] | undefined, activeSessionId: string | null = null) {
  const active = useRef(activeSessionId);
  const queue = useRef<ReturnType<typeof createConversationRepairQueue> | null>(null);
  const tracked = useRef<Set<string> | undefined>(undefined);

  useEffect(() => {
    const owner = createConversationRepairQueue(() => active.current, id => tracked.current?.has(id) ?? true);
    queue.current = owner;
    return () => {
      owner.dispose();
      queue.current = null;
      tracked.current = undefined;
    };
  }, []);

  useEffect(() => {
    const owner = queue.current;
    if (!owner) return;
    active.current = activeSessionId;
    const next = sessionIds && new Set(sessionIds);
    for (const id of tracked.current ?? []) if (!next?.has(id)) owner.forget(id);
    for (const id of next ?? []) if (!tracked.current?.has(id)) owner.seed(id);
    tracked.current = next;
    owner.pump();
  }, [sessionIds, activeSessionId]);

  return queue;
}
