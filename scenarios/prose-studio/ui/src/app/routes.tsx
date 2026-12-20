import { getProxyInfo } from "@vrooli/api-base";
import { ApplicationDesk, ApplicationUnavailable } from "../pages/ApplicationDesk";
import { loadApplication } from "../features/material/application";
import { DashboardPage } from "../pages/DashboardPage";
import {
  createBrowserRouter,
  createMemoryRouter,
  RouterProvider,
  type RouteObject,
} from "react-router-dom";

import { AppShell } from "../layout/AppShell";
import { SettingsPage } from "../pages/SettingsPage";
import { DeclarationsPage } from "../pages/DeclarationsPage";
import { DocumentPage } from "../pages/DocumentPage";
import { StylesPage } from "../pages/StylesPage";
import { VariationPage } from "../pages/VariationPage";
import { JobReadinessPage } from "../pages/JobReadinessPage";
import { ReviewPage } from "../pages/ReviewPage";
import { WritingStudioPage } from "../pages/WritingStudioPage";

/**
 * Canonical route table. Exported so tests can construct an in-memory router
 * from the same config the production app uses.
 *
 * Add new pages by appending to the `children` array.
 */
export const routes: RouteObject[] = [
  { path: "/", element: <WritingStudioPage /> },
  {
    path: "/write/:situation/:source/:id",
    loader: loadApplication,
    element: <ApplicationDesk />,
    errorElement: <ApplicationUnavailable />,
  },
  {
    element: <AppShell />,
    children: [
      { path: "overview", element: <DashboardPage /> },
      { path: "variation", element: <VariationPage /> },
      { path: "review", element: <ReviewPage /> },
      { path: "jobs", element: <JobReadinessPage /> },
      { path: "styles", element: <StylesPage /> },
      { path: "styles/:styleId", element: <StylesPage /> },
      { path: "document", element: <DocumentPage /> },
      { path: "declarations", element: <DeclarationsPage /> },
      { path: "settings", element: <SettingsPage /> },
      { path: "sessions/:sessionId", element: <VariationPage /> },
    ],
  },
];

// Opt in before React Router v7 makes these behaviors the defaults. Data
// routers own both flags; RouterProvider owns transition scheduling only.
const dataRouterFuture = {
  v7_relativeSplatPath: true,
  v7_startTransition: true,
};
const routerProviderFuture = { v7_startTransition: true };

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
    future: dataRouterFuture,
  });
  return <RouterProvider router={router} future={routerProviderFuture} fallbackElement={<progress className="mx-auto my-16 block" />} />;
}

/**
 * Test helper: render the same routes against an in-memory router with a
 * specific starting URL. Only used by `routes.test.tsx`.
 */
export function TestAppRouter({ initialEntries }: { initialEntries: string[] }) {
  const router = createMemoryRouter(routes, { initialEntries, future: dataRouterFuture });
  return <RouterProvider router={router} future={routerProviderFuture} fallbackElement={<progress className="mx-auto my-16 block" />} />;
}
