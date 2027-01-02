import { useId, useState, type ReactNode } from "react";
import { useTranslation } from "@/i18n";
import type { Interaction } from "./journeyChecks";

// The original index comes from the execution owner's observed endpoints.
// Only a hypothetical change in effective width is calculated here.
export function PointingModel({peak,target}:{peak:NonNullable<Interaction["peak"]>;target?:ReactNode}) {
  const {t,i18n}=useTranslation("workbench");
  const id=useId();
  const [scale,change]=useState(150);
  if(!(peak.width>0&&peak.distance>=0&&Number.isFinite(peak.bits)))return null;
  const proposed=peak.width*scale/100;
  const score=Math.log2(1+peak.distance/proposed);
  const number=(value:number,digits=1)=>value.toLocaleString(i18n.language,{maximumFractionDigits:digits});
  const bits=(value:number)=>t("bits",{value:number(value,2)});
  const width=(value:number)=>number(value)+" CSS px";
  const factor=300/Math.max(peak.distance+peak.width*1.5,peak.width*3);
  const center=14+Math.max(peak.distance*factor,peak.width*factor*1.5);
  const start=center-peak.distance*factor;
  return <section className="wb-pointing">
    <h3>{t("tryTargetWidth")}</h3>
    {target}
    <p>{t("widthBasis",{distance:number(peak.distance),width:number(peak.width)})}</p>
    <svg viewBox="0 0 332 74" aria-hidden="true">
      <path d={["M",start,20,"H",center,"M",start,54,"H",center].join(" ")} stroke="currentColor" strokeDasharray="3 4"/>
      {[peak.width,proposed].map((w,i)=>{
        const y=i===0?20:54;
        const size=Math.max(w*factor,1);
        return <g key={i} fill="currentColor">
          <circle cx={start} cy={y} r={4}/>
          <rect x={center-size/2} y={y-12} width={size} height={24} rx={4} fillOpacity={i===0?0.08:0.28} stroke="currentColor"/>
          <circle cx={center} cy={y} r={2}/>
        </g>;
      })}
    </svg>
    <label htmlFor={id}>{t("widthSlider")}</label>
    <input id={id} type="range" min={50} max={300} step={5} value={scale} aria-valuetext={width(proposed)}
      onChange={e=>change(Number(e.target.value))}/>
    <div className="wb-model-scores">
      <div><small>{t("widthCurrent")}</small><bdi>{width(peak.width)}</bdi><strong>{bits(peak.bits)}</strong></div>
      <output htmlFor={id}><small>{t("widthProposed")}</small><bdi>{width(proposed)}</bdi><strong>{bits(score)}</strong></output>
    </div>
    <small>{t("widthMethod")}</small>
  </section>;
}
