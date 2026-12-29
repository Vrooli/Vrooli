import { matchesQualification, matchesPackage } from "./qualificationIdentity";
import type {
  ReleaseCapabilityDeclaration,
  ReleaseDestinationRevision,
} from "../../api/releaseContracts";

import { useEffect, useState } from "react";
import { useSearchParams } from "react-router-dom";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useReviewScope } from "./useReviewScope";
import { readinessApi } from "../../api/readiness";
import {
  buildCloudCandidateRelease,
  createCandidateIntent,
  getCandidatePreparationContext,
  getCandidateQualification,
  listCloudCandidateReleases,
  startCandidateQualification,
} from "../../lib/api";
import type {
  CandidateIntentCreateResponse,
  CandidateQualificationReceipt,
  Release,
} from "../../lib/api";
import {
  candidatePreparationLinkFromSearchParams,
  clearCandidatePreparationLink,
  clearCandidatePreparationLinkFromSearchParams,
  writeCandidatePreparationLink,
  writeCandidatePreparationLinkToSearchParams,
} from "./candidatePreparationLink";

const rawReleaseDigest = /^[0-9a-f]{64}$/;
export const terminalReceipt = (receipt?: CandidateQualificationReceipt) =>
  Boolean(
    receipt &&
    [
      "RECEIPT_STATE_SUCCEEDED",
      "RECEIPT_STATE_FAILED",
      "RECEIPT_STATE_DEGRADED",
      "RECEIPT_STATE_CANCELLED",
      "RECEIPT_STATE_SUPERSEDED",
    ].includes(receipt.state),
  );
export interface WebsiteBuild {
  sourceCommit?: string;
  app: string;
  profile_id: string;
  destination_revision: ReleaseDestinationRevision;
  authorization_epoch: number;
  owners: ReleaseCapabilityDeclaration;
}

export type Preparation = { release: Release } | { website: WebsiteBuild };

