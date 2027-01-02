import { useMutation, useQueryClient } from "@tanstack/react-query";
import { ArrowRight, Clock3, Globe, Play, RefreshCw, Smartphone, Square } from "lucide-react";
import { useEffect, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { temporaryAndroid, surfacesKey, useSurfaces, type Surface } from "@/api/surfaces";
import { Failure, Loading, Sheet } from "@/components/Feedback";
import { useTranslation } from "@/i18n";
import { keys, type BrowserProgram, type DeviceProgram } from "./api";
import { Badge } from "./common";
import { CheckSummary } from "./CheckSettings";
import { EnvironmentSummary } from "./Environment";
import { checkNames, checks, modes } from "./journeyChecks";
import { deviceLabel, parameters, recordedFrame } from "./model";
import { androidTarget, orderOf, receiptPath, reviewRelease, runRelease, stopRelease, usePendingRelease,
  type Release, type ReleaseConsent, type ReleaseReview } from "./releases";
import { ReleaseError, Station, Steps } from "./ReleaseSteps";

interface Props {
  check:Release; web:BrowserProgram; phone:DeviceProgram; previous?:string;
}

function ReviewSheet({check,web,phone,previous,target,review,screenshots,close,confirm}:Props&{
  target:Surface;review:ReleaseReview;screenshots:boolean;close:()=>void;confirm:(consent:ReleaseConsent)=>void;
}){
  const {t,i18n}=useTranslation("workbench");
  const [phoneConsent,accept]=useState(false);
  const [priorReviewed,reconcile]=useState(false);
  const [expired,expire]=useState(review.approval.expires_at<=Date.now());
  const temporary=temporaryAndroid(target);
  const until=review.approval.expires_at;
  const {validation,environment}=check.settings;
  const ids=web.definition.nodes.map(n=>n.id);
  useEffect(()=>{
    const timer=window.setTimeout(()=>expire(true),Math.max(0,until-Date.now()));
    return ()=>window.clearTimeout(timer);
  },[until]);
  const ready=!expired&&(temporary||phoneConsent)&&(!review.reconcile_previous||priorReviewed);
  return <Sheet title={t("reviewRelease")} close={close}>
    <div className="stack wb-release-confirm">
      <strong>{check.name} · {t("version",{value:check.version})}</strong>
      <p>{t("releaseScope")}</p>
      {previous&&<div className="wb-hint stack">
        <p>{t("bothAgain")}</p>
        <Link to={receiptPath(previous)}>{t("originalReport")}</Link>
        {review.reconcile_previous&&<label className="row"><input type="checkbox" checked={priorReviewed} onChange={e=>reconcile(e.target.checked)}/>{t("reconcileRelease")}</label>}
      </div>}
      {orderOf(check).map((kind,i)=>{
        const program=kind==="browser"?web:phone;
        return <section className="stack wb-release-station" key={kind}>
          <div className="row"><Station kind={kind} number={i+1}/>
            <h3 className="grow">{program.name}</h3><small>{t("version",{value:program.version})}</small></div>
          {kind==="browser"?<>
            <small>{t("browserBoundary")}</small>
            {environment&&<EnvironmentSummary value={environment} ids={ids}/>}
            {validation&&<ul className="wb-release-checks">{checks.filter(k=>validation[k]!=="off").map(k=>
              <li key={k}>{t(checkNames[k])} · {t(modes[validation[k]])}
                {k==="effort"&&<small>{t("limitClicks")} · {validation.max_clicks} / {t("limitDistance")} · {validation.max_distance}</small>}
                {k==="prediction"&&<small>{t("limitBits")} · {validation.max_difficulty}</small>}
                {k==="accessibility"&&<small>{validation.checkpoints?.map(step=>t("selectStep",{value:ids.indexOf(step)+1})).join(" · ")}</small>}
              </li>)}</ul>}
            {validation?.lighthouse&&validation.lighthouse!=="off"&&<p className="wb-hint">{t("lhPending")}</p>}
            <small>{t(screenshots?"releaseFramesOn":"releaseFramesOff")}</small>
          </>:<>
            <strong><bdi>{target.name}</bdi> · <bdi>{deviceLabel(target.id)}</bdi></strong>
            <small>{t(temporary?"releaseTemporary":"releaseConnected",{seconds:review.device_seconds})}</small>
          </>}
          {parameters(program).length>0&&<small>{t("inputs")} · <bdi>{parameters(program).join(", ")}</bdi></small>}
          <Steps program={program} expanded/>
        </section>;
      })}
      {!!review.warnings?.length&&<ul>{review.warnings.map(warning=><li key={warning}>{warning}</li>)}</ul>}
      {!temporary&&<label className="row"><input type="checkbox" checked={phoneConsent} onChange={e=>accept(e.target.checked)}/>
        {t("releasePhoneConsent",{name:target.name})}</label>}
      <small className="row" role="status"><Clock3 size={16}/>{expired?t("releaseReviewAgain"):
        t("releaseValidUntil",{time:new Date(until).toLocaleTimeString(i18n.language,{hour:"numeric",minute:"2-digit",second:"2-digit"})})}</small>
      <div className="row wrap">
        <button className="primary grow" disabled={!ready} onClick={()=>confirm({phone_confirmed:phoneConsent,reconciled:priorReviewed})}><Play size={17}/>{t("releaseOnce")}</button>
        <button type="button" onClick={close}>{t("cancel")}</button>
      </div>
    </div>
  </Sheet>;
}

function PendingRelease({id}:{id:string}){
  const {t}=useTranslation("workbench");
  // The submit request verifies the review before a receipt exists.
  const [poll,enable]=useState(false);
  useEffect(()=>{
    const timer=window.setTimeout(()=>enable(true),400);
    return ()=>window.clearTimeout(timer);
  },[]);
  const receipt=usePendingRelease(poll?id:undefined);
  const stop=useMutation({mutationFn:()=>stopRelease(id),retry:false});
  const result=receipt.data;
  return <section className="panel stack">
    <Loading>{t(stop.isSuccess?"releaseStopping":"releaseProgress")}</Loading>
    {result&&<>
      <div className="row"><Globe size={16}/><span className="grow">{t("browser")}</span><Badge status={result.browser_status}/></div>
      <div className="row"><Smartphone size={16}/><span className="grow">{t("device")}</span><Badge status={result.device_status}/></div>
      <Link to={receiptPath(id)}>{t("releaseOpen")}</Link>
      {!result.finished_at&&<button className="danger" onClick={()=>stop.mutate()} disabled={stop.isPending||stop.isSuccess}>
        <Square size={16}/>{t("releaseStop")}
      </button>}
    </>}
    <ReleaseError error={stop.error}/>
  </section>;
}

type Fields=Record<string,string>;
export function ReleaseLaunch({check,web,phone,previous}:Props) {
  const {t}=useTranslation("workbench");
  const inventory=useSurfaces();
  const candidate=inventory.data?.surfaces.filter(androidTarget)??[];
  const [device,select]=useState("");
  const target=candidate.find(s=>s.id===device);
  const [inputs,setInputs]=useState<{browser:Fields;device:Fields}>({browser:{},device:{}});
  const [screenshots,capture]=useState(false);
  const [open,show]=useState(false);
  const [launchId,started]=useState("");
  const params={browser:parameters(web),device:parameters(phone)};
  const frames=[...new Set(phone.definition.steps.map(recordedFrame).filter(Boolean))];
  const cache=useQueryClient();
  const navigate=useNavigate();
  const temp=!!target&&temporaryAndroid(target);
  const scope={version:check.version,device_id:device,temporary:temp,
    screenshots,previous_id:previous,browser_inputs:inputs.browser,device_inputs:inputs.device};
  const review=useMutation({
    mutationFn:()=>reviewRelease(check.id,scope),retry:false,gcTime:0,
    onSuccess:()=>show(true),
  });
  const launch=useMutation({
    mutationFn:(consent:ReleaseConsent)=>{
      if(!review.data) throw new Error(t("releaseReviewAgain"));
      return runRelease(check.id,scope,review.data,consent);
    },retry:false,gcTime:0,
    onSuccess:run=>{cache.setQueryData([...keys.releases,run.id],run);},
    onSettled:()=>{
      setInputs({browser:{},device:{}});
      capture(false);
      review.reset();
      for (const key of [keys.executions,keys.runs,keys.origins,keys.releases,surfacesKey]) void cache.invalidateQueries({queryKey:key});
    },
  });
  function reset(){
    show(false);
    started("");
    review.reset();
    launch.reset();
  }
  function chooseTarget(id:string) {
    reset();
    if (device && device!==id) {
      // A new phone can observe results created by either program.
      setInputs({browser:{},device:{}});
      capture(false);
    }
    select(id);
  }
  if(launch.isPending&&launchId)return <PendingRelease id={launchId}/>;
  const fields=orderOf(check).flatMap(kind=>params[kind].map(name=>({kind,name})));
  const available=!!target&&target.driver==="idle"&&target.availability==="ready"&&target.can_control!==false;
  const ready=available&&fields.every(({kind,name})=>Object.prototype.hasOwnProperty.call(inputs[kind],name)&&!!inputs[kind][name]);
  return <>
    <section className="panel stack">
      <div><span className="eyebrow">{t("thisRun")}</span><h2>{t("releaseTarget")}</h2></div>
      <fieldset className="stack" disabled={review.isPending}>
        <div className="row">
          <select aria-label={t("releaseTarget")} value={device} className="grow" onChange={e=>chooseTarget(e.target.value)}>
            <option value="">{t("chooseDevice")}</option>
            {device&&!target&&<option value={device} disabled>{deviceLabel(device)}</option>}
            {candidate.map(s=><option value={s.id} key={s.id}>{s.name} · {temporaryAndroid(s)?s.id.slice(-8):s.id}</option>)}
          </select>
          <button className="icon" aria-label={t("refreshDevices")} onClick={()=>void inventory.refetch()} disabled={inventory.isFetching}><RefreshCw size={17}/></button>
        </div>
        {inventory.isLoading&&<Loading/>}
        <Failure error={inventory.error} retry={()=>void inventory.refetch()}/>
        {!inventory.isLoading&&!candidate.length&&<>
          <small>{t("releaseNoTarget")}</small><Link className="button" to="/devices">{t("openDevices")}</Link>
        </>}
        {device&&!available&&<small role="status" className="wb-hint">{t("releaseUnavailable")}</small>}
        {target&&<small>{t(temp?"temporaryDevice":"releasePhoneHint")}</small>}
        {frames.length>0&&<small>{t("releaseGeometry",{frames:frames.join(", ")})}</small>}
        {fields.length>0&&<p className="muted">{t("releaseTestData")}</p>}
        {fields.map(({kind,name})=><label className="field" key={kind+":"+name}><span>{t(kind)} · <bdi>{name}</bdi></span>
          <input type="text" autoComplete="off" spellCheck={false} autoCapitalize="none" maxLength={1024}
            value={Object.prototype.hasOwnProperty.call(inputs[kind],name)?inputs[kind][name]:""}
            onChange={e=>{reset();setInputs({...inputs,[kind]:{...inputs[kind],[name]:e.target.value}});}}/>
        </label>)}
        {!fields.length?<label className="row"><input type="checkbox" checked={screenshots} onChange={e=>{reset();capture(e.target.checked);}}/>
          {t("releaseScreenshots")}</label>:<small>{t("releaseFramesOff")}</small>}
        <small><CheckSummary plan={check.settings.validation}/></small>
        <button className="primary" disabled={!ready} onClick={()=>{reset();review.mutate();}}>{t("reviewRelease")}<ArrowRight size={17} className="back-arrow"/></button>
      </fieldset>
      <small>{t("releaseRunHint")}</small>
      {review.isPending&&<Loading/>}
      <ReleaseError error={review.error||launch.error}/>
      {launch.isError&&launchId&&<Link to={receiptPath(launchId)}>{t("checkRuns")}</Link>}
    </section>
    {open&&review.data&&target&&available&&<ReviewSheet check={check} web={web} phone={phone} previous={previous} target={target}
      review={review.data} screenshots={screenshots} close={reset} confirm={confirmed=>{
        show(false);
        started(review.data.approval.id);
        // Only the still-mounted editor should follow a completed run.
        launch.mutate(confirmed,{onSuccess:run=>navigate(receiptPath(run.id))});
      }}/>}
  </>;
}
