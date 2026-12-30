import { Code, ConnectError } from "@connectrpc/connect";
import { type CheckReleaseResponse, ReleaseCheckOutcome } from "@vrooli/proto-types/vrooli-onboarding/v1/managed/managed_pb";
import { t } from "../i18n";

/** The exact stable tags the release service may resolve, such as v1.2.3. */
export const EXACT_RELEASE_TAG = /^v(?:0|[1-9]\d*)\.(?:0|[1-9]\d*)\.(?:0|[1-9]\d*)$/;

export type ReleaseCheckResult =
  | { kind: "found"; version: string; sourceId: string }
  | { kind: "failed"; detail: string };

/** Keep only a validated exact version and its already configured source. */
export function readReleaseCheck(answer: CheckReleaseResponse, sourceId: string, profile: string): ReleaseCheckResult {
  const detail = answer.detail.trim();
  switch (answer.outcome) {
    case ReleaseCheckOutcome.FOUND: {
      const release = answer.release;
      if (
        !answer.adviceOnly
        || !release
        || !EXACT_RELEASE_TAG.test(release.version)
        || release.sourceId !== sourceId
        || release.profile !== profile
      ) {
        return { kind: "failed", detail: t("releaseDiscovery.invalidResponse") };
      }
      return { kind: "found", version: release.version, sourceId: release.sourceId };
    }
    case ReleaseCheckOutcome.NO_STABLE_RELEASE:
      return { kind: "failed", detail: detail || t("releaseDiscovery.noStable") };
    case ReleaseCheckOutcome.UNSUPPORTED:
      return { kind: "failed", detail: detail || t("releaseDiscovery.unsupported") };
    case ReleaseCheckOutcome.OFFLINE:
      return { kind: "failed", detail: detail || t("releaseDiscovery.offline") };
    case ReleaseCheckOutcome.STALE:
      return { kind: "failed", detail: detail || t("releaseDiscovery.stale") };
    case ReleaseCheckOutcome.REFUSED:
      return { kind: "failed", detail: detail || t("releaseDiscovery.refused") };
    default:
      return { kind: "failed", detail: detail || t("releaseDiscovery.invalidResponse") };
  }
}

/** Clear feedback for transport refusals without showing raw transport text. */
export function releaseCheckError(error: unknown): string {
  const code = ConnectError.from(error).code;
  switch (code) {
    case Code.InvalidArgument: return t("releaseDiscovery.invalid");
    case Code.FailedPrecondition: return t("releaseDiscovery.localOnly");
    case Code.PermissionDenied:
    case Code.Unauthenticated: return t("releaseDiscovery.permission");
    case Code.Unavailable: return t("releaseDiscovery.unavailable");
    case Code.DeadlineExceeded: return t("releaseDiscovery.offline");
    default: return t("releaseDiscovery.failed");
  }
}
