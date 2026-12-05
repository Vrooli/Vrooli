import { getProxyInfo } from "@vrooli/api-base";
import {
  createBrowserRouter,
  createMemoryRouter,
  Link,
  Navigate,
  RouterProvider,
  useLocation,
  type RouteObject,
} from "react-router-dom";

import { AppShell } from "../layout/AppShell";
import { TodayPage } from "../features/today/TodayPage";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { useOnline } from "../features/offline/actualDrafts";
import { ThemeProvider } from "../theme/ThemeProvider";

function LegacyTodayRoute() {
  const { search, hash } = useLocation();
  const params = new URLSearchParams(search);
  params.delete("workspace");
  const localSearch = params.toString();
  return <Navigate to={{ pathname: "/", search: localSearch ? `?${localSearch}` : "", hash }} replace />;
}

function RouteUnavailable() {
  const { t } = useTranslation();
  const online = useOnline();
  return <section className="app-route-error" aria-labelledby="route-error-title">
    <h1 id="route-error-title">{t(strings.layout.pageUnavailable)}</h1>
    <p>{t(online ? strings.errorBoundary.message : strings.layout.pageUnavailableOffline)}</p>
    <button type="button" onClick={() => window.location.reload()}>{t(strings.errorBoundary.retry)}</button>
    <Link to="/">
      {t(strings.layout.nav.today)}
    </Link>
  </section>;
}

function RouteLoading() {
  const { t } = useTranslation();
  return <p className="app-route-loading" role="status">{t(strings.layout.loadingPage)}</p>;
}

/**
 * Canonical route table shared by the production and test routers.
 *
 * Today stays with the shell so the default entry has no route-module waterfall.
 */
const pages: RouteObject[] = [
  { index: true, element: <TodayPage /> },
  { path: "settings", lazy: async () => ({ Component: (await import("../pages/SettingsPage")).SettingsPage }) },
  { path: "setup", lazy: async () => ({ Component: (await import("../features/onboarding/OnboardingPage")).OnboardingPage }) },
  { path: "today", element: <LegacyTodayRoute /> },
  { path: "recipes/:id/revisions/:revision", lazy: async () => ({ Component: (await import("../features/recipe/RecipeDetailPage")).RecipeDetailPage }) },
  { path: "cook/:sessionId", lazy: async () => ({ Component: (await import("../features/recipe/CookSessionPage")).CookSessionPage }) },
  { path: "week", lazy: async () => ({ Component: (await import("../features/week/WeekPage")).WeekPage }) },
  { path: "groceries", lazy: async () => ({ Component: (await import("../features/groceries/GroceriesPage")).GroceriesPage }) },
  { path: "meals", lazy: async () => ({ Component: (await import("../features/meals/MealsPage")).MealsPage }) },
  { path: "meals/explore", lazy: async () => ({ Component: (await import("../features/explore/ExplorePage")).ExplorePage }) },
  { path: "kitchen", lazy: async () => ({ Component: (await import("../features/kitchen/KitchenPage")).KitchenPage }) },
  { path: "nutrition", lazy: async () => ({ Component: (await import("../features/nutrition/NutritionPage")).NutritionPage }) },
  { path: "transfer", lazy: async () => ({ Component: (await import("../features/transfer/DataTransferPage")).DataTransferPage }) },
];

const routes: RouteObject[] = [{
  path: "/",
  element: <AppShell />,
  hydrateFallbackElement: <RouteLoading />,
  children: [{ errorElement: <RouteUnavailable />, children: pages }],
}];

/**
 * Production router (uses real browser history). Built lazily so module load
 * doesn't fail in test environments where `window.location` semantics differ
 * from production.
 */
export function AppRouter() {
  // Re-create per mount so HMR / re-mounts pick up updated routes during dev
  // and so tests that manipulate `window.history` see fresh routing each time.
  const router = createBrowserRouter(routes, {
    // The same routes serve direct URLs and a host gateway. Asset base tags
    // alone do not give React Router the application mount path.
    basename: getProxyInfo()?.primary.path || "/",
  });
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
