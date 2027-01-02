import { memo } from "react";
import { useTranslation } from "react-i18next";
import { strings } from "../consts/strings";
import { sessionAttentionState } from "../lib/sessionAttention";
import { useSessionActivityStore } from "../stores/useSessionActivityStore";

const LABELS = {
  "needs-you": strings.sessionAttention.needsYou,
  done: strings.sessionAttention.done,
  working: strings.sessionAttention.working,
  idle: strings.sessionAttention.idle,
  unknown: strings.sessionAttention.unknown,
} as const;

const TONES = {
	"needs-you": "bg-wc-warning",
	done: "bg-wc-success",
	working: "bg-wc-accent",
	idle: "bg-wc-text-muted",
} as const;

/** A primitive per-session subscription keeps activity updates local to one row. */
export const SessionAttentionIndicator = memo(function SessionAttentionIndicator({
  sessionId,
  unreadCount,
}: {
  sessionId: string;
  unreadCount: number;
  /** Kept for existing compact tab call sites; the dot has fixed geometry. */
  compact?: boolean;
}) {
  const { t } = useTranslation();
  const activity = useSessionActivityStore((state) => state.activities[sessionId]);
  const status = sessionAttentionState(activity?.state, unreadCount, activity?.confidence, activity?.source);
  const label = t(LABELS[status]);
  return (
    <span
      data-testid={`session-attention-${sessionId}`}
      data-attention-state={status}
      role="img"
      aria-label={label}
      title={label}
      className={status === "unknown" ? "sr-only" : "inline-flex h-2 w-2 shrink-0 rounded-full"}
    >
      {status !== "unknown" && <span aria-hidden="true" className={`h-full w-full rounded-full ${TONES[status]}`} />}
    </span>
  );
});
