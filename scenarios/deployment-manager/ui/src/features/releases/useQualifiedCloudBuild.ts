import { useQuery } from "@tanstack/react-query";
import type { Release } from "../../lib/api";
import type { CandidatePreparationLink } from "./candidatePreparationLink";
import {
  getCandidateIntent,
  getCandidatePreparationContext,
  getCandidateQualification,
  getProfile,
  listCloudCandidateReleases,
  listCloudDeployments,
} from "../../lib/api";
export type ReviewSource = Pick<
  Release,
  | "id"
  | "profile_id"
  | "git_commit_hash"
  | "release_version"
  | "channel"
  | "candidate"
  | "authorization_epoch"
  | "destination_revision"
  | "destination_revision_id"
  | "review_binding"
>;

export function useQualifiedCloudBuild(
  release: ReviewSource,
  linkedPreparation: CandidatePreparationLink | null,
  provisioning: boolean,
) {
  const candidateIntentQuery = useQuery({
    queryKey: ["candidate-intent", linkedPreparation?.candidate_intent_id],
    queryFn: () => getCandidateIntent(linkedPreparation?.candidate_intent_id ?? ""),
    retry: false,
    enabled: Boolean(linkedPreparation?.candidate_intent_id),
  });
  const intentRecord = candidateIntentQuery.data?.candidate_intent;
  const intent = intentRecord?.intent;
  const preparationContext = useQuery({
    queryKey: ["candidate-preparation-context", release.profile_id],
    queryFn: () => getCandidatePreparationContext(release.profile_id),
    retry: false,
    enabled: Boolean(release.profile_id && linkedPreparation),
  });
  const qualificationQuery = useQuery({
    queryKey: ["candidate-qualification", linkedPreparation?.receipt_id],
    queryFn: () => getCandidateQualification(linkedPreparation?.receipt_id ?? ""),
    retry: false,
    enabled: Boolean(linkedPreparation?.receipt_id),
    refetchInterval: (query) => {
      if (query.state.error) return false;
      const state = query.state.data?.receipt?.state;
      return state === "RECEIPT_STATE_SUCCEEDED" ||
        [
          "RECEIPT_STATE_FAILED",
          "RECEIPT_STATE_DEGRADED",
          "RECEIPT_STATE_CANCELLED",
          "RECEIPT_STATE_SUPERSEDED",
        ].includes(state ?? "")
        ? false
        : 3000;
    },
  });
  const qualification = qualificationQuery.data?.receipt;
  const candidateSourceRevision =
    intent?.candidate_commit ??
    release.candidate?.source_revision ??
    release.git_commit_hash;
  const profile = useQuery({
    queryKey: ["profile", release.profile_id],
    queryFn: () => getProfile(release.profile_id),
    retry: false,
    enabled: Boolean(release.profile_id),
  });
  const scenario = profile.data?.scenario ?? "";
  const candidateList = useQuery({
    queryKey: ["cloud-candidate-releases", candidateSourceRevision],
    queryFn: () => listCloudCandidateReleases(candidateSourceRevision),
    retry: false,
    enabled: Boolean(candidateSourceRevision && intent),
  });
  const deploymentList = useQuery({
    queryKey: ["cloud-deployments", scenario],
    queryFn: () => listCloudDeployments(scenario),
    retry: false,
    enabled: Boolean(scenario),
  });
  const boundDeploymentId = release.destination_revision?.destination_id ?? "";
  const selectedDeployment = deploymentList.data?.deployments?.find(
    (deployment) =>
      deployment.scenario_id === scenario &&
      deployment.deployment_id === boundDeploymentId,
  );
  const intentTargets = intent?.targets?.map((target) => target.id) ?? [];
  const eligibleCandidates =
    candidateList.data?.candidates?.filter(
      (candidate) =>
        candidate.complete &&
        candidate.scenario_id === scenario &&
        candidate.source_snapshot === "pinned-git-commit" &&
        candidate.goos === "linux" &&
        candidate.goarch === "amd64" &&
        candidate.source_commit === candidateSourceRevision &&
        candidate.release_digest === intent?.source_release_digest,
    ) ?? [];
  const destinationRevisionId =
    release.destination_revision_id ??
    release.destination_revision?.destination_revision_id ??
    "";
  const authorizationEpoch = String(
    release.authorization_epoch ?? release.review_binding?.authorization_epoch ?? "",
  );
  const receiptIdentity = qualification?.release_qualification;
  const receiptS2D = qualification?.s2d_candidate_artifact;
  const receiptS2DIdentity = receiptS2D?.qualification;
  const receiptMatchesIntent = Boolean(
    linkedPreparation &&
      intent &&
      intentRecord?.candidate_intent_id === linkedPreparation.candidate_intent_id &&
      qualification?.receipt_id === linkedPreparation.receipt_id &&
      qualification?.state === "RECEIPT_STATE_SUCCEEDED" &&
      linkedPreparation.candidate_id &&
      linkedPreparation.artifact_manifest_digest &&
      intent.profile_id === release.profile_id &&
      intent.scenario === scenario &&
      intent.candidate_commit === candidateSourceRevision &&
      intent.destination_revision_id === destinationRevisionId &&
      intent.channel === (release.destination_revision?.channel ?? release.channel) &&
      String(intent.authorization_epoch) === authorizationEpoch &&
      intent.profile_revision === preparationContext.data?.profile_revision &&
      intent.policy_version === preparationContext.data?.policy_version &&
      intent.policy_digest === preparationContext.data?.policy_digest &&
      intent.expected_linux_signer_ref === preparationContext.data?.linux_signer_ref &&
      receiptIdentity?.scenario === intent.scenario &&
      receiptIdentity.profile_id === intent.profile_id &&
      receiptIdentity.candidate_commit === intent.candidate_commit &&
      receiptIdentity.artifact_digest === linkedPreparation.artifact_manifest_digest &&
      receiptIdentity.candidate_id === linkedPreparation.candidate_id &&
      receiptIdentity.destination_revision_id === intent.destination_revision_id &&
      receiptIdentity.channel === intent.channel &&
      receiptIdentity.policy_version === intent.policy_version &&
      String(receiptIdentity.authorization_epoch) ===
        String(intent.authorization_epoch) &&
      receiptIdentity.targets?.length === intentTargets.length &&
      intentTargets.every((target) => receiptIdentity.targets.includes(target)) &&
      receiptS2D?.source_release_digest === intent.source_release_digest &&
      receiptS2D.target === intentTargets[0] &&
      receiptS2DIdentity?.scenario === intent.scenario &&
      receiptS2DIdentity.profile_id === intent.profile_id &&
      receiptS2DIdentity.candidate_commit === intent.candidate_commit &&
      receiptS2DIdentity.artifact_manifest_digest ===
        linkedPreparation.artifact_manifest_digest &&
      receiptS2DIdentity.candidate_id === linkedPreparation.candidate_id &&
      receiptS2DIdentity.destination_revision_id === intent.destination_revision_id &&
      receiptS2DIdentity.channel === intent.channel &&
      receiptS2DIdentity.policy_version === intent.policy_version &&
      String(receiptS2DIdentity.authorization_epoch) ===
        String(intent.authorization_epoch),
  );
  const exactSourceAvailable = Boolean(
    intent &&
      candidateList.data?.source_dirty === false &&
      candidateList.data.source_commit === candidateSourceRevision &&
      eligibleCandidates.some(
        (candidate) => candidate.release_digest === intent.source_release_digest,
      ),
  );
  const destinationReady = provisioning
    ? deploymentList.data?.scenario_id === scenario &&
      !deploymentList.data.deployments?.some((d) => d.environment === "staging")
    : !!selectedDeployment;
  const checking =
    qualificationQuery.isLoading ||
    (!!qualification &&
      ![
        "RECEIPT_STATE_SUCCEEDED",
        "RECEIPT_STATE_FAILED",
        "RECEIPT_STATE_DEGRADED",
        "RECEIPT_STATE_CANCELLED",
        "RECEIPT_STATE_SUPERSEDED",
      ].includes(qualification.state));

  const reads = [
    { title: "the selected build", query: candidateIntentQuery },
    { title: "the signing identity and policy", query: preparationContext },
    { title: "the Test Genie receipt", query: qualificationQuery },
    { title: "the deployment profile", query: profile },
    { title: "the pinned releases", query: candidateList },
    { title: "the cloud deployments", query: deploymentList },
  ];
  const failed = reads.find((item) => item.query.error);
  const loading = reads.some((item) => item.query.isFetching);
  const fresh = !failed && !loading;
  function blocker() {
    if (!fresh) return "";
    if (!scenario)
      return "Select a profile with a registered app before checking its cloud deployment.";
    if (!destinationReady)
      return provisioning
        ? "A staging deployment may already exist. Check the cloud destinations before ordering another server."
        : "This release does not match an S2C deployment for this app. Choose an existing destination before preparing the update.";
    if (!linkedPreparation || checking) return "";
    if (!receiptMatchesIntent)
      return "This is not a succeeded receipt bound to this exact candidate. Run the journey checks for the selected build, profile and destination.";
    if (!exactSourceAvailable)
      return "The pinned Linux source is missing or has changed. Prepare a clean build for this app and commit.";
    return "";
  }
  return {
    intent,
    scenario,
    receiptMatchesIntent,
    intentTargets,
    exactSourceAvailable,
    fresh,
    destinationReady,
    selectedDeployment,
    preparationContext,
    profile,
    eligibleCandidates,
    candidateSourceRevision,
    destinationRevisionId,
    checking,
    boundDeploymentId,
    qualification,
    loading,
    problem: blocker(),
    error: failed && {
      title: failed.title,
      error: failed.query.error,
      retry: () => failed.query.refetch(),
    },
  };
}
