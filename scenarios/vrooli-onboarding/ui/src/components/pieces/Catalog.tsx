import { type Eligibility, Shelf, type SiteStatus } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { useState } from "react";
import { LOCAL } from "../../api/answer";
import { useApi } from "../../api/context";
import { useAppsHere, useCheckCatalog } from "../../hooks/useLibrary";
import { t } from "../../i18n";
import { catalogMessage, hasList } from "../../lib/catalog";
import { SetupReport } from "./SetupReport";
import { Go, Press } from "./controls";
import { Note } from "./words";

/** With no client installed a refresh would repeat the same local failure. */
export function CatalogCheck({ site }: { site?: SiteStatus }) {
  const check = useCheckCatalog();
  const message = catalogMessage(site);
  if (!site || (!message && !site.canRefresh)) return null;
  const working = check.isPending || site.refreshing;
  return (
    <div className="catalog-check">
      <div role="status">
        {message ? <Note icon={hasList(site) && !site.viewOnly && !site.refusedReason ? "tick" : "mind"}>{message}</Note> : null}
        {check.isError ? <Note icon="mind" tone="bad">{t("catalog.retryFailed")}</Note> : null}
      </div>
      {site.canRefresh ? <button type="button" className="textbutton" disabled={working} onClick={() => { check.mutate(); }}>
        {working ? t("wait.looking") : t("catalog.check")}
      </button> : null}
      {!working && site.desktop && (site.viewOnly || site.refusedReason || !site.fresh || (!site.reachable && site.triedAt)) ? <SetupReport issue={{ stage: "catalog", site }} /> : null}
    </div>
  );
}

/** An open offer may disappear. Ask the signed list owner for a new
 * answer when possible. An edition without that client needs a way out. */
export function OfferRecovery({ eligibility }: { eligibility?: Eligibility }) {
  const { data } = useAppsHere();
  if (data?.site?.canRefresh) return (
    <>
      <CatalogCheck site={data.site} />
      <div className="acts"><Go to="/apps/more" className="mainlink">{t("want.all")}</Go></div>
      {eligibility && data.site.fresh && data.site.reachable && !data.site.refusedReason ? <SetupReport issue={{ stage: "requirements", eligibility }} /> : null}
    </>
  );
  return (
    <>
      <div className="acts"><CatalogExit primary /></div>
      {eligibility ? <SetupReport issue={{ stage: "requirements", eligibility }} /> : null}
    </>
  );
}

/** A fresh installation may contain only the host. Show a real way out,
 * while preserving access to apps and data that are already here. */
export function CatalogExit({ primary = false, onlyClose = false }: { primary?: boolean; onlyClose?: boolean }) {
  const { target } = useApi();
  const { data, isFetching } = useAppsHere();
  const [failed, setFailed] = useState(false);
  if (isFetching && !data) return onlyClose ? null : <span role="status">{t("wait.looking")}</span>;
  const available = data && (data.kept.length || data.unreadable.length || data.apps.some(({ shelf }) => shelf === Shelf.YOURS || shelf === Shelf.PUT_AWAY));
  const link = primary ? "mainlink" : "textbutton";
  if (available) return onlyClose ? null : <Go to="/apps" className={link}>{t("want.mine")}</Go>;
  const close = target === LOCAL && window.desktop?.close;
  if (!close) return onlyClose ? null : <Go to="/" className={link}>{t("act.notNow")}</Go>;
  return (
    <>
      <Press look={primary ? "main" : "quiet"} onClick={() => { void close().catch(() => { setFailed(true); }); }}>{t("catalog.close")}</Press>
      {failed ? <p role="alert">{t("catalog.useWindow")}</p> : null}
    </>
  );
}
