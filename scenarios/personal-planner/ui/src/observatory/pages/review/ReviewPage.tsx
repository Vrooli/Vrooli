import { useSearchParams } from "react-router-dom";
import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { ISeg } from "../../ui/ISeg";
import { CloseDay } from "./CloseDay";
import { EstimatesView } from "./EstimatesView";
import { WeekView } from "./WeekView";

const copy = strings.observatory.review;
const MODES = ["close", "week", "estimates"] as const;
type Mode = (typeof MODES)[number];
const isMode = (v: string | null): v is Mode => MODES.some((m) => m === v);

/**
 * Review ("Look back"): close the day, this week, estimates. The open tab
 * lives in the address (`?view=week`) so links and notifications can open it.
 */
export default function ReviewPage() {
  const { t } = useTranslation();
  const [params, setParams] = useSearchParams();
  const raw = params.get("view");
  const mode: Mode = isMode(raw) ? raw : "close";
  const go = (next: Mode) => setParams((p) => {
    const n = new URLSearchParams(p);
    if (next === "close") n.delete("view");
    else n.set("view", next);
    return n;
  }, { replace: true });
  return (
    <>
      <div className="rise">
        <div className="kicker">{t(copy.kicker)}</div>
        <h1 className="h-page">{t(copy.title)}</h1>
      </div>
      <ISeg
        name="review-mode"
        text
        className="rtabs"
        label={t(copy.tabsLabel)}
        value={mode}
        onChange={go}
        options={MODES.map((m) => ({ value: m, content: t(copy.tabs[m]) }))}
      />
      {mode === "close" ? <CloseDay /> : mode === "week" ? <WeekView /> : <EstimatesView />}
    </>
  );
}
