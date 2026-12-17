import { IconBadge } from "./IconBadge";
import { ShieldCheck } from "lucide-react";
import { useTranslation } from "react-i18next";
import { strings } from "../consts/strings";
import { useAttentionInboxCounts } from "../hooks/useAttentionInboxCounts";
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
  const { totalCount, sessionAttentionCount } = useAttentionInboxCounts(approvalsPendingCount);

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
