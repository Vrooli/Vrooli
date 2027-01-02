import React from 'react';
import ReactDOM from 'react-dom/client';

import App from './App';
import './index.css';
import { Toast } from '@vrooli/react-component-library/Toast/1';
import { ToastManagerProvider } from '@vrooli/react-component-library/ToastManager/1';
import { initSpatialNav } from '@vrooli/iframe-bridge/spatial';

// Enable the shared D-pad/gamepad focus path before UI mount.
initSpatialNav();

ReactDOM.createRoot(document.getElementById('root') as HTMLElement).render(
  <React.StrictMode>
    <ToastManagerProvider>
      <App />
      <Toast />
    </ToastManagerProvider>
  </React.StrictMode>,
);
