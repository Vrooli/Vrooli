import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { CalendarClock, CheckCircle, Play, RefreshCw, ShieldCheck } from "lucide-react";
import { Failure, Loading } from "@/components/Feedback";
import { useTranslation } from "@/i18n";
import { Badge } from "./common";
import { elapsedTime } from "./failure";
import { PriorityOptions, PriorityOutcome } from "./JobPriority";
import { JobDetails } from "./JobDetails";
import { NativeEvidence, NativeSteps } from "./NativeReport";
import { RunID } from "./RunFailure";
import { useExpiry, actions, cancellationMicros, priorities, decideJob, goals, jobKeys, jobKinds, reasons, reportJob, reviewJob, type JobRun } from "./jobs";

function Decision({run}: {run: JobRun}) {
  const { t, i18n } = useTranslation("workbench");
  const cache = useQueryClient();
  const [confirmed, confirm] = useState(false), [skill, attest] = useState(false);
  const [recommend, setRecommend] = useState(false);
  const check = useMutation({mutationFn: () => reviewJob(run.id), gcTime:0});
  const approval = check.data?.approval, needsSkill = run.spec.kind === "goal";
  const priority = check.data?.priority;
  const valid = !run.spec.priority || !!(priority && priority.routes.length === check.data?.cases?.length && (!recommend || priority.digest && !priority.reason));
  const expired = useExpiry(run.expires_at);
  const refresh = useExpiry(approval?.expires_at);
  const decision = useMutation({
    mutationFn: (approve:boolean) => {
      if (approve && (!approval || !confirmed || !valid || (needsSkill && !skill) || expired || refresh || Date.now() >= approval.expires_at)) {
        throw new Error(t("checkExpired"));
      }
      return decideJob(run.id, approve ? approval : undefined, approve && skill, approve && priority ? {
        method: recommend ? "recommend" : "all", digest:priority.digest, cancel_at_micros:recommend ? cancellationMicros : 0,
      } : undefined);
    },
    onSuccess: value => cache.setQueryData([...jobKeys,run.id],value),
    onSettled: () => { check.reset(); void cache.invalidateQueries({queryKey:jobKeys}); },
    gcTime:0,
  });
  const busy = decision.isPending || check.isPending;
  const steps = check.data?.cases ?? check.data?.steps ?? [];
  function describe(value: string) {
    if(run.spec.kind==="browser")return t("checkVisible")+" · "+value;
    if (value === "home" || value === "back" || value === "screenshot") return t(actions[value]);
    if (value === "return_home" || value === "open_wifi_settings" || value === "open_display_settings" || value === "open_accessibility_settings") return t(goals[value]);
    if (value === "wait") return t("wait");
    return run.spec.kind !== "suite" ? t("verifyApp", {app:value}) : value;
  }
  return <section className="panel stack">
    <h2>{t("review")}</h2>
    <p>{expired ? t("jobMissed") : t("reviewBy", {time:new Date(run.expires_at).toLocaleString(i18n.language,{dateStyle:"medium",timeStyle:"short"})})}</p>
    {priority ? <details className="wb-details">
      <summary>{t("limitsTitle")}</summary>
      <JobDetails spec={run.spec}/>
    </details> : <JobDetails spec={run.spec}/>}
    {needsSkill && <p className="wb-hint">{t("localGoalOnly")}</p>}
    {check.data?.reason && <p className="wb-hint" role="status">{t(reasons[check.data.reason])}</p>}
    {check.isPending && <Loading/>}
    <Failure error={check.error}/>
    <Failure error={decision.error}/>
    {approval && !refresh && !expired && <>
      {run.spec.kind==="browser" && <div className="wb-monitor"><strong>{t("checkPage")}</strong>
        <div dir="ltr">{check.data?.target}{check.data?.routes?.[0]}</div></div>}
      {priority ? <PriorityOptions preview={priority} cases={steps} recommend={recommend} busy={busy}
        change={choice => {setRecommend(choice);confirm(false);}}/> : <div>{steps.map((step,i) => <div className="item row" key={i}>
        <span className="pill">{i + 1}</span><span className="grow wb-report-step"><bdi>{describe(step)}</bdi></span>
      </div>)}</div>}
      {needsSkill && <label className="row">
        <input type="checkbox" checked={skill} disabled={busy} onChange={e => attest(e.target.checked)}/>{t("skillAvailable")}
      </label>}
      <label className="row">
        <input type="checkbox" checked={confirmed} disabled={busy} onChange={e => confirm(e.target.checked)}/>{t(recommend ? "confirmMetered" : "confirm")}
      </label>
    </>}
    {refresh && !expired && <p className="wb-hint" role="status">{t("checkExpired")}</p>}
    {decision.isPending && <p role="status">{t(decision.variables ? "running" : "declinePending")}</p>}
    <div className="row wrap">
      {!expired && (!approval || refresh ? <button className="primary" disabled={busy} onClick={() => {
        confirm(false); attest(false); setRecommend(false); decision.reset(); check.mutate();
      }}><RefreshCw size={17}/>{t("checkAvailability")}</button> :
        <button className="primary" disabled={busy || !confirmed || !valid || !steps.length || (needsSkill && !skill)} onClick={() => decision.mutate(true)}>
          <Play size={17}/>{t(priority ? recommend ? "approveMetered" : "localOnly" : "approveOne")}
        </button>)}
      <button disabled={busy} onClick={() => decision.mutate(false)}>{t(expired ? "closeReview" : "decline")}</button>
    </div>
  </section>;
}

