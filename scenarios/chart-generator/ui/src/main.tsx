import React from 'react';
import ReactDOM from 'react-dom/client';

import App from './App';
import './index.css';
import { Toaster } from './components/ui/toaster';
import { initSpatialNav } from '@vrooli/iframe-bridge/spatial';

// Enable the shared D-pad/gamepad focus path before UI mount.
initSpatialNav();

ReactDOM.createRoot(document.getElementById('root') as HTMLElement).render(
  <React.StrictMode>
    <App />
    <Toaster />
  </React.StrictMode>,
);
