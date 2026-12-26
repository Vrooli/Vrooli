import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useLocation } from "react-router-dom";
import { useGo } from "../app/navigation";
import { segment, SegmentMode, type SegmentResult } from "../api/selection";
import { preferResult } from "../api/evidence";
import { stepsApi, type Picture, type Step, type StepInput, type StepResult } from "../api/steps";
import { toolById, type Tool, type ToolSetting } from "../api/tools.generated";
import { useWorkspace } from "../app/workspace";
import { isVideo, titleOf, type Photo } from "../photos/data";
import { EditSession } from "./editing";
import { newPaint, type Paint } from "./paint";
import { before, crop, errorText, explainFailure, light, newStep, prepareCopy, previewRef, updateSetting, type Size, type Values } from "./model";
import { loadImage, mediaBytes, mediaUrl, sample } from "./media";
import { useWords } from "../app/words";

export type SheetName = "more" | "versions" | "step" | "bring" | "source" | "area" | "model" | "save" | "batch" | "saved" | "photos";
export type Panel = "home" | "step" | "shelf" | "search" | "area" | "brush" | "plan";
interface Area {ref:string; name:string; suggestions?:SegmentResult["suggestedEdits"]}
export interface Opening {
  photo?: Photo;
  picture?: Picture;
  tool?: Tool;
  saved?: Picture;
  input?: string;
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
    kind: picture?.kind ?? (photo || input ? "picture" : "draft"), steps: [],
  };
}

function activityLabel(job: Picture["active_job"], tr: (text: string) => string) {
  if (job?.state === "queued") {
    if (job.start_after === "paused") return tr("Paused");
    if (job.start_after && Date.parse(job.start_after) > Date.now()) return tr("Scheduled");
    return tr("Waiting to start");
  }
  if (job?.state === "canceling") return tr("Stopping…");
  if (job?.state === "admitting") return tr("Getting ready…");
  return tr("Working…") + (job?.progress ? " " + String(job.progress) + "%" : "");
}

