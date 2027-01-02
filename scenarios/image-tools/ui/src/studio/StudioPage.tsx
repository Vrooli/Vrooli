import { SendButton } from "./SendButton";
import { useId, useRef, useState, useEffect } from "react";
import { useLocation, useParams } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { Clock3, ChevronDown, ChevronLeft, Ellipsis, MessageSquare, ChevronRight, Redo2, Undo2 } from "lucide-react";
import { stepsApi } from "../api/steps";
import { toolById } from "../api/tools.generated";
import { useWorkspace } from "../app/workspace";
import { IconButton, Problem } from "../app/controls";
import { canCombine, getPhoto } from "../photos/data";
import { useReturnPoint } from "../app/navigation";
import { wordTool } from "./model";
import { useEditor, type Editor, type Opening } from "./useEditor";
import { useWords } from "../app/words";
import { useTranslation } from "../i18n";
import { ToolIcon } from "./ToolIcon";
import { Stage } from "./Stage";
import { Frames } from "./Frames";
import { StudioPanel } from "./StudioPanel";
import { StudioSheets } from "./StudioSheets";
import { RenderProgress } from "./Progress";
import { changeStroke } from "./paint";

export function StudioPage() {
  const {id="new"} = useParams<{id:string}>();
  return <OpenPicture key={id} id={id}/>;
}

function OpenPicture({id}:{id:string}) {
  const {libraryId} = useWorkspace();
  const tr = useWords();
  const location = useLocation();
  const [params] = useState(()=>new URLSearchParams(location.search));
  const gallery = useReturnPoint();
  const [referenceId] = useState(() => {
    const state: unknown = location.state;
    if (gallery && !gallery.guest && params.get("tool") === toolById.face_swap?.id &&
      state && typeof state === "object" && "referenceId" in state && typeof state.referenceId === "string") {
      return state.referenceId;
    }
  });
  const pictureId = params.get("picture");
  const savedId = params.get("saved");
  const input = params.get("input") || undefined;
  const loaded = useQuery({
    queryKey:["studio",libraryId,id,params.toString(),referenceId],
    queryFn:async ({signal}):Promise<Opening>=>{
      const [photo,picture,saved,second] = await Promise.all([
        id !== "new" ? getPhoto(libraryId,id) : undefined,
        pictureId ? stepsApi.load(pictureId) : id !== "new" ? stepsApi.list({photo_id:id,kind:"picture"}).then(items=>items[0]) : undefined,
        savedId ? stepsApi.load(savedId) : undefined,
        referenceId ? getPhoto(libraryId,referenceId,signal) : undefined,
      ]);
      const tool = toolById[params.get("tool")??""] ?? (!photo && !picture && !saved && !input ? wordTool : undefined);
      // A cached selection may have moved to Private or gained a cover.
      const reference = second && second.id===referenceId && second.library_id===libraryId &&
        !second.cover && canCombine(second)
        ? second.result_ref || "library:"+second.id : undefined;
      return {photo,picture,saved,tool,input,reference};
    }, retry:false, gcTime:0, refetchOnWindowFocus:false,
  });
  if (loaded.error) return <Problem error={loaded.error} retry={()=>void loaded.refetch()}/>;
  if (!loaded.data) return <p role="status">{tr("Loading…")}</p>;
  return <Studio opening={loaded.data}/>;
}

function Bar({editor:e}: {editor:Editor}) {
  const {tr,phone,picture}=e;
  const versions=picture?.versions.length || 1;
  const countId=useId();
  const {t}=useTranslation();
  if (e.paint) return <header className="ts-bar ts-drawing-title">
    <IconButton label={tr("Back")} disabled={e.paint.saving} onClick={()=>e.closePanel()}><ChevronLeft size={20}/></IconButton>
    <strong dir="auto">{e.source.title}</strong>
    <span dir="ltr" className="soft">{String(e.size.width)+" × "+String(e.size.height)+" px"}</span>
  </header>;
  return <header className="ts-bar">
    <IconButton label={tr("Back")} onClick={()=>void e.leave(e.source.photo_id?"/photo/"+e.source.photo_id:"/make")}><ChevronLeft size={20}/></IconButton>
    <button className="ts-title" onClick={()=>e.setSheet("versions")} aria-label={[e.source.title,tr("Versions")].filter(Boolean).join(" · ")}
      aria-describedby={e.blank?undefined:countId} aria-haspopup="dialog">
      <span dir="auto">{e.source.title}</span>
      {e.blank && <small role="status">{tr(e.dirty || e.saving ? e.failure ? "Changes not saved" : "Saving…" : picture ? "Draft saved" : "Draft")}</small>}
      {!e.blank && <small>
        <bdi id={countId}>{t("studio.versionCount",{count:versions})}</bdi>
        <bdi aria-hidden="true">{versions}</bdi>
        <ChevronDown size={12} aria-hidden="true"/>
      </small>}
    </button>
    <span className="gap"/>
    <IconButton label={tr("Undo")} disabled={!e.canUndo || e.saving} onClick={()=>void e.undo()}><Undo2 size={19}/></IconButton>
    <IconButton label={tr("Redo")} disabled={!e.canRedo || e.saving} onClick={()=>void e.undo(true)}><Redo2 size={19}/></IconButton>
    {!phone && <button className="line soft" onClick={()=>void e.leave("/activity")}><Clock3 size={16}/>{tr("Jobs")}</button>}
    <IconButton label={tr("More")} onClick={()=>e.setSheet("more")}><Ellipsis size={20}/></IconButton>
    {!phone && <SendButton editor={e} className="plain"/>}
    <button className="solid" onClick={()=>void e.leave()}>{tr("Done")}</button>
  </header>;
}

