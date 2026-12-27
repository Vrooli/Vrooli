import { useEffect, useRef, useState, type PointerEvent, type ReactNode } from "react";
import { Columns2, Layers, Minus, Plus, X } from "lucide-react";
import { toolById } from "../api/tools.generated";
import { IconButton } from "../app/controls";
import type { Size } from "./model";
import { BrushSurface } from "./Brush";
import { Preview } from "./Preview";
import { Compare, Results } from "./Compare";
import { bandValues, updateSetting, wordTool, sketch } from "./model";
import { mediaUrl } from "./media";
import type { Editor } from "./useEditor";

function Bands({editor:e,children}:{editor:Editor;children:ReactNode}) {
  const setting = e.test;
  const step = e.step;
  if(!setting || !step || !e.prior) return children;
  const bands = bandValues(setting,e.phone?5:7);
  const width = 100/bands.length;
  return <div className="ts-bands">
    {bands.map((value,i)=><button key={i}
      style={{width:String(width)+"%",left:String(width*i)+"%"}}
      onClick={()=>{e.field(setting.id,value);e.setTest(undefined);}}>
      <span style={{width:String(100*bands.length)+"%",left:String(-100*i)+"%"}}>
        <Preview source={e.prior} step={updateSetting(step,setting.id,value)} size={640}/>
      </span>
      <b>{value}{setting.unit}</b>
    </button>)}
  </div>;
}

function Blank({editor:e}:{editor:Editor}) {
  const step=e.step;
  const input=step?.input_ref;
  const reference=step?.reference_ref;
  return <div className="ts-blank">
    {!input && !reference && !e.paint && !e.busy && step && (e.card===wordTool || e.card===sketch) &&
      <button className="ts-sketch" onClick={()=>e.brush(undefined,true)}>
        <svg viewBox="0 0 228 112" aria-hidden="true" fill="none" stroke="currentColor" strokeLinecap="round" strokeLinejoin="round">
          <path d="M5 88q38-4 58 1m106-3q33 2 51-2M16 97l20-1m133 3 27-1M45 104l24-1m52 2 31-1" opacity=".5"/>
          <path d="M42 94q14 0 23-10l12 1 11-7 29-6 22 5 13 11 18 4m-91 2 53 1m-39-9 17-2m-12-8 5-41 20-1 6 40M99 34l1-4 25-1 1 5m-22-5 1-12 16 1v11m-19-12 11-8 11 9m-11-9V4m-2 68V62q2-4 6 0v10m-5-31v3m2 6v3"/>
          <path stroke="#c32e4d" strokeWidth="3" d="M102 47l20-6m-21 18 23-7"/>
          <path className="ts-beam" d="M132 22l69-10m-69 13 59 6" stroke="#c32e4d"/>
          <path d="M34 36q6-1 9 4 2-5 10-6m-1 17q5 0 7 3 3-4 7-4"/>
        </svg>
        <span>{e.tr("Sketch on this canvas")}</span>
        <small dir="ltr">{String(e.size.width)+" × "+String(e.size.height)+" px"}</small>
      </button>}
    {input && <img className="ts-guide" src={mediaUrl(e.libraryId,input)} alt={e.tr("The original")}/>}
    {reference && <img className="ts-pin" src={mediaUrl(e.libraryId,reference)} alt={e.tr("Reference photo")}/>}
  </div>;
}

