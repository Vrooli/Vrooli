import type { ProjectCredential } from "./passwordManagerApi";

// A declaration is "configured" when the authority holds an active value.
// `configured` is the authority's own answer and matches `credentials list`;
// `state` only distinguishes a failed check from a missing key.
export function credentialConfigured(row: ProjectCredential): boolean {
  return row.configured ?? row.state === "configured";
}

export function credentialStateLabel(row: ProjectCredential): string {
  if (credentialConfigured(row)) return "Configured";
  return row.state === "unavailable" ? "Couldn’t check" : "Not set";
}

// The informational status flag, as plain words for the operator. The flag is
// declared data (the attention field on a credential declaration) and is
// shown only: nothing in this app rotates, purges or deletes a credential
// because it is set.
const attentionFlagWords: Record<string, string> = {
  "rotation-advised": "rotation advised",
  review: "review",
  deprecated: "no longer used",
};

export function attentionWords(flag?: string): string {
  return attentionFlagWords[flag ?? ""] ?? flag ?? "";
}

export function credentialAttention(row: ProjectCredential): string {
  return attentionWords(row.attention);
}

export function credentialNeedsAttention(row: ProjectCredential): boolean {
  return credentialAttention(row) !== "";
}

// The count of project credentials carrying a status flag, for a summary line.
export function attentionCount(rows: ProjectCredential[] | undefined): number {
  return (rows ?? []).filter(credentialNeedsAttention).length;
}
