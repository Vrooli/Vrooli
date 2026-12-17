import { useState } from "react";
import { Link } from "react-router-dom";
import { ScanLine } from "lucide-react";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { ExecutionStatus } from "@vrooli/proto-types/browser-automation-studio/v1/base/shared_pb";
import { Failure, Loading } from "@/components/Feedback";
import { useTranslation } from "@/i18n";
import { useExecutionHistory, useOrigins, useTimeline } from "./api";
import { Evidence } from "./Evidence";
import { modes, type FrameChoice, type VisualResult } from "./journeyChecks";

type Selection = {
  program: string;
  version: number;
  screenshots: boolean;
  labels?: ReadonlyMap<string,string>;
  choice?: FrameChoice;
  update: (next?:FrameChoice)=>void;
};
type Frame = ReturnType<typeof useTimeline>["data"];
// Repeated loop steps cannot identify one unambiguous before/after pair.
function uniqueFrames(run:string, data?:Frame, labels?: ReadonlyMap<string,string>) {
  const seen = new Set<string>(), repeated = new Set<string>();
  const rows = (data?.entries??[]).flatMap((entry,i)=>{
    const node = entry.nodeId, image = entry.telemetry?.screenshot;
    if (!node) return [];
    if (seen.has(node)) repeated.add(node);
    seen.add(node);
    if (!image?.artifactId || !image.width || !image.height ||
        !image.url.startsWith("/api/v1/browser/screenshots/"+run+"/artifacts/screenshots/")) return [];
    const label=labels?.get(node)?.trim() || entry.action?.metadata?.label?.trim();
    return [{node,image,title:String(i+1)+" · "+(label||node)}];
  });
  return rows.filter(r=>!repeated.has(r.node));
}

function ChooseFrame({program,version,choice,update,labels}:Selection & {choice:FrameChoice}) {
  const {t,i18n}=useTranslation("workbench");
  const origins=useOrigins(), history=useExecutionHistory();
  const completed=(history.data??[]).filter(r=>{
    const link=origins.data?.get(r.executionId);
    return r.status===ExecutionStatus.COMPLETED && link?.program_id===program && link.version===version;
  });
  const run=completed.find(r=>r.executionId===choice.run)?.executionId??"";
  const timeline=useTimeline(run,ExecutionStatus.COMPLETED);
  if (origins.isLoading||history.isLoading) return <Loading/>;
  if (origins.error||history.error) return <Failure error={origins.error||history.error}/>;
  if (!completed.length) return <p className="wb-hint">{t("visualFirstRun")}</p>;
  const frames=uniqueFrames(run,timeline.data,labels);
  const selected=frames.find(f=>f.node===choice.step);
  const format=new Intl.DateTimeFormat(i18n.language,{dateStyle:"medium",timeStyle:"medium"});
  return <>
    <label className="field">{t("visualRun")}
      <select value={run} onChange={e=>update({mode:choice.mode,run:e.target.value})}>
        <option value="">{t("chooseOne")}</option>
        {completed.map(r=>{
          const date=r.completedAt??r.startedAt;
          return <option key={r.executionId} value={r.executionId}>
            {date?format.format(timestampDate(date)):r.executionId}
          </option>;
        })}
      </select>
    </label>
    {timeline.isLoading&&<Loading/>}
    <Failure error={timeline.error} retry={()=>void timeline.refetch()}/>
    {run && timeline.data && (!frames.length?<p className="wb-hint">{t("visualNoFrames")}</p>:
      <label className="field">{t("visualFrame")}
        <select value={selected?.node??""} onChange={e=>update({mode:choice.mode,run,step:e.target.value})}>
          <option value="">{t("chooseOne")}</option>
          {frames.map(({node,title})=><option value={node} key={node}>{title}</option>)}
        </select>
      </label>)}
    {selected&&<div className="wb-before stack">
      <Evidence key={selected.image.artifactId} title={selected.title+" · "+String(selected.image.width)+" × "+String(selected.image.height)}
        src={selected.image.url} preview review={sha256=>
          <label className="wb-frame-consent">
            <input type="checkbox" checked={choice.approved?.sha256===sha256} onChange={e=>update({
              ...choice,approved:e.target.checked?{
                mode:choice.mode,execution_id:run,node_id:selected.node,artifact_id:selected.image.artifactId,
                width:selected.image.width,height:selected.image.height,sha256,consent:true,
              }:undefined,
            })}/>
            <span>{t("visualConsent")}<small>{t("visualPrivacy")}</small></span>
          </label>}/></div>}
  </>;
}

export function VisualCheck(props:Selection) {
  const {t}=useTranslation("workbench");
  const {choice,update,screenshots}=props;
  return <div className="wb-policy item">
    <ScanLine size={19}/><div><strong>{t("checkVisual")}</strong><small>{t(screenshots?"visualScope":"visualNeedsFrames")}</small></div>
    <select aria-label={t("checkVisual")} value={choice?.mode??"off"} disabled={!screenshots&&!choice}
      onChange={e=>{
        const mode=e.target.value;
        update(mode==="block"||mode==="report"?{...choice,mode,approved:undefined}:undefined);
      }}>
      {(["block","report","off"] as const).map(mode=>
        <option value={mode} key={mode} disabled={!screenshots&&mode!=="off"}>{t(modes[mode])}</option>)}
    </select>
    {choice&&screenshots&&<div className="wb-policy-extra stack"><ChooseFrame {...props} choice={choice}/></div>}
  </div>;
}

function RetainedFrame({run,node,label,labels}:{run:string;node:string;label:string;labels:ReadonlyMap<string,string>}) {
  const {t}=useTranslation("workbench");
  const timeline=useTimeline(run,ExecutionStatus.COMPLETED);
  const frame=uniqueFrames(run,timeline.data,labels).find(f=>f.node===node);
  return <div className="stack">
    <strong>{label}</strong>
    {timeline.isLoading?<Loading/>:frame?
      <Evidence title={label+" · "+frame.title} src={frame.image.url} preview/>:
      <small>{t("visualGone")}</small>}
    {frame&&<Link aria-label={t("visualViewRun")+" · "+label} to={"/runs?execution="+encodeURIComponent(run)+"&tab=evidence"}>{t("visualViewRun")}</Link>}
  </div>;
}

export function VisualDetails({result,current,labels}:{result:VisualResult;current:string;labels:ReadonlyMap<string,string>}) {
  const {t,i18n}=useTranslation("workbench");
  const [visible,reveal]=useState(false);
  const percent=result.fraction.toLocaleString(i18n.language,{style:"percent",maximumFractionDigits:2});
  return <>
    <strong>{t(result.fraction>0?"visualChanged":"visualStable",{percent})}</strong>
    <small>{result.width} × {result.height} · {t("visualMethod")}</small>
    {result.fraction>0&&<p>{t("visualAdvice")}</p>}
    <button type="button" aria-expanded={visible} onClick={()=>reveal(!visible)}>
      <ScanLine size={17}/>{t(visible?"visualClose":"visualOpen")}
    </button>
    {visible&&<div className="wb-frame-pair">
      <RetainedFrame run={result.baseline} node={result.node_id} labels={labels} label={t("visualBefore")}/>
      <RetainedFrame run={current} node={result.node_id} labels={labels} label={t("visualAfter")}/>
    </div>}
  </>;
}
