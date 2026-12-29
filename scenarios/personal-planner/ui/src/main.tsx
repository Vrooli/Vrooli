import { SpatialNavProvider } from "@vrooli/iframe-bridge/react";
import { LibraryStringsProvider } from "@vrooli/react-component-library/useLocale/1";
import React from "react";
import ReactDOM from "react-dom/client";
import { installChunkReloadGuard } from "@vrooli/api-base";
import { initSpatialNav } from "@vrooli/iframe-bridge/spatial";
import App from "./App";
import { AppErrorBoundary } from "./components/AppErrorBoundary";
import { i18n, i18nReady } from "./i18n";
import { onProfilerRender } from "./lib/profiler";
import "./observatory/styles/observatory.css";

// INTEROP-CRITICAL: Embedded mounts identify themselves before React renders so
// the parent shell can route iframe bridge events to this scenario. The bridge
// child is loaded only when embedded; a standalone tab never downloads it.
const bridgeReady: Promise<void> = window.parent !== window
  ? import("@vrooli/iframe-bridge").then(({ initIframeBridgeChild }) => {
    initIframeBridgeChild({ appId: "personal-planner" });
  })
  : Promise.resolve();

// INTEROP-CRITICAL: Spatial navigation is initialized at startup for embedded
// keyboard/gamepad control flows.
// The installed Hisense launcher predates the native Portal TV marker, and a
// Portal viewer embeds this app on its own origin, so the user agent is not a
// dependable TV signal on its own. The host forwards `display=tv` (the launcher
// and Portal both append it), so treat that shared signal as authoritative and
// keep the user-agent match as a fallback for the standalone launcher path.
const portalTVVersion = Number(/\bVrooliPortalTV\/(\d+)/.exec(navigator.userAgent)?.[1] ?? 0);
const tvByUserAgent = portalTVVersion > 0 || /\bAndroid [^;]+; SmartTV 4K Build\/[^;]+; wv\b/.test(navigator.userAgent);
const tvByDisplay = new URLSearchParams(window.location.search).get("display") === "tv";
const isPortalTV = tvByUserAgent || tvByDisplay;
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
const root = ReactDOM.createRoot(rootEl);
// Render once the bridge has identified this app and the starting language is loaded.
void Promise.allSettled([bridgeReady, i18nReady]).then(() => root.render(
  // vrooli:library-strings-provider start
  <LibraryStringsProvider translate={(key, fallback) => i18n.t(key, { defaultValue: fallback })}>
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
));
