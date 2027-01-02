import type { Release } from "./releases";
import { ExecutionStatus } from "@vrooli/proto-types/browser-automation-studio/v1/base/shared_pb";
import type { Execution } from "@vrooli/proto-types/browser-automation-studio/v1/execution/execution_pb";
import type { AuditRoute, ApprovedChecks, CheckReport, Quality } from "./journeyChecks";
import type { BrowserProfile, BrowserSimulation, FingerprintSettings } from "@vrooli/proto-types/browser-automation-studio/v1/base/browser_profile_pb";
import { fromJson, toJson, type JsonValue } from "@bufbuild/protobuf";
import { createClient } from "@connectrpc/connect";
import { useQuery } from "@tanstack/react-query";
import { WorkflowsService, ExecutionsService, type WorkflowSummary } from "@vrooli/proto-types/browser-automation-studio/v1/api/service_pb";
import { ProjectsService } from "@vrooli/proto-types/browser-automation-studio/v1/projects/project_pb";
import { WorkflowDefinitionV2Schema, type WorkflowDefinitionV2 } from "@vrooli/proto-types/browser-automation-studio/v1/workflows/definition_pb";
import { request, transport } from "@/api/client";

export const workflows = createClient(WorkflowsService, transport);
export const executions = createClient(ExecutionsService, transport);
export const projects = createClient(ProjectsService, transport);

export interface DeviceStep {
  id: string;
  kind: string;
  target: string;
  timeout_ms: number;
  arguments: Record<string, unknown>;
  required_capabilities?: string[];
  retry_budget?: number;
  idempotency_key?: string;
}
export interface DeviceFlow {
  steps: DeviceStep[];
  transport?: string;
  max_duration_ms?: number;
  require_unlocked?: boolean;
}
export interface ProgramSummary {
  id: string;
  version: number;
  name: string;
  kind: "device" | "browser";
  step_count: number;
  updated_at: number;
  device_id: string;
  recording_id: string;
}
export type DeviceProgram = ProgramSummary & { kind: "device"; definition: DeviceFlow };
export type BrowserProgram = ProgramSummary & { kind: "browser"; definition: WorkflowDefinitionV2 };
export type Program = DeviceProgram | BrowserProgram;
type WireProgram = DeviceProgram | (ProgramSummary & { kind: "browser"; definition: JsonValue });
export interface Bookmark { ref: string; folder: string; starred: boolean }
export interface Suite {
  id: string;
  version: number;
  name: string;
  scenario: string;
  case_ids: string[];
  updated_at: number;
}
interface OriginRef { execution_id: string; program_id: string; version: number }
export interface GuestCheck { program_id:string; version:number; device_id:string }
export interface Origin extends OriginRef {
  quality?:Quality; checks?:CheckReport;
  name: string; latest_version: number; labels?:Record<string,string>;
  after?: GuestCheck & {status:string; run_id?:string};
}
interface Library { releases?: Release[]; programs: ProgramSummary[]; bookmarks: Bookmark[]; suites: Suite[] }
export interface Asset {
  id: string;
  scenario: string;
  name: string;
  path: string;
  kind: "case" | "flow" | "action" | "registry_only";
  step_count: number;
  execution_mode?: string;
  eligible: boolean;
  invalid?: boolean;
  requirements?: string[];
}
interface Catalog { assets: Asset[]; unavailable: string[]; indexed_at: number }
interface Source {
  definition: JsonValue;
  asset: Asset;
  digest: string;
  description: string;
  project_root?: string;
}
export interface DeviceRun {
  id: string;
  program_id: string;
  version: number;
  name: string;
  device_id: string;
  execution_id?: string;
  status: string;
  started_at: number;
  finished_at?: number;
  summary?: {
    steps: { id: string; kind?: string; status: string; failure_class?: string; failure_code?: string; attempts?: number; evidence_ids?: string[] }[];
    evidence: { id: string; kind: string; redacted: boolean }[];
    failure?: string;
  };
}
export interface BrowserEnvironment {
  fingerprint?: Pick<FingerprintSettings, "viewportWidth"|"viewportHeight"|"locale"|"timezoneId"|"colorScheme">;
  motionPreference?: BrowserProfile["motionPreference"];
  simulation: Pick<BrowserSimulation,"network"> & Partial<Pick<BrowserSimulation,"cpuSlowdown"|"offlineNodeId"|"onlineNodeId">>;
}

export interface Launch {
  device_id: string; version: number; inputs: Record<string, string>;
  browser?: {profile:string; validation?:ApprovedChecks; environment?:BrowserEnvironment; after?:GuestCheck; collectScreenshots?:boolean; collectConsoleLogs?:boolean;
    collectNetworkEvents?:boolean; collectExtractedData?:boolean};
}
export interface Review {
  audit_route?:AuditRoute;
  after_steps?:DeviceStep[];
  report: { runnable: boolean; gaps: string[] | null; warnings: string[] | null };
  approval?: { id: string; signature: string; expires_at: number };
}

const root = "/api/v1/workbench/";
const key = encodeURIComponent;
export const get = <T>(path: string, signal?: AbortSignal) => request<T>(root + path, { signal });
export const send = <T>(path: string, data: unknown, method = "POST") =>
  request<T>(root + path, { method, body: JSON.stringify(data) });
const unpack = (p: WireProgram): Program =>
  p.kind === "browser" ? { ...p, definition: fromJson(WorkflowDefinitionV2Schema, p.definition) } : p;

