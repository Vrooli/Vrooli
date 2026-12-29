import { request } from "./shops";

export type BuildTrack = {
  phase_index?: number;
  phase_total?: number;
  emulator_runs?: Record<string, string>;
  id: string;
  name: string;
  owner: string;
  state: string;
  steps: { id: string; state: string }[];
  message?: string;
  job_id?: string;
  findings?: Record<
    string,
    { errors: number; blockers: number; codes?: string[] }
  >;
  target?: string;
  reports?: {
    device: string;
    passed: boolean;
    run_id?: string;
    method?: "offline-launch" | "android-temporary";
  }[];
  artifacts?: { path: string; sha256: string; bytes: number }[];
};
export type BuildPlan = {
  scenario: string;
  version: string;
  platforms: string[];
  devices: Record<string, string[]>;
  gaps?: string[];
};
export type Build = BuildPlan & {
  id: string;
  commit: string;
  digest?: string;
  tracks: BuildTrack[];
  gaps: string[];
  started_at: string;
  finished_at?: string;
};
export function startBuild({
  scenario,
  version,
  platforms,
  devices,
}: BuildPlan) {
  return request<Build>("builds", { scenario, version, platforms, devices });
}
export function getBuild(id: string) {
  return request<Build>("builds/" + encodeURIComponent(id));
}
