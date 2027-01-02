import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "react-router-dom";
import { Pause, Pencil, Play } from "lucide-react";
import { Failure, Loading, Sheet } from "@/components/Feedback";
import { useTranslation } from "@/i18n";
import { Badge } from "./common";
import { actions, goals, priorities, jobIcons, jobKeys, jobKinds, requestReview, reviewMonitor, useExpiry, toggleJob, type Job, type JobSpec } from "./jobs";
import { clockTime, initialTiming, recurrence } from "./calendar";
import { deviceLabel } from "./model";

export function JobDetails({ spec }: { spec: JobSpec }) {
  const { t, i18n } = useTranslation("workbench");
  return <div className="stack tight">
    <strong>{spec.action ? t(actions[spec.action]) : spec.goal ? t(goals[spec.goal]) : t(jobKinds[spec.kind])}</strong>
    {spec.priority && <span>{t("releaseGoal")} · {t(priorities[spec.priority])}</span>}
    {spec.monitor_grant && <>
      <span>{t("localTarget")} · <bdi>{spec.monitor_grant.target}</bdi></span>
      <small>{t("approvedUntil",{date:new Date(spec.monitor_grant.expires_at).toLocaleString(i18n.language,{dateStyle:"medium",timeStyle:"short",timeZone:spec.timezone})})} · <bdi>{spec.timezone}</bdi></small>
    </>}
    {spec.device_id && <span>{t("device")} · <bdi>{deviceLabel(spec.device_id)}</bdi></span>}
    {spec.asset_id && <span>{t("reviewedVersion",{value:spec.version})} · <Link to={"/library?" + (spec.source === "project" ? "workflow" : spec.kind === "suite" ? "suite" : "program") + "=" + spec.asset_id}>
      {t("openCurrent")}
    </Link></span>}
    {spec.kind==="browser" && <small>{t("browserCheckPrivacy")}</small>}
    {spec.expected && <span>{t("foregroundPackage")} · <bdi>{spec.expected}</bdi></span>}
    <span>{t("maxSeconds")} · {spec.seconds}</span>
    <span>{t(spec.kind === "suite" ? "maxCases" : "maxSteps")} · {spec.steps}</span>
    <small>{t(spec.priority ? "priorityCost" : "zeroSpend")}</small>
  </div>;
}

