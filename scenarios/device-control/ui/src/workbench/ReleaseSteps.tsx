import { ArrowUpRight, Globe, Smartphone } from "lucide-react";
import { Link } from "react-router-dom";
import { DeviceControlApiError } from "@/api/client";
import { Failure } from "@/components/Feedback";
import { useTranslation } from "@/i18n";
import type { Program } from "./api";
import { assertionChoices, deviceTarget, gesturePixels, nameOf, recordedFrame, sourceText, targetOf } from "./model";
import { revisionPath, useRevision, type Revision } from "./releases";

const problems = {
  release_browser_steps:"releaseWebGuide", release_device_steps:"releaseNativeGuide",
  release_capability:"releaseCapabilities", release_changed:"releaseChanged", release_target:"releaseUnavailable",
  release_in_use:"releaseInUse", review_required:"releaseReviewAgain", not_found:"releaseMissing",
} as const;

export function ReleaseError({error}:{error:unknown}) {
  const {t}=useTranslation("workbench");
  if (error instanceof DeviceControlApiError && Object.prototype.hasOwnProperty.call(problems,error.code)) {
    return <p role="alert" className="wb-hint">{t(problems[error.code as keyof typeof problems])}</p>;
  }
  return <Failure error={error}/>;
}

export function Station({kind,number}:{kind:Program["kind"];number:number}) {
  const Icon=kind==="browser"?Globe:Smartphone;
  return <span className="wb-station"><span className="wb-ordinal">{number}</span><Icon aria-hidden size={18}/></span>;
}

function useStepLabels(program?:Program) {
  const {t}=useTranslation("workbench");
  if(!program)return [];
  return program.kind==="browser"?program.definition.nodes.map(n=>{
    const params=n.action?.params;
    const target=targetOf(n);
    const detail=[target];
    if (params?.case==="assert") {
      const entry=Object.entries(assertionChoices).find(([mode])=>mode===String(params.value.mode));
      const expected=params.value.expected?.kind;
      if(entry)detail.push(t(entry[1]));
      if(expected?.case==="stringValue")detail.push(expected.value);
    } else if (params?.case==="input") detail.push(params.value.value);
    return {id:n.id,label:nameOf(params?.case??""),detail:detail.filter(Boolean).join(" · ")};
  }):program.definition.steps.map(s=>{
    const size=recordedFrame(s);
    const detail=size?[gesturePixels(s),t("screenPixels",{size}),
      s.kind==="swipe"?t("ms",{value:Number(s.arguments.duration_ms)||300}):""].filter(Boolean).join(" · "):
      s.kind==="key"?s.target.replace(/^KEYCODE_/,""):deviceTarget(s);
    return {id:s.id,label:nameOf(s.kind),detail};
  });
}

// Compare the visible action sequence at each step. The full definitions
// remain available at review, including hidden options and durations.
export function ChangedTargets({original,current}:{original:Revision;current:Program}){
  const {t}=useTranslation("workbench");
  const prior=useRevision(original);
  const before=useStepLabels(prior.data?.program);
  const after=useStepLabels(current);
  if(prior.error)return <Failure error={prior.error} retry={()=>void prior.refetch()}/>;
  if(!prior.data)return null;
  const changed=Array.from({length:Math.max(before.length,after.length)},(_,index)=>index)
    .filter(i=>before[i]?.label!==after[i]?.label||before[i]?.detail!==after[i]?.detail);
  if(!changed.length)return null;
  const title=(step?:typeof before[number])=>step?[step.label,step.detail].filter(Boolean).join(" · "):"—";
  return <details className="wb-show-steps wb-changed-targets" open={changed.length<=3}>
    <summary>{t("releaseChanges")}</summary>
    <dl>{changed.map(i=><div key={i}>
      <dt>{t("selectStep",{value:i+1})}</dt>
      <dd><small>{t("before")}</small><bdi>{title(before[i])}</bdi></dd>
      <dd><small>{t("after")}</small><bdi>{title(after[i])}</bdi></dd>
    </div>)}</dl>
  </details>;
}

export function Steps({program,expanded=false,failed}:{program:Program;expanded?:boolean;failed?:string}) {
  const {t}=useTranslation("workbench");
  const steps=useStepLabels(program);
  const asserts=program.kind==="browser"?program.definition.nodes.some(n=>n.action?.params.case==="assert"):
    program.definition.steps.some(s=>s.kind==="assert-foreground"||s.kind==="semantic-assert");
  const index=failed?steps.findIndex(s=>s.id===failed):-1;
  const problem=steps[index];
  const list=<ol className="wb-pair-steps">
    {steps.map(s=><li key={s.id}><span>{s.label}</span><bdi>{s.detail}</bdi></li>)}
  </ol>;
  return <>
    {problem&&<div className="wb-release-failure">
      <strong>{t("selectStep",{value:index+1})} · {problem.label}</strong>
      <bdi>{problem.detail}</bdi>
    </div>}
    {expanded?list:<details className="wb-show-steps">
      <summary>{t(steps.length===1?"stepSingle":"stepCount",{value:steps.length})} · {t(asserts?"releaseWithProof":"releaseActionsOnly")}</summary>
      {list}
      <Link className="button ghost" to={revisionPath(program)}>{t("openPinned")}<ArrowUpRight size={15}/></Link>
    </details>}
    {expanded && <>
      {!asserts&&<small>{t("releaseActionsOnly")}</small>}
      <details className="wb-show-steps"><summary>{t("releaseExact")}</summary><pre dir="ltr">{sourceText(program)}</pre></details>
    </>}
  </>;
}
