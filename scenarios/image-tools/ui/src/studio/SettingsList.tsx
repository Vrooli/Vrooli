import { useId, useState } from "react";
import { Columns3, RotateCcw } from "lucide-react";
import type { ToolSetting } from "../api/tools.generated";
import { useWords } from "../app/words";
import type { Values } from "./model";
import "./settings.css";

type InputValue = string | number | boolean;
interface SettingsProps {
  settings: ToolSetting[];
  values: Values;
  onChange: (id: string, value: InputValue) => void;
  onTest?: (setting: ToolSetting) => void;
  expert?: boolean;
}

const positions = ["top-left","top","top-right","left","center","right","bottom-left","bottom","bottom-right"];
const isSpatial = (s:ToolSetting) => s.type==="pos" ||
  (s.options?.length===positions.length && positions.every(p=>s.options?.includes(p)));
const pairs = new Map([["start_ms","end_ms"],["width","height"],["width_in","height_in"],["x","y"],["tile_width","tile_height"]]);

// Each committed edit can save a revision and rerender an image. A prefix of a
// number (or a temporarily empty field) belongs only to the input.
function Numeric({setting:s, label, value, change}: {
  setting: ToolSetting; label: string; value: string | number; change: (n:number)=>void;
}) {
  const [draft,setDraft]=useState<string>();
  const id=useId();
  const tr=useWords();
  // Still animation uses 0 to request model defaults. Explicit frame counts
  // follow the same 5, 9, … progression as text-to-video (video/wan.go).
  const autoFrames=s.id==="frames" && s.min===0 && s.step===4;
  const min=autoFrames ? 5 : s.min;
  const step=s.step ?? 1;
  const n=Number(draft);
  const ticks=(n-(min??0))/step;
  const invalid=!!draft && !(autoFrames && n===0) && (
    !Number.isFinite(n) || (min!==undefined && n<min) || (s.max!==undefined && n>s.max) ||
    Math.abs(ticks-Math.round(ticks))>1e-7
  );
  return <span className="ts-numeric">
    <span dir="ltr">
      <input type="number" inputMode={step<1?"decimal":(min??-1)<0?undefined:"numeric"}
        aria-label={label} aria-invalid={invalid} aria-describedby={invalid?id:undefined}
        min={s.min} max={s.max} step={autoFrames?"any":step} value={draft??value}
        onFocus={e=>e.currentTarget.select()}
        onChange={e=>setDraft(e.currentTarget.value)}
        onKeyDown={e=>{
          if (e.key==="Escape") {
            e.stopPropagation();
            setDraft(undefined);
          } else if (e.key==="Enter") {
            e.preventDefault();
            if (!invalid) e.currentTarget.blur();
          }
        }}
        onBlur={()=>{
          if (!invalid && draft && n!==Number(value)) change(n);
          setDraft(undefined);
        }}/>
      {s.unit && <span>{s.unit}</span>}
    </span>
    {invalid && <small id={id} role="status">
      {autoFrames && <>{tr("Auto")} 0 · </>}<bdi dir="ltr">{min}–{s.max}</bdi> · {tr("Increment")} {step}
    </small>}
  </span>;
}

function Choices({setting:s, label, value, change, blockFill}: {
  setting:ToolSetting; label:string; value:string|number; change:(v:InputValue)=>void; blockFill:boolean;
}) {
  const group=useId();
  const tr=useWords();
  const spatial=isSpatial(s);
  const options=spatial?positions:s.options??[];
  const display=(option:string)=>{
    if (s.id==="extent" && option==="face_skin") return tr("Face and skin");
    if (s.id==="extent" && option==="full_look") return tr("Face, skin and hair colour");
    if (s.id==="skin_target") return tr(option==="source"?"Reference":"Original body");
    const text=tr(option).replace(/_/g," ");
    return (s.id==="format" ? text.toUpperCase() : text.charAt(0).toUpperCase()+text.slice(1))+(s.unit??"");
  };
  const select=(option:string)=>change(typeof s.default==="number"?Number(option):option);
  if (!spatial && options.length>4) return <select aria-label={label} value={value} onChange={e=>select(e.target.value)}>
    {options.map(option=><option key={option} value={option}>{display(option)}</option>)}
  </select>;
  return <div role="radiogroup" aria-label={label} dir={spatial?"ltr":undefined}
    className={spatial?"ts-positions":"ts-segments"} data-long={options.length===4 && options.some(v=>display(v).length>5)}>
    {options.map((option,i)=><label key={option} title={display(option)}>
      <input type="radio" name={group} value={option} checked={String(value)===option}
        disabled={blockFill && option==="fill"} aria-label={display(option)} onChange={()=>select(option)}
        onKeyDown={e=>{
          if (!spatial || (e.key!=="ArrowDown" && e.key!=="ArrowUp")) return;
          e.preventDefault();
          const index=(i+(e.key==="ArrowDown"?3:6))%9;
          const target=e.currentTarget.closest('[role="radiogroup"]')?.querySelectorAll("input")[index];
          target?.focus();
          target?.click();
        }}/>
      <span aria-hidden>{spatial?null:display(option)}</span>
    </label>)}
  </div>;
}

