import { Check, CircleAlert, CircleSlash, Minus, X, type LucideIcon } from "lucide-react";

import type { Translate } from "./translate";

/**
 * The one verdict vocabulary for evidence surfaces.
 *
 * The studio, the in-context stage and the component drawer render the same
 * five states; keeping the type, icon and catalog key here means a new verdict
 * is added once, not in four renderers. Layout and density stay with each
 * surface — only the meaning is shared.
 *
 * `unmeasured` is an instrument that should have run and did not. `na` is a
 * check that does not apply to the subject (an icon has no text to contrast);
 * it carries its reason in the row detail and never counts as a result.
 */
export type Verdict = "pass" | "warn" | "fail" | "na" | "unmeasured";

export const VERDICT_ICON: Record<Verdict, LucideIcon> = {
  pass: Check,
  warn: CircleAlert,
  fail: X,
  na: CircleSlash,
  unmeasured: Minus,
};

/**
 * Catalog key and English text of the badge label every evidence surface shows.
 * Kept as `{ key, fallback }` pairs so the catalog sync can see each key.
 */
export const VERDICT_COPY: Record<Verdict, { key: string; fallback: string }> = {
  pass: { key: "workbench.verdict.pass", fallback: "Pass" },
  warn: { key: "workbench.verdict.warn", fallback: "Warn" },
  fail: { key: "workbench.verdict.fail", fallback: "Fail" },
  na: { key: "workbench.verdict.na", fallback: "n/a" },
  unmeasured: { key: "workbench.verdict.unmeasured", fallback: "N/M" },
};

/** The badge label for a verdict. */
export function verdictLabel(verdict: Verdict, t: Translate): string {
  const copy = VERDICT_COPY[verdict];
  return t(copy.key, { defaultValue: copy.fallback });
}

const COUNT_COPY: Record<Verdict, { key: string; fallback: string }> = {
  pass: { key: "workbench.verdict.countPass", fallback: "{{count}} pass" },
  warn: { key: "workbench.verdict.countWarn", fallback: "{{count}} warn" },
  fail: { key: "workbench.verdict.countFail", fallback: "{{count}} fail" },
  na: { key: "workbench.verdict.countNa", fallback: "{{count}} n/a" },
  unmeasured: { key: "workbench.verdict.countUnmeasured", fallback: "{{count}} N/M" },
};

/**
 * `3 fail`, `2 N/M`: how many results carry a verdict, in the one phrase every
 * count line uses (the page header, the rollup and the Tests drawer).
 */
export function verdictCount(verdict: Verdict, count: number, t: Translate): string {
  const copy = COUNT_COPY[verdict];
  return t(copy.key, { defaultValue: copy.fallback, count });
}

/**
 * Never let an unknown string read as a pass.
 *
 * Evidence arrives from three owners with different past-tense recordings:
 * Experience Manager writes passed/failed/skipped, component test reports write
 * passed/failed, and the live instruments write pass/warn/fail/na/unmeasured.
 * They are one concept, so this boundary is the only place that translates
 * them. Only an explicit not-applicable spelling reads as `na`: an unknown
 * string is an unmeasured check, never one that was excused.
 */
export function asVerdict(value: string | null | undefined): Verdict {
  switch ((value ?? "").trim().toLowerCase()) {
    case "pass":
    case "passed":
    case "ok":
    case "success":
      return "pass";
    case "warn":
    case "warned":
    case "warning":
      return "warn";
    case "fail":
    case "failed":
    case "error":
      return "fail";
    case "na":
    case "n/a":
    case "not-applicable":
      return "na";
    default:
      return "unmeasured";
  }
}

/**
 * The verdict a set of results earns: the worst measured one, then a pass, then
 * not-measured (something should have run), and only when every result declared
 * itself inapplicable, n/a. No results at all is not-measured.
 */
export function worstVerdict(verdicts: readonly Verdict[]): Verdict {
  for (const candidate of ["fail", "warn", "pass", "unmeasured"] as const) {
    if (verdicts.includes(candidate)) return candidate;
  }
  return verdicts.length > 0 ? "na" : "unmeasured";
}

/** The one status tone for a verdict, so chip colours cannot drift per surface. */
export function verdictTone(verdict: Verdict): "green" | "amber" | "red" | "ice" {
  switch (verdict) {
    case "pass":
      return "green";
    case "fail":
      return "red";
    case "warn":
      return "amber";
    default:
      return "ice";
  }
}
