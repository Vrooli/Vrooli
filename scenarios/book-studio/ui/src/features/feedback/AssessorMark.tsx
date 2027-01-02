import { Bot } from "lucide-react";

import type { Assessor } from "../../api/studio";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";

/**
 * Marks a score or message an AI made. The operator's own carry no mark:
 * anything unmarked is theirs.
 */
export function AssessorMark({ assessor }: { assessor: Assessor | null | undefined }) {
  const { t } = useTranslation();
  if (assessor !== "ai") return null;
  return (
    <span className="assessor-mark" title={t(strings.feedback.assessedByAi)}>
      <Bot aria-hidden="true" />
      <span className="studio-visually-hidden">{t(strings.feedback.assessedByAi)}</span>
    </span>
  );
}
