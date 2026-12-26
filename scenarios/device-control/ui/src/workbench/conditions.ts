import { fromJsonString, isMessage } from "@bufbuild/protobuf";
import { GestureType } from "@vrooli/proto-types/browser-automation-studio/v1/actions/action_pb";
import { isPhoneViewport } from "@/live/inputs";
import { BrowserNetworkMode as Mode, BrowserProfileSchema } from "@vrooli/proto-types/browser-automation-studio/v1/base/browser_profile_pb";
import type { WorkflowDefinitionV2 } from "@vrooli/proto-types/browser-automation-studio/v1/workflows/definition_pb";
import type { BrowserEnvironment } from "./api";
import { isSequence, nameOf } from "./model";

export const networks = [
  [Mode.ONLINE,"connectionDefault"], [Mode.SLOW_3G,"connection3g"], [Mode.HIGH_LATENCY,"connectionLag"],
  [Mode.OFFLINE,"connectionOff"], [Mode.INTERRUPT,"connectionInterrupt"],
] as const;
const conditions = new Set(["navigate","click","wait","assert","input","selectOption","keyboard","screenshot","scroll","hover"]);

// Keep only the visible settings when carrying a run into revision repair.
// A historical execution can contain sensitive fields outside this subset.
export function environmentOf(input:unknown): BrowserEnvironment | undefined {
  try {
    if (!input || typeof input!=="object" || !("simulation" in input) || !input.simulation) return;
    // History state contains optional keys whose values may be undefined.
    const p = isMessage(input,BrowserProfileSchema) ? input :
      fromJsonString(BrowserProfileSchema,JSON.stringify(input),{ignoreUnknownFields:true});
    const s=p.simulation, fp=p.fingerprint;
    if (fp?.locale) Intl.getCanonicalLocales(fp.locale);
    if (!s || !networks.some(([id]) => id === s.network)) return;
    return {
      fingerprint:fp && {
        viewportWidth:fp.viewportWidth,viewportHeight:fp.viewportHeight,locale:fp.locale,
        timezoneId:fp.timezoneId,colorScheme:fp.colorScheme,
      },
      motionPreference:p.motionPreference,
      simulation:{network:s.network, cpuSlowdown:s.cpuSlowdown || undefined,
        offlineNodeId:s.offlineNodeId || undefined,onlineNodeId:s.onlineNodeId || undefined},
    };
  } catch { return; }
}

export function interruptSteps(flow:WorkflowDefinitionV2) {
  if (!isSequence(flow) || flow.nodes.some(n=>n.executionSettings?.continueOnError ||
    ["conditional","loop"].includes(n.action?.params.case ?? ""))) return [];
  const open=flow.nodes.findIndex(n=>n.action?.params.case==="navigate");
  if (open<0) return [];
  return flow.nodes.flatMap((n,i)=> i>open && conditions.has(n.action?.params.case ?? "")
    ? [{id:n.id,order:i+1,title:n.action?.metadata?.label || nameOf(n.action?.params.case ?? "")}] : []);
}

export function needsPhone(flow: WorkflowDefinitionV2, value?: BrowserEnvironment) {
  const saved = flow.settings?.browserProfile?.fingerprint;
  const chosen = value?.fingerprint;
  const width = chosen?.viewportWidth ?? saved?.viewportWidth ?? flow.settings?.viewportWidth ?? 0;
  const height = chosen?.viewportHeight ?? saved?.viewportHeight ?? flow.settings?.viewportHeight ?? 0;
  return !isPhoneViewport({width, height}) && flow.nodes.some(n => {
    const p = n.action?.params;
    return p?.case === "gesture" && [GestureType.LONG_PRESS, GestureType.DOUBLE_TAP].includes(p.value.gestureType);
  });
}

export function validEnvironment(flow:WorkflowDefinitionV2,value?:BrowserEnvironment) {
  if (needsPhone(flow,value)) return false;
  if (!value) return true;
  if (!allowsSimulation(flow)) return false;
  const {network,offlineNodeId,onlineNodeId}=value.simulation;
  if (network!==Mode.INTERRUPT) return true;
  const choices=interruptSteps(flow);
  const off=choices.findIndex(c=>c.id===offlineNodeId);
  return off>=0 && choices.findIndex(c=>c.id===onlineNodeId)>off;
}

export function allowsSimulation(flow:WorkflowDefinitionV2) {
  const p=flow.settings?.browserProfile;
  return !p?.proxy && !p?.simulation && !Object.keys(p?.extraHeaders ?? {}).length && !flow.settings?.fakeMedia &&
    !flow.nodes.some(n=>["tabSwitch","subflow","networkMock"].includes(n.action?.params.case ?? ""));
}


// Attribute a failure to the requested window only if the disconnect boundary
// has a receipt. A failure to install the simulation has a separate diagnosis.
export function offlineAtFailure(
  s: BrowserEnvironment["simulation"] | undefined,
  ids: (string|undefined)[],
  index: number,
) {
  if (!s || index<0) return false;
  if (s.network===Mode.OFFLINE) return true;
  if (s.network!==Mode.INTERRUPT || !s.offlineNodeId || !s.onlineNodeId) return false;
  const off=ids.indexOf(s.offlineNodeId), on=ids.indexOf(s.onlineNodeId);
  return off>=0 && off<=index && (on<0 || index<on);
}
