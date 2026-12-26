import React from "react";
import ReactDOM from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { initIframeBridgeChild } from "@vrooli/iframe-bridge/child";
import { initSpatialNav } from "@vrooli/iframe-bridge/spatial";
import { ToastManagerProvider } from "@vrooli/react-component-library/ToastManager/1";
import { Toast } from "@vrooli/react-component-library/Toast/1";
import App from "./App";
import "./styles.css";

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      // Disable retries for faster failure feedback
      retry: false,
      // Shorter staleTime for testing environments
      staleTime: 0,
      // Always refetch on mount to ensure fresh data
      refetchOnMount: true,
      // Keep data in cache for 5 minutes
      gcTime: 5 * 60 * 1000,
    },
  },
});

// Initialize iframe bridge before React render
const BRIDGE_FLAG = '__vrooli_iframe_bridge_initialized__';
if (
  typeof window !== 'undefined' &&
  window.parent !== window &&
  !((window as unknown as Record<string, unknown>)[BRIDGE_FLAG] ?? false)
) {
  let parentOrigin: string | undefined;

  try {
    if (document.referrer) {
      parentOrigin = new URL(document.referrer).origin;
    }
  } catch (error) {
    console.warn('[tidiness-manager] Unable to determine parent origin for iframe bridge', error);
  }

  initIframeBridgeChild({
    parentOrigin,
    appId: 'tidiness-manager',
    captureLogs: { enabled: true, streaming: true },
    captureNetwork: { enabled: true, streaming: true },
  });
  (window as unknown as Record<string, unknown>)[BRIDGE_FLAG] = true;
}

const rootElement = document.getElementById("root");
if (!rootElement) {
  throw new Error("Root element #root was not found");
}

initSpatialNav();
ReactDOM.createRoot(rootElement).render(
  <React.StrictMode>
    <QueryClientProvider client={queryClient}>
      <ToastManagerProvider>
        <App />
        <Toast />
      </ToastManagerProvider>
    </QueryClientProvider>
  </React.StrictMode>
);