const fit = {z:1,x:0,y:0};
function useZoom(size:Size, disabled:boolean) {
  const ref = useRef<HTMLDivElement>(null);
  const [pan,setPan] = useState(fit);
  const pointers = useRef(new Map<number,[number,number]>());
  const drag = useRef(false);
  const pixels = ()=>Math.max(1, size.width/(ref.current?.clientWidth || size.width));
  const more = (delta:number)=>setPan(p=>delta===0 ? fit : {...p,z:Math.max(1,Math.min(12,p.z*delta))});
  function toggle(){setPan(p=>p.z===1 ? {x:0,y:0,z:Math.max(2,pixels())}:fit);}
  function start(e: PointerEvent<HTMLButtonElement>){
    if(disabled) return;
    drag.current=pointers.current.size>0;
    pointers.current.set(e.pointerId,[e.clientX,e.clientY]);
    e.currentTarget.setPointerCapture(e.pointerId);
  }
  function move(e: PointerEvent<HTMLButtonElement>){
    const last=pointers.current.get(e.pointerId);
    if(!last) return;
    const [x,y]=last;
    const deltaX=e.clientX-x,deltaY=e.clientY-y;
    const other=Array.from(pointers.current.entries()).find(([id])=>id!==e.pointerId)?.[1];
    if(other){
      const [a,b]=other;
      more(Math.hypot(a-e.clientX,b-e.clientY)/Math.max(1,Math.hypot(a-x,b-y)));
    } else if(pan.z>1) {
      setPan(p=>({...p,x:p.x+deltaX,y:p.y+deltaY}));
    }
    if(Math.abs(deltaX)+Math.abs(deltaY)>2) drag.current=true;
    pointers.current.set(e.pointerId,[e.clientX,e.clientY]);
  }
  function end(e:PointerEvent<HTMLButtonElement>) {pointers.current.delete(e.pointerId);}
  useEffect(()=>{
    function key(event:KeyboardEvent){
      if(disabled || document.querySelector("dialog[open]") || !(event.target instanceof HTMLElement) || event.target.closest("input,textarea,dialog,select") || event.ctrlKey || event.metaKey) return;
      if(event.key==="+" || event.key==="=") more(1.3);
      if(event.key==="-") more(.77);
      if(event.key==="0") more(0);
      if(event.key==="1") setPan({x:0,y:0,z:pixels()});
    }
    document.addEventListener("keydown",key);
    return ()=>document.removeEventListener("keydown",key);
  });
  return {ref,pan,more,toggle,start,move,end,drag};
}

