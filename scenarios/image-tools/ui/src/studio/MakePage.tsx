import { selectors } from "../consts/selectors";
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useLocation } from "react-router-dom";
import { useGo } from "../app/navigation";
import { CheckCircle2, ChevronRight, Grid2X2, Image, Pen, PersonStanding, ReceiptText, Upload, Clock3, CircleAlert } from "lucide-react";
import { Header, Sheet } from "../app/controls";
import { explainError } from "../app/problems";
import { formatTimestamp } from "../i18n/format";
import { useWorkspace } from "../app/workspace";
import { stepsApi, type Picture } from "../api/steps";
import { getPhoto, photoUrl } from "../photos/data";
import { findTools } from "./toolSearch";
import { cardTools, asksFor, collageStep, edit, pose, promptOf, sketch, toolName, wordTool, type Values } from "./model";
import { useAttachment } from "./useAttachment";
import { activityLabel } from "./useEditor";
import { KnownThings } from "./Portrait";
import { PhotoPicker } from "./PhotoPicker";
import { useWords } from "../app/words";

type Start = "edit" | "pose" | "collage" | "tool";
const choices = [
  ["sketch",Pen,"A sketch","Draw it roughly, get it finished"],
  ["pose",PersonStanding,"A pose","Borrow how someone stands in a photo"],
  ["edit",Image,"One of your photos","Open in Studio"],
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

function SavedCreation({picture:p}:{picture:Picture}) {
  const {libraryId}=useWorkspace();
  const navigate=useGo();
  const tr=useWords();
  const covered=p.input_cover || p.cover || p.steps.some(s=>s.cover || s.results?.some(r=>r.cover));
  const first=p.steps[0];
  // A draft title is seeded once, while the prompt can change on every edit.
  const prompt=first && first.tool===wordTool?.id ? promptOf(first).trim() : "";
  const title=covered ? tr("Covered photo") : prompt || p.title || tr("New picture");
  const ready=p.status==="completed";
  const attention=p.status==="failed" || p.status==="stale";
  const status=p.status==="running" ? activityLabel(p.active_job,tr) :
    attention ? tr("Needs attention") : ready ? tr(p.photo_id?"In the library":"Ready") : tr("Draft saved");
  const Icon=p.status==="running" ? Clock3 : attention ? CircleAlert : ready ? CheckCircle2 : Image;
  const path="/studio/"+encodeURIComponent(p.photo_id || "new")+"?picture="+encodeURIComponent(p.id);
  return <button onClick={()=>navigate(path)}>
    {ready && p.photo_id && !covered
      ? <img loading="lazy" alt="" src={photoUrl(libraryId,p.photo_id,true)}/>
      : <Icon size={19}/>}
    <span><b dir="auto">{title}</b>{status} · {formatTimestamp(p.created_at)}</span>
  </button>;
}

export function MakePage() {
  const {libraryId} = useWorkspace();
  const navigate = useGo();
  const tr = useWords();
  const [prompt,setPrompt] = useState("");
  // A library pick, a drop and a file upload all start the same edit.
  // A plain photo opens on the canvas without queuing a prompt-only step.
  const direct=findTools(cardTools.filter(t=>t.engine!=="video" && asksFor(t,"image")),prompt,tr).direct;
  function openPhoto(id:string,input?:string) {
    const params=new URLSearchParams();
    if (input) params.set("input",input);
    const tool=direct || (prompt.trim() ? edit : undefined);
    if (tool) params.set("tool",tool.id);
    navigate("/studio/"+encodeURIComponent(id)+(params.size?"?"+params.toString():""),
      {state:{prompt:direct?"":prompt.trim()}});
  }
  const attachment=useAttachment(ref=>openPhoto("new",ref));
  const [showAll,setShowAll]=useState(false);
  const [picker,setPicker] = useState<Start>();
  const location = useLocation();
  const [collage,setCollage] = useState<string[]>(() => {
    const start:unknown=location.state;
    return start && typeof start==="object" && "collageIds" in start && Array.isArray(start.collageIds) ? start.collageIds.filter((id):id is string=>typeof id==="string") : [];
  });
  const [saved,setSaved] = useState<Picture>();
  const work = useQuery({queryKey:["step-drafts",libraryId], queryFn:()=>stepsApi.list({kind:"creations"}),retry:false,gcTime:0,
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
    openPhoto(id);
  }
  function submit() {
    if (attachment.busy || !prompt.trim()) return;
    if (direct) setPicker("edit");
    else start();
  }
  const mine = tools.data?.filter(t=>!t.builtin);
  const recent = work.data?.filter(p => p.steps.length || p.input_ref);
  return <>
    <Header title={tr("Make")}/>
    <section aria-label={tr("Make")} className="scroll tm-scroll" ref={attachment.bind}>
      {attachment.dropping && <div className="tz-drop" role="status">{tr("Drop to open in Studio")}</div>}
      <div className="tm-make">
        <h2>{tr("What should it be?")}</h2>
        <form className="find" onSubmit={e=>{e.preventDefault(); submit();}}>
          <textarea rows={1} readOnly={attachment.busy} value={prompt} data-testid={selectors.surface.make} aria-label={tr("What should it be?")} onChange={e=>setPrompt(e.target.value)}
            onKeyDown={e=>{if(e.key==="Enter" && !e.shiftKey && !e.nativeEvent.isComposing){e.preventDefault();submit();}}}
            placeholder={tr("A lighthouse in a storm, seen from the sea")}/>
          <button type="submit" className="solid" aria-label={tr(direct?"Pick a photo":"New picture")} disabled={attachment.busy || !prompt.trim()}><span>{tr(direct?"Pick a photo":"New picture")}</span><ChevronRight size={18}/></button>
        </form>
        <div className="tm-device">
          <label className="ts-file"><Upload size={17}/>{tr("From this device")}
            <input type="file" accept="image/*" disabled={attachment.busy} onChange={event=>{void attachment.attach(event.target.files);event.target.value="";}}/>
          </label>
          {!attachment.busy && (direct ? <>
            <span>{tr(direct.name)}</span>
            <button className="line" onClick={()=>start()}>{tr("New picture")}</button>
          </> : <span className="tm-paste">{tr("or paste an image")}</span>)}
          {attachment.busy && <><span role="status">{tr("Adding picture…")}</span><button className="line" onClick={attachment.cancel}>{tr("Cancel")}</button></>}
        </div>
        {attachment.error && <p role="alert">{attachment.error}</p>}
        {work.isLoading && <p role="status">{tr("Loading drafts…")}</p>}
        {!!recent?.length && <section>
          <h3>{tr("Continue in Studio")}</h3>
          <div className="tm-options">
            {recent.slice(0,showAll?undefined:4).map(p=><SavedCreation key={p.id} picture={p}/>)}
          </div>
          {recent.length>4 && <button className="line" aria-expanded={showAll} onClick={()=>setShowAll(!showAll)}>{tr(showAll?"Show less":"Show more")} ({recent.length})</button>}
        </section>}
        <section>
          <h3>{tr("Or start from")}</h3>
          <div className="tm-options">{choices.map(([id,Icon,name,description])=>
            <button key={id} onClick={()=>id==="sketch" ? start(sketch,{sketch:true}) : setPicker(id)}>
              <Icon size={19}/><span><b>{tr(name)}</b>{tr(description)}</span>
            </button>)}</div>
        </section>
        <KnownThings choose={id=>start(sketch,{input:"library:"+id})} adapter={id=>start(wordTool,{adapter:id})}/>
        {!!mine?.length && <section>
          <h3>{tr("Your tools")}</h3>
          <div className="tm-options">{mine.map(p=><button key={p.id} onClick={()=>{setSaved(p);setPicker("tool");}}>
            <ReceiptText size={19}/><span><b>{p.title}</b>{p.steps.map(s=>tr(toolName(s))).join(", ")}</span></button>)}</div>
        </section>}
        {(work.error || tools.error) && <p role="alert">{tr(explainError(work.error ?? tools.error).message)} <button className="line" onClick={()=>{void work.refetch();void tools.refetch();}}>{tr("Try again")}</button></p>}
      </div>
    </section>
    {picker && <PhotoPicker title={picker==="edit" && direct ? tr(direct.name) : undefined} onClose={()=>setPicker(undefined)} multiple={picker==="collage"} limit={picker==="collage"?32:undefined} choose={selected}/>}
    {!!collage.length && <Collage ids={collage} close={()=>setCollage([])} ready={id=>navigate("/studio/new?picture="+encodeURIComponent(id))}/>}
  </>;
}
