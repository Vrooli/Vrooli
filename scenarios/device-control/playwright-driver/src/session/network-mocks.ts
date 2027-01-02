import { equals } from '@bufbuild/protobuf';
import { setTimeout as delay } from 'node:timers/promises';
import type { Page, CDPSession } from 'playwright-core';
import type { Protocol } from 'playwright-core/types/protocol';
import {
  NetworkMockOperation as Op,
  NetworkMockParamsSchema,
  type NetworkMockParams,
} from '../proto';
import type { BrowserPermissionProfile, SessionState } from '../types/session';
import { authorizeNavigationTarget } from './navigation-scope';
import { isWorkspaceTarget } from './workspace-scope';

export class NetworkRuleError extends Error {}

// The largest authored suite retains 31 POST mocks (~0.7 MiB). Bound total
// retained fixture bytes and active requests, including delayed responses.
const MAX_RULES = 64;
const MAX_BYTES = 5 * 1024 * 1024;
const MAX_PENDING = 128;

type Paused = Protocol.Fetch.requestPausedPayload;
type Rule = {
  matches: (url: string) => boolean;
  params: NetworkMockParams;
  origin?: string;
  stop: AbortController;
  pending: Set<Promise<void>>;
  bytes: number;
};

const protectedHeader =
  /^(?:host|cookie|set-cookie|origin|referer|connection|transfer-encoding|upgrade|content-length|content-encoding|location|refresh|proxy-.*|sec-.*|x-vrooli-.*)$|authorization|api[-_]?key|token|secret|password/i;

