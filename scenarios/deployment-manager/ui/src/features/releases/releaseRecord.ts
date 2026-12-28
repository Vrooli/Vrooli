import { useEffect, useRef } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  closeUnapprovedCloudRelease,
  getProfile,
  getRelease,
  getReleaseDossier,
  getReleaseOperation,
  observeCloudHealth,
  prepareLeaseRenewalReview,
  requestCloudTeardown,
  reconcileCloudRecovery,
  resumeCloudVerification,
  reverifyRelease,
  type Release,
  type ReleaseOperation,
} from "../../lib/api";

export const running = (status?: string) => status === "queued" || status === "running";

export function cloudOwnerStatus(op: ReleaseOperation) {
  if (!["failed", "ambiguous"].includes(op.status)) return;
  switch (op.cloud_step?.state) {
    case "waiting_input":
      return "Scenario to Cloud needs input";
    case "cancelled":
      return "Cloud operation canceled";
    case "failed_recovery":
      return "Cloud recovery failed";
    case "failed":
      return "Cloud operation failed";
  }
}

export function hasSavedJourney(op: ReleaseOperation) {
  const step = op.cloud_step;
  return (
    step?.verification_state === "passed" &&
    ["pending", "ambiguous"].includes(step.target_verification_state ?? "") &&
    !!step.target_verification_receipt?.receipt?.receipt_id
  );
}

export function unverifiedJourney(op: ReleaseOperation) {
  const step = op.cloud_step;
  const record = step?.target_verification_receipt;
  if (
    op.status !== "ambiguous" ||
    !(op.cloud_existing_deployment_id || op.cloud_acquire_compute) ||
    !step?.deployment_id ||
    step.state !== "verification_passed" ||
    step.verification_state !== "passed" ||
    step.recovery_state ||
    record?.binding?.deployment_id !== step.deployment_id
  )
    return;
  if (step.target_verification_state === "not_started" && !record.receipt && !step.target_verification_attempted_at)
    return "not_started";
  if (
    step.target_verification_state === "inconclusive" &&
    record.receipt?.receipt_id &&
    /^RECEIPT_STATE_(FAILED|CANCELLED|DEGRADED|SUPERSEDED|SUCCEEDED)$/.test(record.receipt.state ?? "")
  )
    return "inconclusive";
}

export function verificationLabel(op: ReleaseOperation) {
  if (hasSavedJourney(op)) return "Check saved journey";
  if (unverifiedJourney(op) === "not_started") return "Run journey with original approval";
  return "Resume verification";
}

export function journeyStatus(op: ReleaseOperation) {
  if (op.status !== "ambiguous") return;
  const gap = unverifiedJourney(op);
  if (gap === "not_started") return "Customer journey didn’t start";
  if (gap === "inconclusive") return "Customer journey unverified";
  if (op.active_stage === "publication-decision") return "Publication needs a decision";
  if (op.active_stage === "journey-pending") return "Customer journey in progress";
}

// Continue checks on the existing deployment. A terminal journey can still
// have a pending local publication or recovery decision after an interruption.
export function canResumeVerification(op: ReleaseOperation) {
  const step = op.cloud_step;
  if (
    !["failed", "ambiguous"].includes(op.status) ||
    !step?.deployment_id ||
    step.recovery_state ||
    step.verification_state === "failed"
  )
    return false;
  if (step.verification_state !== "passed")
    return ["verification_pending", "verification_ambiguous", "downstream_started"].includes(
      step.state ?? "",
    );
  if (unverifiedJourney(op) === "not_started") return true;
  const journey = step.target_verification_state ?? "";
  if (step.state === "verification_passed" && ["", "pending", "ambiguous"].includes(journey))
    return true;
  return (
    op.status === "ambiguous" &&
    !!(op.cloud_existing_deployment_id || op.cloud_acquire_compute) &&
    ["verification_passed", "downstream_started"].includes(step.state ?? "") &&
    ["passed", "failed"].includes(journey)
  );
}

function requireRelease(release: Release | null, id: string) {
  if (!release) throw new Error("Release record was not returned.");
  if (release.id !== id || !release.profile_id)
    throw new Error("The saved release doesn’t match this link.");
  return release;
}

// The dossier carries its own release snapshot, identities and receipts.
// Use one snapshot so an older release cannot pick up a newer health result.
async function readDossier(id: string) {
  const dossier = await getReleaseDossier(id);
  const { candidate, destination, review, health } = dossier ?? {};
  const row = requireRelease(dossier?.release, id);
  if (
    health?.release_id !== id ||
    !health.status ||
    (candidate && candidate.candidate_id !== row.candidate_id) ||
    (destination && destination.destination_revision_id !== row.destination_revision_id) ||
    (review && review.review_id !== row.readiness_review_key)
  )
    throw new Error("The saved checks don’t match this release. Refresh before continuing.");
  const release = {
    ...row,
    candidate: candidate?.candidate ?? row.candidate,
    destination_revision: destination?.revision ?? row.destination_revision,
    review_binding: review?.binding ?? row.review_binding,
  };
  return { ...dossier, release };
}

