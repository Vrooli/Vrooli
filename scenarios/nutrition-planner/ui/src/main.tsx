import { SpatialNavProvider } from "@vrooli/iframe-bridge/react";
import { LibraryStringsProvider } from "@vrooli/react-component-library/useLocale/1";
import React from "react";
import ReactDOM from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { initIframeBridgeChild } from "@vrooli/iframe-bridge";
import { initSpatialNav } from "@vrooli/iframe-bridge/spatial";
import { i18n } from "./i18n";
import "./styles.css";
// The Nooch Warm Kitchen design layer loads after the generated tokens so it can
// re-point the scenario's palette and type without reordering the token file.
import "./nooch/nooch.css";

// INTEROP-CRITICAL: Embedded mounts identify themselves before React renders so
// the parent shell can route iframe bridge events to this scenario.
if (window.parent !== window) {
  initIframeBridgeChild({ appId: "nutrition-planner" });
}

// INTEROP-CRITICAL: Spatial navigation is initialized at startup for embedded
// keyboard/gamepad control flows.
const spatialNav = initSpatialNav();
if (import.meta.hot) import.meta.hot.dispose(() => spatialNav.dispose());

if (import.meta.env.PROD && "serviceWorker" in navigator) {
  window.addEventListener("load", () => {
    navigator.serviceWorker.register(new URL("sw.js", document.baseURI)).catch((error: unknown) => {
      console.warn("Service worker registration failed", error);
    });
  });
}

const rootEl = document.getElementById("root");
if (!rootEl) {
  throw new Error("Missing #root element in index.html");
}
const appRoot = rootEl;

// Give the local API and retained reads a first attempt when the network drops.
const queryClient = new QueryClient({ defaultOptions: { queries: { networkMode: "offlineFirst" } } });

async function bootstrap() {
  const [{ default: App }, { AppErrorBoundary }, { onProfilerRender }, { localeReady }] = await Promise.all([
    import("./App"),
    import("./components/AppErrorBoundary"),
    import("./lib/profiler"),
    import("./i18n"),
  ]);
  await localeReady;

  ReactDOM.createRoot(appRoot).render(
    // vrooli:library-strings-provider start
    <LibraryStringsProvider translate={(key, fallback) => i18n.t(key, { defaultValue: fallback })}>
      <React.StrictMode>
        <SpatialNavProvider controller={spatialNav}>
          <QueryClientProvider client={queryClient}>
            {/* ErrorBoundary nests INSIDE QueryClientProvider (and after the
                ./i18n side-effect init above) so the localised fallback can
                call useTranslation. A render-time crash inside QueryClient
                itself would escape this boundary, but that failure mode is
                covered by react-query's own tests, not application logic. */}
            <AppErrorBoundary>
              {/* Top-level Profiler boundary. Inert in regular prod (react-dom strips
                  the profiling hook); emits user_timing entries via onProfilerRender
                  when the perf-build channel is active. See lib/profiler.ts. Add
                  inner <Profiler> boundaries around heavy subtrees as needed; do
                  not remove this one. */}
              <React.Profiler id="App" onRender={onProfilerRender}>
                <App />
              </React.Profiler>
            </AppErrorBoundary>
          </QueryClientProvider>
        </SpatialNavProvider>
      </React.StrictMode>
    </LibraryStringsProvider>
    // vrooli:library-strings-provider end
);
}

void bootstrap();
