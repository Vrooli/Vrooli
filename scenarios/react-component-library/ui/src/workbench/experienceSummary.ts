import type { ComponentExperience, ComponentExperienceEvidence } from "../api/components";
import type { Translate } from "./translate";
import { asVerdict, worstVerdict, type Verdict } from "./verdicts";

/**
 * The one status vocabulary for an Experience Manager contract. The header
 * chip, the Experience drawer and the checks disclosure all read the status
 * from here and its label from `evidenceStatusCopy`, so a state is never named
 * three different ways.
 */
export const EVIDENCE_STATUS = {
  covered: "covered",
  partial: "partial",
  stale: "stale",
  noPassingCapture: "no-passing-capture",
  noCapture: "no-capture",
  unavailable: "unavailable",
  notConfigured: "not-configured",
} as const;

export type EvidenceStatus = (typeof EVIDENCE_STATUS)[keyof typeof EVIDENCE_STATUS];

export interface StateCoverage {
  total: number;
  status: EvidenceStatus;
  /** Deduplicated capture records, not raw sweep attempts. */
  captures: number;
  latest?: string;
  /** The version the newest capture was taken on, when the capture records it. */
  capturedVersion?: string;
  message?: string;
}

export interface ExperienceSummary {
  /** Null when the contract declares no states. */
  stateCoverage: StateCoverage | null;
  /** One status for the header and the drawer, even when no states exist. */
  status: EvidenceStatus;
}

/**
 * The backend owns what counts as coverage: a state is covered only by a
 * passing capture taken on the contract's own version, and a capture that
 * records no version proves nothing. This module never decides that again; it
 * maps the manager's `evidenceStatus` to the workbench's vocabulary. The one
 * thing it adds is telling "nothing captured" from "captured, none passing",
 * which the backend reports as the same `unmeasured`.
 */
export function evidenceStatusFor(experience: ComponentExperience | undefined): EvidenceStatus {
  if (!experience) return EVIDENCE_STATUS.notConfigured;
  switch (experience.evidenceStatus) {
    case EVIDENCE_STATUS.covered:
    case EVIDENCE_STATUS.partial:
    case EVIDENCE_STATUS.stale:
    case EVIDENCE_STATUS.unavailable:
    case EVIDENCE_STATUS.notConfigured:
      return experience.evidenceStatus;
    default:
      // `unmeasured`, and any status this client does not know: never coverage.
      return experience.evidence.length > 0
        ? EVIDENCE_STATUS.noPassingCapture
        : EVIDENCE_STATUS.noCapture;
  }
}

/** Whether a capture was taken on the version the contract is read at. */
function isCurrent(row: ComponentExperienceEvidence, version: string): boolean {
  return (row.capturedVersion ?? "").trim() === version && version !== "";
}

/**
 * Each claim's verdict from the captures that describe this version. A capture
 * from another version, or from none recorded, is not evidence about this one,
 * so a claim that has only those reads not-measured rather than as their result.
 */
export function claimVerdicts(experience: ComponentExperience): Record<string, Verdict> {
  const verdicts: Record<string, Verdict> = {};
  for (const claim of experience.claims) {
    const current = experience.evidence.filter(
      (row) => row.claimId === claim.id && isCurrent(row, experience.version),
    );
    verdicts[claim.id] =
      current.length > 0
        ? worstVerdict(current.map((row) => asVerdict(row.verdict)))
        : "unmeasured";
  }
  return verdicts;
}

/** One status tone, so a chip cannot drift between the header and the drawer. */
export function evidenceStatusTone(status: EvidenceStatus): "green" | "amber" | "red" | "ice" {
  switch (status) {
    case EVIDENCE_STATUS.covered:
      return "green";
    case EVIDENCE_STATUS.partial:
    case EVIDENCE_STATUS.stale:
    case EVIDENCE_STATUS.noPassingCapture:
      return "amber";
    case EVIDENCE_STATUS.unavailable:
      return "red";
    default:
      return "ice";
  }
}