export function useEditor(opening: Opening) {
  const tr = useWords();
  const workspace = useWorkspace();
  const {libraryId, notify, sendOut} = workspace;
  const location = useLocation();
  const navigate = useGo();
  const queries = useQueryClient();
  const [start] = useState(() => record(location.state) ? location.state : {});
  const [source] = useState(() => initialSource(opening,start,tr("New picture")));
  const [session] = useState(() => new EditSession(source, opening.picture));
  const view = useSyncExternalStore(session.subscribe,session.snapshot);
  const {steps,picture} = view;
  const [index,setIndex] = useState(steps.length-1);
  const [group,setGroup] = useState("");
  const [panel,setPanel] = useState<Panel>(opening.picture?.kind==="draft" && steps.length ? "step":"home");
  const [sheet,setSheet] = useState<SheetName>();
  const [expanded,setExpanded] = useState(false);
  const [board,setBoard] = useState(false);
  const [test,setTest] = useState<ToolSetting>();
  const [compare,setCompare] = useState(false);
  const [takes,setTakes] = useState(false);
  const [area,setArea] = useState<Area>();
  const [target,setTarget] = useState("");
  const [pendingArea,setPendingArea] = useState(false);
  const [paint,setPaint] = useState<Paint>();
  const [query,setQuery] = useState("");
  const [insert,setInsert] = useState<number>();
  const [plan,setPlan] = useState<Step[]>([]);
  const [saved,setSaved] = useState(opening.saved);
  const video = opening.photo ? isVideo(opening.photo) : false;
  const [tone,setTone]=useState<ReturnType<typeof sample>>();
  const [size,setSize] = useState<Size>(opening.photo ? {width:opening.photo.width,height:opening.photo.height} : {width:1216,height:832});
  const original = source.photo_id ? "library:"+source.photo_id : source.input_ref ?? "";
  const selected = Math.min(steps.length-1,index);
  const step = steps[selected];
  const tool = step && toolById[step.tool];
  const active = panel === "step" && !!step;
  const card = active ? tool : undefined;
  const current = previewRef(steps,selected,original);
  const prior = before(steps,selected,original);
  const currentUrl = mediaUrl(libraryId,current);
  const blank = !current && !original;
  const busy = picture?.status === "running";
  const old = steps.filter(s=>s.state==="old" && !s.off);
  const assetIds = Array.isArray(start.assetIds) ? start.assetIds.filter((id):id is string=>typeof id==="string") : undefined;
  const check = useQuery({
    queryKey:["render", picture?.id,picture?.revision],
    queryFn:()=>stepsApi.load(picture?.id ?? "",picture?.revision), enabled:busy, retry:1,
    refetchInterval:busy ? 650 : false, staleTime:0,
  });
  useEffect(()=>{if(busy && check.data) session.refresh(check.data);},[busy,check.data,session]);
  useEffect(()=>{
    if (video || !currentUrl) return;
    let valid = true;
    void loadImage(currentUrl).then(img=>{if(valid) {setSize({width:img.naturalWidth,height:img.naturalHeight});setTone(sample(img));}}).catch(()=>{if(valid) notify(tr("This photo could not be opened."));});
    return ()=>{valid=false;};
  },[currentUrl,video,notify,tr]);
  useEffect(()=>{
    function keep() { session.stopAfterCurrent(); if (session.snapshot().dirty) void session.flush(); }
    window.addEventListener("pagehide",keep);
    return ()=>{window.removeEventListener("pagehide",keep);keep();};
  },[session]);

  function reset() {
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
  function add(additions:Step[],at=insert ?? steps.length) {
    if (!additions.length) return;
    session.change([...steps.slice(0,at),...additions,...steps.slice(at)]);
    select(at+additions.length-1);
  }
  function addTool(next: Tool, values:Values={}, extra: Partial<Step>={}) {
    const added = newStep(next,values,size);
    add([{...added,mask_ref:area?.ref,...extra}]);
  }
  function patch(edits: Partial<Step>) {
    session.change(steps.map((s,i)=>i===selected ? {...s,use_ref:undefined,...edits} : s));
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
    if (step && active) patch(updateSetting(step,key,value));
    else if (light) addTool(light,{[key]:value});
  }
  function applyTool(savedTool:Picture) {
    setSaved(savedTool);
    if (savedTool.asks?.length) setSheet("saved");
    else add(prepareCopy(savedTool.steps));
  }
  // Consume the entry action once, even when Strict Mode replays effects.
  const launch = useRef<(() => void) | undefined>(()=>{
    if (opening.saved) { applyTool(opening.saved);return; }
    const entry = opening.tool;
    if (!entry) return;
    const values: Values = record(start.settings) ? {...start.settings} : {};
    if (typeof start.prompt === "string" && start.prompt) values.prompt=start.prompt;
    const adapter = new URLSearchParams(location.search).get("adapter") ?? start.adapter;
    if (typeof adapter === "string") values.adapters=[{adapter_id:adapter,scale:1}];
    addTool(entry,values,{input_ref:typeof start.input === "string" ? start.input : undefined});
    if (start.sketch) {setPaint(newPaint(undefined,true));setPanel("brush");}
  });
  useEffect(()=>{
    launch.current?.();
    launch.current=undefined;
  },[]);
  useEffect(()=>{
    if (!picture?.id || opening.picture || new URLSearchParams(location.search).has("picture")) return;
    navigate(location.pathname+"?picture="+encodeURIComponent(picture.id),{replace:true});
  },[picture?.id,opening.picture,location.search,location.pathname,navigate]);

  function brush(base?:string, sketch?:boolean) {
    reset();setPaint(newPaint(base,sketch));setPanel("brush");setBoard(false);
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
    if (pendingArea || video || !currentUrl) return;
    setPendingArea(true);
    try {
      const point = x !== undefined && y !== undefined;
      const image = await mediaBytes(areaForStep && prior ? mediaUrl(libraryId,prior) : currentUrl);
      const mask = await segment({image, mode:point ? SegmentMode.POINT:SegmentMode.AUTO, points:point ? [{x,y}]:[]});
      if(!mask.maskRef || !mask.areaFraction) throw new Error("No edge found. Paint the area by hand.");
      if (remove && toolById.object_removal) {
        addTool(toolById.object_removal,{},{mask_ref:mask.maskRef});
      } else {
        chooseArea({ref:mask.maskRef, name:name || target || mask.regionClass || tr("Area"), suggestions:mask.suggestedEdits});
      }
      setTarget("");
    } catch(reason){notify(errorText(reason));}
    finally{setPendingArea(false);}
  }
  function finishBrush(ref:string) {
    if (paint?.sketch && step) { patch({input_ref:ref,from:undefined});setPanel("step"); }
    else chooseArea({ref,name:tr("Painted area")});
    setPaint(undefined);
  }
  async function refreshLibrary() {
    await Promise.all([["library",libraryId],["step-drafts",libraryId]].map(queryKey=>queries.invalidateQueries({queryKey})));
  }
  async function leave(path?:string) {
    session.stopAfterCurrent();
    // Opening Jobs must still work when a normally quick operation is
    // paused or waiting for capacity. Its accepted revision is already saved.
    const savedPicture = path === "/activity" ? await session.flush() : await session.finishQuick();
    const latest = session.snapshot();
    if (latest.dirty || latest.error) { notify(tr(explainFailure(latest.error || "Try again")));return; }
    await refreshLibrary();
    if (savedPicture?.status==="failed") notify(tr(explainFailure(savedPicture.error || "Review in Activity")));
    else if (savedPicture && latest.canUndo) notify(savedPicture.kind==="draft"?tr("Waiting in Make"):tr("Kept"),()=>{
      void session.undo().then(refreshLibrary);
    });
    navigate(path ?? (savedPicture?.kind==="draft" ? "/make" : "/"));
  }
  async function send() {
    setSheet(undefined);
    const last = await session.finishQuick();
    const latest = session.snapshot();
    if (latest.dirty || latest.error) { notify(tr(explainFailure(latest.error || "Try again")));return; }
    if (last?.steps.length && last.status!=="completed") {notify(tr("Finish the steps before sending out."));return;}
    const ref = last?.result_ref || original;
    const url = mediaUrl(libraryId,ref);
    if (!url) return;
    try {
      const image=await loadImage(url);
      sendOut({ref,url,width:image.width,height:image.height,name:source.title || tr("New picture")});
    } catch (reason) {notify(errorText(reason));}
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
  const failure = view.error || check.error?.message || picture?.error;
  function retry() {
    if (view.dirty) void session.flush();
    else if (busy) void check.refetch();
    else void session.play();
  }
  return { ...workspace, ...view, progressLabel: activityLabel(picture?.active_job,tr), original, libraryId, size, tone, current, prior, blank, video, session, opening, source, busy, selected,
    group, panel, sheet, expanded, board, test, compare, takes, area, pendingArea, paint, query, plan, saved, assetIds, step, card, old, failure, retry,
    reset, select, setPanel,setSheet,setExpanded,setBoard,setTest,setCompare,setTakes,setQuery,setPaint,setPlan,
    add, addTool, field, patch, chooseResult, home, shelf, dock, tap, locate, target, chooseArea, findArea, brush, finishBrush, undo, applyTool, leave, send, refreshLibrary, navigate, tr };
}

export type Editor = ReturnType<typeof useEditor>;
