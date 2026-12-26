import { useEffect, useReducer, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Check, Undo2 } from "lucide-react";
import { useLicense } from "../api/license";
import { Sheet } from "../app/controls";
import { toolById, type ToolSetting } from "../api/tools.generated";
import { type Picture, type Step } from "../api/steps";
import { errorText, explainFailure, prepareCopy, toolName, updateSetting } from "./model";
import { replayBatch, saveAsTool } from "./editing";
import { PhotoPicker } from "./PhotoPicker";
import { SettingsList } from "./SettingsList";
import { Preview } from "./Preview";
import type { Editor } from "./useEditor";

function askable(step:Step) {
  const tool=toolById[step.tool];
  const fields:ToolSetting[]=[];
  if(tool?.takes.some(p=>p.name==="prompt"))fields.push({id:"prompt",type:"text",name:"What should it be?",default:""});
  return fields.concat(tool?.settings ?? []);
}

export function SaveTool({editor:e}:{editor:Editor}) {
  const [title,setTitle]=useState("");
  const [asks,setAsks]=useState<string[]>([]);
  const [error,setError]=useState("");
  const [pending,setPending]=useState(false);
  const queries=useQueryClient();
  const {tr}=e;
  async function store() {
    setPending(true);
    try {
      await saveAsTool(title.trim(),e.steps,asks);
      await queries.invalidateQueries({queryKey:["saved-tools"]});
      e.notify(tr("Added to your tools"));
      e.setSheet(undefined);
    } catch(reason) {setError(errorText(reason));setPending(false);}
  }
  return <Sheet title={tr("Save as a tool")} wide onClose={()=>e.setSheet(undefined)}>
    <div className="ts-save">
      <div className="ts-options">
        <h3>{tr("Ask each time")}</h3>
        {e.steps.map((step,i)=><details key={step.id} open={i===0}>
          <summary>{i+1} · {tr(toolName(step))}</summary>
          {askable(step).map(field=>{
            const id=step.id+"/"+field.id;
            return <label className="ts-control" key={id}>{tr(field.name)}
              <input type="checkbox" checked={asks.includes(id)} onChange={ev=>setAsks(ev.target.checked ? [...asks,id]:asks.filter(value=>value!==id))}/>
            </label>;
          })}
        </details>)}
      </div>
      <div className="tz-form">
        <label>{tr("Tool name")}<input type="text" value={title} onChange={ev=>setTitle(ev.target.value)} placeholder={tr("Evening light")}/></label>
        <div className="ts-list">{e.steps.map(step=><div key={step.id}>
          <h3>{tr(toolName(step))}</h3>
          {askable(step).filter(field=>asks.includes(step.id+"/"+field.id)).map(field=><p key={field.id}>{tr(field.name)}</p>)}
        </div>)}</div>
        {e.steps.some(s=>s.mask_ref || s.reference_ref || s.input_ref) && <p className="soft">{tr("This tool will keep the areas and photos you brought in.")}</p>}
        {error && <p role="alert">{error}</p>}
        <button className="solid" disabled={!title.trim() || pending} onClick={()=>void store()}>{tr("Save as a tool")}</button>
      </div>
    </div>
  </Sheet>;
}

export function ApplyTool({editor:e,tool}:{editor:Editor;tool:Picture}) {
  const [steps,setSteps]=useState(tool.steps);
  return <Sheet title={tool.title} onClose={()=>e.setSheet(undefined)}>
    {steps.map((step,i)=><div className="ts-section" key={step.id}>
      <h3>{i+1} · {e.tr(toolName(step))}</h3>
      <SettingsList settings={askable(step).filter(f=>tool.asks?.includes(step.id+"/"+f.id)).map(f=>({...f,more:false}))}
        values={{...step.params,seed:step.seed}} onChange={(key,value)=>setSteps(steps.map(s=>s===step?updateSetting(s,key,value):s))}/>
    </div>)}
    <button className="solid" onClick={()=>e.add(prepareCopy(steps))}>{e.tr("Add these steps")}</button>
  </Sheet>;
}

