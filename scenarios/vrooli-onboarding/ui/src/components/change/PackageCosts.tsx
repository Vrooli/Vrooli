import { ChangeKind, type PlanChangeResponse } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { t } from "../../i18n";
import { costsOf, downloadOf } from "../../lib/plan";
import { and } from "../../lib/words";
import { Facts } from "../pieces/words";

const exact = (amount: bigint) => t("cost.exact", { bytes: amount.toLocaleString() });

// Round up to a whole MiB for the setup check. In GiB, rounding to one
// decimal can overstate the threshold by over 100 MiB.
const mib = 1024n * 1024n;
const gib = mib * 1024n;
const inMiB = (amount: bigint) => t("cost.mib", { n: ((amount + mib - 1n) / mib).toLocaleString() });

function bound(amount: bigint): string {
  if (amount >= gib) return t("cost.gib", { n: Number((10n * amount + gib - 1n) / gib) / 10 });
  return inMiB(amount);
}

export function PackageCosts({ plan }: { plan: PlanChangeResponse }) {
  const drives = costsOf(plan);
  if (!plan.desktop || !drives.length) return null;
  const { bytes, complete } = downloadOf(plan.changes);
  const total = drives.reduce((sum, cost) => sum + cost.retained + cost.recovery, 0n);
  const peak = drives.reduce((sum, cost) => sum + cost.peak, 0n);
  const reserve = drives.reduce((sum, cost) => sum + cost.reserve, 0n);
  const additions = plan.changes.filter((change) => change.kind === ChangeKind.ADD_APP && change.space.length);
  const versions = plan.changes.filter((change) => change.version).map((change) => [change.subjectName, change.version].join(" "));
  return (
    <section className="package-costs" aria-label={t("cost.title")}>
      <Facts facts={[
        [t("cost.account"), plan.computer?.name || t("cost.local")],
        drives.length === 1 && !!drives[0]?.drive && [t("cost.volume"), drives[0].drive],
        [t("cost.download"), complete ? bytes ? bound(bytes) : t("cost.zero") : t("cost.unknown")],
        [t(drives.some(({ recovery }) => recovery > 0n) ? "cost.keepWithCopy" : "cost.keep"), bound(total)],
        [t("cost.peak"), bound(peak)],
        drives.length === 1 && reserve > 0n && [t("cost.minimum"), inMiB(peak + reserve)],
      ]} />
      <p>{t("cost.includes")} {drives.length > 1
        ? t("cost.several")
        : reserve > 0n && t("cost.needs", { reserve: bound(reserve) })}</p>
      {additions.length ? <p>{t("cost.terms")}</p> : null}
      <details className="more">
        <summary>{t("cost.details")}</summary>
        {versions.length ? <p>{and(versions)}</p> : null}
        {complete ? <p>{t("cost.transfer", { bytes: exact(bytes) })}</p> : null}
        {drives.map((drive, index) => (
          <div key={index}>
            <h3>{t(drive.uses.has("apps") ? "cost.apps" : "cost.data", { drive: drive.drive || index + 1 })}</h3>
            {drive.estimated ? <p>{t("cost.bound")}</p> : null}
            <Facts facts={[
              [t("cost.free"), exact(drive.free)],
              [t("cost.reuse"), exact(drive.reuse)],
              [t("cost.expanded"), exact(drive.retained)],
              [t("cost.backup"), exact(drive.recovery)],
              [t("cost.buffer"), exact(drive.allowance)],
              [t("cost.peak"), exact(drive.peak)],
              [t("cost.reserve"), exact(drive.reserve)],
              [t("cost.minimum"), exact(drive.peak + drive.reserve)],
            ]} />
          </div>
        ))}
        <p>{t("cost.future")}</p>
      </details>
    </section>
  );
}
