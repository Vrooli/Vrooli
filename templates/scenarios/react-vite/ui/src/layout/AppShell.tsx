import { Outlet, useLocation, useNavigate } from "react-router-dom";

import { AppShell as LibraryAppShell, type AppShellNavItem } from "@vrooli/react-component-library/AppShell/2";

import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { BrandMark } from "./BrandMark";
import { NAV_ITEMS, isNavItemActive } from "./navItems";

// Choose shell options using docs/guides/choosing-ui.md.
export function AppShell() {
  const { t } = useTranslation();
  const { pathname } = useLocation();
  const navigate = useNavigate();

  const items: AppShellNavItem[] = NAV_ITEMS.map((item) => ({
    id: item.key,
    label: t(item.labelKey),
    href: item.path,
    icon: item.icon,
    current: isNavItemActive(item, pathname),
    testId: selectors.layout.navLink({ key: item.key }),
  }));

  return (
    <LibraryAppShell
      brand={<span data-testid={selectors.app.title}>{t(strings.app.title)}</span>}
      brandMark={<BrandMark />}
      brandHref="/"
      items={items}
      density="sidebar"
      mobileNav="tabs"
      mainMode="scroll"
      onNavigate={(item) => navigate(item.href)}
      navigationLabel={t(strings.layout.navigationLabel)}
      mobileNavigationLabel={t(strings.layout.mobileNavigationLabel)}
      skipLabel={t(strings.layout.skipToContent)}
      menuLabel={t(strings.layout.openNavigation)}
      closeLabel={t(strings.layout.closeNavigation)}
      sidebarStorageKey="{{SCENARIO_ID}}.sidebar-width"
      testId={selectors.layout.shell}
    >
      <Outlet />
    </LibraryAppShell>
  );
}
