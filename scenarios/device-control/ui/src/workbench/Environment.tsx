import { useMemo, useState } from "react";
import { allowsSimulation, interruptSteps, needsPhone, networks, validEnvironment } from "./conditions";
import { BrowserNetworkMode as Mode } from "@vrooli/proto-types/browser-automation-studio/v1/base/browser_profile_pb";
import type { WorkflowDefinitionV2 } from "@vrooli/proto-types/browser-automation-studio/v1/workflows/definition_pb";
import { ChevronDown, SlidersHorizontal } from "lucide-react";
import { useTranslation } from "@/i18n";
import type { BrowserEnvironment } from "./api";
import { TimeZoneField } from "./TimeZoneField";

const viewports = [
  [1440,900,"desktop"], [1280,720,"desktop"], [768,1024,"tabletSize"],
  [390,844,"mobile"], [320,640,"mobile"],
] as const;
const locales = ["en-US","en-GB","es-ES","es-MX","fr-FR","de-DE","pt-BR","ja-JP","ko-KR","zh-CN","zh-TW","ar-EG","he-IL","hi-IN"];
const viewport = (width:number,height:number) => String(width)+" × "+String(height);

export function EnvironmentSummary({value,ids}:{value:BrowserEnvironment; ids:(string|undefined)[]}) {
  const {t}=useTranslation("workbench");
  const f=value.fingerprint, s=value.simulation;
  const label=networks.find(([id])=>id===s.network)?.[1];
  const off=ids.indexOf(s.offlineNodeId),on=ids.indexOf(s.onlineNodeId);
  const values=[
    f?.viewportWidth && f.viewportHeight && viewport(f.viewportWidth,f.viewportHeight),
    f?.locale,f?.timezoneId,f?.colorScheme && t(f.colorScheme==="dark"?"appearanceDark":"appearanceLight"),
    value.motionPreference && t(value.motionPreference==="reduce"?"motionReduced":"motionNormal"),
    s.network===Mode.INTERRUPT && off>=0 && on>off ? t("interruptedAt",{off:off+1,on:on+1}) : label && t(label),
    s.cpuSlowdown && s.cpuSlowdown>1 && t("slowCPU",{value:s.cpuSlowdown}),
  ];
  return <div className="wb-condition-summary">
    <small>{t("requestedConditions")}</small>
    <p dir="auto">{values.filter(Boolean).join(" · ")}</p>
  </div>;
}

