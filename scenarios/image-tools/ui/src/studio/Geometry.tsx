import { useState } from "react";
import type { Step } from "../api/steps";
import { toolById, type Tool } from "../api/tools.generated";
import { SettingsList } from "./SettingsList";
import { useInputSize } from "./useImageFacts";
import type { Editor } from "./useEditor";
import type { Size } from "./model";

// Always derive the scale from the input to this step. Using the current
// output would compound rounding and change the meaning of each preset.
export function Geometry({editor:e,step,tool}:{editor:Editor;step:Step;tool:Tool}) {
  const {size,error,retry}=useInputSize(e);
  if (!size) return error ? <button className="line" onClick={retry}>{e.tr("Try again")}</button> :
    <p role="status">{e.tr("Loading…")}</p>;
  return <Controls key={step.id+e.prior} editor={e} step={step} tool={tool} size={size}/>;
}

function Controls({editor:e,step,tool,size}:{editor:Editor;step:Step;tool:Tool;size:Size}) {
  const {tr}=e;
  const params=step.params??{};
  const w=Number(params.width),h=Number(params.height);
  const resize=tool===toolById.resize;
  const ratio=size.width/size.height;
  const [locked,lock]=useState(()=>resize && params.fit!=="fill" &&
    (!w || !h || Math.round(w/ratio)===h || Math.round(h*ratio)===w));
  const dims=(scale:number)=>({
    width:Math.max(1,Math.round(size.width*scale)),height:Math.max(1,Math.round(size.height*scale)),
  });
  const width=w || Math.max(1,Math.round(h*ratio));
  const height=h || Math.max(1,Math.round(w/ratio));
  function apply(next:Size) {
    e.patch({params:{...params,...next,fit:"stretch"}});
  }
  function change(axis:string,value:string|number|boolean) {
    if (!locked || (axis!=="width" && axis!=="height")) return e.field(axis,value);
    apply(dims(Number(value)/size[axis]));
  }
  const settings=locked ? tool.settings.filter(s=>s.id==="width" || s.id==="height").map(s=>{
    const axis=s.id==="width" ? "width":"height";
    const maximum=s.max??16384;
    return {...s,min:1,max:Math.floor(size[axis]*Math.min(maximum/size.width,maximum/size.height,
      Math.sqrt(128_000_000/(size.width*size.height))))};
  }) : tool.settings;
  return <div className="ts-section">
    <div className="ts-actions">
      <bdi dir="ltr" className="soft">{String(size.width)+" × "+String(size.height)+" px"}</bdi>
      <span className="gap"/>
      {resize && <label className="ts-ratio"><input type="checkbox" checked={locked} onChange={event=>{
        lock(event.target.checked);
        if (event.target.checked) apply(dims(Math.min(width/size.width,height/size.height)));
      }}/>{tr("Keep proportions")}</label>}
    </div>
    {resize && <div className="chips">{[.25,.5,.75,1].map(scale=>{
      const next=dims(scale);
      return <button className="chip" key={scale} aria-pressed={width===next.width && height===next.height}
        onClick={()=>{lock(true);apply(next);}}>{scale*100}%</button>;
    })}</div>}
    <SettingsList settings={settings} values={locked?{...params,width,height}:params} onChange={change} expert={e.expert}/>
    {!resize && ((w>0 && w<size.width) || (h>0 && h<size.height)) &&
      <p role="status">{tr("This canvas cuts off part of the photo.")}</p>}
  </div>;
}
