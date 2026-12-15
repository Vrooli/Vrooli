import { AppShell as LibraryAppShell } from "@vrooli/react-component-library/AppShell/2";
import { SelectControl } from "../components/ui/select-control";
import { Outlet, useLocation, useNavigate } from "react-router-dom";

import { LumeMark } from "../components/ui/lume-mark";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { useTheme } from "../theme/ThemeProvider";
import { isThemeChoice, THEME_CHOICES, THEME_CHOICE_LABEL } from "../theme/themeChoiceLabel";
import { NAV_ITEMS } from "./navItems";

const PHONE_TAB_KEYS = new Set(["home", "workspace", "library", "select"]);

function ShellUtility() {
  const { t } = useTranslation();
  const { choice, setTheme } = useTheme();

  return (
    <label data-testid={selectors.theme.switcher} className="flex items-center gap-2 text-xs text-app-muted-foreground">
      <span className="sr-only">{t(strings.theme.switcherLabel)}</span>
      <SelectControl
        value={choice}
        onChange={(event) => {
          const value = event.currentTarget.value;
          if (isThemeChoice(value)) setTheme(value);
        }}
        data-testid={selectors.theme.select}
        aria-label={t(strings.theme.switcherLabel)}
        className="rounded-control border border-app-border bg-app-surface px-2 py-1 text-app-foreground"
      >
        {THEME_CHOICES.map((theme) => (
          <option key={theme} value={theme}>{t(THEME_CHOICE_LABEL[theme])}</option>
        ))}
      </SelectControl>
    </label>
  );
}

export function AppShell() {
  const { t } = useTranslation();
  const { pathname } = useLocation();
  const navigate = useNavigate();

  return (
    <LibraryAppShell
      density="sidebar"
      // Put the four everyday studio routes on the phone bar; keep the full
      // tool collection reachable from the menu.
      mobileNav="menu-tabs"
      mainMode="scroll"
      brand={<span data-testid={selectors.app.title} className="flex items-center gap-2"><LumeMark size={22} />{t(strings.app.title)}</span>}
      brandHref="/"
      items={NAV_ITEMS.map((item) => {
        const Icon = item.icon;
        return {
          id: item.key,
          href: item.path,
          label: t(item.labelKey),
          icon: <Icon size={16} aria-hidden />,
          current: item.end ? pathname === item.path : pathname === item.path || pathname.startsWith(`${item.path}/`),
          mobile: PHONE_TAB_KEYS.has(item.key),
          testId: selectors.layout.navLink({ key: item.key }),
        };
      })}
      utility={<ShellUtility />}
      onNavigate={(item) => { void navigate(item.href); }}
      navigationLabel={t(strings.layout.sidebarLabel)}
      mobileNavigationLabel={t(strings.layout.bottomNavLabel)}
      sidebarStorageKey="image-tools.sidebar-width"
      testId={selectors.layout.shell}
    >
      <Outlet />
    </LibraryAppShell>
  );
}
