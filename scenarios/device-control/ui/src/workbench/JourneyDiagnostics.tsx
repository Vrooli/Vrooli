import { PointingModel } from "./PointingModel";
import { ChevronDown, ChevronRight } from "lucide-react";
import { Link } from "react-router-dom";
import { useTranslation } from "@/i18n";
import { VisualDetails } from "./VisualCheck";
import { Badge } from "./common";
import type { BrowserEnvironment, Origin } from "./api";
import { checkNames, modes, type CheckPlan, type CheckReport, type ColdLoads, type Interaction, type Observation, type Outcome } from "./journeyChecks";

interface Context {
  origin:Origin;
  labels:Map<string,string>;
  environment?:BrowserEnvironment;
}
const reasons={
  pending_requests:"pendingRequests",no_receipt:"checksNoReceipt",partial:"checksPartial",checkpoint:"checkpointMissing",no_clicks:"noClicks",no_pair:"noMousePair",
  visual_evidence:"visualGone",visual_owner:"visualOwner",visual_result:"visualIncomplete",visual_viewport:"visualViewport",
  expired:"checkExpired",owner_unavailable:"ownerOffline",incomplete_loads:"loadMismatch",route_unavailable:"lhRouteHint",page_unverified:"lhUnverified",interrupted:"lhInterrupted",
} as const;
const ruleGuidance={
  "button-name":"nameControl","input-button-name":"nameControl","select-name":"nameControl","aria-input-field-name":"nameControl",
  "aria-toggle-field-name":"nameControl",label:"nameControl","link-name":"linkText","image-alt":"imageAlternative","input-image-alt":"imageAlternative",
  "color-contrast":"contrastAdvice","html-has-lang":"htmlLanguage","html-lang-valid":"htmlLanguage","document-title":"documentTitle",
} as const;

function Location({context,id}:{context:Context;id:string}) {
  const {t}=useTranslation("workbench");
  const {origin,environment,labels}=context;
  const query=new URLSearchParams({program:origin.program_id,revision:String(origin.version),step:id});
  return <Link className="row wb-check-step" to={"/library?"+query.toString()} state={{environment,validation:origin.checks?.plan}}>
    <span className="grow">{t("observedAt",{number:Array.from(labels.keys()).indexOf(id)+1||"·",step:labels.get(id)||id})}</span>
    <span className="row">{t("checkRepairStep")}<ChevronRight size={14}/></span>
  </Link>;
}
function AccessibilityResult({steps,context}:{steps:Observation[];context:Context}){
  const {t}=useTranslation("workbench");
  return <>
    {steps.map(({node_id,axe})=>axe&&<div key={node_id} className="wb-check-detail stack">
      <Location context={context} id={node_id}/>
      <small>{t("axeRules",{version:axe.version,passed:axe.passes})}</small>
      {axe.violations?.map(v=><div key={v.id}>
        <strong>{t("axeIssue",{rule:v.id,count:v.count})}</strong>
        <p>{t(Object.prototype.hasOwnProperty.call(ruleGuidance,v.id)?ruleGuidance[v.id as keyof typeof ruleGuidance]:"axeRuleReview")}</p>
      </div>)}
      {!!axe.incomplete?.length&&<p className="wb-hint">{t("manualRules",{rules:axe.incomplete.join(", ")})}</p>}
    </div>)}
    <small>{t("keyboardAdvice")}</small>
  </>;
}

