import type { Release } from "../../lib/api";

// A combined release may use cloud as a prerequisite and still publish
// desktop downloads. Keep actual platform activity visible in that case.
export function isCloudPublication(release: Release) {
  const kind = release.destination_revision?.kind;
  return (
    (kind === "cloud" || kind === "cloud-provision") &&
    !release.platforms?.some((p) => p.status !== "pending" || p.error) &&
    !release.verification_evidence?.length &&
    !release.client_update_receipts?.length
  );
}

export function at(timestamp?: string) {
  if (!timestamp || timestamp.startsWith("0001-") || !Number.isFinite(Date.parse(timestamp)))
    return "Not recorded";
  return new Date(timestamp).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
}

export function words(state?: string) {
  const text = state
    ?.replace(/^RECEIPT_(OUTCOME|STATE)_/, "")
    .toLowerCase()
    .replace(/[_-]/g, " ");
  return text ? text.charAt(0).toUpperCase() + text.slice(1) : "Not recorded";
}
