import { selectors } from "../consts/selectors";
import { useEffect, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useLocation } from "react-router-dom";
import { useGo } from "../app/navigation";
import { ChevronRight, Grid2X2, Image, Pen, PersonStanding, ReceiptText, Upload, Clock3, CircleAlert } from "lucide-react";
import { Header, Sheet } from "../app/controls";
import { explainError } from "../app/problems";
import { formatTimestamp } from "../i18n/format";
import { useWorkspace } from "../app/workspace";
import { stepsApi, type Picture } from "../api/steps";
import { getPhoto, photoUrl } from "../photos/data";
import { collageStep, edit, pose, sketch, toolName, wordTool, type Values } from "./model";
import { useAttachment } from "./useAttachment";
import { activityLabel } from "./useEditor";
import { KnownThings } from "./Portrait";
import { PhotoPicker } from "./PhotoPicker";
import { useWords } from "../app/words";

type Start = "edit" | "pose" | "collage" | "tool";
const choices = [
  ["sketch",Pen,"A sketch","Draw it roughly, get it finished"],
  ["pose",PersonStanding,"A pose","Borrow how someone stands in a photo"],
  ["edit",Image,"One of your photos","Change it by words"],
  ["collage",Grid2X2,"Several photos","A collage"],
] as const;

function Collage({ids,close,ready}:{ids:string[];close:()=>void;ready:(id:string)=>void}) {
  const {libraryId} = useWorkspace();
  const tr = useWords();
  const [columns,setColumns] = useState(Math.ceil(Math.sqrt(ids.length)));
  const [gap,setGap] = useState(6);
  const [error,setError] = useState("");
  const tooMany=ids.length>32;
  const selected=useQuery({queryKey:["collage",libraryId,ids],enabled:!tooMany,
    queryFn:()=>Promise.all(ids.map(id=>getPhoto(libraryId,id)))});
  const [shown,reveal]=useState<string[]>([]);
  const concealed=selected.data?.some(p=>p.cover && !shown.includes(p.id));
  const [draft,setDraft]=useState<Picture>();
  const [busy,setBusy] = useState(false);
  async function create() {
    if (busy || !selected.data || concealed) return;
    setBusy(true);
    setError("");
    try {
      const picture=draft ?? await stepsApi.create({title:tr("A collage"), kind:"draft", steps:[collageStep(selected.data,columns,gap)]});
      setDraft(picture);
      const result=await stepsApi.render(picture.id,picture.revision);
      ready(result.id);
    } catch (reason) { setError(tr(explainError(reason).message)); setBusy(false); }
  }
  return <Sheet wide title={tr("A collage")} onClose={()=>{if(!busy)close();}}>
    <div className="ts-grid tm-collage" style={{gridTemplateColumns:"repeat("+String(columns)+",minmax(0,1fr))",gap:gap/3}}>
      {selected.data?.map(p=>p.cover && !shown.includes(p.id)?<button className="line" key={p.id} onClick={()=>reveal([...shown,p.id])}>{tr("Show this photo")}</button> : <img key={p.id} alt="" src={photoUrl(libraryId,p.id,true)}/>)}
    </div>
    <label className="ts-control">{tr("Columns")} <input type="range" aria-label={tr("Columns")} disabled={busy || !!draft} min={1} max={ids.length} value={columns} onChange={e=>setColumns(e.target.valueAsNumber)}/><output>{columns}</output></label>
    <label className="ts-control">{tr("Gap")} <input type="range" aria-label={tr("Gap")} disabled={busy || !!draft} min={0} max={48} value={gap} onChange={e=>setGap(e.target.valueAsNumber)}/><output dir="ltr">{String(gap)+" px"}</output></label>
    {selected.isLoading && <p role="status">{tr("Loading…")}</p>}
    {selected.error && <p role="alert">{tr(explainError(selected.error).message)} <button className="line" onClick={()=>void selected.refetch()}>{tr("Try again")}</button></p>}
    {tooMany && <p role="alert">{tr("Choose up to 32 photos.")}</p>}
    {error && <p role="alert">{error}</p>}
    <div className="ts-actions">
      <button className="solid" disabled={busy || tooMany || !selected.data || concealed} onClick={()=>void create()}>{tr(busy?"Making collage…":draft?"Try again":"Make")}</button>
      {draft && !busy && <button className="line" onClick={()=>ready(draft.id)}>{tr("Open draft")}</button>}
    </div>
  </Sheet>;
}

