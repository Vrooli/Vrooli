import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { useInboxPortfolio } from "../data/inbox";
import type { PortfolioNotice } from "../data/portfolioSync";
import { useWorkspaceNow } from "../data/today";
import { monthDay } from "../model/format";
import { civilNow } from "../model/today";
import { hm } from "../model/time";

const copy = strings.observatory.portfolioSync;

/**
 * How current Portfolio's rows are, in words. The time is the workspace's; the
 * server retries on its own, so there is nothing to press.
 */
export function usePortfolioNoticeText(notice: PortfolioNotice | null): string {
  const { t } = useTranslation();
  const { timeZone } = useWorkspaceNow();
  if (!notice) return t(copy.current);
  if (notice.kind === "unavailable") return t(copy.unavailable);
  if (!notice.observedAt) return t(copy.staleUnknown);
  const at = civilNow(notice.observedAt, timeZone);
  return t(copy.stale, { when: `${monthDay(at.date)}, ${hm(at.minute)}` });
}

/**
 * Portfolio's read status for Settings > About: up to date, old, or
 * unreachable. It belongs here, not on the normal working views.
 */
export function PortfolioStatusRow() {
  const { t } = useTranslation();
  const notice = useInboxPortfolio();
  const text = usePortfolioNoticeText(notice);
  return (
    <div className="set-row">
      <div className="lab">{t(copy.label)}<small>{text}</small></div>
    </div>
  );
}
