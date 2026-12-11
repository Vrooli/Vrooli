import { useNavigate } from "react-router-dom";
import { Button } from "@vrooli/react-component-library/Button/2";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { openAgentRunReview } from "./agentRunReviewRoute";

type Props = { chatId: string; messageId: string; runId?: string };

export function AgentRunReviewButton({ chatId, messageId, runId }: Props) {
  const navigate = useNavigate();
  const { t } = useTranslation();
  if (!runId) return null;
  return <Button 
    type="button"
    variant="secondary"
    data-testid={selectors.chat.reviewAgentRunButton}
    onClick={() => openAgentRunReview(navigate, { chatId, messageId, runId })}
  >
    {t(strings.chat.composer.reviewAgentRun)}
  </Button>;
}
