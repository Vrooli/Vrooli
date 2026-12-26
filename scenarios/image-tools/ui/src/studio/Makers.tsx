import { useState } from "react";
import { ChevronDown, Minus, Plus, X } from "lucide-react";
import { ingredients, local, useModels, useStyles, type Maker } from "./useMaker";
import { type Step } from "../api/steps";
import { explainFailure, isModel, missing, pose } from "./model";
import { IconButton, Sheet } from "../app/controls";
import type { Editor } from "./useEditor";
import { Ring } from "./Compare";
import { Preview } from "./Preview";

export function ModelPicker({editor:e}:{editor:Editor}) {
  const {tr}=e;
  const models=useModels(e.step?.tool ?? "");
  return <Sheet title={tr("Made by")} onClose={()=>e.setSheet(undefined)}>
    <div className="ts-options">
      {models.data?.candidates.map(item=>{
        const m=item.model;
        if(!m)return null;
        const ready=item.readyState==="ready" && local(m.backend);
        return <button key={m.id} disabled={!ready} aria-pressed={(e.step?.model || models.data.selectedId)===m.id}
          onClick={()=>{e.patch({model:m.id});e.setSheet(undefined);}}>
          <b>{m.name || m.id}</b>
          <small>{e.expert && m.id+" · "}{tr(local(m.backend)?item.readyState.replace(/_/g," "):"Online · choose a local model")}
            {m.sizeMbApprox>0 && " · "+String(m.sizeMbApprox)+" MB"} {item.caveat}
          </small>
        </button>;
      })}
      {models.error && <p role="alert">{models.error.message}</p>}
      <button className="line" onClick={()=>void e.leave("/toolkit?tab=models&operation="+encodeURIComponent(e.card?.runs || e.step?.tool || ""))}>{tr("Manage models")}</button>
    </div>
  </Sheet>;
}

export function Ingredients({editor:e,step}:{editor:Editor;step:Step}) {
  const tr=e.tr;
  const styles=useStyles();
  const list=ingredients(step);
  const refs = [
    [step.input_ref,e.card===pose?"A pose":"Input photo","input_ref"],
    [step.reference_ref,e.card===pose?"Subject":"Reference photo","reference_ref"],
  ] as const;
  return <div className="ts-section">
    <h3>{tr("Use")}</h3>
    {refs.map(([ref,label,key])=>ref && <div key={key} className="ts-ingredient">
      <Preview source={ref}/><span>{tr(label)}</span>
      <IconButton label={tr("Remove")+" "+tr(label)} onClick={()=>e.patch({[key]:undefined})}><X size={18}/></IconButton>
    </div>)}
    {list.map((a,index)=>{
      const style=styles.data?.find(item=>item.id===a.adapter_id);
      const name=style?.name ?? a.adapter_id;
      return <div key={a.adapter_id+String(index)}>
        <div className="ts-ingredient">
          {a.conditioning_image_key && <Preview source={a.conditioning_image_key}/>}
          <span>{name}<small>{style?.architecture}</small></span>
          <IconButton label={tr("Remove")+" "+name} onClick={()=>e.field("adapters",list.filter(i=>i!==a))}><X size={18}/></IconButton>
        </div>
        <div className="ts-range"><label>{tr("How much")}<output>{a.scale}</output>
          <input type="range" aria-label={tr("How much")+" · "+name} min={0} max={1.5} step={.05} value={a.scale}
            onChange={evt=>e.field("adapters",list.map(item=>item===a?{...item,scale:evt.target.valueAsNumber}:item))}/>
        </label></div>
      </div>;
    })}
    <button className="ts-bring" onClick={()=>e.setSheet("bring")}><Plus size={17}/>{tr("A photo, a style, a sketch")}</button>
  </div>;
}

export function Run({editor:e,step,maker}:{editor:Editor;step:Step;maker?:Maker}) {
  const {tr,card,prior}=e;
  const [n,setCount]=useState(Math.max(1,Math.min(4,Number(step.params?.variations)||1)));
  if (!card || (!isModel(card) && !e.video)) return null;
  const issue=maker?.gate || tr(missing(step,!!prior)) || tr(explainFailure(step.error??""));
  const others=e.steps.filter(s=>s!==step && !s.off && (s.state==="old" || s.state==="waiting"));
  const blocked=others.find(s=>s.error || missing(s,true));
  const hasMany=card.settings.some(s=>s.id==="variations");
  return <div className="ts-footer">
    {!!step.results?.length && <>
      <div className="ts-choices">{step.results.map((result,i)=><button key={i} aria-label={tr("Take")+" "+String(i+1)} aria-pressed={step.result_ref===result.ref}
        onClick={()=>e.chooseResult(result)}>
        <Preview source={result.ref}/>{step.result_ref===result.ref && <Ring/>}
      </button>)}</div>
      <div className="ts-actions">
        <button className="line" onClick={()=>e.setTakes(true)}>{tr("See them large")}</button>
        <button className="line" disabled={!e.original && step.results.length<2} onClick={()=>e.setCompare(true)}>{tr("Compare two")}</button>
      </div>
    </>}
    {issue && !e.failure && <div className="ts-hint" role="status">{issue} {maker?.gate && <button onClick={()=>e.setSheet("model")}>{tr("Change model")}</button>}</div>}
    {!!others.length && <div className="ts-hint">{tr("Steps")} · {others.length+1}
      {blocked && <button onClick={()=>e.select(e.steps.indexOf(blocked))}>{tr("Review before making")}</button>}
    </div>}
    {e.remaining>0 && <button className="line" onClick={()=>e.session.stopAfterCurrent()}>{tr("Stop after this picture")} · {e.remaining}</button>}
    <div className="ts-run-row">
      <button className="ts-run" onClick={()=>void e.session.make(step.id,hasMany?n:1)} disabled={!!issue || !!blocked || e.busy || e.saving || !!step.off}>
        {e.busy ? e.progressLabel : tr(step.state==="good"?"Make more":step.state==="old"?"Make again":"Make")}
        {!e.busy && <>{hasMany && " "+String(n)}<small>{tr("free")}</small></>}
      </button>
      {hasMany && <div className="ts-number">
        <IconButton label={tr("Fewer pictures")} disabled={n<=1} onClick={()=>setCount(n-1)}><Minus size={17}/></IconButton>{n}
        <IconButton label={tr("More pictures")} disabled={n>=4} onClick={()=>setCount(n+1)}><Plus size={17}/></IconButton>
      </div>}
    </div>
  </div>;
}

export function ModelFields({editor:e, step, maker}:{editor:Editor;step:Step;maker:Maker}) {
  const {tr}=e;
  return <div className="ts-section">
    <h3>{tr("Made by")}</h3>
    <button className="ts-pick" onClick={()=>e.setSheet("model")}>
      <span>{maker.name}<small>{tr("This computer")} · {maker.timing}</small></span><ChevronDown size={15}/>
    </button>
    {maker.reason && <small className="soft">{maker.reason}</small>}
    {maker.clash && <button className="line" onClick={()=>e.field("adapters",ingredients(step).filter(a=>a.adapter_id!==maker.clash?.adapter_id))}>{tr("Remove the style")}</button>}
  </div>;
}