function RuntimeResult({steps,context,network}:{steps:Observation[];context:Context;network:boolean}){
  const {t}=useTranslation("workbench");
  const sum=(rows:Observation[],field:"console_errors"|"exceptions"|"warnings"|"requests"|"failed"|"expected_offline")=>
    rows.reduce((n,row)=>n+(row[field]??0),0);
  const summary=(rows:Observation[])=>network?t("networkCounts",{requests:sum(rows,"requests"),
    failed:sum(rows,"failed")+rows.reduce((n,row)=>n+(row.http?.length??0),0),offline:sum(rows,"expected_offline")}):
    t("runtimeCounts",{errors:sum(rows,"console_errors"),exceptions:sum(rows,"exceptions"),warnings:sum(rows,"warnings")});
  const issues=steps.filter(row=>network ? row.failed||row.http?.length : row.console_errors||row.warnings||row.exceptions);
  if(!steps.length)return null;
  const pending=steps.reduce((n,s)=>n+(s.pending_requests??0),0);
  const retries=steps.filter(row=>row.retry).length;
  return <>
    <strong>{summary(steps)}</strong>
    {network&&pending>0&&<p>{t("pendingCount",{count:pending})}</p>}
    {network&&retries>0&&<p>{t("retriedSteps",{count:retries})}</p>}
    {!!issues.length&&<p>{t(network?"networkAdvice":"runtimeAdvice")}</p>}
    {issues.map((row,i)=><div key={i} className="stack wb-check-detail">
      <Location context={context} id={row.node_id}/>
      {network&&row.http?.length?<><strong dir="ltr">{[...new Set(row.http)].map(status=>"HTTP "+String(status)).join(" · ")}</strong>
        <p>{t(row.http.some(code=>code>=500)?"serviceFault":"requestFault")}</p></>:issues.length>1&&<p>{summary([row])}</p>}
    </div>)}
  </>;
}

function Chart({points}:{points:NonNullable<Interaction["path"]>}){
  const {t}=useTranslation("workbench");
  // Each segment has a separate coordinate space. Never join across a
  // scroll, viewport change or navigation. Render the longest sequence.
  const groups=new Map<number,typeof points>();
  for(const p of points){
    const group=groups.get(p.segment);
    if(group)group.push(p);else groups.set(p.segment,[p]);
  }
  const path=Array.from(groups.values()).sort((a,b)=>b.length-a.length)[0];
  const first=path?.[0];
  if(!first||path.length<2)return null;
  const w=first.view_width, h=first.view_height, radius=Math.max(w,h)/70;
  return <figure className="wb-travel">
    <svg viewBox={[-radius,-radius,w+2*radius,h+2*radius].join(" ")} role="img" aria-label={t("pathChart")}>
      <rect x="0" y="0" width={w} height={h} rx={radius} fill="var(--surface)" stroke="var(--line)" strokeWidth={radius/5}/>
      <polyline fill="none" points={path.map(p=>[p.x,p.y].join(",")).join(" ")} stroke="currentColor" strokeWidth={radius/4} strokeDasharray={radius/1.6}/>
      {path.map((p,i)=><circle key={i} cx={p.x} cy={p.y} r={i===0||i===path.length-1?radius:radius*0.62}
        fill={i===0?"var(--surface)":"currentColor"} stroke="currentColor" strokeWidth={radius/4}/>)}
    </svg>
    <figcaption>{groups.size>1&&<>{t("pathSegment",{count:path.length})} · </>}{t("pathChart")} · <bdi>{w} × {h}</bdi></figcaption>
  </figure>;
}
function Metric({label,value}:{label:string;value:string|number}){
  return <div><dt>{label}</dt><dd><bdi>{value}</bdi></dd></div>;
}
function InteractionResult({data,plan,context,prediction}:{data:Interaction;plan:CheckPlan;context:Context;prediction:boolean}){
  const {t,i18n}=useTranslation("workbench");
  const {peak}=data;
  const rounded=(n:number,digits=0)=>n.toLocaleString(i18n.language,{maximumFractionDigits:digits});
  const px=(n:number)=>rounded(n)+" CSS px";
  if(prediction)return <>
    {peak&&<>
      <Location context={context} id={peak.node_id}/>
      <dl className="wb-measures"><Metric label={t("modelPeak")} value={t("bits",{value:rounded(peak.bits,2)})}/></dl>
      <p>{t("difficultyBasis",{distance:rounded(peak.distance),width:rounded(peak.width,1),bits:rounded(plan.max_difficulty,1)})}</p>
      {peak.bits>plan.max_difficulty&&<p>{t("predictionAdvice")}</p>}
      <PointingModel peak={peak}/>
    </>}
    <small>{t("pointingMethod")}</small>
  </>;
  return <>
    <dl className="wb-measures">
      <Metric label={t("observedClicks")} value={data.clicks}/>
      <Metric label={t("endpointDistance")} value={data.legs?px(data.distance):t("notEvaluated")}/>
      <Metric label={t("sampledTravel")} value={data.measured_legs?px(data.travel):t("notEvaluated")}/>
      <Metric label={t("targetReturns")} value={data.backtracks}/>
    </dl>
    <small>{t("pointerLimits",{clicks:plan.max_clicks,distance:rounded(plan.max_distance)})}</small>
    {(data.clicks>plan.max_clicks||data.distance>plan.max_distance)&&<p>{t("effortAdvice")}</p>}
    {data.path&&<Chart points={data.path}/>}
    {data.measured_legs>0&&<p>{t("pointerDetails",{measured:data.measured_legs,total:data.legs,excess:rounded(data.excess,1)})}</p>}
    {data.max_overshoot!==undefined&&<p>{t("maxOvershoot",{distance:rounded(data.max_overshoot,1)})}</p>}
    <p>{t("tabMoves",{moves:data.focus_moves,returns:data.focus_returns})}</p>
    {data.focus_moves>0&&<details className="wb-details">
      <summary>{t("focusOrder")}</summary>
      {context.origin.checks?.steps?.map((row,i)=>row.focus_order?.length?<div key={i} className="wb-check-detail">
        <Location context={context} id={row.node_id}/>
        <bdi dir="ltr">{row.focus_order.join(" → ")}{(row.focus_moves??0)>row.focus_order.length&&" …"}</bdi>
      </div>:null)}
    </details>}
    {data.touches+data.pens>0&&<p>{t("otherPointers",{touch:data.touches,pen:data.pens})}</p>}
    <small>{t("travelMethod")}</small>
  </>;
}

