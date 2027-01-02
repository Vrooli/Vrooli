import { useRef, useState } from "react";
import { ArrowLeftRight, Image, Upload } from "lucide-react";
import type { Step } from "../api/steps";
import type { Tool } from "../api/tools.generated";
import { PhotoPicker } from "./PhotoPicker";
import { Preview } from "./Preview";
import { SettingsList } from "./SettingsList";
import { useAttachment } from "./useAttachment";
import type { Editor } from "./useEditor";
import { coords, moveFace, pickFace, reverseFaces } from "./faceSelection";
import "./faceSwap.css";

export function FaceMarker({point,zoom=1}:{point:unknown;zoom?:number}) {
  if (!point) return null;
  const {x,y}=coords(point);
  return <span aria-hidden className="ts-face-marker" style={{left:String(x*100)+"%",top:String(y*100)+"%",transform:"translate(-50%,-50%) scale("+String(1/zoom)+")"}}/>;
}

export function FaceSwap({editor:e,step,tool}:{editor:Editor;step:Step;tool:Tool}) {
  const {tr}=e;
  const [photos,setPhotos]=useState(false);
  const params=step.params??{};
  const source=step.reference_ref || e.steps.find(s=>s.id===step.reference_step)?.result_ref;
  const previous=e.steps.slice(0,e.selected).reverse().find(s=>!s.off);
  // Upload can finish after the user has already marked the target.
  const latest=useRef(e);
  latest.current=e;
  function choose(ref:string) {
    const editor=latest.current;
    if (!editor.prior) editor.patch({input_ref:ref,from:undefined,
      params:{...editor.step?.params,target_face:0,target_point:undefined,all_faces:false}});
    else editor.patch({reference_ref:ref,reference_step:undefined,
      params:{...editor.step?.params,source_face:0,source_point:undefined}});
    setPhotos(false);
  }
  const {attach,error,busy,cancel,bind,dropping}=useAttachment(choose);
  const selected=!!params.target_point;
  const all=params.all_faces===true;
  const controls=tool.settings.filter(({id})=>{
    if (["target_face","source_face","all_faces","source_point","target_point","match"].includes(id)) return false;
    if (id==="skin_target") return params.extent==="face_skin" || params.extent==="full_look";
    if (id==="seed" || id==="prompt") return e.expert;
    return true;
  });
  return <>
    {e.prior && <div className="ts-section">
      <h3>{tr("Face to replace")}</h3>
      <span id="ts-face-keys" hidden>{tr("Use arrow keys to move the marker.")}</span>
      <p className="soft">{tr("Tap a face in the main photo, or use the largest face.")}</p>
      <div className="chips">
        <button className="chip" aria-pressed={!selected && !all && !params.target_face}
          onClick={()=>e.patch({params:{...params,target_point:undefined,target_face:0,all_faces:false}})}>{tr("Largest face")}</button>
        <button className="chip" aria-pressed={all}
          onClick={()=>e.patch({params:{...params,target_point:undefined,target_face:0,all_faces:true}})}>{tr("Every face")}</button>
        {(selected || !!params.target_face) && <span role="status">{tr("Selected face")}</span>}
      </div>
    </div>}
    <div className="ts-section" ref={bind} data-drop={dropping}>
      <div className="ts-actions"><h3>{tr(e.prior?"Face to use":"Face to replace")}</h3><span className="gap"/>
        {source && e.prior && <button className="line" disabled={busy} onClick={()=>e.patch(reverseFaces(step,e.original,previous))}>
          <ArrowLeftRight size={16}/>{tr("Switch photos")}</button>}
      </div>
      {!e.prior ? <p className="soft">{tr("Choose a photo first.")}</p> : source ? <>
        <button className="ts-face-source" aria-label={tr("Tap a face to use")} aria-describedby="ts-face-keys"
          onKeyDown={event=>moveFace(event,e,"source")}
          onClick={event=>{
            const rect=event.currentTarget.getBoundingClientRect();
            if (event.detail && rect.width && rect.height) pickFace(e,"source",(event.clientX-rect.left)/rect.width,(event.clientY-rect.top)/rect.height);
            else if (!params.source_point) pickFace(e,"source",.5,.5);
          }}>
          <Preview source={source}/><FaceMarker point={params.source_point}/>
        </button>
        {params.source_point || params.source_face ?
          <button className="chip" onClick={()=>e.patch({params:{...params,source_face:0,source_point:undefined}})}>{tr("Largest face")}</button>
          : <p className="soft">{tr("Tap a face here to use it instead of the largest one.")}</p>}
      </> : <p className="soft">{tr("Choose a photo with the face you want to use.")}</p>}
      <div className="ts-actions">
        {busy ? <><span role="status">{tr("Adding picture…")}</span><button className="line" onClick={cancel}>{tr("Cancel")}</button></> : <>
          <button className="chip" onClick={()=>setPhotos(true)}><Image size={16}/>{tr("One of your photos")}</button>
          <label className="ts-file"><Upload size={16}/>{tr("From this device")}
            <input type="file" accept="image/*" onChange={event=>{void attach(event.target.files);event.target.value="";}}/>
          </label>
        </>}
      </div>
      {error && <p role="alert">{error}</p>}
      {photos && <PhotoPicker title={tr(e.prior?"Face to use":"Face to replace")} choose={ids=>{if(ids[0])choose("library:"+ids[0]);}} onClose={()=>setPhotos(false)}/>}
    </div>
    <details className="ts-section">
      <summary>{tr("Face settings")}</summary>
      <SettingsList settings={controls
        .map(s=>s.id==="face_strength" || s.id==="color_match"?{...s,type:"slider"}:s)}
        values={{...params,seed:step.seed}} onChange={e.field} expert={e.expert}/>
    </details>
  </>;
}
