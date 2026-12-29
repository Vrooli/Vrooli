import type { Want } from "@vrooli/proto-types/vrooli-onboarding/v1/setup/setup_pb";
import type { App, SiteStatus } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { Availability } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { t } from "../i18n";
import { plainMomentOf, sentence } from "./words";

/** Native and per-task checks must agree. An absent transfer size is unknown. */
export const offlineTask = (wants?: Want[]) =>
  wants?.find((one) => one.available && one.eligibility?.nativeVerified && one.downloadBytes === 0n);

export function hasList(site?: SiteStatus): boolean {
  return Boolean(site?.fresh || (site?.reachable && !site.desktop && !site.refusedReason));
}

export function appRefusal(app: App, site?: SiteStatus): string {
  const result = app.eligibility;
  if (result) {
    return result.state === Availability.READY || result.state === Availability.NEEDS_APPROVAL
      ? "" : sentence(result.reason) || t("want.unavailable");
  }
  return site?.desktop ? t("catalog.unknownApp") : "";
}

export function catalogMessage(site?: SiteStatus): string {
  if (!site) return "";
  if (site.refreshing) return t("wait.looking");
  if (site.refusedReason) return sentence(site.refusedReason);
  if (site.desktop && site.listedAt && !site.fresh) return t("catalog.expired");
  if (site.viewOnly) return t("catalog.viewOnly");
  if (site.reachable) return "";
  if (site.included && !site.triedAt) return t("catalog.included");
  if (site.listedAt) return t("more.offline", { moment: plainMomentOf(site.listedAt) });
  return t("more.offlineNoList");
}