function validate(input: NetworkMockParams): NetworkMockParams {
  const { operation, urlPattern, delayMs, statusCode } = input;
  if (![Op.MOCK, Op.BLOCK, Op.MODIFY_REQUEST, Op.MODIFY_RESPONSE, Op.CLEAR].includes(operation)) {
    throw new NetworkRuleError('Choose a network operation.');
  }
  if (!urlPattern.trim() || urlPattern.length > 2048 || /\p{Cc}/u.test(urlPattern)) {
    throw new NetworkRuleError('Provide a URL pattern of up to 2,048 characters.');
  }
  if (urlPattern.startsWith('*/')) {
    throw new NetworkRuleError(
      'Use **/ to match a path across HTTP origins. A single * cannot span a slash.'
    );
  }
  const method = input.method?.toUpperCase() || undefined;
  if (method && !/^(?:GET|HEAD|POST|PUT|PATCH|DELETE|OPTIONS)$/.test(method)) {
    throw new NetworkRuleError('Provide a supported HTTP method.');
  }
  if (delayMs !== undefined && (!Number.isInteger(delayMs) || delayMs < 0 || delayMs > 60000)) {
    throw new NetworkRuleError('Network mock delay must be between 0 and 60,000 ms.');
  }
  if (
    statusCode !== undefined &&
    (!Number.isInteger(statusCode) ||
      statusCode < 200 ||
      statusCode > 599 ||
      (statusCode >= 300 && statusCode < 400))
  ) {
    throw new NetworkRuleError('Provide a final, non-redirect HTTP status.');
  }
  const headers: Record<string, string> = {};
  if (Object.keys(input.headers).length > 64) {
    throw new NetworkRuleError('Provide up to 64 network headers.');
  }
  let headerBytes = 0;
  for (const [key, value] of Object.entries(input.headers)) {
    const name = key.toLowerCase();
    headerBytes += name.length + value.length;
    if (
      headerBytes > 16384 ||
      !/^[a-z0-9!#$%&'*+.^_`|~-]+$/.test(name) ||
      Object.hasOwn(headers, name) ||
      name === '__proto__' ||
      protectedHeader.test(name) ||
      /[^\x20-\x7e]/.test(value)
    ) {
      throw new NetworkRuleError('A network header is invalid, duplicated or reserved.');
    }
    headers[name] = value;
  }
  return { ...input, method, headers };
}

// Most fixtures use a plain literal or a single suffix. The remaining
// glob forms advance through possible positions without regex backtracking.
// A single star stays in one path segment. '?' is a literal query separator.
function matcher(pattern: string): Rule['matches'] {
  if (!/[*?]/.test(pattern)) return (url: string): boolean => url.includes(pattern);
  if (pattern === '**/*') return (): boolean => true;
  if (pattern.startsWith('**/') && !/[*{}]/.test(pattern.slice(3))) {
    const suffix = pattern.slice(2);
    return (url: string): boolean => url.endsWith(suffix);
  }
  const pieces = pattern.split(/(\*+|\{[^{}]*\})/);
  if (pieces.length > 17) throw new NetworkRuleError('Simplify the URL glob.');
  const steps = pieces.filter(Boolean).map((text) => {
    if (text.startsWith('*')) return text.length === 1 ? '*' : '**';
    if (text.startsWith('{') && text.endsWith('}')) return text.slice(1, -1).split(',');
    return [text];
  });
  return (url: string): boolean => {
    let current = new Uint8Array(url.length + 1);
    current[0] = 1;
    for (const step of steps) {
      if (typeof step === 'string') {
        for (let i = 0; i < url.length; i++)
          if (current[i] && (step === '**' || url[i] !== '/')) current[i + 1] = 1;
      } else {
        const next = new Uint8Array(url.length + 1);
        for (let i = 0; i <= url.length; i++) {
          if (current[i])
            for (const text of step) if (url.startsWith(text, i)) next[i + text.length] = 1;
        }
        current = next;
      }
    }
    return current[url.length] === 1;
  };
}

type Header = Protocol.Fetch.HeaderEntry;
function headers(input: Record<string, string>): Header[] {
  return Object.entries(input).map(([name, value]) => ({ name, value }));
}

function merge(
  original: Header[],
  overrides: Record<string, string>,
  replacingBody: boolean
): Header[] {
  return original
    .filter(
      ({ name }) =>
        !Object.hasOwn(overrides, name.toLowerCase()) &&
        !(
          replacingBody &&
          /^(?:content-length|content-encoding|transfer-encoding|etag|content-md5)$/i.test(name)
        )
    )
    .concat(headers(overrides));
}

function httpOrigin(raw: string): string | undefined {
  try {
    const target = new URL(raw);
    if (
      (target.protocol === 'http:' || target.protocol === 'https:') &&
      !target.username &&
      !target.password
    )
      return target.origin;
  } catch {
    // Browser-internal and malformed addresses cannot admit a modification.
  }
  return undefined;
}

/** Use the browser's own request, including its cookie and redirect policy.
 * Route.fetch() would issue a separate request with the browser cookie jar
 * even for fetch(...,{credentials:'omit'}). Route.continue({headers}) can
 * replay request overrides on redirects. Fetch.continueRequest is per hop. */
class PageRules {
  readonly rules: Rule[] = [];
  private readonly responses = new Map<
    string,
    {
      networkId?: string;
      resolve: (response: Paused | undefined) => void;
    }
  >();

  constructor(
    private readonly page: Page,
    private readonly cdp: CDPSession,
    private readonly mainFrame: string,
    private readonly allowed: (rule: Rule, target: string) => boolean,
    private readonly onClose: () => void
  ) {}

  async start(): Promise<void> {
    this.page.once('close', this.closed);
    this.cdp.on('Fetch.requestPaused', this.paused);
    this.cdp.on('Network.loadingFailed', this.failed);
    await this.cdp.send('Network.enable', {
      maxTotalBufferSize: 0,
      maxResourceBufferSize: 0,
      maxPostDataSize: 0,
    });
    await this.cdp.send('Network.setCacheDisabled', { cacheDisabled: true });
    await this.cdp.send('Network.setBypassServiceWorker', { bypass: true });
    await this.cdp.send('Fetch.enable', {
      patterns: [{ urlPattern: '*', requestStage: 'Request' }],
    });
  }

  // A renderer abort can cancel the request without any response pause.
  private readonly failed = (event: Protocol.Network.loadingFailedPayload): void => {
    for (const pending of this.responses.values())
      if (pending.networkId === event.requestId) pending.resolve(undefined);
  };

  private readonly closed = (): void => {
    this.page.off('close', this.closed);
    this.cdp.off('Fetch.requestPaused', this.paused);
    this.cdp.off('Network.loadingFailed', this.failed);
    this.cancel();
    for (const pending of this.responses.values()) pending.resolve(undefined);
    this.responses.clear();
    this.onClose();
  };

  cancel(): void {
    for (const rule of this.rules) rule.stop.abort();
  }

  async detach(): Promise<void> {
    try {
      if (!this.page.isClosed()) await this.cdp.detach();
    } catch {
      if (!this.page.isClosed())
        throw new Error('The browser could not release network interception.');
    }
    this.closed();
  }

  private block(requestId: string): Promise<void> {
    return this.cdp.send('Fetch.failRequest', { requestId, errorReason: 'BlockedByClient' }).then(
      () => undefined,
      () => undefined
    );
  }

  private readonly paused = (event: Paused): void => {
    const { requestId, request } = event;
    if (event.responseStatusCode !== undefined || event.responseErrorReason) {
      const pending = this.responses.get(requestId);
      if (pending) pending.resolve(event);
      else void this.block(requestId);
      return;
    }
    const rule = this.rules.find(
      ({ matches, params }) =>
        (!params.method || request.method === params.method) && matches(request.url)
    );
    if (!rule) {
      void this.cdp.send('Fetch.continueRequest', { requestId }).catch(() => this.block(requestId));
      return;
    }
    if (!this.allowed(rule, request.url)) {
      void this.block(requestId);
      return;
    }
    const work = this.serve(event, rule).catch(() => this.block(requestId));
    rule.pending.add(work);
    void work.then(() => rule.pending.delete(work));
  };

  private async serve(event: Paused, rule: Rule): Promise<void> {
    const { requestId, request } = event;
    const {
      params,
      stop: { signal },
    } = rule;
    const { operation, body, delayMs, statusCode } = params;
    if (operation === Op.BLOCK) return this.block(requestId);
    if (delayMs) await delay(delayMs, undefined, { signal });
    if (signal.aborted) return this.block(requestId);
    const data = body === undefined ? undefined : Buffer.from(body).toString('base64');
    if (operation === Op.MOCK) {
      const type =
        body === undefined
          ? 'application/octet-stream'
          : /^(?:\[|\{)/.test(body.trimStart())
            ? 'application/json'
            : 'text/plain';
      await this.cdp.send('Fetch.fulfillRequest', {
        requestId,
        responseCode: statusCode ?? 200,
        body: data,
        responseHeaders: headers({
          'content-type': type,
          ...params.headers,
          'cache-control': 'no-store',
        }),
      });
      return;
    }
    if (
      !rule.origin ||
      event.frameId !== this.mainFrame ||
      httpOrigin(request.url) !== rule.origin ||
      httpOrigin(this.page.url()) !== rule.origin
    )
      return this.block(requestId);
    const changeRequest = operation === Op.MODIFY_REQUEST;
    const reply = new Promise<Paused | undefined>((resolve) =>
      this.responses.set(requestId, { networkId: event.networkId, resolve })
    );
    try {
      await this.cdp.send('Fetch.continueRequest', {
        requestId,
        interceptResponse: true,
        headers: changeRequest
          ? merge(headers(request.headers), params.headers, body !== undefined)
          : undefined,
        postData: changeRequest ? data : undefined,
      });
      const response = await reply;
      const code = response?.responseStatusCode;
      if (
        !response ||
        signal.aborted ||
        !code ||
        (code >= 300 && code < 400) ||
        response.request.url !== request.url ||
        httpOrigin(this.page.url()) !== rule.origin
      )
        return this.block(requestId);
      if (changeRequest) {
        await this.cdp.send('Fetch.continueResponse', { requestId });
        return;
      }
      const metadata = {
        requestId,
        responseCode: statusCode ?? code,
        responseHeaders: merge(
          response.responseHeaders ?? [],
          { ...params.headers, 'cache-control': 'no-store' },
          body !== undefined
        ),
      };
      if (body === undefined) await this.cdp.send('Fetch.continueResponse', metadata);
      else await this.cdp.send('Fetch.fulfillRequest', { ...metadata, body: data });
    } finally {
      this.responses.delete(requestId);
    }
  }
}

/** One owner per admitted lease. No process-wide identity map or shared routes. */
export class NetworkMocks {
  private readonly pages = new Map<Page, PageRules>();
  private closing?: Promise<void>;
  private constructor(private readonly profile: BrowserPermissionProfile | undefined) {}

  static forSession(
    session: Pick<SessionState, 'spec' | 'networkMocks' | 'externalTarget'>
  ): NetworkMocks | undefined {
    const { spec } = session;
    if (
      session.externalTarget ||
      isWorkspaceTarget(session) ||
      spec.app_target ||
      spec.permission_profile?.profile_mode === 'user_attached' ||
      spec.browser_profile?.simulation ||
      (spec.browser_backend && spec.browser_backend !== 'managed')
    )
      return;
    return (session.networkMocks ??= new NetworkMocks(spec.permission_profile));
  }

  private readonly allowed = (rule: Rule, target: string): boolean => {
    if (rule.stop.signal.aborted || !authorizeNavigationTarget(this.profile, target)) return false;
    let requests = 1;
    let bytes = rule.bytes;
    for (const page of this.pages.values()) {
      for (const active of page.rules) {
        requests += active.pending.size;
        bytes += active.pending.size * active.bytes;
      }
    }
    return requests <= MAX_PENDING && bytes <= MAX_BYTES;
  };

  async apply(
    page: Page,
    input: NetworkMockParams
  ): Promise<{
    method?: string;
    statusCode?: number;
    idempotent?: boolean;
    clearedRouteCount?: number;
  }> {
    const params = validate(input);
    const { operation, urlPattern, method, statusCode } = params;
    if (this.closing) throw new NetworkRuleError('This browser lease is closing.');
    if (operation === Op.CLEAR) return { clearedRouteCount: await this.clear(urlPattern, method) };
    const changesTraffic = operation === Op.MODIFY_REQUEST || operation === Op.MODIFY_RESPONSE;
    const origin = changesTraffic ? httpOrigin(page.url()) : undefined;
    if (changesTraffic && !origin) {
      throw new NetworkRuleError(
        'Open the intended HTTP(S) page before modifying first-party traffic.'
      );
    }
    const result = { method, statusCode };
    let routes = this.pages.get(page);
    const current = routes?.rules.find(
      ({ params: p }) =>
        p.urlPattern === urlPattern && p.method === method && p.operation === operation
    );
    if (current) {
      if (
        current.stop.signal.aborted ||
        current.origin !== origin ||
        !equals(NetworkMockParamsSchema, current.params, params)
      )
        throw new NetworkRuleError('Clear the existing network rule before changing it.');
      return { ...result, idempotent: true };
    }
    const retained = [...this.pages.values()].flatMap((routes) => routes.rules);
    const bytes =
      Buffer.byteLength(urlPattern) +
      Buffer.byteLength(params.body ?? '') +
      Object.entries(params.headers).reduce(
        (n, [name, value]) => n + name.length + value.length,
        0
      );
    if (retained.length >= MAX_RULES || retained.reduce((n, r) => n + r.bytes, bytes) > MAX_BYTES) {
      throw new NetworkRuleError('The browser network rule limit was reached. Clear unused rules.');
    }
    const rule: Rule = {
      matches: matcher(urlPattern),
      origin,
      params,
      bytes,
      stop: new AbortController(),
      pending: new Set(),
    };
    if (!routes) {
      const cdp = await page.context().newCDPSession(page);
      try {
        const { frameTree } = await cdp.send('Page.getFrameTree');
        routes = new PageRules(page, cdp, frameTree.frame.id, this.allowed, () =>
          this.pages.delete(page)
        );
        this.pages.set(page, routes);
        await routes.start();
      } catch {
        if (routes) await routes.detach();
        else await cdp.detach();
        throw new NetworkRuleError('The browser could not install the network rule.');
      }
    }
    routes.rules.unshift(rule);
    return result;
  }

  close(): Promise<void> {
    return (this.closing ??= this.clear()
      .then(() => undefined)
      .catch((error) => {
        this.closing = undefined;
        throw error;
      }));
  }

  cancel(): void {
    for (const routes of this.pages.values()) routes.cancel();
  }

  private async clear(pattern = '**/*', method?: string): Promise<number> {
    const matches = (rule: Rule): boolean =>
      (pattern === '**/*' || pattern === rule.params.urlPattern) &&
      (!method || method === rule.params.method);
    const jobs = [];
    let count = 0;
    for (const page of this.pages.values()) {
      for (const rule of page.rules.filter(matches)) {
        count++;
        rule.stop.abort();
        jobs.push(...rule.pending);
      }
    }
    // A request already sent must reach its response fence before handing
    // the browser to a new lease. Failure leaves the owner in place for retry.
    if (jobs.length) {
      const stop = new AbortController();
      const timeout = delay(5000, undefined, { signal: stop.signal }).then(() => {
        throw new Error('Network requests have not settled.');
      });
      try {
        await Promise.race([Promise.all(jobs), timeout]);
      } finally {
        stop.abort();
      }
    }
    for (const page of this.pages.values()) {
      const retained = page.rules.filter((rule) => !matches(rule));
      if (!retained.length) await page.detach();
      else page.rules.splice(0, page.rules.length, ...retained);
    }
    return count;
  }
}