const categories={
  performance:{label:"speedScore",value:"performance",help:"lhSpeed"},
  "best-practices":{label:"practiceScore",value:"best_practices",help:"lhPractices"},
  seo:{label:"seoScore",value:"seo",help:"lhSEO"},
} as const;
function LandingSummary({data}:{data:ColdLoads}){
  const {t,i18n}=useTranslation("workbench");
  const limit=data.limits?.find(item=>item.severity==="error")??data.limits?.[0];
  const metric=categories[limit?.category??"performance"];
  return <>{t(metric.label)} {data[metric.value].toLocaleString(i18n.language,{style:"percent",maximumFractionDigits:1})}</>;
}
function LandingResult({data}:{data:ColdLoads}){
  const {t,i18n}=useTranslation("workbench");
  const score=(n:number)=>n.toLocaleString(i18n.language,{style:"percent",maximumFractionDigits:1});
  return <>
    <strong>{t("landingPage")} · <bdi>{data.scenario+data.path}</bdi></strong>
    <dl className="wb-measures">
      <Metric label={t("speedScore")} value={score(data.performance)}/>
      <Metric label={t("practiceScore")} value={score(data.best_practices)}/>
      <Metric label={t("seoScore")} value={score(data.seo)}/>
      <Metric label={t("checkAccessibility")} value={score(data.accessibility)}/>
    </dl>
    {data.lcp_ms!==undefined&&<p>{t("lcpMetric")} · {t("ms",{value:data.lcp_ms})}</p>}
    {data.limits?.map((limit,i)=><p key={i} className="wb-hint stack">
      <strong>{t(limit.severity==="error"?"scoreLimit":"scoreWarn",{
        category:t(categories[limit.category].label),
        score:score(data[categories[limit.category].value]),value:score(limit.threshold),
      })}</strong>
      <span>{t(categories[limit.category].help)}</span>
    </p>)}
    <small>{t("landingScope")}</small>
  </>;
}

