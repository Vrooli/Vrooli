import type { SignInContext, SignInFlow } from '../../../shared/api';

const ALLOWED_LOOPBACK_HOSTS = new Set(['127.0.0.1', 'localhost', '[::1]', '::1']);

/**
 * App callbacks must stay on this machine: loopback HTTP for native apps or the
 * vrooli: scheme for the desktop shell. Anything else is refused before a
 * credential is sent.
 */
export function isAllowedCallbackUrl(urlString: string): boolean {
  try {
    const url = new URL(urlString);
    if (url.protocol === 'vrooli:') return true;
    if (url.protocol === 'http:' || url.protocol === 'https:') return ALLOWED_LOOPBACK_HOSTS.has(url.hostname);
    return false;
  } catch {
    return false;
  }
}

/**
 * `client` and `purpose` only choose how the page looks. They are kept to
 * short identifiers so nothing free-form rides along in the stored context.
 */
export function presentationKey(value: string | null | undefined): string | undefined {
  return value && /^[a-z0-9][a-z0-9-]{0,39}$/.test(value) ? value : undefined;
}

/** Reads app parameters from the sign-in page URL. */
export function signInContextFromSearch(params: URLSearchParams): SignInContext | undefined {
  const redirect = params.get('redirect_uri');
  const desktop = params.get('desktop_link') === 'true';
  if (!redirect && !desktop) return undefined;
  const scopes = params.get('scopes')?.split(',').map((scope) => scope.trim()).filter(Boolean);
  const context: SignInContext = {
    ...(redirect ? { redirect_uri: redirect } : {}),
    app: params.get('app') || undefined,
    state: params.get('state') || undefined,
    code_challenge: params.get('code_challenge') || undefined,
    code_challenge_method: params.get('code_challenge_method') || undefined,
    ...(desktop ? { desktop_link: true } : {}),
    installation_id: params.get('installation_id') || undefined,
    resource: params.get('resource') || undefined,
    audience: params.get('audience') || undefined,
    ...(scopes && scopes.length > 0 ? { scopes } : {}),
    business_account_id: params.get('business_account_id') || undefined,
    client: presentationKey(params.get('client')),
    purpose: presentationKey(params.get('purpose')),
  };
  return JSON.parse(JSON.stringify(context)) as SignInContext;
}

export function flowForContext(context?: SignInContext): SignInFlow {
  if (context?.desktop_link) return 'desktop_link';
  if (context?.redirect_uri) return 'native_app';
  return 'browser';
}

/** Why an app context cannot be completed, or null when it can. */
export function contextProblem(context: SignInContext): string | null {
  if (!context.redirect_uri || !isAllowedCallbackUrl(context.redirect_uri)) {
    return 'This app asked to return to an address that is not on this computer.';
  }
  if (context.code_challenge_method !== 'S256' || !context.code_challenge) {
    return 'This app sent an incomplete security check. Start sign-in again from the app.';
  }
  if (context.desktop_link) {
    if (!context.installation_id || !context.resource || context.audience !== `scenario:${context.resource}` || !context.scopes?.length) {
      return 'This desktop connection request is incomplete. Start again from the desktop app.';
    }
  }
  return null;
}

/** Only same-site paths are honored as a post-sign-in destination. A visitor
 * with no destination lands on their account hub, not the marketing homepage. */
export function safeNextPath(raw: string | null): string {
  if (!raw || !raw.startsWith('/') || raw.startsWith('//') || raw.startsWith('/\\')) return '/account';
  return raw;
}

const NEXT_KEY = 'lpbs.sign-in.next';
const NEXT_KEPT_MS = 30 * 60 * 1000;

/**
 * The emailed link opens without the page's `next`, so the destination is kept
 * in this browser while the email is on its way.
 */
export function rememberNextPath(path: string): void {
  try {
    if (path === '/account') localStorage.removeItem(NEXT_KEY);
    else localStorage.setItem(NEXT_KEY, JSON.stringify({ path, at: Date.now() }));
  } catch { /* Without storage the link lands on the account page. */ }
}

export function rememberedNextPath(): string | null {
  try {
    const kept = JSON.parse(localStorage.getItem(NEXT_KEY) ?? 'null') as { path?: unknown; at?: unknown } | null;
    return typeof kept?.path === 'string' && typeof kept.at === 'number' && Date.now() - kept.at < NEXT_KEPT_MS ? kept.path : null;
  } catch { return null; }
}

/** Human names for requested capabilities, e.g. "demo:read" → "Read demo". */
export function describeScope(scope: string): string {
  const [resource, action] = scope.split(':');
  if (!resource || !action) return scope;
  const verb = { read: 'Read', write: 'Change', admin: 'Manage', use: 'Use' }[action] ?? action;
  return `${verb} ${resource.replace(/[-_]/g, ' ')}`;
}

// Keep hosted request identifiers in the fragment through browser sign-in.
// They never need to travel to the login handler or to another origin.
export function hostedReturnPath(path: string, hash: string): string {
  return path === '/auth/hosted' && /^#[A-Za-z0-9_-]{43}$/.test(hash) ? path + hash : path;
}
