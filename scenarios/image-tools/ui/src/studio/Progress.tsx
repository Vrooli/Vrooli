import { useEffect, useState } from "react";
import { CircleStop, Clock3 } from "lucide-react";
import { jobsClient } from "../api/jobs";
import { Sheet } from "../app/controls";
import { explainError } from "../app/problems";
import { jobPath } from "../house/jobs";
import { useTranslation } from "../i18n";
import { formatNumber, formatTimestamp } from "../i18n/format";
import { held, toolName } from "./model";
import type { Editor } from "./useEditor";

function Elapsed({start}:{start:string}) {
  const [now,setNow]=useState(Date.now);
  useEffect(()=>{
    const timer=window.setInterval(()=>setNow(Date.now()),1000);
    return ()=>window.clearInterval(timer);
  },[]);
  const seconds=Math.max(0,Math.floor((now-Date.parse(start))/1000));
  return <span role="timer" aria-live="off">{Math.floor(seconds/60)}:{String(seconds%60).padStart(2,"0")}</span>;
}

export function RenderProgress({editor:e}:{editor:Editor}) {
  const {picture,tr}=e;
  const job=picture?.active_job;
  const active=e.steps.find(s=>job?.id && s.job_id===job.id);
  const at=held(job);
  const paused=at==="paused";
  const scheduled=!!at && !paused;
  const running=job?.state==="running" && !at ? job : undefined;
  const {t}=useTranslation();
  const waiting=!at && job?.capacity_wait && (job.state==="queued" || job.state==="admitting");
  const shortage=waiting && job.shortfall;
  const started=running?.started_at || (waiting && job.waiting_since);
  const unit=shortage && shortage.pool==="cpu" ? 1000 : 2**30;
  const amount=(n:number)=>formatNumber(n/unit,{maximumFractionDigits:2});
  const stage=shortage ? t(`studio.${shortage.pool}`,{
    available:amount(shortage.available),requested:amount(shortage.requested),
  }) : tr(running?.stage || picture?.review_stage || "");
  const [show,setShow]=useState(false);
  useEffect(()=>{
    // Fast slider previews should feel immediate, but a stranded quick edit
    // still needs a visible path to Activity.
    if (!e.busy) {setShow(false);return;}
    const timer=window.setTimeout(()=>setShow(true),500);
    return ()=>window.clearTimeout(timer);
  },[e.busy]);
  if (!e.busy || (!show && !job && !e.steps.some(s=>s.slow && !s.off && s.state!=="good"))) return null;
  return <section className="ts-job" aria-label={tr("Jobs")}>
    <div role="status">
      <button title={tr("Jobs")} aria-label={stage ? e.progressLabel+" · "+stage : e.progressLabel} onClick={()=>void e.leave(job?.id?jobPath(job.id):"/activity")}>
        <Clock3 size={17}/>
        <span>{e.progressLabel}{started && <> · <Elapsed start={started}/></>}
          {scheduled && <small>{formatTimestamp(at)}</small>}
          {stage ? <small>{stage}</small> : !scheduled && (paused || active) && <small>{paused ? tr("Resume in Activity") : active && tr(toolName(active))}</small>}
        </span>
      </button>
      {!paused && !scheduled && job?.state!=="canceling" && <progress aria-label={tr("Progress")} max={100}
        value={job?.state==="running" && job.progress>0 ? job.progress : undefined}/>}
    </div>
    {job?.id && job.state!=="canceling" &&
      <button className="line" aria-label={tr("Cancel job")} title={tr("Cancel job")} onClick={()=>e.setSheet("cancel")}>
        <CircleStop size={19}/>{!e.phone && tr("Cancel job")}
      </button>}
  </section>;
}

export function CancelJob({editor:e}:{editor:Editor}) {
  const {tr}=e;
  // A new child can start while this confirmation is open. Never carry
  // a cancellation over to a different child or the next picture.
  const [id]=useState(e.picture?.active_job?.id);
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState("");
  const current=e.picture?.active_job;
  const close=()=>e.setSheet(undefined);
  async function cancel() {
    if (!id || current?.id!==id || busy) return;
    setBusy(true);
    e.session.stopAfterCurrent();
    try {
      await jobsClient.cancelJob({id});
      void e.checkStatus();
      close();
    } catch (reason) {
      setError(tr(explainError(reason).message));
      setBusy(false);
      void e.checkStatus();
    }
  }
  const ended=!id || current?.id!==id || current.state==="canceling";
  return <Sheet title={tr("Cancel this job?")} onClose={close}>
    <p>{tr(ended?"This job is no longer running.":"Your edits and earlier results will stay. Any remaining pictures will also stop.")}</p>
    {error && <p role="alert">{error}</p>}
    <div className="ts-actions">
      <button className="line" onClick={close}>{tr(ended?"Done":"Keep working")}</button>
      {!ended && <button className="solid" disabled={busy} onClick={()=>void cancel()}>{tr(busy?"Stopping…":"Cancel job")}</button>}
    </div>
  </Sheet>;
}
