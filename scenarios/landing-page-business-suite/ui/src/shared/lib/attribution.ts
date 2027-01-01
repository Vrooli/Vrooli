import { getVisitorId, metricsAllowed } from './visitorIdentity';

export { getVisitorId } from './visitorIdentity';

const SESSION_KEY = 'metrics_session_id';
const CAMPAIGN_KEY = 'metrics_campaign';
let memorySession: string | undefined;

function id(prefix: string): string {
  return `${prefix}_${String(Date.now())}_${Math.random().toString(36).slice(2, 11)}`;
}

function storage(kind: 'local' | 'session'): Storage | undefined {
  if (typeof window === 'undefined') return undefined;
  try { return kind === 'session' ? window.sessionStorage : window.localStorage; } catch { return undefined; }
}

export function getSessionId(): string {
  const store = storage('session');
  if (store) {
    try {
      const existing = store.getItem(SESSION_KEY);
      if (existing) { memorySession = existing; return existing; }
      const created = id('session'); store.setItem(SESSION_KEY, created); memorySession = created; return created;
    } catch { /* use memory fallback */ }
  }
  memorySession ??= id('session');
  return memorySession;
}

export interface AttributionContext {
  visitor_id: string;
  session_id: string;
  variant_slug: string;
  utm_source: string;
  utm_medium: string;
  utm_campaign: string;
  utm_content?: string;
  landing_path: string;
  referrer: string;
}

const tagNames = ['utm_source', 'utm_medium', 'utm_campaign', 'utm_content'] as const;
const placement = /^pl_[A-Za-z0-9_-]{16,64}$/;
const tag = /^[A-Za-z0-9_.~-]{1,128}$/;
let fallback: AttributionContext | undefined;

function origin(value: unknown) {
  if (typeof value !== 'string' || !value) return '';
  try {
    const url = new URL(value);
    return ['https:', 'http:'].includes(url.protocol) ? url.origin : '';
  } catch { return ''; }
}

function route(value: unknown) {
  return typeof value === 'string' && value.length <= 512 && /^\/(?:[a-zA-Z0-9_-]+(?:\/[a-zA-Z0-9_-]+)*\/?)?$/.test(value) ? value : '';
}

/** Only first touch can receive placement credit. A later tagged link in a
 * direct session cannot relabel earlier visits, even when storage is denied. */
export function getAttributionContext(variantSlug: string | null | undefined, preferredVisitor?: unknown): AttributionContext {
  const empty: AttributionContext = { visitor_id: '', session_id: '', variant_slug: variantSlug ?? '', utm_source: '', utm_medium: '', utm_campaign: '', utm_content: '', landing_path: '', referrer: '' };
  if (typeof window === 'undefined' || !metricsAllowed()) return empty;
  const context = { ...empty, visitor_id: getVisitorId(preferredVisitor), session_id: getSessionId() };
  const store = storage('session');
  let prior: Partial<AttributionContext> | undefined;
  try {
    const stored = store?.getItem(CAMPAIGN_KEY);
    if (stored) prior = JSON.parse(stored) as Partial<AttributionContext>;
  } catch { console.warn('[attribution] unavailable session storage, using page memory'); }
  if (!prior && fallback?.session_id === context.session_id) prior = fallback;
  if (prior?.session_id && prior.session_id !== context.session_id) prior = undefined;

  const params = new URLSearchParams(window.location.search);
  const ambiguous = !prior && tagNames.some(name => params.getAll(name).length > 1);
  for (const name of tagNames) {
    const value = prior ? prior[name] : params.get(name);
    if (!ambiguous && typeof value === 'string' && (name === 'utm_content' ? placement : tag).test(value)) context[name] = value;
  }
  context.landing_path = route(prior?.landing_path ?? window.location.pathname);
  context.referrer = origin(prior ? prior.referrer : document.referrer);
  if (!prior) {
    fallback = context;
    try { store?.setItem(CAMPAIGN_KEY, JSON.stringify(context)); } catch { /* in-memory only */ }
  }
  return context;
}

/** Metrics and every checkout type must serialize the same claim. */
export function attributionFields(context?: Partial<AttributionContext>) {
  return {
    visitorId: context?.visitor_id ?? '', sessionId: context?.session_id ?? '',
    variantSlug: context?.variant_slug ?? '', landingPath: context?.landing_path ?? '',
    utmSource: context?.utm_source ?? '', utmMedium: context?.utm_medium ?? '',
    utmCampaign: context?.utm_campaign ?? '', utmContent: context?.utm_content ?? '',
  };
}
