import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { ChevronDown, ChevronUp, Ellipsis, Eye, EyeOff, Pen, Plus, Wand2, X } from "lucide-react";
import { IconButton } from "../app/controls";
import { stepsApi, type Step } from "../api/steps";
import { toolById, toolGroups, type Tool } from "../api/tools.generated";
import { asksFor, cardTools, clipTools, crop, ideas, wordTool, explainFailure, isCheckerMissing, isModel, light, newStep, promptOf, toolName, type Idea, type Values } from "./model";
import { InPicture } from "./InPicture";
import { BrushCard } from "./Brush";
import { Preview } from "./Preview";
import { SettingsList } from "./SettingsList";
import { ToolIcon } from "./ToolIcon";
import { Ingredients, ModelFields, Run } from "./Makers";
import { useMaker } from "./useMaker";
import type { Editor } from "./useEditor";

function Ideas({editor:e,looks=false}:{editor:Editor;looks?:boolean}) {
  const {tr}=e;
  const visible=looks?ideas:ideas.filter(i=>i.when==="photo" || i.when===(e.tone?.dark?"dark":"light"));
  function choose(idea:Idea) {
    if(e.card===idea.tool) e.patch({params:newStep(idea.tool,idea.settings).params});
    else e.addTool(idea.tool,idea.settings);
  }
  return <div className={looks?"ts-looks":"ts-ideas"}>
    {looks && light && <button onClick={()=>light && choose({name:"",tool:light,settings:{}})}><span><Preview source={e.card ? e.prior:e.current}/></span>{tr("As taken")}</button>}
    {visible.slice(0,looks?8:6).map(idea=><button key={idea.name} onClick={()=>choose(idea)}>
      <span><Preview source={e.card?e.prior:e.current} step={newStep(idea.tool,idea.settings,undefined,"idea")}/></span>{tr(idea.name)}
    </button>)}
  </div>;
}

function Home({editor:e}:{editor:Editor}) {
  const {tr}=e;
  if(e.blank) return <button className="solid" onClick={()=>wordTool && e.addTool(wordTool)}>{tr("New picture")}</button>;
  if(e.video) return <ToolList editor={e} tools={clipTools}/>;
  return <>
    <Ideas editor={e}/>
    {e.tone?.monochrome && toolById.old_photo_restore && <button className="ts-pick" onClick={()=>{if(toolById.old_photo_restore)e.addTool(toolById.old_photo_restore);}}><Wand2 size={16}/>{tr(toolById.old_photo_restore.name)}</button>}
    <InPicture editor={e}/>
  </>;
}

function ToolList({editor:e,tools}:{editor:Editor;tools:Tool[]}) {
  return <div className="ts-list">{tools.map(tool=><button key={tool.id} className="line" onClick={()=>e.addTool(tool)}>
    <ToolIcon icon={tool.icon}/><span>{e.tr(tool.name)}{e.expert && <small>{tool.id}</small>}</span>
  </button>)}</div>;
}

function Shelf({editor:e}:{editor:Editor}) {
  const {group,panel,query,tr}=e;
  const saved=useQuery({queryKey:["saved-tools",e.libraryId],queryFn:()=>stepsApi.list({kind:"tool"}),retry:false});
  const available=e.video?clipTools:cardTools.filter(tool=>tool.engine!=="video");
  const narrow=group && group!=="all" && panel!=="search";
  const filtered=available.filter(t=>(!narrow || t.group===group) &&
    [tr(t.name),t.id,t.line,t.summary].join(" ").toLowerCase().includes(query.trim().toLowerCase()));
  if(group==="effect" && narrow) return <div className="ts-tiles">{filtered.map(tool=>
    <button key={tool.id} onClick={()=>e.addTool(tool)}><span><Preview source={e.current} step={newStep(tool,{},undefined,"tile")}/></span>{tr(tool.name)}</button>
  )}</div>;
  return <>
    {panel==="search" && !!query.trim() && <button className="ts-pick" onClick={()=>document.querySelector<HTMLFormElement>(".ts-command")?.requestSubmit()}><Wand2 size={18}/>{tr("Show the plan")}</button>}
    {!narrow && [false,true].map(builtin=>{
      const matches=saved.data?.filter(tool=>!!tool.builtin===builtin && tool.title.toLowerCase().includes(query.trim().toLowerCase()));
      return !!matches?.length && <div key={String(builtin)} className="ts-list"><h3>{tr(builtin?"Looks":"Your tools")}</h3>
        {matches.map(tool=><button key={tool.id} className="line" onClick={()=>e.applyTool(tool)}><ToolIcon icon="book"/>{tool.title}</button>)}
      </div>;
    })}
    {Array.from(new Set(filtered.map(t=>t.group))).map(name=><div key={name} className="ts-section">
      {!narrow && <h3>{tr(toolGroups[name]??name)}</h3>}
      <ToolList editor={e} tools={filtered.filter(t=>t.group===name)}/>
    </div>)}
    {!filtered.length && <p className="soft">{tr("No matching tools.")}</p>}
  </>;
}

