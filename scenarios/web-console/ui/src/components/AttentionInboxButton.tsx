import { IconBadge } from "./IconBadge";
import { ShieldCheck } from "lucide-react";
import { useTranslation } from "react-i18next";
import { useShallow } from "zustand/react/shallow";
import { strings } from "../consts/strings";
import { countSessionAttentionInboxItems, sessionAttentionState } from "../lib/sessionAttention";
import { getSessionUnreadCount, useConversationStore } from "../stores/useConversationStore";
import { useSessionActivityStore } from "../stores/useSessionActivityStore";
import { useWorkspaceStore } from "../stores/useWorkspaceStore";
import { Button, type ButtonProps } from "@vrooli/react-component-library/Button/2";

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
    return [session?.state, session?.confidence, session?.source];
  })));
  const unreadCounts = useConversationStore(useShallow((state) => panes.map((pane) => getSessionUnreadCount(state, pane.sessionId))));
  const sessionAttentionCount = countSessionAttentionInboxItems(panes.map((pane, index) => ({
    state: sessionAttentionState(
      activity[index * 3] as Parameters<typeof sessionAttentionState>[0],
      unreadCounts[index] ?? 0,
      Number(activity[index * 3 + 1] ?? 0),
      activity[index * 3 + 2] as Parameters<typeof sessionAttentionState>[3],
    ),
    unreadCount: unreadCounts[index] ?? 0,
    manuallyUnread: pane.manuallyUnread,
  })));
  const totalCount = approvalsPendingCount + sessionAttentionCount;

  const icon = <ShieldCheck className="size-5" aria-hidden="true" />;
  return (
    <div className="relative inline-flex">
      <Button
        data-testid={testId}
        variant="ghost"
        size="icon"
        shape={shape}
        className={className}
        onClick={onOpen}
        aria-label={t(strings.sessionAttention.queueBadgeAria, {
          count: totalCount,
          approvals: approvalsPendingCount,
          sessions: sessionAttentionCount,
        })}
        title={t(strings.sessionAttention.queueTitle)}
        icon={totalCount > 0 ? <IconBadge testId={testId+"-badge"} count={totalCount}>{icon}</IconBadge> : icon}
      >{null}</Button>
    </div>
  );
}
