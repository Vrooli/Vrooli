import { SpatialNavProvider } from "@vrooli/iframe-bridge/react";
import { LibraryStringsProvider } from "@vrooli/react-component-library/useLocale/1";
import { initAppNotifications } from "@vrooli/react-component-library/AppNotificationSettings/1";
import React from "react";
import ReactDOM from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { installChunkReloadGuard } from "@vrooli/api-base";
import { initIframeBridgeChild } from "@vrooli/iframe-bridge";
import { initSpatialNav } from "@vrooli/iframe-bridge/spatial";
import App from "./App";
import { i18n } from "./i18n";
import "./styles.css";

// A deploy can replace hashed lazy-route chunks while an operator tab still
// holds the previous index.html. Reload once to recover that stale tab instead
// of leaving the operator at a render-time error boundary.
installChunkReloadGuard();

// INTEROP-CRITICAL: Embedded mounts identify themselves before React renders so
// the parent shell can route iframe bridge events to this scenario.
if (window.parent !== window) {
  initIframeBridgeChild({ appId: "data-backup-manager" });
}

// INTEROP-CRITICAL: Spatial navigation is initialized at startup for embedded
// keyboard/gamepad control flows.
const spatialNav = initSpatialNav();
if (import.meta.hot) import.meta.hot.dispose(() => spatialNav.dispose());

// Keep the UI installable and provide an app-shell fallback when a previously
// loaded operator opens it while the network is temporarily absent.
if (import.meta.env.PROD && "serviceWorker" in navigator) {
	window.addEventListener("load", () => {
		void navigator.serviceWorker.register("/sw.js").catch(() => {
			// Offline support is best-effort; the live API remains authoritative.
		});
	});
}

const rootEl = document.getElementById("root");
if (!rootEl) {
  throw new Error("Missing #root element in index.html");
}
const appRoot = rootEl;

const queryClient = new QueryClient();

// Re-confirm the installed app and honor notification taps that open DBM.
initAppNotifications();

async function bootstrap() {
  const [{ ErrorBoundary }, { onProfilerRender }] = await Promise.all([
    import("./components/AppErrorBoundary"),
    import("./lib/profiler"),
  ]);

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
    </LibraryStringsProvider>
    // vrooli:library-strings-provider end
  );
}

void bootstrap();
