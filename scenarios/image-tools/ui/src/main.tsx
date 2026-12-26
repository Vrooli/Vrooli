import { Providers } from "./app/providers";
import { i18n } from "./i18n";
import { BaseStyles } from "@vrooli/react-component-library/BaseStyles/1";
import { LibraryStringsProvider } from "@vrooli/react-component-library/useLocale/1";
import { SpatialNavProvider } from "@vrooli/iframe-bridge/react";
import React from "react";
import ReactDOM from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { initIframeBridgeChild } from "@vrooli/iframe-bridge";
import { initSpatialNav } from "@vrooli/iframe-bridge/spatial";
import "./styles.css";

// A deployment can replace lazy chunks while an old tab is still open. Reload
// once per 30-second window; a still-stale deployment falls through to the
// app-level ErrorBoundary instead of trapping the operator in a reload loop.
const chunkReloadKey = "image-tools:chunk-reload-at";
window.addEventListener("vite:preloadError", (event) => {
  event.preventDefault();
  const lastReload = Number(sessionStorage.getItem(chunkReloadKey) ?? "0");
  if (!Number.isFinite(lastReload) || lastReload === 0 || Date.now() - lastReload > 30_000) {
    sessionStorage.setItem(chunkReloadKey, String(Date.now()));
    window.location.reload();
  }
});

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

const queryClient = new QueryClient();

async function bootstrap() {
  const [{ default: App }, { ErrorBoundary }, { onProfilerRender }] = await Promise.all([
    import("./App"),
    import("./components/AppErrorBoundary"),
    import("./lib/profiler"),
  ]);

  ReactDOM.createRoot(appRoot).render(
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

void bootstrap();
