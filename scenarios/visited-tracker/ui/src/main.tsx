import React from "react";
import ReactDOM from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { BaseStyles } from "@vrooli/react-component-library/BaseStyles/1";
import { initIframeBridgeChild } from "@vrooli/iframe-bridge";
import App from "./App";
import { initSpatialNav } from '@vrooli/iframe-bridge/spatial';
import "./styles.css";

const queryClient = new QueryClient();

if (window.top !== window.self) {
  // INTEROP-CRITICAL: identify this child to the host's routing and diagnostics.
  initIframeBridgeChild({ appId: 'visited-tracker' });
}

// Enable the shared D-pad/gamepad focus path before UI mount.
initSpatialNav();

const rootElement = document.getElementById("root");
if (!rootElement) {
  throw new Error("Root element not found");
}

ReactDOM.createRoot(rootElement).render(
  <React.StrictMode>
    <QueryClientProvider client={queryClient}>
      <BaseStyles />
      <App />
    </QueryClientProvider>
  </React.StrictMode>
);
