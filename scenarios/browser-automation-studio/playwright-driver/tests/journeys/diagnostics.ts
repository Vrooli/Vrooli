import type { BrowserContext, Page, Request } from '@playwright/test';

export type JourneyDiagnostic = {
  kind: 'request-failed' | 'http-error' | 'page-error' | 'console-error' | 'wait-budget';
  resource?: string;
  status?: number;
  failure?: 'aborted' | 'network' | 'unknown';
};

export type JourneyAllowance = Pick<JourneyDiagnostic, 'kind' | 'resource' | 'failure' | 'status'>;

const resourceKinds = new Set([
  'document',
  'stylesheet',
  'image',
  'media',
  'font',
  'script',
  'texttrack',
  'xhr',
  'fetch',
  'eventsource',
  'websocket',
  'manifest',
  'other',
]);

function resourceKind(request: Request): string {
  const kind = request.resourceType();
  return resourceKinds.has(kind) ? kind : 'other';
}

function failureKind(errorText: string | null): JourneyDiagnostic['failure'] {
  if (!errorText) return 'unknown';
  if (/aborted|cancelled|canceled/i.test(errorText)) return 'aborted';
  return 'network';
}

/** Stores only bounded event metadata. URLs, messages, headers and payloads never leave the callback. */
export class JourneyDiagnostics {
  private readonly events: JourneyDiagnostic[] = [];
  private readonly origins: Set<string>;

  constructor(
    readonly journeyId: string,
    firstPartyOrigins: string[],
    private readonly allowances: JourneyAllowance[] = []
  ) {
    this.origins = new Set(firstPartyOrigins.map((value) => new URL(value).origin));
  }

  observeRequestFailure(url: string, resource: string, errorText: string | null): void {
    if (!this.isFirstParty(url)) return;
    this.add({ kind: 'request-failed', resource, failure: failureKind(errorText) });
  }

  observeResponse(url: string, resource: string, status: number): void {
    if (status >= 400 && this.isFirstParty(url)) this.add({ kind: 'http-error', resource, status });
  }

  observePageError(pageUrl: string): void {
    if (!this.isFirstParty(pageUrl)) return;
    this.add({ kind: 'page-error' });
  }
  observeConsoleError(pageUrl: string): void {
    if (!this.isFirstParty(pageUrl)) return;
    this.add({ kind: 'console-error' });
  }
  observeWaitBudget(): void {
    this.add({ kind: 'wait-budget' });
  }

  snapshot(): readonly JourneyDiagnostic[] {
    return this.events.map((event) => ({ ...event }));
  }

  failures(): readonly JourneyDiagnostic[] {
    return this.events.filter((event) => !this.isAllowed(event)).map((event) => ({ ...event }));
  }

  assertClean(): void {
    const failures = this.failures();
    if (failures.length === 0) return;
    const summary = failures.map(({ kind, resource, status, failure }) =>
      [kind, resource, status === undefined ? undefined : String(status), failure]
        .filter(Boolean)
        .join(':')
    );
    throw new Error(`${this.journeyId} first-party diagnostics failed (${summary.join(', ')})`);
  }

  private isFirstParty(value: string): boolean {
    try {
      return this.origins.has(new URL(value).origin);
    } catch {
      return false;
    }
  }

  private add(event: JourneyDiagnostic): void {
    this.events.push(event);
  }

  private isAllowed(event: JourneyDiagnostic): boolean {
    return this.allowances.some(
      (allowed) =>
        allowed.kind === event.kind &&
        (allowed.resource === undefined || allowed.resource === event.resource) &&
        (allowed.failure === undefined || allowed.failure === event.failure) &&
        (allowed.status === undefined || allowed.status === event.status)
    );
  }
}

/** Attach first-party request and runtime error collection to each journey page. */
export function monitorJourneyPage(page: Page, diagnostics: JourneyDiagnostics): void {
  page.on('requestfailed', (request) =>
    diagnostics.observeRequestFailure(
      request.url(),
      resourceKind(request),
      request.failure()?.errorText ?? null
    )
  );
  page.on('response', (response) =>
    diagnostics.observeResponse(response.url(), resourceKind(response.request()), response.status())
  );
  page.on('pageerror', () => diagnostics.observePageError(page.url()));
  page.on('console', (message) => {
    if (message.type() === 'error') diagnostics.observeConsoleError(page.url());
  });
}

export function monitorJourneyContext(
  context: BrowserContext,
  diagnostics: JourneyDiagnostics
): void {
  context.on('page', (page) => monitorJourneyPage(page, diagnostics));
  for (const page of context.pages()) monitorJourneyPage(page, diagnostics);
}

export type WaitOptions = {
  budgetMs: number;
  intervalMs?: number;
  now?: () => number;
  pause?: (ms: number) => Promise<void>;
  onTimeout?: () => void;
};

/** Poll for useful state against a monotonic deadline; timeout errors never serialize observed values. */
export async function waitForUsefulState<T>(
  read: () => Promise<T>,
  ready: (value: T) => boolean,
  label: string,
  options: WaitOptions
): Promise<T> {
  const now: () => number =
    options.now ?? ((): number => Number(process.hrtime.bigint()) / 1_000_000);
  const pause: (ms: number) => Promise<void> =
    options.pause ?? ((ms: number): Promise<void> =>
      new Promise<void>((resolve) => setTimeout(resolve, ms)));
  const started = now();
  while (now() - started < options.budgetMs) {
    const value = await read();
    if (now() - started > options.budgetMs) break;
    if (ready(value)) return value;
    await pause(
      Math.min(options.intervalMs ?? 100, Math.max(0, options.budgetMs - (now() - started)))
    );
  }
  options.onTimeout?.();
  throw new Error(`Timed out waiting for ${label} within ${options.budgetMs} ms`);
}
