import { VisualCheck } from "./VisualCheck";
import { type ComponentProps, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Accessibility, ChartSpline, ChevronDown, ClipboardCheck, Gauge, ListChecks, MousePointer2, Network, Plus, Save, Terminal, X } from "lucide-react";
import type { WorkflowDefinitionV2 } from "@vrooli/proto-types/browser-automation-studio/v1/workflows/definition_pb";
import { useTranslation } from "@/i18n";
import { Failure } from "@/components/Feedback";
import { Numeric } from "./StepControls";
import { get, send } from "./api";
import { allowsSimulation } from "./conditions";
import { nameOf } from "./model";
import { checkNames, checks, checkpoints, modes, openingRoute, presets, profileOf, stepsOnly, validChecks,
  type CheckPlan, type Mode, type Policy, type Profile } from "./journeyChecks";

const icons={accessibility:Accessibility,console:Terminal,network:Network,lighthouse:Gauge,effort:MousePointer2,prediction:ChartSpline};
const hints={accessibility:"a11yCheckHint",console:"consoleCheckHint",network:"networkCheckHint",lighthouse:"lhCheckHint",effort:"effortCheckHint",prediction:"predictionCheckHint"} as const;
type Preset=keyof typeof presets;
const presetNames=Object.keys(presets) as Preset[];
const policyKeys=Object.keys(stepsOnly) as (keyof Policy)[];
const same=(a:Policy,b:Policy)=>policyKeys.every(key=>a[key]===b[key]);
const profileKey=["workbench","check-profiles"] as const;

export function CheckSummary({plan,visual}:{plan?:CheckPlan;visual?:Mode}){
  const {t}=useTranslation("workbench");
  const count=(m:Mode)=>checks.filter(k=>plan?.[k]===m).length+Number(visual===m);
  return <>{plan||visual?t("checkPlanStatus",{block:count("block"),report:count("report")}):t("stepsOnly")}</>;
}

function ProfileChooser({value,change,canSave,visual}:{visual:boolean;value:Policy;change:(policy:Policy)=>void;canSave:boolean}){
  const {t}=useTranslation("workbench");
  const cache=useQueryClient();
  const [chosen,choose]=useState<Profile>();
  const [editing,edit]=useState(false);
  const [name,setName]=useState("");
  const profiles=useQuery({queryKey:profileKey,retry:false,queryFn:({signal})=>get<{profiles:Profile[]}>("check-profiles",signal)});
  const saved=profiles.data?.profiles??[];
  const [removing,remove]=useState(false);
  const discard=useMutation({
    mutationFn:(item:Profile)=>send<{id:string}>("check-profiles/"+encodeURIComponent(item.id),{version:item.version},"DELETE"),
    onSuccess:()=>{edit(false);remove(false);choose(undefined);void cache.invalidateQueries({queryKey:profileKey});},
  });
  const preset=presetNames.find(key=>same(presets[key],value));
  const selected=visual&&preset==="stepsOnly"?undefined:chosen && same(value,chosen.policy)?chosen.id:preset??saved.find(s=>same(s.policy,value))?.id;
  const save=useMutation({
    mutationFn:(prior?:Profile)=>send<Profile>("check-profiles",{id:prior?.id??"",version:prior?.version??0,name:name.trim(),policy:profileOf(value)},"PUT"),
    onSuccess:profile=>{
      cache.setQueryData<{profiles:Profile[]}>(profileKey,data=>({profiles:[...(data?.profiles??[]).filter(item=>item.id!==profile.id),profile]}));
      choose(profile);edit(false);
      void cache.invalidateQueries({queryKey:profileKey});
    },
  });
  const modifying=chosen && chosen.name===name.trim()?chosen:undefined;
  return <>
    <div className="row wrap wb-profile-pick">
      <label className="field grow">{t("checkProfile")}
        <select value={selected??""} onChange={e=>{
          const item=saved.find(s=>s.id===e.target.value);
          const key=presetNames.find(k=>k===e.target.value);
          save.reset();discard.reset();remove(false);choose(item);edit(false);
          if (key)change(presets[key]);else if(item)change(item.policy);
        }}>
          {!selected&&<option value="" disabled>{t("checkCustom")}</option>}
          {presetNames.map(k=><option key={k} value={k}>{t(k)}</option>)}
          {saved.map(s=><option key={s.id} value={s.id}>{s.name}</option>)}
        </select>
      </label>
      {!editing&&canSave&&<button type="button" onClick={()=>{edit(true);setName(chosen?.name??"");save.reset();remove(false);discard.reset();}}><Save size={16}/>{t("saveCheckProfile")}</button>}
    </div>
    <Failure error={profiles.error} retry={()=>void profiles.refetch()}/>
    {editing&&<div className="wb-profile-edit stack">
      <label className="field">{t("checkProfileName")}<input value={name} maxLength={60} onChange={e=>setName(e.target.value)}/></label>
      <small>{t("checkProfileScope")}</small>
      <div className="row wrap" hidden={removing}><button type="button" disabled={removing||save.isPending||!canSave||!name.trim()} onClick={()=>save.mutate(modifying)}>
        <Save size={15}/>{t(modifying?"updateProfile":"saveCheckProfile")}</button>
        <button type="button" className="ghost" disabled={save.isPending} onClick={()=>edit(false)}>{t("cancel")}</button>
        {chosen&&!removing&&<button type="button" className="ghost" onClick={()=>remove(true)}>{t("profileDelete")}</button>}
      </div>
      {chosen&&removing&&<div className="stack wb-hint">
        <p>{t("profileDeleteQuestion",{name:chosen.name})}</p>
        <div className="row wrap">
          <button type="button" className="danger" disabled={discard.isPending} onClick={()=>discard.mutate(chosen)}>{t("profileDelete")}</button>
          <button type="button" disabled={discard.isPending} onClick={()=>remove(false)}>{t("cancel")}</button>
        </div><Failure error={discard.error}/>
      </div>}
      <Failure error={save.error}/>
    </div>}
    {save.isSuccess && selected===save.data.id && <small role="status">{t("checkProfileSaved")}</small>}
  </>;
}

