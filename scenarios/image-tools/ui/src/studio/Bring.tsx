import { useState } from "react";
import { Image, Pen, PersonStanding, Pipette, Plus } from "lucide-react";
import { Sheet } from "../app/controls";
import { toolById } from "../api/tools.generated";
import { pose, sketch, wordTool } from "./model";
import { useAttachment } from "./useAttachment";
import { ingredients, useStyles } from "./useMaker";
import { KnownThings } from "./Portrait";
import { Preview } from "./Preview";
import { PhotoPicker } from "./PhotoPicker";
import type { Editor } from "./useEditor";

export function Bring({editor:e}:{editor:Editor}) {
  const {tr,step,card}=e;
  const [photos,setPhotos]=useState(false);
  const [ref,choose]=useState("");
  const {error,busy,attach,cancel,bind,dropping}=useAttachment(choose);
  const list=useStyles(card?.engine==="ai");
  if(!step || !card)return null;
  const adapters=ingredients(step);
  const ready=list.data?.filter(a=>a.enabled && a.ready && a.install?.installed);
  const remaining=ready?.filter(a=>!adapters.some(entry=>entry.adapter_id===a.id));
  const styles=remaining?.filter(a=>a.kind==="lora");
  const hints=remaining?.filter(a=>a.kind!=="lora");
  const finish=()=>e.setSheet(undefined);
  function addAdapter(id:string, input?:string) {
    e.field("adapters",[...adapters,{adapter_id:id,scale:1,conditioning_image_key:input}]);
    finish();
  }
  if(photos) return <PhotoPicker choose={ids=>{choose("library:"+(ids[0]??""));setPhotos(false);}} onClose={()=>setPhotos(false)}/>;
  return <Sheet title={tr(ref?"What should it take?":"Bring in")} onClose={finish}>
    <div className="ts-options" ref={bind} data-drop={dropping}>
      {busy ? <>
        <p role="status">{tr("Adding picture…")}</p>
        <button onClick={cancel}>{tr("Cancel")}</button>
      </> : ref ? <>
        <div className="ts-guest"><Preview source={ref}/></div>
        {card===wordTool && sketch && <button onClick={()=>{e.patch({tool:sketch?.id,input_ref:ref,model:undefined});finish();}}>
          <Image size={18}/>{tr("Use as the starting picture")}
        </button>}
        {(card!==wordTool && (card.takes.some(p=>p.name==="reference" || p.name==="overlay") || card===pose)) &&
          <button onClick={()=>{e.patch({reference_ref:ref,reference_step:undefined});finish();}}><Image size={18}/>{tr(card===pose?"Subject":"Reference photo")}</button>}
        {pose && card.engine==="ai" && <button onClick={()=>{
          e.patch({tool:pose?.id,input_ref:ref,from:undefined,reference_ref:step.reference_ref || step.input_ref,model:undefined});finish();
        }}><PersonStanding size={18}/>{tr("A pose")}</button>}
        {card.engine==="ai" && card!==wordTool && <button onClick={()=>{e.patch({input_ref:ref,from:undefined});finish();}}>
          <Image size={18}/>{tr("Use as the starting picture")}
        </button>}
        {card.engine==="ai" && hints?.map(h=><button key={h.id} onClick={()=>addAdapter(h.id,ref)}>
          <Pipette size={18}/>{h.preprocessor || h.name}<small>{h.name}</small>
        </button>)}
        {card.engine==="ai" && !hints?.length && <button onClick={()=>void e.leave("/toolkit?tab=learned")}>{tr("Get styles, outlines or depth in Toolkit")}</button>}
        <button onClick={()=>choose("")}>{tr("Choose another photo")}</button>
      </> : <>
        {card.engine==="ai" && <KnownThings choose={id=>choose("library:"+id)}/>}
        <button onClick={()=>setPhotos(true)}><Image size={18}/>{tr("One of your photos")}</button>
        <label className="ts-file"><Plus size={18}/>{tr("From this device")}
          <input type="file" accept="image/*" onChange={evt=>{void attach(evt.target.files);evt.target.value="";}}/>
        </label>
        {card.engine==="ai" && <button onClick={()=>e.brush(undefined,true)}><Pen size={18}/>{tr("A sketch")}</button>}
        {card.engine==="ai" && styles?.map(item=><button key={item.id} onClick={()=>addAdapter(item.id)}>
          <Plus size={17}/>{item.name}<small>{item.architecture}</small>
        </button>)}
        {card===toolById.overlay && <p className="soft">{tr("Choose a small image or a logo.")}</p>}
      </>}
      {error && <p role="alert">{error}</p>}
      {card.engine==="ai" && list.isPending && <p role="status">{tr("Loading…")}</p>}
      {list.isError && card.engine==="ai" && <p role="alert">{tr("Could not load styles.")} <button className="line" onClick={()=>void list.refetch()}>{tr("Try again")}</button></p>}
    </div>
  </Sheet>;
}
