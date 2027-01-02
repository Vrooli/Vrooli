import { buildApiUrl } from '@vrooli/api-base';
import { apiGet, API_BASE } from './common';

/** One declared external identity provider and whether the operator enabled it. */
export interface SocialProvider {
  key: string;
  display_name: string;
  configured: boolean;
}

/**
 * List the providers the operator has configured. Only configured providers
 * are offered, so a missing client id hides the option instead of dead-ending.
 */
export async function listSocialProviders(): Promise<SocialProvider[]> {
  const response = await apiGet<{ providers?: SocialProvider[] }>('/auth/social/providers');
  const providers = Array.isArray(response.providers) ? response.providers : [];
  return providers.filter((provider) => provider.configured);
}

/**
 * The browser navigation that starts a provider flow. `next` is the in-app
 * path to resume at; the server validates it and rejects anything off-site.
 */
export function socialStartUrl(provider: string, next?: string): string {
  const base = buildApiUrl(`/auth/social/${encodeURIComponent(provider)}/start`, { baseUrl: API_BASE });
  return next ? `${base}?next=${encodeURIComponent(next)}` : base;
}

/** Human-readable copy for the status the callback appends to the sign-in page. */
export function socialErrorMessage(status: string | null): string | null {
  switch (status) {
    case 'not_linked':
      return 'That account is not linked to a site account yet. Sign in with your email, then connect it under Account Security.';
    case 'cancelled':
      return 'That sign-in was cancelled. You can try again or use your email.';
    case 'expired':
      return 'That sign-in link expired or was already used. Please try again.';
    case 'unavailable':
      return 'That sign-in method is not available right now. Please use your email.';
    case 'failed':
      return 'We could not finish signing in with that provider. Please try again or use your email.';
    default:
      return null;
  }
}