const STATUS_COPY: Record<EvidenceStatus, { key: string; fallback: string }> = {
  [EVIDENCE_STATUS.covered]: { key: "workbench.component.evidenceCovered", fallback: "Covered" },
  [EVIDENCE_STATUS.partial]: { key: "workbench.component.evidencePartial", fallback: "Partial" },
  [EVIDENCE_STATUS.stale]: { key: "workbench.component.evidenceStale", fallback: "Stale" },
  [EVIDENCE_STATUS.noPassingCapture]: {
    key: "workbench.component.evidenceNoPassing",
    fallback: "No passing capture",
  },
  [EVIDENCE_STATUS.noCapture]: {
    key: "workbench.component.evidenceNoCapture",
    fallback: "No capture",
  },
  [EVIDENCE_STATUS.unavailable]: {
    key: "workbench.component.evidenceUnavailable",
    fallback: "Unavailable",
  },
  [EVIDENCE_STATUS.notConfigured]: {
    key: "workbench.component.evidenceNotConfigured",
    fallback: "No contract",
  },
};

/** The one label for a contract status, used by the header, the drawer and the checks line. */
export function evidenceStatusCopy(status: EvidenceStatus, t: Translate): string {
  const copy = STATUS_COPY[status];
  return t(copy.key, { defaultValue: copy.fallback });
}

/**
 * Projects one experience contract and its evidence stream into what the
 * workbench shows. A claim with several states takes its worst verdict: one
 * failed or uncaptured state must not be hidden by a passing sibling.
 */
export function summarizeExperience(
  experience: ComponentExperience | undefined,
  options: { fetchFailed?: boolean } = {},
): ExperienceSummary {
  // A contract that could not be loaded is unknown, which is not the same as absent.
  if (options.fetchFailed) {
    return { stateCoverage: null, status: EVIDENCE_STATUS.unavailable };
  }
  if (!experience) {
    return {
      stateCoverage: null,
      status: EVIDENCE_STATUS.notConfigured,
    };
  }

  const status = evidenceStatusFor(experience);
  const evidence = experience.evidence;
  const total = experience.states.length;
  const newest = [...evidence]
    .filter((row) => row.checkedAt)
    .sort((left, right) => left.checkedAt.localeCompare(right.checkedAt))
    .at(-1);
  const message = experience.evidenceMessage || evidence.find((row) => row.message)?.message || "";
  const stateCoverage =
    total === 0
      ? null
      : {
          total,
          status,
          captures: evidence.length,
          latest: newest?.checkedAt,
          capturedVersion: newest?.capturedVersion?.trim() || undefined,
          message,
        };

  return { stateCoverage, status };
}

/**
 * The single secondary line for contract claims, e.g.
 * `Contract: 1/1 states covered · captured on v1.3.0`. Everything else the
 * contract could say lives in the Experience drawer.
 */
export function contractLine(summary: ExperienceSummary, t: Translate): string {
  if (summary.status === EVIDENCE_STATUS.notConfigured) {
    return t("workbench.component.contractNone", { defaultValue: "No experience contract" });
  }
  const coverage = summary.stateCoverage;
  const parts: string[] = [];
  if (summary.status === EVIDENCE_STATUS.covered && coverage) {
    parts.push(t("workbench.component.contractCovered", { defaultValue: "all states covered" }));
  } else {
    // How many states a partial contract covers is the backend's to say, and it
    // reports only the status; a count rebuilt here would be a second rule.
    parts.push(evidenceStatusCopy(summary.status, t));
  }
  if (coverage?.capturedVersion) {
    parts.push(
      t("workbench.component.contractCapturedOn", {
        defaultValue: "captured on v{{version}}",
        version: coverage.capturedVersion,
      }),
    );
  } else if (coverage) {
    parts.push(
      t("workbench.component.contractVersionUnknown", { defaultValue: "version unknown" }),
    );
  }
  return t("workbench.component.contractLine", {
    defaultValue: "Contract: {{detail}}",
    detail: parts.join(" · "),
  });
}
