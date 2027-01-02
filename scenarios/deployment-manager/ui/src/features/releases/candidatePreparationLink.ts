export interface CandidatePreparationLink {
  candidate_id: string;
  candidate_intent_id: string;
  artifact_manifest_digest: string;
  receipt_id: string;
}

const key = (profileId: string) => `deployment-manager:candidate-qualification:${profileId}`;
const queryKeys = {
  candidateId: "cloud_candidate_id",
  candidateIntentId: "cloud_candidate_intent_id",
  artifactManifestDigest: "cloud_artifact_manifest_digest",
  receiptId: "cloud_qualification_receipt_id",
} as const;
export const candidatePreparationLinkEvent = "deployment-manager:candidate-preparation-link-updated";

export function candidatePreparationLinkFromSearchParams(params: URLSearchParams): CandidatePreparationLink | null {
  const value = {
    candidate_id: params.get(queryKeys.candidateId) ?? "",
    candidate_intent_id: params.get(queryKeys.candidateIntentId) ?? "",
    artifact_manifest_digest: params.get(queryKeys.artifactManifestDigest) ?? "",
    receipt_id: params.get(queryKeys.receiptId) ?? "",
  };
  return Object.values(value).every((field) => field.trim() !== "") ? value : null;
}

export function hasCandidatePreparationSearchParams(params: URLSearchParams): boolean {
  return Object.values(queryKeys).some((name) => params.has(name));
}

export function writeCandidatePreparationLinkToSearchParams(params: URLSearchParams, value: CandidatePreparationLink): URLSearchParams {
  params.set(queryKeys.candidateId, value.candidate_id);
  params.set(queryKeys.candidateIntentId, value.candidate_intent_id);
  params.set(queryKeys.artifactManifestDigest, value.artifact_manifest_digest);
  params.set(queryKeys.receiptId, value.receipt_id);
  params.delete("readiness_review_key");
  return params;
}

export function clearCandidatePreparationLinkFromSearchParams(params: URLSearchParams): URLSearchParams {
  Object.values(queryKeys).forEach((name) => params.delete(name));
  params.delete("readiness_review_key");
  return params;
}

export function readCandidatePreparationLink(profileId: string): CandidatePreparationLink | null {
  if (!profileId) return null;
  try {
    const value = JSON.parse(sessionStorage.getItem(key(profileId)) ?? "null") as Partial<CandidatePreparationLink> | null;
    if (!value || typeof value.candidate_id !== "string" || typeof value.candidate_intent_id !== "string" || typeof value.artifact_manifest_digest !== "string" || typeof value.receipt_id !== "string") return null;
    return value as CandidatePreparationLink;
  } catch {
    return null;
  }
}

export function writeCandidatePreparationLink(profileId: string, value: CandidatePreparationLink): void {
  if (!profileId) return;
  sessionStorage.setItem(key(profileId), JSON.stringify(value));
  window.dispatchEvent(new CustomEvent(candidatePreparationLinkEvent, { detail: { profile_id: profileId } }));
}

export function clearCandidatePreparationLink(profileId: string): void {
  if (profileId) {
    sessionStorage.removeItem(key(profileId));
    window.dispatchEvent(new CustomEvent(candidatePreparationLinkEvent, { detail: { profile_id: profileId } }));
  }
}
