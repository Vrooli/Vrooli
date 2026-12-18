import { SpatialNavProvider } from "@vrooli/iframe-bridge/react";
import { LibraryStringsProvider } from "@vrooli/react-component-library/useLocale/1";
import { BaseStyles } from "@vrooli/react-component-library/BaseStyles/1";
import React from "react";
import ReactDOM from "react-dom/client";
import { installChunkReloadGuard } from "@vrooli/api-base";
import { initIframeBridgeChild } from "@vrooli/iframe-bridge";
import { initSpatialNav } from "@vrooli/iframe-bridge/spatial";
import App from "./App";
import { AppErrorBoundary } from "./components/AppErrorBoundary";
import { i18n } from "./i18n";
import { onProfilerRender } from "./lib/profiler";
import "./styles.css";

// INTEROP-CRITICAL: Embedded mounts identify themselves before React renders so
// the parent shell can route iframe bridge events to this scenario.
if (window.parent !== window) {
  initIframeBridgeChild({ appId: "personal-planner" });
}

// INTEROP-CRITICAL: Spatial navigation is initialized at startup for embedded
// keyboard/gamepad control flows.
// The installed Hisense launcher predates the native Portal TV marker.
const portalTVVersion = Number(/\bVrooliPortalTV\/(\d+)/.exec(navigator.userAgent)?.[1] ?? 0);
const isPortalTV = portalTVVersion > 0 || /\bAndroid [^;]+; SmartTV 4K Build\/[^;]+; wv\b/.test(navigator.userAgent);
if (isPortalTV) document.documentElement.setAttribute("data-planner-tv", "");
const spatialNav = initSpatialNav({
  directionalKeys: isPortalTV,
  onUnhandledBack: portalTVVersion >= 2 && window.parent === window
    ? () => window.location.assign("/.well-known/vrooli-portal/gamepad-back")
    : undefined,
});
if (import.meta.hot) import.meta.hot.dispose(() => spatialNav.dispose());

// Code-split routes use lazy(); after a rebuild the old hashed chunks are
// gone, so a tab opened before the deploy would crash on its next navigation.
// The shared guard reloads once and prevents a stale chunk loop.
installChunkReloadGuard();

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
ReactDOM.createRoot(rootEl).render(
  // vrooli:library-strings-provider start
  <LibraryStringsProvider translate={(key, fallback) => i18n.t(key, { defaultValue: fallback })}>
    <BaseStyles />
    <React.StrictMode>
      <SpatialNavProvider controller={spatialNav}>
        <AppErrorBoundary>
          <React.Profiler id="App" onRender={onProfilerRender}>
            <App />
          </React.Profiler>
        </AppErrorBoundary>
      </SpatialNavProvider>
    </React.StrictMode>
  </LibraryStringsProvider>
  // vrooli:library-strings-provider end
);
