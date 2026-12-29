import type {
  CandidateIntentCreateResponse,
  CandidateIntentInput,
  CandidateIntentRecordResponse,
  CandidatePreparationContext,
  CandidateQualificationReceipt,
  CloudCandidateListResponse,
  CloudCandidateRelease,
  LPBSReleaseConfig,
  Release,
  ReleaseDossier,
  ReleaseListResponse,
  ReleaseOperation,
  StartReleaseResponse,
} from "../api/releaseContracts";
export type * from "../api/releaseContracts";
import { buildApiUrl } from "@vrooli/api-base";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { scenarioApiBase } from "../api/transport";
import {
  createProfile as createProfilesConnect,
  getProfile as getProfileConnect,
  listProfiles as listProfilesConnect,
  updateProfile as updateProfileConnect,
  type DeploymentProfile,
} from "../api/profiles";
import { operatorApi, type StartReleaseRequest } from "../api/operator";
export type { StartReleaseRequest } from "../api/operator";

export type { DeploymentProfile } from "../api/profiles";

let API_BASE_URL: string | null = null;

const getApiBaseUrl = () => {
  if (API_BASE_URL === null) {
    API_BASE_URL = scenarioApiBase;
  }
  return API_BASE_URL;
};

// ============================================================================
// Shared Fetch Helper
// ============================================================================

interface FetchOptions {
  method?: "GET" | "POST" | "PUT" | "DELETE";
  body?: unknown;
  errorPrefix?: string;
  timeoutMs?: number;
  signal?: AbortSignal;
}

interface ApiErrorResponse {
  error?: string;
}

function isApiErrorResponse(value: unknown): value is ApiErrorResponse {
  return Boolean(value && typeof value === "object");
}

async function apiFetch<T>(path: string, options: FetchOptions = {}): Promise<T> {
  const { method = "GET", body, errorPrefix = "Request failed" } = options;

  const fetchOptions: RequestInit = {
    method,
    headers: { "Content-Type": "application/json" },
    cache: "no-store",
    signal:options.signal || AbortSignal.timeout(options.timeoutMs ?? (method === "GET" ? 20000 : 60000)),
  };

  if (body !== undefined) {
    fetchOptions.body = JSON.stringify(body);
  }

  const res = await fetch(buildApiUrl(path, { baseUrl: getApiBaseUrl() }), fetchOptions);

  if (!res.ok) {
    const errorPayload: unknown = await res.json().catch(() => ({ error: "Unknown error" }));
    const message = isApiErrorResponse(errorPayload) ? errorPayload.error : undefined;
    if (res.status === 401 || res.status === 403) throw new Error("Sign in to the workspace with permission for this action, then refresh.");
    if (res.status === 502 || res.status === 503) throw new Error("The owner service is unavailable. Check its connection, then refresh the saved status.");
    throw new Error(message || `${errorPrefix}: ${res.status}`);
  }

  return (await res.json()) as T;
}

// ============================================================================
// Types
// ============================================================================

export interface HealthResponse {
  status: string;
  service: string;
  version: string;
  readiness: boolean;
  timestamp: string;
  dependencies: {
    database: string;
  };
}

// ============================================================================
// Approval Types
// ============================================================================

export interface DeploymentApproval {
  id: string;
  profile_id: string;
  git_commit_hash: string;
  platform: string;
  status: "pending" | "approved" | "rejected" | "stale";
  approved_by?: string;
  approved_at?: string;
  notes?: string;
  validation_id?: string;
  created_at: string;
  updated_at: string;
}

export interface ApprovalDecisionRequest {
  decision: "approved" | "rejected";
  reviewer: string;
  notes?: string;
}

export interface CreateApprovalRequest {
  git_commit_hash: string;
  platform: string;
  validation_id?: string;
}

export interface ReleaseGateStatus {
  profile_id: string;
  git_commit_hash: string;
  ready: boolean;
  platforms: PlatformGateStatus[];
  reason?: string;
  targets?: {
    target: Pick<EvidenceTarget, "ramp" | "platform" | "os">;
    evidence_run_id?: string;
    evidence_disposition: string;
    approval_status: string;
  }[];
}

export interface EvidenceRef {
  producer: string;
  artifact_id: string;
  kind: string;
  checksum: string;
  size_bytes: number;
  created_at?: string;
}

export interface EvidenceTarget {
  ramp: string;
  platform: string;
  os: string;
  device_kind: string;
  bridge_node_id?: string;
  bridge_job_id?: string;
}

