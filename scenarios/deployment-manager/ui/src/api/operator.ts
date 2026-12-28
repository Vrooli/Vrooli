import { create, fromJson, toJson, type DescMessage, type MessageShape } from "@bufbuild/protobuf";
import { createClient } from "@connectrpc/connect";
import type { CandidateIntentInput } from "./releaseContracts";
import { scenarioTransport } from "./transport";
import { ValueSchema, type Value } from "@bufbuild/protobuf/wkt";
import { MigrationService } from "@vrooli/proto-types/deployment-manager/v1/migration/migration_pb";
import { ApprovalsService } from "@vrooli/proto-types/deployment-manager/v1/approvals/approvals_pb";
import { LPBSService } from "@vrooli/proto-types/deployment-manager/v1/lpbs/lpbs_pb";
import { CreateCandidateIntentRequestSchema, CreateCandidateIntentResponseSchema, GetCandidateIntentRequestSchema, GetCandidateIntentResponseSchema, GetCandidatePreparationContextRequestSchema, GetCandidateQualificationRequestSchema, GetCandidateQualificationResponseSchema, ReleasesService, StartCandidateQualificationRequestSchema, StartCandidateQualificationResponseSchema } from "@vrooli/proto-types/deployment-manager/v1/releases/releases_pb";
import {
  GetReleaseRequestSchema,
  GetReleaseDossierRequestSchema,
  GetReleaseDossierResponseSchema,
  ListReleasesRequestSchema,
  ReverifyReleaseRequestSchema,
  StartReleaseRequestSchema,
  StartReleaseResponseSchema,
  CandidateIntentSchema,
  type ReleaseView,
  ReleaseViewSchema,
  } from "@vrooli/proto-types/deployment-manager/v1/releases/contracts_pb";
import {
  EvidenceService,
  GetEvidenceReviewRequestSchema,
} from "@vrooli/proto-types/deployment-manager/v1/evidence/evidence_pb";

const transport = scenarioTransport;
const migrationClient = createClient(MigrationService, transport);
const approvalsClient = createClient(ApprovalsService, transport);
const lpbsClient = createClient(LPBSService, transport);
const releasesClient = createClient(ReleasesService, transport);
const evidenceClient = createClient(EvidenceService, transport);

const value = (payload: unknown): Value => fromJson(ValueSchema, payload as Parameters<typeof fromJson>[1]);
const plain = (payload: Value): unknown => toJson(ValueSchema, payload);
const typedPlain = <Desc extends DescMessage>(schema: Desc, payload: MessageShape<Desc>): unknown =>
  toJson(schema, payload, { useProtoFieldName: true });
const objectValue = (payload: unknown): Record<string, unknown> => {
  if (typeof payload !== "object" || payload === null || Array.isArray(payload)) {
    throw new Error("typed release response is not an object");
  }
  return Object.fromEntries(Object.entries(payload));
};

function releaseView(release: ReleaseView) {
  return { ...objectValue(typedPlain(ReleaseViewSchema,release)), id:release.releaseId };
}

export interface StartReleaseRequest {
  cloud_qualification_receipt_id?: string;
  cloud_acquire_compute?: boolean;
  cloud_acquire_region?: string;
  channel?: string;
  git_commit_hash: string;
  release_version: string;
  release_notes?: string;
  released_by?: string;
  platforms?: string[];
  artifact_digest?: string;
  candidate_id?: string;
  destination_revision_id?: string;
  authorization_epoch?: number;
  idempotency_key?: string;
  readiness_review_key?: string;
  cloud_manifest?: unknown;
  cloud_existing_deployment_id?: string;
  cloud_target_id?: string;
  cloud_data_compatibility?: string;
  cloud_candidate_release_digest?: string;
  cloud_candidate_source_revision?: string;
  cloud_deployment_name?: string;
  cloud_bundle_path?: string;
  cloud_bundle_sha256?: string;
  cloud_bundle_size_bytes?: number;
  cloud_reviewed_plan_digest?: string;
  cloud_run_preflight?: boolean;
  cloud_spend_quote_idempotency_key?: string;
  cloud_compute_manager_instance_id?: string;
}

