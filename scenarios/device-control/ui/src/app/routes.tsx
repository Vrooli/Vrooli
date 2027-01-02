import { lazy, Suspense, useState } from "react";
import {
  createBrowserRouter,
  createMemoryRouter,
  Link,
  RouterProvider,
  type RouteObject,
} from "react-router-dom";
import { AppShell } from "../layout/AppShell";
import { useTranslation } from "../i18n";
import { strings } from "../consts/strings";
import { Loading } from "../components/Feedback";
import { Devices } from "../devices/Devices";

const Live = lazy(() => import("../live/Live"));
const Settings = lazy(() => import("../pages/SettingsPage"));
const ByNode = lazy(() => import("../devices/ByNode"));
const Example = lazy(() => import("../devices/Example"));
const Workbench = lazy(() => import("../workbench/Workbench"));
const Benchmarks = lazy(() => import("../pages/BenchmarksPage"));
const Sessions = lazy(() => import("../pages/SessionsPage"));

function Missing() {
  const { t } = useTranslation();
  return (
    <section className="blank">
      <h1>{t(strings.common.missing)}</h1>
      <Link className="button primary" to="/">
        {t(strings.layout.nav.devices)}
      </Link>
    </section>
  );
}

const routes: RouteObject[] = [
  {
    path: "/",
    element: <AppShell />,
    children: [
      { index: true, element: <Devices /> },
      { path: "example", element: <Example /> },
      { path: "devices", element: <Devices /> },
      { path: "devices/by-node/:nodeId", element: <ByNode /> },
      { path: "devices/:deviceId", element: <Live /> },
      { path: "live", element: <Devices live /> },
      ...(["library", "runs", "schedules"] as const).map((page) => ({
        path: page,
        element: <Workbench key={page} page={page} />,
      })),
      { path: "benchmarks", element: <Benchmarks /> },
      { path: "sessions", element: <Sessions /> },
      { path: "settings", element: <Settings /> },
      { path: "*", element: <Missing /> },
    ],
  },
];

const future = { v7_relativeSplatPath: true, v7_startTransition: true };

export function AppRouter({ initialEntries }: { initialEntries?: string[] }) {
  const [router] = useState(() => {
    if (initialEntries) return createMemoryRouter(routes, { initialEntries, future });
    // The scenario server injects the mounted proxy prefix on deep links.
    const basename = document.querySelector("base") ? new URL(document.baseURI).pathname.replace(/\/$/, "") : "";
    return createBrowserRouter(routes, { basename: basename || "/", future });
  });
  return (
    <Suspense fallback={<Loading />}>
      <RouterProvider router={router} future={future} />
    </Suspense>
  );
}