export function SettingsList({settings, values, onChange, onTest, expert}: SettingsProps) {
  const tr=useWords();
  // Mirror the two geometry modes in internal/ops/geometry.go. In particular,
  // an explicit crop offset overrides the anchor, and Fill needs both axes.
  const read=(id:string)=>values[id]??settings.find(s=>s.id===id)?.default;
  const fit=read("fit");
  const resize=!!fit && read("width")!==undefined && read("height")!==undefined;
  const crop=read("x")!==undefined && read("y")!==undefined;
  const oneSide=resize && (!Number(read("width")) || !Number(read("height")));
  const anchor=resize ? fit==="fill" : !Number(read("x")) && !Number(read("y"));
  const available=settings.filter(s=>s.id!=="gravity" || anchor);
  const compact=available.length<=2 && available.every(s=>s.more && s.type!=="draw");
  const hidden=available.filter(s=>s.more && !expert && !compact);
  const modified=(s:ToolSetting)=>{
    const value=values[s.id]??s.default;
    return typeof value==="string" ? value!==String(s.default) : value!==s.default;
  };
  const changed=hidden.filter(modified).length;
  const control=(s:ToolSetting)=>{
    // A manually framed crop clears gravity. Zero offsets then mean the
    // top-left corner, even though a new anchored crop defaults to center.
    const raw=values[s.id]??(s.id==="gravity" && crop ? "top-left" : s.default);
    const value=typeof raw==="string" || typeof raw==="number" ? raw : "";
    const change=(next:InputValue)=>onChange(s.id,next);
    const label=tr(isSpatial(s)?"Position":s.name);
    const name=<span>{label}{expert && <small>{s.id}</small>}</span>;
    const other=s.id==="width" ? "height" : s.id==="height" ? "width" : undefined;
    const required=other && (crop || (resize && (fit==="fill" || !Number(read(other)))));
    const numeric=<Numeric setting={required?{...s,min:1}:s} label={label} value={value} change={change}/>;
    if (s.type==="slider") {
      const reset=tr("Reset")+" · "+label+" ("+String(s.default)+(s.unit??"")+")";
      return <div className="ts-slider" key={s.id}>
        {name}
        {modified(s) && <button className="ts-reset" type="button" aria-label={reset} title={reset} onClick={()=>change(s.default)}><RotateCcw size={15}/></button>}
        {numeric}
        <input type="range" aria-label={label} aria-valuetext={String(value)+(s.unit??"")}
          min={s.min} max={s.max} step={s.step??1} value={value}
          onDoubleClick={()=>change(s.default)} onChange={e=>change(e.target.valueAsNumber)}/>
        {onTest && <button className="ts-test" type="button" title={tr("Test strip")} aria-label={tr("Test strip")+" · "+label} onClick={()=>onTest(s)}><Columns3 size={17}/></button>}
      </div>;
    }
    if (s.type==="number") return <label key={s.id} className="ts-control">{name}{numeric}</label>;
    if (s.type==="pos" || s.options?.length) return <div key={s.id} className="ts-options-field">
      <span>{name}{isSpatial(s) && <small>{tr(String(value))}</small>}</span><Choices setting={s} label={label} value={value} change={change} blockFill={oneSide}/>
      {s.id==="fit" && resize && <small>{tr(oneSide?"Set one side to 0 to keep proportions. Fill needs both sizes.":
        value==="fill"?"Crop to fill both dimensions. Choose which part to keep.":
        value==="stretch"?"Stretch to the exact size, even if the shape changes.":
        "Keep proportions and fit inside both dimensions.")}</small>}
    </div>;
    return <label key={s.id} className="ts-control">{name}
      {s.type==="switch" ? <input type="checkbox" checked={raw===true} onChange={e=>change(e.target.checked)}/>
        : s.type==="colour" ? <input aria-label={label} type="color" value={/^#[a-f\d]{6}$/i.test(String(value))?value:"#000000"} onChange={e=>change(e.target.value)}/>
        : <input aria-label={label} type="text" value={value} onChange={e=>change(e.target.value)}/>}
    </label>;
  };
  function rows(fields:ToolSetting[]) {
    return fields.map((s,i)=>{
      if (pairs.get(fields[i-1]?.id??"")===s.id) return null;
      const next=fields[i+1];
      if (!next || pairs.get(s.id)!==next.id) return control(s);
      return <div className="ts-pair" key={s.id}>{control(s)}{control(next)}</div>;
    });
  }
  return <div className="ts-controls">
    {rows(available.filter(s=>!hidden.includes(s)))}
    {!!hidden.length && <details><summary>{tr("More settings")} · {hidden.length}
      {!!changed && <span>{tr("Modified")} · {changed}</span>}
    </summary>{rows(hidden)}</details>}
  </div>;
}
