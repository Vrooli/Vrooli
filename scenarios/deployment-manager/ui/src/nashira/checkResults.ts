import type { ReviewResponse } from "@vrooli/proto-types/deployment-manager/v1/readiness/readiness_pb";
type Observation = ReviewResponse["evidence"][number];

export function field(item: Observation, key: string) {
  const value = item[key];
  return typeof value === "string" ? value : "";
}
export function outcome(item: Observation, now: number) {
  const status = field(item, "status");
  const expiry = field(item, "expires_at");
  if (expiry && !(Date.parse(expiry) > now)) return "stale";
  if (status === "waived" && !(Date.parse(field(item, "waiver_until")) > now))
    return "waiver expired";
  if (
    field(item, "applicability") === "unknown" &&
    status === "unknown" &&
    field(item, "independent_review")
  )
    return "needs declaration";
  if (status === "unknown" && field(item, "independent_review"))
    return field(item, "human_verdict") === "passed" &&
      !field(item, "human_reference")
      ? "missing proof"
      : field(item, "human_verdict") || "needs review";
  if (status === "passed" && !field(item, "reference")) return "missing proof";
  return status || "unknown";
}
export const clear = new Set(["passed", "not_applicable", "waived"]);
export function needsEvidence(review: ReviewResponse, now: number) {
  return (
    !review.evidence.length ||
    review.evidence.some((item) => !clear.has(outcome(item, now)))
  );
}

// The owner checks the complete policy and identity. Re-evaluate time limits
// locally too, since the page may stay open beyond a waiver or evidence expiry.
export function readyForApproval(review: ReviewResponse, now: number) {
  return Boolean(
    review.approvalReady &&
      (review.status === "agent_review" || review.status === "approved") &&
      (!review.goalRef || review.goalClosedAt) &&
      !needsEvidence(review, now),
  );
}

export function reviewHandoff(review: ReviewResponse, now: number) {
  const identity = review.identity;
  if (!identity) return "";
  const steps = review.evidence.flatMap((item) => {
    const state = outcome(item, now);
    if (clear.has(state)) return [];
    const id = field(item, "criterion_id");
    const owner = field(item, "owner") || field(item, "producer");
    const topic = field(item, "repair_topic");
    const title = field(item, "title") || id;
    const requirement = field(item, "expectation");
    return [
      [
        "- " +
          [owner, title, state.replace(/_/g, " ")]
            .filter(Boolean)
            .join(" · "),
        requirement && "  " + requirement,
        "  " + [id, topic].filter(Boolean).join(" · "),
      ]
        .filter(Boolean)
        .join("\n"),
    ];
  });
  if (!steps.length) return "";
  // Include only the policy task and stable identities. Free-form human
  // observations, owner responses and access proofs stay here.
  return [
    "Follow up on " + identity.scenario + " · " + identity.channel,
    "Profile " + identity.profileId,
    "Targets " + identity.targets.join(", "),
    "Commit " + identity.candidateCommit,
    identity.artifactDigest && "Artifact " + identity.artifactDigest,
    identity.destinationRevisionId &&
      "Destination " + identity.destinationRevisionId,
    "Review " + review.reviewKey,
    ...steps,
  ]
    .filter(Boolean)
    .join("\n");
}
