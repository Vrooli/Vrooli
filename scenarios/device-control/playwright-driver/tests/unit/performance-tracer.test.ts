/**
 * Performance Tracer unit tests (no real browser).
 *
 * Drives PerformanceTracer with a fake CDP session and a fake page so the
 * full start → collect-stream → write-files lifecycle is exercised
 * deterministically. A real-browser Tier 0 + ⚛ pass-through proof lives in
 * tests/integration/performance-capture.test.ts.
 */

import { mkdtemp, readFile, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { EventEmitter } from 'node:events';
import {
  PerformanceTracer,
  collectTrace,
  PERF_TRACE_FILE,
  PERF_WEB_VITALS_FILE,
  BROWSER_PROCESS_TREE_FILE,
  PERF_TRACE_CATEGORIES,
  WEB_VITALS_GLOBAL,
  type TracingCDP,
} from '../../src/tracing';
import type { CDPSession, Page } from 'playwright-core';

interface TraceEvent {
  cat?: string;
  name?: string;
  ph?: string;
  ts?: number;
  dur?: number;
}
interface TraceDoc {
  traceEvents: TraceEvent[];
  metadata?: Record<string, unknown>;
}
interface IOReadResult {
  data: string;
  eof: boolean;
  base64Encoded?: boolean;
}

/** A fake CDP session that records sends and replays a streamed trace. */
class FakeCDP extends EventEmitter {
  public sends: Array<{ method: string; params?: Record<string, unknown> }> = [];
  private readonly streamChunks: string[];
  private readCount = 0;
  public detached = false;

  constructor(traceDocument: object, chunkCount = 2) {
    super();
    const json = JSON.stringify(traceDocument);
    const size = Math.max(1, Math.ceil(json.length / chunkCount));
    const chunks: string[] = [];
    for (let i = 0; i < json.length; i += size) {
      chunks.push(json.slice(i, i + size));
    }
    this.streamChunks = chunks.length > 0 ? chunks : [json];
  }

  send(method: string, params?: Record<string, unknown>): Promise<unknown> {
    this.sends.push({ method, params });
    if (method === 'Tracing.end') {
      setImmediate(() => this.emit('Tracing.tracingComplete', { stream: 'handle-1' }));
      return Promise.resolve(undefined);
    }
    if (method === 'IO.read') {
      const data = this.streamChunks[this.readCount] ?? '';
      const eof = this.readCount >= this.streamChunks.length - 1;
      this.readCount += 1;
      const result: IOReadResult = { data, eof };
      return Promise.resolve(result);
    }
    return Promise.resolve(undefined);
  }

  detach(): Promise<void> {
    this.detached = true;
    return Promise.resolve();
  }
}

/** Build a fake CDP typed as a real CDPSession for the tracer's factory. */
function asCDP(fake: FakeCDP): CDPSession {
  return fake as unknown as CDPSession;
}

/** A fake page returning a fixed web-vitals global from evaluate(). */
function fakePage(vitals: unknown): Page {
  const page = {
    evaluate: (): Promise<unknown> => Promise.resolve(vitals),
  };
  return page as unknown as Page;
}

describe('PerformanceTracer', () => {
  let dir: string;

  beforeEach(async () => {
    dir = await mkdtemp(path.join(tmpdir(), 'perf-tracer-'));
  });

  afterEach(async () => {
    await rm(dir, { recursive: true, force: true });
  });

  it('projects only safe timings even when the page and CDP metadata carry credentials', async () => {
    const secret = 'PrivateTokenExample';
    const base = { cat: 'devtools.timeline', ph: 'X', ts: 3, dur: 9, pid: 73695, tid: 98451 };
    const data = {
      type: 'scroll',
      url: 'https://owner:PrivateTokenExample@invalid/',
      authorization: secret,
    };
    const mark = {
      ...base,
      cat: 'blink.user_timing',
      name: '⚛ ' + secret + ' [mount]',
      id2: { local: secret },
    };
    const cdp = new FakeCDP({
      metadata: { command_line: secret },
      traceEvents: [
        { ...base, name: 'EventDispatch', args: { data }, cookie: secret },
        { ...base, name: 'ResourceSendRequest', args: { data } },
        { ...base, name: secret, cat: 'blink.user_timing' },
        { ...mark, ph: 'b' },
        { ...mark, ph: 'e', ts: 18 },
      ],
    });
    const tracer = new PerformanceTracer(dir, () => Promise.resolve(asCDP(cdp)));
    await tracer.start({} as Page);
    await tracer.stop(
      fakePage({
        navigation: { type: secret, loadEventEnd: 12 },
        cls: { entries: 1, value: 0 },
        longTasks: [{ duration: 37, name: secret }],
        paint: [{ name: secret }],
        extra: secret,
      })
    );
    const trace = await readFile(path.join(dir, PERF_TRACE_FILE), 'utf8');
    const vitals = await readFile(path.join(dir, PERF_WEB_VITALS_FILE), 'utf8');
    expect(trace + vitals).not.toMatch(
      /PrivateTokenExample|73695|98451|authorization|cookie|https:/
    );
    const events = JSON.parse(trace).traceEvents;
    expect(events[0].args).toEqual({ data: { type: 'scroll' } });
    expect(events[1].args).toBeUndefined();
    expect(events[2].name).toBe('OtherEvent');
    expect(events[3].name).toMatch(/^⚛ component-[0-9a-f]{32}$/);
    expect(events[3].id2).toEqual(events[4].id2);
    expect(JSON.parse(vitals)).toEqual({
      navigation: { loadEventEnd: 12 },
      cls: { entries: 1, value: 0 },
      longTasks: [{ duration: 37 }],
      paint: [],
    });
  });

  it('starts CDP tracing with the canonical category set', async () => {
    const cdp = new FakeCDP({ traceEvents: [] });
    const tracer = new PerformanceTracer(dir, () => Promise.resolve(asCDP(cdp)));
    await tracer.start({} as Page);

    expect(tracer.isActive()).toBe(true);
    const startCall = cdp.sends.find((s) => s.method === 'Tracing.start');
    expect(startCall).toBeDefined();
    const cfg = startCall?.params?.traceConfig as { includedCategories: string[] };
    expect(cfg.includedCategories).toEqual(PERF_TRACE_CATEGORIES);
    expect(cfg.includedCategories).toContain('blink.user_timing'); // Tier 1 ⚛ marks
    expect(cfg.includedCategories).toContain('disabled-by-default-v8.cpu_profiler');
  });

  it('writes a DevTools-loadable trace and web-vitals on stop', async () => {
    const traceDoc: TraceDoc = {
      traceEvents: [
        { cat: 'devtools.timeline', name: 'RunTask', ph: 'X', ts: 1, dur: 5 },
        { cat: 'disabled-by-default-v8.cpu_profiler', name: 'Profile', ph: 'P', ts: 2 },
      ],
      metadata: { source: 'test' },
    };
    const cdp = new FakeCDP(traceDoc, 3);
    const tracer = new PerformanceTracer(dir, () => Promise.resolve(asCDP(cdp)));
    await tracer.start({} as Page);

    const vitals = { lcp: { value: 123 }, fcp: 50, longTasks: [], cls: { value: 0 } };
    await tracer.stop(fakePage(vitals));

    const traceRaw = await readFile(path.join(dir, PERF_TRACE_FILE), 'utf8');
    const parsed = JSON.parse(traceRaw) as TraceDoc;
    expect(Array.isArray(parsed.traceEvents)).toBe(true);
    expect(parsed.traceEvents).toHaveLength(2);
    expect(parsed.traceEvents[0].name).toBe('RunTask');

    const vitalsRaw = await readFile(path.join(dir, PERF_WEB_VITALS_FILE), 'utf8');
    const vitalsParsed = JSON.parse(vitalsRaw) as { lcp: { value: number } };
    expect(vitalsParsed.lcp.value).toBe(123);

    expect(cdp.detached).toBe(true);
    expect(cdp.sends.some((s) => s.method === 'IO.close')).toBe(true);
  });

  it('binds the process tree to the performance capture, browser session and lease', async () => {
    const files = new Map<string, string>();
    const dirs = new Map<string, string[]>();
    const setProcess = (pid: number, ppid: number, start: number, cpu: number, rss: number) => {
      const fields = Array.from({ length: 19 }, () => '0');
      fields[0] = String(ppid);
      fields[10] = String(cpu);
      fields[18] = String(start);
      files.set(`/proc/${pid}/stat`, `${pid} (bas driver) S ${fields.join(' ')}\n`);
      files.set(`/proc/${pid}/status`, `VmRSS:\t${rss} kB\n`);
      dirs.set(`/proc/${pid}/task`, [String(pid)]);
      dirs.set(`/proc/${pid}/task/${pid}`, []);
      files.set(`/proc/${pid}/task/${pid}/children`, '');
    };
    setProcess(10, 1, 100, 10, 100);
    files.set('/proc/sys/kernel/random/boot_id', 'fixture-boot-id\n');
    const proc = {
      readFile: (file: string) => {
        const value = files.get(file);
        if (value === undefined) throw new Error(`missing ${file}`);
        return value;
      },
      readDir: (directory: string) => {
        const value = dirs.get(directory);
        if (value === undefined) throw new Error(`missing ${directory}`);
        return value;
      },
    };
    const cdp = new FakeCDP({ traceEvents: [] });
    const tracer = new PerformanceTracer(dir, () => Promise.resolve(asCDP(cdp)));
    await tracer.start({} as Page, {
      captureId: 'execution-capture-1',
      sessionId: 'session-1',
      leaseId: 'lease-1',
      rootPid: 10,
      isExclusive: () => true,
      proc,
      platform: 'linux',
    });
    await new Promise((resolve) => setTimeout(resolve, 550));
    await tracer.stop(fakePage(null));

    const raw = await readFile(path.join(dir, BROWSER_PROCESS_TREE_FILE), 'utf8');
    const sample = JSON.parse(raw) as {
      status: string;
      contract: string;
      platform: string;
      cpu_clock_ticks_per_second: null;
      cpu_clock_source: string;
      process_lifetime_accounting: string;
      process_lifetime_coverage_complete: boolean;
      cpu_time_ms: number | null;
      peak_rss_bytes: number | null;
      reason: string;
      capture_id: string;
      session_id: string;
      lease_id_sha256: string;
      host_boot_id: string;
      root_start_ticks: string;
      scope: string;
    };
    expect(sample.status).toBe('unknown');
    expect(sample.contract).toBe('bas.browser-process-tree.v2');
    expect(sample.platform).toBe('linux');
    expect(sample.cpu_clock_ticks_per_second).toBeNull();
    expect(sample.cpu_clock_source).toBe('unavailable-from-current-owner');
    expect(sample.process_lifetime_accounting).toBe('sampled-snapshot-only');
    expect(sample.process_lifetime_coverage_complete).toBe(false);
    expect(sample.cpu_time_ms).toBeNull();
    expect(sample.peak_rss_bytes).toBeNull();
    expect(sample.reason).toContain('short-lived process lifetimes');
    expect(sample.capture_id).toBe('execution-capture-1');
    expect(sample.session_id).toBe('session-1');
    expect(sample.lease_id_sha256).toMatch(/^[a-f0-9]{64}$/);
    expect(sample.host_boot_id).toBe('fixture-boot-id');
    expect(sample.root_start_ticks).toBe('100');
    expect(sample.scope).toBe('bas-driver-plus-exclusive-broker-owned-browser-process-tree');
  });

  it('omits the web-vitals file when the page emitted no metrics', async () => {
    const cdp = new FakeCDP({ traceEvents: [] });
    const tracer = new PerformanceTracer(dir, () => Promise.resolve(asCDP(cdp)));
    await tracer.start({} as Page);
    await tracer.stop(fakePage(null));

    await expect(readFile(path.join(dir, PERF_WEB_VITALS_FILE), 'utf8')).rejects.toBeDefined();
    await expect(readFile(path.join(dir, PERF_TRACE_FILE), 'utf8')).resolves.toBeDefined();
  });

  it('is inert when CDP start fails (no throw, no files, session unaffected)', async () => {
    const tracer = new PerformanceTracer(dir, () => Promise.reject(new Error('cdp unavailable')));
    await tracer.start({} as Page);
    expect(tracer.isActive()).toBe(false);
    await tracer.stop(fakePage(null));
    await expect(readFile(path.join(dir, PERF_TRACE_FILE), 'utf8')).rejects.toBeDefined();
  });

  it('stop is idempotent', async () => {
    const cdp = new FakeCDP({ traceEvents: [] });
    const tracer = new PerformanceTracer(dir, () => Promise.resolve(asCDP(cdp)));
    await tracer.start({} as Page);
    await tracer.stop(fakePage(null));
    const endCount = cdp.sends.filter((s) => s.method === 'Tracing.end').length;
    await tracer.stop(fakePage(null));
    expect(cdp.sends.filter((s) => s.method === 'Tracing.end').length).toBe(endCount);
  });
});

describe('collectTrace', () => {
  it('concatenates streamed IO chunks into one document', async () => {
    const doc: TraceDoc = {
      traceEvents: [
        { name: 'Paint', cat: 'devtools.timeline', ph: 'X', ts: 1 },
        { name: 'Layout', cat: 'devtools.timeline', ph: 'X', ts: 3 },
      ],
    };
    const cdp = new FakeCDP(doc, 4);
    const out = await collectTrace(cdp as unknown as TracingCDP);
    expect((JSON.parse(out) as TraceDoc).traceEvents).toEqual(doc.traceEvents);
  });

  it('refuses an absent stream instead of producing an empty success', async () => {
    const cdp = new (class extends EventEmitter {
      send(method: string): Promise<unknown> {
        if (method === 'Tracing.end') {
          setImmediate(() => this.emit('Tracing.tracingComplete', {}));
        }
        return Promise.resolve(undefined);
      }
    })();
    await expect(collectTrace(cdp as unknown as TracingCDP)).rejects.toThrow(
      'Trace stream unavailable'
    );
  });

  it('decodes base64-encoded chunks', async () => {
    const payload = JSON.stringify({
      traceEvents: [{ name: 'Paint', cat: 'devtools.timeline', ph: 'X', ts: 2 }],
    });
    const cdp = new (class extends EventEmitter {
      send(method: string): Promise<unknown> {
        if (method === 'Tracing.end') {
          setImmediate(() => this.emit('Tracing.tracingComplete', { stream: 'h' }));
          return Promise.resolve(undefined);
        }
        if (method === 'IO.read') {
          const result: IOReadResult = {
            data: Buffer.from(payload, 'utf8').toString('base64'),
            eof: true,
            base64Encoded: true,
          };
          return Promise.resolve(result);
        }
        return Promise.resolve(undefined);
      }
    })();
    const out = await collectTrace(cdp as unknown as TracingCDP);
    const parsed = JSON.parse(out) as TraceDoc;
    expect(parsed.traceEvents[0].name).toBe('Paint');
  });
});

describe('web-vitals init script', () => {
  it('references the global the tracer reads back', () => {
    expect(WEB_VITALS_GLOBAL).toBe('__vrooliWebVitals');
  });
});
