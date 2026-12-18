/**
 * Unit Tests for Observability Collector
 *
 * Tests the collector that aggregates data from all subsystems.
 */

import {
  ObservabilityCollector,
  createObservabilityCollector,
} from '../../../src/observability/collector';
import type {
  ObservabilityDependencies,
  SessionSummary,
  BrowserStatusSummary,
  CleanupStatus,
} from '../../../src/observability/types';
import { loadConfig } from '../../../src/config';
import { ObservabilityCache, getObservabilityCache, resetObservabilityCache } from '../../../src/observability/cache';
import { handleObservability, aggregateRecordingStats } from '../../../src/observability/route';
import type { IncomingMessage, ServerResponse } from 'http';


// Mock logger
jest.mock('../../../src/utils', () => ({
  logger: {
    info: jest.fn(),
    warn: jest.fn(),
    error: jest.fn(),
    debug: jest.fn(),
  },
  scopedLog: jest.fn((context: string, event: string) => `${context}: ${event}`),
  LogContext: {
    HEALTH: 'health',
  },
}));

jest.mock('../../../src/middleware', () => ({
  sendJson: (res: { statusCode: number; setHeader: (name: string, value: string) => void; end: (body: string) => void }, status: number, data: unknown) => {
    res.statusCode = status;
    res.setHeader('Content-Type', 'application/json');
    res.end(JSON.stringify(data));
  },
}));

jest.mock('../../../src/observability/index', () => ({
  getObservabilityCache: jest.requireActual<typeof import('../../../src/observability/cache')>('../../../src/observability/cache').getObservabilityCache,
  createObservabilityCollector: jest.fn(),
}));

// Helper to create mock dependencies
function createMockDeps(overrides: Partial<{
  sessionSummary: Partial<SessionSummary>;
  browserStatus: Partial<BrowserStatusSummary>;
  cleanupStatus: Partial<CleanupStatus>;
}> = {}): ObservabilityDependencies {
  return {
    getSessionSummary: jest.fn().mockReturnValue({
      total: 5,
      active: 3,
      idle: 2,
      active_recordings: 1,
      idle_timeout_ms: 300000,
      capacity: 10,
      ...overrides.sessionSummary,
    }),
    getBrowserStatus: jest.fn().mockReturnValue({
      healthy: true,
      runtime_identity_status: 'reported',
      family: 'chromium',
      version: '120.0.6099.109',
      ...overrides.browserStatus,
    }),
    getCleanupStatus: jest.fn().mockReturnValue({
      is_running: false,
      interval_ms: 60000,
      ...overrides.cleanupStatus,
    }),
    getMetricsConfig: jest.fn().mockReturnValue({
      enabled: true,
      port: 9090,
    }),
  };
}

