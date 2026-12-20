import React from 'react';
import ReactDOM from 'react-dom/client';
import { initIframeBridgeChild } from '@vrooli/iframe-bridge/child';
import { initSpatialNav } from '@vrooli/iframe-bridge/spatial';
import App from './App.jsx';
import './global.css';
import { onProfilerRender } from './lib/profiler';

// INTEROP-CRITICAL: initialize the host-frame bridge and spatial navigation before mounting React.

declare global {
  interface Window {
    __apiLibraryBridgeInitialized?: boolean;
  }
}

if (typeof window !== 'undefined' && window.parent !== window && !window.__apiLibraryBridgeInitialized) {
  let parentOrigin;
  try {
    if (document.referrer) {
      parentOrigin = new URL(document.referrer).origin;
    }
  } catch (error) {
    console.warn('[ApiLibrary] Unable to parse parent origin for iframe bridge', error);
  }

  initIframeBridgeChild({ parentOrigin, appId: 'api-library' });
  window.__apiLibraryBridgeInitialized = true;
}

if (typeof window !== 'undefined') {
  initSpatialNav();
}

const rootElement = document.getElementById('root');
if (!rootElement) {
  throw new Error('Required #root element is missing');
}

ReactDOM.createRoot(rootElement).render(
  <React.StrictMode>
    <React.Profiler id="App" onRender={onProfilerRender}>
      <App />
    </React.Profiler>
  </React.StrictMode>
);
