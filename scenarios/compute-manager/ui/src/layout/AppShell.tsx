import { Landmark, Monitor, Moon, Plus, Server, Sun, Wallet, type LucideIcon } from "lucide-react";
import { ActivityBell } from "@vrooli/compute-ui";
import { Suspense } from "react";
import { Link, Outlet, useLocation } from "react-router-dom";

import { paths } from "../app/paths";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { useTheme } from "../theme/ThemeProvider";

const PAGES = [
  { key: "home", label: strings.nav.home, to: paths.home, icon: Monitor },
  { key: "more", label: strings.nav.more, to: paths.more, icon: Plus },
  { key: "costs", label: strings.nav.costs, to: paths.costs, icon: Wallet },
  { key: "accounts", label: strings.nav.accounts, to: paths.accounts, icon: Landmark },
] as const satisfies readonly { key: string; label: string; to: string; icon: LucideIcon }[];

export function AppShell() {
  const { t } = useTranslation();
  const { resolved, setTheme } = useTheme();
  const { pathname } = useLocation();
  const dark = resolved === "dark";

  return (
    <div className="vc cm">
      <a className="cm-skip" href="#page">{t(strings.nav.skip)}</a>
      <header className="cm-top">
        <Link className="cm-logo" to={paths.home} data-testid={selectors.layout.brand}>
          <Server size={26} aria-hidden="true" />
          <b>{t(strings.app.title)}</b>
        </Link>
        <nav aria-label={t(strings.nav.pages)} data-testid={selectors.layout.navigation}>
          {PAGES.map(({ key, label, to, icon: Icon }) => (
            <Link
              key={key}
              to={to}
              data-testid={selectors.layout.navLink({ key })}
              // A computer is one of "Computers", so that stays marked.
              aria-current={pathname === to || (key === "home" && pathname.startsWith("/computers/")) ? "page" : undefined}
            >
              <Icon size={19} aria-hidden="true" />
              <span>{t(label)}</span>
            </Link>
          ))}
        </nav>
        <span className="cm-tools">
          <ActivityBell data-testid={selectors.layout.activity} />
          <button
            type="button"
            className="vc-i"
            data-testid={selectors.layout.theme}
            aria-label={t(dark ? strings.nav.light : strings.nav.dark)}
            onClick={() => { setTheme(dark ? "light" : "dark"); }}
          >
            {dark ? <Sun size={20} aria-hidden="true" /> : <Moon size={20} aria-hidden="true" />}
          </button>
        </span>
      </header>
      <main id="page" className="cm-w" data-testid={selectors.layout.main}>
        <Suspense fallback={<div className="cm-opening" aria-busy="true" />}>
          <Outlet />
        </Suspense>
      </main>
    </div>
  );
}
