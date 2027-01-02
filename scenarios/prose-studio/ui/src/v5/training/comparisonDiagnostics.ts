export const DIAGNOSTIC_ISSUE_CODES = [
  "facts",
  "consent",
  "vocabulary",
  "format",
  "other",
] as const;

export type DiagnosticIssueCode = (typeof DIAGNOSTIC_ISSUE_CODES)[number];

export type DiagnosticIssue = {
  code: DiagnosticIssueCode;
  count: number;
};

export type ComparisonDiagnostics = {
  evaluated: number;
  bothPassed: number;
  neitherPassed: number;
  split: number;
  issues: DiagnosticIssue[];
};

const isCount = (value: unknown): value is number =>
  typeof value === "number" && Number.isInteger(value) && value >= 0;

const isIssueCode = (value: string): value is DiagnosticIssueCode =>
  (DIAGNOSTIC_ISSUE_CODES as readonly string[]).includes(value);

export function rankDiagnosticIssues(
  issues: DiagnosticIssue[],
): DiagnosticIssue[] {
  const order = new Map(
    DIAGNOSTIC_ISSUE_CODES.map((code, index) => [code, index]),
  );
  return [...issues].sort(
    (a, b) =>
      b.count - a.count ||
      (order.get(a.code) ?? DIAGNOSTIC_ISSUE_CODES.length) -
        (order.get(b.code) ?? DIAGNOSTIC_ISSUE_CODES.length),
  );
}

/**
 * Accept only aggregate, arm-neutral diagnostics. Missing or malformed data
 * means unavailable (null), never zeroes.
 */
export function normalizeComparisonDiagnostics(
  value: unknown,
): ComparisonDiagnostics | null {
  if (!value || typeof value !== "object" || Array.isArray(value)) return null;
  const raw = value as Record<string, unknown>;
  const { evaluated, bothPassed, neitherPassed, split, issues } = raw;
  if (!isCount(evaluated) || evaluated === 0) return null;
  if (
    !isCount(bothPassed) ||
    !isCount(neitherPassed) ||
    !isCount(split) ||
    bothPassed > evaluated ||
    neitherPassed > evaluated ||
    split > evaluated ||
    !Array.isArray(issues)
  )
    return null;
  const byCode = new Map<DiagnosticIssueCode, number>();
  for (const entry of issues) {
    if (!entry || typeof entry !== "object" || Array.isArray(entry)) continue;
    const issue = entry as Record<string, unknown>;
    if (typeof issue.code !== "string" || !isCount(issue.count)) continue;
    if (issue.count > evaluated) continue;
    const code: DiagnosticIssueCode = isIssueCode(issue.code)
      ? issue.code
      : "other";
    byCode.set(code, Math.max(byCode.get(code) ?? 0, issue.count));
  }
  return {
    evaluated,
    bothPassed,
    neitherPassed,
    split,
    issues: rankDiagnosticIssues(
      [...byCode.entries()]
        .filter(([, count]) => count > 0)
        .map(([code, count]) => ({ code, count })),
    ),
  };
}
