import { SpatialNavProvider } from "@vrooli/iframe-bridge/react";
import React from "react";
import ReactDOM from "react-dom/client";
import { LibraryStringsProvider } from "@vrooli/react-component-library/useLocale/1";
import { BaseStyles } from "@vrooli/react-component-library/BaseStyles/1";
import { initIframeBridgeChild } from "@vrooli/iframe-bridge";
import { initSpatialNav } from "@vrooli/iframe-bridge/spatial";
import "./styles.css";
import "@vrooli/compute-ui/styles.css";
import "./look.css";
import type { Start } from "./app/start";
import { AppErrorBoundary } from "./components/AppErrorBoundary";
import { CrashPage } from "./components/CrashPage";
import { i18n } from "./i18n";
import { applyStoredTheme } from "./theme/ThemeProvider";

// INTEROP-CRITICAL: Embedded mounts identify themselves before React renders so
// the parent shell can route iframe bridge events to this scenario.
if (window.parent !== window) {
  initIframeBridgeChild({ appId: "compute-manager" });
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

const rootEl = document.getElementById("root");
if (!rootEl) {
  throw new Error("Missing #root element in index.html");
}
const root = ReactDOM.createRoot(rootEl);
applyStoredTheme();

/** The real services, or in development one named scene of the invented world. */
async function begin(): Promise<{ start: Start; ready?: () => void }> {
  if (import.meta.env.DEV) {
    const options = new URLSearchParams(window.location.search);
    const scene = options.get("scene");
    if (scene) return (await import("./app/scene")).startScene(scene, options);
  }
  const { clients } = await import("./api/client");
  return { start: { clients } };
}

async function bootstrap() {
  const [{ default: App }, { onProfilerRender }, { start, ready }] = await Promise.all([
    import("./App"),
    import("./lib/profiler"),
    begin(),
  ]);

  root.render(
    // vrooli:library-strings-provider start
    <LibraryStringsProvider translate={(key, fallback) => i18n.t(key, { defaultValue: fallback })}>
      <BaseStyles />
    <React.StrictMode>
      <SpatialNavProvider controller={spatialNav}>
        <AppErrorBoundary>
          {/* Top-level Profiler boundary. Inert in regular prod (react-dom strips
              the profiling hook); emits user_timing entries via onProfilerRender
              when the perf-build channel is active. See lib/profiler.ts. */}
          <React.Profiler id="App" onRender={onProfilerRender}>
            <App start={start} />
          </React.Profiler>
        </AppErrorBoundary>
      </SpatialNavProvider>
    </React.StrictMode>
    </LibraryStringsProvider>
    // vrooli:library-strings-provider end
);
  ready?.();
}

// A part that can't be fetched, after an update for example, would leave an empty screen.
bootstrap().catch((error: unknown) => {
  console.error("The app could not start", error);
  root.render(<CrashPage error={error} />);
});
