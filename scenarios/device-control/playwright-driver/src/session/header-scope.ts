import type { BrowserContext, Frame, Page } from 'playwright-core';
import type { BrowserProfile } from '../types/browser-profile';
import { installRoutedWebSocketMarker } from './routed-websocket';

export interface HeaderScope {
  readonly origins: Set<string>;
  readonly headers: Map<string, string>;
  readonly lease?: string;
  readonly renderer?: string;
}

const forbidden =
  /^(host|content-length|cookie|origin|referer|connection|transfer-encoding|upgrade|proxy-.*|sec-.*)$/i;
const modeName = 'x-vrooli-test-mode';
const leaseName = 'x-vrooli-test-lease-id';

export function browserHeaderScope(
  profile?: BrowserProfile,
  renderer?: string
): HeaderScope | undefined {
  const headers = new Map<string, string>();
  for (const [key, value] of Object.entries(profile?.extra_headers ?? {})) {
    const name = key.toLowerCase();
    if (
      !/^[a-z0-9!#$%&'*+.^_`|~-]+$/.test(name) ||
      forbidden.test(name) ||
      headers.has(name) ||
      typeof value !== 'string' ||
      /[^\x20-\x7e]/.test(value)
    ) {
      throw new Error('Invalid custom browser header');
    }
    headers.set(name, value);
  }
  if (!headers.size) return;
  const origins = new Set<string>();
  for (const raw of profile?.header_origins ?? []) {
    const parsed = URL.canParse(raw) ? new URL(raw) : undefined;
    if (
      !parsed ||
      !['http:', 'https:'].includes(parsed.protocol) ||
      (raw !== parsed.origin && raw !== parsed.origin + '/') ||
      parsed.hostname.includes('*') ||
      parsed.port === '0'
    ) {
      throw new Error('Browser header origins must be exact HTTP(S) origins');
    }
    origins.add(parsed.origin);
  }
  if (!origins.size) throw new Error('Custom browser headers require explicit header_origins');
  const lease = headers.get(leaseName);
  if (lease !== undefined || headers.has(modeName)) {
    if (
      !lease ||
      !/^[A-Za-z0-9][A-Za-z0-9_.:-]{0,191}$/.test(lease) ||
      headers.get(modeName) !== '1'
    ) {
      throw new Error('Invalid browser test routing constraint');
    }
    for (const origin of origins) {
      if (!['localhost', '127.0.0.1', '[::1]'].includes(new URL(origin).hostname)) {
        throw new Error('Test routing requires a local application origin');
      }
    }
  }
  return { origins, headers, lease, renderer };
}

function inScope(scope: HeaderScope, raw: string): boolean {
  if (!URL.canParse(raw)) return false;
  const url = new URL(raw);
  return (url.protocol === 'http:' || url.protocol === 'https:') && scope.origins.has(url.origin);
}

function trustedFrame(scope: HeaderScope, frame: Frame, document: boolean): boolean {
  // A first navigation on a fresh page has no committed origin.
  if (document && !frame.parentFrame() && frame.url() === 'about:blank') return true;
  for (let current: Frame | null = frame; current; current = current.parentFrame()) {
    if (!inScope(scope, current.url()) && current.url() !== scope.renderer) return false;
  }
  return true;
}

interface HeaderFrame {
  id: string;
  url: string;
  parentId?: string;
}

function trustedInitiator(
  scope: HeaderScope,
  frames: Map<string, HeaderFrame>,
  frameID: string,
  initial: boolean
): boolean {
  let frame = frames.get(frameID);
  if (initial && frame && !frame.parentId && frame.url === 'about:blank') return true;
  while (frame) {
    if (!inScope(scope, frame.url) && frame.url !== scope.renderer) return false;
    if (!frame.parentId) return true;
    frame = frames.get(frame.parentId);
  }
  return false;
}

// Fetch.continueRequest applies to this hop alone. Playwright's higher-level
// route.continue({headers}) replays overrides across redirects, so never place
// a private header on the context or a Playwright Route.
async function attach(scope: HeaderScope, page: Page, context: BrowserContext): Promise<void> {
  const cdp = await context.newCDPSession(page);
  // A paused document cannot answer renderer queries. Subscribe before the first
  // request and keep a browser-owned view of the committed frame tree.
  const frames = new Map<string, HeaderFrame>();
  cdp.on('Page.frameNavigated', ({ frame }) => {
    frames.set(frame.id, frame);
  });
  cdp.on('Page.frameDetached', ({ frameId }) => {
    frames.delete(frameId);
  });
  await cdp.send('Page.enable');
  const { frameTree } = await cdp.send('Page.getFrameTree');
  frames.set(frameTree.frame.id, frameTree.frame);
  cdp.on('Fetch.requestPaused', (event) => {
    void (async () => {
      const { requestId, request } = event;
      const allowed = inScope(scope, request.url);
      const headers = Object.entries(request.headers)
        .filter(([name]) => !scope.headers.has(name.toLowerCase()))
        .map(([name, value]) => ({ name, value: String(value) }));
      if (allowed) {
        if (!trustedInitiator(scope, frames, event.frameId, event.resourceType === 'Document')) {
          await cdp.send('Fetch.failRequest', { requestId, errorReason: 'BlockedByClient' });
          return;
        }
        for (const [name, value] of scope.headers) headers.push({ name, value });
      }
      const changed = allowed || headers.length !== Object.keys(request.headers).length;
      await cdp.send('Fetch.continueRequest', changed ? { requestId, headers } : { requestId });
    })().catch(() =>
      cdp
        .send('Fetch.failRequest', { requestId: event.requestId, errorReason: 'BlockedByClient' })
        .catch(() => undefined)
    );
  });
  await cdp.send('Network.setBypassServiceWorker', { bypass: true });
  await cdp.send('Fetch.enable', { patterns: [{ urlPattern: '*', requestStage: 'Request' }] });
}

const interceptors = new WeakMap<Page, Promise<void>>();

export async function ensureScopedHeadersForPage(page: Page): Promise<void> {
  await interceptors.get(page);
}

export async function installScopedHeaders(
  context: BrowserContext,
  scope?: HeaderScope,
  boundPage?: Page
): Promise<void> {
  if (!scope) return;
  const target = boundPage ?? context;
  if (scope.lease) {
    await target.addInitScript(installRoutedWebSocketMarker, {
      origins: [...scope.origins],
      lease: scope.lease,
      renderer: scope.renderer,
    });
  }
  if (boundPage) {
    await attach(scope, boundPage, context);
    return;
  }
  const readyPages = new WeakSet<Page>();
  const ready = (page: Page): Promise<void> => {
    const existing = interceptors.get(page);
    if (existing) return existing;
    const installing = attach(scope, page, context).then(() => {
      readyPages.add(page);
    });
    interceptors.set(page, installing);
    return installing;
  };
  context.on('page', (page) => {
    void ready(page).catch(() => undefined);
  });
  for (const page of context.pages()) await ready(page);
  // Prevent a request to a protected application before interception is live
  // or from a foreign frame with an independent Chromium network target.
  await context.route('**/*', async (route, request) => {
    if (inScope(scope, request.url())) {
      try {
        const frame = request.frame();
        if (!trustedFrame(scope, frame, request.isNavigationRequest()))
          return route.abort('blockedbyclient');
        if (!readyPages.has(frame.page())) return route.abort('blockedbyclient');
      } catch {
        return route.abort('blockedbyclient');
      }
    }
    return route.fallback();
  });
}