export interface TargetVerdict {
  target?: EvidenceTarget;
  disposition: string;
  refs: EvidenceRef[];
  run_id: string;
  detail: string;
}

export interface EvidenceReview {
  profile_id: string;
  git_commit_hash: string;
  verdicts: TargetVerdict[];
  ready: boolean;
  reason: string;
}

export interface PlatformGateStatus {
  platform: string;
  required: boolean;
  status: "pending" | "approved" | "rejected" | "stale" | "missing";
}

export interface RequiredPlatformsResponse {
  profile_id: string;
  platforms: string[];
}

// ============================================================================
// API Client
// ============================================================================

export function fetchHealth(): Promise<HealthResponse> {
  return apiFetch("/health", { errorPrefix: "API health check failed" });
}

export function listProfiles(): Promise<DeploymentProfile[]> {
  return listProfilesConnect();
}

export function createProfile(request: {
  name: string;
  scenario: string;
  tiers: number[];
  swaps?: Record<string, unknown>;
  secrets?: Record<string, unknown>;
  settings?: Record<string, unknown>;
}): Promise<{ id: string; version: number }> {
  return createProfilesConnect(request);
}

export function getProfile(id: string): Promise<DeploymentProfile> {
  return getProfileConnect(id);
}

export function updateProfile(id: string, updates: Partial<DeploymentProfile>): Promise<DeploymentProfile> {
  return updateProfileConnect(id, updates);
}

// ============================================================================
// Migration Task API Client
// ============================================================================
//
// When a dependency swap is approved the source-code migration must be done by a
// developer. deployment-manager files it as a swarm-manager backlog `fix` item
// and surfaces the item's live status + queue position back here.

export interface MigrationTaskRequest {
  scenario: string;
  from_dependency: string;
  to_dependency: string;
  profile_id?: string;
  title?: string;
  notes?: string;
}

// MigrationTaskFeedback mirrors the swarm-manager backlog feedback contract.
export interface MigrationTaskFeedback {
  item_id: string;
  kind: string;
  name: string;
  deep_link: string;
  status: string;
  queue_position?: number;
  priority: number;
  deduped: boolean;
}

export function reportMigrationTask(req: MigrationTaskRequest): Promise<MigrationTaskFeedback> {
  return operatorApi.migrationReport(req) as Promise<MigrationTaskFeedback>;
}

export function getMigrationTaskStatus(name: string, kind = "fix"): Promise<MigrationTaskFeedback> {
  return operatorApi.migrationStatus(name, kind) as Promise<MigrationTaskFeedback>;
}

// ============================================================================
// Approval API Client
// ============================================================================

export function listApprovals(profileId: string, commit?: string): Promise<DeploymentApproval[]> {
  return operatorApi.approvals(profileId, commit) as Promise<DeploymentApproval[]>;
}

export function getApproval(id: string): Promise<DeploymentApproval> {
  return operatorApi.approval(id) as Promise<DeploymentApproval>;
}

export function createApproval(profileId: string, req: CreateApprovalRequest): Promise<DeploymentApproval> {
  return operatorApi.createApproval(profileId, req) as Promise<DeploymentApproval>;
}

export function decideApproval(id: string, req: ApprovalDecisionRequest): Promise<DeploymentApproval> {
  return operatorApi.decideApproval(id, req) as Promise<DeploymentApproval>;
}

export function checkReleaseGate(profileId: string, commit: string): Promise<ReleaseGateStatus> {
  return operatorApi.releaseGate(profileId, commit) as Promise<ReleaseGateStatus>;
}

export function getEvidenceReview(profileId: string, commit: string): Promise<EvidenceReview> {
  return operatorApi.evidenceReview(profileId, commit).then((review) => ({
    profile_id: review.profileId,
    git_commit_hash: review.gitCommitHash,
    verdicts: review.verdicts.map((verdict) => ({
      target: verdict.target ? {
        ramp: verdict.target.ramp,
        platform: verdict.target.platform,
        os: verdict.target.os,
        device_kind: String(verdict.target.deviceKind),
        bridge_node_id: verdict.target.bridgeNodeId,
        bridge_job_id: verdict.target.bridgeJobId,
      } : undefined,
      disposition: String(verdict.disposition),
      refs: verdict.refs.map((ref) => ({ producer: ref.producer, artifact_id: ref.artifactId, kind: ref.kind, checksum: ref.checksum, size_bytes: Number(ref.sizeBytes) })),
      run_id: verdict.runId,
      detail: verdict.detail,
    })),
    ready: review.ready,
    reason: review.reason,
  }));
}