export function JobReport({ id }: { id: string }) {
  const { t, i18n } = useTranslation("workbench");
  const report = useQuery({
    queryKey:[...jobKeys,id], queryFn:({signal}) => reportJob(id,signal), retry:false,
    refetchInterval:q => q.state.data?.status === "running" ? 2000 : q.state.data?.status === "pending" ? 30_000 : false,
  });
  const run = report.data;
  if (!run) return report.error ? <Failure error={report.error} retry={() => void report.refetch()}/> : <Loading/>;
  const {spec, result} = run;
  const pending = run.status === "pending";
  const date = (ms:number) => new Date(ms).toLocaleString(i18n.language,{dateStyle:"medium",timeStyle:"medium",timeZone:spec.timezone});
  return <>
    <div className="row wrap wb-report-title">
      <div className="grow"><h1>{spec.name}</h1><p className="muted">{t(jobKinds[spec.kind])}{spec.priority && <> · {t(priorities[spec.priority])}</>}</p></div>
      <Link className="button" to={"/schedules?schedule=" + encodeURIComponent(run.job_id)}><CalendarClock size={16}/>{t("schedule")}</Link>
    </div>
    <div className="wb-split">
      {pending ? <Decision run={run}/> : <section className="panel stack">
        <h2>{t("timeline")}</h2>
        {result.reason && <p role="status" className="wb-hint">{t(result.reason === "missed" && spec.monitor_grant ? "monitorMissed" : reasons[result.reason])}</p>}
        {run.status === "unconfirmed" && <p>{t("uncertainHint")}</p>}
        {run.status === "running" && <Loading/>}
        {spec.priority && <PriorityOutcome run={run}/>}
        {result.verified && <strong className="row"><CheckCircle size={17}/>{t(spec.kind === "browser" ? "browserCheckVerified" : spec.kind === "suite" ? "suiteVerified" : "goalVerified")}</strong>}
        {(result.target || spec.monitor_grant) && <span>{t(spec.kind==="browser"?"checkPage":"localTarget")} · <bdi>{result.target || spec.monitor_grant?.target}{spec.kind==="browser" && result.routes?.[0]}</bdi></span>}
        {result.summary && <NativeSteps summary={result.summary} running={run.status === "running"}/>}
        {spec.kind==="browser" && result.execution_id && <Link className="button" to={"/runs?execution="+encodeURIComponent(result.execution_id)+"&occurrence="+encodeURIComponent(run.id)}>{t("browserReceipt")}</Link>}
        {result.cases?.map((path,index) => <div className="item row" key={path}><span className="grow wb-report-step">
          {result.routes?.[index] && <strong><bdi>{result.routes[index]}</bdi></strong>}
          <bdi>{path}</bdi>
        </span></div>)}
        {result.attempts !== undefined && <small>{t("attempts")} · {result.attempts}</small>}
        <div className="stack tight">
          {!!run.started_at && (!run.finished_at || date(run.started_at)!==date(run.finished_at)) && <small>{t("started")} · {date(run.started_at)}</small>}
          {!!run.finished_at && <small>{t("finished")} · {date(run.finished_at)}</small>}
        </div>
        <details className="wb-details"><summary>{t("limitsTitle")}</summary>
          <JobDetails spec={spec}/>
        </details>
      </section>}
      <aside className="stack">
        <div className="wb-hero stack">
          <strong className="row"><ShieldCheck size={18}/>{t(spec.monitor_grant ? "monitor" : "approvalEach")}</strong>
          <div><Badge status={pending ? "needsReview" : run.status}/></div>
          <strong>{new Date(run.due_at).toLocaleString(i18n.language,{dateStyle:"medium",timeStyle:"short", timeZone:spec.timezone})}</strong>
          <span><bdi>{spec.timezone}</bdi></span>
          {run.started_at && run.finished_at && run.finished_at > run.started_at ? <span>{elapsedTime(run.finished_at-run.started_at,i18n.language)}</span> : null}
        </div>
        {result.summary && <NativeEvidence summary={result.summary}/>}
        <details className="panel wb-details"><summary>{t("diagnostics")}</summary>
          <RunID id={result.execution_id ?? run.id}/>
          {result.planner && <>
            <small>{t("agentRecommendation")}</small>
            {result.planner.execution_id && <RunID id={result.planner.execution_id}/>}
            <code className="wb-report-step" dir="ltr">{result.planner.digest}</code>
          </>}
          {spec.device_id && <div className="wb-report-step"><small>{t("device")}</small><code dir="ltr">{spec.device_id}</code></div>}
          {spec.digest && <div className="wb-report-step"><small>{t("sourceDigest")}</small><code dir="ltr">{spec.digest}</code></div>}
        </details>
      </aside>
    </div>
  </>;
}
