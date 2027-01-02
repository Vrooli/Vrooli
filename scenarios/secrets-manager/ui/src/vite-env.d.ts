/// <reference types="vite/client" />

// Host-provided runtime configuration injected before the app mounts. The
// desktop/bundle shell sets this; the value is never baked into the bundle.
interface Window {
  __SECRETS_MANAGER_CONFIG__?: {
    apiBaseUrl?: string;
    ownerToken?: string;
  };
}
