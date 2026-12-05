import { useEffect, useState, useSyncExternalStore } from "react";
import { Moon, Settings, Sun } from "lucide-react";
import { AppShell as LibraryAppShell } from "@vrooli/react-component-library/AppShell/2";
import { NavLink, Outlet, useLocation, useNavigate } from "react-router-dom";

import { hasCachedReads, subscribeCachedReads } from "../api/offlineReads";
import { ensureWorkspace } from "../api/workspace";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { useTheme } from "../theme/themeContext";
import { NAV_ITEMS } from "./navItems";

const primaryNavigation = NAV_ITEMS.filter((item) => item.key !== "settings");

function subscribeConnection(listener: () => void) {
  window.addEventListener("online", listener);
  window.addEventListener("offline", listener);
  return () => {
    window.removeEventListener("online", listener);
    window.removeEventListener("offline", listener);
  };
}
const isOnline = () => navigator.onLine;

/** Shared RCL shell for the six-route planner. */
export function AppShell() {
  const { t } = useTranslation();
  const { pathname } = useLocation();
  const isCooking = pathname.startsWith("/cook/");
  const navigate = useNavigate();
  const { resolved, setTheme } = useTheme();
  const evening = resolved === "dark";
  const online = useSyncExternalStore(subscribeConnection, isOnline);
  const usingCachedReads = useSyncExternalStore(subscribeCachedReads, hasCachedReads);
  const [demoActive, setDemoActive] = useState(false);
  useEffect(() => {
    let active = true;
    void ensureWorkspace().then(({ id }) => {
      if (active) setDemoActive(id === "nooch-demo");
    }).catch(() => { /* The routed screen presents workspace loading failures. */ });
    return () => { active = false; };
  }, []);
  const brand = <span className="nooch-wordmark">{t(strings.layout.brand)}{demoActive && <small>{t(strings.layout.demo)}</small>}</span>;

  return (
    <LibraryAppShell
      className={isCooking ? "nooch-shell nooch-shell-cooking" : "nooch-shell"}
      density="sidebar"
      header={<NavLink className="nooch-mobile-brand" to="/">{brand}</NavLink>}
      mobileNav="tabs"
      mainMode="scroll"
      brand={brand}
      brandHref="/"
      items={primaryNavigation.map((item) => ({
        id: item.key,
        href: item.path,
        label: t(item.labelKey),
        icon: item.icon,
        current: item.end ? pathname === item.path : pathname === item.path || pathname.startsWith(`${item.path}/`),
        mobile: true,
        testId: selectors.layout.navLink({ key: item.key }),
      }))}
      utility={(
        <div className="flex items-center gap-2">
          <button
            className="app-icon-button"
            type="button"
            aria-label={t(evening ? strings.layout.lightAppearance : strings.layout.eveningAppearance)}
            onClick={() => setTheme(evening ? "light" : "dark")}
          >
            {evening ? <Sun aria-hidden="true" /> : <Moon aria-hidden="true" />}
          </button>
          <NavLink
            className="app-icon-button nooch-settings-link"
            aria-label={t(strings.layout.nav.settings)}
            to="/settings"
            aria-current={pathname === "/settings" ? "page" : undefined}
            data-testid={selectors.layout.navLink({ key: "settings" })}
          >
            <Settings aria-hidden="true" />
          </NavLink>
        </div>
      )}
      renderLink={(item, { href, children, ...props }) => (
        <NavLink to={href} end={item.id === "today"} {...props}>{children}</NavLink>
      )}
      onNavigate={(item) => { void navigate(item.href); }}
      navigationLabel={t(strings.layout.navigationLabel)}
      mobileNavigationLabel={t(strings.layout.mobileNavigationLabel)}
      skipLabel={t(strings.layout.skipToContent)}
      menuLabel={t(strings.layout.openNavigation)}
      closeLabel={t(strings.layout.closeNavigation)}
      testId={selectors.layout.shell}
    >
      <div className="app-page-frame">
        {(!online || usingCachedReads) && <p role="status" className="app-offline-notice">{t(online ? strings.layout.cachedReadNotice : strings.layout.offlineNotice)}</p>}
        <Outlet />
      </div>
    </LibraryAppShell>
  );
}
