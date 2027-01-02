import { lazy, Suspense, type ReactNode } from "react";
import { Navigate, useLocation, type RouteObject } from "react-router-dom";
import { Shell } from "./shell/Shell";
import { PageLoading } from "./ui/states";

const TodayPage = lazy(() => import("./pages/today/TodayPage"));
const InboxPage = lazy(() => import("./pages/inbox/InboxPage"));
const CalendarPage = lazy(() => import("./pages/calendar/CalendarPage"));
const GoalsPage = lazy(() => import("./pages/goals/GoalsPage"));
const ReviewPage = lazy(() => import("./pages/review/ReviewPage"));
const SettingsPage = lazy(() => import("./pages/settings/SettingsPage"));
// Nutrition Planner's old addresses parse their handoff before redirecting; that parser is Calendar's, so it loads with the redirect.
const PlanRedirect = lazy(() => import("./pages/calendar/handoff").then(({ PlanRedirect: redirect }) => ({ default: redirect })));
const SharedViewerPage = lazy(() => import("../features/sharing/SharedViewerPage").then(({ SharedViewerPage: page }) => ({ default: page })));

const deferred = (node: ReactNode) => <Suspense fallback={<PageLoading />}>{node}</Suspense>;

/** Redirects an old address but keeps its query and fragment (an app's handoff rides in them). */
function KeepAddress({ to }: { to: string }) {
  const { search, hash } = useLocation();
  return <Navigate to={{ pathname: to, search, hash }} replace />;
}

/**
 * Five destinations plus Settings. Focus, capture, search and what-if are
 * modes over a page, not routes. Old addresses redirect to their new home so
 * bookmarks and notifications keep working.
 */
export const routes: RouteObject[] = [
  { path: "/shared", element: deferred(<SharedViewerPage />) },
  {
    path: "/",
    element: <Shell />,
    children: [
      { index: true, element: deferred(<TodayPage />) },
      { path: "inbox", element: deferred(<InboxPage />) },
      { path: "calendar", element: deferred(<CalendarPage />) },
      { path: "goals", element: deferred(<GoalsPage />) },
      { path: "goals/:goalId", element: deferred(<GoalsPage />) },
      { path: "review", element: deferred(<ReviewPage />) },
      { path: "settings", element: deferred(<SettingsPage />) },
      { path: "settings/:pane", element: deferred(<SettingsPage />) },
      { path: "plan", element: deferred(<PlanRedirect path="plan" />) },
      { path: "plan/work", element: <Navigate to="/calendar" replace /> },
      { path: "plan/meal-block", element: deferred(<PlanRedirect path="meal-block" />) },
      { path: "plan/source-intents", element: <KeepAddress to="/inbox" /> },
      { path: "focus", element: <Navigate to="/" replace /> },
      { path: "search", element: <Navigate to="/" replace /> },
      { path: "*", element: <Navigate to="/" replace /> },
    ],
  },
];
