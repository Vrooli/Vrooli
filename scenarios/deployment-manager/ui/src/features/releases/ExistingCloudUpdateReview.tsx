import { useEffect, useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { create } from "@bufbuild/protobuf";
import { useNavigate, useSearchParams } from "react-router-dom";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@vrooli/react-component-library/Card/1";
import { Button } from "@vrooli/react-component-library/Button/2";
import { readinessApi } from "../../api/readiness";
import { getCandidateIntent, getCandidatePreparationContext, getCandidateQualification, getProfile, listCloudCandidateReleases, listCloudDeployments, startRelease } from "../../lib/api";
import { ReviewIdentitySchema } from "@vrooli/proto-types/deployment-manager/v1/readiness/readiness_pb";
import type { Release } from "../../lib/api";
import { getErrorMessage } from "../../lib/utils";
import { candidatePreparationLinkEvent, candidatePreparationLinkFromSearchParams, hasCandidatePreparationSearchParams, readCandidatePreparationLink, writeCandidatePreparationLinkToSearchParams } from "./candidatePreparationLink";

type Preview = {
  candidate_id?: unknown;
  candidate_release_digest?: unknown;
  candidate_source_revision?: unknown;
  candidate_source_dirty?: unknown;
  candidate_trust_mode?: unknown;
  candidate_signer_key_id?: unknown;
  deployment_id?: unknown;
  target_id?: unknown;
  plan_digest?: unknown;
  target_fingerprint?: unknown;
  deployment_fence?: unknown;
  current_bundle_sha256?: unknown;
  current_release_digest?: unknown;
  candidate_manifest_digest?: unknown;
  candidate_bundle_sha256?: unknown;
  candidate_bundle_size_bytes?: unknown;
  change_summary?: unknown;
  data_compatibility?: unknown;
  data_compatibility_evidence?: unknown;
  data_effects?: unknown;
  downtime_summary?: unknown;
  recovery_summary?: unknown;
  current_deployment_observed_at?: unknown;
};
const display = (value: unknown) => typeof value === "string" ? value : value == null ? "unavailable" : JSON.stringify(value);

export function ExistingCloudUpdateReview({ release }: { release: Release }) {
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const [dataCompatibility, setDataCompatibility] = useState("");
  const [preparedReview, setPreparedReview] = useState<Awaited<ReturnType<typeof readinessApi.prepareReview>> | null>(null);
  const [preparationLink, setPreparationLink] = useState(() => readCandidatePreparationLink(release.profile_id));
  const linkedPreparation = hasCandidatePreparationSearchParams(searchParams)
    ? candidatePreparationLinkFromSearchParams(searchParams)
    : preparationLink;
  const reviewKey = searchParams.get("readiness_review_key") ?? "";
  const persistedReviewQuery = useQuery({
    queryKey: ["readiness-review", reviewKey],
    queryFn: () => readinessApi.getReview(reviewKey),
    enabled: Boolean(reviewKey),
  });
  const review = persistedReviewQuery.data ?? preparedReview;
  const evidence = review?.evidence?.find((item) => item.criterionId === "existing-cloud-update-preview");
  const parsedPreview = (() => {
    if (typeof evidence?.detail !== "string") return null;
    try { return JSON.parse(evidence.detail) as Preview; } catch { return null; }
  })();
  const clearPreparedReview = () => {
    setPreparedReview(null);
    setSearchParams((current) => {
      const next = new URLSearchParams(current);
      next.delete("readiness_review_key");
      return next;
    }, { replace: true });
  };
  useEffect(() => {
    const refresh = (event: Event) => {
      const profileId = (event as CustomEvent<{ profile_id?: string }>).detail?.profile_id;
      if (profileId === release.profile_id) setPreparationLink(readCandidatePreparationLink(release.profile_id));
    };
    window.addEventListener(candidatePreparationLinkEvent, refresh);
    return () => window.removeEventListener(candidatePreparationLinkEvent, refresh);
  }, [release.profile_id]);
  useEffect(() => setPreparedReview(null), [linkedPreparation?.candidate_intent_id, reviewKey]);
  const candidateIntentQuery = useQuery({
    queryKey: ["candidate-intent", linkedPreparation?.candidate_intent_id],
    queryFn: () => getCandidateIntent(linkedPreparation?.candidate_intent_id ?? ""),
    enabled: Boolean(linkedPreparation?.candidate_intent_id),
  });
  const intentRecord = candidateIntentQuery.data?.candidate_intent;
  const intent = intentRecord?.intent;
  const preparationContext = useQuery({
    queryKey: ["candidate-preparation-context", release.profile_id],
    queryFn: () => getCandidatePreparationContext(release.profile_id),
    enabled: Boolean(release.profile_id && linkedPreparation),
  });
  const qualificationQuery = useQuery({
    queryKey: ["candidate-qualification", linkedPreparation?.receipt_id],
    queryFn: () => getCandidateQualification(linkedPreparation?.receipt_id ?? ""),
    enabled: Boolean(linkedPreparation?.receipt_id),
    refetchInterval: (query) => {
      const state = query.state.data?.receipt?.state;
      return state === "RECEIPT_STATE_SUCCEEDED" || ["RECEIPT_STATE_FAILED", "RECEIPT_STATE_DEGRADED", "RECEIPT_STATE_CANCELLED", "RECEIPT_STATE_SUPERSEDED"].includes(state ?? "") ? false : 3000;
    },
  });
  const qualification = qualificationQuery.data?.receipt;
  const candidateSourceRevision = intent?.candidate_commit ?? release.candidate?.source_revision ?? release.git_commit_hash;
  const profile = useQuery({
    queryKey: ["profile", release.profile_id],
    queryFn: () => getProfile(release.profile_id),
    enabled: Boolean(release.profile_id),
  });
  const scenario = profile.data?.scenario ?? "";
  const candidateList = useQuery({
    queryKey: ["cloud-candidate-releases", candidateSourceRevision],
    queryFn: () => listCloudCandidateReleases(candidateSourceRevision),
    enabled: Boolean(candidateSourceRevision && intent),
  });
  const deploymentList = useQuery({
    queryKey: ["cloud-deployments", scenario],
    queryFn: () => listCloudDeployments(scenario),
    enabled: Boolean(scenario),
  });
  const boundDeploymentId = release.destination_revision?.destination_id ?? "";
  const selectedDeployment = deploymentList.data?.deployments.find((deployment) => deployment.deployment_id === boundDeploymentId);
  const intentTargets = intent?.targets?.map((target) => target.id) ?? [];
  const eligibleCandidates = candidateList.data?.candidates.filter((candidate) => candidate.complete && candidate.source_commit === candidateSourceRevision && candidate.release_digest === intent?.source_release_digest) ?? [];
  const destinationRevisionId = release.destination_revision_id ?? release.destination_revision?.destination_revision_id ?? "";
  const authorizationEpoch = String(release.authorization_epoch ?? release.review_binding?.authorization_epoch ?? "");
  const receiptIdentity = qualification?.release_qualification;
  const receiptS2D = qualification?.s2d_candidate_artifact;
  const receiptS2DIdentity = receiptS2D?.qualification;
  const receiptMatchesIntent = Boolean(linkedPreparation && intent && intentRecord?.candidate_intent_id === linkedPreparation.candidate_intent_id && qualification?.receipt_id === linkedPreparation.receipt_id && qualification?.state === "RECEIPT_STATE_SUCCEEDED" &&
    linkedPreparation.candidate_id && linkedPreparation.artifact_manifest_digest &&
    intent.profile_id === release.profile_id && intent.scenario === scenario &&
    intent.candidate_commit === candidateSourceRevision && intent.destination_revision_id === destinationRevisionId &&
    intent.channel === (release.destination_revision?.channel ?? release.channel) && String(intent.authorization_epoch) === authorizationEpoch &&
    intent.profile_revision === preparationContext.data?.profile_revision && intent.policy_version === preparationContext.data?.policy_version &&
    intent.policy_digest === preparationContext.data?.policy_digest && intent.expected_linux_signer_ref === preparationContext.data?.linux_signer_ref &&
    receiptIdentity?.scenario === intent.scenario && receiptIdentity.profile_id === intent.profile_id &&
    receiptIdentity.candidate_commit === intent.candidate_commit && receiptIdentity.artifact_digest === linkedPreparation.artifact_manifest_digest &&
    receiptIdentity.candidate_id === linkedPreparation.candidate_id && receiptIdentity.destination_revision_id === intent.destination_revision_id &&
    receiptIdentity.channel === intent.channel && receiptIdentity.policy_version === intent.policy_version &&
    String(receiptIdentity.authorization_epoch) === String(intent.authorization_epoch) &&
    receiptIdentity.targets.length === intentTargets.length && intentTargets.every((target) => receiptIdentity.targets.includes(target)) &&
    receiptS2D?.source_release_digest === intent.source_release_digest && receiptS2D.target === intentTargets[0] &&
    receiptS2DIdentity?.scenario === intent.scenario && receiptS2DIdentity.profile_id === intent.profile_id &&
    receiptS2DIdentity.candidate_commit === intent.candidate_commit && receiptS2DIdentity.artifact_manifest_digest === linkedPreparation.artifact_manifest_digest &&
    receiptS2DIdentity.candidate_id === linkedPreparation.candidate_id && receiptS2DIdentity.destination_revision_id === intent.destination_revision_id &&
    receiptS2DIdentity.channel === intent.channel && receiptS2DIdentity.policy_version === intent.policy_version &&
    String(receiptS2DIdentity.authorization_epoch) === String(intent.authorization_epoch));
  const exactSourceAvailable = Boolean(intent && candidateList.data?.source_dirty === false && eligibleCandidates.some((candidate) => candidate.release_digest === intent.source_release_digest));
  const canPrepareReview = Boolean(receiptMatchesIntent && exactSourceAvailable && selectedDeployment && scenario && dataCompatibility);
  const prepare = useMutation({
    mutationFn: () => {
      if (!canPrepareReview || !intent || !linkedPreparation) throw new Error("An exact succeeded Test Genie receipt, source release, candidate intent, and cloud destination binding are required");
      return readinessApi.prepareReview({
      scenario,
      profileId: release.profile_id,
      candidateCommit: intent?.candidate_commit ?? "",
      artifactDigest: linkedPreparation.artifact_manifest_digest,
      targets: intentTargets,
      channel: intent?.channel ?? "",
      policyVersion: intent?.policy_version ?? 0,
      deliverable: "cloud_update",
      trigger: "operator_review",
      candidateId: linkedPreparation.candidate_id,
      destinationRevisionId: intent?.destination_revision_id ?? "",
      authorizationEpoch: BigInt(intent?.authorization_epoch ?? 0),
      existingCloudUpdatePreview: {
        deploymentId: selectedDeployment?.deployment_id ?? "",
        targetId: selectedDeployment?.target_id ?? "",
        candidateReleaseDigest: intent?.source_release_digest ?? "",
        dataCompatibility,
      },
      });
    },
    onSuccess: (nextReview) => {
      setPreparedReview(nextReview);
      setSearchParams((current) => {
        const next = new URLSearchParams(current);
        if (linkedPreparation) writeCandidatePreparationLinkToSearchParams(next, linkedPreparation);
        next.set("readiness_review_key", nextReview.reviewKey);
        return next;
      }, { replace: true });
    },
  });
  const approve = useMutation({
    mutationFn: async () => {
      if (!receiptMatchesIntent || !exactSourceAvailable || !intent || !linkedPreparation) throw new Error("The exact successful Test Genie receipt no longer matches this candidate intent and cloud destination");
      if (!review?.identity || !review.reviewKey) throw new Error("Prepared review identity is unavailable");
      let approved = review;
      if (review.status !== "approved") {
        approved = await readinessApi.approveReview({ reviewKey: review.reviewKey, identity: create(ReviewIdentitySchema, review.identity) });
      }
      if (approved.status !== "approved") throw new Error("The exact cloud update review is not approved");
      setPreparedReview(approved);
      const planDigest = typeof parsedPreview?.plan_digest === "string" ? parsedPreview.plan_digest : "";
      const deploymentId = typeof parsedPreview?.deployment_id === "string" ? parsedPreview.deployment_id : "";
      const candidateId = linkedPreparation.candidate_id;
      const selectedDestinationRevisionId = intent?.destination_revision_id ?? "";
      const manifestDigest = linkedPreparation.artifact_manifest_digest;
      if (!planDigest || !deploymentId || !candidateId || !selectedDestinationRevisionId || !manifestDigest || !intent) {
        throw new Error("The approved review is missing exact candidate or destination identity");
      }
      const operation = await startRelease(release.profile_id, {
        channel: intent.channel,
        git_commit_hash: intent.candidate_commit,
        artifact_digest: manifestDigest,
        candidate_id: candidateId,
        destination_revision_id: selectedDestinationRevisionId,
        authorization_epoch: Number(intent.authorization_epoch),
        idempotency_key: `cloud-update:${release.id}:${planDigest}`,
        readiness_review_key: review.reviewKey,
        release_version: release.release_version,
        platforms: intentTargets,
        cloud_existing_deployment_id: deploymentId,
        cloud_target_id: selectedDeployment?.target_id ?? "",
        cloud_data_compatibility: dataCompatibility || (typeof parsedPreview?.data_compatibility === "string" ? parsedPreview.data_compatibility : ""),
        cloud_candidate_release_digest: intent.source_release_digest,
        cloud_candidate_source_revision: candidateSourceRevision,
        cloud_reviewed_plan_digest: planDigest,
        cloud_run_preflight: true,
      });
      if (!operation.operation_id) throw new Error("Deployment Manager did not return a durable operation ID");
      return {...operation,operation_id:operation.operation_id};
    },
    onSuccess: (operation) => navigate(`/releases/${encodeURIComponent(release.id)}?operation_id=${encodeURIComponent(operation.operation_id)}`),
  });
  if (release.destination_revision?.kind.toLowerCase() !== "cloud") return null;
  const reviewIdentityMatches = Boolean(review?.identity && linkedPreparation && intent &&
    review.identity.candidateId === linkedPreparation.candidate_id && review.identity.artifactDigest === linkedPreparation.artifact_manifest_digest &&
    review.identity.candidateCommit === intent.candidate_commit && review.identity.destinationRevisionId === intent.destination_revision_id &&
    review.identity.channel === intent.channel && review.identity.policyVersion === intent.policy_version &&
    String(review.identity.authorizationEpoch) === String(intent.authorization_epoch) &&
    review.identity.targets.length === intentTargets.length && intentTargets.every((target) => review.identity?.targets.includes(target)));
  const parsedPreviewMatches = Boolean(parsedPreview && linkedPreparation && intent && reviewIdentityMatches &&
    parsedPreview.candidate_id === linkedPreparation.candidate_id &&
    parsedPreview.candidate_release_digest === intent.source_release_digest &&
    parsedPreview.candidate_source_revision === intent.candidate_commit);
  return <Card aria-label="Existing cloud update readiness review">
    <CardHeader><CardTitle>Existing cloud update review</CardTitle><CardDescription>PrepareReview compiles and persists the owner preview. The final action authorizes and starts the resumable operation for that exact reviewed plan.</CardDescription></CardHeader>
    <CardContent className="space-y-4">
      <div className="grid gap-3 md:grid-cols-2">
        <div className="space-y-1 text-sm"><span className="text-slate-300">Immutable S2C source release from the candidate intent</span>
          <p className="break-all rounded border border-white/15 bg-slate-950 p-2"><code>{intent?.source_release_digest ?? "unavailable"}</code>{exactSourceAvailable ? " · clean and complete in S2C" : " · exact clean S2C release unavailable"}</p>
        </div>
        <div className="space-y-1 text-sm"><span className="text-slate-300">Bound existing cloud destination</span>
          {selectedDeployment ? <p className="rounded border border-white/15 bg-slate-950 p-2">{selectedDeployment.name || selectedDeployment.deployment_id} · {selectedDeployment.environment} · {selectedDeployment.status} · deployment <code>{selectedDeployment.deployment_id}</code> · target <code>{selectedDeployment.target_id}</code></p> : <p className="rounded border border-amber-500/30 bg-amber-500/5 p-2 text-amber-200">The release destination {boundDeploymentId || "is not set"} is not present in S2C’s inventory for {scenario || "the profile scenario"}.</p>}
        </div>
        <label className="space-y-1 text-sm">Data compatibility declaration <input className="w-full rounded border border-white/15 bg-slate-950 p-2" value={dataCompatibility || (typeof parsedPreview?.data_compatibility === "string" ? parsedPreview.data_compatibility : "")} onChange={(e) => { clearPreparedReview(); setDataCompatibility(e.target.value); }} required /></label>
      </div>
      {!linkedPreparation && <p role="alert" className="text-amber-200">Prepare and qualify a signed candidate in this profile’s candidate preparation panel before creating a cloud update preview.</p>}
      {candidateIntentQuery.error && <p role="alert" className="text-amber-200">The candidate intent could not be read from Deployment Manager: {getErrorMessage(candidateIntentQuery.error)}</p>}
      {intent && (intent.destination_revision_id !== destinationRevisionId || String(intent.authorization_epoch) !== authorizationEpoch || intent.channel !== (release.destination_revision?.channel ?? release.channel)) && <p role="alert" className="text-amber-200">The candidate intent’s immutable destination, channel, or authorization epoch does not match this Cloud release.</p>}
      {preparationContext.error && <p role="alert" className="text-amber-200">The current profile policy and signing identity could not be revalidated: {getErrorMessage(preparationContext.error)}</p>}
      {linkedPreparation && !receiptMatchesIntent && !qualificationQuery.isLoading && !qualificationQuery.error && <p role="alert" className="text-amber-200">The Test Genie receipt is not a succeeded receipt bound to this exact candidate, manifest, intent, source release, profile, destination, channel, policy, and epoch.</p>}
      {qualificationQuery.error && <p role="alert" className="text-amber-200">The durable Test Genie receipt could not be read: {getErrorMessage(qualificationQuery.error)}</p>}
      {persistedReviewQuery.error && <p role="alert" className="text-amber-200">The durable readiness review could not be reloaded: {getErrorMessage(persistedReviewQuery.error)}</p>}
      {qualification && <p className={receiptMatchesIntent ? "text-emerald-200" : "text-amber-200"}>Test Genie receipt <code>{qualification.receipt_id}</code>: {qualification.state} · {qualification.detail}</p>}
      {candidateList.isLoading && <p className="text-sm text-slate-400">Loading clean S2C releases for the exact candidate source revision…</p>}
      {candidateList.error && <p role="alert" className="text-amber-200">S2C candidate releases could not be loaded: {getErrorMessage(candidateList.error)}</p>}
      {profile.isLoading && <p className="text-sm text-slate-400">Loading the deployment profile’s canonical scenario…</p>}
      {profile.error && <p role="alert" className="text-amber-200">The deployment profile could not be loaded: {getErrorMessage(profile.error)}</p>}
      {!profile.isLoading && !profile.error && !scenario && <p role="alert" className="text-amber-200">The deployment profile has no canonical scenario. An exact S2C destination cannot be selected.</p>}
      {deploymentList.isLoading && <p className="text-sm text-slate-400">Loading exact deployment and target identities from S2C…</p>}
      {deploymentList.error && <p role="alert" className="text-amber-200">S2C deployments could not be loaded: {getErrorMessage(deploymentList.error)}. The read-only service identity may need to be provisioned.</p>}
      {!deploymentList.isLoading && !deploymentList.error && deploymentList.data?.deployments.length === 0 && <p role="alert" className="text-amber-200">S2C returned no deployments for this scenario. An exact destination is required before previewing.</p>}
      {!deploymentList.isLoading && !deploymentList.error && deploymentList.data?.deployments.length && !selectedDeployment && <p role="alert" className="text-amber-200">The release’s bound destination does not match an S2C deployment for this scenario. Rebind the release destination before previewing an update.</p>}
      {!candidateList.isLoading && !candidateList.error && eligibleCandidates.length === 0 && <p role="alert" className="text-amber-200">No complete clean S2C release matches this candidate source revision. Build and store that exact revision before previewing an update.</p>}
      {!intentTargets.length && <p role="alert" className="text-amber-200">The candidate intent has no bound typed targets. Prepare a canonical candidate identity first.</p>}
      <div className="flex flex-wrap gap-2"><Button disabled={prepare.isPending || !canPrepareReview || !exactSourceAvailable} onClick={() => { clearPreparedReview(); prepare.mutate(); }} variant="primary" size="lg" shape="pill">{prepare.isPending ? "Preparing preview…" : "Prepare exact preview"}</Button></div>
      {prepare.error && <p role="alert" className="text-red-200">{getErrorMessage(prepare.error)}</p>}
      {review && <section aria-label="Persisted cloud update preview" className="space-y-3 rounded border border-cyan-500/30 bg-cyan-500/5 p-4">
        <h3 className="font-semibold text-cyan-100">Persisted preview · review {review.reviewKey}</h3>
        {!parsedPreview ? <p role="alert" className="text-amber-200">The persisted owner preview evidence is missing or unreadable. Approval is disabled.</p> : !parsedPreviewMatches ? <p role="alert" className="text-amber-200">The persisted cloud preview or readiness identity does not match the prepared candidate ID and AppImage manifest, exact S2C source release, and source commit. Approval is disabled.</p> : <>
          <div className="grid gap-3 text-sm sm:grid-cols-2">
            <section role="group" aria-label="Candidate identity" className="min-w-0 space-y-1 rounded border border-white/10 p-3">
              <h4 className="font-medium text-cyan-100">Candidate</h4>
              <p className="break-words">ID <code>{display(parsedPreview.candidate_id)}</code></p>
              <p className="break-words">Source revision <code>{display(parsedPreview.candidate_source_revision)}</code> · dirty {display(parsedPreview.candidate_source_dirty)}</p>
              <p className="break-words">Change: {display(parsedPreview.change_summary)}</p>
            </section>
            <section role="group" aria-label="Destination identity" className="min-w-0 space-y-1 rounded border border-white/10 p-3">
              <h4 className="font-medium text-cyan-100">Destination</h4>
              <p className="break-words">Deployment <code>{display(parsedPreview.deployment_id)}</code></p>
              <p className="break-words">Target <code>{display(parsedPreview.target_id)}</code></p>
              <p className="break-words text-slate-300">{selectedDeployment?.name || selectedDeployment?.environment || "Existing cloud target"}</p>
            </section>
            <section role="group" aria-label="Data change and compatibility" className="min-w-0 space-y-1 rounded border border-white/10 p-3 sm:col-span-2">
              <h4 className="font-medium text-cyan-100">Data change</h4>
              <p>Compatibility: {display(parsedPreview.data_compatibility)}</p>
              <p className="break-words">Evidence: {display(parsedPreview.data_compatibility_evidence)}</p>
              <p className="break-words">Effects: {display(parsedPreview.data_effects)}</p>
            </section>
            <section role="group" aria-label="Expected interruption" className="min-w-0 space-y-1 rounded border border-white/10 p-3">
              <h4 className="font-medium text-cyan-100">Expected interruption</h4>
              <p className="break-words">{display(parsedPreview.downtime_summary)}</p>
            </section>
            <section role="group" aria-label="Recovery plan" className="min-w-0 space-y-1 rounded border border-white/10 p-3">
              <h4 className="font-medium text-cyan-100">Recovery plan</h4>
              <p className="break-words">{display(parsedPreview.recovery_summary)}</p>
            </section>
            <section role="group" aria-label="Recorded serving baseline" className="min-w-0 space-y-1 rounded border border-amber-500/20 bg-amber-500/5 p-3 sm:col-span-2">
              <h4 className="font-medium text-amber-100">Last recorded serving baseline</h4>
              <p className="break-words">Release <code>{display(parsedPreview.current_release_digest)}</code></p>
              <p className="break-words">Bundle <code>{display(parsedPreview.current_bundle_sha256)}</code></p>
              <p className="break-words text-amber-100">Recorded {display(parsedPreview.current_deployment_observed_at)} · deployment record only; not a live target observation.</p>
            </section>
          </div>
          <details className="rounded border border-white/10 p-3 text-sm"><summary className="cursor-pointer text-cyan-100">Exact release and plan identities</summary>
            <dl className="mt-3 grid gap-2 text-xs sm:grid-cols-2">
              <div><dt className="text-slate-400">Immutable candidate release</dt><dd className="break-all"><code>{display(parsedPreview.candidate_release_digest)}</code></dd></div>
              <div><dt className="text-slate-400">Trust mode / signer key</dt><dd className="break-all"><code>{display(parsedPreview.candidate_trust_mode)} / {display(parsedPreview.candidate_signer_key_id)}</code></dd></div>
              <div><dt className="text-slate-400">Candidate manifest / bundle</dt><dd className="break-all"><code>{display(parsedPreview.candidate_manifest_digest)} / {display(parsedPreview.candidate_bundle_sha256)} ({display(parsedPreview.candidate_bundle_size_bytes)} bytes)</code></dd></div>
              <div><dt className="text-slate-400">Target fingerprint / deployment fence</dt><dd className="break-all"><code>{display(parsedPreview.target_fingerprint)} / {display(parsedPreview.deployment_fence)}</code></dd></div>
              <div><dt className="text-slate-400">Plan digest</dt><dd className="break-all"><code>{display(parsedPreview.plan_digest)}</code></dd></div>
            </dl>
            <pre className="mt-3 max-h-72 overflow-auto whitespace-pre-wrap break-all text-xs text-slate-300">{JSON.stringify(parsedPreview, null, 2)}</pre>
          </details>
          <p className="text-xs text-amber-200">S2C verifies the selected immutable source release and reads the target’s active release pointer and bundle hash. The succeeded Test Genie receipt separately proves customer journey qualification for the exact signed AppImage. Data compatibility is the caller’s declaration; the preview does not independently prove compatibility. Editing any review input clears this preview and requires a new one.</p>
          <Button disabled={approve.isPending || !receiptMatchesIntent || !parsedPreviewMatches} onClick={() => approve.mutate()} variant="primary" size="lg" shape="pill">{approve.isPending ? "Authorizing and starting…" : "Authorize and start this exact update"}</Button>
          {approve.error && <p role="alert" className="text-red-200">{getErrorMessage(approve.error)}</p>}
        </>}
      </section>}
    </CardContent>
  </Card>;
}
