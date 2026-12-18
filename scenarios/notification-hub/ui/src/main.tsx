import { SpatialNavProvider } from "@vrooli/iframe-bridge/react";
import { LibraryStringsProvider } from "@vrooli/react-component-library/useLocale/1";
import { BaseStyles } from "@vrooli/react-component-library/BaseStyles/1";
import { i18n } from "./i18n";
import React from "react";
import ReactDOM from "react-dom/client";
import { QueryClientProvider } from "@tanstack/react-query";
import { installChunkReloadGuard } from "@vrooli/api-base";
import { initIframeBridgeChild } from "@vrooli/iframe-bridge";
import { initSpatialNav } from "@vrooli/iframe-bridge/spatial";
// Keep the production entry's module graph connected to the route table and
// AppShell so ownership checks can follow the served browser entry.
import App from "./App";
import { createQueryClient } from "./api/queryClient";
import { initPendingNavigation } from "./features/pendingNav";
import "./styles.css";

// Self-heal stale lazy-chunk imports: every rebuild/restart deletes the old
// content-hashed Vite chunks, so a tab opened before a deploy (an installed app
// left open on a phone) would 404 on its next lazy() navigation, such as opening
// a decision packet. The guard reloads once (60s cooldown) on vite:preloadError.
installChunkReloadGuard();

// INTEROP-CRITICAL: Embedded mounts identify themselves before React renders so
// the parent shell can route iframe bridge events to this scenario.
if (window.parent !== window) {
  initIframeBridgeChild({ appId: "notification-hub" });
}

// INTEROP-CRITICAL: Spatial navigation is initialized at startup for embedded
// keyboard/gamepad control flows.
const spatialNav = initSpatialNav();
if (import.meta.hot) import.meta.hot.dispose(() => spatialNav.dispose());

if (import.meta.env.PROD && "serviceWorker" in navigator) {
  window.addEventListener("load", () => {
    navigator.serviceWorker.register("sw.js").catch((error: unknown) => {
      console.warn("Service worker registration failed", error);
    });
  });
}

// A notification tap can't drive navigation from the worker on iOS (the OS just
// foregrounds the app), so the worker stashes the target and we act on it here
// when the app loads or returns to the foreground. See features/pendingNav.ts.
initPendingNavigation();

const rootEl = document.getElementById("root");
if (!rootEl) {
  throw new Error("Missing #root element in index.html");
}
const appRoot = rootEl;

const queryClient = createQueryClient();

async function bootstrap() {
  const [{ ErrorBoundary }, { onProfilerRender }] = await Promise.all([
    import("./components/AppErrorBoundary"),
    import("./lib/profiler"),
  ]);

  ReactDOM.createRoot(appRoot).render(
    // vrooli:library-strings-provider start
    <LibraryStringsProvider translate={(key, fallback) => i18n.t(key, { defaultValue: fallback })}>
      <BaseStyles />
<React.StrictMode>
  <SpatialNavProvider controller={spatialNav}>
        <QueryClientProvider client={queryClient}>
          {/* ErrorBoundary nests INSIDE QueryClientProvider (and after the
              ./i18n side-effect init above) so the localised fallback can
              call useTranslation. A render-time crash inside QueryClient
              itself would escape this boundary, but that failure mode is
              covered by react-query's own tests, not application logic. */}
          <ErrorBoundary>
            {/* Top-level Profiler boundary. Inert in regular prod (react-dom strips
                the profiling hook); emits user_timing entries via onProfilerRender
                when the perf-build channel is active. See lib/profiler.ts. Add
                inner <Profiler> boundaries around heavy subtrees as needed; do
                not remove this one. */}
            <React.Profiler id="App" onRender={onProfilerRender}>
              <App />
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
