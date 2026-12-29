import {
  createBrowserRouter,
  MemoryRouter,
  Navigate,
  RouterProvider,
  type RouteObject,
  useRoutes,
} from "react-router-dom";

import { RequestPage } from "../Studio";
import { StudioFrame } from "../layout/StudioFrame";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { ConceptsPage } from "../pages/ConceptsPage";
import { BookshelfPage } from "../pages/BookshelfPage";
import { HomeRedirect } from "../pages/HomeRedirect";
import { NotesPage } from "../pages/NotesPage"; // EXAMPLE-DOMAIN:notes
import { ReviewPage } from "../pages/ReviewPage";
import { RevisionsPage } from "../pages/RevisionsPage";
import { SettingsPage } from "../pages/SettingsPage";
import { StudioShell } from "../layout/StudioShell";
import { ThemeProvider } from "../theme/ThemeProvider";

function RequestRoute() {
  const { t } = useTranslation();
  return (
    <div className="studio-route">
      <StudioFrame section="request" list={null} listLabel={t(strings.studio.sections.request)} hasDetail={false} phoneRoot="main">
        <RequestPage />
      </StudioFrame>
    </div>
  );
}

/**
 * Canonical route table. Exported so tests can construct an in-memory router
 * from the same config the production app uses.
 */
export const routes: RouteObject[] = [
  {
    path: "/",
    element: <StudioShell />,
    children: [
      { index: true, element: <HomeRedirect /> },
      { path: "request", element: <RequestRoute /> },
      { path: "library/:key?", element: <ConceptsPage library /> },
      { path: "concepts", element: <ConceptsPage /> },
      { path: "concepts/:key", element: <ConceptsPage /> },
      { path: "review", element: <ReviewPage /> },
      { path: "review/ledger", element: <ReviewPage ledger /> },
      { path: "review/:key", element: <ReviewPage /> },
      { path: "bookshelf", element: <BookshelfPage /> },
      { path: "bookshelf/:key", element: <BookshelfPage /> },
      { path: "revisions", element: <RevisionsPage /> },
      { path: "settings", element: <SettingsPage /> },
      { path: "notes", element: <NotesPage /> }, // EXAMPLE-DOMAIN:notes
      // The proof library became Concepts; keep old links working.
      { path: "proofs", element: <Navigate to="/concepts" replace /> },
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