function Light({editor:e,tool,step}:{editor:Editor;tool:Tool;step?:Step}) {
  return <>
    <Ideas editor={e} looks/>
    <button className="ts-pick" onClick={()=>{
      const settings=ideas.find(i=>i.when===(e.tone?.dark?"dark":"light"))?.settings??{};
      if(step)e.patch({params:newStep(tool,settings).params});else e.addTool(tool,settings);
    }}><Wand2 size={17}/>{e.tr("Fix the light for me")}</button>
    <div className="ts-section">
      <SettingsList settings={tool.settings} values={step?.params??{}} onChange={e.field} expert={e.expert}
        onTest={setting=>{if(!step)e.addTool(tool);e.setTest(setting);}}/>
    </div>
    {step && <button className="ts-pick" onClick={()=>e.findArea(true)}><Preview source={step.mask_ref || e.prior}/><span>{e.tr(step.mask_ref?"Selected area":"Whole photo")}</span><ChevronDown size={14}/></button>}
    <ToolList editor={e} tools={cardTools.filter(t=>t.group==="light" && t!==tool)}/>
  </>;
}

function VideoFields({editor:e,tool,step}:{editor:Editor;tool:Tool;step:Step}) {
  const operations=step.params?.frame_operations;
  const first:unknown=Array.isArray(operations)?operations[0]:undefined;
  const frame:Values=first && typeof first==="object" && "params" in first && first.params && typeof first.params==="object" ? {...first.params} : {};
  const times=step.params?.timestamps_ms;
  const [text,setText]=useState<string>();
  return <>
    <p className="soft">{e.tr("Times are in milliseconds. Use the first two minutes of a clip.")}</p>
    {light && tool===toolById.video_edit && <>
      <h3>{e.tr("Looks")}</h3>
      <div className="chips">{ideas.filter(i=>i.tool===light || i.tool===toolById.filter).map(i=>
        <button key={i.name} className="chip" onClick={()=>e.field("frame_operations",[{operation:i.tool.id,params:i.settings}])}>{e.tr(i.name)}</button>)}</div>
      <h3>{e.tr("Light")}</h3>
      <SettingsList settings={light.settings} values={frame} onChange={(id,value)=>{
        const next={...frame,[id]:value};
        e.field("frame_operations",[{operation:light?.id,params:next}]);
      }}/>
    </>}
    {tool===toolById.video_stills && <label className="ts-control">{e.tr("Frame times in milliseconds")}
      <input type="text" value={text ?? (Array.isArray(times)?times.join(", "):"0")} onChange={event=>{
        const next=event.target.value;
        setText(next);
        const numbers=next.split(/[,\s]+/).filter(Boolean).map(Number);
        if (numbers.length && numbers.every(n=>Number.isInteger(n) && n>=0 && n<=120000)) e.field("timestamps_ms",numbers);
      }} onBlur={()=>setText(undefined)}/>
    </label>}
    <SettingsList settings={tool.settings.filter(s=>s.id!=="frame_operations" && s.id!=="timestamps_ms")} values={step.params??{}} onChange={e.field} expert={e.expert}/>
  </>;
}

function Shape({editor:e,step}:{editor:Editor;step:Step}) {
  return <div className="ts-section">
    <h3>{e.tr("Shape")}</h3>
    <div className="ts-shapes">{([["Wide",1216,832],["Square",1024,1024],["Tall",832,1216]] as const).map(([name,width,height])=>
      <button key={name} aria-pressed={(step.params?.width??1216)===width && (step.params?.height??832)===height}
        onClick={()=>e.patch({params:{...step.params,width,height}})}>
        <i style={{width:width/42,height:height/42}}/>{e.tr(name)}
      </button>)}</div>
  </div>;
}

