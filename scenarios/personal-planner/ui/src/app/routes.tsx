import { getProxyInfo } from "@vrooli/api-base";
import { createBrowserRouter, RouterProvider } from "react-router-dom";
import { useState } from "react";
import { routes } from "../observatory/routes";

/** Production router (real browser history under the proxy base path). */
export function AppRouter() {
  const [router] = useState(() => createBrowserRouter(routes, { basename: getProxyInfo()?.primary.path || "/" }));
  return <RouterProvider router={router} />;
}

