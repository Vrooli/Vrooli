import Home from "../remote/Home";
import { paths, type Page } from "../remote/types";
import { createElement, lazy } from "react";
import { Navigate, useSearchParams, type RouteObject } from "react-router-dom";

import { AppShell } from "../layout/AppShell";
const AuditPage = lazy(() =>
  import("../pages/AuditPage").then((m) => ({ default: m.AuditPage })),
);
const DriftPage = lazy(() =>
  import("../pages/DriftPage").then((m) => ({ default: m.DriftPage })),
);
const ExposurePage = lazy(() =>
  import("../pages/ExposurePage").then((m) => ({ default: m.ExposurePage })),
);
const MetricsPage = lazy(() =>
  import("../pages/MetricsPage").then((m) => ({ default: m.MetricsPage })),
);
const OverviewPage = lazy(() =>
  import("../pages/OverviewPage").then((m) => ({ default: m.OverviewPage })),
);
const RecoveryPage = lazy(() =>
  import("../pages/RecoveryPage").then((m) => ({ default: m.RecoveryPage })),
);
const SettingsPage = lazy(() =>
  import("../pages/SettingsPage").then((m) => ({ default: m.SettingsPage })),
);

// Older desktop builds link to /settings?phone=<scenario>. Preserve the
// selected app without sending unrelated query parameters to setup.
function SettingsEntry() {
  const [params] = useSearchParams();
  const phone = params.get("phone");
  return phone
    ? createElement(Navigate, {
        replace: true,
        to: "/admin/settings?phone=" + encodeURIComponent(phone),
      })
    : createElement(Home, { page: "Settings" });
}

export const routes: RouteObject[] = [
  ...Object.entries(paths).map(([page, path]) => ({
    path: "/" + path,
    element:
      page === "Settings"
        ? createElement(SettingsEntry)
        : createElement(Home, { page: page as Page }),
  })),
  {
    path: "/",
    element: createElement(AppShell),
    children: [
      { path: "admin/overview", element: createElement(OverviewPage) },
      { path: "exposure", element: createElement(ExposurePage) },
      { path: "recovery", element: createElement(RecoveryPage) },
      { path: "metrics", element: createElement(MetricsPage) },
      { path: "audit", element: createElement(AuditPage) },
      { path: "drift", element: createElement(DriftPage) },
      { path: "admin/settings", element: createElement(SettingsPage) },
    ],
  },
];