export function setRequiredPlatforms(profileId: string, platforms: string[]): Promise<RequiredPlatformsResponse> {
  return operatorApi.setRequiredPlatforms(profileId, platforms) as Promise<RequiredPlatformsResponse>;
}

export function getRequiredPlatforms(profileId: string): Promise<RequiredPlatformsResponse> {
  return operatorApi.requiredPlatforms(profileId) as Promise<RequiredPlatformsResponse>;
}

// ============================================================================
// LPBS Release Config + Releases API Client
// ============================================================================

export function getProfileLPBSConfig(profileId: string): Promise<LPBSReleaseConfig> {
  return operatorApi.lpbsConfig(profileId) as Promise<LPBSReleaseConfig>;
}

export function saveProfileLPBSConfig(profileId: string, cfg: Partial<LPBSReleaseConfig>): Promise<LPBSReleaseConfig> {
  return operatorApi.saveLpbsConfig(profileId, cfg) as Promise<LPBSReleaseConfig>;
}

export function listProfileReleases(profileId: string, limit = 10): Promise<ReleaseListResponse> {
  return operatorApi.releases(profileId, limit) as Promise<ReleaseListResponse>;
}

export function getRelease(releaseId: string): Promise<Release | null> {
  return operatorApi.release(releaseId) as Promise<Release | null>;
}

export function listCloudCandidateReleases(sourceCommit: string): Promise<CloudCandidateListResponse> {
  const query = new URLSearchParams({ source_commit: sourceCommit });
  return apiFetch<CloudCandidateListResponse>(`/api/v1/cloud/candidates?${query.toString()}`);
}

export async function buildCloudCandidateRelease(sourceCommit: string, scenarioId: string, goos: string, goarch: string): Promise<CloudCandidateRelease> {
  const response = await apiFetch<{ candidate?: CloudCandidateRelease }>("/api/v1/cloud/candidates/build", {
    method: "POST",
    timeoutMs: 600000,
    body: { source_commit: sourceCommit, scenario_id: scenarioId, goos, goarch },
  });
  if (!response.candidate) throw new Error("Deployment Manager did not return the S2C candidate release");
  return response.candidate;
}

export function getCandidatePreparationContext(profileId: string): Promise<CandidatePreparationContext> {
  return operatorApi.candidatePreparationContext(profileId).then((value) => {
    if (!value) throw new Error("The candidate preparation context is missing.");
    return {
      profile_id: value.profileId,
      scenario: value.scenario,
      profile_version: value.profileVersion,
      profile_revision: value.profileRevision,
      policy_version: value.policyVersion,
      policy_digest: value.policyDigest,
      linux_signer_ref: value.linuxSignerRef,
      signer_ref: value.signerRef,
      target: value.target && {
        id: value.target.id, platform: value.target.platform, os: value.target.os,
        architecture: value.target.architecture, format: value.target.format,
      },
      installation_scopes: value.installationScopes,
    };
  });
}

export function reserveCandidateIntent(intent: CandidateIntentInput): Promise<CandidateIntentRecordResponse> {
  return operatorApi.reserveCandidateIntent(intent) as Promise<CandidateIntentRecordResponse>;
}

export function createCandidateIntent(intent: CandidateIntentInput): Promise<CandidateIntentCreateResponse> {
  return operatorApi.createCandidateIntent(intent) as Promise<CandidateIntentCreateResponse>;
}

export function getCandidateIntent(candidateIntentId: string): Promise<CandidateIntentRecordResponse> {
  return operatorApi.getCandidateIntent(candidateIntentId) as Promise<CandidateIntentRecordResponse>;
}

export function startCandidateQualification(candidateId: string, candidateIntentId: string): Promise<{ candidate_id: string; candidate_intent_id: string; receipt?: CandidateQualificationReceipt }> {
  return operatorApi.startCandidateQualification(candidateId, candidateIntentId) as Promise<{ candidate_id: string; candidate_intent_id: string; receipt?: CandidateQualificationReceipt }>;
}

export function getCandidateQualification(receiptId: string): Promise<{ receipt?: CandidateQualificationReceipt }> {
  return operatorApi.getCandidateQualification(receiptId) as Promise<{ receipt?: CandidateQualificationReceipt }>;
}

