import { Check, Circle, Clock3, Copy, Gauge, Layers, Lightbulb, Pen, Plus, RectangleHorizontal, Trash2, Upload, Workflow } from "lucide-react";
import { Sheet } from "../app/controls";
import { formatTimestamp } from "../i18n/format";
import { bestOrder, duplicate, remove, reorder, toolName } from "./model";
import { ModelPicker } from "./Makers";
import { Preview } from "./Preview";
import { ApplyTool, BatchSheet, SaveTool } from "./Saved";
import { Bring } from "./Bring";
import type { Editor } from "./useEditor";
import { CancelJob } from "./Progress";

function StepMenu({editor:e}:{editor:Editor}) {
  const {tr,step,steps,selected}=e;
  if(!step)return null;
  function move(to:number) {
    const next=reorder(steps,selected,to);
    if(next===steps)return;
    e.session.change(next);
    e.select(to);
  }
  return <Sheet title={tr(toolName(step))} onClose={()=>e.setSheet(undefined)}>
    <div className="ts-options">
      <button onClick={()=>e.findArea(true)}><Pen size={17}/>{tr("Choose an area")}</button>
      <button onClick={()=>e.setSheet("source")}><Workflow size={17}/>{tr("Use an earlier step")}</button>
      <button onClick={()=>e.shelf("all",selected+1)}><Plus size={17}/>{tr("Insert step")}</button>
      <button disabled={reorder(steps,selected,selected-1)===steps} onClick={()=>move(selected-1)}>{tr("Move earlier")}</button>
      <button disabled={reorder(steps,selected,selected+1)===steps} onClick={()=>move(selected+1)}>{tr("Move later")}</button>
      <button onClick={()=>{e.session.change(duplicate(steps,selected));e.select(selected+1);}}><Copy size={17}/>{tr("Copy step")}</button>
      <button onClick={()=>{e.session.change(remove(steps,selected));e.select(selected-1);}}><Trash2 size={17}/>{tr("Remove step")}</button>
    </div>
  </Sheet>;
}

function Sources({editor:e}:{editor:Editor}) {
  const {tr,step}=e;
  const choices=[{id:"",label:tr("Previous step")},{id:"original",label:tr("The original")},...e.steps.slice(0,e.selected).map((s,i)=>({id:s.id,label:String(i+1)+" "+tr(toolName(s))}))];
  return <Sheet title={tr("Use an earlier step")} onClose={()=>e.setSheet(undefined)}>
    <div className="ts-options">
      {choices.map(({id,label})=><button key={id} onClick={()=>{e.patch({from:id||undefined,input_ref:undefined});e.setSheet(undefined);}}>
        {label}{!step?.input_ref && id===(step?.from??"") && <Check size={17}/>}
      </button>)}
      {e.card?.takes.some(port=>port.name==="reference" || port.name==="overlay") && <>
        <h3>{tr("Reference photo")}</h3>
        {choices.slice(1).map(({id,label})=><button key={id} onClick={()=>{e.patch({reference_step:id,reference_ref:undefined});e.setSheet(undefined);}}>{label}</button>)}
      </>}
    </div>
  </Sheet>;
}

function AreaMenu({editor:e}:{editor:Editor}) {
  const {tr}=e;
  return <Sheet title={tr("Choose an area")} onClose={()=>e.setSheet(undefined)}>
    <div className="ts-options">
      <button onClick={()=>e.chooseArea()}><RectangleHorizontal size={18}/>{tr("Whole photo")}</button>
      <button onClick={()=>{e.setSheet(undefined);void e.tap();}}><Layers size={18}/>{tr("Subject")}</button>
      <button onClick={()=>e.brush()}><Pen size={18}/>{tr("Paint an area")}</button>
      {e.step?.mask_ref && <button onClick={()=>e.brush(e.step?.mask_ref)}><Pen size={18}/>{tr("Fix the edge")}</button>}
      {e.steps.filter(s=>s.mask_ref).map((s,i)=><button key={s.id} onClick={()=>e.chooseArea({ref:s.mask_ref??"",name:tr("Area")+" "+String(i+1)})}>
        <Preview source={s.mask_ref??""}/>{tr("Area")} {i+1}
      </button>)}
      <p className="soft">{tr("Or tap a thing in the photo.")}</p>
    </div>
  </Sheet>;
}

