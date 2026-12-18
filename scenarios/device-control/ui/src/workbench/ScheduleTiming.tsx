import { useMemo } from "react";
import { useTranslation } from "@/i18n";
import { clockTime, dayLabel, preview, recurrence, weekdays, type Timing } from "./calendar";
import { TimeZoneField } from "./TimeZoneField";

interface TimingProps { timing: Timing; expression: string }

export function TimingFields({ timing, setTiming }: Pick<TimingProps,"timing"> & {
  setTiming: (value: Timing) => void;
}) {
  const { t, i18n } = useTranslation("workbench");
  return <div className="panel stack">
    <h3 className="row"><span className="pill">2</span>{t("timingTitle")}</h3>
    <div className="wb-fields">
      <label className="field">{t("repeat")}
        <select value={timing.cadence} onChange={e => {
          const cadence = e.target.value;
          if (cadence === "daily" || cadence === "weekdays" || cadence === "weekends" || cadence === "weekly" || cadence === "hourly") setTiming({ ...timing, time:timing.time || "09:00", cadence });
        }}>
          <option value="hourly">{t("hourly")}</option>
          <option value="weekdays">{t("weekdays")}</option>
          <option value="weekends">{t("weekends")}</option>
          <option value="daily">{t("daily")}</option>
          <option value="weekly">{t("weekly", { day: dayLabel(timing.weekday, i18n.language) })}</option>
        </select>
      </label>
      {timing.cadence==="hourly" ? <label className="field">{t("minuteWithinHour")}
        <select value={timing.time.slice(-2)} onChange={e=>setTiming({...timing,time:timing.time.slice(0,3)+e.target.value})}>
          {Array.from({length:60},(_,i)=>String(i).padStart(2,"0")).map(m=><option key={m} value={m}>{m}</option>)}
        </select>
      </label> : <label className="field">{t("localTime")}
        <input required type="time" value={timing.time} onChange={e => setTiming({ ...timing, time: e.target.value })} />
      </label>}
    </div>
    {timing.cadence === "weekly" && <label className="field">{t("weekday")}
      <select value={timing.weekday} onChange={e => setTiming({ ...timing, weekday: Number(e.target.value) })}>
        {weekdays.map(d => <option key={d} value={d}>{dayLabel(d, i18n.language)}</option>)}
      </select>
    </label>}
    <TimeZoneField zone={timing.zone} change={zone => setTiming({...timing, zone})} />
  </div>;
}

export function TimingPreview({ timing, expression, title, limit = 3, days }: TimingProps & { title: string; limit?: number; days?:number }) {
  const { t, i18n } = useTranslation("workbench");
  const upcoming = useMemo(() => preview(timing).filter(d => !days || d.getTime() < Date.now() + days * 86_400_000).slice(0,limit), [timing,limit,days]);
  return <>
    <p className="eyebrow">{t("schedulePreview")}</p>
    <div className="wb-hero stack tight">
      <span className="eyebrow">{recurrence(timing, expression)}</span>
      <span className="wb-time">{timing.cadence !== "custom" ? clockTime(timing) : timing.zone}</span>
      <h3>{title || t("chooseWorkflow")}</h3>
      <span>{timing.zone}</span>
    </div>
    {!upcoming.length && timing.cadence !== "custom" && !!timing.time && <small>{t("timeZoneUnavailable")}</small>}
    {!!upcoming.length && <section>
      <h3>{t("upcomingTimes")}</h3>
      {upcoming.map(date => <div key={date.toISOString()} className="item row">
        <span className="wb-dot" /><span className="grow">{date.toLocaleDateString(i18n.language, {
          weekday: "short", month: "short", day: "numeric", timeZone: timing.zone,
        })}</span>
        <strong>{date.toLocaleTimeString(i18n.language, { hour: "2-digit", minute: "2-digit", hour12: false, timeZone: timing.zone })}</strong>
      </div>)}
    </section>}
  </>;
}
