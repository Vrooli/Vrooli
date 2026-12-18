import type { Origin } from "./api";

export const skipped = {
  browser_failed:"afterFailed", browser_incomplete:"afterNoProof", browser_unconfirmed:"afterNoProof",
  checks_blocked:"checksSkippedGuest", guest_unavailable:"afterBusy", interrupted:"afterInterrupted",
} as const;
export function combinedStatus(status:string, after?: Origin["after"], quality?: Origin["quality"]) {
  if (status==="completed" && (!after || after.status==="passed" || after.status==="checks_blocked")) {
    if (quality==="blocked" || quality==="not_evaluated" || quality==="findings") return quality;
    if (quality==="pending")return "running";
  }
  if (!after || status !== "completed") return status;
  if (after.status === "pending") return "running";
  return Object.prototype.hasOwnProperty.call(skipped,after.status) ? "not_evaluated" : after.status;
}

export function statusKey(status:string) {
  switch (status) {
    case "failed": case "blocked": case "active": case "paused": case "pending": case "running":
    case "unknown": case "passed": case "completed": case "cancelled": case "observer": case "draft":
    case "findings": case "linked": case "needsReview": case "unconfirmed": case "skipped": return status;
    case "stopping": return "releaseStopping";
    case "capability_gap": return "blocked";
    case "unavailable": return "notAvailable";
    case "not_evaluated": return "notEvaluated";
    default: return undefined;
  }
}