function Versions({editor:e}:{editor:Editor}) {
  const {tr,picture,original}=e;
  return <Sheet title={tr("Versions")} onClose={()=>e.setSheet(undefined)}>
    <div className="ts-options">
      {picture?.versions.map((version,i)=><button key={version.revision} onClick={()=>{
        void e.session.restore(version.revision).then(()=>e.select(e.session.snapshot().steps.length-1));
      }}>
        <Preview source={version.result_ref||original}/>
        <span>{tr("Version")} {i+1}<small>{formatTimestamp(version.created_at)}</small></span>
        {version.revision===picture.revision && <Check size={18}/>}
      </button>)}
      {!picture && <div className="ts-ingredient"><Preview source={original}/>{tr("The original")}</div>}
      <div className="ts-actions">
        <button className="line" disabled={!e.steps.length} onClick={()=>{e.session.change(e.steps.slice());e.setSheet(undefined);}}><Copy size={16}/>{tr("Copy this version")}</button>
        <button className="line" onClick={()=>{e.session.change([]);e.select(-1);}}><Plus size={17}/>{tr("Start fresh")}</button>
      </div>
      <button className="line" disabled={!picture?.result_ref} onClick={()=>{e.setSheet(undefined);e.setCompare(true);}}>{tr("Compare two")}</button>
      <p className="soft">{tr("Your photo is kept as it was taken. Each version is its own set of steps.")}</p>
    </div>
  </Sheet>;
}

function More({editor:e}:{editor:Editor}) {
  const {tr}=e;
  return <Sheet title={tr("More")} onClose={()=>e.setSheet(undefined)}>
    <div className="ts-options">
      {!e.video && <button disabled={e.blank || e.busy || !!e.old.length} onClick={()=>void e.send()}><Upload size={17}/>{tr("Send out")}</button>}
      <button onClick={()=>e.setSheet("versions")}><Copy size={17}/>{tr("Versions")}</button>
      <button disabled={e.blank} onClick={()=>{e.setBoard(!e.board);e.setSheet(undefined);}}><Workflow size={17}/>{tr(e.board?"Strip":"Board")}</button>
      <button disabled={!e.steps.length || e.blank} onClick={()=>{e.setBoard(false);e.setCompare(true);e.setSheet(undefined);}}><Circle size={17}/>{tr("Compare two")}</button>
      <button disabled={e.steps.length<2} onClick={()=>{e.session.change(bestOrder(e.steps));e.home();}}><Lightbulb size={17}/>{tr("Put in the best order")}</button>
      <button disabled={!e.steps.length} onClick={()=>e.setSheet("save")}><Plus size={17}/>{tr("Save as a tool")}</button>
      {!e.video && <button disabled={!e.steps.length || e.busy || !!e.old.length} onClick={()=>e.setSheet("batch")}><Layers size={17}/>{tr("Do this to more")}</button>}
      <button onClick={()=>void e.leave("/activity")}><Clock3 size={17}/>{tr("Jobs")}</button>
      <button aria-pressed={e.expert} onClick={()=>e.setExpert(!e.expert)}><Gauge size={17}/>{tr("Expert names")}{e.expert&&<Check size={16}/>}</button>
    </div>
  </Sheet>;
}

export function StudioSheets({editor:e}:{editor:Editor}) {
  switch(e.sheet) {
    case "discard": return <Sheet title={e.tr("Discard these marks?")} onClose={()=>e.setSheet(undefined)}>
      <div className="ts-actions">
        <button className="solid" onClick={()=>e.setSheet(undefined)}>{e.tr("Keep working")}</button>
        <button className="line" onClick={()=>e.closePanel(true)}>{e.tr("Discard")}</button>
      </div>
    </Sheet>;
    case "cancel":return <CancelJob editor={e}/>;
    case "more":return <More editor={e}/>;
    case "area":return <AreaMenu editor={e}/>;
    case "model":return <ModelPicker editor={e}/>;
    case "source":return <Sources editor={e}/>;
    case "bring":return <Bring editor={e}/>;
    case "save":return <SaveTool editor={e}/>;
    case "step":return <StepMenu editor={e}/>;
    case "versions":return <Versions editor={e}/>;
    case "batch":return <BatchSheet editor={e}/>;
    case "saved":return e.saved && <ApplyTool editor={e} tool={e.saved}/>;
    default: return null;
  }
}
