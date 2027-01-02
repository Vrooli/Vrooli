import { useEffect, useState, type RefObject } from "react";
import type { Step } from "../api/steps";

interface Link {
  path:string;
  reference:boolean;
  selected:boolean;
}

type Point={left:number;top:number;width:number};

// Boxes resize with the chosen step and the image dimensions. Draw branches
// in the scroll area's coordinates so they continue to point at the right
// thumbnails while the board moves.
export function BoardLinks({row,steps,index}:{row:RefObject<HTMLDivElement>;steps:Step[];index:number}) {
  const [links,draw]=useState<{paths:Link[];width:number;height:number}>();
  // Parent refs attach after child layout effects. Read the row once the whole board has committed.
  useEffect(()=>{
    const strip=row.current;
    if (!strip || typeof ResizeObserver === "undefined") return;
    const boxes=Array.from(strip.querySelectorAll<HTMLElement>("[data-frame]"));
    const update=()=>{
      const points=new Map<string,Point>();
      const bounds=strip.getBoundingClientRect();
      for (const node of boxes) {
        const rect=node.getBoundingClientRect();
        points.set(node.dataset.frame??"",{left:rect.left-bounds.left+strip.scrollLeft,top:rect.top-bounds.top+strip.scrollTop,width:rect.width});
      }
      const paths:Link[]=[];
      const highest=Math.min(...Array.from(points.values(),p=>p.top));
      steps.forEach((s,i)=>{
        const end=points.get(s.id);
        if (!end) return;
        const previous=steps[i-1]?.id ?? "original";
        const add=(key:string,reference:boolean)=>{
          const start=points.get(key);
          if (!start) return;
          const y=Math.max(10,highest-44-28*(paths.length%4));
          const a=start.left+start.width/2;
          const b=end.left+end.width*(reference ? .75 : .45);
          const dx=18*Math.sign(b-a);
          const path=["M",a,start.top,"V",y+15,"Q",a,y,a+dx,y,"H",b-dx,"Q",b,y,b,y+15,"V",end.top].join(" ");
          paths.push({path,reference,selected:index===i || steps[index]?.id===key});
        };
        if(s.from && s.from!==previous) add(s.from,false);
        if(s.reference_step) add(s.reference_step,true);
      });
      draw({paths,width:strip.scrollWidth,height:strip.clientHeight});
    };
    const observer=new ResizeObserver(update);
    observer.observe(strip);
    boxes.forEach(box=>observer.observe(box));
    update();
    return ()=>observer.disconnect();
  },[row,steps,index]);
  if (!links?.paths.length)return null;
  return <svg className="ts-links" width={links.width} height={links.height} aria-hidden="true">
    {links.paths.map(({path,selected,reference},i)=><path key={i} d={path} stroke={selected?"var(--ruby)":"var(--soft)"} strokeDasharray={reference?"4 5":undefined}/>)}
  </svg>;
}
