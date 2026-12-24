import {
  Activity,
  Bell,
  CalendarDays,
  FolderOpen,
  Gauge,
  LayoutGrid,
  MessageSquare,
  Radio,
  ScanLine,
  Settings,
} from "lucide-react";
import { lazy, Suspense, useEffect, useLayoutEffect, useState } from "react";
import { Link, Outlet, useLocation } from "react-router-dom";

import { useQueryClient } from "@tanstack/react-query";
import { onOperatorChange, operatorGeneration, useOperatorGeneration } from "../app/operator";
import { usePreferences } from "../app/preferences";
import { useTranslation } from "../i18n";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { Failure, Loading, Sheet } from "../components/Feedback";
import { AppErrorBoundary } from "../components/AppErrorBoundary";

import { StudioAccess } from "../devices/ConnectionIntro";
import { VisitorControls } from "./VisitorControls";
import { useWorkspace } from "./useWorkspace";

const ActivityLog = lazy(() => import("../devices/ActivityLog"));
const destinations = [
  ["devices", LayoutGrid],
  ["live", Radio],
  ["library", FolderOpen],
  ["runs", Activity],
  ["schedules", CalendarDays],
  ["benchmarks", Gauge],
  ["sessions", MessageSquare],
] as const;

export function AppShell() {
  const generation = useOperatorGeneration();
  const cache = useQueryClient();
  // Drop previous owner results before React mounts the next workspace.
  // The route remains intact but dialogs, confirmations and inputs close.
  useLayoutEffect(
    () =>
      onOperatorChange(() => {
        if (generation !== operatorGeneration()) cache.clear();
      }),
    [cache, generation],
  );
  return <Workspace key={generation} />;
}

function Workspace() {
  const { t } = useTranslation();
  const { example, visitor, pending, failure, retry, checking, attempted } = useWorkspace();
  const publicPage = example || visitor;
  const { pathname } = useLocation();
  const { highContrast, reduceMotion } = usePreferences();
  useEffect(() => {
    const root = document.documentElement;
    root.toggleAttribute("data-high-contrast", highContrast);
    root.toggleAttribute("data-reduce-motion", reduceMotion);
  }, [highContrast, reduceMotion]);
  const [activity, setActivity] = useState(false);
  const current = /^\/devices\/[^/]/.test(pathname) ? "live" : pathname.split("/")[1] || "devices";
  const main = destinations.find(([id]) => id === current)?.[0];
  const destination = main ?? (current === "settings" ? current : undefined);
  const routeTitle = destination ? t(strings.layout.nav[destination]) : t(strings.common.missing);
  const title = example ? t(strings.example.heading) : visitor ? t(strings.access.heading) : routeTitle;
  const accessPage = current === "devices" || current === "live" ? selectors.pages[current] : undefined;

  useEffect(() => {
    document.title = title + " · " + t(strings.app.title);
    setActivity(false);
  }, [pathname, title, t]);

  useEffect(() => {
    if (document.documentElement.scrollTop || document.body.scrollTop) window.scrollTo(0, 0);
  }, [pathname]);

  return (
    <div className={publicPage ? "visitor" : undefined} data-testid={selectors.layout.shell}>
      <a
        className="skip-link"
        href="#content"
        onClick={(event) => {
          event.preventDefault();
          document.getElementById("content")?.focus();
        }}
      >
        {t(strings.layout.skip)}
      </a>
      <header className="top row" data-testid={selectors.layout.topBar}>
        <Link className="brand row" to="/">
          <ScanLine size={30} strokeWidth={1.8} aria-hidden />
          <span data-testid={selectors.app.title}>{t(strings.app.title)}</span>
        </Link>
        {publicPage ? (
          <VisitorControls />
        ) : (
          !pending &&
          !failure && (
            <>
              <nav aria-label={t(strings.layout.sidebarLabel)} data-testid={selectors.layout.nav}>
                {destinations.map(([id, Icon]) => (
                  <Link
                    key={id}
                    className="button ghost"
                    data-testid={selectors.layout.link({ key: id })}
                    to={id === "devices" ? "/" : "/" + id}
                    aria-current={current === id ? "page" : undefined}
                  >
                    <Icon aria-hidden size={18} />
                    {t(strings.layout.nav[id])}
                  </Link>
                ))}
              </nav>
              <div className="utilities row">
                <button
                  className="icon ghost"
                  data-testid={selectors.pages.openActivity}
                  title={t(strings.layout.activity)}
                  aria-label={t(strings.layout.activity)}
                  onClick={() => setActivity(true)}
                >
                  <Bell aria-hidden size={19} />
                </button>
                <Link
                  to="/settings"
                  className="button ghost icon"
                  data-testid={selectors.layout.link({ key: "settings" })}
                  aria-current={current === "settings" ? "page" : undefined}
                  title={t(strings.layout.nav.settings)}
                  aria-label={t(strings.layout.nav.settings)}
                >
                  <Settings aria-hidden size={19} />
                </Link>
              </div>
            </>
          )
        )}
      </header>
      <main id="content" tabIndex={-1} data-testid={selectors.layout.main}>
        <AppErrorBoundary key={pathname}>
          {pending ? (
            <Loading />
          ) : failure ? (
            <div className="stack">
              <Failure
                heading={accessPage ? t(strings.inventory.loadError) : routeTitle}
                error={failure}
                retry={retry}
              />
              {pathname !== "/" && (
                <Link className="button" to="/">
                  {t(strings.detail.viewAll)}
                </Link>
              )}
            </div>
          ) : visitor ? (
            <div data-testid={accessPage}>
              <StudioAccess retry={retry} checking={checking} attempted={attempted} />
            </div>
          ) : (
            <Suspense fallback={<Loading />}>
              <Outlet />
            </Suspense>
          )}
        </AppErrorBoundary>
      </main>
      {activity && !publicPage && !pending && !failure && (
        <Sheet close={() => setActivity(false)} title={t(strings.layout.activity)}>
          <Suspense fallback={<Loading />}>
            <ActivityLog />
          </Suspense>
        </Sheet>
      )}
    </div>
  );
}
