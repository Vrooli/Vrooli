import { useEffect, useState } from "react";
import { Bot, Globe, ListChecks, MousePointer2, Smartphone } from "lucide-react";
import { useQuery } from "@tanstack/react-query";
import { get, send, type DeviceRun, type Review } from "./api";

export const jobIcons = { browser: Globe, action: MousePointer2, device: Smartphone, suite: ListChecks, goal: Bot };

export const jobKinds = { browser: "browserProgram", action: "singleAction", device: "deviceProgram", suite: "selectedSuite", goal: "agentGoal" } as const;
export type JobKind = keyof typeof jobKinds;
export function isJobKind(value: string | null): value is JobKind {
  return value !== null && Object.prototype.hasOwnProperty.call(jobKinds, value);
}
export const actions = { home: "goHome", back: "goBack", screenshot: "safeScreenshot" } as const;
export const goals = {
  return_home: "goHome", open_display_settings: "openDisplay", open_wifi_settings: "openWifi",
  open_accessibility_settings: "openAccessibility",
} as const;
export const priorities = { first_visit:"firstVisit", key_action:"coreTask", troubleshooting:"diagnoseIssues" } as const;
export type Priority = keyof typeof priorities;
export const cancellationMicros = 50_000;
export const reasons = {
  browser_failed:"scheduledBrowserFailed", browser_incomplete:"scheduledBrowserIncomplete", browser_unconfirmed:"scheduledBrowserUnknown",
  browser_unavailable:"scheduledBrowserUnavailable",
  planner_human:"plannerHuman", planner_revision:"plannerRevision", planner_offline:"plannerOffline",
  planner_isolated:"plannerIsolated", planner_unknown:"plannerUnknown", planner_failed:"plannerFailed",
  planner_budget:"plannerBudget", planner_accounting:"plannerAccounting", planner_result:"plannerResult",
  planner_abstained:"plannerAbstained",
  source_changed: "jobSourceChanged", busy: "jobBusy", offline: "jobOffline", unsupported: "jobUnsupported",
  workflow_health: "jobValidationOffline", timeout: "jobTimeout", goal_unverified: "goalUnverified", dispatch: "dispatchFailure",
  wrong_device:"wrongDevice", capture_unverified:"unverifiedCapture", owner_mismatch: "wrongReceipt", suite_failed: "suiteFailed", interrupted: "jobInterrupted", missed: "jobMissed",
  approval_ended:"monitorEnded", paused: "jobPaused", declined: "jobDeclined",
} as const;

export interface JobSpec {
  kind: JobKind;
  name: string;
  action?: keyof typeof actions;
  goal?: keyof typeof goals;
  expected?: string;
  asset_id?: string;
  source?: "program" | "project";
  version?: number;
  device_id?: string;
  digest?: string;
  expression: string;
  timezone: string;
  limit: number;
  seconds: number;
  steps: number;
  failure: "pause" | "continue";
  missed: "pause" | "skip";
  approval: "each" | "local_observer";
  approval_days?: number;
  monitor_grant?: {target:string; approved_at:number; expires_at:number; fingerprint:string};
  priority?: Priority;
  spend_micros: 0 | typeof cancellationMicros;
}
export interface Job {
  id: string;
  revision: number;
  spec: JobSpec;
  active: boolean;
  remaining: number;
  next_at: number;
  upcoming?: number[];
  latest?: Pick<JobRun, "id"|"due_at"|"status">;
}
export interface JobRun {
  id: string;
  job_id: string;
  revision: number;
  spec: JobSpec;
  status: "pending" | "running" | "passed" | "failed" | "skipped" | "unconfirmed";
  due_at: number;
  expires_at: number;
  started_at?: number;
  finished_at?: number;
  result: {
    execution_id?: string;
    reason?: keyof typeof reasons;
    summary?: DeviceRun["summary"];
    planner?: {digest:string; execution_id?:string; reason?: "entry"|"task"|"status"|"insufficient"; charge_micros?:number};
    attempts?: number;
    verified?: boolean;
    cases?: string[];
    routes?: string[];
    target?: string;
  };
}
export interface PriorityPreview {
  digest?:string;
  reason?:keyof typeof reasons;
  routes:string[];
  target:string;
}
interface Check {
  target?:string;
  routes?:string[];
  priority?:PriorityPreview;
  approval?: Review["approval"];
  cases?: string[];
  steps?: string[];
  reason?: keyof typeof reasons;
}
export interface ArchivedSchedule {
  id:string; workflow_id:string; name:string; expression:string; timezone:string;
}

export function scheduleBrowser(id:string, version:number, project=false) {
  return "/schedules?new=1&type=browser&source="+ (project?"project":"program") + "&asset="+encodeURIComponent(id)+"&version="+String(version);
}

export const jobKeys = ["workbench", "reviews"];
export const useJobs = (enabled = true) => useQuery({
  queryKey: [...jobKeys,"jobs"], enabled, retry: false,
  queryFn: ({signal}) => get<{jobs: Job[]; archived?:ArchivedSchedule[]; available: boolean; can_monitor:boolean}>("jobs", signal),
  refetchInterval: q => q.state.data?.jobs.some(item => item.active) ? 60_000 : false,
});
export const useJobRuns = (enabled = true) => useQuery({
  queryKey: [...jobKeys,"history"], enabled, retry: false,
  queryFn: async ({signal}) => (await get<{runs: JobRun[]}>("job-runs", signal)).runs,
  refetchInterval: q => q.state.data?.some(item => item.status === "running") ? 3000 : 60_000,
});
const occurrence = (id: string) => "job-runs/" + encodeURIComponent(id);
export const saveJob = (spec: JobSpec, existing?: Job) => send<Job>("jobs", {id:existing?.id, revision:existing?.revision, spec}, "PUT");
interface MonitorPreview {
  approval: NonNullable<Review["approval"]>;
  target: string;
  cases?: string[];
  steps?: string[];
  routes: string[];
  next_at:number;
  expires_at:number;
}
export const reviewMonitor = (job: Job) => send<MonitorPreview>("jobs/" + encodeURIComponent(job.id) + "/monitor-review", {revision: job.revision});
export const toggleJob = (job: Job, approval?:Review["approval"]) => send<Job>("jobs/" + encodeURIComponent(job.id) + "/active",
  {revision:job.revision, active:!job.active, confirmed: !job.active, approval}, "PUT");
export const requestReview = (job: Job) => send<JobRun>("jobs/" + encodeURIComponent(job.id) + "/request", {revision:job.revision});
export const reportJob = (id: string, signal?: AbortSignal) => get<JobRun>(occurrence(id),signal);
export const reviewJob = (id: string) => send<Check>(occurrence(id) + "/review", {});
export interface PriorityConsent {
  method:"recommend"|"all";
  digest?:string;
  cancel_at_micros: typeof cancellationMicros | 0;
}
export const decideJob = (id: string, approval?: Review["approval"], skill_available = false, priority?:PriorityConsent) =>
  send<JobRun>(occurrence(id) + "/decide", approval ? {decision:"approve",approval,skill_available,priority} : {decision:"decline"});

export function useExpiry(until?: number) {
  const [expired, setExpired] = useState<number>();
  useEffect(() => {
    if (!until) return;
    const timer = window.setTimeout(() => setExpired(until), Math.max(0, until - Date.now()));
    return () => window.clearTimeout(timer);
  }, [until]);
  return !!until && expired === until;
}