function CropFields({editor:e,step}:{editor:Editor;step:Step}) {
  const dim=e.opening.photo??e.size;
  const {width:w,height:h}=dim;
  function choose(ratio:number) {
    const width=ratio?Math.min(w,Math.floor(h*ratio)):w;
    const height=ratio?Math.min(h,Math.floor(w/ratio)):h;
    e.patch({params:{width,height,x:Math.floor((w-width)/2),y:Math.floor((h-height)/2)}});
  }
  return <>
    <div className="chips">
      {([["As taken",0],["1:1",1],["4:3",4/3],["16:9",16/9],["3:4",.75],["9:16",9/16]] as const).map(([title,ratio])=>
        <button key={title} className="chip" onClick={()=>choose(ratio)}>{e.tr(title)}</button>)}
    </div>
    {crop && <SettingsList settings={crop.settings.map(s=>({...s,more:false}))} values={step.params??{}} onChange={e.field}/>}
    <div className="ts-section"><ToolList editor={e} tools={cardTools.filter(t=>t.group==="cut" && t!==crop)}/></div>
  </>;
}

function Fields({editor:e,tool,step}:{editor:Editor;tool:Tool;step:Step}) {
  const {tr}=e;
  if (step.plates?.length) return <>
    <div className="ts-grid">
      {step.plates.map((p,i)=><button key={i} onClick={()=>{
        const plates=step.plates?.slice()??[];
        if (plates[0]) {
          const first=plates[0].ref;
          plates[0]={...plates[0],ref:p.ref};plates[i]={...p,ref:first};
          e.patch({plates});
        }
      }}><Preview source={p.ref}/></button>)}
    </div>
    <p className="soft">{e.tr("Tap a picture to swap it with the first one.")}</p>
  </>;
  if (e.video) return <VideoFields key={step.id} editor={e} step={step} tool={tool}/>;
  if (tool===crop) return <CropFields editor={e} step={step}/>;
  const area=<div className="ts-section">
    <h3>{tr("On")}</h3>
    <button className="ts-pick" onClick={()=>e.findArea(true)}>
      <Preview source={step.mask_ref || e.prior}/><span>{tr(step.mask_ref?"Selected area":"Whole photo")}</span><ChevronDown size={14}/>
    </button>
  </div>;
  return <>
    {!!e.prior && area}
    {asksFor(tool,"prompt") && <div className="ts-section">
      <h3>{tr(e.blank?"What should it be?":"What should it be instead?")}</h3>
      <textarea rows={e.blank?3:2} value={promptOf(step)} aria-label={tr("What should it be?")} onChange={ev=>e.field("prompt",ev.target.value)}/>
    </div>}
    {isModel(tool) ? <Ingredients editor={e} step={step}/> :
      asksFor(tool,"overlay") && <button className="ts-bring" onClick={()=>e.setSheet("bring")}><Plus size={16}/>{tr("A picture")}</button>}
    {e.blank && tool.settings.some(s=>s.id==="width") && <Shape editor={e} step={step}/>}
    {!!tool.settings.length && <div className="ts-section"><SettingsList settings={tool.settings.filter(s=>s.id!=="variations" && !(step.generation_only && (s.id==="width_in" || s.id==="height_in")))}
      values={{...step.params,seed:step.seed}} onChange={e.field} onTest={!isModel(tool)?e.setTest:undefined} expert={e.expert}/></div>}
  </>;
}

function ModelCard({editor:e,step,tool}:{editor:Editor;step:Step;tool:Tool}) {
  const maker=useMaker(e,step);
  return <>
    <div className="ts-body">
      <Fields editor={e} step={step} tool={tool}/>
      <ModelFields editor={e} step={step} maker={maker}/>
    </div>
    <Run key={step.id} editor={e} step={step} maker={maker}/>
  </>;
}

