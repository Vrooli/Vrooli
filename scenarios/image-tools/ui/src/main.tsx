import { Providers } from "./app/providers";
import { i18n, localeReady } from "./i18n";
import { BaseStyles } from "@vrooli/react-component-library/BaseStyles/1";
import { LibraryStringsProvider } from "@vrooli/react-component-library/useLocale/1";
import { SpatialNavProvider } from "@vrooli/iframe-bridge/react";
import React from "react";
import ReactDOM from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { initIframeBridgeChild } from "@vrooli/iframe-bridge";
import { initSpatialNav } from "@vrooli/iframe-bridge/spatial";
import { reloadForStaleChunk } from "@vrooli/api-base";
import "./styles.css";
import "./app/home.css";
import { Opening } from "./app/Opening";

// INTEROP-CRITICAL: Embedded mounts identify themselves before React renders so
// the parent shell can route iframe bridge events to this scenario.
if (window.parent !== window) {
  initIframeBridgeChild({ appId: "image-tools" });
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

// A browser can be offline while the loopback server is fully reachable.
// Do not suspend local editing or replay an offline mutation later.
const queryClient = new QueryClient({
  defaultOptions: { queries: { networkMode: "always" }, mutations: { networkMode: "always" } },
});

const root = ReactDOM.createRoot(appRoot);

async function bootstrap() {
  const [{ default: App }, { ErrorBoundary }, { onProfilerRender }] = await Promise.all([
    import("./App"),
    import("./components/AppErrorBoundary"),
    import("./lib/profiler"),
    localeReady,
  ]);

  root.render(
    // vrooli:library-strings-provider start
    <LibraryStringsProvider
      translate={(key, fallback) => {
        const translated: unknown = i18n.getResource(i18n.language, "translation", key);
        return typeof translated === "string" ? translated : fallback;
      }}
    >
      <BaseStyles />
      <React.StrictMode>
        <SpatialNavProvider controller={spatialNav}>
          <QueryClientProvider client={queryClient}>
            <ErrorBoundary>
              <React.Profiler id="App" onRender={onProfilerRender}>
                <Providers>
                  <App />
                </Providers>
              </React.Profiler>
            </ErrorBoundary>
          </QueryClientProvider>
        </SpatialNavProvider>
      </React.StrictMode>
    </LibraryStringsProvider>,
    // vrooli:library-strings-provider end
  );
}

// Before the editor mounts, refresh a stale entry point once. After startup
// the person editing decides whether to reload a failed view.
function retryStartup(event: Event) {
  if (reloadForStaleChunk()) event.preventDefault();
}
window.addEventListener("vite:preloadError", retryStartup);
root.render(<Providers><Opening /></Providers>);
void bootstrap().catch(() => {
  root.render(
    <Providers>
      <Opening error={{ code: "network" }} retry={() => window.location.reload()} />
    </Providers>,
  );
}).finally(() => window.removeEventListener("vite:preloadError", retryStartup));
