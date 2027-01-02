import { NavigateDestinationType } from "@vrooli/proto-types/browser-automation-studio/v1/actions/action_pb";
import type { WorkflowDefinitionV2 } from "@vrooli/proto-types/browser-automation-studio/v1/workflows/definition_pb";
import { allowsSimulation } from "./conditions";

export const checkNames = {
  accessibility:"checkAccessibility", console:"checkConsole", network:"checkNetwork",
  lighthouse:"checkLighthouse", effort:"checkEffort", prediction:"checkPrediction",
} as const;
export const modes = {block:"modeBlock",report:"report",off:"modeOff"} as const;
export type Mode=keyof typeof modes;
export type Check=keyof typeof checkNames;
export type Policy = Record<Check,Mode> & {max_clicks:number;max_distance:number;max_difficulty:number};
export type CheckPlan=Policy & {checkpoints?:string[]};
export type VisualMode=Exclude<Mode,"off">;
export type FrameApproval={
  mode:VisualMode;execution_id:string;node_id:string;artifact_id:string;
  sha256:string;width:number;height:number;consent:true;
};
export type ApprovedChecks=CheckPlan & {visual?:FrameApproval};
export type FrameChoice={mode:VisualMode;run?:string;step?:string;approved?:FrameApproval};
export type VisualResult={baseline:string;node_id:string;width:number;height:number;fraction:number};
export type Profile={id:string;version:number;name:string;policy:Policy};

export const checks=Object.keys(checkNames) as Check[];
export const stepsOnly:Policy={
  accessibility:"off",console:"off",network:"off",lighthouse:"off",effort:"off",prediction:"off",
  max_clicks:8,max_distance:1600,max_difficulty:4.5,
};
export const presets = {
  stepsOnly,
  releaseChecks:{...stepsOnly,accessibility:"block",console:"block",network:"block",effort:"report",prediction:"report"},
  interactionChecks:{...stepsOnly,effort:"report",prediction:"report"},
  runtimeChecks:{...stepsOnly,console:"report",network:"report"},
} as const;
export const profileOf = (plan:CheckPlan):Policy => {
  const { checkpoints:_, ...policy } = plan;
  return policy;
};
export function restoredChecks(state:unknown):CheckPlan|undefined {
  if (!state || typeof state!=="object" || !("validation" in state) || !state.validation || typeof state.validation!=="object") return;
  const value=state.validation as Partial<CheckPlan>;
  const policy={...stepsOnly};
  for (const k of checks) {
    const mode=value[k];
    if (!mode || !Object.prototype.hasOwnProperty.call(modes,mode) || (k==="prediction" && mode==="block")) return;
    policy[k]=mode;
  }
  for (const key of ["max_clicks","max_distance","max_difficulty"] as const) {
    const n=value[key];
    if (typeof n!=="number" || !Number.isFinite(n)) return;
    policy[key]=n;
  }
  const steps=value.checkpoints;
  if (steps && (!Array.isArray(steps) || steps.some(x=>typeof x!=="string") || steps.length>3)) return;
  return checks.some(key=>policy[key]!=="off") ? {...policy,checkpoints:steps} : undefined;
}

export function openingRoute(flow:WorkflowDefinitionV2) {
  const first=flow.nodes[0], p=first?.action?.params;
  if (!first || p?.case!=="navigate" || flow.edges.some(e=>e.target===first.id)) return;
  const {scenario,scenarioPath,url,destinationType}=p.value;
  const path=scenarioPath || "/";
  if (destinationType!==NavigateDestinationType.SCENARIO || !scenario || url ||
    scenario.length>160 || !/^[a-z0-9]+(-[a-z0-9]+)*(@[a-z0-9]+(-[a-z0-9]+)*)?$/.test(scenario) ||
    !/^\/[a-zA-Z0-9_.~/-]{0,1023}$/.test(path) || path.includes("//") ||
    path.split("/").some(p=>p===".."||p===".") || (path.length>1&&path.endsWith("/"))) return;
  return {scenario,path};
}
export const checkpoints = (flow:WorkflowDefinitionV2) =>
  flow.nodes.flatMap((node,index)=> {
    const kind=node.action?.params.case;
    return kind && !["conditional","loop","subflow","tabSwitch","networkMock"].includes(kind)
      && /^[a-zA-Z0-9._:-]{1,128}$/.test(node.id) ? [{id:node.id,index,label:node.action?.metadata?.label?.trim(),kind}] : [];
  });
export const validChecks=(flow:WorkflowDefinitionV2,plan?:CheckPlan) => {
  if (!plan) return true;
  if (!allowsSimulation(flow) || plan.lighthouse!=="off" && !openingRoute(flow)) return false;
  if (plan.max_clicks<1||plan.max_clicks>256||!Number.isInteger(plan.max_clicks)||
    plan.max_distance<1||plan.max_distance>100000||!Number.isInteger(plan.max_distance)||
    plan.max_difficulty<0.1||plan.max_difficulty>20) return false;
  if(plan.accessibility==="off")return !plan.checkpoints?.length;
  const options=checkpoints(flow),selected=plan.checkpoints ?? [];
  return selected.length>0 && selected.length<=3 && new Set(selected).size===selected.length &&
    selected.every(id=>options.some(option=>option.id===id));
};

export interface Observation {
  node_id:string;
  console_errors?:number; warnings?:number; exceptions?:number;
  requests?:number;pending_requests?:number;retry?:boolean; failed?:number; expected_offline?:number; http?:number[];
  focus_order?:number[];focus_moves?:number; focus_returns?:number;
  axe?:{version:string;passes:number;violations:{id:string;count:number}[]|null;incomplete:string[]|null};
}
export interface Interaction {
  clicks:number;touches:number;pens:number;focus_moves:number;focus_returns:number;backtracks:number;
  max_overshoot?:number;measured_legs:number;travel:number;excess:number;legs:number;distance:number;
  peak?:{node_id:string;distance:number;width:number;bits:number};
  path?:{node_id:string;segment:number;x:number;y:number;view_width:number;view_height:number}[];
}
export interface AuditRoute {scenario:string;path:string}
export type ColdLoads=AuditRoute & {
  performance:number;accessibility:number;best_practices:number;seo:number;lcp_ms?:number;duration_ms?:number;
  limits?:{category:"performance"|"best-practices"|"seo";severity:"warn"|"error";threshold:number}[];
};
export type Outcome={check:Check|"visual";mode:Mode;status:"passed"|"findings"|"review"|"not_evaluated";reason?:string};
export interface CheckReport {
  plan:CheckPlan;
  items?:Outcome[];
  steps?:Observation[];
  interaction?:Interaction;
  lighthouse?:ColdLoads;
  visual?:VisualResult;
}
export type Quality="pending"|"blocked"|"passed"|"findings"|"not_evaluated";
