import { SpatialNavProvider } from "@vrooli/iframe-bridge/react";
import { LibraryStringsProvider } from "@vrooli/react-component-library/useLocale/1";
import { BaseStyles } from "@vrooli/react-component-library/BaseStyles/1";
import { i18n, loadPreferredLocale } from "./i18n";
import { onProfilerRender } from "./lib/profiler";
import React from "react";
import ReactDOM from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { installChunkReloadGuard } from "@vrooli/api-base";
import { initIframeBridgeChild } from "@vrooli/iframe-bridge";
import { initSpatialNav } from "@vrooli/iframe-bridge/spatial";
import "./styles.css";

// Code-split routes use lazy(); after a rebuild the old hashed chunks are
// gone, so a tab opened before the deploy would crash on its next navigation.
// Recover once, rate-limited, by loading the current index/chunk manifest.
installChunkReloadGuard();

// INTEROP-CRITICAL: Embedded mounts identify themselves before React renders so
// the parent shell can route iframe bridge events to this scenario.
if (window.parent !== window) {
  initIframeBridgeChild({ appId: "device-control" });
}

// INTEROP-CRITICAL: Spatial navigation is initialized at startup for embedded
// keyboard/gamepad control flows.
const spatialNav = initSpatialNav();
if (import.meta.hot) import.meta.hot.dispose(() => spatialNav.dispose());

const rootEl = document.getElementById("root");
if (!rootEl) {
  throw new Error("Missing #root element in index.html");
}
const appRoot = rootEl;

const queryClient = new QueryClient({
  defaultOptions: {
    queries: { retry: false, gcTime: 60_000 },
    mutations: { retry: false, gcTime: 0, networkMode: "always" },
  },
});

async function bootstrap() {
  const [{ default: App }, { AppErrorBoundary }] = await Promise.all([
    import("./App"),
    import("./components/AppErrorBoundary"),
    loadPreferredLocale(),
  ]);

  ReactDOM.createRoot(appRoot).render(
    // vrooli:library-strings-provider start
    <LibraryStringsProvider translate={(key, fallback) => i18n.t(key, { defaultValue: fallback })}>
      <BaseStyles />
      <React.StrictMode>
        <SpatialNavProvider controller={spatialNav}>
          <QueryClientProvider client={queryClient}>
            <AppErrorBoundary>
              {import.meta.env.DEV || import.meta.env.MODE === "profile" ? (
                <React.Profiler id="App" onRender={onProfilerRender}>
                  <App />
                </React.Profiler>
              ) : (
                <App />
              )}
            </AppErrorBoundary>
          </QueryClientProvider>
        </SpatialNavProvider>
      </React.StrictMode>
    </LibraryStringsProvider>,
    // vrooli:library-strings-provider end
  );
}

void bootstrap();
