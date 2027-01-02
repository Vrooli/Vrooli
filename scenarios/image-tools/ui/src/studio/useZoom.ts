import { useEffect, useRef, useState, type PointerEvent, type WheelEvent } from "react";
import { canUseViewerKeys, center, distance, fit, zoomAround, type Point } from "../photos/zoom";
import type { Size } from "./model";

// The stage and Photos share the same focus-point geometry. Coordinates are
// relative to the stationary frame, never the transformed picture.
export function useZoom(size:Size, disabled:boolean) {
  const ref=useRef<HTMLDivElement>(null);
  const [pan,setPan]=useState(fit);
  const pointers=useRef(new Map<number,Point>());
  const origin=useRef(center);
  const drag=useRef(false);
  const pixels=()=>Math.max(1,size.width/(ref.current?.clientWidth || size.width));

  function point(event:{clientX:number;clientY:number}) {
    const rect=ref.current?.parentElement?.getBoundingClientRect();
    return rect ? {x:event.clientX-rect.left-rect.width/2,y:event.clientY-rect.top-rect.height/2} : center;
  }
  function more(factor:number,at=center,delta=center) {
    const image=ref.current, frame=image?.parentElement;
    if (disabled || !image || !frame) return;
    const width=image.clientWidth, height=image.clientHeight;
    const w=frame.clientWidth,h=frame.clientHeight;
    setPan(old=>{
      const k=Math.max(1,Math.min(12,old.k*factor));
      if(k===1) return fit;
      return zoomAround(old,k,at,delta,Math.max(0,(width*k-w)/2),Math.max(0,(height*k-h)/2));
    });
  }
  function toggle(event:{clientX:number;clientY:number}) {
    more(pan.k===1?Math.max(2,pixels()):0,point(event));
  }
  function wheel(event:WheelEvent<HTMLDivElement>) {
    if (!event.ctrlKey && !event.metaKey && event.deltaY) more(Math.exp(-event.deltaY*.0025),point(event));
  }
  function start(event:PointerEvent<HTMLButtonElement>) {
    if(disabled) return;
    const at=point(event);
    drag.current=pointers.current.size>0;
    origin.current=at;
    pointers.current.set(event.pointerId,at);
    event.currentTarget.setPointerCapture(event.pointerId);
  }
  function move(event:PointerEvent<HTMLButtonElement>) {
    const last=pointers.current.get(event.pointerId);
    if(!last || disabled) return;
    const at=point(event);
    const other=Array.from(pointers.current.entries()).find(([id])=>id!==event.pointerId)?.[1];
    if(other) {
      const ratio=distance(at,other)/Math.max(1,distance(last,other));
      more(ratio,{x:(last.x+other.x)/2,y:(last.y+other.y)/2},{x:(at.x-last.x)/2,y:(at.y-last.y)/2});
    } else if(pan.k>1) more(1,center,{x:at.x-last.x,y:at.y-last.y});
    if(distance(origin.current,at)>4) drag.current=true;
    pointers.current.set(event.pointerId,at);
  }
  function end(event:PointerEvent<HTMLButtonElement>) {
    pointers.current.delete(event.pointerId);
  }
  useEffect(()=>{
    function key(event:KeyboardEvent){
      if(disabled || !canUseViewerKeys(event)) return;
      if(event.key==="+" || event.key==="=") more(1.3);
      if(event.key==="-") more(.77);
      if(event.key==="0") more(0);
      if(event.key==="1") setPan({...center,k:pixels()});
    }
    document.addEventListener("keydown",key);
    return ()=>document.removeEventListener("keydown",key);
  });
  return {ref,pan,more,toggle,wheel,start,move,end,drag};
}