type Batch = ReturnType<typeof replayBatch>;
export function BatchSheet({editor:e}:{editor:Editor}) {
  const license=useLicense();
  const [batch,setBatch]=useState<Batch>();
  const [count,setCount]=useState(0);
  const [busy,setBusy]=useState(false);
  const [undone,setUndone]=useState(false);
  const [,redraw]=useReducer((n:number)=>n+1,0);
  const {tr}=e;
  useEffect(()=>()=>batch?.pause(),[batch]);
  function start(ids:string[]) {
    const next=replayBatch(ids,e.steps,redraw);
    setBatch(next);setCount(ids.length);setBusy(true);
    void next.tryThree().finally(()=>{setBusy(false);void e.refreshLibrary();});
  }
  function close() {
    if(busy) {batch?.pause();return;}
    e.setSheet(undefined);
    if(batch && !undone) e.notify(tr("Changes kept"),()=>void batch.undo().then(e.refreshLibrary));
  }
  if(!batch && !license.data?.batch) return <Sheet title={tr("Do this to more")} onClose={close}>
    {license.data ? <>
      <p>{tr("A household license lets you edit several photos at once. You can still edit one photo at a time for free.")}</p>
      <button className="solid" onClick={()=>void e.leave("/settings#household")}>{tr("Open Settings")}</button>
    </> : license.error ? <button className="line" onClick={()=>void license.refetch()}>{tr("Check again")}</button>
      : <p role="status">{tr("Checking…")}</p>}
  </Sheet>;
  if(!batch) return <PhotoPicker title={tr("Do this to more")} omit={e.source.photo_id} restrict={e.assetIds && e.assetIds.length>1 ? e.assetIds : undefined} multiple choose={start} action={tr("Try 3 first")} onClose={close}/>;
  const failed=batch.rows.filter(row=>row.error && !row.undone);
  const done=batch.rows.filter(row=>row.ref && !row.undone).length;
  const remaining=batch.rows.length<count;
  return <Sheet title={tr("Do this to more")} wide onClose={close}>
    <div className="ts-batch">
      <div className="ts-actions" role="status">
        <strong>{done} / {count} {tr("photos done")}</strong>
        {!!failed.length && <span>{failed.length} {tr("to look at")}</span>}
        <span className="gap"/>
        {busy ? <button className="line" onClick={()=>batch.pause()}>{tr("Pause")}</button> : <>
          {!undone && <button className="line" onClick={()=>{
            setBusy(true);
            void batch.undo().finally(()=>{setBusy(false);setUndone(true);void e.refreshLibrary();});
          }}><Undo2 size={17}/>{tr("Undo all")}</button>}
          {remaining && !undone ? <button className="solid" onClick={()=>{
            setBusy(true);void batch.rest().finally(()=>{setBusy(false);void e.refreshLibrary();});
          }}>{tr("Do the rest")}</button> : <button className="solid" onClick={close}>{tr("Done")}</button>}
        </>}
      </div>
      {!undone && <progress value={done+failed.length} max={count}/>}
      {failed.map(row=><button className="line" key={row.id} onClick={()=>void e.leave("/studio/"+row.id)}>
        <Preview source={"library:"+row.id}/>{tr(explainFailure(row.error??""))}
      </button>)}
      <div className="ts-grid">
        {batch.rows.map(row=><button disabled={busy} key={row.id} onClick={()=>void e.leave("/studio/"+row.id)}>
          {row.cover && !row.undone ? tr("Show this photo") : <Preview source={row.undone || !row.ref ? "library:"+row.id : row.ref} alt={row.id}/>}
          {row.ref && !row.undone && <i><Check size={18}/></i>}
        </button>)}
      </div>
    </div>
  </Sheet>;
}
