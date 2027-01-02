import { useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { create, equals } from "@bufbuild/protobuf";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { Hold } from "../../nashira/Hold";
import { Retry, Waiting } from "../../nashira/feedback";
import { readyForApproval } from "../../nashira/checkResults";
import { ReviewScope } from "./ReviewScope";
import { useReviewScope } from "./useReviewScope";
import { words } from "./releaseFormat";
import { operatorApi } from "../../api/operator";

import { readinessApi } from "../../api/readiness";
import { startRelease } from "../../lib/api";
import { useQualifiedCloudBuild, type ReviewSource } from "./useQualifiedCloudBuild";
import { ReviewIdentitySchema } from "@vrooli/proto-types/deployment-manager/v1/readiness/readiness_pb";

import { getErrorMessage } from "../../lib/utils";
import {
  candidatePreparationLinkEvent,
  candidatePreparationLinkFromSearchParams,
  hasCandidatePreparationSearchParams,
  readCandidatePreparationLink,
  writeCandidatePreparationLinkToSearchParams,
} from "./candidatePreparationLink";

import { CloudUpdatePreview, type Preview } from "./CloudUpdatePreview";

const display = (value: unknown) =>
  typeof value === "string"
    ? value
    : value == null
      ? "unavailable"
      : JSON.stringify(value);

function previewEvidence(review: Awaited<ReturnType<typeof readinessApi.getReview>>) {
  return review.evidence?.find(
    (item) => (item.criterionId ?? item.criterion_id) === "existing-cloud-update-preview",
  );
}

export function ExistingCloudUpdateReview({
  release,
  acquireRegion = "",
}: {
  release: ReviewSource;
  acquireRegion?: string;
}) {
  const cache = useQueryClient();
  const provisioning =
    release.destination_revision?.kind === "cloud-provision" &&
    release.profile_id === "web-console/staging" &&
    ["nbg1", "fsn1"].includes(acquireRegion) &&
    release.destination_revision.destination_id === "staging.vrooli.com/" + acquireRegion;

  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const [dataCompatibility, setDataCompatibility] = useState("");
  const [preparedReview, setPreparedReview] = useState<Awaited<
    ReturnType<typeof readinessApi.prepareReview>
  > | null>(null);
  const [preparationLink, setPreparationLink] = useState(() =>
    readCandidatePreparationLink(release.profile_id),
  );
  const linkedPreparation = hasCandidatePreparationSearchParams(searchParams)
    ? candidatePreparationLinkFromSearchParams(searchParams)
    : preparationLink;
  const reviewKey = searchParams.get("readiness_review_key") ?? "";
  const persistedReviewQuery = useQuery({
    queryKey: ["review", release.profile_id, reviewKey],
    queryFn: () => readinessApi.getReview(reviewKey),
    retry: false,
    refetchInterval: (query) =>
      query.state.data?.status === "collecting" && !query.state.error ? 6000 : false,
    enabled: Boolean(reviewKey),
  });
  const review = persistedReviewQuery.data ?? preparedReview;
  const evidence = review ? previewEvidence(review) : undefined;
  const parsedPreview = (() => {
    if (typeof evidence?.detail !== "string") return null;
    try {
      return JSON.parse(evidence.detail) as Preview;
    } catch {
      return null;
    }
  })();
  const clearPreparedReview = () => {
    setPreparedReview(null);
    setSearchParams(
      (current) => {
        const next = new URLSearchParams(current);
        next.delete("readiness_review_key");
        return next;
      },
      { replace: true },
    );
  };
  useEffect(() => {
    const refresh = (event: Event) => {
      const profileId = (event as CustomEvent<{ profile_id?: string }>).detail
        ?.profile_id;
      if (profileId === release.profile_id)
        setPreparationLink(readCandidatePreparationLink(release.profile_id));
    };
    window.addEventListener(candidatePreparationLinkEvent, refresh);
    return () => window.removeEventListener(candidatePreparationLinkEvent, refresh);
  }, [release.profile_id]);
  useEffect(
    () => setPreparedReview(null),
    [linkedPreparation?.candidate_intent_id, reviewKey],
  );
  const build = useQualifiedCloudBuild(release, linkedPreparation, provisioning);
  const {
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
  } = build;
  const scope = useReviewScope(
    receiptMatchesIntent && linkedPreparation && intent
      ? {
          scenario,
          profileId: release.profile_id,
          candidateCommit: intent.candidate_commit,
          artifactDigest: linkedPreparation.artifact_manifest_digest,
          targets: intentTargets,
          channel: intent.channel,
          policyVersion: intent.policy_version,
          candidateId: linkedPreparation.candidate_id,
          destinationRevisionId: intent.destination_revision_id,
          authorizationEpoch: BigInt(intent.authorization_epoch),
        }
      : null,
  );
  const compatibility =
    dataCompatibility ||
    (typeof parsedPreview?.data_compatibility === "string"
      ? parsedPreview.data_compatibility
      : "");
  const canPrepareReview = Boolean(
    fresh &&
      receiptMatchesIntent &&
      exactSourceAvailable &&
      destinationReady &&
      !persistedReviewQuery.isFetching &&
      !persistedReviewQuery.error &&
      scenario &&
      scope.complete &&
      (provisioning || compatibility.trim()),
  );
  const prepare = useMutation({
    mutationFn: () => {
      if (!canPrepareReview || !intent || !linkedPreparation || !scope.identity)
        throw new Error(
          "An exact succeeded Test Genie receipt, source release, candidate intent, and cloud destination binding are required",
        );
      return readinessApi.prepareReview({
        ...scope.identity,
        facts: scope.facts,
        deliverable: provisioning ? "cloud_deploy" : "cloud_update",
        trigger: "operator_review",
        existingCloudUpdatePreview: provisioning
          ? undefined
          : {
              deploymentId: selectedDeployment?.deployment_id ?? "",
              targetId: selectedDeployment?.target_id ?? "",
              candidateReleaseDigest: intent?.source_release_digest ?? "",
              dataCompatibility: compatibility,
            },
      });
    },
    onSuccess: (nextReview) => {
      setPreparedReview(nextReview);
      cache.setQueryData(
        ["review", release.profile_id, nextReview.reviewKey],
        nextReview,
      );
      void cache.invalidateQueries({
        queryKey: ["reviews", scenario, release.profile_id],
      });
      setSearchParams(
        (current) => {
          const next = new URLSearchParams(current);
          if (linkedPreparation)
            writeCandidatePreparationLinkToSearchParams(next, linkedPreparation);
          next.set("readiness_review_key", nextReview.reviewKey);
          return next;
        },
        { replace: true },
      );
    },
  });
  const approve = useMutation({
    mutationFn: async () => {
      if (
        !canLaunch ||
        !receiptMatchesIntent ||
        !exactSourceAvailable ||
        !intent ||
        !linkedPreparation
      )
        throw new Error(
          "The exact successful Test Genie receipt no longer matches this candidate intent and cloud destination",
        );
      if (!review?.identity || !review.reviewKey)
        throw new Error("Prepared review identity is unavailable");
      const latest = await readinessApi.getReview(review.reviewKey);
      if (
        !latest.identity ||
        latest.reviewKey !== review.reviewKey ||
        !equals(
          ReviewIdentitySchema,
          create(ReviewIdentitySchema, latest.identity),
          create(ReviewIdentitySchema, review.identity),
        )
      ) {
        throw new Error(
          "The saved review no longer matches this build. Check the selected release again.",
        );
      }
      cache.setQueryData(["review", release.profile_id, latest.reviewKey], latest);
      if (
        !readyForApproval(latest, Date.now()) ||
        !scope.matchesReview(latest.facts) ||
        (!provisioning && previewEvidence(latest)?.detail !== evidence?.detail)
      )
        throw new Error(
          "The checks or release details changed. Review the latest results before continuing.",
        );
      let manifest = "";
      if (provisioning) {
        const version = preparationContext.data?.profile_version;
        if (
          !version ||
          version !== profile.data?.version ||
          !eligibleCandidates[0]?.bundle_sha256
        )
          throw new Error("The staging binding or bundle needs a fresh review.");
        const result = await operatorApi.prepareCloudDestination({
          profileId: release.profile_id,
          expectedProfileVersion: version,
          environment: "staging",
          acquireRegion,
        });
        if (
          result.destination?.destinationRevisionId !== destinationRevisionId ||
          !result.cloudManifestJson
        )
          throw new Error(
            "The approved staging template has changed. Prepare another review.",
          );
        manifest = result.cloudManifestJson;
      }
      let approved = latest;
      if (latest.status !== "approved") {
        approved = await readinessApi.approveReview({
          reviewKey: review.reviewKey,
          identity: create(ReviewIdentitySchema, review.identity),
          actor: "workspace",
        });
      }
      if (
        approved.status !== "approved" ||
        !readyForApproval(approved, Date.now()) ||
        !scope.matchesReview(approved.facts) ||
        (!provisioning && previewEvidence(approved)?.detail !== evidence?.detail) ||
        approved.reviewKey !== review.reviewKey ||
        !approved.identity ||
        !equals(
          ReviewIdentitySchema,
          create(ReviewIdentitySchema, approved.identity),
          create(ReviewIdentitySchema, review.identity),
        )
      )
        throw new Error("The exact cloud update review is not approved");
      setPreparedReview(approved);
      cache.setQueryData(["review", release.profile_id, approved.reviewKey], approved);
      const planDigest =
        typeof parsedPreview?.plan_digest === "string" ? parsedPreview.plan_digest : "";
      const deploymentId =
        typeof parsedPreview?.deployment_id === "string"
          ? parsedPreview.deployment_id
          : "";
      const candidateId = linkedPreparation.candidate_id;
      const selectedDestinationRevisionId = intent?.destination_revision_id ?? "";
      const manifestDigest = linkedPreparation.artifact_manifest_digest;
      if (
        (!provisioning && (!planDigest || !deploymentId)) ||
        !candidateId ||
        !selectedDestinationRevisionId ||
        !manifestDigest ||
        !intent
      ) {
        throw new Error(
          "The approved review is missing exact candidate or destination identity",
        );
      }
      const operation = await startRelease(release.profile_id, {
        channel: intent.channel,
        git_commit_hash: intent.candidate_commit,
        artifact_digest: manifestDigest,
        candidate_id: candidateId,
        destination_revision_id: selectedDestinationRevisionId,
        authorization_epoch: Number(intent.authorization_epoch),
        idempotency_key: provisioning
          ? `cloud-provision:web-console/staging:${review.reviewKey}`
          : `cloud-update:${release.id}:${planDigest}`,
        readiness_review_key: review.reviewKey,
        release_version: release.release_version,
        platforms: intentTargets,
        cloud_qualification_receipt_id: linkedPreparation.receipt_id,
        ...(provisioning
          ? {
              cloud_manifest: manifest,
              cloud_acquire_compute: true,
              cloud_acquire_region: acquireRegion,
              cloud_deployment_name: "Web Console staging",
              cloud_bundle_sha256: eligibleCandidates[0]?.bundle_sha256,
            }
          : {
              cloud_existing_deployment_id: deploymentId,
              cloud_target_id: selectedDeployment?.target_id ?? "",
              cloud_data_compatibility: compatibility,
              cloud_candidate_release_digest: intent.source_release_digest,
              cloud_candidate_source_revision: candidateSourceRevision,
              cloud_reviewed_plan_digest: planDigest,
            }),
        cloud_run_preflight: true,
      });
      if (!operation.operation_id)
        throw new Error("Deployment Manager did not return a durable operation ID");
      return { ...operation, operation_id: operation.operation_id };
    },
    onSuccess: (operation) => {
      void cache.invalidateQueries({
        queryKey: ["cloud-operations", release.profile_id],
      });
      const next = new URLSearchParams({
        page: "cloud",
        app: scenario,
        profile: release.profile_id,
        operation_id: operation.operation_id,
        environment: selectedDeployment?.environment || "staging",
      });
      if (selectedDeployment) next.set("deployment", selectedDeployment.deployment_id);
      navigate({ pathname: "/", search: next.toString() });
    },
  });
  if (!provisioning && release.destination_revision?.kind.toLowerCase() !== "cloud")
    return null;
  const reviewIdentityMatches = Boolean(
    review?.identity &&
      linkedPreparation &&
      intent &&
      review.identity.profileId === release.profile_id &&
      review.identity.scenario === scenario &&
      review.identity.candidateId === linkedPreparation.candidate_id &&
      review.identity.artifactDigest === linkedPreparation.artifact_manifest_digest &&
      review.identity.candidateCommit === intent.candidate_commit &&
      review.identity.destinationRevisionId === intent.destination_revision_id &&
      review.identity.channel === intent.channel &&
      review.identity.policyVersion === intent.policy_version &&
      String(review.identity.authorizationEpoch) === String(intent.authorization_epoch) &&
      review.identity.targets.length === intentTargets.length &&
      intentTargets.every((target) => review.identity?.targets.includes(target)),
  );
  const parsedPreviewMatches = Boolean(
    parsedPreview &&
      linkedPreparation &&
      intent &&
      reviewIdentityMatches &&
      parsedPreview.candidate_id === linkedPreparation.candidate_id &&
      parsedPreview.candidate_release_digest === intent.source_release_digest &&
      parsedPreview.candidate_source_revision === intent.candidate_commit &&
      parsedPreview.candidate_source_dirty === false &&
      parsedPreview.deployment_id === selectedDeployment?.deployment_id &&
      parsedPreview.target_id === selectedDeployment?.target_id &&
      parsedPreview.plan_digest &&
      parsedPreview.data_compatibility &&
      (!dataCompatibility || parsedPreview.data_compatibility === dataCompatibility),
  );
  const goalPending = !!review?.goalRef && !review.goalClosedAt;
  const evidencePending = !!review && !readyForApproval(review, Date.now());
  const scopeMatches = scope.matchesReview(review?.facts);
  const canLaunch = Boolean(
    !prepare.isPending &&
      scopeMatches &&
      !goalPending &&
      !evidencePending &&
      fresh &&
      receiptMatchesIntent &&
      exactSourceAvailable &&
      destinationReady &&
      reviewIdentityMatches &&
      reviewKey &&
      reviewKey === review?.reviewKey &&
      !persistedReviewQuery.error &&
      !persistedReviewQuery.isFetching &&
      ["approved", "agent_review"].includes(review.status) &&
      (provisioning ? eligibleCandidates[0]?.bundle_sha256 : parsedPreviewMatches),
  );
  return (
    <section
      className="cc-stack cc-review"
      aria-label="Existing cloud update readiness review"
    >
      {build.loading && !checking && (
        <Waiting>Confirming the build, profile and destination…</Waiting>
      )}
      {checking && !build.error && (
        <Waiting>Test Genie is checking the signed build…</Waiting>
      )}
      {persistedReviewQuery.isFetching && !review && !build.loading && (
        <Waiting>Checking saved evidence…</Waiting>
      )}
      {receiptMatchesIntent && (
        <p className="cc-success">Signed build passed customer journey checks</p>
      )}
      {intent && (
        <details>
          <summary>Build and destination</summary>
          <p>Source release</p>
          <code>{intent.source_release_digest}</code>
          {!provisioning && (
            <>
              <p>Bound existing cloud destination</p>
              <code>{boundDeploymentId}</code> ·{" "}
              <code>{selectedDeployment?.target_id}</code>
            </>
          )}
        </details>
      )}
      <ReviewScope
        scope={scope}
        disabled={prepare.isPending || approve.isPending}
        onChange={() => {
          setDataCompatibility(compatibility);
          clearPreparedReview();
        }}
      />
      {provisioning ? (
        <p>
          One Hetzner CX23 and IPv4 in {acquireRegion.toUpperCase()} · staging.vrooli.com
          · $7.09/month ceiling before tax · one hour requested
        </p>
      ) : (
        <label>
          Data compatibility declaration
          <select
            disabled={prepare.isPending || approve.isPending}
            value={compatibility}
            onChange={(e) => {
              clearPreparedReview();
              setDataCompatibility(e.target.value);
            }}
            required
          >
            <option value="">Choose a declaration</option>
            <option value="compatible">Compatible with the previous version</option>
            <option value="incompatible">Incompatible with the previous version</option>
          </select>
        </label>
      )}
      {!linkedPreparation && (
        <p>
          Build and check a signed candidate for this profile before preparing a preview.
        </p>
      )}
      {build.error?.error && (
        <Retry
          title={"Couldn’t read " + build.error.title}
          error={build.error.error}
          retry={() => void build.error?.retry()}
        />
      )}
      {persistedReviewQuery.error && (
        <Retry
          title="Couldn’t confirm the saved review"
          error={persistedReviewQuery.error}
          retry={() => void persistedReviewQuery.refetch()}
        />
      )}
      {build.problem && <p role="alert">{build.problem}</p>}
      {build.qualification && !checking && !receiptMatchesIntent && (
        <p>
          Test Genie receipt <code>{build.qualification.receipt_id}</code> ·{" "}
          {words(build.qualification.state)} · {build.qualification.detail}
        </p>
      )}
      {reviewIdentityMatches && review?.status === "approved" && (
        <p>Preparing another preview clears the previous approval for this build.</p>
      )}
      <div>
        <button
          className="b pri"
          disabled={
            approve.isPending ||
            prepare.isPending ||
            !canPrepareReview ||
            !exactSourceAvailable
          }
          onClick={() => {
            setDataCompatibility(compatibility);
            clearPreparedReview();
            prepare.mutate();
          }}
        >
          {prepare.isPending
            ? "Preparing preview…"
            : reviewIdentityMatches
              ? "Prepare another preview"
              : "Prepare exact preview"}
        </button>
      </div>
      {prepare.isPending && (
        <Waiting>Gathering readiness evidence and checking the destination…</Waiting>
      )}
      {prepare.error && <p role="alert">{getErrorMessage(prepare.error)}</p>}
      {review && (
        <section
          aria-label="Persisted cloud update preview"
          className="cc-stack cc-preview"
        >
          <h3>Readiness · {words(review.status)}</h3>
          {reviewIdentityMatches && (
            <>
              {goalPending && (
                <p>Confirm that the independent review is complete before approval.</p>
              )}
              {evidencePending && !goalPending && (
                <p>Open this review to resolve missing or expired evidence.</p>
              )}
              {!scopeMatches && scope.complete && (
                <p>The release details changed. Prepare a new preview before approval.</p>
              )}
              <Link
                className="b"
                to={
                  "/?" +
                  new URLSearchParams({
                    page: "checks",
                    app: scenario,
                    profile: release.profile_id,
                    review: review.reviewKey,
                  }).toString()
                }
              >
                Open this readiness review
              </Link>
            </>
          )}
          {evidencePending &&
            !!(review.nextActions?.length || review.findings?.length) && (
              <details>
                <summary>What needs attention</summary>
                {review.nextActions?.length
                  ? review.nextActions.map((action, i) => <p key={i}>{action}</p>)
                  : review.findings.map((item, i) => (
                      <p key={i}>
                        {display(
                          item.message ??
                            item.detail ??
                            item.title ??
                            item.criterionId ??
                            item.criterion_id,
                        )}
                      </p>
                    ))}
              </details>
            )}
          {provisioning ? (
            <p>
              Approval allows Compute Manager to order this server and Scenario to Cloud
              to configure DNS and deploy this build to staging. This replaces any
              earlier unsent order for a different review.
            </p>
          ) : !parsedPreview ? (
            <p role="alert">
              The saved preview is missing or unreadable. Approval is disabled.
            </p>
          ) : !parsedPreviewMatches ? (
            <p role="alert">
              The saved preview does not match this build and destination. Approval is
              disabled.
            </p>
          ) : (
            <CloudUpdatePreview
              packet={parsedPreview}
              destination={
                selectedDeployment?.name ||
                selectedDeployment?.environment ||
                "Existing cloud target"
              }
            />
          )}
          {persistedReviewQuery.isFetching && <Waiting>Checking saved evidence…</Waiting>}
          {!canLaunch &&
            !goalPending &&
            !evidencePending &&
            !persistedReviewQuery.isFetching && (
              <p>
                Finish the current checks and confirm the same build and destination
                before approval.
              </p>
            )}
          <Hold
            disabled={approve.isPending || !canLaunch}
            label={
              provisioning
                ? "order and deploy staging"
                : "authorize and start this exact update"
            }
            confirm={() => approve.mutate()}
          />
          {approve.isPending && (
            <Waiting>Confirming approval and saving the operation…</Waiting>
          )}
          {approve.error && (
            <p role="alert">
              {getErrorMessage(approve.error)} Check release activity before trying again.
            </p>
          )}
        </section>
      )}
    </section>
  );
}