export function MakePage() {
  const {libraryId} = useWorkspace();
  const navigate = useGo();
  const tr = useWords();
  const [prompt,setPrompt] = useState("");
  const attachment=useAttachment(ref=>{
    const params=new URLSearchParams({input:ref});
    if (prompt.trim() && edit) params.set("tool",edit.id);
    navigate("/studio/new?"+params.toString(),{state:{prompt:prompt.trim()}});
  });
  const [showAll,setShowAll]=useState(false);
  const area=useRef<HTMLElement>(null);
  const [dropping,setDropping]=useState(false);
  useEffect(()=>{
    const node=area.current;
    if (!node) return;
    function receive(event:DragEvent) {
      if (!event.dataTransfer?.types.includes("Files") || document.querySelector("dialog[open]")) return;
      event.preventDefault();
      event.stopPropagation();
      event.dataTransfer.dropEffect="copy";
      setDropping(event.type==="dragover");
      if (event.type==="drop") void attachment.attach(event.dataTransfer.files);
    }
    function leave(event:DragEvent) {
      if (!(event.relatedTarget instanceof Node && node?.contains(event.relatedTarget))) setDropping(false);
    }
    node.addEventListener("dragover",receive);
    node.addEventListener("drop",receive);
    node.addEventListener("dragleave",leave);
    return ()=>{
      node.removeEventListener("dragover",receive);
      node.removeEventListener("drop",receive);
      node.removeEventListener("dragleave",leave);
    };
  });
  const [picker,setPicker] = useState<Start>();
  const location = useLocation();
  const [collage,setCollage] = useState<string[]>(() => {
    const start:unknown=location.state;
    return start && typeof start==="object" && "collageIds" in start && Array.isArray(start.collageIds) ? start.collageIds.filter((id):id is string=>typeof id==="string") : [];
  });
  const [saved,setSaved] = useState<Picture>();
  const drafts = useQuery({queryKey:["step-drafts",libraryId], queryFn:()=>stepsApi.list({kind:"draft"}),retry:false,
    refetchInterval:q=>q.state.data?.some(p=>p.status==="running")?4000:false});
  const tools = useQuery({queryKey:["saved-tools",libraryId], queryFn:()=>stepsApi.list({kind:"tool"}),retry:false});
  function start(tool = wordTool, state: Values = {}, id = "new") {
    if (tool) navigate("/studio/"+encodeURIComponent(id)+"?tool="+tool.id, {state:{...state,prompt:prompt.trim()}});
  }
  function selected(ids:string[]) {
    const [id] = ids;
    if (!id) return;
    setPicker(undefined);
    if (picker === "collage") return setCollage(ids);
    if (picker === "tool" && saved) return navigate("/studio/"+encodeURIComponent(id)+"?saved="+saved.id);
    if (picker === "pose") return start(pose,{input:"library:"+id});
    start(edit,{},id);
  }
  const mine = tools.data?.filter(t=>!t.builtin);
  const pending = drafts.data?.filter(p => p.steps.length);
  return <>
    <Header title={tr("Make")}/>
    <section aria-label={tr("Make")} className="scroll tm-scroll" ref={area}>
      {dropping && <div className="tz-drop" role="status">{tr("Drop to open in Studio")}</div>}
      <div className="tm-make">
        <h2>{tr("What should it be?")}</h2>
        <form className="find" onSubmit={e=>{e.preventDefault(); if (prompt.trim()) start();}}>
          <textarea rows={1} value={prompt} data-testid={selectors.surface.make} aria-label={tr("What should it be?")} onChange={e=>setPrompt(e.target.value)}
            onKeyDown={e=>{if(e.key==="Enter" && !e.shiftKey && !e.nativeEvent.isComposing){e.preventDefault();if(prompt.trim()) start();}}}
            placeholder={tr("A lighthouse in a storm, seen from the sea")}/>
          <button type="submit" className="solid" aria-label={tr("New picture")} disabled={!prompt.trim()}><ChevronRight size={21}/></button>
        </form>
        <div className="tm-device">
          <label className="ts-file"><Upload size={17}/>{tr("From this device")}
            <input type="file" accept="image/*" disabled={attachment.busy} onChange={event=>{void attachment.attach(event.target.files);event.target.value="";}}/>
          </label>
          {attachment.busy && <><span role="status">{tr("Adding picture…")}</span><button className="line" onClick={attachment.cancel}>{tr("Cancel")}</button></>}
        </div>
        {attachment.error && <p role="alert">{attachment.error}</p>}
        {drafts.isLoading && <p role="status">{tr("Loading drafts…")}</p>}
        {!!pending?.length && <section>
          <h3>{tr("Unfinished")}</h3>
          <div className="tm-options">{pending.slice(0,showAll?undefined:4).map(p=><button key={p.id} onClick={()=>navigate("/studio/new?picture="+encodeURIComponent(p.id))}>
            {p.status==="running"?<Clock3 size={19}/>:p.status==="failed"?<CircleAlert size={19}/>:<Image size={19}/>}
            <span>
              <b dir="auto">{p.input_cover || p.cover ? tr("Covered photo") : p.title || tr("New picture")}</b>
              {p.status==="running"?activityLabel(p.active_job,tr):p.status==="failed"?tr("Needs attention"):p.steps.map(s=>tr(toolName(s))).join(", ")} · {formatTimestamp(p.created_at)}
            </span></button>)}</div>
          {pending.length>4 && <button className="line" onClick={()=>setShowAll(!showAll)}>{tr(showAll?"Show less":"Show more")} ({pending.length})</button>}
        </section>}
        <KnownThings choose={id=>start(sketch,{input:"library:"+id})} adapter={id=>start(wordTool,{adapter:id})}/>
        <section>
          <h3>{tr("Or start from")}</h3>
          <div className="tm-options">{choices.map(([id,Icon,name,description])=>
            <button key={id} onClick={()=>id==="sketch" ? start(sketch,{sketch:true}) : setPicker(id)}>
              <Icon size={19}/><span><b>{tr(name)}</b>{tr(description)}</span>
            </button>)}</div>
        </section>
        {!!mine?.length && <section>
          <h3>{tr("Your tools")}</h3>
          <div className="tm-options">{mine.map(p=><button key={p.id} onClick={()=>{setSaved(p);setPicker("tool");}}>
            <ReceiptText size={19}/><span><b>{p.title}</b>{p.steps.map(s=>tr(toolName(s))).join(", ")}</span></button>)}</div>
        </section>}
        {(drafts.error || tools.error) && <p role="alert">{tr(explainError(drafts.error ?? tools.error).message)} <button className="line" onClick={()=>{void drafts.refetch();void tools.refetch();}}>{tr("Try again")}</button></p>}
      </div>
    </section>
    {picker && <PhotoPicker onClose={()=>setPicker(undefined)} multiple={picker==="collage"} limit={picker==="collage"?32:undefined} choose={selected}/>}
    {!!collage.length && <Collage ids={collage} close={()=>setCollage([])} ready={id=>navigate("/studio/new?picture="+encodeURIComponent(id))}/>}
  </>;
}
