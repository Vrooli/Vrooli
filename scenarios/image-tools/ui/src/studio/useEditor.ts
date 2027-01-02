import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useLocation } from "react-router-dom";
import { useGo, useReturnPoint } from "../app/navigation";
import { segment, SegmentMode, type SegmentResult } from "../api/selection";
import { preferResult } from "../api/evidence";
import { stepsApi, type Picture, type Step, type StepInput, type StepResult } from "../api/steps";
import { toolById, type Tool, type ToolSetting } from "../api/tools.generated";
import { useWorkspace } from "../app/workspace";
import { isVideo, titleOf, type Photo } from "../photos/data";
import { EditSession } from "./editing";
import { newPaint, type Paint } from "./paint";
import { findTools } from "./toolSearch";
import { isModel, canMask, planWords, cardTools, clipTools, before, canvasSize, crop, needsBounds, explainFailure, held, light, newStep, prepareCopy, previewRef, sketch, wordTool, updateSetting, type Size, type Values } from "./model";
import { explainError } from "../app/problems";
import { loadImage, mediaUrl } from "./media";
import { useImageFacts } from "./useImageFacts";
import { useWords } from "../app/words";

export type SheetName = "more" | "versions" | "step" | "bring" | "source" | "area" | "model" | "save" | "batch" | "saved" | "photos" | "cancel" | "discard";
export type Panel = "home" | "step" | "shelf" | "search" | "area" | "brush" | "plan";
interface Area {ref:string; name:string; suggestions?:SegmentResult["suggestedEdits"]}
export interface Opening {
  photo?: Photo;
  picture?: Picture;
  tool?: Tool;
  saved?: Picture;
  input?: string;
  reference?: string;
}

function record(value: unknown): value is Values {
  return !!value && typeof value === "object" && !Array.isArray(value);
}

function initialSource(opening: Opening, state: Values, fallback: string): StepInput {
  const {photo,picture,input} = opening;
  const prompt = typeof state.prompt === "string" ? state.prompt : "";
  return {
    photo_id: picture?.photo_id || photo?.id, input_ref: picture?.input_ref || input,
    title: picture?.title || (photo ? titleOf(photo) : prompt.slice(0,60) || fallback),
    kind: picture?.kind ?? (photo ? "picture" : "draft"), steps: [],
  };
}

export function activityLabel(job: Picture["active_job"], tr: (text: string) => string) {
  const hold=held(job);
  if (hold && job?.state!=="queued") return tr("Pausing…");
  if (hold==="paused") return tr("Paused");
  if (hold) return tr("Scheduled");
  if (job?.state === "queued") {
    if (job.retrying) return tr("Waiting for memory to try again");
    if (job.capacity_wait) return tr("Waiting for capacity");
    return tr("Waiting to start");
  }
  if (job?.state === "canceling") return tr("Stopping…");
  if (job?.state === "admitting") return tr(job.capacity_wait ? "Waiting for capacity" : "Getting ready…");
  return tr("Working…") + (job?.progress ? " " + String(job.progress) + "%" : "");
}

