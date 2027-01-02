import { useEffect, useRef, useState, useId, type PointerEvent } from "react";
import { Eraser, FlipHorizontal2, Pen, Redo2, Undo2 } from "lucide-react";
import { stepsApi } from "../api/steps";
import { useWorkspace } from "../app/workspace";
import type { Size } from "./model";
import { explainError } from "../app/problems";
import { useWords } from "../app/words";
import { loadImage, mediaUrl, toPNG } from "./media";

import { changeStroke, type Paint } from "./paint";
function draw(canvas: HTMLCanvasElement, paint: Paint, base?: HTMLImageElement) {
  const ctx = canvas.getContext("2d");
  if (!ctx) return;
  const { width, height } = canvas;
  ctx.globalCompositeOperation = "source-over";
  ctx.fillStyle = paint.sketch ? "#fff" : "#000";
  ctx.fillRect(0,0,width,height);
  if (base) ctx.drawImage(base,0,0,width,height);
  ctx.lineCap = "round";
  ctx.lineJoin = "round";
  for (const stroke of paint.strokes) {
    if (stroke === "invert") {
      ctx.globalCompositeOperation = "difference";
      ctx.fillStyle = "#fff";
      ctx.fillRect(0,0,width,height);
      ctx.globalCompositeOperation = "source-over";
      continue;
    }
    ctx.lineWidth = stroke.diameter * width;
    ctx.strokeStyle = stroke.erase === !!paint.sketch ? "#fff" : "#000";
    ctx.beginPath();
    // A tap has no segment to stroke in Chromium. Draw the same round
    // footprint for the preview and the full-resolution selection.
    const start = stroke.points[0];
    if (start && stroke.points.every(({x,y}) => x === start.x && y === start.y)) {
      ctx.fillStyle = ctx.strokeStyle;
      ctx.arc(start.x * width, start.y * height, ctx.lineWidth / 2, 0, Math.PI * 2);
      ctx.fill();
    } else {
      for (const {x,y} of stroke.points) ctx.lineTo(x * width, y * height);
      ctx.stroke();
    }
  }
}

export function BrushSurface({paint, change, size}: {paint:Paint; change:(next:Paint)=>void;size:Size}) {
  const {libraryId} = useWorkspace();
  const canvas = useRef<HTMLCanvasElement>(null);
  const tint=useId().replace(/:/g,"");
  const [base, setBase] = useState<HTMLImageElement>();
  const scale = Math.min(1, 1800/Math.max(size.width,size.height));
  useEffect(() => {
    if (!paint.base) return;
    let current = true;
    void loadImage(mediaUrl(libraryId, paint.base)).then(image => {if(current) setBase(image);}).catch(() => { if (current) setBase(undefined); });
    return () => { current = false; };
  },[paint.base, libraryId]);
  useEffect(() => {
    if (canvas.current) draw(canvas.current,paint,base);
  },[base,paint]);
  function point(e: PointerEvent<HTMLCanvasElement>, start: boolean) {
    if (paint.saving) return;
    if (!start && !e.currentTarget.hasPointerCapture(e.pointerId)) return;
    if (start) e.currentTarget.setPointerCapture(e.pointerId);
    const rect = e.currentTarget.getBoundingClientRect();
    const p = { x:(e.clientX-rect.left)/rect.width, y:(e.clientY-rect.top)/rect.height };
    const strokes = paint.strokes.slice();
    const last = strokes[strokes.length-1];
    if (start) strokes.push({points:[p,p], diameter:paint.diameter/rect.width, erase:paint.erase});
    else if (last && last !== "invert") strokes[strokes.length-1] = {...last, points:[...last.points,p]};
    change({...paint,strokes,undone:undefined});
  }
  return <>
    <svg width="0" height="0" style={{position:"absolute"}} aria-hidden="true"><filter id={tint} colorInterpolationFilters="sRGB">
      <feColorMatrix values="0 0 0 0 1  0 0 0 0 .05  0 0 0 0 .2  1 0 0 0 0"/>
    </filter></svg>
    <canvas style={{filter:paint.sketch?"none":"url(#"+tint+")"}} className={paint.sketch ? "ts-draw" : "ts-draw ts-mask-paint"} ref={canvas} width={size.width*scale} height={size.height*scale}
    onPointerDown={e => point(e,true)} onPointerMove={e => point(e,false)} /></>;
}

export function BrushCard({paint, change, size, done}: {paint:Paint; change:(next:Paint)=>void; size:Size; done:(ref:string)=>void}) {
  const {libraryId} = useWorkspace();
  const tr = useWords();
  const active=useRef<AbortController>();
  useEffect(()=>()=>active.current?.abort(),[]);
  const busy=paint.saving;
  const [error, setError] = useState("");
  async function upload() {
    if (active.current) return;
    const controller=new AbortController();
    active.current=controller;
    change({...paint,saving:true});
    setError("");
    try {
      const canvas = document.createElement("canvas");
      canvas.width = size.width;
      canvas.height = size.height;
      draw(canvas,paint,paint.base ? await loadImage(mediaUrl(libraryId,paint.base)) : undefined);
      const image=await toPNG(canvas);
      controller.signal.throwIfAborted();
      const result = await stepsApi.upload(image,controller.signal);
      if (!controller.signal.aborted) {
        active.current=undefined;
        done(result.ref);
      }
    } catch(reason) {
      if (!controller.signal.aborted) setError(tr(explainError(reason).message));
    } finally {
      if (active.current===controller) {
        active.current=undefined;
        if (!controller.signal.aborted) change(paint);
      }
    }
  }
  return <>
    <div className="ts-body">
      <div className="ts-choice">
        <button disabled={busy} aria-pressed={!paint.erase} onClick={()=>change({...paint,erase:false})}><Pen size={16}/>{tr("Paint")}</button>
        <button disabled={busy} aria-pressed={paint.erase} onClick={()=>change({...paint,erase:true})}><Eraser size={16}/>{tr("Rub out")}</button>
      </div>
      <div className="ts-range"><label>{tr("Brush size")}<output>{paint.diameter}</output>
        <input type="range" disabled={busy} aria-label={tr("Brush size")} min={1} max={150} value={paint.diameter} onChange={e=>change({...paint,diameter:e.target.valueAsNumber})} /></label>
      </div>
      <div className="chips">
        <button className="chip" disabled={busy || !paint.strokes.length} onClick={()=>change(changeStroke(paint))}><Undo2 size={16}/>{tr("Undo")}</button>
        <button className="chip" disabled={busy || !paint.undone?.length} onClick={()=>change(changeStroke(paint,true))}><Redo2 size={16}/>{tr("Redo")}</button>
        {!paint.sketch && <button className="chip" disabled={busy} onClick={()=>change({...paint,strokes:[...paint.strokes,"invert"],undone:undefined})}><FlipHorizontal2 size={16}/>{tr("Everything else")}</button>}
      </div>
      {error && <p role="alert">{error}</p>}
    </div>
    <div className="ts-footer">{busy ? <div className="ts-actions">
      <span role="status">{tr("Saving…")}</span>
      <button className="line" onClick={()=>{active.current?.abort();active.current=undefined;change({...paint,saving:false});}}>{tr("Cancel")}</button>
    </div> : <button className="ts-run" disabled={!paint.base && !paint.strokes.length} onClick={()=>void upload()}>{tr(paint.sketch?"Use this sketch":"Use this area")}</button>}</div>
  </>;
}
