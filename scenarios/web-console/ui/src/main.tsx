import { SpatialNavProvider } from "@vrooli/iframe-bridge/react";
import { i18n, localeReady } from "./i18n";
import { LibraryStringsProvider } from "@vrooli/react-component-library/useLocale/1";
import { BaseStyles } from "@vrooli/react-component-library/BaseStyles/1";
import React from "react";
import { BrowserRouter } from "react-router-dom";
import ReactDOM from "react-dom/client";
import { MutationCache, QueryCache, QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { installChunkReloadGuard } from "@vrooli/api-base";
import { initIframeBridgeChild } from "@vrooli/iframe-bridge";
import { initSpatialNav } from "@vrooli/iframe-bridge/spatial";
import App from "./App";
import { ConsoleLinkProvider } from "./components/ConsoleLinkProvider";
import { FileViewerHost } from "./components/FileViewerHost";
import { initAppNotifications } from "@vrooli/react-component-library/AppNotificationSettings/1";
import { registerVoiceTransport } from "./audio-integration";
import { installTouchHtmlFrameOrigin } from "./lib/touchHtmlFrameOrigin";
import "./design-tokens.css";
import "@vrooli/file-viewer/styles.css";
import "./styles.css";
import { onProfilerRender } from "./lib/profiler";
import { initializeActionFailureReporting, logActionFailure, reportFailureMeta } from "./lib/errors";
import { parseSidePane } from "./lib/workspaceRoutes";
import { useFilePreviewStore } from "./stores/useFilePreviewStore";
import type { PreviewSourceContext } from "@vrooli/file-viewer";

const queryClient = new QueryClient({
  queryCache: new QueryCache({
    onError: (error, query) => { reportFailureMeta(error, query.meta, "query"); },
  }),
  mutationCache: new MutationCache({
    onError: (error, _variables, _result, mutation) => { reportFailureMeta(error, mutation.meta, "mutation"); },
  }),
});

initializeActionFailureReporting();

// Seed the secondary file pane before the first render so a refresh restores
// the open viewer with no empty frame or layout jump.
const initialPath = window.location.pathname.replace(/\/+$/, "") || "/";
const initialPane = initialPath.startsWith("/devices") ? null : parseSidePane(window.location.search);
if (initialPane?.kind === "files") {
  useFilePreviewStore.setState({
    request: {
      sessionId: initialPane.sessionId,
      path: initialPane.path,
      source: initialPane.source as PreviewSourceContext,
    },
  });
}

registerVoiceTransport();

// DesktopFleet has its own origin-checked Device Control handshake. Keep
// generic inspection, screenshots and diagnostics off the desktop frame.
if (window.top !== window.self && window.location.pathname !== "/desktops") {
  initIframeBridgeChild({ appId: "web-console" });
}

// Keep controller navigation available both standalone and when embedded in a
// host frame. The bridge is process-wide and is disposed with the page.
const spatialNav = initSpatialNav();
if (import.meta.hot) {
  import.meta.hot.dispose(() => {
    spatialNav.dispose();
  });
}

// Code-split routes use lazy(); after a rebuild the old hashed chunks are
// gone, so a tab opened before the deploy would crash on its next
// navigation. This guard reloads once (rate-limited) instead.
installChunkReloadGuard();

// Chromium-only: keep an interactive HTML preview at the viewport origin so
// touch taps land on the control the person touched. WebKit/Gecko keep the
// normal drawer chrome above the preview (see lib/touchHtmlFrameOrigin.ts).
installTouchHtmlFrameOrigin();

// Re-confirm this installed app with Notification Hub and open the screen a
// notification tap asked for (no-op until app notifications are turned on).
initAppNotifications();

const rootEl = document.getElementById("root");
if (!rootEl) throw new Error("Missing #root element in index.html");

const renderApp = () => {
  ReactDOM.createRoot(rootEl).render(
    // vrooli:library-strings-provider start
    <LibraryStringsProvider translate={(key, fallback) => i18n.t(key, { defaultValue: fallback })}>
      <BaseStyles />
      <React.StrictMode>
        <SpatialNavProvider controller={spatialNav}>
          <QueryClientProvider client={queryClient}>
            <BrowserRouter>
              <ConsoleLinkProvider>
                <FileViewerHost>
                  <React.Profiler id="App" onRender={onProfilerRender}>
                    <App />
                  </React.Profiler>
                </FileViewerHost>
              </ConsoleLinkProvider>
            </BrowserRouter>
          </QueryClientProvider>
        </SpatialNavProvider>
      </React.StrictMode>
    </LibraryStringsProvider>
    // vrooli:library-strings-provider end
  );
};

void localeReady.then(renderApp).catch((error: unknown) => {
  logActionFailure("web_console.locale.initialize", error);
  ReactDOM.createRoot(rootEl).render(
    <div role="alert" className="m-4 rounded-lg border border-wc-error bg-wc-error-surface p-4 text-sm text-wc-error-text">
      Web Console could not initialize its language resources. Reload the page to try again.
    </div>,
  );
});
