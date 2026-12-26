import { useQuery } from "@tanstack/react-query";
import { temporaryAndroid, type Surface } from "@/api/surfaces";
import { get, getProgram, keys, send, type BrowserEnvironment, type ProgramSummary, type Review } from "./api";
import { environmentOf } from "./conditions";
import { presets, type CheckPlan, type Quality } from "./journeyChecks";
import { hasTransportKind } from "../api/topology";

export interface Revision { id: string; version: number }
export interface Release extends Revision {
  name: string;
  browser: Revision;
  device: Revision;
  device_first: boolean;
  settings: {validation?: CheckPlan; environment?: BrowserEnvironment};
  updated_at: number;
}

export interface ReleaseRequest {
  version: number;
  device_id: string;
  temporary: boolean;
  screenshots: boolean;
  browser_inputs: Record<string, string>;
  device_inputs: Record<string, string>;
  previous_id?: string;
}

export interface ReleaseReview {
  check: Release;
  approval: NonNullable<Review["approval"]>;
  scope: string;
  reconcile_previous: boolean;
  browser_steps: number;
  device_steps: number;
  device_seconds: number;
  warnings: string[] | null;
}

type Phase = "pending" | "running" | "passed" | "skipped" | "blocked" | "failed" | "not_evaluated";
export interface ReleaseRun {
  id: string;
  check: Release;
  status: "running" | "stopping" | "passed" | "findings" | "failed" | "cancelled" | "blocked" | "not_evaluated";
  reason?: string;
  quality?: Quality;
  started_at: number;
  expires_at: number;
  finished_at?: number;
  previous_id?: string;
  execution_id?: string;
  run_id?: string;
  device_id: string;
  temporary: boolean;
  browser_status: Phase;
  device_status: Phase;
  device_effort?: { taps: number; swipes: number; controls: number; assertions: number; displacement_px: number };
}

export const orderOf = (check: Release) => check.device_first ? ["device", "browser"] as const : ["browser", "device"] as const;
export function handoffLabel(first:Phase, second:Phase) {
  if (first==="skipped" || second==="skipped") return "releaseNoHandoff";
  if (first==="passed") return "releaseHandoff";
  if (first==="pending" || first==="running") return "releaseAwait";
  return second==="pending" ? "releaseNoHandoff" : "releaseHandoffUnknown";
}
export const releasePath = (id: string) => "/library?release=" + encodeURIComponent(id);
export const receiptPath = (id: string) => "/runs?releaseRun=" + encodeURIComponent(id);
export const revisionPath = (ref: Revision) => "/library?program=" + encodeURIComponent(ref.id) + "&revision=" + String(ref.version);
export const evidenceLink = (id?: string|null) => id ? "&paired=" + encodeURIComponent(id) : "";
export function pairPath(p: Pick<ProgramSummary,"kind"|"id"|"version">, prior?: ReleaseRun) {
  const destination=prior?releasePath(prior.check.id)+"&from="+encodeURIComponent(prior.id):releasePath("new");
  return destination+"&"+p.kind+"="+encodeURIComponent(p.id)+"&rev="+String(p.version);
}

export function newRelease(params: URLSearchParams): Release {
  // Immediately after saving a recording, the Library list may be one
  // revision behind. Let the exact, owner-scoped revision read decide.
  const selection = (kind: "browser" | "device") => {
    const id = params.get(kind);
    const version = Number(params.get("rev"));
    return id && /^[\w-]{1,128}$/.test(id) && Number.isSafeInteger(version) && version>0 ? {id,version} : {id:"",version:0};
  };
  return {id:"", version:0, name:"", updated_at:0, browser:selection("browser"), device:selection("device"),
    device_first:params.has("device"), settings:{validation:presets.interactionChecks}};
}

export function normalizeRelease(check: Release): Release {
  return {...check, settings:{...check.settings, environment:environmentOf(check.settings.environment)}};
}

export function sameInstructions(a: Release, b: Release) {
  return a.device_first===b.device_first &&
    a.browser.id===b.browser.id && a.browser.version===b.browser.version &&
    a.device.id===b.device.id && a.device.version===b.device.version &&
    JSON.stringify(normalizeRelease(a).settings)===JSON.stringify(normalizeRelease(b).settings);
}

// A repair is a proposal. Start with the exact original peer and order,
// leave the latest check untouched until the person chooses Save check.
export function repairDraft(current:Release,prior:Release|undefined,params:URLSearchParams):Release|undefined {
  if (!prior || prior.id!==current.id || params.has("browser")===params.has("device")) return;
  const kind=params.has("browser")?"browser":"device";
  const repaired=newRelease(params)[kind];
  if(!repaired.id)return;
  const {browser,device,device_first,settings}=normalizeRelease(prior);
  const draft={...current,browser,device,device_first,settings,[kind]:repaired};
  return sameInstructions(current,draft)?undefined:draft;
}

export const androidTarget = (s: Surface) =>
  s.device?.id === s.id && hasTransportKind(s.device, "adb") && s.device_class !== "tv" &&
  (temporaryAndroid(s) || (s.kind === "device" && s.device.kind === "physical" && !s.isolated));

export const useRevision = (ref: Revision) => useQuery({
  enabled: !!ref.id && ref.version > 0, retry: false, refetchOnWindowFocus: false,
  queryKey: ["workbench", "revision", ref.id, ref.version],
  queryFn: ({signal}) => getProgram(ref.id, ref.version, signal),
});

export const saveRelease = async (check: Release) => normalizeRelease(await send<Release>("releases", check, "PUT"));
export const reviewRelease = (id: string, req: ReleaseRequest) =>
  send<ReleaseReview>("releases/"+encodeURIComponent(id)+"/review",req);
export interface ReleaseConsent {phone_confirmed: boolean; reconciled: boolean}
export const runRelease = (id: string, req: ReleaseRequest, review: ReleaseReview, consent: ReleaseConsent) =>
  send<ReleaseRun>("releases/"+encodeURIComponent(id)+"/run",{...req, approval:review.approval,
    scope:review.scope, confirmed:true,...consent});
export const removeRelease = (ref: Revision) =>
  send("releases/"+encodeURIComponent(ref.id)+"?version="+String(ref.version),{}, "DELETE");
const runPath = (id:string) => "release-runs/"+encodeURIComponent(id);
export const forgetRelease = (id:string) => send(runPath(id),{}, "DELETE");
export const stopRelease = (id:string) => send<ReleaseRun>(runPath(id)+"/stop",{});

export const useReleaseRuns = () => useQuery({
  queryKey: keys.releases, retry:false,
  queryFn: async ({signal}) => (await get<{runs:ReleaseRun[]}>("release-runs",signal)).runs,
  refetchInterval:q => q.state.data?.some(r=>!r.finished_at) ? 2000 : false,
});

export const usePendingRelease = (id?:string) => useQuery({
  queryKey:[...keys.releases,"pending",id], enabled:!!id, retry:false,
  queryFn:async ({signal})=>{
    const {runs}=await get<{runs:ReleaseRun[]}>("release-runs?id="+encodeURIComponent(id??""),signal);
    return runs.find(run=>run.id===id)??null;
  },
  refetchInterval:q=>q.state.data?.finished_at ? false : 1200,
});

export const useReleaseRun = (id?:string) => useQuery({
  queryKey:[...keys.releases,id], enabled:!!id, retry:false,
  queryFn:({signal})=>get<ReleaseRun>(runPath(id??""),signal),
  refetchInterval:q=>q.state.data&&!q.state.data.finished_at ? 1200 : false,
});
