import { useEffect, useReducer, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Check, Clock3, Undo2 } from "lucide-react";
import { LicenseOptions } from "../house/LicenseSettings";
import { jobPath } from "../house/jobs";
import { formatTimestamp } from "../i18n/format";
import { useLicense } from "../api/license";
import { Sheet } from "../app/controls";
import { toolById, type ToolSetting } from "../api/tools.generated";
import { type Picture, type Step } from "../api/steps";
import { errorText, explainFailure, held, prepareCopy, toolName, updateSetting } from "./model";
import { replayBatch, saveAsTool } from "./editing";
import { PhotoPicker } from "./PhotoPicker";
import { SettingsList } from "./SettingsList";
import { Preview } from "./Preview";
import { activityLabel, type Editor } from "./useEditor";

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
  const [busy,setBusy]=useState<"editing" | "pausing" | "undoing">();
  const [undone,setUndone]=useState(false);
  const [,redraw]=useReducer((n:number)=>n+1,0);
  const {tr}=e;
  useEffect(()=>()=>{ void batch?.dispose(); },[batch]);

  async function run(next: Batch, action: "tryThree" | "rest" | "resume" | "check" | "undo") {
    setBusy(action === "undo" ? "undoing" : "editing");
    try {
      await next[action]();
      if (action === "undo") setUndone(true);
      else if (next.blocked) await license.refetch();
      await e.refreshLibrary();
    } finally {
      setBusy(undefined);
    }
  }

  function start(ids:string[]) {
    const next=replayBatch(ids,e.steps,redraw);
    setBatch(next);
    setCount(ids.length);
    void run(next, "tryThree");
  }
  function pause() {
    batch?.pause();
    if (busy === "editing") setBusy("pausing");
  }
  function close() {
    e.setSheet(undefined);
    if (!batch) return;
    const finish = batch.dispose();
    if (undone || busy==="undoing") return;
    function receipt(done:Batch) {
      if(!done.rows.some(row=>row.after)) return;
      e.notify(tr(done.rows.some(row=>row.pending) ? "Review in Activity" : "Changes kept"),async()=>{
        await done.undo();
        await e.refreshLibrary();
        const failed=done.rows.find(row=>row.after && !row.undone && row.error);
        if (failed?.error) throw new Error(explainFailure(failed.error));
      });
    }
    if (finish) void finish.then(()=>receipt(batch));
    else receipt(batch);
  }
  function leave(path:string) {
    close();
    void e.leave(path);
  }
  const options = <LicenseOptions license={license} context={batch ? "paused" : "studio"} onActivated={()=>e.notify(tr("Household license on this computer"))}/>;
  if(!batch && (!license.data?.batch || license.error)) return <Sheet title={tr("Do this to more")} onClose={close}>
    {options}
    <div className="hh-back">
      <button className="line" onClick={close}>{tr("Keep editing this photo for free")}</button>
    </div>
  </Sheet>;
  const targets=e.assetIds && e.assetIds.length>1 ? e.assetIds : undefined;
  if(!batch) return <PhotoPicker title={tr("Do this to more")} omit={e.source.photo_id}
    restrict={targets} review={!!targets} multiple choose={start}
    action={count=>tr(count>0 && count<=3 ? "Apply" : "Try 3 first")} onClose={close}/>;
  const failed=batch.rows.filter(row=>row.error && !row.undone);
  const done=batch.rows.filter(row=>row.ref && !row.undone).length;
  const restored=batch.rows.filter(row=>row.undone).length;
  const remaining=batch.rows.length<count;
  const blocked=!undone && batch.blocked;
  const paused=!undone && batch.paused;
  const pending=batch.rows.find(row=>row.pending && held(row.job)) ?? batch.rows.find(row=>row.pending);
  const hold=held(pending?.job);
  const canResume=paused && (!blocked || (license.data?.batch && !license.error));
  const progress=undone || busy==="undoing"
    ? restored===1 ? tr("1 change undone") : <>{restored} {tr("changes undone")}</>
    : <>{done} / {count} {tr(count===1 ? "photo done" : "photos done")}</>;
  const canUndo=batch.rows.some(row=>row.after && !row.undone && !row.changedAgain);
  return <Sheet title={tr("Do this to more")} wide onClose={close}>
    <div className="ts-batch">
      <div className="ts-actions" role="status">
        <strong>{progress}</strong>
        {!!failed.length && <span>{failed.length} {tr("to look at")}</span>}
        <span className="gap"/>
        {busy ? <button className="line" disabled={busy!=="editing"} onClick={pause}>
          {tr(busy==="undoing" ? "Undoing…" : busy==="pausing" ? "Pausing…" : "Pause")}
        </button> : <>
          {canUndo && <button className="line" onClick={()=>void run(batch, "undo")}>
            <Undo2 size={17}/>{tr(undone ? "Retry undo" : "Undo all")}
          </button>}
          {canResume ? <button className="solid" onClick={()=>void run(batch,hold ? "check" : "resume")}>{tr(hold ? "Check again" : "Resume selected photos")}</button>
            : remaining && !blocked && !undone ? <button className="solid" onClick={()=>void run(batch, "rest")}>{tr("Do the rest")}</button>
            : <button className="solid" onClick={close}>{tr("Done")}</button>}
        </>}
      </div>
      {!undone && <progress aria-label={tr("Do this to more")} value={done+failed.length} max={count}/>}
      {pending && (pending.job || !busy) && <div className="ts-actions">
        <span role="status">{activityLabel(pending.job,tr)}
          {hold && <small> · {hold==="paused" ? tr("Resume in Activity") : formatTimestamp(hold)}</small>}
        </span>
        <button className="line" onClick={()=>leave(pending.job?.id ? jobPath(pending.job.id) : "/activity")}>
          <Clock3 size={17}/>{tr("Open in Activity")}
        </button>
        {!busy && <p className="soft">{tr("Undo restores your photos. Stop any unfinished jobs in Activity.")}</p>}
      </div>}
      {blocked && !busy && <div className="hh-paused">
        <p role="status">{tr("Batch paused. You can still undo the edits already made.")}</p>
        {(!license.data?.batch || license.error) && options}
      </div>}
      {failed.map(row=><button className="line" key={row.id} onClick={()=>leave("/studio/"+row.id)}>
        <Preview source={"library:"+row.id}/>{tr(explainFailure(row.error??""))}
      </button>)}
      <div className="ts-grid">
        {batch.rows.map(row=><button disabled={!!busy} key={row.id} onClick={()=>leave("/studio/"+row.id)}>
          {row.cover && !row.undone ? tr("Show this photo") : <Preview source={row.undone || !row.ref ? "library:"+row.id : row.ref} alt={row.id}/>}
          {row.ref && !row.undone && <i><Check size={18}/></i>}
        </button>)}
      </div>
    </div>
  </Sheet>;
}
