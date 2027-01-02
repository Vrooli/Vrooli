import { useMutation, useQueryClient } from "@tanstack/react-query";
import { ArrowDownUp, ArrowLeft, MonitorSmartphone, Save, Trash2 } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Link, useBlocker, useNavigate, useSearchParams } from "react-router-dom";
import { Failure, Loading, Sheet } from "@/components/Feedback";
import { useTranslation } from "@/i18n";
import { keys, useLibrary, type ProgramSummary } from "./api";
import { Badge } from "./common";
import { CheckSettings } from "./CheckSettings";
import { validEnvironment } from "./conditions";
import { EnvironmentFields } from "./Environment";
import { validChecks } from "./journeyChecks";
import { incomplete, recordedFrame } from "./model";
import { newRelease, normalizeRelease, orderOf, receiptPath, releasePath, removeRelease, repairDraft, revisionPath, sameInstructions, saveRelease, useReleaseRun, useRevision, type Release, type ReleaseRun, type Revision } from "./releases";
import { ReleaseLaunch } from "./ReleaseLaunch";
import { ChangedTargets, ReleaseError, Station, Steps } from "./ReleaseSteps";
import "./release.css";

type Choice = ReturnType<typeof useRevision>;
function ProgramSelection({kind,number,selection,choices,query,choose,original}:{
  kind:ProgramSummary["kind"];number:number;selection:Revision;choices:ProgramSummary[];query:Choice;choose:(ref:Revision)=>void;
  original?:Revision;
}){
  const {t}=useTranslation("workbench");
  const program=query.data?.program;
  const options=choices.filter(p=>p.kind===kind && p.step_count>0);
  const history=query.data?.history??[];
  const newer=history[0]&&history[0].version>selection.version;
  return <section className="wb-program-selection">
    <div className="row">
      <Station kind={kind} number={number}/>
      <h2>{t(kind==="browser"?"browserProgram":"deviceProgram")}</h2>
    </div>
    <div className="wb-pair-fields">
      <select aria-label={t(kind==="browser"?"browserProgram":"deviceProgram")} value={selection.id} onChange={e=>{
        const latest=options.find(p=>p.id===e.target.value);
        choose({id:latest?.id??"",version:latest?.version??0});
      }}>
        <option value="">{t("chooseSaved")}</option>
        {selection.id&&!options.some(p=>p.id===selection.id)&&<option value={selection.id}>{program?.name??t("releaseMissing")}</option>}
        {options.map(p=><option key={p.id} value={p.id}>{p.id===selection.id&&program?program.name:p.name}</option>)}
      </select>
      <select aria-label={t(kind==="browser"?"releaseBrowserVersion":"releaseAndroidVersion")} disabled={!history.length}
        value={selection.version} onChange={e=>choose({id:selection.id,version:Number(e.target.value)})}>
        {!history.length&&<option value={selection.version}>{selection.version?t("version",{value:selection.version}):t("releaseLatest")}</option>}
        {history.map(p=><option key={p.version} value={p.version}>{t("version",{value:p.version})}</option>)}
      </select>
    </div>
    {newer&&<small>{t("releaseNewer",{value:history[0]?.version})}</small>}
    {query.isLoading&&<Loading/>}
    <Failure error={query.error} retry={()=>void query.refetch()}/>
    {program&&original&&(original.id!==program.id||original.version!==program.version)&&
      <ChangedTargets original={original} current={program}/>}
    {program ? <Steps program={program}/> : <div className="row wrap">
      <Link className="button ghost" to={"/library?new="+kind}>{t("newProgram")}</Link>
      <Link className="button ghost" to="/devices">{t("startFromRecording")}</Link>
    </div>}
  </section>;
}

