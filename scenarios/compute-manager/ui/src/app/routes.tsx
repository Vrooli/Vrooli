import { lazy, useEffect } from "react";
import { BrowserRouter, MemoryRouter, Navigate, useRoutes, type RouteObject } from "react-router-dom";

import { AppShell } from "../layout/AppShell";
import { HomePage } from "../pages/HomePage";
import { basename } from "./basename";
import { ComputeRoot } from "./ComputeRoot";
import type { Start } from "./start";

const loadComputer = () => import("../pages/ComputerPage");
const loadMore = () => import("../pages/GetMorePage");
const loadCosts = () => import("../pages/CostsPage");
const loadAccounts = () => import("../pages/AccountsPage");
const ComputerPage = lazy(loadComputer);
const GetMorePage = lazy(loadMore);
const CostsPage = lazy(loadCosts);
const AccountsPage = lazy(loadAccounts);

const routes: RouteObject[] = [
  {
    path: "/",
    element: <AppShell />,
    children: [
      { index: true, element: <HomePage /> },
      { path: "computers/:id", element: <ComputerPage /> },
      { path: "get-more", element: <GetMorePage /> },
      { path: "costs", element: <CostsPage /> },
      { path: "accounts", element: <AccountsPage /> },
      { path: "*", element: <Navigate to="/" replace /> },
    ],
  },
];

const future = { v7_relativeSplatPath: true, v7_startTransition: true };
const SETTLED_MS = 1500;

function RouteTree() {
  // The first page is up by then, so the others open without a wait.
  useEffect(() => {
    const timer = setTimeout(() => { void Promise.all([loadComputer(), loadMore(), loadCosts(), loadAccounts()]).catch(() => undefined); }, SETTLED_MS);
    return () => { clearTimeout(timer); };
  }, []);
  return useRoutes(routes);
}

export function AppRouter({ start }: { start: Start }) {
  return (
    <BrowserRouter basename={basename()} future={future}>
      <ComputeRoot start={start}><RouteTree /></ComputeRoot>
    </BrowserRouter>
  );
}

export function TestAppRouter({ start, path }: { start: Start; path: string }) {
  return (
    <MemoryRouter initialEntries={[path]} future={future}>
      <ComputeRoot start={start}><RouteTree /></ComputeRoot>
    </MemoryRouter>
  );
}
