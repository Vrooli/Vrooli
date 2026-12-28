package modules

import (
	"deployment-manager/internal/module"

	approvalconnect "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/approvals/approvalsv1connect"
	deploymentsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/deployments/deploymentsv1connect"
	evidenceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/evidence/evidencev1connect"
	lpbsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/lpbs/lpbsv1connect"
	migrationconnect "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/migration/migrationv1connect"
	profilesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/profiles/profilesv1connect"
	readinessconnect "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/readiness/readinessv1connect"
	releasesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases/releasesv1connect"
)

// AllEndpoints is the generated-contract registry. Connect procedures are
// referenced from generated bindings so a renamed RPC cannot silently drift.
// The health probe and narrow Android ramp handoff are explicit REST exceptions.
func AllEndpoints() []module.EndpointDescriptor {
	return []module.EndpointDescriptor{
		{
			ID: "health", Path: "/health", Method: "GET", Summary: "Service health check",
			Description: "Returns API readiness and dependency status.", Category: "system",
			RESTException: &module.RESTException{Reason: module.RESTReasonOpsProbe, Note: "Lifecycle and load-balancer probes must reach health without a generated client.", ProtoPayloads: &module.RESTProtoPayloads{
				Request: module.RESTPayload{Transport: "none", Conformance: "none"}, Response: module.RESTPayload{Transport: "json", Conformance: "transport_only"}, Error: module.RESTPayload{Transport: "json", Conformance: "transport_only"},
			}},
		},
		{
			ID: "android_validation", Path: "/api/v1/android/validate", Method: "POST", Summary: "Validate an immutable Android artifact on a physical target",
			Description: "Delegates one artifact to scenario-to-android and accepts completion only after the producer reports the exact validation verdict.", Category: "deployments",
			RESTException: &module.RESTException{Reason: module.RESTReasonThirdPartyShape, Note: "The operation coordinates a producer-owned build identity and server-owned matrix lifecycle; deployment evidence itself uses the generated EvidenceService contract.", ProtoPayloads: &module.RESTProtoPayloads{
				Request: module.RESTPayload{Transport: "json", Conformance: "transport_only"}, Response: module.RESTPayload{Transport: "json", Conformance: "transport_only"}, Error: module.RESTPayload{Transport: "json", Conformance: "transport_only"},
			}},
		},
		connectEndpoint("list_profiles", profilesconnect.ProfilesServiceListProfilesProcedure, "List deployment profiles", "profiles"),
		connectEndpoint("get_profile", profilesconnect.ProfilesServiceGetProfileProcedure, "Get a deployment profile", "profiles"),
		connectEndpoint("create_profile", profilesconnect.ProfilesServiceCreateProfileProcedure, "Create a deployment profile", "profiles"),
		connectEndpoint("update_profile", profilesconnect.ProfilesServiceUpdateProfileProcedure, "Update a deployment profile", "profiles"),
		connectEndpoint("delete_profile", profilesconnect.ProfilesServiceDeleteProfileProcedure, "Delete a deployment profile", "profiles"),
		connectEndpoint("list_profile_versions", profilesconnect.ProfilesServiceListProfileVersionsProcedure, "List profile versions", "profiles"),
		connectEndpoint("report_target_verdict", evidenceconnect.EvidenceServiceReportTargetVerdictProcedure, "Report target evidence", "evidence"),
		connectEndpoint("list_target_verdicts", evidenceconnect.EvidenceServiceListTargetVerdictsProcedure, "List target evidence", "evidence"),
		connectEndpoint("get_evidence_review", evidenceconnect.EvidenceServiceGetEvidenceReviewProcedure, "Review release evidence", "evidence"),
		connectEndpoint("deploy_desktop", deploymentsconnect.DeploymentsServiceDeployDesktopProcedure, "Deploy a desktop profile", "deployments"),
		connectEndpoint("report_migration", migrationconnect.MigrationServiceReportProcedure, "Report a migration task", "migration"),
		connectEndpoint("migration_status", migrationconnect.MigrationServiceStatusProcedure, "Get migration task status", "migration"),
		connectEndpoint("list_approvals", approvalconnect.ApprovalsServiceListProcedure, "List approvals", "approvals"),
		connectEndpoint("get_approval", approvalconnect.ApprovalsServiceGetProcedure, "Get an approval", "approvals"),
		connectEndpoint("create_approval", approvalconnect.ApprovalsServiceCreateProcedure, "Create an approval", "approvals"),
		connectEndpoint("decide_approval", approvalconnect.ApprovalsServiceDecideProcedure, "Decide an approval", "approvals"),
		connectEndpoint("check_release_gate", approvalconnect.ApprovalsServiceCheckReleaseGateProcedure, "Check release gate", "approvals"),
		connectEndpoint("set_required_platforms", approvalconnect.ApprovalsServiceSetRequiredPlatformsProcedure, "Set required platforms", "approvals"),
		connectEndpoint("get_required_platforms", approvalconnect.ApprovalsServiceGetRequiredPlatformsProcedure, "Get required platforms", "approvals"),
		connectEndpoint("get_lpbs_config", lpbsconnect.LPBSServiceGetConfigProcedure, "Get LPBS release configuration", "releases"),
		connectEndpoint("save_lpbs_config", lpbsconnect.LPBSServiceSaveConfigProcedure, "Save LPBS release configuration", "releases"),
		connectEndpoint("list_releases", releasesconnect.ReleasesServiceListProcedure, "List releases", "releases"),
		connectEndpoint("get_release", releasesconnect.ReleasesServiceGetProcedure, "Get a release", "releases"),
		connectEndpoint("get_release_operation", releasesconnect.ReleasesServiceGetOperationProcedure, "Get release operation standing", "releases"),
		connectEndpoint("get_release_dossier", releasesconnect.ReleasesServiceDossierProcedure, "Get release dossier", "releases"),
		connectEndpoint("reverify_release", releasesconnect.ReleasesServiceReverifyProcedure, "Reverify a release", "releases"),
		connectEndpoint("reconcile_release", releasesconnect.ReleasesServiceReconcileProcedure, "Reconcile release standing", "releases"),
		connectEndpoint("recover_release", releasesconnect.ReleasesServiceRecoverProcedure, "Recover a release through its owner", "releases"),
		connectEndpoint("start_release", releasesconnect.ReleasesServiceStartProcedure, "Start a release", "releases"),
		connectEndpoint("register_release_candidate", releasesconnect.ReleasesServiceRegisterCandidateProcedure, "Register a release candidate", "releases"),
		connectEndpoint("reserve_candidate_intent", releasesconnect.ReleasesServiceReserveCandidateIntentProcedure, "Save a candidate intent before signing", "releases"),
		connectEndpoint("create_candidate_intent", releasesconnect.ReleasesServiceCreateCandidateIntentProcedure, "Create an immutable pre-build desktop candidate intent", "releases"),
		connectEndpoint("get_candidate_intent", releasesconnect.ReleasesServiceGetCandidateIntentProcedure, "Get an immutable pre-build desktop candidate intent", "releases"),
		connectEndpoint("get_candidate_preparation_context", releasesconnect.ReleasesServiceGetCandidatePreparationContextProcedure, "Get current DM-owned candidate preparation identity", "releases"),
		connectEndpoint("start_candidate_qualification", releasesconnect.ReleasesServiceStartCandidateQualificationProcedure, "Start qualification for a registered candidate", "releases"),
		connectEndpoint("get_candidate_qualification", releasesconnect.ReleasesServiceGetCandidateQualificationProcedure, "Read candidate qualification evidence", "releases"),
		connectEndpoint("wait_candidate_qualification", releasesconnect.ReleasesServiceWaitCandidateQualificationProcedure, "Wait for candidate qualification", "releases"),
		connectEndpoint("list_operations_by_profile", releasesconnect.ReleasesServiceListOperationsByProfileProcedure, "List release operations for a deployment profile", "releases"),
		connectEndpoint("reconcile_cloud_recovery_operation", releasesconnect.ReleasesServiceReconcileCloudRecoveryOperationProcedure, "Reconcile cloud recovery with the compute owner", "releases"),
		connectEndpoint("request_cloud_lease_renewal", releasesconnect.ReleasesServiceRequestCloudLeaseRenewalProcedure, "Request renewal for a cloud lease", "releases"),
		connectEndpoint("request_cloud_teardown", releasesconnect.ReleasesServiceRequestCloudTeardownProcedure, "Request teardown of a cloud instance", "releases"),
		connectEndpoint("resume_cloud_operation", releasesconnect.ReleasesServiceResumeCloudOperationProcedure, "Resume a cloud release operation", "releases"),
		connectEndpoint("close_unapproved_cloud_release", releasesconnect.ReleasesServiceCloseUnapprovedCloudReleaseProcedure, "Close a cloud release without promotion after a changed review, an inconclusive journey or a confirmed stop before testing", "releases"),
		connectEndpoint("resolve_staging_target", releasesconnect.ReleasesServiceResolveStagingTargetProcedure, "Read the enrolled server for an active staging handoff", "releases"),
		connectEndpoint("check_staging_order", releasesconnect.ReleasesServiceCheckStagingOrderProcedure, "Check and record the original staging order without purchasing or deploying", "releases"),
		connectEndpoint("resume_cloud_verification", releasesconnect.ReleasesServiceResumeCloudVerificationProcedure, "Resume interrupted cloud verification", "releases"),
		connectEndpoint("observe_cloud_health", releasesconnect.ReleasesServiceObserveCloudHealthProcedure, "Read current service health for a saved deployment", "releases"),
		connectEndpoint("prepare_cloud_destination", releasesconnect.ReleasesServicePrepareCloudDestinationProcedure, "Register a versioned cloud destination without deploying", "releases"),
		connectEndpoint("register_destination_revision", releasesconnect.ReleasesServiceRegisterDestinationRevisionProcedure, "Register a destination revision", "releases"),
		connectEndpoint("record_client_update_receipt", releasesconnect.ReleasesServiceRecordClientUpdateReceiptProcedure, "Record an owner client update receipt", "releases"),
		connectEndpoint("report_readiness_evidence", readinessconnect.ReadinessServiceReportEvidenceProcedure, "Report producer readiness evidence", "readiness"),
		connectEndpoint("get_readiness_review_scope", readinessconnect.ReadinessServiceGetReviewScopeProcedure, "Read build facts and declarations for an exact candidate", "readiness"),
		connectEndpoint("prepare_readiness_review", readinessconnect.ReadinessServicePrepareReviewProcedure, "Prepare an exact readiness review", "readiness"),
		connectEndpoint("get_readiness_review", readinessconnect.ReadinessServiceGetReviewProcedure, "Get a readiness review", "readiness"),
		connectEndpoint("list_readiness_reviews", readinessconnect.ReadinessServiceListReviewsProcedure, "List readiness reviews", "readiness"),
		connectEndpoint("list_readiness_review_waivers", readinessconnect.ReadinessServiceListReviewWaiversProcedure, "List readiness review waivers", "readiness"),
		connectEndpoint("synchronize_readiness_goal", readinessconnect.ReadinessServiceSynchronizeGoalClosureProcedure, "Synchronize readiness goal closure", "readiness"),
		connectEndpoint("approve_readiness_review", readinessconnect.ReadinessServiceApproveReviewProcedure, "Approve a readiness review", "readiness"),
		connectEndpoint("create_readiness_waiver", readinessconnect.ReadinessServiceCreateWaiverProcedure, "Create a readiness waiver", "readiness"),
		connectEndpoint("record_readiness_human_check", readinessconnect.ReadinessServiceRecordHumanCheckProcedure, "Record an independent readiness human check", "readiness"),
		connectEndpoint("check_readiness_policy", readinessconnect.ReadinessServiceCheckPolicyProjectionProcedure, "Check the readiness policy projection", "readiness"),
	}
}

func connectEndpoint(id, path, summary, category string) module.EndpointDescriptor {
	return module.EndpointDescriptor{ID: id, Path: path, Method: "POST", Summary: summary, Description: summary + " through the generated Connect contract.", Category: category}
}