function Workspace({initial,proposal,programs,prior,back}:{initial:Release;proposal?:Release;programs:ProgramSummary[];prior?:ReleaseRun;back:string}){
  const {t}=useTranslation("workbench");
  const cache=useQueryClient();
  const navigate=useNavigate();
  const [saved,commit]=useState(initial);
  const previous=prior?.id;
  const [draft,edit]=useState(proposal??initial);
  const [deleting,ask]=useState(false);
  const navigating=useRef(false);
  const changed=saved.name!==draft.name||!sameInstructions(saved,draft);
  const dirty=changed||!saved.version;
  const blocker=useBlocker(()=>changed&&!navigating.current);
  useEffect(()=>{
    if(!changed)return;
    const warn=(e:BeforeUnloadEvent)=>e.preventDefault();
    window.addEventListener("beforeunload",warn);
    return ()=>window.removeEventListener("beforeunload",warn);
  },[changed]);
  const browser=useRevision(draft.browser), device=useRevision(draft.device);
  const web=browser.data?.program, phone=device.data?.program;
  const unsized=phone?.kind==="device"&&phone.definition.steps.find(s=>(s.kind==="tap"||s.kind==="swipe")&&!recordedFrame(s));
  const settingsValid=web?.kind==="browser"&&validChecks(web.definition,draft.settings.validation)&&validEnvironment(web.definition,draft.settings.environment);
  const ready=settingsValid&&phone?.kind==="device"&&!unsized&&!!draft.name.trim();
  const incompleteSteps=web&&phone&&(incomplete(web).length>0||incomplete(phone).length>0);
  const save=useMutation({
    mutationFn:()=>saveRelease(draft), retry:false,
    onSuccess:check=>{
      commit(check);edit(check);
      cache.setQueryData<NonNullable<ReturnType<typeof useLibrary>["data"]>>(keys.library,old=>
        old?{...old,releases:[check,...(old.releases??[]).filter(item=>item.id!==check.id)]}:old);
      if(!saved.id||proposal){
        navigating.current=true;
        navigate(releasePath(check.id)+(previous?"&from="+encodeURIComponent(previous):""),{replace:true});
      }
      void cache.invalidateQueries({queryKey:keys.library});
    },
  });
  const remove=useMutation({mutationFn:()=>removeRelease(saved),retry:false,onSuccess:()=>{
    navigating.current=true;
    navigate("/library?scope=releaseChecks",{replace:true});
    void cache.invalidateQueries({queryKey:keys.library});
    cache.removeQueries({queryKey:keys.releases});
  }});
  function update(patch:Partial<Release>){
    save.reset();
    edit({...draft,...patch});
  }
  function discard(){
    if(proposal&&previous){
      navigating.current=true;
      navigate(releasePath(saved.id)+"&from="+encodeURIComponent(previous),{replace:true});
      return;
    }
    edit(saved);
    save.reset();
  }
  function select(kind:ProgramSummary["kind"],ref:Revision){
    // Checkpoint IDs and network interruptions belong to the selected browser revision.
    const settings=kind==="browser"&&ref.id!==draft.browser.id?{...draft.settings,validation:draft.settings.validation?
      {...draft.settings.validation,checkpoints:undefined}:undefined,environment:undefined}:draft.settings;
    update({[kind]:ref,settings});
  }
  const [first,last]=orderOf(draft);
  const part=(kind:ProgramSummary["kind"],index:number)=><ProgramSelection key={kind} kind={kind} number={index}
    query={kind==="browser"?browser:device} selection={draft[kind]} choices={programs} choose={ref=>select(kind,ref)} original={prior?.check[kind]}/>;
  return <div className="stack wb-pair">
    <div className="row wrap">
      <Link className="button ghost" to={back}><ArrowLeft size={16} className="back-arrow"/>{t("library")}</Link>
      {saved.version>0&&<Badge status={t("version",{value:saved.version})}/>}
      {changed&&<small>{t("unsaved")}</small>}
      <div className="grow"/>
      {saved.id&&<button className="ghost" disabled={save.isPending} onClick={()=>ask(true)}><Trash2 size={15}/>{t("removeRelease")}</button>}
    </div>
    <div className="wb-split">
      <div className="stack">
        <div><h1>{t(saved.id?"release":"newRelease")}</h1><p className="muted">{t("releaseIntro")}</p></div>
        <fieldset disabled={save.isPending} className="panel stack wb-pair-sequence">
          <label className="field">{t("releaseName")}
            <input value={draft.name} placeholder={t("releaseExample")} maxLength={80} onChange={e=>update({name:e.target.value})}/>
          </label>
          {part(first,1)}
          <div className="wb-pair-swap">
            <button type="button" onClick={()=>update({device_first:!draft.device_first})}><ArrowDownUp size={16}/>{t("reverseOrder")}</button>
          </div>
          {part(last,2)}
        </fieldset>
        {web?.kind==="browser"&&<>
          <CheckSettings flow={web.definition} value={draft.settings.validation} locked={save.isPending}
            change={validation=>update({settings:{...draft.settings,validation}})}/>
          <EnvironmentFields flow={web.definition} value={draft.settings.environment} saved locked={save.isPending}
            change={environment=>update({settings:{...draft.settings,environment}})}/>
        </>}
      </div>
      <div className="stack wb-release-side">
        {prior&&<div className="stack">
          <Link className="button" to={receiptPath(prior.id)}>{t("originalReport")} · {t("version",{value:prior.check.version})}</Link>
          {proposal&&changed&&<p role="status" className="wb-hint">{t("releaseRepairDraft")}</p>}
          {prior.check.version!==saved.version&&<>
            <small>{t("releaseRevised",{prior:prior.check.version,current:saved.version})}</small>
            {!changed&&!sameInstructions(saved,prior.check)&&<button type="button" onClick={()=>{
              const {browser,device,device_first,settings}=normalizeRelease(prior.check);
              update({browser,device,device_first,settings});
            }}>{t("releaseRestore")}</button>}
          </>}
        </div>}
        {dirty||web?.kind!=="browser"||phone?.kind!=="device" ?
          <section className="wb-hero stack">
            <MonitorSmartphone size={30} aria-hidden/>
            <h2>{t("releasePin")}</h2>
            <p>{t("releasePinHint")}</p>
            <small>{t(draft.device_first?"deviceToBrowser":"browserToDevice")}</small>
            {web&&phone&&!draft.name.trim()&&<small>{t("releaseNeedsName")}</small>}
            <button disabled={!ready||!!incompleteSteps||save.isPending} onClick={()=>save.mutate()}><Save size={17}/>{t("saveRelease")}</button>
            {changed&&saved.id&&<button className="ghost" onClick={discard}>{t("discard")}</button>}
          </section> : <ReleaseLaunch check={saved} web={web} phone={phone} previous={previous}/>}
        {unsized?<p className="wb-hint">{t("releaseSizeNeeded")} <Link to={revisionPath(draft.device)+"&step="+encodeURIComponent(unsized.id)}>{t("openPinned")}</Link></p>:
          incompleteSteps&&<p className="wb-hint">{t("releaseIncomplete")}</p>}
        {web&&!settingsValid&&<p className="wb-hint">{t("releaseSettingsInvalid")}</p>}
        <ReleaseError error={save.error}/>
        {save.isError&&<Link className="button" to="/library?scope=releaseChecks">{t("openCurrent")}</Link>}
      </div>
    </div>
    {deleting&&<Sheet title={t("removeRelease")} close={()=>ask(false)}>
      <div className="stack"><strong>{saved.name}</strong><p>{t("removeReleaseHint")}</p>
        <ReleaseError error={remove.error}/>
        <button className="danger" disabled={remove.isPending} onClick={()=>remove.mutate()}>{t("removeRelease")}</button>
        <button onClick={()=>ask(false)}>{t("cancel")}</button>
      </div>
    </Sheet>}
    {blocker.state==="blocked"&&<Sheet title={t("unsaved")} close={()=>blocker.reset()}>
      <div className="stack"><p>{t("leaveWarning")}</p>
        <button className="primary" onClick={()=>blocker.reset()}>{t("keepEditing")}</button>
        <button className="danger" onClick={()=>blocker.proceed()}>{t("discard")}</button>
      </div>
    </Sheet>}
  </div>;
}