export function EnvironmentFields({flow,value,change,locked,saved=false}:{
  flow:WorkflowDefinitionV2;value?:BrowserEnvironment;change:(v?:BrowserEnvironment)=>void;locked:boolean; saved?:boolean;
}) {
  const {t,i18n}=useTranslation("workbench");
  const needsTouch = needsPhone(flow,value);
  const [expanded,setExpanded]=useState(!!value || needsTouch);
  const enabled=expanded && allowsSimulation(flow);
  const choices=useMemo(()=>expanded?interruptSteps(flow):[],[expanded,flow]);
  const f=value?.fingerprint ?? {};
  const s=value?.simulation ?? {network:Mode.ONLINE};
  const off=choices.findIndex(c=>c.id===s.offlineNodeId);
  const languages=useMemo(()=>new Intl.DisplayNames([i18n.language],{type:"language"}),[i18n.language]);
  const defaultLabel=t("useProgram");
  const set=(patch:Partial<BrowserEnvironment>)=>change({simulation:s,...value,...patch});
  const device=(patch:BrowserEnvironment["fingerprint"])=>set({fingerprint:{...f,...patch}});
  const dim=f.viewportWidth && f.viewportHeight ? viewport(f.viewportWidth,f.viewportHeight):"";
  const sizes=viewports.map(([w,h,label])=>({title:t(label),width:w,height:h,id:viewport(w,h)}));
  const interrupted=s.network===Mode.INTERRUPT;
  return <details className="panel wb-conditions" open={expanded} onToggle={e=>setExpanded(e.currentTarget.open)}>
    <summary className="row"><SlidersHorizontal size={19} /><span className="grow">{t("testConditions")}</span>
      <small>{t(value?saved?"releaseSavedConditions":"thisRun":"useProgram")}</small><ChevronDown size={17}/>
    </summary>
    {expanded && <fieldset className="stack" disabled={locked}>
      {!enabled && <p className="wb-hint">{t("conditionsUnsupported")}</p>}
      {enabled && <>
        {needsTouch && <div className="wb-hint row">
          <span className="grow">{t("touchHint")}</span>
          <button type="button" onClick={() => device({viewportWidth:390,viewportHeight:844})}>
            {t("mobile")} · {viewport(390,844)}
          </button>
        </div>}
        <small>{t("conditionScope")}</small>
        <div className="wb-fields">
          <label className="field">{t("screenSize")}
            <select value={dim} onChange={e=>{
              const size=sizes.find(x=>x.id===e.target.value);
              device({viewportWidth:size?.width,viewportHeight:size?.height});
            }}>
              <option value="">{defaultLabel}</option>
              {dim && !sizes.some(size=>size.id===dim) && <option value={dim}>{dim}</option>}
              {sizes.map(size=><option key={size.id} value={size.id}>{size.title} · {size.id}</option>)}
            </select>
          </label>
          <label className="field">{t("languageRegion")}
            <select value={f.locale??""} onChange={e=>device({locale:e.target.value||undefined})}>
              <option value="">{defaultLabel}</option>
              {[...new Set(f.locale?[f.locale,...locales]:locales)].map(id=><option key={id} value={id}>{languages.of(id)} · {id}</option>)}
            </select>
          </label>
          <label className="field">{t("connection")}
            <select value={s.network} onChange={e=>{
              const network=networks.find(([id])=>String(id)===e.target.value)?.[0] ?? Mode.ONLINE;
              const boundaries=network===Mode.INTERRUPT ? {offlineNodeId:choices[0]?.id,onlineNodeId:choices.at(-1)?.id}:{};
              set({simulation:{network,cpuSlowdown:s.cpuSlowdown,...boundaries}});
            }}>
              {networks.map(([id,label])=>
                <option key={id} value={id} disabled={id===Mode.INTERRUPT && choices.length<2}>{t(label)}</option>)}
            </select>
          </label>
          <label className="field">{t("processorSpeed")}
            <select value={s.cpuSlowdown||1} onChange={e=>set({simulation:{...s,cpuSlowdown:Number(e.target.value)}})}>
              <option value="1">{t("nativeCPU")}</option>
              {[4,6].map(n=><option key={n} value={n}>{t("slowCPU",{value:n})}</option>)}
            </select>
          </label>
          {interrupted && <>
            <label className="field">{t("goOffline")}
              <select value={s.offlineNodeId??""} onChange={e=>{
                const index=choices.findIndex(c=>c.id===e.target.value);
                const reconnect=choices.findIndex(c=>c.id===s.onlineNodeId)>index?s.onlineNodeId:choices[index+1]?.id;
                set({simulation:{...s,offlineNodeId:e.target.value,onlineNodeId:reconnect}});
              }}>
                {(off<0||off===choices.length-1) && <option value="">{t("chooseBoundary")}</option>}
                {choices.slice(0,-1).map(c=><option value={c.id} key={c.id}>{c.order} · {c.title}</option>)}
              </select>
            </label>
            <label className="field">{t("goOnline")}
              <select value={s.onlineNodeId??""} onChange={e=>set({simulation:{...s,onlineNodeId:e.target.value}})}>
                {!validEnvironment(flow,value) && <option value="">{t("chooseBoundary")}</option>}
                {choices.slice(off+1).map(c=><option value={c.id} key={c.id}>{c.order} · {c.title}</option>)}
              </select>
            </label>
          </>}
        </div>
        {s.network===Mode.OFFLINE ? <p className="wb-hint">{t("offlineWarning")}</p>
          : <small>{t(interrupted?"interruptHint":choices.length<2?"interruptNeedsSteps":"interruptAvailable")}</small>}
        <div className="wb-fields">
          <label className="field">{t("appearance")}
            <select value={f.colorScheme??""} onChange={e=>device({colorScheme:e.target.value||undefined})}>
              <option value="">{defaultLabel}</option>
              <option value="light">{t("appearanceLight")}</option><option value="dark">{t("appearanceDark")}</option>
            </select>
          </label>
          <label className="field">{t("motionPreference")}
            <select value={value?.motionPreference??""} onChange={e=>set({motionPreference:e.target.value||undefined})}>
              <option value="">{defaultLabel}</option>
              <option value="no-preference">{t("motionNormal")}</option><option value="reduce">{t("motionReduced")}</option>
            </select>
          </label>
          <TimeZoneField zone={f.timezoneId??""} change={timezoneId=>device({timezoneId:timezoneId||undefined})} placeholder={defaultLabel} />
          {value && <button className="ghost" type="button" onClick={()=>change()}>{t("resetConditions")}</button>}
        </div>
      </>}
      {!enabled && value && <button className="ghost" type="button" onClick={()=>change()}>{t("resetConditions")}</button>}
    </fieldset>}
  </details>;
}