export function JobRow({ item, available }: { item: Job; available: boolean }) {
  const latest = item.latest;
  const { t, i18n } = useTranslation("workbench");
  const navigate = useNavigate(), cache = useQueryClient();
  const [dialog, setDialog] = useState<"active"|"once">();
  const [confirm, setConfirm] = useState(false);
  const monitor = item.spec.approval === "local_observer";
  const review = useMutation({mutationFn:() => reviewMonitor(item), gcTime:0});
  const preview = review.data;
  const expired = useExpiry(preview?.approval.expires_at);
  const ready = !monitor || (!!preview && !expired && (item.spec.kind==="browser" ? !!preview.steps?.length && preview.routes.length===1 : !!preview.cases?.length && preview.routes.length === preview.cases.length));
  const change = useMutation({
    mutationFn: async (choice:"active"|"once") => {
      if (choice === "once") return requestReview(item);
      if (monitor && !item.active && (!ready || !preview || Date.now() >= preview.approval.expires_at)) throw new Error(t("checkExpired"));
      await toggleJob(item, monitor && !item.active ? preview?.approval : undefined);
    },
    onSuccess: run => {
      setDialog(undefined); void cache.invalidateQueries({queryKey:jobKeys});
      if (run) navigate("/runs?job=" + run.id);
    },
  });
  function open(next: "active"|"once") {
    setConfirm(false); change.reset(); setDialog(next);
    if (monitor) review.mutate();
  }
  const { spec } = item, Icon = jobIcons[spec.kind];
  const timing = initialTiming(spec.expression, spec.timezone);
  const cadence = recurrence(timing,spec.expression) + " " + clockTime(timing);
  const awaiting = latest && (latest.status === "pending" || latest.status === "running");
  const mutable = !item.active && !awaiting;
  const stamp = (ms: number) => new Date(ms).toLocaleString(i18n.language,{dateStyle:"short",timeStyle:"short",timeZone:spec.timezone});
  const start = monitor ? "allowMonitor" : "startReviews";
  const title = dialog === "active" ? t(start) : t("reviewOnce");
  const date = (at:number) => new Date(at).toLocaleString(i18n.language,{dateStyle:"medium",timeStyle:"short",timeZone:spec.timezone});
  return <>
    <div className="wb-schedule wb-job">
      <Link className="row" to={"/schedules?schedule=" + item.id}>
        <span className="wb-glyph"><Icon size={20}/></span>
        <span className="grow"><strong>{spec.name}</strong>
          <small>{t(monitor ? "monitor" : spec.priority ? priorities[spec.priority] : jobKinds[spec.kind])} · {t("reviewsRemaining",{value:item.remaining})}</small>
          {spec.monitor_grant && <small><bdi>{spec.monitor_grant.target}</bdi> · {t("approvedUntil",{date:date(spec.monitor_grant.expires_at)})}</small>}
          {spec.device_id && <small>{deviceLabel(spec.device_id)}</small>}
        </span>
      </Link>
      <div><strong>{cadence}</strong><small><bdi>{spec.timezone}</bdi></small></div>
      <div>
        <Badge status={item.active ? "active" : "paused"}/>
        {item.next_at > 0 && <small>{stamp(item.next_at)}</small>}
        {latest && !awaiting && <Link className="wb-result" to={"/runs?job=" + latest.id}>
          <Badge status={latest.status}/><small>{stamp(latest.due_at)}</small>
        </Link>}
      </div>
      <div className="row">
        {awaiting && <Link className="button primary" to={"/runs?job=" + latest.id}>{t(latest.status === "pending" ? "review" : "running")}</Link>}
        {mutable && !monitor && item.remaining > 0 && <button disabled={change.isPending} onClick={() => open("once")}>{t("reviewOnce")}</button>}
        {(item.active || (mutable && item.remaining > 0)) && <button className="ghost icon" aria-label={t(item.active ? "pause" : start) + " · " + spec.name}
          disabled={change.isPending || !item.active && !available} onClick={() => item.active ? change.mutate("active") : open("active")}>
          {item.active ? <Pause size={17}/> : <Play size={17}/>}
        </button>}
        {mutable && <Link className="button ghost icon" aria-label={t("edit") + " · " + spec.name} to={"/schedules?edit=" + item.id}><Pencil size={17}/></Link>}
      </div>
    </div>
    {!dialog && <Failure error={change.error}/>}
    {dialog && <Sheet title={title} close={() => setDialog(undefined)}>
      <div className="stack">
        <h3>{spec.name}</h3>
        {dialog === "active" && <p>{cadence} · <bdi>{spec.timezone}</bdi></p>}
        {monitor && <>
          {review.isPending && <Loading/>}
          <Failure error={review.error} retry={() => open("active")}/>
          {preview && <div className="wb-monitor stack tight">
            <strong>{t("localTarget")} · <bdi>{preview.target}</bdi></strong>
            {preview.steps && <>
              <strong>{t("reviewedVersion",{value:spec.version})}</strong>
              <code dir="ltr">{preview.routes[0]}</code>
              {preview.steps.map((selector,index)=><small key={index}>{t("checkVisible")} · <bdi>{selector}</bdi></small>)}
            </>}
            {preview.cases?.map((path,index) => <div key={path}><code dir="ltr">{preview.routes[index]}</code><small dir="ltr">{path}</small></div>)}
            <small>{t("firstCheck",{date:date(preview.next_at)})}</small>
            <strong>{t("approvedUntil",{date:date(preview.expires_at)})}</strong>
          </div>}
        </>}
        {monitor ? <details className="wb-details">
          <summary>{t("monitorBudget",{count:item.remaining,seconds:spec.seconds})}</summary>
          <JobDetails spec={spec}/>
          <p>{t("onFailure")} · {t(spec.failure === "pause" ? "pause" : "keepChecking")}</p>
          <p>{t("missedCheck")} · {t(spec.missed === "pause" ? "pause" : "skipCheck")}</p>
        </details> : <>
          <JobDetails spec={spec}/>
          <strong>{t("reviewsRemaining",{value:item.remaining})}</strong>
          <small>{t("onFailure")} · {t(spec.failure === "pause" ? "pause" : "nextReview")}</small>
          <small>{t("onMissed")} · {t(spec.missed === "pause" ? "pause" : "skipOnce")}</small>
        </>}
        <p>{t(monitor ? "monitorHint" : dialog === "active" ? "approvalHint" : "reserveHint")}</p>
        {monitor && expired && <button onClick={() => open("active")}>{t("checkExpired")} · {t("refresh")}</button>}
        {dialog === "active" && ready && <label className="row"><input type="checkbox" checked={confirm} onChange={e => setConfirm(e.target.checked)}/>{t(monitor ? "confirmMonitor" : "enableReviews")}</label>}
        <Failure error={change.error} retry={monitor ? () => open("active") : undefined}/>
        <button className="primary" disabled={change.isPending || !ready || (dialog === "active" && !confirm)} onClick={() => change.mutate(dialog)}>{title}</button>
      </div>
    </Sheet>}
  </>;
}