// Activity has a profile before it knows the release. The release page also
// knows the saved publication destination and checks that additional binding.
export function requireOperation(
  op: ReleaseOperation,
  release: Pick<Release, "profile_id" | "deployment_id" | "destination_revision"> & { id?: string },
  id: string,
) {
  if (release.id && op?.release_id !== release.id)
    throw new Error("The requested operation belongs to a different release.");
  const step = op.cloud_step;
  const handoff = op.cloud_recovery_handoff;
  const deployment = step?.deployment_id || op.cloud_existing_deployment_id;
  const revision = release.destination_revision;
  if (
    op.operation_id !== id ||
    op.profile_id !== release.profile_id ||
    !op.release_id ||
    !op.status ||
    (step?.operation_id && step.operation_id !== id) ||
    (op.cloud_existing_deployment_id &&
      step?.deployment_id &&
      op.cloud_existing_deployment_id !== step.deployment_id) ||
    (release.deployment_id && deployment && release.deployment_id !== deployment) ||
    (revision?.kind === "cloud" && deployment && revision.destination_id !== deployment) ||
    (handoff &&
      (handoff.operation_id !== id ||
        handoff.release_id !== op.release_id ||
        !handoff.deployment_id ||
        handoff.deployment_id !== step?.deployment_id))
  )
    throw new Error(
      "The operation, deployment or recovery record doesn’t match this release and profile.",
    );
  return op;
}

const cloudChecks = {
  verify: resumeCloudVerification,
  close: closeUnapprovedCloudRelease,
  recovery: reconcileCloudRecovery,
  lease: prepareLeaseRenewalReview,
  retirement: (id: string) => requestCloudTeardown(id, "check"),
};

export type Check = keyof typeof cloudChecks | "download" | "observe";

export function useReleaseRecord(id: string, requested: string) {
  const cache = useQueryClient();
  const dossier = useQuery({
    queryKey: ["release-dossier", id],
    queryFn: () => readDossier(id),
    retry: false,
  });
  // Keep the release inspectable during a failure in the health service.
  const fallback = useQuery({
    queryKey: ["release", id],
    queryFn: async () => requireRelease(await getRelease(id), id),
    enabled: dossier.isError && !dossier.data,
    retry: false,
  });
  const release = dossier.data?.release ?? fallback.data;
  const profileId = release?.profile_id;
  const profile = useQuery({
    queryKey: ["profile", profileId],
    queryFn: async () => {
      const owner = await getProfile(profileId ?? "");
      if (!owner?.scenario || owner.id !== profileId)
        throw new Error("Couldn’t identify the app for this profile.");
      return owner;
    },
    enabled: !!profileId,
    retry: false,
    staleTime: 30_000,
  });
  const operationId = release?.operation_id || requested;
  const mismatch = !!requested && operationId !== requested;
  const operation = useQuery({
    queryKey: ["release-operation", id, profileId, operationId],
    queryFn: async () =>
      requireOperation(
        await getReleaseOperation(operationId),
        requireRelease(release ?? null, id),
        operationId,
      ),
    enabled: !!release && !!operationId && !mismatch,
    retry: false,
    refetchInterval: (q) => (!q.state.error && running(q.state.data?.status) ? 3000 : false),
  });
  const status = operation.data?.status;
  const previous = useRef(status);
  const { refetch } = dossier;
  useEffect(() => {
    if (running(previous.current) && status && !running(status)) void refetch();
    previous.current = status;
  }, [status, refetch]);

  async function refresh() {
    await Promise.all([
      dossier.refetch(),
      ...(dossier.isError && !dossier.data ? [fallback.refetch()] : []),
      ...(!!release && !!operationId && !mismatch ? [operation.refetch()] : []),
    ]);
  }
  const check = useMutation({
    mutationFn: async (kind: Check) => {
      const row = requireRelease(release ?? null, id);
      if (kind === "observe") {
        const sample = await observeCloudHealth(operationId);
        if (
          sample.operationId !== operationId ||
          sample.releaseId !== row.id ||
          sample.profileId !== row.profile_id ||
          sample.deploymentId !== operation.data?.cloud_step?.deployment_id
        )
          throw new Error("This service check belongs to another deployment or release.");
        return sample;
      }
      if (kind === "download") {
        requireRelease(await reverifyRelease(id, true), id);
      } else {
        requireOperation(await cloudChecks[kind](operationId), row, operationId);
      }
    },
    retry: false,
    // A lost response can still mean an observation was saved. Never
    // repeat a request automatically, including when the readback fails.
    onSettled: async (_result, _error, kind) => {
      // A service probe is transient. Only release actions change the record.
      if (kind === "observe") return;
      await refresh();
      void cache.invalidateQueries({ queryKey: ["releases", profileId] });
      void cache.invalidateQueries({ queryKey: ["release-activity"] });
      void cache.invalidateQueries({ queryKey: ["cloud-operation", profileId, operationId] });
    },
  });
  return {
    release,
    profile,
    dossier,
    fallback,
    operation,
    check,
    mismatch,
    refresh,
    busy: operation.isFetching || dossier.isFetching || fallback.isFetching || check.isPending,
  };
}