type Props={flow:WorkflowDefinitionV2;value?:CheckPlan;change:(plan?:CheckPlan)=>void;locked:boolean;visual?:ComponentProps<typeof VisualCheck>};
export function CheckSettings({flow,value,change,locked,visual}:Props) {
  const {t}=useTranslation("workbench");
  const [expanded,open]=useState(false);
  const enabled=allowsSimulation(flow);
  const plan=value??stepsOnly;
  const choices=expanded ? checkpoints(flow):[];
  const marker=value?.checkpoints??[];
  const route=openingRoute(flow);
  function set(policy:Policy) {
    if (checks.every(k=>policy[k]==="off")) {change(undefined);return;}
    const last=choices.at(-1);
    change({...policy,checkpoints:policy.accessibility==="off"?undefined:
      marker.length?marker:last?[last.id]:[]});
  }
  const list=marker.length?marker:[""];
  const assign=(newIds:string[])=>change({...plan,checkpoints:newIds});
  const valid=validChecks(flow,value);
  return <details className="panel wb-conditions wb-check-config" open={expanded} onToggle={e=>open(e.currentTarget.open)}>
    <summary className="row"><ListChecks size={19}/><span className="grow">{t("configureChecks")}</span>
      <small><CheckSummary plan={value} visual={visual?.choice?.mode}/></small><ChevronDown size={17}/>
    </summary>
    {expanded && <fieldset className="stack" disabled={locked}>
      {!enabled?<><p className="wb-hint">{t("conditionsUnsupported")}</p>
        {value&&<button type="button" onClick={()=>change(undefined)}>{t("stepsOnly")}</button>}</>:
      <>
        <ProfileChooser value={plan} visual={!!visual?.choice} change={policy=>{
          if (policy===stepsOnly) visual?.update();
          set(policy);
        }} canSave={!!value && valid}/>
        <small>{t("checkScopeHint")}</small>
        <div>
          <div className="wb-policy item"><ClipboardCheck size={19}/><div><strong>{t("checkStatic")}</strong><small>{t("checkRequired")}</small></div>
            <span className="pill">{t("alwaysOn")}</span>
          </div>
          {checks.map(k=>{
            const Icon=icons[k], unavailable=k==="lighthouse"&&!route;
            return <div key={k} className="wb-policy item">
              <Icon size={19}/><div><strong>{t(checkNames[k])}</strong><small>{t(unavailable?"lhRouteHint":hints[k])}</small>
                {k==="lighthouse"&&route&&<small dir="auto">{route.scenario+route.path}</small>}</div>
              <select value={plan[k]} aria-label={t(checkNames[k])} disabled={unavailable && plan[k]==="off"}
                onChange={e=>set({...plan,[k]:e.target.value})}>
                {(["block","report","off"] as const).map(m=>k==="prediction"&&m==="block"?null:
                  <option value={m} key={m} disabled={unavailable && m!=="off"}>{t(modes[m])}</option>)}
              </select>
              {plan[k]!=="off"&&k==="accessibility"&&<div className="wb-policy-extra stack">
                {list.map((id,i)=><div className="row" key={i}>
                  <label className="field grow">{t("chooseCheckpoints",{number:i+1})}
                    <select value={id} onChange={e=>assign(list.map((v,n)=>n===i?e.target.value:v))}>
                      {!choices.some(s=>s.id===id)&&<option value={id} disabled>{t("chooseOne")}</option>}
                      {choices.map(c=><option value={c.id} disabled={id!==c.id&&marker.includes(c.id)} key={c.id}>
                        {c.index+1} · {c.label||nameOf(c.kind)}
                      </option>)}
                    </select>
                  </label>
                  {list.length>1&&<button type="button" className="icon" aria-label={t("removeCheckpoint",{number:i+1})}
                      onClick={()=>assign(list.filter((_,n)=>n!==i))}><X size={15}/></button>}
                </div>)}
                {list.length<Math.min(3,choices.length)&&!list.includes("")&&<button type="button" className="ghost"
                  onClick={()=>assign([...list,""])}><Plus size={15}/>{t("moreCheckpoint")}</button>}
              </div>}
              {plan[k]!=="off"&&k==="effort"&&<div className="wb-policy-extra wb-fields">
                <Numeric label={t("limitClicks")} min={1} max={256} value={plan.max_clicks} change={n=>set({...plan,max_clicks:n})}/>
                <Numeric label={t("limitDistance")} min={1} max={100000} value={plan.max_distance} change={n=>set({...plan,max_distance:n})}/>
              </div>}
              {plan[k]!=="off"&&k==="prediction"&&<div className="wb-policy-extra">
                <Numeric label={t("limitBits")} min={0.1} step={0.1} max={20} value={plan.max_difficulty} change={n=>set({...plan,max_difficulty:n})}/>
              </div>}
            </div>;
          })}
          {visual&&<VisualCheck {...visual} labels={new Map(flow.nodes.map(n=>[n.id,n.action?.metadata?.label??""]))}/>}
        </div>
        {(value||visual?.choice)&&<small>{t("checkRetention")}</small>}
      </>}
    </fieldset>}
  </details>;
}
