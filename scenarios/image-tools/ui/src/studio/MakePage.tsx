import { selectors } from "../consts/selectors";
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useLocation } from "react-router-dom";
import { useGo } from "../app/navigation";
import { ChevronRight, Grid2X2, Image, Pen, PersonStanding, ReceiptText } from "lucide-react";
import { Header, Sheet } from "../app/controls";
import { useWorkspace } from "../app/workspace";
import { stepsApi, type Picture } from "../api/steps";
import { getPhoto, photoUrl } from "../photos/data";
import { collageStep, edit, errorText, pose, sketch, toolName, wordTool, type Values } from "./model";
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
  const protectedPhoto=selected.data?.some(p=>p.cover);
  const [shown,reveal]=useState(false);
  const [busy,setBusy] = useState(false);
  async function create() {
    setBusy(true);
    try {
      if (!selected.data) return;
      const step=collageStep(selected.data,columns,gap);
      const picture=await stepsApi.create({title:tr("A collage"), kind:"draft", steps:[step]});
      const result=await stepsApi.render(picture.id,picture.revision);
      ready(result.id);
    } catch (reason) { setError(errorText(reason)); setBusy(false); }
  }
  return <Sheet wide title={tr("A collage")} onClose={close}>
    <div className="ts-grid tm-collage" style={{gridTemplateColumns:"repeat("+String(columns)+",minmax(0,1fr))",gap:gap/3}}>
      {selected.data?.map(p=>p.cover && !shown?<button className="line" key={p.id} onClick={()=>reveal(true)}>{tr("Show this photo")}</button> : <img key={p.id} alt="" src={photoUrl(libraryId,p.id,true)}/>)}
    </div>
    <label className="ts-control">{tr("Columns")} <input type="range" min={1} max={ids.length} value={columns} onChange={e=>setColumns(e.target.valueAsNumber)}/></label>
    <label className="ts-control">{tr("Gap")} <input type="range" min={0} max={48} value={gap} onChange={e=>setGap(e.target.valueAsNumber)}/></label>
    {selected.error && <p role="alert">{selected.error.message}</p>}
    {tooMany && <p role="alert">{tr("Choose up to 32 photos.")}</p>}
    {error && <p role="alert">{error}</p>}
    <button className="solid" disabled={busy || tooMany || !selected.data || (protectedPhoto && !shown)} onClick={()=>void create()}>{tr("Make")}</button>
  </Sheet>;
}

export function MakePage() {
  const {libraryId} = useWorkspace();
  const navigate = useGo();
  const tr = useWords();
  const [prompt,setPrompt] = useState("");
  const [picker,setPicker] = useState<Start>();
  const location = useLocation();
  const [collage,setCollage] = useState<string[]>(() => {
    const start:unknown=location.state;
    return start && typeof start==="object" && "collageIds" in start && Array.isArray(start.collageIds) ? start.collageIds.filter((id):id is string=>typeof id==="string") : [];
  });
  const [saved,setSaved] = useState<Picture>();
  const drafts = useQuery({queryKey:["step-drafts",libraryId], queryFn:()=>stepsApi.list({kind:"draft"}),retry:false});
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
    <div className="scroll tm-scroll">
      <div className="tm-make">
        <h2>{tr("What should it be?")}</h2>
        <form className="find" onSubmit={e=>{e.preventDefault(); if (prompt.trim()) start();}}>
          <input type="text" value={prompt} data-testid={selectors.surface.make} aria-label={tr("What should it be?")} onChange={e=>setPrompt(e.target.value)} placeholder={tr("A lighthouse in a storm, seen from the sea")}/>
          <button type="submit" className="solid" aria-label={tr("New picture")} disabled={!prompt.trim()}><ChevronRight size={21}/></button>
        </form>
        {!!pending?.length && <section>
          <h3>{tr("Unfinished")}</h3>
          <div className="tm-options">{pending.map(p=><button key={p.id} onClick={()=>navigate("/studio/new?picture="+p.id)}>
            <Image size={19}/><span><b>{p.title || tr("New picture")}</b>{p.steps.map(s=>tr(toolName(s))).join(", ")}</span></button>)}</div>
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
        {(drafts.error || tools.error) && <p role="alert">{(drafts.error ?? tools.error)?.message} <button className="line" onClick={()=>{void drafts.refetch();void tools.refetch();}}>{tr("Try again")}</button></p>}
      </div>
    </div>
    {picker && <PhotoPicker onClose={()=>setPicker(undefined)} multiple={picker==="collage"} choose={selected}/>}
    {!!collage.length && <Collage ids={collage} close={()=>setCollage([])} ready={id=>navigate("/studio/new?picture="+encodeURIComponent(id))}/>}
  </>;
}