export type CloudDeploymentOption = {
  retired_by_operation_id?: string;
  deployment_id: string;
  scenario_id: string;
  environment: string;
  target_id: string;
  name?: string;
  status: string;
  domain?: string;
  last_deployed_at?: string;
};

export type CloudDeploymentListResponse = {
  staging_order_id?: string;
  staging_order_retired?: boolean;
  scenario_id: string;
  deployments: CloudDeploymentOption[];
};

export function listCloudDeployments(scenarioID: string): Promise<CloudDeploymentListResponse> {
  const query = new URLSearchParams({ scenario_id: scenarioID });
  return apiFetch<CloudDeploymentListResponse>(`/api/v1/cloud/deployments?${query.toString()}`);
}

export function getReleaseDossier(releaseId: string): Promise<ReleaseDossier> {
  return operatorApi.releaseDossier(releaseId) as Promise<ReleaseDossier>;
}

export function getReleaseOperation(operationId: string): Promise<ReleaseOperation> {
  // The owner read model also contains the recovery handoff and decoded
  // verification evidence required when a deployment needs intervention.
  return apiFetch<ReleaseOperation>(`/api/v1/release-operations/${encodeURIComponent(operationId)}`);
}

export function checkStagingOrder(operationId: string): Promise<ReleaseOperation> {
  return apiFetch(`/api/v1/release-operations/${encodeURIComponent(operationId)}/check-staging-order`, {
    method: "POST",
    timeoutMs: 65000,
  });
}

export function resumeCloudOperation(operationId:string):Promise<ReleaseOperation>{
  return apiFetch(`/api/v1/release-operations/${encodeURIComponent(operationId)}/resume-cloud`,{method:"POST"});
}

export function requestCloudTeardown(
  operationId: string,
  intent?: "cancel-reservation" | "check" | "retry" | "import-retirement",
): Promise<ReleaseOperation> {
  const action = intent ? "?intent=" + intent : "";
  // A new request can require four owner calls. A check only reads one receipt.
  return apiFetch(
    `/api/v1/release-operations/${encodeURIComponent(operationId)}/request-cloud-teardown${action}`,
    { method: "POST", timeoutMs: intent === "check" ? 45000 : 135000 },
  );
}

export function resumeCloudVerification(operationId: string): Promise<ReleaseOperation> {
  // Test Genie can wait two minutes for the saved journey before we read back publication.
  return apiFetch<ReleaseOperation>(`/api/v1/release-operations/${encodeURIComponent(operationId)}/resume-cloud-verification`, { method: "POST", timeoutMs: 150000 });
}

export function closeUnapprovedCloudRelease(operationId: string): Promise<ReleaseOperation> {
  return apiFetch<ReleaseOperation>(`/api/v1/release-operations/${encodeURIComponent(operationId)}/close-unapproved-cloud`, { method: "POST" });
}

export async function observeCloudHealth(operationId: string) {
  const { observedAt, operationId: id, releaseId, profileId, deploymentId, healthy, reasonCode,
    details, tlsStatus, observedReleaseDigest, expectedReleaseDigest } = await operatorApi.observeCloudHealth(operationId);
  if (!observedAt || id !== operationId || !deploymentId || !expectedReleaseDigest)
    throw new Error("The service didn’t return a dated observation for this operation.");
  return { observedAt: timestampDate(observedAt).toISOString(), operationId: id, releaseId, profileId,
    deploymentId, healthy, reasonCode, details, tlsStatus, observedReleaseDigest, expectedReleaseDigest };
}

export type CloudServiceObservation = Awaited<ReturnType<typeof observeCloudHealth>>;

export function reconcileCloudRecovery(operationId: string): Promise<ReleaseOperation> {
  return apiFetch<ReleaseOperation>(`/api/v1/release-operations/${encodeURIComponent(operationId)}/reconcile-cloud-recovery`, { method: "POST" });
}

export function prepareLeaseRenewalReview(operationId: string): Promise<ReleaseOperation> {
  return apiFetch<ReleaseOperation>(`/api/v1/release-operations/${encodeURIComponent(operationId)}/request-cloud-lease-renewal`, { method: "POST" });
}

export function reverifyRelease(releaseId: string, deep = false): Promise<Release> {
  return operatorApi.reverify(releaseId, deep) as Promise<Release>;
}

export function startRelease(profileId: string, req: StartReleaseRequest): Promise<StartReleaseResponse> {
  return operatorApi.startRelease(profileId, req) as Promise<StartReleaseResponse>;
}
