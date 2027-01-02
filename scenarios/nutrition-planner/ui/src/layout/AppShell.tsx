import { useEffect, useState, useSyncExternalStore } from "react";
import { NavLink, Outlet, useLocation } from "react-router-dom";

import { NoochIcon } from "../nooch/icons";

import { useOnline } from "../api/connectivity";
import { hasCachedReads, subscribeCachedReads } from "../api/offlineReads";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { useCompactRail, useIsPhone } from "../lib/useBreakpoint";
import { useCaptureRevision } from "./capture";
import { ShellTools, type Tool } from "./ShellTools";
import { useWorkspaceAccess } from "./useLiveChanges";
import { useShellSummary } from "./useShellSummary";
import { NAV_ITEMS, isNavItemActive, type NavItem } from "./navItems";
import { NoochLeaf, NoochMark } from "./NoochMark";
import { PageTopbar } from "./PageTopbar";
import { errorMessage } from "../lib/errorMessage";

const primaryNavigation = NAV_ITEMS.filter((item) => item.key !== "settings");
const settingsItem = NAV_ITEMS.find((item) => item.key === "settings");

/**
 * The Nooch shell (Web Studio redesign v3): a warm-kitchen rail on desktop and
 * a floating tab bar on the phone. It owns the appearance control, the skip
 * link and the offline notice; every destination is data-driven from
 * `navItems` so the rail and the tab bar can never drift.
 */
