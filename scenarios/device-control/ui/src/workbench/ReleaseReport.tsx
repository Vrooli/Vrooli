import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ExecutionStatus } from "@vrooli/proto-types/browser-automation-studio/v1/base/shared_pb";
import { ArrowRight, ArrowUpRight, ChartSpline, Globe, Pencil, RotateCcw, Smartphone, Square, Trash2 } from "lucide-react";
import { useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { Failure, Loading, Sheet } from "@/components/Feedback";
import { useTranslation } from "@/i18n";
import { getReport, keys, useOrigins, useTimeline } from "./api";
import { Badge } from "./common";
import { elapsedTime, failedTimelineEntry } from "./failure";
import { deviceLabel, targetOf } from "./model";
import { PointingModel } from "./PointingModel";
import { evidenceLink, forgetRelease, handoffLabel, orderOf, receiptPath, releasePath, revisionPath, stopRelease, useReleaseRun, useRevision, type ReleaseRun } from "./releases";
import { ReleaseError, Station, Steps } from "./ReleaseSteps";
import "./release.css";

const guidance={
  browser_failed:"releaseWebFailed",browser_incomplete:"releaseWebUnconfirmed",browser_unconfirmed:"releaseWebUnconfirmed",
  checks_blocked:"releaseBlocked",device_failed:"releaseNativeFailed",device_incomplete:"releaseNativeUnconfirmed",
  receipt_lost:"releaseReceiptLost",expired:"releaseExpired",stopped:"releaseStopped",interrupted:"releaseInterrupted",
  lease_lost:"releaseLost",device_busy:"releaseUnavailable",browser_busy:"releaseBrowserBusy",browser_unavailable:"releaseBrowserUnavailable",
  release_unconfirmed:"releaseOwnerUnconfirmed",
} as const;

function SurfaceResult({run,kind,index}:{run:ReleaseRun;kind:"browser"|"device";index:number}){
  const {t}=useTranslation("workbench");
  const ref=run.check[kind];
  const content=useRevision(ref);
  const program=content.data?.program;
  const isWeb=kind==="browser";
  const id=isWeb?run.execution_id:run.run_id;
  const status=isWeb?run.browser_status:run.device_status;
  const proof=id&&status!=="skipped"?"/runs?"+(isWeb?"execution=":"run=")+encodeURIComponent(id)+evidenceLink(run.id):"";
  const timeline=useTimeline(isWeb&&status==="failed"&&id?id:"",ExecutionStatus.FAILED);
  const receipt=useQuery({
    enabled:!isWeb&&status==="failed"&&!!id,queryKey:[...keys.runs,id],retry:false,
    queryFn:({signal})=>getReport(id??"",signal),
  });
  const failed=isWeb?failedTimelineEntry(timeline.data?.entries??[])?.nodeId:receipt.data?.summary?.steps.find(s=>s.status==="failed")?.id;
  const edit=revisionPath(ref)+evidenceLink(run.id)+(failed?"&step="+encodeURIComponent(failed):"");
  return <section className="wb-release-station stack">
    <div className="row">
      <Station number={index} kind={kind}/>
      <div className="grow">
        <h2>{program?.name??t(kind)}</h2>
        <small>{t("version",{value:ref.version})} · <bdi>{isWeb?t("browserRun"):deviceLabel(run.device_id)}</bdi></small>
      </div>
      <Badge status={status}/>
    </div>
    {content.error?<Failure error={content.error} retry={()=>void content.refetch()}/>:program&&<Steps program={program} failed={failed}/>}
    {(proof||status==="failed")&&<div className="row wrap">
      {proof&&<Link className="button" to={proof}>{t(isWeb?"browserReceipt":"deviceReceipt")}<ArrowRight size={15} className="back-arrow"/></Link>}
      {status==="failed"&&<Link className="button ghost" state={isWeb?run.check.settings:undefined} to={edit}>
        <Pencil size={15}/>{t("repair")}</Link>}
    </div>}
  </section>;
}

function BrowserMeasures({id,run}:{id:string;run:ReleaseRun}) {
  const {t,i18n}=useTranslation("workbench");
  const origins=useOrigins(id);
  const source=useRevision(run.check.browser).data?.program;
  const metrics=origins.data?.get(id)?.checks?.interaction;
  const peak=metrics?.peak;
  const nodes=source?.kind==="browser"?source.definition.nodes:[];
  const index=nodes.findIndex(n=>n.id===peak?.node_id);
  const step=nodes[index];
  const px=(value:number)=>value.toLocaleString(i18n.language,{maximumFractionDigits:0})+" CSS px";
  return <>
    <div className="stack">
      <h3 className="row"><Globe size={16}/>{t("browser")}</h3>
      {origins.isLoading?<Loading/>:origins.error?<Failure error={origins.error} retry={()=>void origins.refetch()}/>:
        metrics?<dl className="wb-measures">
          <div><dt>{t("observedClicks")}</dt><dd>{metrics.clicks}</dd></div>
          <div><dt>{t("sampledTravel")}</dt><dd><bdi>{metrics.measured_legs?px(metrics.travel):t("notEvaluated")}</bdi></dd></div>
          <div><dt>{t("endpointDistance")}</dt><dd><bdi>{metrics.legs?px(metrics.distance):t("notEvaluated")}</bdi></dd></div>
          <div><dt>{t("targetReturns")}</dt><dd>{metrics.backtracks}</dd></div>
        </dl>:<small>{t("noMousePair")}</small>}
      {run.device_effort&&<DeviceMeasures native={run.device_effort}/>}
    </div>
    {metrics&&run.check.settings.validation?.prediction==="report"&&(peak?<PointingModel peak={peak}
      target={step&&<Link className="wb-model-target" state={run.check.settings} to={revisionPath(run.check.browser)+evidenceLink(run.id)+"&step="+encodeURIComponent(step.id)}>
        {t("selectStep",{value:index+1})} · <bdi>{targetOf(step)}</bdi> <ArrowUpRight size={14}/></Link>}/>:<small>{t("noMousePair")}</small>)}
  </>;
}

function DeviceMeasures({native}:{native:NonNullable<ReleaseRun["device_effort"]>}){
  const {t,i18n}=useTranslation("workbench");
  return <div className="stack wb-phone-measures">
      <h3 className="row"><Smartphone size={16}/>{t("releaseAndroid")}</h3>
      <dl className="wb-measures">
        <div><dt>{t("releaseTaps")}</dt><dd>{native.taps}</dd></div>
        <div><dt>{t("releaseSwipes")}</dt><dd>{native.swipes}</dd></div>
        <div><dt>{t("releaseOther")}</dt><dd>{native.controls}</dd></div>
        <div><dt>{t("releaseAsserts")}</dt><dd>{native.assertions}</dd></div>
      </dl>
      {native.swipes>0&&<p>{t("releaseSwipeDistance",{value:native.displacement_px.toLocaleString(i18n.language)})}</p>}
      <small>{t("releaseMetricSource")}</small>
  </div>;
}

function Measures({run}:{run:ReleaseRun}){
  const {t}=useTranslation("workbench");
  const native=run.device_effort;
  const plan=run.check.settings.validation;
  const browser=plan&&(plan.effort!=="off"||plan.prediction!=="off")&&run.execution_id;
  if(!native&&!browser)return null;
  return <aside className="panel stack">
    <h2 className="row"><ChartSpline size={20}/>{t("releaseEffort")}</h2>
    <div className="stack wb-release-effort">
      {browser?<BrowserMeasures id={browser} run={run}/>:native&&<DeviceMeasures native={native}/>}
    </div>
  </aside>;
}

export default function ReleaseReport({id,back}:{id:string;back:string}){
  const {t,i18n}=useTranslation("workbench");
  const report=useReleaseRun(id);
  const run=report.data;
  const [deleting,ask]=useState(false);
  const cache=useQueryClient();
  const navigate=useNavigate();
  const stop=useMutation({mutationFn:()=>stopRelease(id),retry:false,onSuccess:value=>{
    cache.setQueryData([...keys.releases,id],value);
    void cache.invalidateQueries({queryKey:keys.releases});
  }});
  const remove=useMutation({mutationFn:()=>forgetRelease(id),retry:false,onSuccess:()=>{
    navigate(back,{replace:true});
    cache.removeQueries({queryKey:keys.releases});
  }});
  if(report.error)return <ReleaseError error={report.error}/>;
  if(!run)return <Loading/>;
  const reason=run.reason&&Object.prototype.hasOwnProperty.call(guidance,run.reason)?guidance[run.reason as keyof typeof guidance]:undefined;
  const [first,last]=orderOf(run.check);
  const status={browser:run.browser_status,device:run.device_status};
  const pending=!run.finished_at;
  const model=!pending&&run.browser_status==="passed"&&run.check.settings.validation?.prediction==="report";
  return <div className="stack wb-pair">
    <div className="row wrap wb-report-title">
      <div className="grow">
        <span className="eyebrow">{t("release")} · {t("version",{value:run.check.version})}</span>
        <h1>{run.check.name}</h1>
        <p className="muted">{new Date(run.started_at).toLocaleString(i18n.language)}
          {run.finished_at&&<> · {elapsedTime(run.finished_at-run.started_at,i18n.language)}</>}</p>
      </div>
      <Badge status={run.status==="stopping"?t("releaseStopping"):run.status}/>
      {pending?<button className="danger" onClick={()=>stop.mutate()} disabled={stop.isPending||run.status==="stopping"}>
        <Square size={16}/>{t("releaseStop")}</button>:
        <Link className="button primary" to={releasePath(run.check.id)+"&from="+encodeURIComponent(run.id)}>
          <RotateCcw size={16}/>{t("reviewAgain")}</Link>}
    </div>
    <ReleaseError error={stop.error}/>
    <div className={model?"wb-split wb-release-model":"wb-split"}>
      <div className="stack">
        <div className="panel stack wb-release-result">
          {reason&&<p className="wb-hint" role="status">{t(reason)}</p>}
          <SurfaceResult run={run} kind={first} index={1}/>
          <div className="wb-handoff"><span>{t(handoffLabel(status[first],status[last]))}</span></div>
          <SurfaceResult run={run} kind={last} index={2}/>
        </div>
        {run.previous_id&&<Link className="button ghost" to={receiptPath(run.previous_id)}>{t("originalReport")}<ArrowUpRight size={15}/></Link>}
        {!pending&&<details className="panel wb-details">
          <summary>{t("releaseRetention")}</summary><p>{t("releaseLifetime")}</p>
          <button className="ghost" onClick={()=>ask(true)}><Trash2 size={16}/>{t("forgetRelease")}</button>
        </details>}
      </div>
      <div className="stack">
        {run.quality&&run.execution_id&&<Link className="panel row" to={"/runs?execution="+run.execution_id+"&paired="+id}>
          <strong className="grow">{t("checks")}</strong><Badge status={run.quality}/><ArrowRight className="back-arrow" size={16}/>
        </Link>}
        {!pending&&<Measures run={run}/>}
        {pending&&<section className="panel stack"><Loading>{t("releaseProgress")}</Loading><p>{t("releaseRunHint")}</p></section>}
      </div>
    </div>
    {deleting&&<Sheet title={t("forgetRelease")} close={()=>ask(false)}>
      <div className="stack"><p>{t("forgetReleaseHint")}</p><ReleaseError error={remove.error}/>
        <button className="danger" disabled={remove.isPending} onClick={()=>remove.mutate()}>{t("forgetRelease")}</button>
        <button onClick={()=>ask(false)}>{t("cancel")}</button>
      </div>
    </Sheet>}
  </div>;
}
