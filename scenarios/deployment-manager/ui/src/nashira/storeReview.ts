import type { Pose } from "./illustration";
import type { Shop } from "./shops";

export const submissionPath = "shops/submissions";
export type StoreScope = { app: string; profile: string; shop: string };

export const stages = {
  preparing: "Preparing",
  submitted: "Submitted",
  in_review: "In review",
  changes_requested: "Changes requested",
  approved: "Approved",
  release_requested: "Release requested",
  released: "Released",
  withdrawn: "Withdrawn",
};
export const reasons = {
  access: "Reviewer access",
  listing: "Listing or images",
  privacy: "Privacy or permissions",
  billing: "Payment or subscriptions",
  build: "Installation or app behavior",
  other: "Other store requirement",
};

export type Stage = keyof typeof stages;
export interface StoreUpdate {
  revision: number;
  recorded_at: string;
  version: string;
  digest: string;
  reference?: string;
  stage: Stage;
  reason?: keyof typeof reasons;
  follow_up?: string;
}
export interface StoreReview {
  dashboard: string;
  url: string;
  latest?: StoreUpdate;
  unavailable?: boolean;
  checks?: {
    reports: number;
    pending: number;
    failures: number;
    installs: number;
    updates: number;
  };
}

export function needsFollowUp(value?: string, now = new Date()) {
  if (!value) return false;
  const today = new Date(now.getFullYear(), now.getMonth(), now.getDate());
  return new Date(value + "T00:00:00") <= today;
}

export function taskTitle({ latest, checks, unavailable }: StoreReview) {
  if (unavailable) return "Store history unavailable";
  switch (latest?.stage) {
    case "submitted":
    case "in_review":
      return "Check for a reply";
    case "changes_requested":
      return "Answer the reviewer";
    case "approved":
      return "Choose when to release";
    case "release_requested":
      return "Check publication";
    case "released":
      return checks?.failures
        ? "Review the reported issue"
        : "Check the public build";
    case "withdrawn":
      return "Confirm removal";
    default:
      return "Prepare for review";
  }
}
export function nextStep(review: StoreReview) {
  const { dashboard, latest, checks } = review;
  if (review.unavailable)
    return "Couldn’t read the store history. Refresh to check again.";
  switch (latest?.stage) {
    case "submitted":
      return "Check whether the store has started reviewing this submission.";
    case "in_review":
      return "Look for questions or a decision in the dashboard.";
    case "changes_requested":
      return (
        (latest.reason ? reasons[latest.reason] + ". " : "") +
        "Read the reviewer’s message, fix the issue and record the next submission."
      );
    case "approved":
      return (
        "Check the release settings in " +
        dashboard +
        ". Confirm when this version should go public."
      );
    case "release_requested":
      return "Wait for the store to finish publishing. Check which regions can see this version.";
    case "released":
      if (!checks)
        return "Couldn’t read installation reports for this release.";
      if (checks.failures)
        return "A tester reported a problem with this build. Review the device checks.";
      if (checks.installs)
        return checks.updates
          ? "Review the installation and update reports."
          : "An installation was reported. Check an update from the previous version.";
      if (checks.pending)
        return "Waiting for a tester to try this release from the public store.";
      if (checks.reports)
        return "Review what the tester checked. A fresh installation still needs confirmation.";
      return "Ask someone to install this build from the public store and check that it opens.";
    case "withdrawn":
      return "Check the public listing separately. Keep the last submission here or start another build.";
    default:
      return "Finish the opening checklist and confirm release settings before you submit.";
  }
}

// The street can show a pending decision without ever counting it as open.
export function reviewSignal(
  shop?: Shop,
): { label: string; pose: Pose; tone: string; action: boolean } | undefined {
  const review = shop?.id === "mac" ? shop.mac_app_store : shop?.store_review;
  if (shop?.state !== "none") return;
  return reviewUpdateSignal(review);
}

export function reviewUpdateSignal(
  review?: StoreReview,
): { label: string; pose: Pose; tone: string; action: boolean } | undefined {
  if (!review) return;
  if (review.unavailable)
    return { label: "Check history", pose: "stuck", tone: "bad", action: true };
  const entry = review.latest;
  if (!entry) return;
  const { stage } = entry;
  const due = needsFollowUp(entry.follow_up);
  const failed =
    stage === "changes_requested" ||
    (stage === "released" && (!review.checks || review.checks.failures > 0));
  const action =
    failed ||
    due ||
    stage === "approved" ||
    stage === "withdrawn" ||
    (stage === "released" &&
      !review.checks?.pending &&
      (!review.checks?.installs || !review.checks.updates));
  const label =
    stage === "released"
      ? "Release reported"
      : stage === "approved"
        ? "Check release"
        : stage === "withdrawn"
          ? "Check listing"
          : stages[stage];
  return {
    label,
    pose: "reported",
    tone: failed ? "bad" : action ? "go" : "calm",
    action,
  };
}
