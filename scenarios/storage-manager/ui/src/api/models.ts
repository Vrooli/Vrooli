import { getJson } from "./client";

export type ModelPolicy = "automatic" | "approval_required" | "alarm_only" | "protected" | "uncovered" | "unknown";

export type ModelPolicyVerdict = {
  owner: string;
  model: string;
  policy: ModelPolicy;
  policy_reason?: string;
};

export type ModelRoot = {
  id: string;
  owner: string;
  entry: string;
  kind: "declared" | "known_path" | "owner_reported";
  path?: string;
  canonical_path?: string;
  status: "measured" | "absent" | "partial" | "unknown";
  allocated_bytes?: number;
  budget_bytes?: number;
  policy: ModelPolicy;
  policy_reason?: string;
  shared_with?: string[];
  evidence?: string;
};

export type ModelStorageFinding = {
  code: string;
  severity: string;
  root_id: string;
  owner: string;
  path?: string;
  allocated_bytes?: number;
  message: string;
};

export type RuntimeModel = {
  resource: string;
  name: string;
  digest: string;
  bytes: number;
  unique_bytes: number;
  last_activity: string;
  idle_eligible_after?: string;
  eligible: boolean;
  held?: string;
  reacquire: string[] | null;
  reacquire_exact: boolean;
  selected_for?: string;
};

export type RuntimeModelStore = {
  resource: string;
  model_root?: string;
  store_bytes: number;
  budget_bytes: number;
  over_budget_bytes: number;
  filesystem: string;
  usage_tracked: boolean;
  error?: string;
};

export type RuntimeFilesystem = {
  id: string;
  path: string;
  free_bytes: number;
  total_bytes: number;
  free_percent: number;
  projected_free_percent: number;
  band: "ok" | "notify" | "evict";
  pressure_idle_window_seconds?: number;
  shortfall?: string;
};

type RuntimeDecision = {
  observed_at: string;
  band: "ok" | "notify" | "evict";
  filesystems: RuntimeFilesystem[] | null;
  stores: RuntimeModelStore[] | null;
  candidates: RuntimeModel[] | null;
  selected: RuntimeModel[] | null;
  selected_bytes: number;
};

export type RuntimePolicy = {
  check_interval_seconds: number;
  idle_window_seconds: number;
  pressure_idle_window_seconds?: number;
  pressure_idle_minimum_seconds?: number;
  pressure_idle_minimum_at_free_percent?: number;
  budget_eviction?: boolean;
  notify_below_free_percent: number;
  evict_below_free_percent: number;
  evict_until_free_percent: number;
  registry_tag_refetch_penalty: number;
};

export type ImageModel = {
  model_id: string;
  bytes?: string;
  bytes_basis?: string;
  last_use?: string;
  last_use_basis?: string;
  protected?: string[];
  selected?: boolean;
  selection_reason?: string;
};

export type ImageStorageReport = {
  observed_at?: string;
  mode?: string;
  free_bytes?: string;
  headroom_bytes?: string;
  selected_bytes?: string;
  projected_headroom_bytes?: string;
  shortfall_bytes?: string;
  installed_bytes?: string;
  staging_bytes?: string;
  abandoned_staging_bytes?: string;
  policy?: { floor_bytes: string; reserve_bytes: string; ample_bytes: string; auto_offload: boolean } | null;
  candidates?: ImageModel[];
};

export type ModelReceipt = {
  id?: string;
  owner: string;
  model: string;
  at: string;
  outcome: string;
  bytes: number;
  bytes_basis: string;
  digest?: string;
  reason?: string;
  error?: string;
  reacquire?: string[];
  reacquire_exact?: boolean;
};

type Observation = {
  status: "observed" | "partial" | "unknown";
  evidence?: string;
};

export type ModelRootComparison = {
  root_id: string;
  previous_allocated_bytes?: number;
  allocated_delta_bytes?: number;
  evidence?: string;
};

export type ModelStorageInventory = {
  observed_at: string;
  coverage: {
    status: "complete" | "partial";
    scope: string;
    entries_scanned: number;
    max_entries: number;
    excluded: string[] | null;
    evidence?: string[];
  };
  allocated_bytes?: number;
  roots: ModelRoot[] | null;
  findings: ModelStorageFinding[] | null;
  comparison?: {
    status: "observed" | "unknown";
    prior_observed_at?: string;
    evidence?: string;
    roots: ModelRootComparison[] | null;
  };
  runtime: Observation & {
    approval?: "operator" | "automatic" | "report_only";
    policy?: RuntimePolicy;
    decision?: RuntimeDecision;
    model_verdicts?: ModelPolicyVerdict[];
  };
  image_tools: Observation & { report?: ImageStorageReport; model_verdicts?: ModelPolicyVerdict[] };
  receipts: ModelReceipt[] | null;
  receipt_sources: (Observation & { owner: string })[] | null;
};

export function fetchModelStorage({ signal }: { signal: AbortSignal }) {
  return getJson<ModelStorageInventory>("/api/v1/storage/models", signal);
}
