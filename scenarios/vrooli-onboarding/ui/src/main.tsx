import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { initIframeBridgeChild } from "@vrooli/iframe-bridge";
import { BaseStyles } from "@vrooli/react-component-library/BaseStyles/1";
import { LibraryStringsProvider } from "@vrooli/react-component-library/useLocale/1";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { onboardingTransport } from "./api/base";
import { App } from "./App";
import { i18n } from "./i18n";
import "./design-tokens.css";
import "./styles.css";

// spatial-nav: disabled

const queryClient = new QueryClient({
  // The library tells us when something changed, so an answer stays good until then.
  // A computer without internet can still answer on its own address. Try
  // local requests even when the browser says it has no network.
  defaultOptions: {
    queries: { staleTime: 30_000, retry: 1, networkMode: "always", refetchOnReconnect: true },
    mutations: { networkMode: "always" },
  },
});

// INTEROP-CRITICAL: lets a page that embeds us talk to us.
if (window.top !== window.self) initIframeBridgeChild({ appId: "vrooli-onboarding" });

if (import.meta.env.PROD && window.isSecureContext && "serviceWorker" in navigator) {
  window.addEventListener("load", () => {
    // Relative to the page's base, so it also works behind a path of somebody else.
    navigator.serviceWorker.register(new URL("sw.js", document.baseURI)).catch(() => undefined);
  });
}

const root = document.getElementById("root");
if (!root) throw new Error("Root element '#root' was not found");

createRoot(root).render(
  <>
    <BaseStyles />
    {/* vrooli:library-strings-provider start */}
    <LibraryStringsProvider translate={(key, fallback) => i18n.t(key, { defaultValue: fallback })}>
      <StrictMode>
        <QueryClientProvider client={queryClient}>
          <App transport={onboardingTransport()} />
        </QueryClientProvider>
      </StrictMode>
    </LibraryStringsProvider>
    {/* vrooli:library-strings-provider end */}
  </>,
);
