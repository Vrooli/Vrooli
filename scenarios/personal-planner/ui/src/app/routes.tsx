import { getProxyInfo } from "@vrooli/api-base";
import {
  createBrowserRouter,
  createMemoryRouter,
  RouterProvider,
  type RouteObject,
} from "react-router-dom";
import { lazy, Suspense, useState, type ReactNode } from "react";

import { AppShell } from "../layout/AppShell";
import { DashboardPage } from "../pages/DashboardPage";
import { ThemeProvider } from "../theme/ThemeProvider";

// Keep the first Today path lean. The other planning surfaces are
// independent route chunks so a new user does not download every form,
// timeline, review table, and goal editor before seeing the first useful view.
const PlanPage = lazy(() => import("../pages/PlanPage").then(({ PlanPage: page }) => ({ default: page })));
const SourceIntentsPage = lazy(() => import("../pages/SourceIntentsPage").then(({ SourceIntentsPage: page }) => ({ default: page })));
const MealCalendarBlockPage = lazy(() => import("../pages/MealCalendarBlockPage").then(({ MealCalendarBlockPage: page }) => ({ default: page })));
const GoalsPage = lazy(() => import("../pages/GoalsPage").then(({ GoalsPage: page }) => ({ default: page })));
const FocusPage = lazy(() => import("../pages/FocusPage").then(({ FocusPage: page }) => ({ default: page })));
const SettingsPage = lazy(() => import("../pages/SettingsPage").then(({ SettingsPage: page }) => ({ default: page })));
const SharedViewerPage = lazy(() => import("../features/sharing/SharedViewerPage").then(({ SharedViewerPage: page }) => ({ default: page })));
const ReviewPage = lazy(() => import("../pages/ReviewPage").then(({ ReviewPage: page }) => ({ default: page })));
const SearchPage = lazy(() => import("../features/search/SearchPage").then(({ SearchPage: page }) => ({ default: page })));
const WorkItemPage = lazy(() => import("../features/search/WorkItemPage").then(({ WorkItemPage: page }) => ({ default: page })));

function DeferredRoute({ children }: { children: ReactNode }) {
  return <Suspense fallback={<p className="route-loading" role="status">Loading surface…</p>}>{children}</Suspense>;
}

/**
 * Canonical route table. Exported so tests can construct an in-memory router
 * from the same config the production app uses.
 *
 * Add new pages by appending to the `children` array.
 */
export const routes: RouteObject[] = [
  { path: "/shared", element: <DeferredRoute><SharedViewerPage /></DeferredRoute> },
  {
    path: "/",
    element: <AppShell />,
    children: [
      { index: true, element: <DashboardPage /> },
      { path: "plan", element: <DeferredRoute><PlanPage /></DeferredRoute> },
      { path: "plan/work", element: <DeferredRoute><WorkItemPage /></DeferredRoute> },
      { path: "plan/source-intents", element: <DeferredRoute><SourceIntentsPage /></DeferredRoute> },
      { path: "plan/meal-block", element: <DeferredRoute><MealCalendarBlockPage /></DeferredRoute> },
      { path: "goals", element: <DeferredRoute><GoalsPage /></DeferredRoute> },
      { path: "focus", element: <DeferredRoute><FocusPage /></DeferredRoute> },
      { path: "review", element: <DeferredRoute><ReviewPage /></DeferredRoute> },
      { path: "search", element: <DeferredRoute><SearchPage /></DeferredRoute> },
      { path: "settings", element: <DeferredRoute><SettingsPage /></DeferredRoute> },
    ],
  },
];

/**
 * Production router (uses real browser history). Built lazily so module load
 * doesn't fail in test environments where `window.location` semantics differ
 * from production.
 */
export function AppRouter() {
  const [router] = useState(() => createBrowserRouter(routes, {
    basename: getProxyInfo()?.primary?.path || "/",
  }));
  return <RouterProvider router={router} />;
}

/**
 * Test helper: render the same routes against an in-memory router with a
 * specific starting URL. Only used by `routes.test.tsx`.
 */
export function TestAppRouter({ initialEntries }: { initialEntries: string[] }) {
  const router = createMemoryRouter(routes, { initialEntries });
  return (
    <ThemeProvider>
      <RouterProvider router={router} />
    </ThemeProvider>
  );
}
