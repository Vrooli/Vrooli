import { ShieldCheck } from "lucide-react";
import { useTranslation } from "react-i18next";
import { useShallow } from "zustand/react/shallow";
import { strings } from "../consts/strings";
import { countSessionAttentionInboxItems, sessionAttentionState } from "../lib/sessionAttention";
import { getSessionUnreadCount, useConversationStore } from "../stores/useConversationStore";
import { useSessionActivityStore } from "../stores/useSessionActivityStore";
import { useWorkspaceStore } from "../stores/useWorkspaceStore";
import { cn } from "../lib/classnames";
import { Button, type ButtonProps } from "@vrooli/react-component-library/Button/2.2.17";

interface AttentionInboxButtonProps {
  testId: string;
  approvalsPendingCount: number;
  onOpen: () => void;
  className?: string;
  shape?: ButtonProps["shape"];
}

/** The single persistent entry point for pending approvals and session attention. */
export function AttentionInboxButton({ testId, approvalsPendingCount, onOpen, className, shape }: AttentionInboxButtonProps) {
  const { t } = useTranslation();
  const panes = useWorkspaceStore((state) => state.panes);
  const activity = useSessionActivityStore(useShallow((state) => panes.flatMap(({ sessionId }) => {
    const session = state.activities[sessionId];
    return [session?.state, session?.confidence];
  })));
  const unreadCounts = useConversationStore(useShallow((state) => panes.map((pane) => getSessionUnreadCount(state, pane.sessionId))));
  const sessionAttentionCount = countSessionAttentionInboxItems(panes.map((pane, index) => ({
    state: sessionAttentionState(
      activity[index * 2] as Parameters<typeof sessionAttentionState>[0],
      unreadCounts[index] ?? 0,
      Number(activity[index * 2 + 1] ?? 0),
    ),
    unreadCount: unreadCounts[index] ?? 0,
    manuallyUnread: pane.manuallyUnread,
  })));
  const totalCount = approvalsPendingCount + sessionAttentionCount;

  return (
    <div className="relative inline-flex">
      <Button
        data-testid={testId}
        variant="ghost"
        size="icon"
        shape={shape}
        className={cn(className, totalCount > 0 ? "text-wc-accent" : "text-wc-text-muted")}
        onClick={onOpen}
        aria-label={t(strings.sessionAttention.queueBadgeAria, {
          count: totalCount,
          approvals: approvalsPendingCount,
          sessions: sessionAttentionCount,
        })}
        title={t(strings.sessionAttention.queueTitle)}
      >
        <ShieldCheck className="h-4 w-4" aria-hidden="true" />
      </Button>
      {totalCount > 0 && (
        <span
          data-testid={`${testId}-badge`}
          className="pointer-events-none absolute -right-0.5 -top-0.5 flex h-4 min-w-4 items-center justify-center rounded-full bg-wc-accent px-1 text-[10px] font-semibold text-wc-accent-fg"
        >
          {totalCount > 99 ? "99+" : totalCount}
        </span>
      )}
    </div>
  );
}