function candidateRequest(intent: CandidateIntentInput) {
    const caps=intent.capabilityDeclaration;
    const message=create(CandidateIntentSchema,{...intent,capabilityDeclaration: caps ? {
      supportOwner:caps.support_owner, incidentOwner:caps.incident_owner,customerContact:caps.customer_contact,
      releaseAuthority:caps.release_authority,rollbackAuthority:caps.rollback_authority,degradedModeAuthority:caps.degraded_mode_authority,
    }:undefined});
    return create(CreateCandidateIntentRequestSchema,{intent:message});
}

export const operatorApi = {
  migrationReport: (payload: unknown) => migrationClient.report(value(payload)).then((r) => plain(r)),
  migrationStatus: (name: string, kind: string) => migrationClient.status(value({ name, kind })).then((r) => plain(r)),
  approvals: (profileId: string, commit?: string) => approvalsClient.list(value({ profile_id: profileId, git_commit_hash: commit ?? "" })).then((r) => plain(r)),
  approval: (id: string) => approvalsClient.get(value({ id })).then((r) => plain(r)),
  createApproval: (profileId: string, payload: unknown) => approvalsClient.create(value({ profile_id: profileId, ...(payload as object) })).then((r) => plain(r)),
  decideApproval: (id: string, payload: unknown) => approvalsClient.decide(value({ id, ...(payload as object) })).then((r) => plain(r)),
  releaseGate: (profileId: string, commit: string) => approvalsClient.checkReleaseGate(value({ profile_id: profileId, git_commit_hash: commit })).then((r) => plain(r)),
  setRequiredPlatforms: (profileId: string, platforms: string[]) => approvalsClient.setRequiredPlatforms(value({ profile_id: profileId, platforms })).then((r) => plain(r)),
  requiredPlatforms: (profileId: string) => approvalsClient.getRequiredPlatforms(value({ profile_id: profileId })).then((r) => plain(r)),
  evidenceReview: (profileId: string, commit: string) => evidenceClient.getEvidenceReview(create(GetEvidenceReviewRequestSchema, { profileId, gitCommitHash: commit })),
  lpbsConfig: (profileId: string) => lpbsClient.getConfig(value({ profile_id: profileId })).then((r) => plain(r)),
  saveLpbsConfig: (profileId: string, payload: unknown) => lpbsClient.saveConfig(value({ profile_id: profileId, ...(payload as object) })).then((r) => plain(r)),
  releases: (profileId: string, limit: number) => releasesClient.list(create(ListReleasesRequestSchema, { profileId, limit })).then((r) => ({releases:r.releases.map(releaseView)})),
  release: (releaseId: string) => releasesClient.get(create(GetReleaseRequestSchema, { releaseId })).then((r) => r.release ? releaseView(r.release) : null),
  releaseDossier: (releaseId: string) => releasesClient.dossier(create(GetReleaseDossierRequestSchema, { releaseId })).then((r) => r.dossier?.release ? ({ ...objectValue(objectValue(typedPlain(GetReleaseDossierResponseSchema, r)).dossier),release:releaseView(r.dossier.release) }) : null),
  operationIndex: (profileId:string, pageToken="", signal?:AbortSignal) =>
    releasesClient.listOperationsByProfile({profileId,pageToken,pageSize:5},{signal,timeoutMs:15000}),
  observeCloudHealth: (operationId: string) =>
    releasesClient.observeCloudHealth({ operationId }, { timeoutMs: 45000 }),
  prepareCloudDestination: (request:{profileId:string;expectedProfileVersion:number;environment:string;deploymentId?:string;targetId?:string;acquireRegion?:string}) =>
    releasesClient.prepareCloudDestination(request,{timeoutMs:30000}),
  reverify: (releaseId: string, deep: boolean) => releasesClient.reverify(create(ReverifyReleaseRequestSchema, { releaseId, deep })).then((r) => r.release ? releaseView(r.release) : null),
  startRelease: (profileId: string, request: StartReleaseRequest) => {
    return releasesClient.start(create(StartReleaseRequestSchema, {
      profileId,
      channel: request.channel ?? "",
      gitCommitHash: request.git_commit_hash ?? "",
      artifactDigest: request.artifact_digest ?? "",
      candidateId: request.candidate_id ?? "",
      destinationRevisionId: request.destination_revision_id ?? "",
      authorizationEpoch: BigInt(request.authorization_epoch ?? 0),
      idempotencyKey: request.idempotency_key ?? "",
      readinessReviewKey: request.readiness_review_key ?? "",
      releaseVersion: request.release_version ?? "",
      releaseNotes: request.release_notes ?? "",
      platforms: request.platforms ?? [],
      cloudQualificationReceiptId: request.cloud_qualification_receipt_id,
      cloudAcquireCompute: request.cloud_acquire_compute,
      cloudAcquireRegion: request.cloud_acquire_region,
      cloudManifestJson: typeof request.cloud_manifest === "string" ? request.cloud_manifest : request.cloud_manifest ? JSON.stringify(request.cloud_manifest) : "",
      cloudExistingDeploymentId: request.cloud_existing_deployment_id ?? "",
      cloudTargetId: request.cloud_target_id ?? "",
      cloudDataCompatibility: request.cloud_data_compatibility ?? "",
      cloudDeploymentName: request.cloud_deployment_name ?? "",
      cloudBundlePath: request.cloud_bundle_path ?? "",
      cloudBundleSha256: request.cloud_bundle_sha256 ?? "",
      cloudBundleSizeBytes: BigInt(request.cloud_bundle_size_bytes ?? 0),
      cloudReviewedPlanDigest: request.cloud_reviewed_plan_digest ?? "",
      cloudRunPreflight: Boolean(request.cloud_run_preflight),
      cloudSpendQuoteIdempotencyKey: request.cloud_spend_quote_idempotency_key ?? "",
      cloudComputeManagerInstanceId: request.cloud_compute_manager_instance_id ?? "",
    }),{timeoutMs:60000}).then((r) => typedPlain(StartReleaseResponseSchema, r));
  },
  reserveCandidateIntent: (intent: CandidateIntentInput) => releasesClient.reserveCandidateIntent(
    candidateRequest(intent), { timeoutMs: 30000 },
  ).then((r) => typedPlain(GetCandidateIntentResponseSchema, r)),
  createCandidateIntent: (intent: CandidateIntentInput) => releasesClient.createCandidateIntent(
    candidateRequest(intent), { timeoutMs: 90 * 60 * 1000 },
  ).then((r) => typedPlain(CreateCandidateIntentResponseSchema, r)),
  getCandidateIntent: (candidateIntentId: string) => releasesClient.getCandidateIntent(create(GetCandidateIntentRequestSchema, { candidateIntentId })).then((r) => typedPlain(GetCandidateIntentResponseSchema, r)),
  candidatePreparationContext: (profileId: string) => releasesClient.getCandidatePreparationContext(create(GetCandidatePreparationContextRequestSchema, { profileId })).then((r) => r.context),
  startCandidateQualification: (candidateId: string, candidateIntentId: string) => releasesClient.startCandidateQualification(create(StartCandidateQualificationRequestSchema, { candidateId, candidateIntentId })).then((r) => typedPlain(StartCandidateQualificationResponseSchema, r)),
  getCandidateQualification: (receiptId: string) => releasesClient.getCandidateQualification(create(GetCandidateQualificationRequestSchema, { receiptId })).then((r) => typedPlain(GetCandidateQualificationResponseSchema, r)),
};
