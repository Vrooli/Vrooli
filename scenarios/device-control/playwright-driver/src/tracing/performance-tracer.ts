/**
 * CDP performance capture runs in one dedicated Chromium process. Project
 * trace events and page-observed metrics before writing any artifact. The
 * Performance Health owner joins opaque React symbols to local declarations.
 */
import { projectTraceEvents, projectWebVitals } from './trace-projection';
import type { CDPSession, Page } from 'playwright-core';
import { mkdir, writeFile } from 'node:fs/promises';
import path from 'node:path';
import { logger, scopedLog, LogContext } from '../utils';
import { createCDPSession, detachCDPSession } from '../session/cdp-session';
import { WEB_VITALS_GLOBAL, WEB_VITALS_INIT_SCRIPT } from './web-vitals-script';
import {
  BROWSER_PROCESS_TREE_FILE,
  BrowserProcessTreeCapture,
} from './browser-process-tree-capture';

/** Canonical artifact filenames the Go side reads back. */
export const PERF_TRACE_FILE = 'performance.json';
export const PERF_WEB_VITALS_FILE = 'performance.web-vitals.json';

/**
 * The DevTools-timeline categories to record. This is the canonical set:
 * - devtools.timeline(+disabled-by-default*) : the flame chart / timeline.
 * - disabled-by-default-v8.cpu_profiler      : the CPU sampling profile.
 * - blink.user_timing                        : performance.mark/measure,
 *                                              including the ⚛ React marks
 *                                              (opaque Tier 1 references).
 * - loading / v8.execute                     : navigation + script timing.
 */
export const PERF_TRACE_CATEGORIES = [
  'devtools.timeline',
  'disabled-by-default-devtools.timeline',
  'disabled-by-default-devtools.timeline.frame',
  'disabled-by-default-v8.cpu_profiler',
  'blink.user_timing',
  'loading',
  'v8.execute',
];

/**
 * Minimal CDP command surface the tracer needs. Declaring it lets the unit
 * test drive the tracer with a fake CDP session (no real browser), and
 * documents exactly which CDP calls are made.
 */
export interface TracingCDP {
  send(method: 'Tracing.start', params: Record<string, unknown>): Promise<unknown>;
  send(method: 'Tracing.end'): Promise<unknown>;
  send(
    method: 'IO.read',
    params: { handle: string; size?: number }
  ): Promise<{ data: string; eof: boolean; base64Encoded?: boolean }>;
  send(method: 'IO.close', params: { handle: string }): Promise<unknown>;
  send(method: string, params?: Record<string, unknown>): Promise<unknown>;
  on(event: 'Tracing.tracingComplete', cb: (payload: { stream?: string }) => void): void;
  off?(event: 'Tracing.tracingComplete', cb: (payload: { stream?: string }) => void): void;
}

/** A page surface the tracer can read the web-vitals global back from. */
export interface VitalsPage {
  evaluate<T>(fn: (key: string) => T, arg: string): Promise<T>;
}

/**
 * Inject the web-vitals observer into a browser context so it runs in every
 * document before the page's own scripts. Best-effort: a failure here means
 * the trace still captures Tier 0 timeline data, just without the
 * observer-derived web-vitals summary.
 *
 * @param context anything with addInitScript (BrowserContext or Page)
 */
export async function injectWebVitalsObserver(context: {
  addInitScript(script: { content: string }): Promise<unknown>;
}): Promise<void> {
  try {
    await context.addInitScript({ content: WEB_VITALS_INIT_SCRIPT });
  } catch {
    logger.warn(scopedLog(LogContext.TELEMETRY, 'web-vitals observer injection failed'), {
      reason: 'capture unavailable',
      hint: 'CDP trace will still capture Tier 0 timeline data without web-vitals summary',
    });
  }
}

/**
 * PerformanceTracer owns the CDP tracing lifecycle for one session.
 *
 * Usage:
 *   const tracer = new PerformanceTracer(perfDir);
 *   await tracer.start(page);   // at session start, before navigation
 *   // ... session runs instructions ...
 *   await tracer.stop(page);    // at session close, before context teardown
 */
export class PerformanceTracer {
  private readonly outDir: string;
  private cdp?: CDPSession;
  private started = false;
  private stopped = false;
  private processTreeCapture?: BrowserProcessTreeCapture;

  /** Test seam: override CDP creation (defaults to a real per-page session). */
  constructor(
    outDir: string,
    private readonly cdpFactory: (page: Page) => Promise<CDPSession> = createCDPSession
  ) {
    this.outDir = outDir;
  }

  /** True once tracing has been started and not yet stopped. */
  isActive(): boolean {
    return this.started && !this.stopped;
  }

