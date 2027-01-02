import { HostCatalogOperation as Operation } from "@vrooli/proto-types/vrooli-onboarding/v1/host/host_pb";
import { useHostCatalog } from "../../hooks/useHostCatalog";
import { t } from "../../i18n";
import { hasOperation, itemName } from "../../lib/hostCatalog";
import { few } from "../../lib/words";
import { Go } from "../pieces/controls";

const missingKey = (value: string): string => value.trim().toLowerCase().replace(/^tool:/, "");

/** Compact guidance under full setup's missing tools, using only tools the catalog explicitly offers. */
export function AccountToolGuidance({ missing, advancedPath }: { missing: string[]; advancedPath: string }) {
  const catalog = useHostCatalog();
  const names = missing.map(missingKey).filter(Boolean);
  if (!names.length) return null;
  const gitMissing = names.includes("git");
  const offered = (catalog.data?.items ?? []).filter((item) => {
    if (!hasOperation(item, Operation.ACCOUNT_TOOL)) return false;
    const keys = [missingKey(item.name), missingKey(item.id)];
    return keys.some((key) => key !== "git" && names.includes(key));
  });
  if (!gitMissing && !offered.length) return null;
  const tools = few(offered.map(itemName));
  return (
    <>
      {gitMissing ? <p className="fine">{t("fullSetup.gitManaged")}</p> : null}
      {offered.length ? (
        <p className="fine">
          {t("fullSetup.accountTools", { tools })}{" "}
          <Go to={advancedPath} className="textbutton">{t("fullSetup.openAdvanced")}</Go>
        </p>
      ) : null}
    </>
  );
}
