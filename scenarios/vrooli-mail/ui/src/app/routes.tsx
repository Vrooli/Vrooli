import {
  createBrowserRouter,
  MemoryRouter,
  RouterProvider,
  type RouteObject,
  useRoutes,
} from "react-router-dom";

import { AppShell } from "../layout/AppShell";
import { DraftsPage } from "../pages/DraftsPage";
import { CapturedMailPage } from "../pages/CapturedMailPage";
import { FollowUpsPage } from "../pages/FollowUpsPage";
import { DashboardPage } from "../pages/DashboardPage";
import { NotesPage } from "../pages/NotesPage"; // EXAMPLE-DOMAIN:notes
import { ChannelSetupPage } from "../pages/ChannelSetupPage";
import { SettingsPage } from "../pages/SettingsPage";
import { ThemeProvider } from "../theme/ThemeProvider";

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
      { path: "drafts", element: <DraftsPage /> },
      { path: "mail", element: <CapturedMailPage /> },
      { path: "follow-ups", element: <FollowUpsPage /> },
      { path: "channels", element: <ChannelSetupPage /> },
      { path: "notes", element: <NotesPage /> }, // EXAMPLE-DOMAIN:notes
      { path: "settings", element: <SettingsPage /> },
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
  const router = createBrowserRouter(routes, { future: dataRouterFuture });
  return <RouterProvider router={router} future={routerProviderFuture} />;
}

/**
 * Test helper: render the same routes against a declarative memory router.
 * The data router constructs Fetch `Request` objects during navigation, but
 * Vitest's JSDOM AbortSignal is not a Node Fetch AbortSignal. These tests
 * exercise route matching and links; browser integration covers AppRouter.
 */
function TestRouteSwitch() {
  return useRoutes(routes);
}

export function TestAppRouter({ initialEntries }: { initialEntries: string[] }) {
  return (
    <ThemeProvider>
      <MemoryRouter initialEntries={initialEntries} future={dataRouterFuture}>
        <TestRouteSwitch />
      </MemoryRouter>
    </ThemeProvider>
  );
}
