import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { routesClient, type ListRoutesResponse } from "../api/routes";
import { listExposures } from "../api/exposure";
import { listEvents } from "../api/recovery";
import { useAccessHistory } from "./useChecks";
import { Icon, Label, Square, Vista, Dialog } from "./parts";
import { library } from "./library";
import { useSessionReminders, readActivityDays } from "./preferences";
import AccessFlow from "./AccessFlow";
import Operations, { IncidentBanner } from "./Operations";
import { Catalog, AppRow, EventRow, type Entry } from "./Catalog";
import { paths } from "./types";
import type { Action, Page, RemoteApp, SharedProps } from "./types";
import "./atlas.css";

const pageLabels = {
  Overview: strings.remote.overview,
  "Your apps": strings.remote.yourApps,
  Devices: strings.remote.devices,
  Activity: strings.remote.activity,
  Connections: strings.remote.connections,
  Diagnostics: strings.remote.diagnostics,
  Settings: strings.remote.settings,
};
const icons: Record<Page, string> = {
  Overview: "monitor",
  "Your apps": "layout-grid",
  Devices: "smartphone",
  Activity: "history",
  Connections: "network",
  Diagnostics: "activity",
  Settings: "settings-2",
};
function Brand({ mobile = false }) {
  const { t } = useTranslation();
  return (
    <div
      className={mobile ? "brand mobile" : "brand"}
      data-testid={mobile ? undefined : "app-title"}
    >
      <svg viewBox="0 0 40 40" fill="none" stroke="#275ce1" strokeWidth="4.3">
        <path d="M3 35V20a17 17 0 0 1 34 0v15M10 35V20a10 10 0 0 1 20 0v15M17 35V20a3 3 0 0 1 6 0v15" />
      </svg>
      {t(strings.remote.tunnelManager)}
    </div>
  );
}
function Welcome({ add, explore }: { add: () => void; explore: () => void }) {
  const { t } = useTranslation();
  return (
    <div className="intro stack">
      <Brand />
      <div className="box">
        <Vista on={false} />
        <div className="pad stack">
          <h1>{t(strings.remote.takeYourAppsWithYou)}</h1>
          <p>{t(strings.remote.openAnAppFromYourPhone)}</p>
          <div className="steps">
            {[
              [
                "layout-grid",
                t(strings.remote.chooseOneApp),
                t(strings.remote.everythingElseStaysLocal),
              ],
              [
                "lock-keyhole",
                t(strings.remote.confirmYourAccount),
                t(strings.remote.checkWhoCanSignIn),
              ],
              [
                "smartphone",
                t(strings.remote.tryItOnYourPhone),
                t(strings.remote.scanTheCodeOverMobileData),
              ],
            ].map(([icon = "monitor", title, detail]) => (
              <div key={title}>
                <Square name={icon} />
                <Label title={title} detail={detail} />
              </div>
            ))}
          </div>
          <div className="row wrap">
            <button className="primary" onClick={add}>
              <Icon name="arrow-right" />
              {t(strings.remote.chooseMyFirstApp)}
            </button>
            <button className="flat link" onClick={explore}>
              {t(strings.remote.exploreWithAccessOff)}
            </button>
          </div>
        </div>
      </div>
      <small>{t(strings.remote.nothingIsSharedUntilYouApprove)}</small>
    </div>
  );
}
// The route list changes with grants. The installed-app catalog comes from
// disk and can be reused across polls until installation changes are likely.
async function inventory(client: ReturnType<typeof useQueryClient>) {
  const key = ["installed-apps"];
  const snapshot =
    client.getQueryState<ListRoutesResponse["availableApps"]>(key);
  const discover =
    !snapshot?.data ||
    snapshot.isInvalidated ||
    Date.now() - snapshot.dataUpdatedAt > 60000;
  const [manifest, exposures] = await Promise.all([
    routesClient.listRoutes({ includeAvailableApps: discover }),
    listExposures(),
  ]);
  if (discover) client.setQueryData(key, manifest.availableApps);
  return library(
    {
      ...manifest,
      availableApps: discover
        ? manifest.availableApps
        : (snapshot.data ?? manifest.availableApps),
    },
    exposures,
  );
}
function useActivity(page: Page) {
  const enabled = page === "Activity" || page === "Overview";
  const full = page === "Activity";
  const history = useAccessHistory(full, enabled);
  const limit = full ? 100 : 2;
  const recovery = useQuery({
    queryKey: ["remote-recovery", limit],
    queryFn: () => listEvents(limit),
    refetchInterval: 30000,
    enabled,
  });
  const cutoff = Date.now() - readActivityDays() * 86400000;
  const entries: Entry[] = [
    ...(history.data?.events ?? []).map((e) => ({
      title: e.text,
      detail: e.hostname,
      time: Number(e.at?.seconds) * 1000 + (e.at?.nanos ?? 0) / 1e6,
      kind: /blocked|denied/i.test(e.text)
        ? "Blocked"
        : /signed in/i.test(e.text)
          ? "Sign-ins"
          : "Access changes",
    })),
    ...(recovery.data ?? []).map((e) => ({
      title: e.action.replace(/_/g, " "),
      detail: e.trigger.replace(/_/g, " "),
      time:
        Number(e.createdAt?.seconds) * 1000 + (e.createdAt?.nanos ?? 0) / 1e6,
      kind: "Checks & settings",
    })),
  ]
    .filter((e) => e.time > cutoff)
    .sort((a, b) => b.time - a.time);
  return {
    entries,
    error: enabled ? history.error || recovery.error : null,
    pending: enabled && (history.isPending || recovery.isPending),
  };
}
export default function Home({ page }: { page: Page }) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const client = useQueryClient();
  const query = useQuery({
    queryKey: ["remote-inventory"],
    queryFn: () => inventory(client),
    refetchInterval: 15000,
  });
  const activity = useActivity(page);
  const inventoryNotice = query.isPending
    ? t(strings.remote.checkingRemoteAccess)
    : query.isError
      ? t(strings.remote.canTVerifyRemoteAccess)
      : null;
  const [modal, setModal] = useState<
    "more" | "picker" | { action: Action; app?: RemoteApp }
  >();
  const [exploring, setExploring] = useState(false);
  const apps = query.data?.registered ?? [];
  useSessionReminders(apps);
  const n = apps.filter((a) => a.active).length;
  const close = () => setModal(undefined);
  const go = (target: Page) => {
    close();
    void navigate("/" + paths[target]);
  };
  const add = () => setModal("picker");
  const start: SharedProps["start"] = (action, app) =>
    setModal({ action, app });
  const refresh = async () => {
    await client.invalidateQueries();
  };
  const shared = { apps, go, add, start, refresh };
  const first =
    page === "Overview" && query.isSuccess && !apps.length && !exploring;
  const nav = (
    target: Page,
    label: string = t(pageLabels[target]),
    more = false,
  ) => {
    const active = more
      ? ["Devices", "Diagnostics", "Settings"].includes(page)
      : target === page;
    return (
      <button
        key={target}
        className={active ? "active" : ""}
        aria-current={active ? "page" : undefined}
        onClick={more ? () => setModal("more") : () => go(target)}
      >
        <Icon name={more ? "menu" : icons[target]} />
        {label}
      </button>
    );
  };
  const view = (target: Page, text = t(strings.remote.viewAll)) => (
    <button className="flat link" onClick={() => go(target)}>
      <Icon name="arrow-right" />
      {text}
    </button>
  );
  const id = paths[page] || "overview";
  const header = (title: string, detail: string, withAdd = false) => (
    <header>
      <div className="row spread">
        <h1>{title}</h1>
        {withAdd && query.isSuccess && (
          <button
            className={page === "Overview" ? "primary desktop" : "primary"}
            onClick={add}
          >
            <Icon name="plus" />
            {t(strings.remote.addApp)}
          </button>
        )}
      </div>
      <p>{detail}</p>
    </header>
  );
  const historyError = activity.error && (
    <p role="alert">
      {t(strings.remote.someActivityCouldnTBeLoaded)}{" "}
      <button onClick={() => void refresh()}>{t(strings.remote.retry)}</button>
    </p>
  );
  return (
    <div
      className="atlas"
      data-testid={"page-" + id}
      role="region"
      aria-label={t(pageLabels[page])}
      data-experience-state={
        query.isError && !query.data
          ? "request-error"
          : query.isError || activity.error
            ? "partial"
            : query.isPending || activity.pending
              ? "loading"
              : "ready"
      }
      data-experience-surface={id + "-results"}
    >
      {first ? (
        <Welcome add={add} explore={() => setExploring(true)} />
      ) : (
        <>
          <aside>
            <Brand />
            {nav("Overview")}
            {nav("Your apps")}
            {nav("Devices")}
            {nav("Activity")}
            <div className="cap">{t(strings.remote.manageLabel)}</div>
            {nav("Connections")}
            {nav("Diagnostics")}
            {nav("Settings")}
            <div style={{ marginTop: "auto", paddingTop: 32 }}>
              <button onClick={() => go("Diagnostics")}>
                <Square name="monitor" />
                <Label
                  title={t(strings.remote.thisComputerLabel)}
                  detail={t(strings.remote.checkConnection)}
                />
              </button>
            </div>
          </aside>
          <main key={page} aria-label={t(strings.layout.mainLabel)}>
            <article>
              <Brand mobile />
              {query.isError && (
                <div role="alert" className="box pad">
                  {t(strings.remote.canTVerifyRemoteAccess)}{" "}
                  {query.error.message}{" "}
                  <button onClick={() => void refresh()}>
                    {t(strings.remote.retry)}
                  </button>
                </div>
              )}
              {page === "Overview" ? (
                <>
                  {header(
                    t(strings.remote.remoteAccess),
                    t(strings.remote.chooseWhichAppsYouCanOpen),
                    true,
                  )}
                  <IncidentBanner {...shared} />
                  {query.isPending && (
                    <p role="status">
                      {t(strings.remote.checkingRemoteAccess)}
                    </p>
                  )}
                  {query.isSuccess && (
                    <>
                      <div className="box">
                        <Vista on={n > 0} />
                        <div className="row item summary">
                          <Square name={n ? "shield-check" : "monitor"} />
                          <Label
                            title={
                              n
                                ? String(n) +
                                  (n === 1
                                    ? t(strings.remote.app)
                                    : t(strings.remote.apps)) +
                                  t(strings.remote.configuredForRemoteAccess)
                                : t(strings.remote.remoteAccessIsOffLabel)
                            }
                            detail={
                              n
                                ? t(
                                    strings.remote
                                      .keepHostAwake,
                                  )
                                : t(strings.remote.thisComputerReadyToConnect)
                            }
                          />
                          {n ? (
                            <button
                              className="red"
                              onClick={() => start("endAll")}
                            >
                              {t(strings.remote.endAllAccess)}
                            </button>
                          ) : (
                            <button onClick={() => go("Connections")}>
                              {t(strings.remote.checkSetup)}
                            </button>
                          )}
                        </div>
                      </div>
                      <div className="section row spread">
                        <h2>{t(strings.remote.yourApps)}</h2>
                        {view(
                          "Your apps",
                          t(strings.remote.viewAllLabel) +
                            String(apps.length) +
                            ")",
                        )}
                      </div>
                      {apps.length ? (
                        <div className="box">
                          {apps.slice(0, 3).map((app, index) => (
                            <AppRow
                              key={app.route.id}
                              {...{ app, index, start }}
                            />
                          ))}
                        </div>
                      ) : (
                        <button className="primary" onClick={add}>
                          {t(strings.remote.chooseYourFirstApp)}
                        </button>
                      )}
                      <button className="mobile wide" onClick={add}>
                        <Icon name="plus" />
                        {t(strings.remote.addApp)}
                      </button>
                    </>
                  )}
                  <div className="section row spread">
                    <h2>{t(strings.remote.recentActivity)}</h2>
                    {view("Activity")}
                  </div>
                  {historyError}
                  {activity.entries.length ? (
                    <div className="box">
                      {activity.entries.slice(0, 2).map((entry, i) => (
                        <EventRow key={i} entry={entry} />
                      ))}
                    </div>
                  ) : (
                    !activity.error && (
                      <p>
                        {activity.pending
                          ? t(strings.remote.loadingActivity)
                          : t(strings.remote.noRecentActivity)}
                      </p>
                    )
                  )}
                </>
              ) : page === "Your apps" ? (
                <>
                  {header(
                    t(strings.remote.yourApps),
                    t(strings.remote.manageRemoteAccessOnThisComputer),
                    true,
                  )}
                  {query.isPending && <p role="status">{inventoryNotice}</p>}
                  {query.isSuccess && (
                    <Catalog mode="library" apps={apps} start={start} />
                  )}
                </>
              ) : page === "Activity" ? (
                <>
                  {header(
                    t(strings.remote.activity),
                    t(strings.remote.changesOnThisComputerOverThe) +
                      String(readActivityDays()) +
                      t(strings.remote.daysLabel),
                  )}
                  {historyError}
                  {activity.pending && (
                    <p role="status">{t(strings.remote.loadingActivity)}</p>
                  )}
                  {(activity.entries.length > 0 ||
                    (!activity.pending && !activity.error)) && (
                    <Catalog
                      mode="history"
                      entries={activity.entries}
                      start={start}
                    />
                  )}
                </>
              ) : (
                <Operations
                  {...shared}
                  page={page}
                  inventoryNotice={inventoryNotice}
                />
              )}
            </article>
          </main>
          <nav>
            {nav("Overview", t(strings.remote.home))}
            {nav("Your apps", t(strings.remote.appsLabel))}
            {nav("Activity")}
            {nav("Connections", t(strings.remote.setup))}
            {nav("Settings", t(strings.remote.more), true)}
          </nav>
        </>
      )}
      {modal === "more" ? (
        <Dialog title={t(strings.remote.more)} close={close}>
          {(["Devices", "Diagnostics", "Settings"] as Page[]).map((target) => (
            <button className="choice" key={target} onClick={() => go(target)}>
              <Square name={icons[target]} />
              <Label title={t(pageLabels[target])} />
              <Icon name="chevron-right" />
            </button>
          ))}
        </Dialog>
      ) : modal === "picker" ? (
        <Dialog
          title={
            first
              ? t(strings.remote.chooseYourFirstApp)
              : t(strings.remote.addAnApp)
          }
          detail={
            first
              ? t(strings.remote.onlyThisAppWillBeIncluded)
              : t(strings.remote.chooseAnInstalledAppToSet)
          }
          close={close}
        >
          <button className="link" onClick={() => start("local")}>
            <Icon name="globe" />
            {t(strings.remote.addALocalWebApp)}
          </button>
          {query.isSuccess ? (
            <Catalog mode="picker" apps={query.data.choices} start={start} />
          ) : (
            <button onClick={() => void refresh()}>
              {t(strings.remote.retryDiscovery)}
            </button>
          )}
        </Dialog>
      ) : (
        modal && <AccessFlow {...shared} {...modal} close={close} />
      )}
    </div>
  );
}