const groups=[["light","Light"],["cut","Crop"],["fix","Fix"],["change","Change"],["add","Add"],["effect","Effects"],["all","All"]] as const;

function Studio({opening}:{opening:Opening}) {
  const e=useEditor(opening);
  const command=useRef<HTMLInputElement>(null);
  const {tr} = e;
  const [shown,reveal]=useState<string[]>([]);
  const covered=[
    opening.photo?.cover && e.original,
    e.picture?.input_cover && (e.original || e.picture.id),
    e.saved?.input_cover && e.saved.id,
    e.picture?.cover && e.picture.result_ref,
    ...e.steps.flatMap(s=>[s.cover && s.result_ref,...(s.results??[]).map(r=>r.cover && r.ref)]),
    ...(e.picture?.versions??[]).map(v=>v.cover && v.result_ref),
  ].filter((ref):ref is string=>typeof ref==="string" && !!ref);
  const hidden=covered.some(ref=>e.guest || !shown.includes(ref));
  useEffect(()=>{
    function key(event:KeyboardEvent) {
      if (event.defaultPrevented || hidden || e.sheet || document.querySelector("dialog[open]") ||
          !(event.target instanceof HTMLElement) || event.altKey || event.isComposing) return;
      const mod=event.ctrlKey || event.metaKey;
      if (mod && event.key.toLowerCase()==="s" && !event.shiftKey && !e.paint) {
        event.preventDefault();
        if (event.repeat) return;
        if (event.target instanceof HTMLInputElement && event.target.type==="number") {
          if (event.target.getAttribute("aria-invalid")==="true") return;
          event.target.blur();
        }
        void e.saveNow();
        return;
      }
      if (event.key==="Escape" && event.target===command.current) {
        event.preventDefault();
        if (e.query) e.setQuery("");
        else { command.current.blur(); e.closePanel(); }
        return;
      }
      if (event.target.closest("input,textarea,select,dialog,[contenteditable]")) return;
      if (event.key==="Escape") {
        event.preventDefault();
        if(e.compare) return e.setCompare(false);
        if(e.takes) return e.setTakes(false);
        if(e.board) return e.setBoard(false);
        return e.closePanel();
      }
      if (!mod && event.key==="/" && command.current && !e.compare && !e.takes) {
        event.preventDefault();
        command.current.focus();
        command.current.select();
        return;
      }
      if (mod && event.key.toLowerCase()==="z") {
        event.preventDefault();
        if (e.paint) e.setPaint(changeStroke(e.paint,event.shiftKey));
        else if (!e.saving) void e.undo(event.shiftKey);
      }
    }
    document.addEventListener("keydown",key);
    return ()=>document.removeEventListener("keydown",key);
  },[e,hidden]);
  const uncommitted=!!e.paint?.strokes.length;
  useEffect(()=>{
    if (!uncommitted) return;
    const warn=(event:BeforeUnloadEvent)=>event.preventDefault();
    window.addEventListener("beforeunload",warn);
    return ()=>window.removeEventListener("beforeunload",warn);
  },[uncommitted]);
  if (hidden) return <main className="ts-covered">
    <button className="line" onClick={()=>void e.leave()}>{tr("Back")}</button>
    {e.guest ? <p>{tr("Unavailable")}</p> : <button className="solid" onClick={()=>reveal(covered)}>{tr("Show this photo")}</button>}
  </main>;
  return <main className="ts-studio" data-panel={e.panel} data-blank={e.blank} data-board={e.board} data-tall={e.expanded}>
    <Bar editor={e}/>
    {!e.blank && !e.paint && <nav className="ts-dock" aria-label={tr("Tools")}>
      {(e.video?[["video","Video"],["light","Light"]] as const:groups).map(([id,name])=><button key={id} disabled={id==="cut" && e.sizing} onClick={()=>e.dock(id)} aria-pressed={e.group===id || e.card?.group===id}>
        <ToolIcon icon={id==="cut"?"crop":id==="video"?"film":id} size={20}/>{tr(name)}
      </button>)}
    </nav>}
    {e.board ? <Frames editor={e} board/> : <Stage editor={e}/>}
    {!e.paint && <RenderProgress editor={e}/>}
    {!e.blank && !e.paint && !e.board && <Frames editor={e}/>}
    {!e.blank && !e.paint && <form className="ts-command" onSubmit={event=>{
      event.preventDefault();
      e.submitQuery();
    }}>
      <label className="find">
        <MessageSquare size={16}/>
        <input ref={command} aria-keyshortcuts="/" value={e.query} aria-label={tr("Say what to change, or find a tool")} onFocus={()=>e.setPanel("search")}
          onChange={event=>{e.setQuery(event.target.value);e.setPanel("search");}} placeholder={tr(e.phone?"Say it, or find a tool":"Say what to change, or find a tool")}/>
        <button aria-label={tr(e.search.direct?.name || (e.video || !e.query.trim() ? "Tools" : "Show the plan"))} type="submit"><ChevronRight size={18}/></button>
      </label>
    </form>}
    <StudioPanel editor={e}/>
    <StudioSheets editor={e}/>
  </main>;
}