function Area({editor:e}:{editor:Editor}) {
  const {tr,area}=e;
  return <>
    <div className="ts-in"><button onClick={()=>e.brush(area?.ref)}><Pen size={16}/>{tr("Fix the edge")}</button>
      <button onClick={()=>e.chooseArea()}>{tr("Whole photo")}</button></div>
    <div className="ts-list">
      {area?.suggestions?.map((s,i)=>{
        const tool=toolById[s.operation];
        return tool && <button className="line" key={i} onClick={()=>e.addTool(tool,{...s.params,prompt:s.requiresPrompt?"":s.prompt})}>
          <ToolIcon icon={tool.icon}/>{tr(s.label)}
        </button>;
      })}
    </div>
    <ToolList editor={e} tools={cardTools.filter(t=>t.takes.some(p=>p.kind==="mask") || t===light)}/>
  </>;
}

function Failure({editor:e}:{editor:Editor}) {
  const {failure,tr}=e;
  if(!failure)return null;
  const offline=/fetch|network|connect|offline/i.test(failure);
  const system=/disk|space|memory|capacity|cuda|computer|gpu/i.test(failure);
  const checker=isCheckerMissing(failure);
  const denied=/refused|forbidden|denied|not allowed/i.test(failure);
  return <div className="ts-fail" role="alert">
    <strong>{tr("Your original is safe.")}</strong>
    <p>{tr(explainFailure(failure))}</p>
    {!denied && <button className="line" onClick={e.retry}>{tr("Try again")}</button>}
    {checker && <button className="line" onClick={()=>void e.leave("/toolkit?tab=models")}>{tr("Manage models")}</button>}
    {system && <button className="line" onClick={()=>void e.leave("/computer")}>{tr("This computer")}</button>}
    {!system && !offline && <button className="line" onClick={()=>void e.leave("/activity")}>{tr("Review in Activity")}</button>}
  </div>;
}

export function StudioPanel({editor:e}:{editor:Editor}) {
  const {tr,card,step,panel,group,phone}=e;
  const lighting=light && !e.video && ((panel==="shelf" && group==="light") || card===light);
  const heading=lighting?"Light":card?.name || (panel==="home" ? "This photo" : panel==="brush" ? (e.paint?.sketch?"A sketch":"Fix the edge") :
    panel==="area"?e.area?.name : panel==="search"?"Tools" : panel==="plan"?"Steps":group==="light"?"Light":toolGroups[group]??"All");
  return <aside className="ts-panel">
    <div className="ts-heading">
      {card && card!==light && <ToolIcon icon={card.icon} size={19}/>}
      <h2>{tr(heading??"")}</h2>
      {card && step && <>
        <IconButton label={tr(step.off?"Turn on":"Turn off")} onClick={()=>e.patch({off:!step.off})}>{step.off?<EyeOff size={19}/>:<Eye size={19}/>}</IconButton>
        <IconButton label={tr("Step options")} onClick={()=>e.setSheet("step")}><Ellipsis size={18}/></IconButton>
      </>}
      {phone && panel!=="home" && <IconButton label={tr(e.expanded?"Collapse":"Expand")} onClick={()=>e.setExpanded(!e.expanded)}>{e.expanded?<ChevronDown size={19}/>:<ChevronUp size={19}/>}</IconButton>}
      {panel!=="home" && (!e.blank || panel==="brush") && <IconButton label={tr("Close")} onClick={()=>e.blank ? e.select(e.selected):e.home()}><X size={19}/></IconButton>}
    </div>
    <Failure editor={e}/>
    {lighting && light ? <div className="ts-body"><Light editor={e} tool={light} step={card?step:undefined}/></div> :
      panel==="brush" && e.paint ? <BrushCard paint={e.paint} size={e.size} change={e.setPaint} done={e.finishBrush}/> :
      step && card && isModel(card) ? <ModelCard editor={e} step={step} tool={card}/> : <>
        <div className="ts-body" key={panel+group+String(e.selected)}>
          {panel==="home" && <Home editor={e}/>}
          {panel==="area" && <Area editor={e}/>}
          {(panel==="shelf" || panel==="search") && <Shelf editor={e}/>}
          {panel==="plan" && <div className="ts-list">
            {e.plan.map(s=><div key={s.id} className="line"><ToolIcon icon={toolById[s.tool]?.icon??"all"}/>{tr(toolName(s))}</div>)}
            <button className="solid" onClick={()=>e.add(e.plan)}>{tr("Add these steps")}</button>
          </div>}
          {step && card && <Fields editor={e} step={step} tool={card}/>}
        </div>
        {e.video && e.card && step && <Run editor={e} step={step}/>}
      </>}
  </aside>;
}