  /**
   * Start CDP tracing for the page. Best-effort: a failure leaves the tracer
   * inert (isActive() === false) and is logged, never thrown.
   */
  async start(
    page: Page,
    processBinding?: Parameters<typeof BrowserProcessTreeCapture.start>[0]
  ): Promise<void> {
    if (this.started) {
      return;
    }
    try {
      this.cdp = await this.cdpFactory(page);
      await (this.cdp as unknown as TracingCDP).send('Tracing.start', {
        traceConfig: {
          includedCategories: PERF_TRACE_CATEGORIES,
          recordMode: 'recordAsMuchAsPossible',
        },
        transferMode: 'ReturnAsStream',
        streamFormat: 'json',
      });
      this.started = true;
      // Start the process window only after CDP confirms tracing is active.
      // This keeps the sampler's measured window inside the owned capture.
      if (processBinding) {
        this.processTreeCapture = BrowserProcessTreeCapture.start(processBinding);
      }
      logger.debug(scopedLog(LogContext.TELEMETRY, 'performance tracing started'), {
        categories: PERF_TRACE_CATEGORIES.length,
        outDir: this.outDir,
      });
    } catch {
      if (this.cdp) await detachCDPSession(this.cdp);
      this.started = false;
      this.cdp = undefined;
      logger.warn(scopedLog(LogContext.TELEMETRY, 'performance tracing start failed'), {
        reason: 'capture unavailable',
        hint: 'session continues without a performance trace (Tier 0 absent)',
      });
    }
  }

  /**
   * Stop tracing, stream the trace to performance.json, and read the
   * web-vitals global into performance.web-vitals.json. Best-effort and
   * idempotent: safe to call when start() failed or was never called.
   */
  async stop(page: VitalsPage): Promise<void> {
    if (this.stopped) {
      return;
    }
    this.stopped = true;

    if (this.processTreeCapture) {
      try {
        await mkdir(this.outDir, { recursive: true });
        await writeFile(
          path.join(this.outDir, BROWSER_PROCESS_TREE_FILE),
          JSON.stringify(this.processTreeCapture.finish(), null, 2),
          'utf8'
        );
      } catch {
        logger.warn(scopedLog(LogContext.TELEMETRY, 'process-tree measurement write failed'), {
          reason: 'capture unavailable',
        });
      }
    }

    // Read the web-vitals global first — it must be read while the page is
    // still alive (before context teardown).
    await this.writeWebVitals(page);

    if (!this.started || !this.cdp) {
      return;
    }
    const cdp = this.cdp as unknown as TracingCDP;
    try {
      const traceJSON = await collectTrace(cdp);
      await mkdir(this.outDir, { recursive: true });
      await writeFile(path.join(this.outDir, PERF_TRACE_FILE), traceJSON, 'utf8');
      logger.info(scopedLog(LogContext.TELEMETRY, 'performance trace written'), {
        bytes: traceJSON.length,
        file: PERF_TRACE_FILE,
      });
    } catch {
      logger.warn(scopedLog(LogContext.TELEMETRY, 'performance trace stop failed'), {
        reason: 'capture unavailable',
      });
    } finally {
      if (this.cdp) {
        await detachCDPSession(this.cdp);
        this.cdp = undefined;
      }
    }
  }

  private async writeWebVitals(page: VitalsPage): Promise<void> {
    try {
      const vitals = await page.evaluate(
        (key: string) => (window as unknown as Record<string, unknown>)[key] ?? null,
        WEB_VITALS_GLOBAL
      );
      if (vitals == null) {
        // No observable metrics — a valid Tier 0 result; skip the file.
        return;
      }
      await mkdir(this.outDir, { recursive: true });
      await writeFile(
        path.join(this.outDir, PERF_WEB_VITALS_FILE),
        JSON.stringify(projectWebVitals(vitals)),
        'utf8'
      );
    } catch {
      logger.warn(scopedLog(LogContext.TELEMETRY, 'web-vitals read failed'), {
        reason: 'capture unavailable',
      });
    }
  }
}

// The stream may contain credentials, page labels and script URLs. Bound
// the private transport and never return, log or persist its raw bytes.
export async function collectTrace(cdp: TracingCDP): Promise<string> {
  const streamHandle = await new Promise<string | undefined>((resolve, reject) => {
    const release = (): void => {
      clearTimeout(timer);
      cdp.off?.('Tracing.tracingComplete', onComplete);
    };
    const onComplete = (payload: { stream?: string }): void => {
      release();
      resolve(payload?.stream);
    };
    const timer = setTimeout(() => {
      release();
      reject(new Error('Trace completion timed out'));
    }, 10_000);
    cdp.on('Tracing.tracingComplete', onComplete);
    cdp.send('Tracing.end').catch(() => {
      release();
      reject(new Error('Trace completion failed'));
    });
  });
  if (!streamHandle) throw new Error('Trace stream unavailable');
  const parts: Buffer[] = [];
  try {
    let bytes = 0;
    for (;;) {
      const chunk = await cdp.send('IO.read', { handle: streamHandle, size: 1024 * 1024 });
      const part = Buffer.from(chunk.data || '', chunk.base64Encoded ? 'base64' : 'utf8');
      bytes += part.byteLength;
      if (bytes > 64 * 1024 * 1024 || (!part.length && !chunk.eof))
        throw new Error('Invalid or oversized trace stream');
      if (part.length) parts.push(part);
      if (chunk.eof) break;
    }
  } finally {
    await cdp.send('IO.close', { handle: streamHandle }).catch(() => undefined);
  }
  let parsed: { traceEvents?: unknown[] };
  try {
    parsed = JSON.parse(Buffer.concat(parts).toString('utf8')) as typeof parsed;
  } catch {
    throw new Error('Invalid trace stream');
  }
  if (!Array.isArray(parsed?.traceEvents)) throw new Error('Missing trace events');
  return JSON.stringify({
    traceEvents: projectTraceEvents(parsed.traceEvents, PERF_TRACE_CATEGORIES, 'performance'),
    metadata: { source: 'device-control', contract: 'device-control.performance.trace.v1' },
  });
}