function CheckContent({item,report,context}:{item:Outcome;report:CheckReport;context:Context}){
  const {t}=useTranslation("workbench");
  const {steps=[],interaction,lighthouse,plan,visual}=report;
  return <div className="wb-check-content stack">
    {item.reason&&<p className="wb-hint">{t(Object.prototype.hasOwnProperty.call(reasons,item.reason)?reasons[item.reason as keyof typeof reasons]:"checksNoReceipt")}</p>}
    {item.check==="accessibility"&&<AccessibilityResult steps={steps} context={context}/>}
    {(item.check==="console"||item.check==="network")&&<RuntimeResult steps={steps} context={context} network={item.check==="network"}/>}
    {(item.check==="effort"||item.check==="prediction")&&interaction&&
      <InteractionResult data={interaction} context={context} plan={plan} prediction={item.check==="prediction"}/>}
    {item.check==="visual"&&visual&&<>
      <Location context={context} id={visual.node_id}/>
      <VisualDetails result={visual} current={context.origin.execution_id} labels={context.labels}/>
    </>}
    {item.check==="lighthouse"&&lighthouse&&<LandingResult data={lighthouse}/>}
  </div>;
}

export function PendingChecks({origin}:{origin:Origin}){
  const {t}=useTranslation("workbench");
  const mode=origin.checks?.plan.lighthouse;
  return <div role="status" className="stack">
    <strong>{t("checksInProgress")}</strong>
    {mode&&mode!=="off"&&<p>{t("lhPending")}</p>}
  </div>;
}

export function JourneyDiagnostics(context:Context){
  const {t}=useTranslation("workbench");
  const {quality,checks:report}=context.origin;
  if(quality==="pending") return <PendingChecks origin={context.origin}/>;
  if(!report)return <p>{t("checksPrivate")}</p>;
  if(!report.items?.length)return <p className="wb-hint">{t("checksNoReceipt")}</p>;
  const multiple=report.items.length>1;
  const passed=report.items.filter(i=>i.status==="passed").length;
  const reviews=quality==="findings"&&!report.items.some(i=>i.status==="findings");
  return <div className="stack">
    {multiple&&<div className="row wrap">
      <strong className="grow">{t("checksPassed",{passed,total:report.items.length})}</strong>
      {quality&&<Badge status={quality}/>}
    </div>}
    {quality==="blocked"&&<div className="row">
      <p className="grow">{t("checksBlocked")}</p>
      {!multiple&&<Badge status={quality}/>}
    </div>}
    {multiple&&quality==="findings"&&<p>{t(reviews?"checksReview":"checksAttention")}</p>}
    {report.items.map(item=><details key={item.check} className="wb-verdict" open={item.status!=="passed"}>
      <summary className="row">
        <div className="grow"><strong>{t(item.check==="visual"?"checkVisual":checkNames[item.check])}</strong><small>{t(modes[item.mode])}
          {item.check==="lighthouse"&&report.lighthouse&&<> · <LandingSummary data={report.lighthouse}/></>}
          {item.check==="effort"&&report.interaction&&report.interaction.legs>0&&<> · {t("effortTeaser",{clicks:report.interaction.clicks,distance:Math.round(report.interaction.distance)})}</>}
          {item.check==="prediction"&&report.interaction?.peak&&<> · {t("bits",{value:Number(report.interaction.peak.bits.toFixed(2))})}</>}
          {item.check==="accessibility"&&!!report.steps?.some(s=>s.axe)&&<> · {t("checkpointSummary",{count:report.steps.filter(s=>s.axe).length})}</>}
        </small></div>
        <Badge status={item.status==="review"?"needsReview":item.status}/><ChevronDown size={16}/>
      </summary>
      <CheckContent item={item} report={report} context={context}/>
    </details>)}
  </div>;
}
