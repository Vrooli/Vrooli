import { Fragment, useEffect, useRef } from "react";
import { AlertTriangle, GalleryHorizontal, Plus, Workflow } from "lucide-react";
import { useTranslation } from "../i18n";
import { IconButton } from "../app/controls";
import type { Editor } from "./useEditor";
import { Preview } from "./Preview";
import { before, previewRef, reorder, toolName } from "./model";
import { BoardLinks } from "./Board";
import { Ring } from "./Compare";
import { mediaUrl } from "./media";

export function Frames({editor:e,board=false}:{editor:Editor;board?:boolean}) {
  const {tr,steps,old,original,selected} = e;
  const {t}=useTranslation();
  const waiting=steps.find(s=>s.state==="waiting" && !s.off);
  const row = useRef<HTMLDivElement>(null);
  const active = useRef<HTMLButtonElement>(null);
  useEffect(()=>{
    if(active.current && "scrollIntoView" in active.current) active.current.scrollIntoView({block:"nearest",inline:board?"center":"nearest"});
  },[selected,board,steps.length]);
  const toggle = <IconButton label={tr(board?"Strip":"Board")} onClick={()=>e.setBoard(!board)}>
    {board?<GalleryHorizontal size={19}/>:<Workflow size={19}/>}
  </IconButton>;
  return <section className={board?"ts-board":"ts-strip"} aria-label={tr(board?"Board":"Steps")}>
    {!!e.assetIds && e.assetIds.length>1 && <div className="ts-actions ts-selected-photos">
      <span className="soft">{t("photos.editFirst")}</span>
      {!!steps.length && <button className="line" onClick={()=>e.setSheet("batch")}>{tr("Do this to more")} ({e.assetIds.length-1})</button>}
    </div>}
    {waiting && (!e.card || waiting!==e.step) && !e.busy && <div className="ts-stale">
      <button className="line" onClick={()=>e.select(steps.indexOf(waiting))}>{tr("Review before making")} · {tr(toolName(waiting))}</button>
    </div>}
    {!!old.length && <div className="ts-stale">
      <AlertTriangle size={17}/><span>{old.length} {tr("out of date")}</span>
      <button className="line" onClick={()=>void e.session.play(true)}>{tr("Make again")}</button>
      <button className="line" onClick={()=>e.session.change(steps.map(s=>s.state==="old" ? {...s,use_ref:s.result_ref} : s))}>{tr("Leave it")}</button>
    </div>}
    <div className="ts-row">
      <div className="ts-frames" ref={row} onPointerDown={event=>{
        if(board && event.target===event.currentTarget)event.currentTarget.setPointerCapture(event.pointerId);
      }} onPointerMove={event=>{
        if(board && event.buttons && event.currentTarget.hasPointerCapture(event.pointerId))event.currentTarget.scrollLeft-=event.movementX;
      }}>
        {board && <BoardLinks row={row} steps={steps} index={selected}/>}
        {original && <button className="ts-frame" aria-pressed={selected<0} onClick={()=>e.select(-1)}>
          <span data-frame="original">{e.video ? <video src={mediaUrl(e.libraryId,original)} muted><track kind="captions"/></video>:<Preview source={original}/>}</span>{tr(e.video?"The original":"The photo")}
        </button>}
        {steps.map((s,i)=>{
          const input=before(steps,i,original);
          const ref=previewRef(steps,i,original);
          const depends=s.from==="original"?0:s.from?steps.findIndex(item=>item.id===s.from)+1:i;
          return <Fragment key={s.id}>
            {(i>0 || original) && <button className="ts-insert" data-branch={!!s.input_ref || !!s.from && s.from!==(steps[i-1]?.id??"original")} aria-label={tr("Insert step")+" "+String(i+1)} onClick={()=>e.shelf("all",i)}><Plus size={14}/></button>}
            <button className="ts-frame" ref={i===selected?active:null} aria-pressed={i===selected} data-off={s.off} draggable
              onClick={()=>e.select(i)} onDragStart={event=>event.dataTransfer.setData("text/step",String(i))}
              onDragOver={event=>event.preventDefault()} onDrop={event=>{
                const from=event.dataTransfer.getData("text/step");
                if (!from) return;
                const next=reorder(steps,Number(from),i);
                if(next!==steps) {e.session.change(next);e.select(i);}
              }}>
              <span data-frame={s.id}>
                {ref && e.video && !/\.(png|gif|jpg|webp|apng)$/i.test(ref) ? <video src={mediaUrl(e.libraryId,ref)} muted><track kind="captions"/></video> :
                  <Preview source={s.result_ref || s.use_ref ? ref : input} step={!s.result_ref && !s.off ? s:undefined}/>}
                {s.state==="old" && <AlertTriangle size={16}/>}
                {board && i===selected && <Ring/>}
              </span>
              <b>{i+1} · {tr(toolName(s))}</b>
              {board && <small>{tr("From")} {s.input_ref?tr("Another photo"):depends || tr(e.video?"The original":"The photo")}
                {s.reference_step && " + "+String(steps.findIndex(item=>item.id===s.reference_step)+1)}
              </small>}
              {board && !!(s.reference_ref || s.mask_ref || s.input_ref || s.plates?.length) && <i>{[s.reference_ref,s.mask_ref,s.input_ref,...(s.plates?.slice(0,3).map(p=>p.ref)??[])].map((item,j)=>item && <Preview key={j} source={item}/>)}</i>}
            </button>
          </Fragment>;
        })}
        {!steps.length && <p>{tr("Every change becomes a step here. Your photo itself is never touched.")}</p>}
        {board && <button className="chip" onClick={()=>e.shelf("all")}><Plus size={18}/>{tr("Next step")}</button>}
      </div>
      {!!steps.length && toggle}
    </div>
  </section>;
}
