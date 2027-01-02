function shellToken(value: string): string {
  const trimmed = value.trim();
  if (trimmed.length > 0 && /^[A-Za-z0-9_@%+=:,./-]+$/.test(trimmed)) return trimmed;
  return `'${trimmed.replace(/'/g, `'\\''`)}'`;
}

/**
 * Exact owner CLI command for approving one pending pairing request. The
 * three confirmation words come from the joining machine; the preset is
 * the level the joining computer gets. Kept here so the UI and docs render one
 * command shape (node-side join commands come from the control-plane
 * `/readiness/join-command` contract instead).
 */
export function buildPairApprovalCommand(
  requestId: string,
  confirmationWords: string[],
  preset: string,
): string {
  if (!requestId.trim() || !preset.trim() || confirmationWords.length !== 3 || confirmationWords.some((word) => !word.trim())) return "";
  const parts = ["vrooli-bridge", "pair", "approve", shellToken(requestId), "--preset", shellToken(preset)];
  for (const word of confirmationWords) {
    parts.push("--confirm", shellToken(word));
  }
  return parts.join(" ");
}
