export interface LPBSReleaseConfig {
  profile_id: string;
  lpbs_domain: string;
  lpbs_remote_profile: string;
  lpbs_app_key: string;
  default_channel: string;
  update_url: string;
  created_at?: string;
  updated_at?: string;
}

export interface VerificationItem {
  platform: string;
  channel: string;
  expected_version: string;
  observed_version?: string;
  sha512_match: boolean;
  match: boolean;
  error?: string;
  checked_at: string;
}

export interface ReleasePlatform {
  release_id: string;
  platform: string;
  status: "pending" | "uploading" | "published" | "failed" | "verify_failed";
  approval_id?: string;
  lpbs_artifact_id?: number;
  published_at?: string;
  verified_at?: string;
  error?: string;
}

export interface ReleaseTargetIdentity {
  id: string;
  platform: string;
  os: string;
  architecture: string;
  format: string;
}

export interface ReleaseCandidateArtifact {
  target: ReleaseTargetIdentity;
  immutable_ref: string;
  digest: string;
  size_bytes: number;
  signature_digest: string;
  signer_ref: string;
}

export interface ReleaseCapabilityDeclaration {
  support_owner: string;
  incident_owner: string;
  customer_contact: string;
  release_authority: string;
  rollback_authority: string;
  degraded_mode_authority: string;
}

export interface ReleaseCandidate {
  candidate_id?: string;
  source_revision: string;
  profile_revision: string;
  build_inputs?: Record<string, string>;
  dependency_lock_digest: string;
  policy_digest: string;
  artifacts: ReleaseCandidateArtifact[];
  capability_declaration?: ReleaseCapabilityDeclaration;
}

export interface CandidatePreparationContext {
  profile_id: string;
  scenario: string;
  profile_version: number;
  profile_revision: string;
  policy_version: number;
  policy_digest: string;
  linux_signer_ref: string;
  signer_ref?: string;
  target?: ReleaseTargetIdentity;
  installation_scopes?: string[];
}

export type CandidateIntentInput = {
  scenario: string;
  profileId: string;
  candidateCommit: string;
  profileRevision: string;
  installationScopes?: string[];
  policyDigest: string;
  capabilityDeclaration?: ReleaseCapabilityDeclaration;
  targets: ReleaseTargetIdentity[];
  channel: string;
  policyVersion: number;
  destinationRevisionId: string;
  authorizationEpoch: bigint;
  sourceReleaseDigest: string;
} & (
  | { expectedSignerRef: string; expectedLinuxSignerRef?: never }
  | { expectedLinuxSignerRef: string; expectedSignerRef?: never }
);

export interface CandidateIntentCreateResponse {
  candidate_intent?: { candidate_intent_id: string; intent?: CandidateIntentIdentity; created_at: string };
  candidate?: { candidate_id: string; artifact_manifest_digest: string; candidate: ReleaseCandidate; created_at: string };
}

export interface CandidateIntentIdentity {
  scenario: string; profile_id: string; candidate_commit: string; profile_revision: string; expected_linux_signer_ref?: string; expected_signer_ref?: string; installation_scopes?: string[];
  policy_digest: string; targets: ReleaseTargetIdentity[]; channel: string; policy_version: number;
  destination_revision_id: string; authorization_epoch: number | string; source_release_digest: string;
  capability_declaration?: ReleaseCapabilityDeclaration;
}

export interface CandidateIntentRecordResponse {
  candidate?: CandidateIntentCreateResponse['candidate'];
  candidate_intent?: { candidate_intent_id: string; intent?: CandidateIntentIdentity; created_at: string };
}

export interface CandidateQualificationReceipt {
  receipt_id: string;
  state: string;
  revision: number;
  reason_code?: string;
  detail?: string;
  terminal_at?: string;
  release_qualification?: {
    scenario: string; profile_id: string; candidate_commit: string; artifact_digest: string; targets: string[];
    channel: string; policy_version: number; candidate_id: string; destination_revision_id: string; authorization_epoch: number | string;
  };
  s2d_candidate_artifact?: {
    object_id: string; target_artifact_digest: string; target: string; platform: string; source_release_digest: string;
    architecture?: string; format?: string; installation_scopes?: string[];
    size_bytes?: number | string; signer_ref?: string; signature_digest?: string;
    payload_digest?: string; inventory_digest?: string;
    qualification?: {
      scenario: string; profile_id: string; candidate_commit: string; artifact_manifest_digest: string; target: string;
      channel: string; policy_version: number; candidate_id: string; destination_revision_id: string; authorization_epoch: number | string;
    };
  };
}

