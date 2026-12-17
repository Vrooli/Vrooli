import { createServer } from 'node:http';
import { randomUUID } from 'node:crypto';
import { once } from 'node:events';
import { SessionManager } from '../../src/session/manager';
import { ActionType, type TimelineEntry } from '../../src/proto';
import { createTestConfig } from '../helpers';

describe('a recorder exists only for an explicit demonstration', () => {
  it.each([false, true])(
    'under connect-src none=%s restores the page, its cache and its next capture',
    async (strict) => {
      let mockCalls = 0;
      let cacheLoads = 0;
      const server = createServer((req, res) => {
        if (req.url === '/style.css') {
          cacheLoads++;
          res.writeHead(200, {
            'cache-control': 'public, max-age=300',
            'content-type': 'text/css',
          });
          res.end('button { padding: 12px }');
          return;
        }
        if (req.url?.includes('__vrooli')) mockCalls++;
        if (strict) res.setHeader('Content-Security-Policy', "connect-src 'none'");
        res.writeHead(200, { 'content-type': 'text/html' });
        res.end('<link rel="stylesheet" href="/style.css"><button id="pick">Tea</button>');
      });
      server.listen(0, '127.0.0.1');
      await once(server, 'listening');
      const address = server.address();
      if (!address || typeof address !== 'object') throw new Error('no test listener');
      const base = 'http://127.0.0.1:' + address.port;
      const config = createTestConfig();
      const manager = new SessionManager(config);
      try {
        const { sessionId } = await manager.startSession({
          execution_id: randomUUID(),
          workflow_id: 'recorder-lifetime',
          viewport: { width: 1280, height: 780 },
          reuse_mode: 'fresh',
          required_capabilities: {},
        });
        const { page, pipelineManager: recorder, pageBindings } = manager.getSession(sessionId);
        if (!recorder) throw new Error('no recorder');
        const route = jest.spyOn(page, 'route');
        const hooks = (): Promise<boolean> =>
          page.evaluate(
            '!!(window.__vrooli_recording_ready || window.__isRecordingActive || window.__generateSelectors)'
          );
        await page.goto(base + '/home');
        const ordinary = await hooks();
        await page.goto(base + '/next');
        const entries: TimelineEntry[] = [];
        for (let i = 0; i < 2; i++) {
          await recorder.startRecording({
            sessionId,
            onEntry: (entry) => {
              entries.push(entry);
            },
          });
          for (let n = 0; n < 3; n++) {
            await page.goto(base + '/page-' + i + n);
            await page.waitForFunction('window.__isRecordingActive?.()', undefined, {
              timeout: 3000,
            });
            await page.locator('#pick').click();
          }
          await recorder.stopRecording();
        }
        const afterStop = await hooks();
        await page.goto(base + '/end');
        const afterNavigation = await hooks();
        const clicks = entries.filter((entry) => entry.action?.type === ActionType.CLICK);
        const results = {
          ordinary,
          afterStop,
          afterNavigation,
          routes: route.mock.calls.length,
          cacheLoads,
          mockCalls,
          clicks: clicks.length,
          targets: new Set(clicks.map((entry) => entry.telemetry?.driverPageId)),
        };
        expect(results).toEqual({
          ordinary: false,
          afterStop: false,
          afterNavigation: false,
          routes: 0,
          cacheLoads: 1,
          mockCalls: 0,
          clicks: 6,
          targets: new Set([pageBindings.getId(page)]),
        });
      } finally {
        try {
          await manager.shutdown();
        } finally {
          server.closeAllConnections();
          server.close();
        }
      }
    },
    30000
  );
});

it('starts on the selected tab after the original was closed and preserves popup ownership', async () => {
  const config = createTestConfig();
  const manager = new SessionManager(config);
  try {
    const { sessionId } = await manager.startSession({
      execution_id: randomUUID(),
      workflow_id: 'selected-tab',
      viewport: { width: 1280, height: 780 },
      reuse_mode: 'fresh',
      required_capabilities: {},
    });
    const session = manager.getSession(sessionId);
    const { page: original, context, pipelineManager, pageBindings } = session;
    if (!pipelineManager) throw new Error('no recording owner');
    const selected = await context.newPage();
    const selectedId = pageBindings.register(selected, randomUUID());
    await context.route('http://recording.test/**', (route) =>
      route.fulfill({
        contentType: 'text/html',
        body: '<button id="choose">Tea</button><a target="_blank" href="/child">More</a>',
      })
    );
    await selected.goto('http://recording.test/orders');
    await original.close();
    expect(session.page).toBe(selected);
    const entries: TimelineEntry[] = [];
    await pipelineManager.startRecording({
      sessionId,
      onEntry: (entry) => {
        entries.push(entry);
      },
    });
    const opened = selected.waitForEvent('popup');
    await selected.getByText('More').click();
    const child = await opened;
    await child.waitForFunction('window.__isRecordingActive?.()');
    await child.getByRole('button').click();
    await pipelineManager.stopRecording();
    const childId = pageBindings.getId(child);
    expect(childId).toBeTruthy();
    expect(childId).not.toBe(selectedId);
    expect(
      entries.map((entry) => [entry.action?.params.case, entry.telemetry?.driverPageId])
    ).toEqual([
      ['navigate', selectedId],
      ['click', selectedId],
      ['navigate', childId],
      ['click', childId],
    ]);
    expect(await selected.evaluate('typeof window.__vrooli_recording_ready')).toBe('undefined');
    expect(await child.evaluate('typeof window.__vrooli_recording_ready')).toBe('undefined');
  } finally {
    await manager.shutdown();
  }
}, 15000);
