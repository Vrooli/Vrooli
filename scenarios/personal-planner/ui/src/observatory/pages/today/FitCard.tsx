import { useNavigate } from "react-router-dom";
import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { dur } from "../../model/format";
import { hm } from "../../model/time";
import type { FitKey, FitView } from "../../model/today";
import { Rich } from "../../overlays/Rich";
import { useOverlays } from "../../state/overlays";

const copy = strings.observatory.today.fit;
/** The four segments, in bar order, and the delay between their grow-in animations. */
const SEGMENT_STAGGER_MS = 120;
export const HOURS_ROUTE = "/settings/hours";
/** `.pop.fitp` is 360 px wide (observatory.css). */
const FIT_POP_WIDTH = 360;

/** "Your day fits…": the engine's fit for today as a sentence, a bar and a legend; each part opens what is in it. */
export function FitCard({ fit, now }: { fit: FitView; now: number }) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const { pop, togglePop } = useOverlays();
  const open = pop?.key.startsWith("fit:") ? pop.key.slice(4) : "";
  const goHours = () => void navigate(HOURS_ROUTE);
  const label = (k: FitKey) => t(copy.part[k]);
  return (
    <div className="glass fitcard rise" style={{ ["--i" as string]: 1 }}>
      <div className="fit-sentence">
        {fit.state === "off" ? (
          <>
            {t(copy.offBefore)}<button type="button" className="link" onClick={goHours}>{t(copy.offLink)}</button>{t(copy.offAfter)}
            {fit.planned ? <Rich k={copy.offPlanned} values={{ planned: dur(fit.planned) }} /> : null}
          </>
        ) : fit.state === "fits" ? (
          <Rich k={copy.fits} values={{ free: dur(fit.free) }} />
        ) : (
          <OverBy over={fit.overBy} />
        )}
      </div>
      <div className="fitbar">
        {fit.parts.map(({ key, minutes }, i) => (minutes > 0 ? (
          <button
            type="button"
            key={key}
            data-pop-anchor
            className={`seg2 ${key}${open === key ? " sel" : ""}`}
            style={{ flex: minutes, animationDelay: `${i * SEGMENT_STAGGER_MS}ms` }}
            aria-label={t(copy.partAria, { part: label(key), d: dur(minutes) })}
            onClick={(e) => togglePop(`fit:${key}`, e.currentTarget, { width: FIT_POP_WIDTH })}
          />
        ) : null))}
        <span className="nowm" data-t={hm(now)} style={{ left: `${fit.nowPct}%` }} />
      </div>
      <div className="fitlegend">
        {fit.parts.map(({ key, minutes }) => (
          <button type="button" key={key} data-pop-anchor className={`lg ${key}${open === key ? " sel" : ""}`} onClick={(e) => togglePop(`fit:${key}`, e.currentTarget, { width: FIT_POP_WIDTH })}>
            <i />{t(copy.legend, { part: label(key), d: dur(minutes) })}
          </button>
        ))}
        <button type="button" className="link faint hours" onClick={goHours}>
          {fit.state === "off" ? t(copy.dayOff) : t(copy.yourHours, { start: hm(fit.dayStart), end: hm(fit.dayEnd) })}
        </button>
      </div>
    </div>
  );
}

/** Stands in for the figure while the sentence is split (a private-use character). */
const OVER_SLOT = String.fromCharCode(0xe001);

/** The over-by figure is drawn in the warning colour (v4 inline style). */
function OverBy({ over }: { over: number }) {
  const { t } = useTranslation();
  const [before = "", after = ""] = t(copy.over, { over: OVER_SLOT }).split(OVER_SLOT);
  return <>{before.replace("<b>", "")}<b style={{ color: "var(--warning)" }}>{dur(over)}</b>{after.replace("</b>", "")}</>;
}
