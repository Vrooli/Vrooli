import type { NavigateFunction } from "react-router-dom";

type PortalAgentRunRef = { chatId: string; messageId: string; runId: string };

export function isSafeAgentRunId(runId: string): boolean {
  return /^[A-Za-z0-9._~-]{1,200}$/.test(runId);
}

/** Portal's only entry to Agent Manager run review preserves its exact admission association. */
export function openAgentRunReview(navigate: NavigateFunction, ref: PortalAgentRunRef): void {
  if (!ref.chatId.trim() || !ref.messageId.trim() || !isSafeAgentRunId(ref.runId)) return;
  navigate(`/apps/agent-manager/runs/${encodeURIComponent(ref.runId)}`, {
    state: { portalAgentRun: { chatId: ref.chatId, messageId: ref.messageId, runId: ref.runId } },
  });
}
