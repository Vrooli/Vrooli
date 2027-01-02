import { getPublicBranding } from '../../../shared/api/branding';
import { getLandingConfig } from '../../../shared/api/landing';
import type { LandingConfigResponse, PublicBranding } from '../../../shared/api/types';

let brandingRequest: Promise<PublicBranding | null> | undefined;
let frontPageRequest: Promise<LandingConfigResponse | null> | undefined;

/** One public branding read per page load, shared by every site surface. */
export function loadSiteBranding(): Promise<PublicBranding | null> {
  brandingRequest ??= getPublicBranding().catch((error: unknown) => {
    console.error('[landing-page-business-suite] public branding unavailable', error);
    brandingRequest = undefined;
    return null;
  });
  return brandingRequest;
}

/**
 * The published front page, for pages outside the landing experience: it owns
 * the brand and the menu every page shows. Read without a visitor identity, so
 * signing in or opening an account never joins an experiment.
 */
export function loadFrontPage(): Promise<LandingConfigResponse | null> {
  frontPageRequest ??= getLandingConfig(undefined, undefined, { route: '/' }).catch(() => {
    frontPageRequest = undefined;
    return null;
  });
  return frontPageRequest;
}

/** Test seam: forget the cached reads. */
export function resetSiteBrandingCache() {
  brandingRequest = undefined;
  frontPageRequest = undefined;
}
