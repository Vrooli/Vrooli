import { useState } from "react";
import { Check, ChevronDown, ChevronRight, CircleCheck, Download, Minus, Plus, X } from "lucide-react";
import { ingredients, localReady, modelPath, useMaker, useStyles, type Maker } from "./useMaker";
import { type Step } from "../api/steps";
import { readinessLabel, remote, size } from "../house/modelStatus";
import { bytes } from "../house/data";
import { asksConsent, isModel, missing, pose } from "./model";
import { IconButton, Sheet } from "../app/controls";
import type { Editor } from "./useEditor";
import { Ring } from "./Compare";
import { Preview } from "./Preview";

export function ModelPicker({editor:e}:{editor:Editor}) {
  return e.step ? <Choices editor={e} step={e.step}/> : null;
}

function Choices({editor:e,step}:{editor:Editor;step:Step}) {
  const {tr}=e;
  const maker=useMaker(e,step);
  return <Sheet title={tr("Made by")} onClose={()=>e.setSheet(undefined)}>
    <div className="ts-maker-menu">
      <p>{tr("Studio uses local models. No prompts or photos go to an online provider.")}</p>
      {maker.checking && <p role="status">{tr("Checking models…")}</p>}
      {maker.failed && <p role="alert">{tr("Could not check which models are ready.")} <button className="line" onClick={maker.refresh}>{tr("Check again")}</button></p>}
      {maker.candidates.map(item=>{
        const m=item.model;
        if(!m)return null;
        const ready=localReady(item);
        const away=remote(m);
        const chosen=maker.model===m.id;
        const amount=chosen && maker.download ? maker.download : size(m);
        return <button key={m.id} disabled={away} aria-pressed={chosen}
          onClick={()=>{
            if (ready) {e.patch({model:m.id});e.setSheet(undefined);}
            else void e.leave(modelPath(maker.operation,m.id));
          }}>
          <span><b dir="auto">{m.name || m.id}</b>
            <small>{e.expert && m.id+" · "}{tr(away?"Online · choose a local model":readinessLabel(item))}
              {amount>0 && <> · <bdi dir="ltr">{bytes(amount)}</bdi></>}
            </small>
          </span>
          {ready ? chosen ? <Check size={19}/> : <CircleCheck size={17}/> : !away && <ChevronRight size={18}/>}
        </button>;
      })}
      <button className="line" onClick={()=>void e.leave(modelPath(maker.operation))}>{tr("Manage models")}</button>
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

function Recovery({editor:e,maker}:{editor:Editor;maker:Maker}) {
  const {tr}=e;
  const {alternative,unavailable}=maker;
  if (maker.checking || (maker.checkingFit && !maker.failed)) return null;
  if (maker.failed) return <button onClick={maker.refresh}>{tr("Check again")}</button>;
  if (maker.clash) return <button onClick={()=>e.setSheet("model")}>{tr("Change model")}</button>;
  const styles=unavailable && maker.candidates.some(c=>c.model?.id===maker.model && localReady(c));
  return <div className="ts-next">
    {styles ? <button onClick={()=>void e.leave("/toolkit?tab=learned&adapter="+encodeURIComponent(unavailable))}>
      {tr("Manage styles")}
    </button> : alternative ?
      <button onClick={()=>e.patch({model:alternative.id})}>{tr("Use")} <bdi>{alternative.name || alternative.id}</bdi></button> :
      <button onClick={()=>void e.leave(modelPath(maker.operation,maker.hosted?undefined:maker.model))}>
        <Download size={16}/>{tr("Manage models")}
      </button>}
    <button onClick={()=>e.setSheet("model")}>{tr("Change model")}</button>
  </div>;
}

export function Run({editor:e,step,maker}:{editor:Editor;step:Step;maker?:Maker}) {
  const {tr,card,prior}=e;
  const [n,setCount]=useState(Math.max(1,Math.min(4,Number(step.params?.variations)||1)));
  if (!card || (!isModel(card) && card.engine!=="video" && !e.video)) return null;
  const issue=maker?.gate || tr(missing(step,!!prior)) || (asksConsent(card) && e.affirmed!==step.id ?
    tr("Confirm that everyone shown has agreed to this edit and where it will run.") : "");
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
    {issue && !e.busy && !e.failure && <div className="ts-hint" role="status">
      {maker && !maker.ready && maker.status && !maker.checking && !maker.failed && <strong><bdi>{maker.name}</bdi></strong>}
      <span>{issue}</span>{maker?.estimate && <> · <bdi dir="ltr">≈{maker.estimate}</bdi></>}
      {maker?.gate && <Recovery editor={e} maker={maker}/>}
    </div>}
    {!!others.length && <div className="ts-hint">{tr("Steps")} · {others.length+1}
      {blocked && <button onClick={()=>e.select(e.steps.indexOf(blocked))}>{tr("Review before making")}</button>}
    </div>}
    {e.remaining>0 && <button className="line" onClick={()=>e.session.stopAfterCurrent()}>{tr("Stop after this picture")} · {e.remaining}</button>}
    {!issue && !e.busy && !e.failure && <p className="ts-cost">
      {tr("This computer")} · {tr("No usage fee")}{maker && <> · {maker.timing}{hasMany && n>1 && " "+tr("per picture")}</>}
    </p>}
    <div className="ts-run-row">
      <button className="ts-run" onClick={()=>void e.session.make(step.id,hasMany?n:1,maker?.model)} disabled={!!issue || !!blocked || e.busy || e.saving || !!step.off || !!e.failure}>
        {e.busy ? e.progressLabel : tr(step.state==="good"?"Make more":step.state==="old"?"Make again":"Make")}
        {!e.busy && hasMany && " "+String(n)}
      </button>
      {hasMany && <div className="ts-number">
        <IconButton label={tr("Fewer pictures")} disabled={e.busy || n<=1} onClick={()=>setCount(n-1)}><Minus size={17}/></IconButton>{n}
        <IconButton label={tr("More pictures")} disabled={e.busy || n>=4} onClick={()=>setCount(n+1)}><Plus size={17}/></IconButton>
      </div>}
    </div>
  </div>;
}

export function ModelFields({editor:e, step, maker}:{editor:Editor;step:Step;maker:Maker}) {
  const {tr}=e;
  return <div className="ts-section">
    <h3>{tr("Made by")}</h3>
    <button className="ts-pick" onClick={()=>e.setSheet("model")}>
      <span><bdi>{maker.name}</bdi><small>
        {maker.hosted ? tr("Online · choose a local model") : maker.checking ? tr("Checking models…") :
          maker.ready ? <>{maker.status} · {maker.timing}</> : maker.status}
      </small></span><ChevronDown size={15}/>
    </button>
    {maker.clash && <button className="line" onClick={()=>e.field("adapters",ingredients(step).filter(a=>a.adapter_id!==maker.clash?.adapter_id))}>{tr("Remove the style")}</button>}
  </div>;
}
