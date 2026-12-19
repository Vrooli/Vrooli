import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import type { PortfolioNotice } from "../data/portfolioSync";
import { useWorkspaceNow } from "../data/today";
import { monthDay } from "../model/format";
import { civilNow } from "../model/today";
import { hm } from "../model/time";
import { Icon } from "./Icon";

const copy = strings.observatory.portfolioSync;

/**
 * One quiet line when Portfolio's rows are old or Portfolio cannot be read
 * (Inbox, Today and Calendar). The time is the workspace's; the server retries on its
 * own, so there is nothing to press.
 */
export function PortfolioLine({ notice }: { notice: PortfolioNotice | null }) {
  const { t } = useTranslation();
  const { timeZone } = useWorkspaceNow();
  if (!notice) return null;
  let text: string;
  if (notice.kind === "unavailable") text = t(copy.unavailable);
  else if (!notice.observedAt) text = t(copy.staleUnknown);
  else {
    const at = civilNow(notice.observedAt, timeZone);
    text = t(copy.stale, { when: `${monthDay(at.date)}, ${hm(at.minute)}` });
  }
  return (
    <div className="faint" role="status" style={{ display: "flex", alignItems: "center", gap: 6, fontSize: 12.5, marginTop: 6 }}>
      <Icon name="clock" size={12} />{text}
    </div>
  );
}