export interface ReleaseDestinationRevision {
  destination_revision_id?: string;
  kind: string;
  destination_id: string;
  configuration_digest: string;
  channel: string;
  expected_channel_revision?: string;
}

export interface ReleaseReviewBinding {
  review_id?: string;
  candidate_id: string;
  destination_revision_id: string;
  targets: string[];
  channel: string;
  evidence_set_digest: string;
  policy_digest: string;
  authorization_epoch: number;
}

export interface ReleasePublicationReceipt {
  candidate_id: string;
  destination_revision_id: string;
  target_id: string;
  artifact_digest: string;
  destination_object: string;
  producer: string;
  external_receipt: string;
  outcome: string;
  observed_at: string;
}

export interface ReleaseClientUpdateReceipt {
  windows?: {
    installer: string;
    download: string;
    installer_bytes: string;
    executable: string;
    uninstaller: string;
    payload: string;
    files: string;
    bytes: string;
    from_version: string;
    saved_task: string;
    reopened_task: string;
  };
  candidate_id: string;
  predecessor_ref: string;
  successor_digest: string;
  target_id: string;
  verified_version: string;
  outcome: string;
  producer: string;
  external_receipt: string;
  observed_at: string;
}

export interface ReleaseRecoveryReceipt {
  release_id: string;
  candidate_id: string;
  destination_revision_id: string;
  deployment_id: string;
  action: string;
  outcome: string;
  health: string;
  external_receipt: string;
  observed_at: string;
  dry_run: boolean;
  bundle_sha256?: string;
  release_digest?: string;
  preview_ref?: string;
}

export interface ReleaseHealthAlert {
  code: string;
  severity: string;
  target?: string;
  message: string;
  next_action: string;
}

export interface ReleaseHealth {
  release_id: string;
  status: string;
  observed_at: string;
  publication_verified: boolean;
  client_updates_healthy: boolean;
  recovery_standing?: string;
  alerts?: ReleaseHealthAlert[];
  known_durations_millis: Record<string, number>;
  supported_controls: string[];
  unsupported_controls: string[];
}

export interface Release {
  id: string;
  profile_id: string;
  deployment_id?: string;
  profile_version?: number;
  git_commit_hash: string;
  release_version: string;
  channel: string;
  status: "pending" | "trial" | "publishing" | "published" | "failed" | "superseded" | "verify_failed" | "ambiguous";
  release_notes?: string;
  released_by?: string;
  promoted_from_release_id?: string;
  verification_evidence?: VerificationItem[];
  platforms?: ReleasePlatform[];
  created_at: string;
  published_at?: string;
  updated_at: string;
  candidate_id?: string;
  artifact_digest?: string;
  destination_revision_id?: string;
  authorization_epoch?: number;
  readiness_review_key?: string;
  candidate?: ReleaseCandidate;
  destination_revision?: ReleaseDestinationRevision;
  review_binding?: ReleaseReviewBinding;
  publication_receipts?: ReleasePublicationReceipt[];
  client_update_receipts?: ReleaseClientUpdateReceipt[];
  recovery_receipts?: ReleaseRecoveryReceipt[];
  operation_id?: string;
}

export interface ReleaseDossier {
  schema_version: number;
  generated_at: string;
  release: Release;
  health: ReleaseHealth;
  candidate?: { candidate_id: string; candidate: ReleaseCandidate; artifact_manifest_digest: string };
  destination?: { destination_revision_id: string; revision: ReleaseDestinationRevision };
  review?: { review_id: string; binding: ReleaseReviewBinding; status: string; approved_at?: string; revoked_at?: string };
  missing_proof?: string[];
}

