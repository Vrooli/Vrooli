import { SpatialNavProvider } from "@vrooli/iframe-bridge/react";
import React from "react";
import ReactDOM from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { initIframeBridgeChild } from "@vrooli/iframe-bridge";
import { initSpatialNav } from "@vrooli/iframe-bridge/spatial";
import { BaseStyles } from "@vrooli/react-component-library/BaseStyles/1";
import App from "./App";
import "./design-tokens.css";
import "./styles.css";
import { onProfilerRender } from "./lib/profiler";

const spatialNav = initSpatialNav();
if (import.meta.hot) import.meta.hot.dispose(() => spatialNav.dispose());

const queryClient = new QueryClient();

// ╔══════════════════════════════════════════════════════════════╗
// ║  INTEROP-CRITICAL: Iframe bridge initialization              ║
// ║                                                              ║
// ║  Must run BEFORE React mount so that:                        ║
// ║  1. Storage shimming is in place before any component        ║
// ║     accesses localStorage/sessionStorage                     ║
// ║  2. The bridge message channel is ready for host commands    ║
// ║                                                              ║
// ║  The window.parent check ensures this is a no-op when        ║
// ║  running outside an iframe (localhost, tunnel).              ║
// ╚══════════════════════════════════════════════════════════════╝

declare global {
  interface Window {
    __deploymentManagerBridgeInitialized?: boolean;
  }
}

if (
  typeof window !== "undefined" &&
  window.parent !== window &&
  !window.__deploymentManagerBridgeInitialized
) {
  let parentOrigin: string | undefined;
  try {
    if (document.referrer) {
      parentOrigin = new URL(document.referrer).origin;
    }
  } catch {
    // Fall back to default origin when parsing fails.
  }

  initIframeBridgeChild({ parentOrigin, appId: "deployment-manager" });
  window.__deploymentManagerBridgeInitialized = true;
}

if (import.meta.env.PROD && "serviceWorker" in navigator) {
  window.addEventListener("load", () => {
    navigator.serviceWorker.register("/sw.js").catch((error: unknown) => {
      console.warn("Service worker registration failed", error);
    });
  });
}

const rootElement = document.getElementById("root");
if (!rootElement) {
  throw new Error("Root element not found - check index.html has <div id=\"root\"></div>");
}
ReactDOM.createRoot(rootElement).render(
  <React.StrictMode>
    <SpatialNavProvider controller={spatialNav}>
      <React.Profiler id="deployment-manager" onRender={onProfilerRender}>
        <QueryClientProvider client={queryClient}>
          <BaseStyles />
          <App />
        </QueryClientProvider>
      </React.Profiler>
    </SpatialNavProvider>
  </React.StrictMode>
);