export function Stage({editor:e}:{editor:Editor}) {
  const {tr,phone,video,size,current,prior,step,original,test,paint}=e;
  const [held,setHeld] = useState(false);
  const [time,setTime]=useState(0);
  const zoom = useZoom(size,!!paint||!!e.sheet);
  const {x,y,z}=zoom.pan;
  const delay=useRef<number>();
  useEffect(()=>()=>window.clearTimeout(delay.current),[]);
  const cropping=!held && !step?.off && step?.tool===toolById.crop?.id;
  const bounds=held && e.opening.photo ? e.opening.photo : size;
  const ratio=cropping ? (Number(step?.params?.width)||bounds.width)/(Number(step?.params?.height)||bounds.height) : bounds.width/bounds.height;
  const draft = !!step && !step.off && (e.dirty || !step.result_ref) && !!prior;
  const media = held ? original : draft ? prior : current;
  const clip = video && !/\.(png|gif|jpg|webp|apng)$/i.test(media);
  const currentURL=mediaUrl(e.libraryId,media);
  const mask=e.area?.ref;
  const dimensions={width:"min(100cqw, "+String(100*ratio)+"cqh)", aspectRatio: ratio};
  if(e.compare) return <Compare editor={e}/>;
  if(e.takes) return <Results editor={e}/>;
  return <div className="ts-stage" data-clip={clip}>
    <div className="ts-bounds">
      <div className="ts-figure" ref={zoom.ref} aria-busy={e.busy || e.pendingArea || e.sizing}
        style={{...dimensions,transform:["translate(",x,"px,",y,"px) scale(",z,")"].join("")}}
        onWheel={event=>{if(!paint) zoom.more(event.deltaY<0?1.1:.91);}}>
        {clip ? <video src={currentURL} controls playsInline onTimeUpdate={event=>setTime(Math.round(event.currentTarget.currentTime*1000))}><track kind="captions"/></video> :
        <Bands editor={e}>
          {e.blank ? <Blank editor={e}/> : <button className="ts-picture" disabled={!!paint} aria-label={tr("Tap a thing")}
            onPointerDown={zoom.start} onPointerMove={zoom.move} onPointerUp={zoom.end} onPointerCancel={zoom.end}
            onDoubleClick={()=>{window.clearTimeout(delay.current);zoom.toggle();}}
            onClick={event=>{
              if(zoom.drag.current || video) return;
              if(event.detail===0) {e.findArea();return;}
              const rect=event.currentTarget.getBoundingClientRect();
              const dx=(event.clientX-rect.left)/rect.width,dy=(event.clientY-rect.top)/rect.height;
              window.clearTimeout(delay.current);
              delay.current=window.setTimeout(()=>void e.tap(dx,dy),250);
            }}>
              <Preview source={media} step={draft && !held ? step : undefined} size={1024} alt={e.source.title}/>
              {mask && !paint && <span className="ts-masked" style={{maskImage:"url("+mediaUrl(e.libraryId,mask)+")"}}/>}
            </button>}
          {paint && <BrushSurface paint={paint} change={e.setPaint} size={size}/>}
        </Bands>}
      </div>
    </div>
    {!e.blank && !paint && <div className="ts-under">
      {test ? <>
        <strong>{tr(test.name)}</strong>{tr("Tap the band you like")}
        <IconButton label={tr("Close")} onClick={()=>e.setTest(undefined)}><X size={18}/></IconButton>
      </> : clip ? <>
        <output>{(time/1000).toFixed(2)+" s"}</output>
        {e.card && e.card!==toolById.video_stills ? <>
          <button className="chip" onClick={()=>e.field("start_ms",time)} disabled={time>120000}>{tr("Start here")}</button>
          <button className="chip" onClick={()=>e.field("end_ms",time)} disabled={time>120000}>{tr("End here")}</button>
        </> : <button className="chip" disabled={time>120000} onClick={()=>{
          if (e.card && e.card===toolById.video_stills) e.field("timestamps_ms",[time]);
          else if (toolById.video_stills) e.addTool(toolById.video_stills,{timestamps_ms:[time]});
        }}>{tr("Save this frame")}</button>}
      </> : <>
        {original && <button className="chip" aria-label={tr("Before")} aria-pressed={held}
          onPointerDown={ev=>{ev.currentTarget.setPointerCapture(ev.pointerId);setHeld(true);}}
          onPointerUp={()=>setHeld(false)} onLostPointerCapture={()=>setHeld(false)} onBlur={()=>setHeld(false)}
          onKeyDown={ev=>{if(ev.key===" " || ev.key==="Enter")setHeld(true);}} onKeyUp={()=>setHeld(false)}>
          <Columns2 size={15}/>{!phone && tr("Before")}</button>}
        {phone && <span className="gap"/>}
        <button className="chip" aria-label={tr("Take apart")} onClick={()=>e.findArea()}><Layers size={16}/>{!phone && tr("Take apart")}</button>
        {!phone && <><span className="gap"/><div className="ts-zoom">
          <IconButton label={tr("Zoom out")} onClick={()=>zoom.more(.8)}><Minus size={17}/></IconButton>
          <button onClick={()=>zoom.more(0)}>{z===1?tr("Fit"):String(Math.round(z*100))+"%"}</button>
          <IconButton label={tr("Zoom in")} onClick={()=>zoom.more(1.25)}><Plus size={17}/></IconButton>
        </div></>}
      </>}
    </div>}
    {e.target && !e.pendingArea && <button className="ts-progress" onClick={()=>e.locate("")}>{tr("Tap in the photo")} · {e.target} <X size={16}/></button>}
    {e.pendingArea && <div role="status" className="ts-progress">{tr("Finding the edge…")}</div>}
    {e.imageError ? <div role="alert" className="ts-progress">{tr("This photo could not be opened.")} <button className="line" onClick={()=>void e.reloadImage()}>{tr("Try again")}</button></div> :
      e.sizing && !e.busy && <div role="status" className="ts-progress">{tr("Loading…")}</div>}
  </div>;
}