export async function getProgram(id: string, version?: number, signal?: AbortSignal) {
  const response = await get<{ program: WireProgram; history: ProgramSummary[] }>(
    "programs/" + key(id) + (version ? "?version=" + String(version) : ""), signal,
  );
  return { ...response, program: unpack(response.program) };
}
export async function saveProgram(p: Program) {
  const definition = p.kind === "browser" ? toJson(WorkflowDefinitionV2Schema, p.definition) : p.definition;
  return unpack(await send<WireProgram>("programs", { ...p, definition }));
}
export const saveSuite = (item: Suite) => send<Suite>("suites", item, "PUT");
export const prepareHandoff = (item: Suite) => send<{ command: string; case_paths: string[] }>(
  "suites/" + key(item.id) + "/handoff", { version: item.version });
export const runBrowser = (id: string, launch: Launch, approval: NonNullable<Review["approval"]>) =>
  send<OriginRef>("programs/" + key(id) + "/run", { ...launch, approval, confirmed:true });
export const setBookmark = (value: Bookmark) => send<Bookmark>("bookmark", value, "PUT");
export const getSource = (id: string, signal?: AbortSignal) => get<Source>("catalog/" + key(id), signal);
export const getCatalog = (refresh: boolean, signal?: AbortSignal) => get<Catalog>("catalog" + (refresh ? "?refresh=1" : ""), signal);
export const reviewProgram = (id: string, launch: Launch) => send<Review>("programs/" + key(id) + "/review", launch);
export const runDevice = (id: string, launch: Launch, approval: NonNullable<Review["approval"]>) =>
  send<DeviceRun>("programs/" + key(id) + "/run", { ...launch, approval, confirmed: true });
export const getReport = (id: string, signal?: AbortSignal) => get<DeviceRun>("runs/" + key(id), signal);

export const keys = {
  library: ["workbench", "library"],
  workflows: ["workbench", "workflows"],
  catalog: ["workbench", "catalog"],
  runs: ["workbench", "runs"],
  executions: ["workbench", "executions"],
  origins: ["workbench", "origins"],
  releases: ["workbench", "releases"],
};
export const useOrigins = (executionId?:string) => useQuery<Origin[], Error, Map<string,Origin>>({
  queryKey: executionId ? [...keys.origins,executionId] : keys.origins, retry: false,
  refetchInterval: q => q.state.data?.some(row => row.quality === "pending" || row.after?.status === "pending") ? 2000 : false,
  queryFn: async ({ signal }) => (await get<{ origins: Origin[] }>(executionId ? "origins?execution_id="+key(executionId) : "origins", signal)).origins,
  select: rows => new Map(rows.map(row => [row.execution_id, row])),
});
export const useLibrary = (enabled = true) => useQuery({
  enabled,
  queryKey: keys.library, queryFn: ({ signal }) => get<Library>("programs", signal), retry: false,
});
export const useCatalog = () => useQuery({
  queryKey: keys.catalog, queryFn: ({ signal }) => getCatalog(false, signal), staleTime: 60_000, retry: false,
});

// These owners return the page length as total. Load every page before
// applying a cross-folder search. A repeated page cannot silently loop.
export async function collectPages<T>(
  page: (offset: number, limit: number) => Promise<readonly T[]>, identify: (item: T) => string,
) {
  const out = new Map<string, T>();
  const limit = 100;
  for (let offset = 0; ; offset += limit) {
    const items = await page(offset, limit);
    const before = out.size;
    for (const item of items) out.set(identify(item), item);
    if (items.length < limit) return [...out.values()];
    if (out.size === before) throw new Error("The service repeated the same page. Refresh the list.");
  }
}
export const executionActive = (e?: Execution) => e?.status === ExecutionStatus.RUNNING || e?.status === ExecutionStatus.PENDING;
export const useExecutionHistory = () => useQuery({
  queryKey: keys.executions, retry: false,
  queryFn: ({ signal }) => collectPages(async (offset, limit) =>
    (await executions.listExecutions({offset, limit}, {signal})).executions, (e: Execution) => e.executionId),
  refetchInterval: q => q.state.data?.some(executionActive) ? 3000 : false,
});
export const useTimeline = (id: string, status?: ExecutionStatus) => useQuery({
  queryKey: ["workbench", "timeline", id, status], enabled: !!id && status !== undefined, retry: false,
  queryFn: ({ signal }) => executions.getExecutionTimeline({ executionId: id }, {signal}),
  refetchInterval: q => q.state.data?.completedAt ? false :
    status===ExecutionStatus.RUNNING || status===ExecutionStatus.PENDING ? 3000 : false,
});
export const useWorkflows = (enabled = true) => useQuery({
  enabled,
  queryKey: keys.workflows, retry: false, staleTime: 30_000,
  select: (rows: WorkflowSummary[]) => rows.filter(w => w.projectId && w.flowDefinition),
  queryFn: ({ signal }) => collectPages(async (offset, limit) =>
    (await workflows.listWorkflows({ limit, offset }, { signal })).workflows, (w: WorkflowSummary) => w.id),
});
export const useDeviceRuns = () => useQuery({
  queryKey: keys.runs, retry: false,
  queryFn: async ({ signal }) => (await get<{runs: DeviceRun[]}>("runs", signal)).runs,
  refetchInterval: q => q.state.data?.some(r => r.status === "running") ? 3_000 : false,
});
