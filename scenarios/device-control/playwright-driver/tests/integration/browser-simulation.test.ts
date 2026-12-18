import { createServer } from 'node:http';
import type { AddressInfo } from 'node:net';
import { randomUUID } from 'node:crypto';
import type { Page } from 'playwright-core';
import { BrowserNetworkMode as Mode } from '@vrooli/proto-types/browser-automation-studio/v1/base/browser_profile_pb';
import { handleSessionStart } from '../../src/routes/session-start';
import { handleSessionRun } from '../../src/routes/session-run';
import { SessionManager } from '../../src/session/manager';
import { validateJourney, type JourneyCapture } from '../../src/session/journey';
import { validateSimulation } from '../../src/session/simulation';
import { HandlerRegistry } from '../../src/handlers/registry';
import { InteractionHandler } from '../../src/handlers/interaction';
import { logger, metrics } from '../../src/utils';
import type { SessionSpec } from '../../src/types';
import type { SimulationSettings } from '../../src/types/browser-profile';
import { createTestConfig, createMockHttpRequest, createMockHttpResponse } from '../helpers';

const options = (simulation?: SimulationSettings) =>
  ({
    frame_scale: 'css',
    browser_backend: 'managed',
    reuse_mode: 'fresh',
    labels: { mode: 'execution' },
    viewport: { width: 640, height: 480 },
    browser_profile: { simulation },
  }) as const;