export function useCandidatePreparation(props: Preparation) {
  const website = "website" in props ? props.website : undefined;
  const release = "release" in props ? props.release : undefined;
  const profileId =
    "release" in props ? props.release.profile_id : props.website.profile_id;
  const scope =
    release?.id ??
    JSON.stringify([
      profileId,
      website?.destination_revision.destination_revision_id,
      website?.authorization_epoch,
      ...(website?.sourceCommit ? [website.sourceCommit] : []),
    ]);
  const queryClient = useQueryClient();
  const [searchParams, setSearchParams] = useSearchParams();

  const [confirmedDestination, setConfirmedDestination] = useState(false);
  const resultStorageKey = `lpbs-candidate-preparation:${scope}`;
  const receiptStorageKey = `lpbs-candidate-qualification:${scope}`;
  const [result, setResult] = useState<CandidateIntentCreateResponse | null>(
    () => {
      try {
        const saved = JSON.parse(
          sessionStorage.getItem(resultStorageKey) ?? "null",
        ) as CandidateIntentCreateResponse | null;
        const link = candidatePreparationLinkFromSearchParams(searchParams);
        if (
          link &&
          (saved?.candidate?.candidate_id !== link.candidate_id ||
            saved.candidate_intent?.candidate_intent_id !==
              link.candidate_intent_id ||
            saved.candidate.artifact_manifest_digest !==
              link.artifact_manifest_digest)
        )
          return null;
        return saved?.candidate?.candidate?.source_revision &&
          saved.candidate_intent?.candidate_intent_id
          ? saved
          : null;
      } catch {
        return null;
      }
    },
  );
  const [sourceCommit, setSourceCommit] = useState(
    result?.candidate?.candidate.source_revision ??
      website?.sourceCommit ??
      release?.candidate?.source_revision ??
      release?.git_commit_hash ??
      "",
  );
  const [sourceDigest, setSourceDigest] = useState(
    result?.candidate_intent?.intent?.source_release_digest ?? "",
  );
  const [receiptId, setReceiptId] = useState(() =>
    result
      ? (candidatePreparationLinkFromSearchParams(searchParams)?.receipt_id ??
        sessionStorage.getItem(receiptStorageKey) ??
        "")
      : "",
  );
  const [review, setReview] = useState<Awaited<
    ReturnType<typeof readinessApi.prepareReview>
  > | null>(null);
  const resetCandidate = () => {
    setResult(null);
    setReceiptId("");
    setReview(null);
    sessionStorage.removeItem(resultStorageKey);
    sessionStorage.removeItem(receiptStorageKey);
    clearCandidatePreparationLink(profileId);
    setSearchParams(
      (current) =>
        clearCandidatePreparationLinkFromSearchParams(
          new URLSearchParams(current),
        ),
      { replace: true },
    );
  };
  useEffect(() => {
    if (result)
      sessionStorage.setItem(resultStorageKey, JSON.stringify(result));
  }, [result, resultStorageKey]);
  useEffect(() => {
    if (receiptId) sessionStorage.setItem(receiptStorageKey, receiptId);
  }, [receiptId, receiptStorageKey]);
  useEffect(() => {
    const candidateId = result?.candidate?.candidate_id;
    const intentId = result?.candidate_intent?.candidate_intent_id;
    const artifactManifest = result?.candidate?.artifact_manifest_digest;
    if (candidateId && intentId && artifactManifest && receiptId) {
      const link = {
        candidate_id: candidateId,
        candidate_intent_id: intentId,
        artifact_manifest_digest: artifactManifest,
        receipt_id: receiptId,
      };
      writeCandidatePreparationLink(profileId, link);
      const current = new URLSearchParams(searchParams);
      const last = candidatePreparationLinkFromSearchParams(current);
      if (
        last &&
        last.candidate_id === link.candidate_id &&
        last.candidate_intent_id === link.candidate_intent_id &&
        last.artifact_manifest_digest === link.artifact_manifest_digest &&
        last.receipt_id === link.receipt_id
      )
        return;
      writeCandidatePreparationLinkToSearchParams(current, link);
      if (current.toString() !== searchParams.toString())
        setSearchParams(current, { replace: true });
    }
  }, [profileId, result, receiptId, searchParams, setSearchParams]);
  const candidate = release?.candidate;
  const destination =
    website?.destination_revision ?? release?.destination_revision;
  const context = useQuery({
    queryKey: ["candidate-preparation-context", profileId],
    queryFn: () => getCandidatePreparationContext(profileId),
    enabled: Boolean(profileId),
    retry: false,
  });
  const sources = useQuery({
    queryKey: ["cloud-candidate-releases", sourceCommit],
    queryFn: () => listCloudCandidateReleases(sourceCommit),
    enabled: website
      ? /^[a-f0-9]{40}$/.test(sourceCommit)
      : Boolean(sourceCommit),
    retry: false,
  });
  const exactSources =
    !sources.error &&
    sources.data?.source_dirty === false &&
    sources.data.source_commit === sourceCommit
      ? (sources.data.candidates ?? []).filter(
          (item) =>
            item.complete &&
            item.scenario_id === context.data?.scenario &&
            item.source_snapshot === "pinned-git-commit" &&
            item.goos === "linux" &&
            item.goarch === "amd64" &&
            item.source_commit === sourceCommit &&
            rawReleaseDigest.test(item.release_digest),
        )
      : [];
  const destinationRevisionId =
    release?.destination_revision_id ??
    destination?.destination_revision_id ??
    "";
  const authorizationEpoch =
    website?.authorization_epoch ??
    release?.authorization_epoch ??
    release?.review_binding?.authorization_epoch ??
    0;
  // The source bundle runs on the build service. Its platform does not
  // determine the installer requested by this destination.
  const target = context.data?.target;
  const targets = target ? [target] : [];
  const previous = candidate?.artifacts?.[0]?.target;
  const supportedTarget = Boolean(
    target &&
    context.data?.signer_ref &&
    (target.format === "appimage" || target.format === "nsis") &&
    (website ||
      (candidate?.artifacts?.length === 1 &&
        previous?.id === target.id &&
        previous.os === target.os &&
        previous.platform === target.platform &&
        previous.architecture === target.architecture &&
        previous.format === target.format)),
  );
  const capabilityDeclaration =
    website?.owners ?? candidate?.capability_declaration;
  const currentProfile =
    !website ||
    (context.data?.scenario === website.app &&
      context.data?.profile_version === website.authorization_epoch);
  const buildSource = useMutation({
    mutationFn: async () => {
      if (!context.data?.scenario || !sourceCommit || !supportedTarget) {
        throw new Error(
          "Select an exact source commit and an installer target from the current deployment profile.",
        );
      }
      const built = await buildCloudCandidateRelease(
        sourceCommit,
        context.data.scenario,
        "linux",
        "amd64",
      );
      if (
        !built.complete ||
        built.scenario_id !== context.data.scenario ||
        built.source_snapshot !== "pinned-git-commit" ||
        built.source_commit !== sourceCommit ||
        built.goos !== "linux" ||
        built.goarch !== "amd64" ||
        !rawReleaseDigest.test(built.release_digest)
      ) {
        throw new Error(
          "S2C returned a source release that does not match the exact requested commit and linux-x64 build identity",
        );
      }
      return built;
    },
    onSuccess: async (source) => {
      setSourceDigest(source.release_digest);
      await queryClient.invalidateQueries({
        queryKey: ["cloud-candidate-releases", sourceCommit],
      });
    },
  });
  const prepare = useMutation({
    mutationFn: async () => {
      if (
        !currentProfile ||
        !context.data?.signer_ref ||
        !destination ||
        !destinationRevisionId ||
        !authorizationEpoch ||
        !supportedTarget ||
        !capabilityDeclaration
      ) {
        throw new Error(
          "Confirm the current profile, destination, authorization, support owners and installer target.",
        );
      }
      if (!confirmedDestination)
        throw new Error(
          "Confirm the inherited destination revision and authorization epoch before building",
        );
      if (!exactSources.some((item) => item.release_digest === sourceDigest))
        throw new Error(
          "Select a complete clean S2C release for this exact source commit",
        );
      const created = await createCandidateIntent({
        scenario: context.data.scenario,
        profileId,
        candidateCommit: sourceCommit,
        profileRevision: context.data.profile_revision,
        ...(target?.format === "tar.gz"
          ? {
              expectedLinuxSignerRef:
                context.data.linux_signer_ref || context.data.signer_ref,
            }
          : { expectedSignerRef: context.data.signer_ref }),
        installationScopes: context.data.installation_scopes,
        policyDigest: context.data.policy_digest,
        capabilityDeclaration,
        targets,
        channel: destination.channel,
        policyVersion: context.data.policy_version,
        destinationRevisionId,
        authorizationEpoch: BigInt(authorizationEpoch),
        sourceReleaseDigest: sourceDigest,
      });
      if (
        !created.candidate_intent?.candidate_intent_id ||
        !created.candidate?.candidate_id ||
        !created.candidate.artifact_manifest_digest ||
        created.candidate.candidate?.source_revision !== sourceCommit
      )
        throw new Error(
          "The build response didn’t identify a signed candidate for this commit.",
        );
      return created;
    },
    onSuccess: (created) => {
      // A new build must get its own Test Genie receipt even at the same commit.
      resetCandidate();
      setResult(created);
    },
  });
  const qualification = useMutation({
    mutationFn: async () => {
      const candidateId = result?.candidate?.candidate_id;
      const intentId = result?.candidate_intent?.candidate_intent_id;
      if (!candidateId || !intentId)
        throw new Error(
          "Finalized candidate and immutable intent are required before qualification",
        );
      const started = await startCandidateQualification(candidateId, intentId);
      if (
        started.candidate_id !== candidateId ||
        started.candidate_intent_id !== intentId ||
        !started.receipt?.receipt_id
      )
        throw new Error(
          "Test Genie didn’t return a receipt for this build. Reattach to check it again.",
        );
      return started;
    },
    onSuccess: (response) => {
      const id = response.receipt?.receipt_id ?? "";
      if (id) setReceiptId(id);
    },
  });
  const receiptQuery = useQuery({
    queryKey: [
      "lpbs-candidate-qualification",
      receiptId,
      result?.candidate?.candidate_id,
      context.data?.profile_revision,
      context.data?.policy_digest,
      target?.id,
      sourceDigest,
      destinationRevisionId,
      authorizationEpoch,
    ],
    queryFn: async () => {
      const record = await getCandidateQualification(receiptId);
      if (!record.receipt?.state || record.receipt.receipt_id !== receiptId)
        throw new Error(
          "The returned check doesn’t match this Test Genie receipt.",
        );
      const built = result?.candidate;
      const profile = context.data;
      if (
        record.receipt.state === "RECEIPT_STATE_SUCCEEDED" &&
        (!profile ||
          !built ||
          !destination ||
          !destinationRevisionId ||
          built.candidate.profile_revision !== profile.profile_revision ||
          built.candidate.policy_digest !== profile.policy_digest ||
          !matchesQualification(record.receipt, {
            scenario: profile.scenario,
            profile_id: profileId,
            candidate_commit: sourceCommit,
            candidate_id: built.candidate_id,
            artifact_manifest_digest: built.artifact_manifest_digest,
            destination_revision_id: destinationRevisionId,
            authorization_epoch: authorizationEpoch,
            channel: destination.channel,
            targets,
            policy_version: profile.policy_version,
            source_release_digest: sourceDigest,
          }) ||
          !matchesPackage(
            record.receipt,
            built.candidate,
            profile.signer_ref,
            profile.installation_scopes,
          ))
      )
        throw new Error(
          "This receipt belongs to another package or a previous profile. Check the selected build.",
        );
      return record;
    },
    retry: false,
    enabled: Boolean(receiptId && context.data),
    refetchInterval: (query) =>
      query.state.error || terminalReceipt(query.state.data?.receipt)
        ? false
        : 3000,
  });
  const isCloudDestination = destination?.kind.toLowerCase() === "cloud";
  const reviewScope = useReviewScope(
    !isCloudDestination &&
      terminalReceipt(receiptQuery.data?.receipt) &&
      !receiptQuery.error &&
      result?.candidate &&
      destination &&
      context.data &&
      destinationRevisionId &&
      authorizationEpoch
      ? {
          scenario: context.data.scenario,
          profileId,
          candidateCommit: sourceCommit,
          artifactDigest: result.candidate.artifact_manifest_digest ?? "",
          targets: targets.map((target) => target.id),
          channel: destination.channel,
          policyVersion: context.data.policy_version,
          candidateId: result.candidate.candidate_id,
          destinationRevisionId,
          authorizationEpoch: BigInt(authorizationEpoch),
        }
      : null,
  );
  const prepareReadiness = useMutation({
    mutationFn: () => {
      if (!reviewScope.identity || !reviewScope.complete || !ready)
        throw new Error(
          "Confirm the signed build and release details before preparing a review.",
        );
      return readinessApi.prepareReview({
        ...reviewScope.identity,
        facts: reviewScope.facts,
        deliverable: "desktop_release",
        trigger: "operator_review",
      });
    },
    onSuccess: (next) => {
      setReview(next);
      queryClient.setQueryData(["review", profileId, next.reviewKey], next);
      void queryClient.invalidateQueries({
        queryKey: ["reviews", context.data?.scenario, profileId],
      });
    },
  });

  if (
    !isCloudDestination &&
    destination?.kind.toLowerCase() !== "lpbs" &&
    destination?.kind.toLowerCase() !== "lpbs-channel"
  )
    return null;
  const busy =
    buildSource.isPending ||
    prepare.isPending ||
    qualification.isPending ||
    prepareReadiness.isPending;
  const ready =
    !!context.data?.scenario &&
    !context.isError &&
    context.data.profile_id === profileId &&
    currentProfile &&
    supportedTarget &&
    !!capabilityDeclaration &&
    !!destinationRevisionId &&
    !!authorizationEpoch;
  const receipt = receiptQuery.data?.receipt;
  const built = result?.candidate;
  const clean =
    !!sources.data &&
    !sources.isLoading &&
    !sources.error &&
    !sources.data.source_dirty;
  return {
    website,
    profileId,
    context,
    supportedTarget,
    currentProfile,
    capabilityDeclaration,
    destinationRevisionId,
    authorizationEpoch,
    sourceCommit,
    setSourceCommit,
    resetCandidate,
    setSourceDigest,
    setConfirmedDestination,
    sources,
    sourceDigest,
    exactSources,
    clean,
    buildSource,
    busy,
    ready,
    confirmedDestination,
    isCloudDestination,
    destination,
    prepare,
    built,
    result,
    qualification,
    receiptId,
    receiptQuery,
    receipt,
    reviewScope,
    prepareReadiness,
    review,
    setReview,
  };
}
