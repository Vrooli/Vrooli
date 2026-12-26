/* eslint-disable react-refresh/only-export-components */
import {
  createBrowserRouter,
  createMemoryRouter,
  RouterProvider,
  type RouteObject,
} from "react-router-dom";

import { AppShell } from "../layout/AppShell";
import { DashboardPage } from "../pages/DashboardPage";
import { AppsPage } from "../pages/AppsPage";
import { SettingsPage } from "../pages/SettingsPage";
import { ApplicationViewerPage } from "../features/surfaces/ApplicationViewerPage";
import { TvVoiceOverlay } from "../features/voice/TvVoiceOverlay";

const routerFuture = {
  v7_relativeSplatPath: true,
} as const;

const routerProviderFuture = {
  v7_startTransition: true,
} as const;

/**
 * Canonical route table. Exported so tests can construct an in-memory router
 * from the same config the production app uses.
 *
 * Add new pages by appending to the `children` array.
 */
export const routes: RouteObject[] = [
  { path: "/tv-voice", element: <TvVoiceOverlay /> },
  {
    path: "/",
    element: <AppShell />,
    children: [
      { index: true, element: <DashboardPage /> },
      { path: "apps", element: <AppsPage /> },
      { path: "apps/:scenario", element: <ApplicationViewerPage /> },
      { path: "settings", element: <SettingsPage /> },
    ],
  },
];

/**
 * Production router (uses real browser history). Built lazily so module load
 * doesn't fail in test environments where `window.location` semantics differ
 * from production.
 */
export function AppRouter() {
  // Re-create per mount so HMR / re-mounts pick up updated routes during dev
  // and so tests that manipulate `window.history` see fresh routing each time.
  const router = createBrowserRouter(routes, { future: routerFuture });
  return <RouterProvider router={router} future={routerProviderFuture} />;
}

/**
 * Test helper: render the same routes against an in-memory router with a
 * specific starting URL. Only used by `routes.test.tsx`.
 */
export function TestAppRouter({ initialEntries }: { initialEntries: string[] }) {
  const router = createMemoryRouter(routes, { initialEntries, future: routerFuture });
  return <RouterProvider router={router} future={routerProviderFuture} />;
}
