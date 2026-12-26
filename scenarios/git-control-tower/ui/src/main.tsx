import { SpatialNavProvider } from "@vrooli/iframe-bridge/react";
import { i18n } from "./i18n";
import { LibraryStringsProvider } from "@vrooli/react-component-library/useLocale/1";
import { BaseStyles } from "@vrooli/react-component-library/BaseStyles/1";
import { Toast } from "@vrooli/react-component-library/Toast/1";
import { ToastManagerProvider } from "@vrooli/react-component-library/ToastManager/1";
import React from "react";
import ReactDOM from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { initIframeBridgeChild } from "@vrooli/iframe-bridge";
import { initSpatialNav } from "@vrooli/iframe-bridge/spatial";
import App from "./App";
import { initAppNotifications } from "@vrooli/react-component-library/AppNotificationSettings/1";
import { startBrowserLayoutObservations } from "./lib/browserLayoutObservations";
import { ErrorBoundary } from "./components/AppErrorBoundary";
import { onProfilerRender } from "./lib/profiler";
import "./design-tokens.css";
import "./styles.css";

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      // Reuse a just-fetched result across quick remounts and panel switches;
      // active queries still refresh on focus/reconnect once stale. Individual
      // hooks can choose a longer domain-specific freshness window.
      staleTime: 5_000,
    },
  },
});

if (window.top !== window.self) {
  // INTEROP-CRITICAL: Embedded mounts must identify themselves so the parent bridge can route events correctly.
  initIframeBridgeChild({ appId: "git-control-tower" });
}

// INTEROP-CRITICAL: Spatial navigation must be initialized at startup for iframe-hosted remote control flows.
const spatialNav = initSpatialNav();
if (import.meta.hot) import.meta.hot.dispose(() => spatialNav.dispose());

// Re-confirm this installed app with Notification Hub and open the screen a
// notification tap asked for (no-op until app notifications are turned on).
initAppNotifications();

const rootElement = document.getElementById("root");
if (!rootElement) {
  throw new Error("Root element #root not found");
}

ReactDOM.createRoot(rootElement).render(
    // vrooli:library-strings-provider start
    <LibraryStringsProvider translate={(key, fallback) => i18n.t(key, { defaultValue: fallback })}>
      <BaseStyles />
  <React.StrictMode>
    <SpatialNavProvider controller={spatialNav}>
      <ErrorBoundary>
        <QueryClientProvider client={queryClient}>
          {/* One arbitrated home for transient notices. Before this, three
              hand-rolled toasts each pinned themselves to the same corner and
              rendered on top of one another. */}
          <ToastManagerProvider maxVisible={4}>
            {/* Top-level Profiler boundary. Inert in regular prod (react-dom strips
                the profiling hook); emits user_timing entries via onProfilerRender
                when the perf-build channel is active. See lib/profiler.ts. */}
            <React.Profiler id="App" onRender={onProfilerRender}>
              <App />
            </React.Profiler>
            <Toast label="Notifications" />
          </ToastManagerProvider>
        </QueryClientProvider>
      </ErrorBoundary>
    </SpatialNavProvider>
  </React.StrictMode>

    </LibraryStringsProvider>
    // vrooli:library-strings-provider end
);

const stopLayoutObservations = startBrowserLayoutObservations();
if (import.meta.hot) import.meta.hot.dispose(stopLayoutObservations);