describe('ObservabilityCollector', () => {
  it.each([
    ['unset', undefined, false],
    ['set to default', '', false],
    ['modified', 'synthetic-recovery-credential', true],
  ] as const)('%s credential is represented safely in complete standard/deep responses and cache hits', (_state, credential, modified) => {
    const browser = process.env.BROWSER_EXECUTABLE_PATH;
    process.env.BROWSER_EXECUTABLE_PATH = '/private/owner/browser';
    const previous = process.env.PLAYWRIGHT_DRIVER_ADMIN_SECRET;
    if (credential === undefined) delete process.env.PLAYWRIGHT_DRIVER_ADMIN_SECRET;
    else process.env.PLAYWRIGHT_DRIVER_ADMIN_SECRET = credential;
    try {
      for (const depth of ['standard', 'deep'] as const) {
        const deps = createMockDeps();
        const startup = loadConfig({ ...process.env, PLAYWRIGHT_DRIVER_PORT: '39400' });
        deps.getConfigSummary = () => startup.diagnostics;
        const response = new ObservabilityCollector(deps).collect(depth);
        const cache = new ObservabilityCache(1000);
        cache.set(depth, response);
        const serialized = JSON.stringify(cache.get(depth));
        expect(serialized).not.toContain('synthetic-recovery-credential');
        expect(serialized).not.toContain('/private/owner/browser');
        const { all_options, modified_options } = response.config ?? {};
        const key = 'PLAYWRIGHT_DRIVER_ADMIN_SECRET';
        const option = all_options?.internal.find((entry) => entry.env_var === key);
        expect(option).toMatchObject({ is_modified: modified, current_value: modified ? '[REDACTED]' : '' });
        expect(modified_options?.some((entry) => entry.env_var === key)).toBe(modified);
        expect(modified_options).toContainEqual(expect.objectContaining({
          env_var: 'BROWSER_EXECUTABLE_PATH',
          current_value: '[REDACTED]',
        }));
        expect(serialized).toContain('"cached":true');
      }
    } finally {
      if (browser === undefined) delete process.env.BROWSER_EXECUTABLE_PATH;
      else process.env.BROWSER_EXECUTABLE_PATH = browser;
      if (previous === undefined) delete process.env.PLAYWRIGHT_DRIVER_ADMIN_SECRET;
      else process.env.PLAYWRIGHT_DRIVER_ADMIN_SECRET = previous;
    }
  });

  it.each([
    ['unset', undefined, false],
    ['set to default', '', false],
    ['modified', 'synthetic-recovery-credential', true],
  ] as const)('serves %s credential safely through the cached HTTP route', (_state, credential, modified) => {
    const previous = process.env.PLAYWRIGHT_DRIVER_ADMIN_SECRET;
    if (credential === undefined) delete process.env.PLAYWRIGHT_DRIVER_ADMIN_SECRET;
    else process.env.PLAYWRIGHT_DRIVER_ADMIN_SECRET = credential;
    resetObservabilityCache();
    try {
      for (const depth of ['standard', 'deep'] as const) {
        const deps = createMockDeps();
        const startup = loadConfig({ ...process.env, PLAYWRIGHT_DRIVER_PORT: '39400' });
        deps.getConfigSummary = () => startup.diagnostics;
        getObservabilityCache().set(depth, new ObservabilityCollector(deps).collect(depth));
        let body = '';
        const res = {
          statusCode: 0,
          setHeader: jest.fn(),
          end: jest.fn((value: string) => { body = value; }),
        } as unknown as ServerResponse;

        handleObservability(
          { url: `/observability?depth=${depth}` } as IncomingMessage,
          res,
          {} as Parameters<typeof handleObservability>[2],
        );

        expect(res.statusCode).toBe(200);
        expect(body).not.toContain('synthetic-recovery-credential');
        expect(body).toContain('"cached":true');
        expect(body).toContain('PLAYWRIGHT_DRIVER_ADMIN_SECRET');
        expect(body).toContain(`"is_modified":${modified}`);
        expect(body).toContain('Shared secret required for loopback administrative session recovery');
        if (modified) expect(body).toContain('[REDACTED]');
      }
    } finally {
      resetObservabilityCache();
      if (previous === undefined) delete process.env.PLAYWRIGHT_DRIVER_ADMIN_SECRET;
      else process.env.PLAYWRIGHT_DRIVER_ADMIN_SECRET = previous;
    }
  });

  it('keeps a cached collection failure unavailable without surfacing the provider error', () => {
    resetObservabilityCache();
    try {
      const deps = createMockDeps();
      deps.getBrowserStatus = () => { throw new Error('private-runtime-detail'); };
      getObservabilityCache().set('quick', new ObservabilityCollector(deps).collect('quick'));
      let body = '';
      const res = {
        statusCode: 0, setHeader: jest.fn(), end: (value: string) => { body = value; },
      } as unknown as ServerResponse;
      handleObservability({ url: '/observability' } as IncomingMessage, res, {} as Parameters<typeof handleObservability>[2]);
      expect(res.statusCode).toBe(503);
      expect(body).not.toContain('private-runtime-detail');
      expect(JSON.parse(body)).toMatchObject({ status: 'error', ready: false, cached: true });
    } finally {
      resetObservabilityCache();
    }
  });

  describe('collect - quick depth', () => {
    it('should return status ok when browser is healthy', () => {
      const deps = createMockDeps();
      const collector = new ObservabilityCollector(deps);

      const result = collector.collect('quick');

      expect(result.status).toBe('ok');
      expect(result.ready).toBe(true);
      expect(result.depth).toBe('quick');
      expect(result.summary.sessions).toBe(5);
      expect(result.summary.recordings).toBe(1);
      expect(result.summary.browser_connected).toBe(true);
    });

    it('should return status degraded when browser is not verified yet', () => {
      const deps = createMockDeps({
        browserStatus: {
          healthy: false,
          error: 'Browser not yet verified',
        },
      });
      const collector = new ObservabilityCollector(deps);

      const result = collector.collect('quick');

      expect(result.status).toBe('degraded');
      expect(result.ready).toBe(false);
    });

    it('should return status error when browser has critical error', () => {
      const deps = createMockDeps({
        browserStatus: {
          healthy: false,
          error: 'Chromium not found',
        },
      });
      const collector = new ObservabilityCollector(deps);

      const result = collector.collect('quick');

      expect(result.status).toBe('error');
      expect(result.ready).toBe(false);
    });

    it('keeps runtime readiness separate from a connected browser identity', () => {
      const deps = createMockDeps({
        browserStatus: { healthy: true, runtime_identity_status: 'unavailable', family: undefined, version: undefined },
      });
      const collector = new ObservabilityCollector(deps);
      const result = collector.collect('quick');
      expect(result.ready).toBe(true);
      expect(result.summary.browser_connected).toBe(false);
    });

    it('should include uptime and version', () => {
      const deps = createMockDeps();
      const collector = new ObservabilityCollector(deps);

      const result = collector.collect('quick');

      expect(result.version).toBeDefined();
      expect(result.uptime_ms).toBeGreaterThanOrEqual(0);
      expect(result.timestamp).toBeDefined();
    });
  });

  describe('collect - standard depth', () => {
    it('should include components for standard depth', () => {
      const deps = createMockDeps();
      const collector = new ObservabilityCollector(deps);

      const result = collector.collect('standard');

      expect(result.depth).toBe('standard');
      expect(result.components).toBeDefined();
      expect(result.components?.browser).toBeDefined();
      expect(result.components?.sessions).toBeDefined();
      expect(result.components?.recording).toBeDefined();
      expect(result.components?.cleanup).toBeDefined();
      expect(result.components?.metrics).toBeDefined();
    });

    it('should include browser component details', () => {
      const deps = createMockDeps();
      const collector = new ObservabilityCollector(deps);

      const result = collector.collect('standard');

      const browser = result.components?.browser;
      expect(browser?.status).toBe('healthy');
      expect(browser?.runtime_identity_status).toBe('reported');
      expect(browser?.family).toBe('chromium');
      expect(browser?.version).toBe('120.0.6099.109');
      expect(browser?.connected).toBe(true);
      expect(browser?.provider).toBe('playwright-core');
      expect(browser).not.toHaveProperty('capabilities');
    });

    it('does not report a live connection or version when runtime identity is unavailable', () => {
      const deps = createMockDeps({
        browserStatus: { healthy: true, runtime_identity_status: 'unavailable', family: undefined, version: undefined },
      });
      const collector = new ObservabilityCollector(deps);
      const result = collector.collect('standard');
      const browser = result.components?.browser;
      expect(browser?.status).toBe('healthy');
      expect(browser?.runtime_identity_status).toBe('unavailable');
      expect(browser?.connected).toBe(false);
      expect(browser?.family).toBeUndefined();
      expect(browser?.version).toBeUndefined();
      expect(browser?.message).toContain('live runtime identity unavailable');
    });

    it('should include sessions component details', () => {
      const deps = createMockDeps();
      const collector = new ObservabilityCollector(deps);

      const result = collector.collect('standard');

      const sessions = result.components?.sessions;
      expect(sessions?.status).toBe('healthy');
      expect(sessions?.active).toBe(3);
      expect(sessions?.idle).toBe(2);
      expect(sessions?.total).toBe(5);
      expect(sessions?.capacity).toBe(10);
      expect(sessions?.active_recordings).toBe(1);
    });

    it('should show degraded status when sessions near capacity', () => {
      const deps = createMockDeps({
        sessionSummary: {
          total: 9,
          active: 8,
          idle: 1,
          capacity: 10,
        },
      });
      const collector = new ObservabilityCollector(deps);

      const result = collector.collect('standard');

      expect(result.components?.sessions.status).toBe('degraded');
      expect(result.components?.sessions.message).toContain('High utilization');
    });

    it('should show error status when at capacity', () => {
      const deps = createMockDeps({
        sessionSummary: {
          total: 10,
          active: 10,
          idle: 0,
          capacity: 10,
        },
      });
      const collector = new ObservabilityCollector(deps);

      const result = collector.collect('standard');

      expect(result.components?.sessions.status).toBe('error');
      expect(result.ready).toBe(false);
      expect(result.components?.sessions.hint).toContain('Close unused sessions');
    });

    it('should include cleanup component details', () => {
      const deps = createMockDeps({
        cleanupStatus: {
          is_running: true,
          interval_ms: 60000,
        },
      });
      const collector = new ObservabilityCollector(deps);

      const result = collector.collect('standard');

      const cleanup = result.components?.cleanup;
      expect(cleanup?.is_running).toBe(true);
      expect(cleanup?.interval_ms).toBe(60000);
    });

    it('should include metrics component details', () => {
      const deps = createMockDeps();
      const collector = new ObservabilityCollector(deps);

      const result = collector.collect('standard');

      const metricsComp = result.components?.metrics;
      expect(metricsComp?.enabled).toBe(true);
      expect(metricsComp?.port).toBe(9090);
      expect(metricsComp?.endpoint).toBe('/metrics');
    });

    it('should include config summary', () => {
      const deps = createMockDeps();
      const collector = new ObservabilityCollector(deps);

      const result = collector.collect('standard');

      expect(result.config).toBeDefined();
      expect(result.config?.summary).toBeDefined();
    });
  });

  describe('collect - deep depth', () => {
    it('should include diagnostics for deep depth', () => {
      const deps = createMockDeps();
      const collector = new ObservabilityCollector(deps);

      const result = collector.collect('deep');

      expect(result.depth).toBe('deep');
      expect(result.components).toBeDefined();
      expect(result.diagnostics).toBeDefined();
    });

    it('samples the driver once and never needs a page for a process reading', () => {
      const deps = createMockDeps();
      const result = new ObservabilityCollector(deps).collect('deep');
      expect(result.diagnostics?.process.rss_bytes).toBeGreaterThan(0);
      expect(result.diagnostics?.process.cpu_user_us).toBeGreaterThanOrEqual(0);
      expect(deps.getBrowserStatus).toHaveBeenCalledTimes(1);
      expect(deps.getSessionSummary).toHaveBeenCalledTimes(1);
    });

    it('reports total attempted time and the worst recording state without identifying a session', () => {
      const initializer = (attempted: number, avg: number, lastEventAt: string, lastEventType: string) => ({
        injection: ({ attempted, successful: 1, failed: attempted - 1, avgInjectionTimeMs: avg, lastInjectionAt: null }),
        hasHandler: true,
        delivery: ({
          eventsReceived: 2, eventsProcessed: 1, eventsDroppedNoHandler: 0, eventsWithErrors: 1, lastEventType, lastEventAt,
        }),
      });
      const source = {
        getAllSessionIds: () => ['private-one', 'private-two', 'closed'],
        peekSession: (id: string) => {
          if (id === 'closed') throw new Error('closed during inspection');
          return {
            pipelineManager: { snapshot: () => id === 'private-one'
              ? initializer(1, 14, '2026-12-17T00:00:00Z', 'click')
              : initializer(4, 4, '2026-12-17T00:01:00Z', 'private-three') },
          };
        },
      } as unknown as Parameters<typeof aggregateRecordingStats>[0];
      const deps = createMockDeps();
      deps.getRecordingStats = () => aggregateRecordingStats(source);
      const result = new ObservabilityCollector(deps).collect('standard');
      const recording = result.components?.recording;
      expect(JSON.stringify(result)).not.toContain('private-');
      expect(recording?.injection_stats).toMatchObject({ attempted: 5, successful: 2, failed: 3, avgInjectionTimeMs: 6 });
      expect(recording?.delivery_stats).toMatchObject({ eventsReceived: 4, eventsWithErrors: 2, lastEventType: 'unknown' });
      expect(recording?.status).toBe('error');
    });
  });

  describe('browser error hints', () => {
    it('should provide hint for Chromium not found', () => {
      const deps = createMockDeps({
        browserStatus: {
          healthy: false,
          error: 'Chromium executable not found',
        },
      });
      const collector = new ObservabilityCollector(deps);

      const result = collector.collect('standard');

      expect(result.components?.browser.hint).toContain('pinned Chromium');
    });

    it('should provide hint for sandbox issues', () => {
      const deps = createMockDeps({
        browserStatus: {
          healthy: false,
          error: 'Failed to launch Chromium /home/example/private-crash.txt sandbox error',
        },
      });
      const collector = new ObservabilityCollector(deps);

      const result = collector.collect('standard');

      expect(result.components?.browser.hint).toContain('sandbox');
      expect(JSON.stringify(result)).not.toMatch(/private-crash|--no-sandbox|userns_clone/);
    });

    it('should provide hint for memory issues', () => {
      const deps = createMockDeps({
        browserStatus: {
          healthy: false,
          error: 'Out of memory',
        },
      });
      const collector = new ObservabilityCollector(deps);

      const result = collector.collect('standard');

      expect(result.components?.browser.hint).toContain('memory');
    });
  });
});

describe('createObservabilityCollector', () => {
  it('should create a collector instance', () => {
    const deps = createMockDeps();
    const collector = createObservabilityCollector(deps);

    expect(collector).toBeInstanceOf(ObservabilityCollector);
  });
});
