import { createClient } from "@connectrpc/connect";
import { StagingService, type StagingOperation as StagingOperationMessage, type StagingRecovery as StagingRecoveryMessage } from "@vrooli/proto-types/web-console/v1/staging/staging_pb";
import { transport } from "./client";

const stagingClient = createClient(StagingService, transport);

export interface StagingProfile {
  id: string;
  scenario: string;
  environment: string;
  domain: string;
  provider: string;
  offer: string;
  regions: string[];
  cap_currency: string;
  cap_minor_units: number;
  approval: string;
  health_path: string;
}
export interface StagingOperation {
  operation_id: string;
  release_id: string;
	profile_id: string;
  status: string;
  active_stage?: string;
  error?: string;
  updated_at?: string;
  cloud_spend_quote_idempotency_key?: string;
  cloud_compute_manager_instance_id?: string;
  cloud_step?: { state?: string; reason?: string; deployment_id?: string; owner_operation_id?: string; request_key?: string; request_digest?: string; receipt_json?: string; verification_receipt_json?: string; updated_at?: string };
	resume_available: boolean;
	resume_reason?: string;
  tls: { state: string; reason?: string; sampled_at?: string };
  certificate: { state: string; not_after?: string; sampled_at?: string; renewal: string; renewal_reason?: string; reason?: string };
}
export interface StagingState {
  profile: StagingProfile;
  readiness: { state: "ready" | "blocked"; reasons: string[] };
  deployment_manager_profile_id: string;
}
export interface StagingRecovery {
  state: "awaiting_preview" | "preview_ready" | "pending" | "succeeded" | "failed" | "ambiguous" | "stale_preview" | "blocked" | "unavailable";
  reason?: string;
  operation_id: string;
  deployment_id: string;
  current_release_digest: string;
  current_bundle_sha256: string;
  last_good_release_digest: string;
  last_good_bundle_sha256?: string;
  review_ref: string;
  data_compatibility: string;
  preview_ref?: string;
  route_kind?: string;
  impact_summary?: string;
  recovery_operation_id?: string;
  recovery_status?: string;
  recovery_error?: string;
  recovery_receipt_json?: string;
}

export async function getStagingState(): Promise<StagingState> {
  const response = await stagingClient.getProfile({});
  const { profile, readiness } = response;
  if (!profile || !readiness) throw new Error("The staging profile is unavailable.");
  const cap = Number(profile.capMinorUnits);
  if (!Number.isSafeInteger(cap) || cap < 0) throw new Error("The staging profile has an invalid spend cap.");
  return {
    profile: {
      id: profile.id, scenario: profile.scenario, environment: profile.environment,
      domain: profile.domain, provider: profile.provider, offer: profile.offer,
      regions: profile.regions, cap_currency: profile.capCurrency, cap_minor_units: cap,
      approval: profile.approval, health_path: profile.healthPath,
    },
    readiness: { state: readiness.state === "ready" ? "ready" : "blocked", reasons: readiness.reasons },
    deployment_manager_profile_id: response.deploymentManagerProfileId,
  };
}

function decodeStagingOperation(operation: StagingOperationMessage): StagingOperation {
  const { tls, certificate, cloudStep } = operation;
  return {
    operation_id: operation.operationId, release_id: operation.releaseId, profile_id: operation.profileId,
    status: operation.status, active_stage: operation.activeStage, error: operation.error, updated_at: operation.updatedAt,
    cloud_spend_quote_idempotency_key: operation.cloudSpendQuoteIdempotencyKey,
    cloud_compute_manager_instance_id: operation.cloudComputeManagerInstanceId,
    resume_available: operation.resumeAvailable, resume_reason: operation.resumeReason,
    tls: { state: tls?.state || "unavailable", reason: tls?.reason, sampled_at: tls?.sampledAt },
    certificate: {
      state: certificate?.state || "unavailable", not_after: certificate?.notAfter,
      sampled_at: certificate?.sampledAt, renewal: certificate?.renewal || "blocked",
      renewal_reason: certificate?.renewalReason || undefined, reason: certificate?.reason,
    },
    cloud_step: cloudStep ? {
      state: cloudStep.state, reason: cloudStep.reason, deployment_id: cloudStep.deploymentId,
      owner_operation_id: cloudStep.ownerOperationId, request_key: cloudStep.requestKey,
      request_digest: cloudStep.requestDigest, receipt_json: cloudStep.receiptJson,
      verification_receipt_json: cloudStep.verificationReceiptJson, updated_at: cloudStep.updatedAt,
    } : undefined,
  };
}

export async function listStagingOperations(): Promise<StagingOperation[]> {
  const response = await stagingClient.listOperations({});
  return response.operations.map(decodeStagingOperation);
}
export async function requestStagingStart(): Promise<{ state: "blocked"; reasons: string[]; deployment_manager_called: false }> {
  const standing = await stagingClient.checkStart({});
  if (standing.state !== "blocked" || standing.deploymentManagerCalled) {
    throw new Error("The start prerequisites could not be confirmed.");
  }
  return { state: "blocked", reasons: standing.reasons, deployment_manager_called: false };
}

export class StagingResumeBlockedError extends Error {}

export async function resumeStagingOperation(operationID: string): Promise<{ operation: StagingOperation }> {
  const response = await stagingClient.resumeOperation({ operationId: operationID });
  if (response.blockedReason) throw new StagingResumeBlockedError(response.blockedReason);
  if (!response.operation) throw new Error("Deployment Manager did not confirm the operation.");
  return { operation: decodeStagingOperation(response.operation) };
}
function decodeStagingRecovery(view: StagingRecoveryMessage): { recovery: StagingRecovery } {
  const { state } = view;
  switch (state) {
    case "awaiting_preview":
    case "preview_ready":
    case "pending":
    case "succeeded":
    case "failed":
    case "ambiguous":
    case "stale_preview":
    case "blocked":
    case "unavailable":
      return { recovery: {
        state, reason: view.reason, operation_id: view.operationId, deployment_id: view.deploymentId,
        current_release_digest: view.currentReleaseDigest, current_bundle_sha256: view.currentBundleSha256,
        last_good_release_digest: view.lastGoodReleaseDigest, last_good_bundle_sha256: view.lastGoodBundleSha256,
        review_ref: view.reviewRef, data_compatibility: view.dataCompatibility,
        preview_ref: view.previewRef, route_kind: view.routeKind, impact_summary: view.impactSummary,
        recovery_operation_id: view.recoveryOperationId, recovery_status: view.recoveryStatus,
        recovery_error: view.recoveryError, recovery_receipt_json: view.recoveryReceiptJson,
      } };
    default:
      throw new Error("The recovery service reported an unknown standing.");
  }
}

export async function getStagingRecovery(operationID: string): Promise<{ recovery: StagingRecovery }> {
  return decodeStagingRecovery(await stagingClient.getRecovery({ operationId: operationID }));
}
export async function previewStagingRecovery(operationID: string): Promise<{ recovery: StagingRecovery }> {
  return decodeStagingRecovery(await stagingClient.previewRecovery({ operationId: operationID, compatibilityConfirmed: true }));
}
export async function confirmStagingRecovery(operationID: string, previewRef: string): Promise<{ recovery: StagingRecovery }> {
  return decodeStagingRecovery(await stagingClient.confirmRecovery({ operationId: operationID, confirmed: true, confirmedPreviewRef: previewRef }));
}