export function useEditor(opening: Opening) {
  const tr = useWords();
  const workspace = useWorkspace();
  const {libraryId, notify, sendOut} = workspace;
  const location = useLocation();
  const navigate = useGo();
  const gallery = useReturnPoint();
  const queries = useQueryClient();
  const [start] = useState(() => record(location.state) ? location.state : {});
  const [source] = useState(() => initialSource(opening,start,tr("New picture")));
  const [session] = useState(() => new EditSession(source, opening.picture));
  const view = useSyncExternalStore(session.subscribe,session.snapshot);
  const {steps,picture} = view;
  const [entry] = useState(()=>new URLSearchParams(location.search));
  const openingIndex = steps.findIndex(step=>step.id===entry.get("step"));
  const [index,setIndex] = useState(openingIndex<0 ? steps.length-1 : openingIndex);
  const [group,setGroup] = useState("");
  const [panel,setPanel] = useState<Panel>(openingIndex>=0 || opening.picture?.kind==="draft" && steps.length ? "step":"home");
  const [sheet,setSheet] = useState<SheetName>();
  const [expanded,setExpanded] = useState(false);
  const [board,setBoard] = useState(false);
  const [test,setTest] = useState<ToolSetting>();
  const [compare,setCompare] = useState(false);
  const [takes,setTakes] = useState(false);
  const [area,setArea] = useState<Area>();
  const [target,setTarget] = useState("");
  const [pendingArea,setPendingArea] = useState(false);
  const finding=useRef<AbortController>();
  function cancelArea() {
    finding.current?.abort();
    finding.current=undefined;
    setPendingArea(false);
  }
  const [paint,setPaint] = useState<Paint>();
  const [query,setQuery] = useState("");
  const [insert,setInsert] = useState<number>();
  const [plan,setPlan] = useState<Step[]>([]);
  const [saved,setSaved] = useState(opening.saved);
  const video = opening.photo ? isVideo(opening.photo) : false;
  const original = source.photo_id ? "library:"+source.photo_id : source.input_ref ?? "";
  const selected = Math.min(steps.length-1,index);
  const step = steps[selected];
  const tool = step && toolById[step.tool];
  const active = panel === "step" && !!step;
  const card = active ? tool : undefined;
  const prior = before(steps,selected,original);
  const choosingFace = card && card===toolById.face_swap && !step?.off && (view.dirty || !step?.result_ref || step.state==="old");
  const current = choosingFace ? prior : previewRef(steps,selected,original);
  const currentUrl = mediaUrl(libraryId,current);
  const blank = !current && !original;
  const media=useImageFacts(video ? "" : currentUrl);
  const known=media.data?.size ?? (current===original && opening.photo ?
    {width:opening.photo.width,height:opening.photo.height} : undefined);
  const sizing=!!currentUrl && !video && !known;
  const tone=media.data?.tone;
  const size = (blank ? canvasSize(step) : known) ?? {width:1216,height:832};
  // The acknowledged head can still say "running" after someone has saved
  // a different revision. Do not present that head as the pending edit.
  const busy = picture?.status === "running" && view.problem!=="conflict";
  const old = steps.filter(s=>s.state==="old" && !s.off);
  const [assetIds] = useState(() => {
    if (!Array.isArray(start.assetIds) || (start.gallery && !gallery)) return;
    return [...new Set(start.assetIds.filter((id):id is string=>typeof id==="string"))];
  });
  // The multi-take loop owns the wait between takes. Only its final job
  // (or an early stop) needs the editor's regular progress subscription.
  const watching=busy && !view.remaining;
  const check = useQuery({
    queryKey:["render", picture?.id,picture?.revision,view.attempt],
    queryFn:()=>stepsApi.load(picture?.id ?? "",picture?.revision), enabled:watching, retry:1,
    refetchInterval:watching ? (picture.active_job?.state==="queued" ? 2200 : 750) : false, staleTime:0,gcTime:0,
  });
  useEffect(()=>{if(watching && check.data) session.refresh(check.data);},[watching,check.data,session]);
  useEffect(()=>{
    if (busy) void queries.invalidateQueries({queryKey:["jobs"]});
  },[busy,queries,picture?.active_job?.id]);
  useEffect(()=>{
    function keep() { session.stopAfterCurrent(); if (session.snapshot().dirty) void session.flush(); }
    function unsaved(event:BeforeUnloadEvent) {
      if (session.snapshot().dirty) event.preventDefault();
    }
    window.addEventListener("pagehide",keep);
    window.addEventListener("beforeunload",unsaved);
    return ()=>{window.removeEventListener("pagehide",keep);window.removeEventListener("beforeunload",unsaved);keep();};
  },[session]);

  useEffect(()=>()=>finding.current?.abort(),[]);
  useEffect(()=>{cancelArea();},[current,step?.id,panel]);
  function reset() {
    cancelArea();
    setTest(undefined);setExpanded(false);setCompare(false);setTakes(false);setPaint(undefined);setSheet(undefined);setTarget("");
  }
  function home() {
    reset();setGroup("");setQuery("");setPanel("home");setIndex(steps.length-1);setInsert(undefined);setArea(undefined);
  }
  function select(i:number) {
    reset();setPanel(i>=0?"step":"home");setIndex(i);setGroup("");setQuery("");setInsert(undefined);setArea(undefined);
  }
  function shelf(id:string, at?:number) {
    reset();setGroup(id);setPanel("shelf");setQuery("");setInsert(at);
  }
  const available=video ? clipTools : cardTools.filter(tool=>tool.engine!=="video");
  const search=findTools(available,query,tr);
  function submitQuery() {
    if (!query.trim()) return shelf("all");
    if (search.direct) {
      if (!needsBounds(search.direct) || !sizing) addTool(search.direct);
      return;
    }
    if (video) return setPanel("search");
    setPlan(planWords(query,tr));
    setPanel("plan");
  }
  function add(additions:Step[],at=insert ?? steps.length) {
    if (!additions.length) return;
    session.change([...steps.slice(0,at),...additions,...steps.slice(at)]);
    select(at+additions.length-1);
  }
  function addTool(next: Tool, values:Values={}, extra: Partial<Step>={}) {
    // Reopening an unfinished tool from search or its category should
    // resume its inputs, not chain another unconfigured copy behind it.
    const last=steps.at(-1);
    if (last && last.tool===next.id && !last.off && !last.result_ref && !last.use_ref &&
        isModel(next) && insert===undefined && !area && !Object.keys(values).length && !Object.keys(extra).length) {
      select(steps.length-1);
      return;
    }
    const added = newStep(next,values,size);
    add([{...added,mask_ref:canMask(next)?area?.ref:undefined,...extra}]);
  }
  function patch(edits: Partial<Step>,affirmed?:string) {
    session.change(steps.map((s,i)=>i===selected ? {...s,use_ref:undefined,...edits} : s),affirmed);
  }
  function chooseResult(result:StepResult) {
    const active=step?.results?.find(item=>item.ref===step.result_ref);
    if (active?.job_id && result.job_id && active.job_id!==result.job_id) {
      void preferResult(result.job_id).catch(()=>notify(tr("Could not record the rating.")));
    }
    if (step?.result_ref!==result.ref || step.state==="old") patch({use_ref:result.ref});
    setTakes(false);
  }
  function field(key:string,value:unknown) {
    if (step && active) patch(updateSetting(step,key,value),key==="consent_affirmed" && value===true ? step.id : undefined);
    else if (light) addTool(light,{[key]:value});
  }
  function applyTool(savedTool:Picture) {
    setSaved(savedTool);
    if (savedTool.asks?.length) setSheet("saved");
    else add(prepareCopy(savedTool.steps));
  }
  // Consume the entry action once, even when Strict Mode replays effects.
  const launch = useRef<((bounds:Size) => void) | undefined>((bounds)=>{
    if (opening.saved) { applyTool(opening.saved);return; }
    const model=entry.get("model") || undefined;
    if (opening.picture && entry.has("step")) {
      if (model && step && openingIndex>=0 && card?.engine==="ai" && model!==step.model) {
        if (entry.has("base") && entry.get("base")!==opening.picture.revision) {
          notify(tr("This picture changed. Choose the model again."));
        } else patch({model});
      }
      navigate(location.pathname+"?picture="+encodeURIComponent(opening.picture.id),{replace:true,state:{gallery,assetIds}});
      return;
    }
    const initialTool = opening.tool;
    if (!initialTool) return;
    const values: Values = record(start.settings) ? {...start.settings} : {};
    if (typeof start.prompt === "string" && start.prompt) values.prompt=start.prompt;
    const adapter = entry.get("adapter") ?? start.adapter;
    if (typeof adapter === "string") values.adapters=[{adapter_id:adapter,scale:1}];
    addTool(initialTool,initialTool===crop ? {...bounds,...values}:values,{reference_ref:opening.reference,model:initialTool.engine==="ai" ? model : undefined,input_ref:typeof start.input === "string" ? start.input : undefined});
    if (start.sketch) {setPaint(newPaint(undefined,true));setPanel("brush");}
  });
  useEffect(()=>{
    if (needsBounds(opening.tool) && sizing) return;
    launch.current?.({width:size.width,height:size.height});
    launch.current=undefined;
  },[opening.tool,sizing,size.width,size.height]);
  useEffect(()=>{
    if (!picture?.id || new URLSearchParams(location.search).has("picture")) return;
    if (opening.picture && (!opening.tool || picture.revision===opening.picture.revision)) return;
    navigate(location.pathname+"?picture="+encodeURIComponent(picture.id),{replace:true,state:{gallery,assetIds}});
  },[picture?.id,picture?.revision,opening.picture,opening.tool,location.search,location.pathname,navigate,gallery,assetIds]);

  function brush(base?:string, sketch?:boolean) {
    if (sketch && blank && !canvasSize(step)) {
      notify(tr("The image dimensions exceed the limit."));
      return;
    }
    reset();setPaint(newPaint(base,sketch));setPanel("brush");setBoard(false);
  }
  function closePanel(discard=false) {
    if (paint?.saving) return;
    if (paint?.strokes.length && !discard) return setSheet("discard");
    if ((blank || paint?.sketch) && step) select(selected);else home();
  }
  const [areaForStep,setAreaForStep] = useState(false);
  function findArea(onStep = false) {
    setAreaForStep(onStep);
    setSheet("area");
  }
  function chooseArea(next?:Area) {
    setSheet(undefined);
    if (areaForStep && step) {
      patch({mask_ref:next?.ref});
      setPanel("step");
    } else {
      setArea(next);
      setPanel(next ? "area" : "home");
    }
    setAreaForStep(false);
  }
  function locate(label:string) {
    setAreaForStep(false);
    setTarget(label);
  }
  async function tap(x?:number,y?:number,name?:string,remove?:boolean) {
    if (video || !currentUrl) return;
    finding.current?.abort();
    const request=new AbortController();
    finding.current=request;
    setPendingArea(true);
    try {
      const point = x !== undefined && y !== undefined;
      const inputRef=areaForStep && prior ? prior : current;
      const mask = await segment({inputRef,signal:request.signal,mode:point ? SegmentMode.POINT:SegmentMode.AUTO, points:point ? [{x,y}]:[]});
      if (request.signal.aborted) return;
      if(!mask.maskRef || !mask.areaFraction) throw new Error("No edge found. Paint the area by hand.");
      if (remove && toolById.object_removal) {
        addTool(toolById.object_removal,{},{mask_ref:mask.maskRef});
      } else {
        chooseArea({ref:mask.maskRef, name:name || target || mask.regionClass || tr("Area"), suggestions:mask.suggestedEdits});
      }
      setTarget("");
    } catch(reason){if (!request.signal.aborted) notify(tr(explainError(reason).message));}
    finally{if (finding.current===request) cancelArea();}
  }
  function finishBrush(ref:string) {
    if (paint?.sketch && step) {
      patch({input_ref:ref,from:undefined,...(tool===wordTool && sketch ? {tool:sketch.id,model:undefined} : {})});
      setPanel("step");
    }
    else chooseArea({ref,name:tr("Painted area")});
    setPaint(undefined);
  }
  async function refreshLibrary() {
    await Promise.all([["library",libraryId],["step-drafts",libraryId]].map(queryKey=>queries.invalidateQueries({queryKey})));
  }
  async function leave(path?:string) {
    session.stopAfterCurrent();
    // Navigation needs a durable revision. Export alone needs final pixels.
    const savedPicture = await session.flush();
    const latest = session.snapshot();
    if (latest.dirty) { notify(tr(explainFailure(latest.error || "Try again")));return; }
    await refreshLibrary();
    if (path?.startsWith("/toolkit") && savedPicture) {
      const params=new URLSearchParams({picture:savedPicture.id,base:savedPicture.revision});
      if (step) params.set("step",step.id);
      navigate(path,{state:{gallery,assetIds,studioOperation:tool?.runs || step?.tool,studio:location.pathname+"?"+params.toString()}});
      return;
    }
    if (savedPicture?.status==="failed" && !path) notify(tr(explainFailure(savedPicture.error || "Review in Activity")));
    else if (savedPicture && latest.canUndo && savedPicture.revision!==opening.picture?.revision && !path?.startsWith("/activity")) notify(savedPicture.kind==="draft"?tr(savedPicture.status==="completed" ? "Ready" : savedPicture.status==="running" ? "Working…" : "Draft saved"):tr("Kept"),async()=>{
      await session.undo();
      await refreshLibrary();
      const error=session.snapshot().error;
      if (error) throw new Error(tr(explainFailure(error)));
    });
    if (gallery && (!path || path.startsWith("/photo/"))) {
      // Back retraces the viewer if it was open. Done returns to the exact
      // gallery, even when this edit started from a multi-photo selection.
      navigate(path && gallery.viewer ? path : gallery.from, {replace:true,state:{gallery}});
      return;
    }
    navigate(path ?? (savedPicture?.kind==="draft" ? "/make" : "/"));
  }
  // An export belongs to one editor and one final revision. A slow decode
  // must not open a sheet over the next photo or a newer edit.
  const pendingSend=useRef(false);
  const [sending,setSending]=useState(false);
  useEffect(()=>()=>{pendingSend.current=false;},[]);
  async function send() {
    if (pendingSend.current) return;
    pendingSend.current=true;
    setSending(true);
    try {
      await prepareExport();
    } finally {
      pendingSend.current=false;
      setSending(false);
    }
  }
  async function saveNow() {
    const saved=await session.flush();
    const latest=session.snapshot();
    if (latest.dirty || latest.error) return notify(tr(explainFailure(latest.error || "Changes not saved")));
    if (saved) notify(tr(saved.kind==="draft" ? "Draft saved" : "Kept"));
  }
  const exportActive=()=>pendingSend.current;
  async function prepareExport() {
    setSheet(undefined);
    const last = await session.finishQuick();
    if (!exportActive()) return;
    const latest = session.snapshot();
    if (latest.dirty || latest.error) { notify(tr(explainFailure(latest.error || "Try again")));return; }
    if (last?.steps.length && (last.status!=="completed" || (!last.result_ref && last.steps.some(s=>!s.off)))) {notify(tr("Finish the steps before sending out."));return;}
    const ref = last?.result_ref || original;
    const url = mediaUrl(libraryId,ref);
    if (!url) return;
    try {
      const image=await loadImage(url);
      if (!exportActive()) return;
      if (session.snapshot()!==latest) {notify(tr("This picture changed. Try again."));return;}
      sendOut({ref,url,width:image.width,height:image.height,name:source.title || tr("New picture")});
    } catch (reason) {if (exportActive()) notify(tr(explainError(reason).message));}
  }
  const undo = async (redo=false) => {
    if (redo) await session.redo();else await session.undo();
    const last = session.snapshot().steps.length - 1;
    select(last);
  };
  const dock = (id:string) => {
    if ((group===id || card?.group===id) && !blank) return home();
    if (id==="cut" && crop && !video) return addTool(crop);
    if(video && id==="light" && toolById.video_edit) return addTool(toolById.video_edit);
    shelf(id);
  };
  const failure = view.error || (watching && check.error?.message) || (!view.dirty && picture?.error) || "";
  function retry() {
    if (view.problem==="conflict") void session.resolveConflict();
    else if (view.dirty) void session.flush();
    else if (busy) void check.refetch();
    else void session.play();
  }
  return { ...workspace, ...view, progressLabel: activityLabel(picture?.active_job,tr), original, libraryId, size, tone, current, prior, blank, video, session, opening, source, busy, selected,
    group, panel, sheet, expanded, board, test, compare, takes, area, pendingArea, cancelArea, paint, query, search, submitQuery, plan, saved, assetIds, step, card, old, failure, retry,
    sizing,imageError:media.isError,reloadImage:media.refetch,
    checkStatus:check.refetch,saveNow,reset, closePanel, select, setPanel,setSheet,setExpanded,setBoard,setTest,setCompare,setTakes,setQuery,setPaint,setPlan,
    add, addTool, field, patch, chooseResult, home, shelf, dock, tap, locate, target, chooseArea, findArea, brush, finishBrush, undo, applyTool, leave, send, sending, refreshLibrary, navigate, tr };
}

export type Editor = ReturnType<typeof useEditor>;
