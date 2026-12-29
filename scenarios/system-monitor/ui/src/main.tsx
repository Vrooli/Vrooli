import { LibraryStringsProvider } from "@vrooli/react-component-library/useLocale/1";
import { BaseStyles } from "@vrooli/react-component-library/BaseStyles/1";
import { Profiler, StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { installChunkReloadGuard } from '@vrooli/api-base/client/chunk-reload'
import App from './App.tsx'
import { onProfilerRender } from './lib/profiler'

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
    __systemMonitorBridgeInitialized?: boolean;
  }
}

const initBridge = async () => {
  if (
    typeof window === 'undefined' ||
    window.parent === window ||
    window.__systemMonitorBridgeInitialized
  ) {
    return;
  }

  let parentOrigin: string | undefined;
  try {
    if (document.referrer) {
      parentOrigin = new URL(document.referrer).origin;
    }
  } catch {
    // Fall back to default origin when parsing fails.
  }

  const { initIframeBridgeChild } = await import('@vrooli/iframe-bridge');
  initIframeBridgeChild({ parentOrigin, appId: 'system-monitor' });
  window.__systemMonitorBridgeInitialized = true;
};

// Code-split routes use lazy(); after a rebuild the old hashed chunks are
// gone, so a tab opened before the deploy would crash on its next
// navigation. This guard reloads once (rate-limited) instead.
installChunkReloadGuard();

if ('serviceWorker' in navigator && import.meta.env.PROD) {
  window.addEventListener('load', () => {
    void navigator.serviceWorker.register('./sw.js', { scope: './' }).catch(() => {
      console.warn('Vega offline navigation is unavailable');
    });
  }, { once: true });
}

const mountApp = () => {
  const rootEl = document.getElementById('root');
  if (!rootEl) throw new Error('Root element not found');
  createRoot(rootEl).render(
    // vrooli:library-strings-provider start
    <LibraryStringsProvider translate={(_key, fallback) => fallback}>
      <StrictMode>
        <BaseStyles />
        {/* Top-level Profiler boundary. Inert in regular prod (react-dom strips
            the profiling hook); emits user_timing entries via onProfilerRender
            when the perf-build channel is active. See lib/profiler.ts. Add inner
            <Profiler> boundaries around heavy subtrees as needed; do not remove
            this one. */}
        <Profiler id="App" onRender={onProfilerRender}>
          <App />
        </Profiler>
      </StrictMode>
    </LibraryStringsProvider>
    // vrooli:library-strings-provider end
  );

  // Notification settings are also used by the lazy settings dialog. Keep
  // their component and preference machinery out of the startup parse path;
  // the initializer still attaches as soon as the application is mounted.
  void import('@vrooli/react-component-library/AppNotificationSettings/1')
    .then(({ initAppNotifications }) => { initAppNotifications(); })
    .catch((error: unknown) => { console.error('App notifications could not initialize', error); });
};

/** In development, one named state of the Plan page over an invented world: `/?scene=sm`. */
const mountScene = async (): Promise<boolean> => {
  if (!import.meta.env.DEV) return false;
  const options = new URLSearchParams(window.location.search);
  const scene = options.get('scene');
  if (!scene) return false;
  const { startScene } = await import('./features/plan/scene');
  const ready = await startScene(scene, options);
  mountApp();
  ready();
  return true;
};

void initBridge().finally(() => { void mountScene().then(isScene => { if (!isScene) mountApp(); }); });

let spatialNav: import("@vrooli/iframe-bridge/spatial").SpatialNavController | undefined;
let disposed = false;
const spatialTimer = window.setTimeout(() => {
  void import('@vrooli/iframe-bridge/spatial')
    .then(({ initSpatialNav }) => { if (!disposed) spatialNav = initSpatialNav(); });
}, 2200);

if (import.meta.hot) import.meta.hot.dispose(() => {
  disposed = true;
  window.clearTimeout(spatialTimer);
  spatialNav?.dispose();
});