export default function ReleaseEditor(){
  const {t}=useTranslation("workbench");
  const [params]=useSearchParams();
  const library=useLibrary();
  const previous=params.get("from")??undefined;
  const prior=useReleaseRun(previous);
  const id=params.get("release");
  const back=new URLSearchParams(params);
  for(const k of ["release","browser","device","rev","from"])back.delete(k);
  const path="/library"+(back.size?"?"+back.toString():"");
  if(!library.data)return library.error?<Failure error={library.error} retry={()=>void library.refetch()}/>:<Loading/>;
  const item=id==="new"?newRelease(params):library.data.releases?.find(check=>check.id===id);
  if(!item&&library.isFetching)return <Loading/>;
  if (!item) return <div className="stack"><Link className="button ghost" to={path}>{t("library")}</Link><p>{t("releaseMissing")}</p></div>;
  if(previous&&prior.isLoading)return <Loading/>;
  if(previous&&(!prior.data||prior.data.check.id!==id||!prior.data.finished_at))return <div className="stack">
    <Link className="button ghost" to={releasePath(item.id)}>{t("openCurrent")}</Link>
    {prior.error?<ReleaseError error={prior.error}/>:<p>{t("releaseMissing")}</p>}
  </div>;
  return <Workspace initial={normalizeRelease(item)} proposal={repairDraft(item,prior.data?.check,params)}
    programs={library.data.programs} back={path} prior={prior.data}/>;
}