export function AppShell() {
  const { t } = useTranslation();
  const { pathname } = useLocation();
  const intake = useCaptureRevision("intake");
  const stock = useCaptureRevision("stock");
  const revision = pathname === "/" ? `${intake}-${stock}` : pathname === "/nutrition" ? intake : ["/groceries", "/kitchen"].includes(pathname) ? stock : 0;
  const isCooking = pathname.startsWith("/cook/");
  const isPhone = useIsPhone();
  const [minutes, setMinutes] = useState<number>();
  const [tool, setTool] = useState<Tool>();
  const compact = useCompactRail();
  const access = useWorkspaceAccess();
  const liveState = access.state;
  const { demoActive, groceryCount, fasting } = useShellSummary(!isCooking && !access.accessLost);
  const badge = groceryCount > 0 && <span className="badge">{groceryCount}</span>;
  const online = useOnline();
  const usingCachedReads = useSyncExternalStore(subscribeCachedReads, hasCachedReads);
  const [railChoice, setRailChoice] = useState(() => {
    try { return window.localStorage.getItem("nooch.railMini"); } catch { return null; }
  });
  const railMini = railChoice === null ? compact : railChoice === "1";
  const toggleRail = () => {
    const next = railMini ? "0" : "1";
    setRailChoice(next);
    try { window.localStorage.setItem("nooch.railMini", next); } catch { /* Session only. */ }
  };
  useEffect(() => {
    if (access.accessLost) {
      setTool(undefined);
      setMinutes(undefined);
    }
  }, [access.accessLost]);
  useEffect(() => {
    if (access.accessLost || isCooking || tool) return;
    function shortcut(event: KeyboardEvent) {
      if (event.defaultPrevented || event.isComposing) return;
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
        event.preventDefault();
        setTool("capture");
      } else if (!isPhone && event.key === "[" && !(event.target as HTMLElement).closest("input,textarea,select,[contenteditable]")) {
        toggleRail();
      }
    }
    window.addEventListener("keydown", shortcut);
    return () => window.removeEventListener("keydown", shortcut);
  });
  const navClass = (item: NavItem, base: string) => ({ isActive }: { isActive: boolean }) =>
    `${base}${isActive || (!item.end && isNavItemActive(item, pathname)) ? " on" : ""}`;

  const tab = (key: NavItem["key"]) => {
    const item = NAV_ITEMS.find(entry => entry.key === key);
    if (!item) return null;
    return <NavLink to={item.path} end={item.end} className={navClass(item, "pb")} data-testid={selectors.layout.navTab({key})}>
      {item.icon}<span>{t(key === "groceries" ? strings.layout.shop : item.labelKey)}</span>
      {key === "groceries" && badge}
    </NavLink>;
  };
  const moreActive = NAV_ITEMS.some(item => !["today", "week", "groceries"].includes(item.key) && isNavItemActive(item, pathname));
  if (access.accessLost) {
    return (
      <div className={`nooch nooch-shell${isPhone ? " phone" : ""}`} data-testid={selectors.layout.shell}>
        <div className="nooch-app">
          <div className="main">
            <main className="content" id={selectors.layout.main} data-testid={selectors.layout.main}>
              <div className="app-page-frame fresh">
                <section className="app-route-error" aria-labelledby="access-lost-title">
                  <h1 id="access-lost-title" data-testid="live-update-notice">{t(strings.layout.livePermissionLost)}</h1>
                  {access.retryError !== null && access.retryError !== undefined && (
                    <p role="alert">{errorMessage(access.retryError, t)}</p>
                  )}
                  <button type="button" onClick={() => void access.retry()} disabled={access.retrying}>
                    {t(strings.errorBoundary.retry)}
                  </button>
                </section>
              </div>
            </main>
          </div>
        </div>
      </div>
    );
  }
  return (
    <div
      className={`nooch nooch-shell${isPhone ? " phone" : ""}${isCooking ? " nooch-shell-cooking is-cooking" : ""}`}
      data-testid={selectors.layout.shell}
    >
      <a className="nooch-skip" href={`#${selectors.layout.main}`} data-testid={selectors.layout.skip}>
        {t(strings.layout.skipToContent)}
      </a>
      <div className="nooch-app">
        <nav
          className={`rail${railMini ? " mini" : ""}`}
          data-testid={selectors.layout.navigation}
          aria-label={t(strings.layout.navigationLabel)}
          hidden={isPhone || isCooking}
        >
          <div className="brand" data-testid={selectors.layout.brand}>
            <NoochMark />
            <span className="wm">{t(strings.layout.brand)}</span>
            {demoActive && <small className="nooch-demo-pill">{t(strings.layout.demo)}</small>}
            <button type="button" className="ib sm" aria-label={t(strings.layout.collapseRail)} title={t(strings.layout.collapseRail)} onClick={toggleRail}>
              <NoochIcon name="chevl" size={16} />
            </button>
          </div>
          {primaryNavigation.map((item) => (
            <NavLink
              aria-label={t(item.labelKey)} title={railMini ? t(item.labelKey) : undefined}
              key={item.key}
              to={item.path}
              end={item.end}
              className={navClass(item, "nav")}
              data-testid={selectors.layout.navLink({ key: item.key })}
            >
              {item.icon}
              <span className="nl">{t(item.labelKey)}</span>
              {item.key === "groceries" && badge}
            </NavLink>
          ))}
          <div className="railfoot">
            {railMini && (
              <button type="button" className="nav" aria-label={t(strings.layout.expandRail)} title={t(strings.layout.expandRail)} onClick={toggleRail}>
                <NoochIcon name="chevr" size={18} />
              </button>
            )}
            {fasting}
            {settingsItem && (
              <NavLink
                aria-label={t(settingsItem.labelKey)} title={railMini ? t(settingsItem.labelKey) : undefined}
                to={settingsItem.path}
                className={navClass(settingsItem, "nav")}
                data-testid={selectors.layout.navLink({ key: "settings" })}
              >
                {settingsItem.icon}
                <span className="nl">{t(settingsItem.labelKey)}</span>
              </NavLink>
            )}
          </div>
        </nav>
        <div className="main">
          <div className="light" aria-hidden="true">
            <div className="pane" />
            <div className="leaf"><NoochLeaf /></div>
            <div className="leaf b"><NoochLeaf /></div>
          </div>
          <main className="content" id={selectors.layout.main} data-testid={selectors.layout.main}>
            <div className="app-page-frame fresh">
              {!isCooking && <PageTopbar open={setTool} />}
              {(!online || usingCachedReads) && <p role="status" className="app-offline-notice">{t(online ? strings.layout.cachedReadNotice : strings.layout.offlineNotice)}</p>}
              {liveState === "offline" && <p role="status" data-testid="live-update-notice" className="app-offline-notice">{t(strings.layout.liveDisconnected)}</p>}
              <Outlet key={revision} context={{ openCapture: () => setTool("capture"), openMovement: () => setTool("movement"), openPrep: (value: number) => {
                setMinutes(value);
                setTool("prep");
              } }} />
            </div>
          </main>
        </div>
      </div>
      <nav
        className="phonebar"
        data-testid={selectors.layout.tabs}
        aria-label={t(strings.layout.mobileNavigationLabel)}
        hidden={!isPhone || isCooking}
      >
        {tab("today")}
        {tab("week")}
        <button className="pb add" aria-label={t(strings.layout.captureHint)} onClick={() => setTool("capture")}><span><NoochIcon name="plus" size={24} /></span></button>
        {tab("groceries")}
        <button className={moreActive ? "pb on" : "pb"} aria-expanded={tool === "more"} onClick={() => setTool("more")}><NoochIcon name="more" size={22} />{t(strings.layout.more)}</button>
      </nav>
      <ShellTools tool={tool} minutes={minutes} close={() => { setTool(undefined); setMinutes(undefined); }} />
    </div>
  );
}
