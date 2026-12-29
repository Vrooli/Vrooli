import { SettingsPage } from "../pages/SettingsPage";
import { DashboardPage } from "../pages/DashboardPage";
import { getProxyInfo } from "@vrooli/api-base";
import {
  ApplicationDesk,
  ApplicationUnavailable,
} from "../pages/ApplicationDesk";
import { loadApplication } from "../features/material/application";
import {
  createBrowserRouter,
  createMemoryRouter,
  RouterProvider,
  Navigate,
  type RouteObject,
} from "react-router-dom";

import { AppShell } from "../layout/AppShell";
import { StylesPage } from "../pages/StylesPage";
import { VariationPage } from "../pages/VariationPage";

import { lazy } from "react";
import { StudioShell } from "../v5/StudioShell";
import { ReviewLink } from "../v5/ReviewLink";

const Library = lazy(() =>
  import("../v5/library").then((m) => ({ default: m.Library })),
);
const NewPiece = lazy(() =>
  import("../v5/library").then((m) => ({ default: m.NewPiece })),
);
const Project = lazy(() =>
  import("../v5/library").then((m) => ({ default: m.Project })),
);
const Editor = lazy(() =>
  import("../v5/editor").then((m) => ({ default: m.Editor })),
);
const Training = lazy(() =>
  import("../v5/training").then((m) => ({ default: m.Training })),
);
const Settings = lazy(() =>
  import("../v5/settings").then((m) => ({ default: m.Settings })),
);

const deskEnabled = import.meta.env.VITE_PROSE_DESK !== "off";
const trainingEnabled = import.meta.env.VITE_PROSE_TRAINING !== "off";

const routes: RouteObject[] = [
  {
    element: <StudioShell />,
    children: [
      ...(deskEnabled ? [{ index: true as const, element: <Library /> }] : []),
      { path: "new", element: <NewPiece /> },
      { path: "projects/:id", element: <Project /> },
      { path: "pieces/:id/:view", element: <Editor /> },
      {
        path: "training/*",
        element: trainingEnabled ? (
          <Training />
        ) : (
          <Navigate to="/settings/integrations" replace />
        ),
      },
      { path: "settings/*", element: <Settings /> },
      { path: "review/:id?", element: <ReviewLink /> },
    ],
  },
  {
    path: "classic",
    lazy: async () => ({
      Component: (await import("../pages/WritingStudioPage")).WritingStudioPage,
    }),
  },
  ...(!deskEnabled
    ? [
        {
          path: "/",
          lazy: async () => ({
            Component: (await import("../pages/WritingStudioPage"))
              .WritingStudioPage,
          }),
        },
      ]
    : []),
  {
    path: "/write/:situation/:source/:id",
    loader: loadApplication,
    element: <ApplicationDesk />,
    errorElement: <ApplicationUnavailable />,
  },
  {
    element: <AppShell />,
    children: [
      {
        path: "overview",
        element: <DashboardPage />,
      },
      { path: "variation", element: <VariationPage /> },
      {
        path: "classic/review",
        lazy: async () => ({
          Component: (await import("../pages/ReviewPage")).ReviewPage,
        }),
      },
      {
        path: "jobs",
        lazy: async () => ({
          Component: (await import("../pages/JobReadinessPage"))
            .JobReadinessPage,
        }),
      },
      { path: "styles", element: <StylesPage /> },
      { path: "styles/:styleId", element: <StylesPage /> },
      {
        path: "document",
        lazy: async () => ({
          Component: (await import("../pages/DocumentPage")).DocumentPage,
        }),
      },
      {
        path: "declarations",
        lazy: async () => ({
          Component: (await import("../pages/DeclarationsPage"))
            .DeclarationsPage,
        }),
      },
      {
        path: "classic/settings",
        element: <SettingsPage />,
      },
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
    basename: getProxyInfo()?.primary.path || "/",
    future: dataRouterFuture,
  });
  return (
    <RouterProvider
      router={router}
      future={routerProviderFuture}
      fallbackElement={<progress className="mx-auto my-16 block" />}
    />
  );
}

/**
 * Test helper: render the same routes against an in-memory router with a
 * specific starting URL. Only used by `routes.test.tsx`.
 */
export function TestAppRouter({
  initialEntries,
}: {
  initialEntries: string[];
}) {
  const router = createMemoryRouter(routes, {
    initialEntries,
    future: dataRouterFuture,
  });
  return (
    <RouterProvider
      router={router}
      future={routerProviderFuture}
      fallbackElement={<progress className="mx-auto my-16 block" />}
    />
  );
}
