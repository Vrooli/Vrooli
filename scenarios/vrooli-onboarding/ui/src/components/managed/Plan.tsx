import type { ManagedPlan } from "@vrooli/proto-types/vrooli-onboarding/v1/managed/managed_pb";
import { t } from "../../i18n";
import { size } from "../../lib/words";
import { Facts } from "../pieces/words";

export type ManagedPlanMode = "install" | "update" | "repair";

const shortDigest = (digest: string): string => (digest.length > 12 ? `${digest.slice(0, 12)}…` : digest);

/** The immutable selection a person reviews before one signed managed release is installed. */
export function ManagedPlanFacts({ plan, mode, sourceName, sourceDetail }: {
  plan: ManagedPlan;
  mode: ManagedPlanMode;
  sourceName: string;
  sourceDetail?: string;
}) {
  const minimal = plan.profile === "minimal" ? t("managed.minimal") : plan.profile;
  return (
    <>
      <Facts
        facts={[
          [t("managed.version"), plan.version],
          plan.revision && [t("managed.build"), shortDigest(plan.revision)],
          plan.manifestSha256 && [t("managed.identity"), shortDigest(plan.manifestSha256)],
          [t("managed.source"), sourceName],
          sourceDetail && [t("managed.publisher"), sourceDetail],
          [t("managed.includes"), t("managed.includesValue")],
          [t("managed.profile"), minimal],
          plan.repair && [t("managed.repairPlan"), t("managed.yes")],
          !plan.repair && plan.previousSha256 && [t("managed.keepsPrevious"), shortDigest(plan.previousSha256)],
          plan.downloadBytes > 0n && [t("managed.download"), size(plan.downloadBytes)],
          plan.localBytes > 0n && [t("managed.local"), size(plan.localBytes)],
          plan.acquiredBytes > 0n && [t("managed.acquired"), size(plan.acquiredBytes)],
          plan.retainedBytes > 0n && [t("managed.retained"), size(plan.retainedBytes)],
          plan.reuseBytes > 0n && [t("managed.reuse"), size(plan.reuseBytes)],
          ...plan.volumes.flatMap((volume): [string, string][] => [[
            t("managed.volume", { uses: volume.uses.join(", "), drive: volume.drive }),
            t("managed.volumeValue", { free: size(volume.freeBytes), needed: size(volume.peakBytes + volume.reserveBytes), reserve: size(volume.reserveBytes) }),
          ]]),
          [t("managed.reviewDigest"), <code key="digest">{plan.reviewSha256}</code>],
        ]}
      />
      <p className="fine">{t(`managed.note.${mode}`)}</p>
    </>
  );
}
