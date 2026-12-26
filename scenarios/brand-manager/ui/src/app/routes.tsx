import {
  createBrowserRouter,
  createMemoryRouter,
  RouterProvider,
  type RouteObject,
} from "react-router-dom";
import { getProxyInfo } from "@vrooli/api-base";

import { AppShell } from "../layout/AppShell";
import { ApplyPage } from "../pages/ApplyPage";
import { AssetsPage } from "../pages/AssetsPage";
import { AssignmentsPage } from "../pages/AssignmentsPage";
import { BrandsPage } from "../pages/BrandsPage";
import { DashboardPage } from "../pages/DashboardPage";
import { DesignPage } from "../pages/DesignPage";
import { DiscoveryPage } from "../pages/DiscoveryPage";
import { GenerationPage } from "../pages/GenerationPage";
import { LogoPage } from "../pages/LogoPage";
import { SettingsPage } from "../pages/SettingsPage";

/**
 * Canonical route table. Exported so tests can construct an in-memory router
 * from the same config the production app uses.
 *
 * Add new pages by appending to the `children` array.
 */
export const routes: RouteObject[] = [
  {
    path: "/",
    element: <AppShell />,
    children: [
      { index: true, element: <DashboardPage /> },
      { path: "brands", element: <BrandsPage /> },
      { path: "assignments", element: <AssignmentsPage /> },
      { path: "assets", element: <AssetsPage /> },
      { path: "generation", element: <GenerationPage /> },
      { path: "logo", element: <LogoPage /> },
      { path: "apply", element: <ApplyPage /> },
      { path: "discovery", element: <DiscoveryPage /> },
      { path: "design", element: <DesignPage /> },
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
  const router = createBrowserRouter(routes, {
    basename: getProxyInfo()?.primary?.path || "/",
    future: { v7_relativeSplatPath: true },
  });
  return <RouterProvider router={router} future={{ v7_startTransition: true }} />;
}

/**
 * Test helper: render the same routes against an in-memory router with a
 * specific starting URL. Only used by `routes.test.tsx`.
 */
export function TestAppRouter({ initialEntries }: { initialEntries: string[] }) {
  const router = createMemoryRouter(routes, {
    initialEntries,
    future: { v7_relativeSplatPath: true },
  });
  return <RouterProvider router={router} future={{ v7_startTransition: true }} />;
}