export interface ReleaseOperation {
  operation_id: string;
  release_id: string;
  profile_id: string;
  idempotency_key?: string;
  status: string;
  active_stage?: string;
  error?: string;
  created_at: string;
  updated_at: string;
  completed_at?: string;
  cloud_spend_quote_idempotency_key?: string;
  cloud_compute_manager_instance_id?: string;
  cloud_acquire_compute?: boolean;
  cloud_existing_deployment_id?: string;
  cloud_target_id?: string;
  cloud_qualification_receipt_id?: string;
  cloud_acquire_region?: string;
  cloud_acquire_receipt?: {instance_id:string;persisted_at:string};
  cloud_teardown_receipt?: {
    state: string;
    reason: string;
    persisted_at: string;
    compute_manager_instance_id?: string;
    teardown_idempotency_key?: string;
    owner_receipt?: unknown;
  };
  cloud_step?: {
    operation_id?:string;
    request_key?: string;
    publication_closure?: {
      review_key: string;
      original_evidence_digest: string;
      current_evidence_digest: string;
      deployment_id: string;
      observed_bundle_sha256: string;
      observed_healthy: boolean;
      observed_at: string;
      closed_at: string;
      closed_by: string;
    };
    managed_dns_state?: string;
    managed_dns_reason?: string;
    verification_receipt?: {healthy?:boolean;observed_at?:string;observed_release_digest?:string;tls_status?:string;certificate_not_after?:string};

    state?: string;
    deployment_id?: string;
    owner_operation_id?: string;
    reason?: string;
    verification_state?: string;
    verification_attempted_at?: string;
    target_verification_state?: string;
    target_verification_key?: string;
    target_verification_request_digest?: string;
    target_verification_attempted_at?: string;
    target_verification_receipt?: {
      binding?: {
        deployment_id?: string;
        target_key?: string;
        https_origin?: string;
        expected_s2c_release_digest?: string;
        expected_deployed_bundle_sha256?: string;
      };
      receipt?: {
        receipt_id?: string;
        state?: string;
        reason_code?: string;
        produced_evidence_set?: {
          run_id?: string;
          catalog_digest?: string;
          artifacts?: Array<{
            artifact_id?: string;
            kind?: string;
            checksum?: string;
            size_bytes?: number;
          }>;
        };
      };
    };
    recovery_state?: string;
    recovery_owner_operation_id?: string;
    recovery_idempotency_key?: string;
    recovery_release_digest?: string;
    recovery_reason?: string;
    recovery_target_verification_state?: string;
    recovery_target_verification_key?: string;
    recovery_target_verification_request_digest?: string;
    recovery_target_verification_attempted_at?: string;
    recovery_target_verification_receipt?: {
      binding?: {
        deployment_id?: string;
        target_key?: string;
        https_origin?: string;
        expected_s2c_release_digest?: string;
        expected_deployed_bundle_sha256?: string;
      };
      receipt?: {
        receipt_id?: string;
        state?: string;
        produced_evidence_set?: {
          run_id?: string;
          catalog_digest?: string;
          artifacts?: Array<{
            artifact_id?: string;
            kind?: string;
            checksum?: string;
            size_bytes?: number;
          }>;
        };
      };
    };
  };
  cloud_recovery_handoff?: {
    operation_id: string;
    release_id: string;
    deployment_id: string;
    recovery_idempotency_key: string;
    state: string;
    failure_kind?: string;
    candidate_id?: string;
    evidence_run_id?: string;
    current_release_digest?: string;
    current_bundle_sha256?: string;
    review_ref?: string;
    last_good_release_digest?: string;
    verification_state: string;
    verification_reason?: string;
    evidence_sha256?: string;
    evidence_observed_at?: string;
    evidence_freshness: string;
    available: boolean;
    next_action: string;
    blocked_reason?: string;
  };
  cloud_lease_renewal_receipt?: {
    renewal_idempotency_key: string;
    compute_manager_instance_id: string;
    compute_manager_provider: string;
    compute_manager_provider_instance_id: string;
    old_expires_at?: string;
    new_expires_at?: string;
    requested_until?: string;
    quote_fingerprint: string;
    authorization_fact: string;
    state: string;
    reason: string;
    persisted_at?: string;
  };

}

export interface ReleaseListResponse {
  releases: Release[];
}

export interface CloudCandidateRelease {
  scenario_id?: string;
  source_snapshot?: string;
  release_digest: string;
  source_commit: string;
  complete: boolean;
  built_at: string;
  bundle_sha256: string;
  goos?: string;
  goarch?: string;
}

export interface CloudCandidateListResponse {
  source_commit: string;
  source_dirty: boolean;
  candidates: CloudCandidateRelease[];
}

export interface StartReleaseResponse {
  operation_id?: string;
  release_id?: string;
  status?: string;
  release?: Release;
  steps?: Array<{ name: string; status: string; message?: string; error?: string }>;
}
