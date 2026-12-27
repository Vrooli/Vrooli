import { useRef, useState, type PointerEvent } from "react";
import { Crop } from "lucide-react";
import { Sheet } from "../app/controls";
import { mediaUrl } from "./media";
import { useImageFacts } from "./useImageFacts";
import { centered, dragFrame, frameOf, type Handle, type Rectangle } from "./crop";
import type { Size } from "./model";
import type { Editor } from "./useEditor";
import "./crop.css";

const ratios=[["As taken",0],["1:1",1],["4:3",4/3],["16:9",16/9],["3:4",.75],["9:16",9/16]] as const;
const handles=[["move","Move the crop"],["nw","Resize from top left"],["ne","Resize from top right"],
  ["sw","Resize from bottom left"],["se","Resize from bottom right"]] as const;
const arrows:Record<string,[number,number]>={
  ArrowLeft:[-1,0],ArrowRight:[1,0],ArrowUp:[0,-1],ArrowDown:[0,1],
};

interface Drag {
  pointer:number;
  startX:number;
  startY:number;
  from:Rectangle;
  handle:Handle;
}

function Frame({editor:e,source,bounds,close}:{editor:Editor;source:string;bounds:Size;close:()=>void}) {
  const {tr}=e;
  const board=useRef<HTMLDivElement>(null);
  const drag=useRef<Drag>();
  const [rect,setRect]=useState(()=>frameOf(e.step?.params??{},bounds));
  function begin(ev:PointerEvent<HTMLButtonElement>,handle:Handle) {
    if (drag.current || ev.button!==0) return;
    ev.currentTarget.setPointerCapture(ev.pointerId);
    drag.current={pointer:ev.pointerId,startX:ev.clientX,startY:ev.clientY,from:rect,handle};
  }
  function move(ev:PointerEvent<HTMLButtonElement>) {
    const d=drag.current;
    if (!d || d.pointer!==ev.pointerId || !board.current) return;
    const view=board.current.getBoundingClientRect();
    if (!view.width || !view.height) return;
    setRect(dragFrame(d.from,bounds,d.handle,(ev.clientX-d.startX)*bounds.width/view.width,
      (ev.clientY-d.startY)*bounds.height/view.height));
  }
  function end(ev:PointerEvent<HTMLButtonElement>) {
    if (drag.current?.pointer===ev.pointerId) drag.current=undefined;
  }
  const pct=(n:number)=>String(n*100)+"%";
  return <Sheet wide title={tr("Frame the crop")} onClose={close}>
    <div className="ts-crop">
      <div className="ts-crop-board" ref={board} dir="ltr">
        <img src={source} alt="" draggable={false}/>
        <div className="ts-crop-box" style={{
          left:pct(rect.x/bounds.width),top:pct(rect.y/bounds.height),
          width:pct(rect.width/bounds.width),height:pct(rect.height/bounds.height),
        }}>
          {handles.map(([id,name])=><button key={id} data-handle={id} aria-label={tr(name)}
            onPointerDown={ev=>begin(ev,id)} onPointerMove={move} onPointerUp={end}
            onLostPointerCapture={end} onPointerCancel={end} onKeyDown={ev=>{
              const direction=arrows[ev.key];
              if (!direction) return;
              ev.preventDefault();
              const amount=ev.shiftKey?10:1;
              setRect(dragFrame(rect,bounds,id,direction[0]*amount,direction[1]*amount));
            }}/>)}
        </div>
      </div>
      <div className="chips">{ratios.map(([title,ratio])=><button className="chip" key={title} onClick={()=>setRect(centered(bounds,ratio))}>{tr(title)}</button>)}</div>
      <p className="soft">{tr(e.phone?"Drag the frame or its corners.":"Drag the frame or its corners. Use arrow keys to adjust by one pixel.")}</p>
      <div className="ts-actions">
        <output dir="ltr">{String(rect.width)+" × "+String(rect.height)+" px"}</output>
        <span className="gap"/>
        <button className="line" onClick={close}>{tr("Cancel")}</button>
        <button className="solid" onClick={()=>{e.patch({params:{...e.step?.params,...rect,gravity:undefined}});close();}}>{tr("Use this crop")}</button>
      </div>
    </div>
  </Sheet>;
}

export function CropControls({editor:e}:{editor:Editor}) {
  const source=mediaUrl(e.libraryId,e.prior);
  const original=e.original===e.prior?e.opening.photo:undefined;
  const prior=useImageFacts(original ? "" : source);
  const bounds=original ?? prior.data?.size;
  const [open,setOpen]=useState(false);
  if (!source) return <p className="soft">{e.tr("Choose a photo first.")}</p>;
  if (prior.error) return <p role="alert">{e.tr("This photo could not be opened.")} <button className="line" onClick={()=>void prior.refetch()}>{e.tr("Try again")}</button></p>;
  if (!bounds) return <p role="status">{e.tr("Loading…")}</p>;
  return <>
    <button className="ts-pick ts-frame-button" onClick={()=>setOpen(true)}><Crop size={17}/>{e.tr("Frame the crop")}</button>
    <div className="chips">{ratios.map(([title,ratio])=>
      <button key={title} className="chip" onClick={()=>e.patch({params:{...centered(bounds,ratio)}})}>{e.tr(title)}</button>)}</div>
    {open && <Frame key={source} editor={e} source={source} bounds={bounds} close={()=>setOpen(false)}/>}
  </>;
}
