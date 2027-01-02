import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { formatDate, formatNumber } from "../../../i18n/format";
import { dur, monthDay } from "../../model/format";
import { landingLine, type Outlook } from "../../model/goals";
import { toDate, type IsoDate } from "../../model/time";
import { Icon } from "../../ui/Icon";
import { Sentence } from "../../ui/Sentence";

const copy = strings.observatory.goals.land;

/** "Likely lands Feb 6, 6 days after your Jan 31 target." (v4 `landSentence`). */
export function LandSentence({ outlook: o }: { outlook: Outlook }) {
  const { t } = useTranslation();
  if (!o.likely) return <>{t(copy.sayUnknown)}</>;
  const date = <b className="ldate">{monthDay(o.likely)}</b>;
  if (!o.target) return <Sentence k={copy.sayNoTarget} parts={{ date }} />;
  const n = Math.abs(o.daysEarly);
  const target = monthDay(o.target);
  const rel = !o.daysEarly
    ? t(copy.relOn, { target })
    : o.daysEarly > 0 ? t(n === 1 ? copy.relBeforeOne : copy.relBefore, { n, target }) : t(n === 1 ? copy.relAfterOne : copy.relAfter, { n, target });
  return <Sentence k={copy.say} parts={{ date, rel: <span className={o.daysEarly < 0 ? "warn" : "ok"}>{rel}</span> }} />;
}

/** The line under the sentence: what the date is measured from. */
export function LandSub({ outlook: o }: { outlook: Outlook }) {
  const { t } = useTranslation();
  const extra = o.unestimated ? ` ${t(copy.unestimated, { n: o.unestimated })}` : "";
  if (o.basis === "hours") {
    return <>{t(copy.subHours, { left: dur(o.remainingMinutes), pace: t(copy.paceValue, { h: formatNumber(o.paceMinutes / 60) }), weeks: formatNumber(o.weeksRemaining, { maximumFractionDigits: 1 }) })}{extra}</>;
  }
  if (o.basis === "milestones") return <>{t(copy.subMilestones, { n: o.remainingMilestones })}{extra}</>;
  return <>{t(copy.subNone)}</>;
}

const monthShort = (d: IsoDate) => formatDate(toDate(d), { month: "short" });

/** One timeline from today past the target: likely dot, slower-weeks band, target flag (v4 `landLine`). */
export function LandLine({ outlook: o, today }: { outlook: Outlook; today: IsoDate }) {
  const { t } = useTranslation();
  if (!o.likely || !o.cautious) return null;
  const l = landingLine({ today, likely: o.likely, cautious: o.cautious, target: o.target, daysEarly: o.daysEarly });
  const pct = (v: number) => `${v}%`;
  return (
    <div className={`land${l.late ? " late" : ""}`}>
      <div className="land-row">
        <div className="land-track" />
        <div className="land-work" style={{ width: pct(l.likely) }} />
        <div className="land-band" style={{ left: pct(l.likely), width: `calc(${pct(l.cautious)} - ${pct(l.likely)})` }} />
        <div className="land-today"><span>{t(copy.today)}</span></div>
        {l.target !== null && o.target ? (
          <div className="land-flag" style={{ left: pct(l.target) }}><span><Icon name="flag" size={12} />{t(copy.target, { date: monthDay(o.target) })}</span></div>
        ) : null}
        <div className="land-dot" style={{ left: pct(l.likely) }}><span>{t(copy.likely, { date: monthDay(o.likely) })}</span></div>
      </div>
      <div className="land-axis">{l.months.map((m) => <span key={m.date} style={{ left: pct(m.left) }}>{monthShort(m.date)}</span>)}</div>
      <div className="land-key">
        <span><i className="k-dot" />{t(copy.keyLikely)}</span>
        <span><i className="k-band" />{t(copy.keyBand, { date: monthDay(o.cautious) })}</span>
      </div>
    </div>
  );
}
