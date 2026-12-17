import { Button } from "@vrooli/react-component-library/Button/2";
import { useTranslation } from "react-i18next";
import { strings } from "../../consts/strings";
import { useApprovalsStore } from "../../stores/useApprovalsStore";
import { decisionTitle, isActionable } from "./approvalsFormat";

export function ConversationApprovals({ sessionId }: { sessionId: string }) {
  const { t } = useTranslation();
  const pending = useApprovalsStore((state) => state.pending);
  const requestOpen = useApprovalsStore((state) => state.requestOpen);
  const decisions = pending.filter((row) => row.webConsoleSessionId === sessionId && isActionable(row));
  if (!decisions.length) return null;

  return (
    <div className="max-h-32 shrink-0 overflow-y-auto border-t border-wc-default px-2" aria-live="polite">
      {decisions.map((row) => (
        <Button key={row.id} type="button" variant="secondary" size="sm"
          className="my-1 flex min-h-11 w-full justify-between gap-2"
          onClick={() => requestOpen(row.id)}>
          <span className="truncate">{decisionTitle(row)}</span>
          <span>{t(strings.approvals.bannerAction)}</span>
        </Button>
      ))}
    </div>
  );
}
