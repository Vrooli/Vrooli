import { buildApiUrl, resolveApiBase } from '@vrooli/api-base';
import { initIframeBridgeChild } from '@vrooli/iframe-bridge';
import { initSpatialNav } from '@vrooli/iframe-bridge/spatial';

if (window.parent !== window) {
  initIframeBridgeChild({ appId: 'web-studio' });
}
initSpatialNav();

const baseUrl = resolveApiBase();

// The API returns root-relative snapshot and thumbnail URLs. Under the
// scenario proxy these need the same mount prefix as ordinary requests.
export function studioUrl(path) {
  return /^\/(?!\/)/.test(path) ? buildApiUrl(path, { baseUrl }) : path;
}
