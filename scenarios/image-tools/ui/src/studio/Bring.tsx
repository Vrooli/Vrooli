import { useState } from "react";
import { Image, Pen, PersonStanding, Pipette, Plus } from "lucide-react";
import { Sheet } from "../app/controls";
import { toolById } from "../api/tools.generated";
import { stepsApi } from "../api/steps";
import { errorText, pose, sketch, wordTool } from "./model";
import { ingredients, useStyles } from "./useMaker";
import { KnownThings } from "./Portrait";
import { Preview } from "./Preview";
import { PhotoPicker } from "./PhotoPicker";
import type { Editor } from "./useEditor";

export function Bring({editor:e}:{editor:Editor}) {
  const {tr,step,card}=e;
  const [photos,setPhotos]=useState(false);
  const [ref,choose]=useState("");
  const [error,setError]=useState("");
  const list=useStyles();
  if(!step || !card)return null;
  const adapters=ingredients(step);
  const ready=list.data?.filter(a=>a.enabled && a.ready && a.install?.installed);
  const styles=ready?.filter(a=>a.kind==="lora");
  const hints=ready?.filter(a=>a.kind!=="lora");
  const finish=()=>e.setSheet(undefined);
  function addAdapter(id:string, input?:string) {
    e.field("adapters",[...adapters,{adapter_id:id,scale:1,conditioning_image_key:input}]);
    finish();
  }
  if(photos) return <PhotoPicker choose={ids=>{choose("library:"+(ids[0]??""));setPhotos(false);}} onClose={()=>setPhotos(false)}/>;
  return <Sheet title={tr(ref?"What should it take?":"Bring in")} onClose={finish}>
    <div className="ts-options">
      {ref ? <>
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
        {card.engine==="ai" && !hints?.length && <button onClick={()=>void e.leave("/toolkit")}>{tr("Get styles, outlines or depth in Toolkit")}</button>}
      </> : <>
        {card.engine==="ai" && <KnownThings choose={id=>choose("library:"+id)}/>}
        <button onClick={()=>setPhotos(true)}><Image size={18}/>{tr("One of your photos")}</button>
        <label className="ts-file"><Plus size={18}/>{tr("From this device")}
          <input type="file" accept="image/*" onChange={evt=>{
            const file=evt.target.files?.[0];
            if(file)void stepsApi.upload(file).then(upload=>choose(upload.ref)).catch((reason:unknown)=>setError(errorText(reason)));
          }}/>
        </label>
        {card.engine==="ai" && <button onClick={()=>{
          if(card===wordTool && sketch)e.patch({tool:sketch.id,model:undefined});
          e.brush(undefined,true);
        }}><Pen size={18}/>{tr("A sketch")}</button>}
        {card.engine==="ai" && styles?.map(item=><button key={item.id} onClick={()=>addAdapter(item.id)}>
          <Plus size={17}/>{item.name}<small>{item.architecture}</small>
        </button>)}
        {card===toolById.overlay && <p className="soft">{tr("Choose a small image or a logo.")}</p>}
      </>}
      {error && <p role="alert">{error}</p>}
    </div>
  </Sheet>;
}
