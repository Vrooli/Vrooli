import { useTranslation } from "react-i18next";
import { strings } from "../../consts/strings";
import { cn } from "../../lib/classnames";
import { useSessionActivityStore } from "../../stores/useSessionActivityStore";
import { sessionAttentionState, type SessionAttentionState } from "../../lib/sessionAttention";
import { getSessionUnreadCount, useConversationStore } from "../../stores/useConversationStore";

// DOC: docs/internal/MESSAGES-VIEW-PROJECTION-UX.md#echo-rows-and-history

const LABEL = {
  idle: strings.sessionAttention.idle,
  done: strings.sessionAttention.done,
  working: strings.sessionAttention.working,
  "needs-you": strings.sessionAttention.needsYou,
  unknown: strings.sessionAttention.unknown,
} as const satisfies Readonly<Record<SessionAttentionState, string>>;

const DOT: Readonly<Record<SessionAttentionState, string>> = {
  idle: "bg-wc-text-muted",
  done: "bg-wc-success",
  working: "animate-pulse bg-wc-accent",
  "needs-you": "bg-wc-warning",
  unknown: "border border-wc-text-muted",
};

/**
 * What the active session is doing, next to the composer. Informational only:
 * Send is never disabled by it.
 */
export function ComposerStateChip({ sessionId, className }: { sessionId: string | null; className?: string }) {
  const { t } = useTranslation();
  const activity = useSessionActivityStore((state) => (sessionId ? state.activities[sessionId] : undefined));
  const unreadCount = useConversationStore((state) => sessionId ? getSessionUnreadCount(state, sessionId) : 0);
  if (!sessionId) return null;
  const state = sessionAttentionState(activity?.state, unreadCount, activity?.confidence);
  // Messages owns the ongoing work timer and last-output status.
  if (state === "working" || state === "idle") return null;
  const label = t(LABEL[state]);
  return (
    <span
      data-testid="composer-state-chip"
      data-state={state}
      title={label}
      className={cn("inline-flex shrink-0 items-center gap-1.5 text-[11px] leading-4 text-wc-text-secondary", className)}
    >
      <span aria-hidden className={cn("h-1.5 w-1.5 rounded-full", DOT[state])} />
      {label}
    </span>
  );
}
