import { useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { Archive, CalendarClock, ChevronLeft, ChevronRight, Plus } from "lucide-react";
import { Failure, Loading } from "@/components/Feedback";
import { useTranslation } from "@/i18n";
import { dayStart, machineZone } from "./calendar";
import { JobForm } from "./JobForm";
import { JobRow } from "./JobDetails";
import { isJobKind, jobKinds, useJobs, type ArchivedSchedule, type Job } from "./jobs";

function Agenda({ focus, jobs, archived, available }: { focus?: string; jobs: Job[]; archived:ArchivedSchedule[]; available: boolean }) {
  const { t, i18n } = useTranslation("workbench");
  const [week, setWeek] = useState(0);
  const [day, setDay] = useState<number>();
  const [filter, setFilter] = useState("all");
  const now = new Date();
  const start = dayStart(now, week * 7);
  const days = Array.from({ length: 7 }, (_, i) => dayStart(start, i));
  const activeJobs = jobs.filter(job => job.active);
  const activeCount = activeJobs.length, total = jobs.length;
  const dates: {id:string; day:number}[] = [];
  for (const job of activeJobs) {
    for (const when of job.upcoming ?? []) dates.push({id:job.id,day:dayStart(new Date(when)).getTime()});
  }
  const next = activeJobs.filter(job => job.next_at >= now.getTime()).sort((a,b) => a.next_at - b.next_at)[0];
  const nextDate = next && new Date(next.next_at);
  const matches = (id:string, enabled:boolean) => (!focus || id === focus) && (filter === "all" || (filter === "active") === enabled) &&
    (!day || dates.some(d => d.id === id && d.day === day));
  const history = archived.filter(row=>focus ? row.id===focus : !day && filter==="all");
  const reviewed = jobs.filter(item => matches(item.id,item.active));
  const stamp = (date: Date) => date.toLocaleDateString(i18n.language, { month: "short", day: "numeric" });
  const picker = (n: number) => { setWeek(week + n); setDay(undefined); };
  return <div className="stack">
    {!focus && <section className="wb-hero wb-calendar">
      <div className="stack tight">
        <span className="eyebrow">{t("upcoming")}</span>
        {next && nextDate ? <>
          <div className="row"><span className="wb-time">{nextDate.toLocaleTimeString(i18n.language, { hour: "2-digit", minute: "2-digit", hour12: false })}</span>
            {dayStart(nextDate).getTime() === dayStart(now).getTime() ? t("today") : stamp(nextDate)}</div>
          <h3>{next.spec.name}</h3><span>{t(jobKinds[next.spec.kind])} · {t(next.spec.approval === "local_observer" ? "monitor" : "approvalEach")} · {machineZone()}</span>
        </> : <><h2>{t("noUpcoming")}</h2><p>{t("pausedHint")}</p></>}
      </div>
      <div className="stack tight">
        <div className="row"><strong className="grow">{stamp(start)} – {stamp(dayStart(start, 6))}</strong>
          <button className="ghost icon" disabled={!week} aria-label={t("previousWeek")} onClick={() => picker(-1)}><ChevronLeft className="back-arrow" size={17} /></button>
          <button className="ghost icon" aria-label={t("nextWeek")} onClick={() => picker(1)}><ChevronRight className="back-arrow" size={17} /></button>
        </div>
        <div className="wb-week">
          {days.map(date => {
            const ms = date.getTime();
            const count = dates.filter(d => d.day === ms).length;
            return <button key={ms} aria-pressed={day === ms} data-today={!day && dayStart(now).getTime() === ms}
              onClick={() => setDay(day === ms ? undefined : ms)} aria-label={date.toLocaleDateString(i18n.language) + " · " + String(count)}>
              <span>{date.toLocaleDateString(i18n.language, { weekday: "short" })}</span>
              <strong>{date.getDate()}</strong>
              <span className="wb-dots">{Array.from({ length: Math.min(count, 3) }, (_, i) => <span key={i} className="wb-dot" />)}</span>
            </button>;
          })}
        </div>
        <span>{t("calendarZone", {zone: machineZone()})}</span>
      </div>
    </section>}
    {reviewed.length > 0 && !available && <p className="wb-hint">{t("schedulerOffline")}</p>}
    <div className="row wrap wb-agenda-tools">
      <h2 className="grow">{focus ? t("scheduleFilter") : day ? stamp(new Date(day)) : t("allSchedules")}</h2>
      {focus ? <Link className="button" to="/schedules">{t("showSchedules")}</Link> : <div className="segments">
        {(["all", "active", "paused"] as const).map(k => <button key={k} className="ghost" aria-pressed={filter === k}
          onClick={() => {setFilter(k); setDay(undefined);}}>
          {t(k)} {k === "all" ? total : k === "active" ? activeCount : total - activeCount}
        </button>)}
      </div>}
    </div>
    <div className="panel wb-list">
      {reviewed.map(item => <JobRow key={item.id + "-" + String(item.revision)} item={item} available={available}/>)}
      {!history.length && !reviewed.length && focus && <div className="blank">{t("noSchedule")}</div>}
      {!history.length && !reviewed.length && !focus && <div className="blank"><CalendarClock size={27} /><h2>{t(total ? "noMatches" : "noSchedules")}</h2>
        {total ? <button onClick={() => { setDay(undefined); setFilter("all"); }}>{t("clear")}</button> :
          <Link className="button" to="/schedules?new=1"><Plus size={17} />{t("newSchedule")}</Link>}
      </div>}
    </div>
    {!!history.length && <section className="panel stack">
      <h3 className="row"><Archive size={17}/>{t("archivedChecks")}</h3>
      <p>{t("archivePolicy")}</p>
      {history.map(row=><div key={row.id} className="item row wrap">
        <div className="grow stack tight"><strong dir="auto">{row.name}</strong><small dir="ltr">{row.expression} · {row.timezone}</small></div>
        <Link className="button" to={"/schedules?new=1&archive="+encodeURIComponent(row.id)}>{t("reviewAsNew")}</Link>
      </div>)}
    </section>}
  </div>;
}

export default function Schedules() {
  const { t } = useTranslation("workbench");
  const [params] = useSearchParams();
  const create = params.has("new"), edit = params.get("edit");
  const archive=params.get("archive");
  const list = useJobs(!create || !!archive);
  const kind = params.get("type") ?? "browser";
  if (create && !archive && isJobKind(kind)) return <JobForm kind={kind} key={params.toString()}
    asset={params.get("asset") ?? undefined} version={params.has("version") ? Number(params.get("version")) : undefined}/>;
  if (edit || create) {
    if (list.isLoading) return <Loading/>;
    if (list.error) return <Failure error={list.error} retry={()=>void list.refetch()}/>;
    const linked = list.data?.jobs.find(item => item.id === edit);
    if (linked && !linked.active) return <JobForm key={linked.id} kind={linked.spec.kind} existing={linked}/>;
    const prior = list.data?.archived?.find(row=>row.id===archive);
    if (prior && create) return <JobForm key={prior.id} kind="browser" asset={prior.workflow_id} archived={prior}/>;
    return <div className="panel blank"><h2>{t(linked ? "pauseFirst" : "notAvailable")}</h2>
      <Link className="button" to="/schedules">{t("back")}</Link></div>;
  }
  return <>
    <div className="row headline wb-agenda-head">
      <div className="grow"><h1>{t("schedules")}</h1><p>{t("scheduleIntro")}</p></div>
      <Link className="button primary" to="/schedules?new=1"><Plus size={16} />{t("newSchedule")}</Link>
    </div>
    {list.isLoading && <Loading />}<Failure error={list.error} retry={() => void list.refetch()} />
    {list.data && <Agenda key={params.get("schedule")} jobs={list.data.jobs} archived={list.data.archived ?? []}
      available={list.data.available} focus={params.get("schedule") ?? undefined}/>}
  </>;
}
