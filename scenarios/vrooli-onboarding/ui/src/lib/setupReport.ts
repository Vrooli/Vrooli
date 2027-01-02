import { Availability, StepState, type Eligibility, type GetChangeResponse, type GetOverviewResponse, type PlanChangeResponse, type SiteStatus } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { LOCAL } from "../api/answer";
import { t } from "../i18n";
import { costsOf } from "./plan";

export type SetupIssue =
  | { stage: "catalog"; site: SiteStatus }
  | { stage: "requirements"; eligibility: Eligibility }
  | { stage: "review"; plan: PlanChangeResponse }
  | { stage: "install"; run: GetChangeResponse };

interface ShellInfo {
  platform: string;
  arch: string;
  version: string;
}

/** Every field is projected explicitly. Never serialize a response, label,
 * path, error, action link, customer id or raw output from a child app. */
function diagnosis(issue: SetupIssue) {
  switch (issue.stage) {
    case "catalog": {
      const { viewOnly, canRefresh, fresh, included, reachable, refusedReason, sequence } = issue.site;
      const code = viewOnly ? "NO_VERIFIED_BUILD" : !canRefresh ? "LOCAL_LIST" : refusedReason ? "CHECK_FAILED" : !reachable ? "OFFLINE" : "CHECK_LIST";
      return { code, list: String(sequence), recovery: { currentList: fresh, included, canRefresh } };
    }
    case "requirements": {
      const { state, included, nativeVerified } = issue.eligibility;
      const code = state === Availability.OFFLINE ? "OFFLINE" : state === Availability.UNVERIFIED ? "UNVERIFIED"
        : state === Availability.UNSUPPORTED || state === Availability.INCOMPATIBLE ? "TARGET" : "REQUIREMENTS";
      return { code, recovery: { included, nativeVerified } };
    }
    case "review": {
      const drives = costsOf(issue.plan);
      const short = drives.some(({ free, peak, reserve }) => free < peak + reserve);
      return { code: short ? "STORAGE" : "REVIEW_BLOCKED", recovery: { copyPlanned: drives.some(({ recovery }) => recovery > 0n), blocked: issue.plan.blockers.length > 0 } };
    }
    case "install": {
      const { steps, finished, undo } = issue.run;
      const completed = steps.filter((step) => step.state === StepState.DONE).length;
      const failed = steps.filter((step) => step.state === StepState.FAILED).length;
      return { code: completed ? "PARTLY_DONE" : "INSTALL_STOPPED", recovery: { completed, failed, finished, undoAvailable: undo.length > 0 } };
    }
  }
}

export function mayPreview(overview: GetOverviewResponse | undefined): boolean {
  const computer = overview?.computer;
  return computer?.target === LOCAL && computer.canChange && !computer.viaTunnel && !overview?.seenAt;
}

export function setupReport(issue: SetupIssue, info: ShellInfo, overview: GetOverviewResponse): string | undefined {
  if (!mayPreview(overview) || !/^[a-f0-9]{1,16}$/.test(overview.revision)) return;
  if (!["win32", "linux", "darwin"].includes(info.platform) || !["arm64", "x64"].includes(info.arch)) return;
  if (typeof info.version !== "string" || info.version.length > 52 ||
    !/^\d+\.\d+\.\d+(?:-(?:(?:alpha|beta|dev|rc|overnight)\.\d+(?:\.\d+)?|wintrial\.\d{8}\.\d+))?$/.test(info.version)) return;
  const details = diagnosis(issue);
  const text = JSON.stringify({
    schema: 1, stage: issue.stage, target: { platform: info.platform, arch: info.arch, version: info.version },
    revision: overview.revision, ...details, next: t("report." + details.code),
  }, null, 2) + "\n";
  return new TextEncoder().encode(text).length <= 2048 ? text : undefined;
}
