import { ConnectError, createClient } from "@connectrpc/connect";
import { createScenarioConnectTransport } from "@vrooli/api-base";
import {
  PermissionPolicyService,
  type PermissionGrant,
  type PermissionPolicy,
} from "@vrooli/proto-types/notification-hub/v1/permissions/permissions_pb";
import { sessionFetch } from "./notifications";

const client = createClient(PermissionPolicyService, createScenarioConnectTransport({ fetch: sessionFetch }));

export type PermissionRecord = PermissionPolicy["permissions"][number];
export type PermissionChangeRecord = PermissionPolicy["history"][number];
export type PermissionPolicyRecord = PermissionPolicy;
export type PermissionGrantChange = Pick<PermissionGrant, "permissionId" | "enabled">;

export class PermissionPolicyError extends Error {
  constructor(readonly code: string, message: string, readonly reason = "") {
    super(message);
    this.name = "PermissionPolicyError";
  }

  get isRevisionConflict(): boolean { return this.reason === "revision_conflict" || this.reason === "proposal_conflict"; }
}

function policyError(error: unknown): PermissionPolicyError {
  if (error instanceof ConnectError) {
    const reason = error.metadata.get("Hub-Permission-Error-Reason") ?? "";
    const code = reason || String(error.code).toLowerCase();
    return new PermissionPolicyError(code, error.message, reason);
  }
  return new PermissionPolicyError("unknown", error instanceof Error ? error.message : "Permission policy request failed");
}

export async function getPermissionPolicy(): Promise<PermissionPolicyRecord> {
  try {
    const response = await client.getPolicy({});
    if (!response.policy) throw new PermissionPolicyError("invalid_response", "Permission policy response did not include a policy");
    return response.policy;
  } catch (error) {
    if (error instanceof PermissionPolicyError) throw error;
    throw policyError(error);
  }
}

export async function updatePermissionPolicy(expectedRevision: bigint, changes: PermissionGrantChange[]): Promise<PermissionPolicyRecord> {
  try {
    const response = await client.updatePolicy({ expectedRevision, changes });
    if (!response.policy) throw new PermissionPolicyError("invalid_response", "Permission policy response did not include a policy");
    return response.policy;
  } catch (error) {
    if (error instanceof PermissionPolicyError) throw error;
    throw policyError(error);
  }
}

// setProtectionSuspension opens or clears one bounded, audited window during
// which the catalog's actor checks are suspended (for testing). Authentication
// and capability are never suspended; forSeconds 0 clears the window.
export async function setProtectionSuspension(expectedRevision: bigint, forSeconds: number, reason: string): Promise<PermissionPolicyRecord> {
  try {
    const response = await client.setProtectionSuspension({ expectedRevision, suspendedForSeconds: forSeconds, reason });
    if (!response.policy) throw new PermissionPolicyError("invalid_response", "Permission policy response did not include a policy");
    return response.policy;
  } catch (error) {
    if (error instanceof PermissionPolicyError) throw error;
    throw policyError(error);
  }
}