describe('anonymous Chromium run settings', () => {
  const config = createTestConfig({
  });
  const manager = new SessionManager(config);
  const registry = new HandlerRegistry();
  const received: string[] = [];
  const site = createServer((request, response) => {
    if (request.url?.startsWith('/fault')) {
      response.writeHead(503);
      response.end('private-body');
      return;
    }
    if (request.url?.startsWith('/probe')) received.push(request.url);
    response.writeHead(200, { 'content-type': 'text/html', 'cache-control': 'no-store' });
    response.end(`<!doctype html><button id="check" onclick="probe()">Check</button>
      <output></output><script>
      let ordinal=0;
      async function probe() {
        const count=++ordinal;
        let result='offline';
        try {await fetch('/probe?'+count); result='ok'} catch {}
        document.querySelector('output').textContent=count+':'+navigator.onLine+':'+result
      }</script>`);
  });
  let origin: string;
  beforeAll(async () => {
    registry.register(new InteractionHandler());
    await new Promise<void>((resolve) => site.listen(0, '127.0.0.1', resolve));
    origin = 'http://127.0.0.1:' + (site.address() as AddressInfo).port;
  });
  afterAll(async () => {
    await manager.shutdown();
    site.closeAllConnections();
    await new Promise<void>((resolve) => site.close(() => resolve()));
  });
  async function start(simulation?: SimulationSettings, journey?: JourneyCapture) {
    const execution_id = randomUUID();
    const response = createMockHttpResponse();
    await handleSessionStart(
      createMockHttpRequest({
        body: {
          execution_id,
          workflow_id: 'local-simulation',
          session_options: { ...options(simulation), journey },
        },
      }),
      response,
      manager,
      config
    );
    const result = response.getJSON();
    expect(result.error).toBeUndefined();
    expect(result.simulation).toEqual(simulation);
    expect(result.journey).toEqual(journey);
    const id = String(result.session_id);
    const lease_id = String(result.lease_id);
    const page = manager.getSessionForLease(id, execution_id, lease_id).page;
    return {
      page,
      close: () => manager.closeSessionForLease(id, execution_id, lease_id),
      click: async (operation_sequence: number, nodeId: string) => {
        const reply = createMockHttpResponse();
        await handleSessionRun(
          createMockHttpRequest({
            body: {
              execution_id,
              lease_id,
              operation_sequence,
              invocation_id: nodeId,
              attempt: 1,
              instruction: {
                index: operation_sequence,
                nodeId,
                action: { type: 'ACTION_TYPE_CLICK', click: { selector: '#check' } },
              },
            },
          }),
          reply,
          id,
          manager,
          registry,
          config,
          logger,
          metrics
        );
        return reply.getOutcome();
      },
    };
  }
  it('rejects personal, shared, unbounded and incomplete settings before admission', () => {
    const spec: SessionSpec = {
      ...options({ network: Mode.SLOW_3G }),
      execution_id: 'a',
      workflow_id: 'b',
    };
    for (const bad of [
      { browser_backend: 'installed' },
      { labels: { mode: 'recording' } },
      { reuse_mode: 'reuse' },
      { storage_state: { cookies: [], origins: [] } },
      { session_profile_version: 'stored' },
      { browser_profile: { simulation: { network: Mode.INTERRUPT, offline_node_id: 'a' } } },
      { browser_profile: { simulation: { network: Mode.ONLINE, cpu_slowdown: 45 } } },
      { browser_profile: { simulation: { network: 42 } } },
    ]) {
      expect(() => validateSimulation({ ...spec, ...bad } as SessionSpec)).toThrow();
    }
  });
  it('drops before one exact step, retains the receipt, then restores while a peer stays online', async () => {
    const test = await start({
      network: Mode.INTERRUPT,
      offline_node_id: 'drop',
      online_node_id: 'recover',
    });
    const peer = await start();
    try {
      await Promise.all([test.page.goto(origin), peer.page.goto(origin)]);
      expect(await test.click(1, 'drop')).toMatchObject({ success: true });
      await test.page.getByText('1:false:offline').waitFor({ timeout: 2500 });
      expect(await test.click(1, 'drop')).toMatchObject({ success: true });
      expect(received).toEqual([]);
      expect(await test.page.screenshot()).toBeInstanceOf(Buffer);
      expect(
        await peer.page.evaluate(async () => navigator.onLine && (await fetch('/probe?peer')).ok)
      ).toBe(true);
      expect(await test.click(2, 'recover')).toMatchObject({ success: true });
      await test.page.getByText('2:true:ok').waitFor({ timeout: 2500 });
      expect(received).toEqual(['/probe?peer', '/probe?2']);
      expect(await test.click(3, 'drop')).toMatchObject({
        failure: { code: 'SIMULATION_UNAVAILABLE' },
      });
      expect(await test.page.locator('output').textContent()).toBe('2:true:ok');
    } finally {
      await Promise.all([test.close(), peer.close()]);
    }
  }, 20000);
  it('starts offline and cannot affect the next fresh page', async () => {
    const test = await start({ network: Mode.OFFLINE });
    try {
      await expect(test.page.goto(origin, { timeout: 2000 })).rejects.toThrow(
        /INTERNET_DISCONNECTED/
      );
    } finally {
      await test.close();
    }
    const next = await start();
    try {
      await next.page.goto(origin);
      expect(await next.page.evaluate(() => navigator.onLine)).toBe(true);
    } finally {
      await next.close();
    }
  }, 12000);
  it.each([
    [Mode.SLOW_3G, 4, 400],
    [Mode.HIGH_LATENCY, 6, 800],
  ])(
    'applies mode %i with CPU ×%i to the initial target',
    async (network, cpu_slowdown, minimum) => {
      const test = await start({ network, cpu_slowdown });
      try {
        const headers = async (page: Page) => {
          await page.goto(origin);
          return page.evaluate(
            () =>
              performance
                .getEntriesByType('navigation')
                .map((entry) => (entry as PerformanceNavigationTiming).responseStart)[0]
          );
        };
        const delay = await headers(test.page);
        expect(delay).toBeGreaterThanOrEqual(minimum - 30);
        console.info('anonymous initial document', {
          network,
          cpu_slowdown,
          response_ms: Math.round(delay),
        });
      } finally {
        await test.close();
      }
    },
    12000
  );
  it('refuses untrusted checkpoints and personal capture before opening the browser', () => {
    const spec: SessionSpec = { ...options(), execution_id: 'a', workflow_id: 'b' };
    const journey = { console: true, network: true, interactions: true };
    for (const checkpoints of [['aaa ', 'b'], ['a', 'a'], ['a', 'b', 'c', 'd'], []]) {
      expect(() => validateJourney({ ...spec, journey: { ...journey, checkpoints } })).toThrow();
    }
    expect(() =>
      validateJourney({ ...spec, journey, session_profile_version: 'personal' })
    ).toThrow();
    expect(() => validateJourney({ ...spec, journey, reuse_mode: 'reuse' })).toThrow();
    expect(validateJourney(spec)).toBeUndefined();
  });
  it('reports real checkpoint, trusted inputs and runtime failures without secrets, decorative paths or duplicated receipts', async () => {
    const test = await start(
      { network: Mode.INTERRUPT, offline_node_id: 'offline', online_node_id: 'check' },
      {
        console: true,
        network: true,
        interactions: true,
        checkpoints: ['check'],
      }
    );
    const page = test.page;
    try {
      await page.goto(origin);
      expect(await test.click(1, 'offline')).toMatchObject({ success: true });
      await page.getByText('1:false:offline').waitFor({ timeout: 2500 });
      await page.evaluate(() => {
        const b = document.createElement('button');
        b.id = 'private';
        b.style.cssText = 'position:absolute;left:385px;top:116px;width:52px;height:28px';
        document.body.appendChild(b);
        Object.assign(window, {
          axe: {
            run() {
              throw Error('page axe must not be used');
            },
          },
        });
        b.addEventListener('click', (e) => {
          if (!e.isTrusted) return;
          console.warn('private-warning');
          fetch('/fault?private-query')
            .then(() => (b.dataset.ready = 'yes'))
            .catch(() => {});
          throw Error('private-exception');
        });
        const check = document.getElementById('check');
        if (check) check.style.animation = 'glow 500ms infinite';
        b.click();
      });
      expect(await test.click(2, 'check')).toMatchObject({ success: true });
      expect(await test.click(2, 'check')).toMatchObject({ success: true });
      await page.mouse.move(490, 116, { steps: 4 });
      await page.locator('#private').click();
      await page.locator('[data-ready=yes]').waitFor({ timeout: 2500 });
      await page.keyboard.press('Shift+Tab');
      await page.evaluate(() => {
        document.body.style.height = '1200px';
        window.scrollTo(0, 20);
      });
      await page.locator('#private').click();
      const result = await test.close();
      const report = result.journey;
      expect(JSON.stringify(report)).not.toContain('private');
      expect(report?.incomplete).toBeUndefined();
      expect(report?.steps).toHaveLength(2);
      expect(report?.steps[0]).toMatchObject({
        node_id: 'offline',
        expected_offline: 1,
        failed: 0,
      });
      expect(report?.steps[1]).toMatchObject({
        node_id: 'check',
        focus_moves: 1,
        axe: {
          version: '4.11.4',
          violations: expect.arrayContaining([expect.objectContaining({ id: 'button-name' })]),
        },
      });
      expect(report?.steps[1]?.http).toContain(503);
      expect(report?.steps[1]?.warnings).toBeGreaterThanOrEqual(1);
      expect(report?.steps[1]?.exceptions).toBeGreaterThanOrEqual(1);
      expect(report?.clicks).toHaveLength(4);
      expect(report?.steps[0]?.console_errors).toBe(0);
      expect(report?.steps[1]?.focus_order).toEqual([1]);
      expect(report?.clicks[2]?.samples).toBeGreaterThan(1);
      expect(report?.clicks[2]?.overshoot).toBeGreaterThan(40);
      expect(report?.clicks[2]?.travel).toBeGreaterThan(300);
      expect(report?.clicks[2]?.segment).not.toEqual(report?.clicks[3]?.segment);
    } finally {
      if (!page.isClosed()) await test.close();
    }
  }, 15000);
});
