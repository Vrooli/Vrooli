import {
  BrowserRouter,
  MemoryRouter,
  useRoutes,
  type RouteObject,
} from "react-router-dom";

import { getProxyInfo } from "@vrooli/api-base/client/detect";
import { AppShell } from "../layout/AppShell";
import { DashboardPage } from "../pages/DashboardPage";
import { FindingsPage } from "../pages/FindingsPage";
import { InstancePage } from "../pages/InstancePage";
import { RequestCapacityPage } from "../pages/RequestCapacityPage";
import { SettingsPage } from "../pages/SettingsPage";
import { ProviderSetupPage } from "../pages/ProviderSetupPage";
import { AdoptVPSPage } from "../pages/AdoptVPSPage";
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
      { path: "findings", element: <FindingsPage /> },
      { path: "instances/:id", element: <InstancePage /> },
      { path: "request", element: <RequestCapacityPage /> },
      { path: "settings", element: <SettingsPage /> },
      { path: "setup", element: <ProviderSetupPage /> },
      { path: "adopt", element: <AdoptVPSPage /> },
    ],
  },
];

// Queries own loading and cancellation. Both histories share this route tree.
const future = { v7_relativeSplatPath: true, v7_startTransition: true };

function RouteTree() {
  return useRoutes(routes);
}

export function AppRouter() {
  const proxy = getProxyInfo();
  const basename = (proxy?.primary.path ?? proxy?.basePath ?? "/").replace(/\/+$/, "") || "/";
  return <BrowserRouter basename={basename} future={future}><RouteTree /></BrowserRouter>;
}

export function TestAppRouter({ initialEntries }: { initialEntries: string[] }) {
  return (
    <ThemeProvider>
      <MemoryRouter initialEntries={initialEntries} future={future}><RouteTree /></MemoryRouter>
    </ThemeProvider>
  );
}
