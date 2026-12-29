import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { X } from "lucide-react";
import { compare } from "../api/diff";
import { IconButton } from "../app/controls";
import { explainError } from "../app/problems";
import { mediaBytes, mediaUrl } from "./media";
import { toolName } from "./model";
import { Preview } from "./Preview";
import type { Editor } from "./useEditor";

export function Ring() {
  return <svg viewBox="0 0 100 80" preserveAspectRatio="none" className="ts-ring" aria-hidden="true">
    <path d="M86 11 C59 -5 7 4 4 35 C-2 85 93 91 96 44 C98 14 58 -3 15 16"/>
  </svg>;
}
export function Results({editor:e}:{editor:Editor}) {
  return <section className="ts-stage">
    <div className="ts-results">
      {e.step?.results?.map((r,i)=><button key={r.ref+String(i)} aria-label={e.tr("Take")+" "+String(i+1)} onClick={()=>e.chooseResult(r)}>
        <Preview source={r.ref}/>{r.ref===e.current && <Ring/>}
      </button>)}
    </div>
    <div className="ts-under">
      <button className="plain" onClick={()=>{e.setTakes(false);e.setCompare(true);}}>{e.tr("Compare two")}</button>
      <IconButton label={e.tr("Close")} onClick={()=>e.setTakes(false)}><X size={18}/></IconButton>
    </div>
  </section>;
}

export function Compare({editor:e}:{editor:Editor}) {
  const {tr,step,current,original,libraryId}=e;
  const options = new Map<string,string>();
  if(original) options.set(original,tr("The original"));
  e.picture?.versions.forEach((v,i)=>{if(v.result_ref && v.result_ref!==original)options.set(v.result_ref,tr("Version")+" "+String(i+1));});
  e.steps.forEach((s,i)=>{if(s.result_ref) options.set(s.result_ref,String(i+1)+" · "+tr(toolName(s)));});
  if (step?.results && step.results.length>1) step.results.forEach((r,i)=>options.set(r.ref,tr("Take")+" "+String(i+1)));
  if(current && !options.has(current))options.set(current,tr("This photo"));
  const choices=Array.from(options);
  const [a,setA]=useState(e.prior && e.prior!==current && options.has(e.prior) ? e.prior : choices.find(([ref])=>ref!==current)?.[0] ?? original);
  const [b,setB]=useState(current);
  const [wipe,setWipe]=useState(50);
  const [closer,setCloser]=useState(false);
  const [heat,setHeat]=useState(false);
  const srcA=mediaUrl(libraryId,a),srcB=mediaUrl(libraryId,b);
  const difference=useQuery({
    queryKey:["pixel-difference",libraryId,a,b], enabled:heat && !!a && !!b, retry:false,
    queryFn:async()=>{
      const [base,other]=await Promise.all([mediaBytes(srcA),mediaBytes(srcB)]);
      return compare({base,compare:other,includeHeatmap:true});
    },
  });
  const stats=difference.data;
  const overlay=heat && stats?.heatmapRef && mediaUrl(libraryId,stats.heatmapRef);
  return <section className="ts-compare">
    <div className="ts-wipe">
      {srcB && <img alt={options.get(b)} src={overlay||srcB} style={{transform:closer?"scale(2.2)":""}}/>}
      {srcA && !overlay && <div style={{clipPath:"inset(0 "+String(100-wipe)+"% 0 0)"}}><img alt={options.get(a)} src={srcA} style={{transform:closer?"scale(2.2)":""}}/></div>}
      {!overlay && <><i style={{left:String(wipe)+"%"}}/><input type="range" dir="ltr" aria-label={tr("Compare")} value={wipe} onChange={ev=>setWipe(ev.target.valueAsNumber)}/></>}
    </div>
    <div className="ts-actions">
      {([a,b]).map((value,i)=><select aria-label={tr("Compare")+" "+String(i+1)} key={i} value={value} onChange={ev=>{
        const next=ev.target.value;
        if(i===0) {
          if(next===b)setB(a);
          setA(next);
        } else {
          if(next===a)setA(b);
          setB(next);
        }
      }}>
        {choices.map(([ref,name])=><option key={ref} value={ref}>{name}</option>)}
      </select>)}
      {!e.phone && <button className="line" onClick={()=>{
        const currentIndex=choices.findIndex(([ref])=>ref===b);
        setA(b);setB(choices[(currentIndex+1)%choices.length]?.[0] ?? original);
      }}>{tr("Next pair")}</button>}
      <button className="line" aria-pressed={closer} onClick={()=>setCloser(!closer)}>{tr("Look closer")}</button>
      {e.expert && <button className="line" aria-pressed={heat} onClick={()=>setHeat(!heat)}>{tr("Heat map")}</button>}
      <IconButton label={tr("Close")} onClick={()=>e.setCompare(false)}><X size={19}/></IconButton>
    </div>
    {heat && difference.error && <p role="alert">{tr(explainError(difference.error).message)} <button className="line" onClick={()=>void difference.refetch()}>{tr("Try again")}</button></p>}
    {heat && !difference.error && <p role="status">{stats ? stats.dimensionsMatch ?
      <bdi dir="ltr">{stats.changedPixels.toString()+" / "+stats.totalPixels.toString()+" px · "+(stats.changedFraction*100).toFixed(2)+"% · SSIM "+stats.ssim.toFixed(4)}</bdi> :
      tr("The sizes differ.") : tr("Loading…")}</p>}
  </section>;
}
