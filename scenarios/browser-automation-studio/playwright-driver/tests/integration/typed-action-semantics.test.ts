import { EventEmitter } from 'node:events';
import { createServer } from 'node:http';
import { createRequire } from 'node:module';
import { dirname, join } from 'node:path';
import { appendFile, chmod, mkdir, mkdtemp, readFile, rm } from 'node:fs/promises';
import os from 'node:os';
import { Script } from 'node:vm';
import { cleanupSession } from '../../src/session/cleanup-registry';
import { DriverPageBindings } from '../../src/session/page-bindings';
import {
  type Browser,
  type BrowserContext,
  type Page,
  type CDPSession,
} from 'rebrowser-playwright';
import { itWithBrowser, ownBrowser, withBrowser } from './support/browser-fixture';
import { create, toJson } from '@bufbuild/protobuf';
import {
  ActionDefinitionSchema,
  ActionType,
  ClickParamsSchema,
  SelectParamsSchema,
  CookieStorageParamsSchema,
  CookieOperation,
  StorageType,
  DragDropParamsSchema,
  DownloadParamsSchema,
  FrameSwitchParamsSchema,
  TabSwitchParamsSchema,
  TabSwitchAction,
  FrameSwitchAction,
  KeyboardParamsSchema,
  InputParamsSchema,
  WaitParamsSchema,
  ScrollParamsSchema,
  KeyboardModifier,
  MouseButton,
  KeyAction,
  ScrollBehavior,
  type ActionDefinition,
} from '@vrooli/proto-types/browser-automation-studio/v1/actions/action_pb';
import {
  WaitHandler,
  AssertionHandler,
  ExtractionHandler,
  SelectHandler,
  UploadHandler,
  TabHandler,
  CookieStorageHandler,
  GestureHandler,
  DownloadHandler,
} from '../../src/handlers';
import { captureElectronDownload, createElectronDownloadObserver } from '../../src/handlers/electron-download';
import { createTypedInstruction } from '../helpers/instruction-factory';
import { AssertionMode } from '@vrooli/proto-types/browser-automation-studio/v1/base/shared_pb';
import { FrameHandler } from '../../src/handlers/frame';
import { InteractionHandler } from '../../src/handlers/interaction';
import { KeyboardHandler } from '../../src/handlers/keyboard';
import { ScrollHandler } from '../../src/handlers/scroll';
import type { HandlerContext } from '../../src/handlers/base';
import type { HandlerInstruction } from '../../src/types';
import { createTestConfig, createMockHttpRequest, createMockHttpResponse } from '../helpers';
import { SessionManager } from '../../src/session/manager';
import { HandlerRegistry } from '../../src/handlers/registry';
import { handleSessionRun } from '../../src/routes/session-run';
import type { SessionState } from '../../src/types';
import { BEHAVIOR_SETTINGS_KEY } from '../../src/browser-profile';
import { logger, metrics } from '../../src/utils';
import { ConsoleLogCollector, NetworkCollector } from '../../src/telemetry/collector';
const fixture = `<!doctype html><style>
#pane {width:180px;height:100px;overflow:scroll} #space {width:1400px;height:1000px}
body {margin:0} #outside {width:2400px;height:1800px}
</style><button id="button">Event target</button>
<form id="form"><input id="input" value="original"><button>Submit</button></form>
<textarea id="multiline">one\ntwo</textarea>
<div id="pane"><div id="space">Scroll target</div></div><div id="outside"></div>
<script>
window.fixtureEvents=[];
for(const type of ['click','dblclick','contextmenu','mousedown','mouseup','keydown','keyup','input','submit']) {
 document.addEventListener(type,event=>{
  window.fixtureEvents.push({type,target:event.target.id,key:event.key,detail:event.detail,
   ctrl:event.ctrlKey,shift:event.shiftKey,button:event.button,at:performance.now()});
  if(type==='submit'||type==='contextmenu')event.preventDefault();
 });
}
</script>`;

function createTestSessionState(
  browser: Browser,
  browserContext: BrowserContext,
  page: Page,
  overrides: Partial<SessionState> & Pick<SessionState, 'id' | 'ownerExecutionId' | 'leaseId' | 'spec'>
): SessionState {
  const pageBindings = overrides.pageBindings ?? new DriverPageBindings();
  pageBindings.register(page, 'initial-page');
  return {
    phase: 'ready',
    browser,
    context: browserContext,
    page,
    pageBindings,
    createdAt: new Date(),
    lastUsedAt: new Date(),
    instructionCount: 0,
    instructionReceipts: new Map(),
    lastInstructionSequence: 0,
    ...overrides,
  } as unknown as SessionState;
}

type FixtureEvent = {
  type: string;
  target?: string;
  key?: string;
  detail?: number;
  ctrl?: boolean;
  shift?: boolean;
  button?: number;
  at?: number;
};

// [REQ:BAS-RH-J13] Browser effects are observed independently of handler output.
describe('typed browser action semantics', () => {
  const browserOwner = ownBrowser({ headless: true });
  let browserContext: BrowserContext;
  let page: Page;
  let context: HandlerContext;
  let interaction: InteractionHandler;
  let keyboard: KeyboardHandler;
  const instruction = (action: ActionDefinition): HandlerInstruction => ({
    index: 0,
    nodeId: 'fixture',
    action,
  });
  const events = (): Promise<FixtureEvent[]> =>
    page.evaluate(() => (window as Window & { fixtureEvents: FixtureEvent[] }).fixtureEvents);

  beforeEach(async () => {
    browserContext = await browserOwner.browser.newContext({ viewport: { width: 800, height: 600 } });
    page = await browserContext.newPage();
    await page.goto(`data:text/html,${encodeURIComponent(fixture)}`);
    context = {
      page,
      browserContext,
      config: createTestConfig({ execution: { defaultTimeoutMs: 1000 } }),
      logger,
      metrics,
      sessionId: 'synthetic-semantics',
    };
    interaction = new InteractionHandler();
    keyboard = new KeyboardHandler();
  });
  afterEach(async () => {
    await browserContext?.close();
  });

  it('persists an attachment downloaded directly by URL', async () => {
    let requests = 0;
    const bytes = 'independent URL download bytes';
    await page.route('http://download-fixture.test/file', async (route) => {
      requests++;
      await route.fulfill({
        contentType: 'application/octet-stream',
        headers: { 'content-disposition': 'attachment; filename="url-fixture.txt"' },
        body: bytes,
      });
    });
    const result = await new DownloadHandler().execute(
      createTypedInstruction('download', {
        url: 'http://download-fixture.test/file',
        timeoutMs: 2000,
      }),
      context
    );
    const saved = result.extracted_data?.download_path as string | undefined;
    try {
      expect(result.success).toBe(true);
      expect(requests).toBe(1);
      expect(result.extracted_data?.filename).toBe('url-fixture.txt');
      if (!saved) throw new Error('Download did not return a path');
      expect(await readFile(saved, 'utf8')).toBe(bytes);
    } finally {
      if (saved) await rm(saved, { force: true });
    }
  });

  it('detects failed network and console output in a real browser session', async () => {
    const network = new NetworkCollector(page);
    const consoleLogs = new ConsoleLogCollector(page);
    await consoleLogs.start();
    await page.route('http://quality-fixture.test/**', async (route) => {
      if (route.request().url().endsWith('/http-error')) {
        await route.fulfill({ status: 503, body: 'synthetic upstream outage' });
      } else {
        await route.abort('failed');
      }
    });

    try {
      const collectionStartedAt = Date.now();
      await page.evaluate(async () => {
        await fetch('http://quality-fixture.test/http-error').catch(() => undefined);
        await fetch('http://quality-fixture.test/network-failure').catch(() => undefined);
        console.error('synthetic browser-check console failure');
      });

      const deadline = collectionStartedAt + 1000;
      while (Date.now() < deadline) {
        if (network.getEvents().length >= 2 && consoleLogs.getLogs().length > 0) break;
        await new Promise((resolve) => setTimeout(resolve, 10));
      }
      const collectionElapsedMs = Date.now() - collectionStartedAt;
      expect(collectionElapsedMs).toBeLessThan(1000);
      expect(network.getEvents()).toEqual(
        expect.arrayContaining([
          expect.objectContaining({ type: 'response', status: 503, ok: false }),
          expect.objectContaining({ type: 'failure' }),
        ])
      );
      expect(consoleLogs.getLogs()).toEqual(
        expect.arrayContaining([
          expect.objectContaining({ type: 'error', text: 'synthetic browser-check console failure' }),
        ])
      );
    } finally {
      network.dispose();
      await consoleLogs.dispose();
    }
  }, 10000);

  it('waits for delayed readiness and fails within the requested bound when it never arrives', async () => {
    const wait = new WaitHandler();
    await page.evaluate(() => {
      window.setTimeout(() => {
        const ready = document.createElement('button');
        ready.id = 'delayed-ready';
        ready.textContent = 'Ready';
        document.body.append(ready);
      }, 60);
    });

    const ready = await wait.execute(
      createTypedInstruction('wait', { selector: '#delayed-ready', timeoutMs: 500 }),
      context
    );
    expect(ready.success).toBe(true);

    const startedAt = Date.now();
    const missing = await wait.execute(
      createTypedInstruction('wait', { selector: '#never-ready', timeoutMs: 100 }),
      context
    );
    const elapsedMs = Date.now() - startedAt;
    expect(missing.success).toBe(false);
    expect(elapsedMs).toBeGreaterThanOrEqual(80);
    expect(elapsedMs).toBeLessThan(1000);
  }, 10000);

  it('captures a real Chromium CDP GUID download into the target-owned private root', async () => {
    const root = await mkdtemp(join(os.tmpdir(), 'bas-real-cdp-download-'));
    await chmod(root, 0o700);
    const downloadPath = join(root, 'downloads');
    await mkdir(downloadPath, { mode: 0o700 });
    await chmod(downloadPath, 0o700);
    const browser = browserContext.browser();
    if (!browser) throw new Error('Real CDP download test requires its launched browser');
    const cdp = await browser.newBrowserCDPSession();
    const bytes = 'actual Chromium GUID download bytes';
    let outputPath: string | undefined;
    let cdpOwnedByCapture = false;
    try {
      const { targetInfos } = await cdp.send('Target.getTargets');
      const pageTarget = targetInfos.find(targetInfo => targetInfo.type === 'page' && targetInfo.url === page.url());
      if (!pageTarget?.browserContextId) throw new Error('Browser target did not expose its owning context');
      await page.route('http://download-fixture.test/private-file', async route => {
        await route.fulfill({
          contentType: 'application/octet-stream',
          headers: { 'content-disposition': 'attachment; filename="private-fixture.txt"' },
          body: bytes,
        });
      });
      await page.evaluate(() => {
        const link = document.createElement('a');
        link.id = 'private-download';
        link.href = 'http://download-fixture.test/private-file';
        link.textContent = 'Download';
        document.body.append(link);
      });
      const target = {
        target_id: 'real-cdp-fixture',
        cdp_endpoint: 'http://127.0.0.1:43123',
        renderer_id: 'renderer-1',
        renderer_url: 'file:///app/index.html',
        scenario_name: 'device-studio',
        artifact_digest: 'sha256:offline-appimage',
        context_id: 'real-cdp-context',
        cdp_transport: 'loopback-authenticated' as const,
        test_database_root: root,
        download_path: downloadPath,
      };
      const observer = createElectronDownloadObserver(cdp, pageTarget.browserContextId);
      cdpOwnedByCapture = true;
      const saved = await captureElectronDownload(
        target,
        observer,
        () => page.locator('#private-download').click(),
        2000
      );
      outputPath = saved.downloadPath;
      expect(saved.filename).toBe('private-fixture.txt');
      expect(await readFile(outputPath, 'utf8')).toBe(bytes);
    } finally {
      if (!cdpOwnedByCapture) await cdp.detach().catch(() => undefined);
      if (outputPath) await rm(outputPath, { force: true });
      await rm(root, { recursive: true, force: true });
    }
  }, 15000);

  it.each(['html', 'aborted'])(
    'requires a download event after URL navigation: %s',
    async (kind) => {
      await page.route('http://download-fixture.test/no-file', async (route) => {
        if (kind === 'aborted') await route.abort('aborted');
        else
          await route.fulfill({ contentType: 'text/html', body: '<title>No attachment</title>' });
      });
      const result = await new DownloadHandler().execute(
        createTypedInstruction('download', {
          url: 'http://download-fixture.test/no-file',
          timeoutMs: 200,
        }),
        context
      );
      expect(result.success).toBe(false);
      expect(result.extracted_data?.download_path).toBeUndefined();
    }
  );

  // [REQ:BAS-RH-J07] [REQ:BAS-RH-J17] The network fixture owns the effect log.
  it('dispatches arbitrary JavaScript once when its effect is followed by navigation', async () => {
    const effects: string[] = [];
    await page.route('http://evaluate-fixture.test/**', async (route) => {
      if (route.request().method() === 'POST') {
        effects.push(route.request().url());
        await route.fulfill({ status: 204 });
      } else {
        await route.fulfill({
          contentType: 'text/html',
          body: '<!doctype html><title>After navigation</title>',
        });
      }
    });
    await page.goto('http://evaluate-fixture.test/first');
    const handler = new ExtractionHandler();
    const result = await handler.execute(
      createTypedInstruction('evaluate', {
        expression: `(async () => {
          await fetch('/effect', { method: 'POST' });
          location.href = '/next';
          await new Promise(() => {});
        })()`,
      }),
      context
    );
    expect({ effects, error: result.error }).toEqual({
      effects: ['http://evaluate-fixture.test/effect'],
      error: expect.objectContaining({ retryable: false }),
    });
    expect(result.success).toBe(false);
    expect(result.error?.retryable).toBe(false);
    await page.waitForURL('http://evaluate-fixture.test/next');
    const next = await handler.execute(
      createTypedInstruction('evaluate', { expression: 'document.title' }),
      context
    );
    expect(next.success).toBe(true);
    expect(next.extracted_data?.result).toBe('After navigation');
  });

  it('delivers a Control double-click and releases its temporary modifier', async () => {
    const result = await interaction.execute(
      instruction(
        create(ActionDefinitionSchema, {
          type: ActionType.CLICK,
          params: {
            case: 'click',
            value: create(ClickParamsSchema, {
              selector: '#button',
              clickCount: 2,
              modifiers: [KeyboardModifier.CTRL],
              delayMs: 40,
            }),
          },
        })
      ),
      context
    );
    expect(result.success).toBe(true);
    const log = await events();
    expect(
      log
        .filter((e: { type: string }) => e.type === 'click')
        .map((e: { detail: number; ctrl: boolean }) => [e.detail, e.ctrl])
    ).toEqual([
      [1, true],
      [2, true],
    ]);
    expect(log.filter((e: { type: string }) => e.type === 'dblclick')).toHaveLength(1);
    const down = log.find((e: { type: string }) => e.type === 'mousedown');
    const up = log.find((e: { type: string }) => e.type === 'mouseup');
    expect(up.at - down.at).toBeGreaterThanOrEqual(20);
    await page.click('#button');
    expect((await events()).filter((e: { type: string }) => e.type === 'click').at(-1).ctrl).toBe(
      false
    );
  });

  it('uses the declared right mouse button', async () => {
    const result = await interaction.execute(
      instruction(
        create(ActionDefinitionSchema, {
          type: ActionType.CLICK,
          params: {
            case: 'click',
            value: create(ClickParamsSchema, { selector: '#button', button: MouseButton.RIGHT }),
          },
        })
      ),
      context
    );
    expect(result.success).toBe(true);
    expect(
      (await events())
        .filter((e: { type: string }) => e.type === 'contextmenu')
        .map((e: { button: number }) => e.button)
    ).toEqual([2]);
  });

  it('applies Control-A and releases Control after keyboard failure', async () => {
    await page.focus('#input');
    const action = create(ActionDefinitionSchema, {
      type: ActionType.KEYBOARD,
      params: {
        case: 'keyboard',
        value: create(KeyboardParamsSchema, { key: 'a', modifiers: [KeyboardModifier.CTRL] }),
      },
    });
    expect((await keyboard.execute(instruction(action), context)).success).toBe(true);
    expect(
      await page
        .locator('#input')
        .evaluate((element: HTMLInputElement) => [element.selectionStart, element.selectionEnd])
    ).toEqual([0, 8]);
    action.params = {
      case: 'keyboard',
      value: create(KeyboardParamsSchema, {
        key: 'NotARealKey',
        modifiers: [KeyboardModifier.CTRL],
      }),
    };
    expect((await keyboard.execute(instruction(action), context)).success).toBe(false);
    await page.keyboard.press('x');
    expect(
      (await events())
        .filter((e: { type: string; key: string }) => e.type === 'keydown' && e.key === 'x')
        .at(-1).ctrl
    ).toBe(false);
  });

  it('keeps an explicitly held modifier through a temporary chord', async () => {
    await page.focus('#input');
    const key = (value: string, action: KeyAction, modifiers: KeyboardModifier[] = []) =>
      instruction(
        create(ActionDefinitionSchema, {
          type: ActionType.KEYBOARD,
          params: {
            case: 'keyboard',
            value: create(KeyboardParamsSchema, { key: value, action, modifiers }),
          },
        })
      );
    expect((await keyboard.execute(key('Control', KeyAction.DOWN), context)).success).toBe(true);
    expect(
      (await keyboard.execute(key('a', KeyAction.PRESS, [KeyboardModifier.CTRL]), context)).success
    ).toBe(true);
    await page.keyboard.press('x');
    expect(
      (await events())
        .filter((e: { type: string; key: string }) => e.type === 'keydown' && e.key === 'x')
        .at(-1).ctrl
    ).toBe(true);
    expect((await keyboard.execute(key('Control', KeyAction.UP), context)).success).toBe(true);
  });

  it('appends when requested, replaces with empty input, and submits once', async () => {
    const input = (value: string, clearFirst: boolean, submit = false) =>
      instruction(
        create(ActionDefinitionSchema, {
          type: ActionType.INPUT,
          params: {
            case: 'input',
            value: create(InputParamsSchema, {
              selector: '#input',
              value,
              clearFirst,
              submit,
              delayMs: 5,
            }),
          },
        })
      );
    expect((await interaction.execute(input('-suffix', false), context)).success).toBe(true);
    expect(await page.inputValue('#input')).toBe('original-suffix');
    expect((await interaction.execute(input('', true, true), context)).success).toBe(true);
    expect(await page.inputValue('#input')).toBe('');
    expect((await events()).filter((e: { type: string }) => e.type === 'submit')).toHaveLength(1);
  });

  it('scrolls the target element and keeps omitted axes during relative updates', async () => {
    const scroll = new ScrollHandler();
    const first = instruction(
      create(ActionDefinitionSchema, {
        type: ActionType.SCROLL,
        params: {
          case: 'scroll',
          value: create(ScrollParamsSchema, { selector: '#pane', x: 200, y: 300 }),
        },
      })
    );
    const firstResult = await scroll.execute(first, context);
    expect(firstResult.error).toBeUndefined();
    expect(firstResult.success).toBe(true);
    const read = () =>
      page.locator('#pane').evaluate((element) => [element.scrollLeft, element.scrollTop]);
    expect(await read()).toEqual([200, 300]);
    const next = instruction(
      create(ActionDefinitionSchema, {
        type: ActionType.SCROLL,
        params: {
          case: 'scroll',
          value: create(ScrollParamsSchema, { selector: '#pane', deltaY: 50 }),
        },
      })
    );
    expect((await scroll.execute(next, context)).success).toBe(true);
    expect(await read()).toEqual([200, 350]);
    expect(await page.evaluate(() => [window.scrollX, window.scrollY])).toEqual([0, 0]);
  });
  it.each(['smooth', 'stepped'] as const)(
    'reaches the exact bounded element destination with %s scrolling',
    async (style) => {
      if (style === 'stepped')
        Object.assign(browserContext, {
          [BEHAVIOR_SETTINGS_KEY]: {
            scroll_style: 'stepped',
            scroll_speed_min: 500,
            scroll_speed_max: 500,
            click_delay_min: 0,
            click_delay_max: 0,
            micro_pause_enabled: false,
          },
        });
      context.config.execution.defaultTimeoutMs = 3000;
      const action = create(ActionDefinitionSchema, {
        type: ActionType.SCROLL,
        params: {
          case: 'scroll',
          value: create(ScrollParamsSchema, {
            selector: '#pane',
            x: 99999,
            y: 99999,
            behavior: style === 'smooth' ? ScrollBehavior.SMOOTH : undefined,
          }),
        },
      });
      const result = await new ScrollHandler().execute(instruction(action), context);
      expect(result.error).toBeUndefined();
      expect(result.success).toBe(true);
      expect(await page.locator('#pane').evaluate((e) => [e.scrollLeft, e.scrollTop])).toEqual([
        1220, 900,
      ]);
    }
  );

  it('updates viewport deltas without resetting the other axis', async () => {
    await page.evaluate(() => window.scrollTo(100, 200));
    const action = create(ActionDefinitionSchema, {
      type: ActionType.SCROLL,
      params: { case: 'scroll', value: create(ScrollParamsSchema, { deltaY: 75 }) },
    });
    const result = await new ScrollHandler().execute(instruction(action), context);
    expect(result.error).toBeUndefined();
    expect(result.success).toBe(true);
    expect(await page.evaluate(() => [window.scrollX, window.scrollY])).toEqual([100, 275]);
  });

  it('appends after the whole multiline value', async () => {
    const action = create(ActionDefinitionSchema, {
      type: ActionType.INPUT,
      params: {
        case: 'input',
        value: create(InputParamsSchema, {
          selector: '#multiline',
          value: '-suffix',
          clearFirst: false,
        }),
      },
    });
    const result = await interaction.execute(instruction(action), context);
    expect(result.error).toBeUndefined();
    expect(await page.inputValue('#multiline')).toBe('one\ntwo-suffix');
  });
  // [REQ:BAS-RH-J03] The parent fixture receives a document-specific effect
  // marker; response metadata is not the action oracle.
  it('frame-switch makes later public instructions affect only the selected document', async () => {
    await page.evaluate(() => {
      (window as unknown as { frameEffects: string[] }).frameEffects = [];
      window.addEventListener('message', (event: MessageEvent<{ fixtureFrame?: unknown }>) => {
        if (typeof event.data.fixtureFrame === 'string') {
          (window as unknown as { frameEffects: string[] }).frameEffects.push(
            event.data.fixtureFrame
          );
        }
      });
      for (const id of ['left', 'right']) {
        const frame = document.createElement('iframe');
        frame.id = id;
        frame.srcdoc = `<button id="button" onclick="parent.postMessage({fixtureFrame:'${id}'},'*')">Frame ${id}</button>`;
        document.body.prepend(frame);
      }
    });
    await page.frameLocator('#left').locator('#button').waitFor();
    await page.frameLocator('#right').locator('#button').waitFor();
    const config = createTestConfig({ execution: { defaultTimeoutMs: 1000 } });
    const manager = new SessionManager(config);
    const session = createTestSessionState(browserOwner.browser, browserContext, page, {
      id: 'frame-effect-fixture',
      ownerExecutionId: 'owner',
      leaseId: 'lease',
      spec: { execution_id: 'owner', reuse_mode: 'fresh' },
      frameStack: [],
    });
    Reflect.set(manager, 'sessions', new Map([[session.id, session]]));
    const registry = new HandlerRegistry();
    for (const handler of [
      new FrameHandler(),
      interaction,
      keyboard,
      new ScrollHandler(),
      new WaitHandler(),
      new AssertionHandler(),
      new ExtractionHandler(),
      new SelectHandler(),
      new UploadHandler(),
      new TabHandler(),
    ])
      registry.register(handler);
    let sequence = 0;
    const run = async (action: ActionDefinition, expectedSuccess = true, expectedStatus = 200) => {
      const response = createMockHttpResponse();
      const operation = ++sequence;
      await handleSessionRun(
        createMockHttpRequest({
          body: {
            execution_id: 'owner',
            lease_id: 'lease',
            operation_sequence: operation,
            invocation_id: `frame-${operation}`,
            attempt: 1,
            instruction: {
              index: operation,
              nodeId: `frame-${operation}`,
              action: toJson(ActionDefinitionSchema, action),
            },
          },
        }),
        response,
        session.id,
        manager,
        registry,
        config,
        logger,
        metrics
      );
      expect(response.statusCode).toBe(expectedStatus);
      if (expectedStatus !== 200) return response.getJSON();
      const result = response.getJSON();
      if (expectedSuccess) expect(result.failure).toBeUndefined();
      expect({
        type: action.type,
        success: result.success ?? false,
        failure: result.failure,
      }).toMatchObject({ success: expectedSuccess });
      return response.getJSON();
    };
    const switchFrame = (action: FrameSwitchAction, selector?: string) =>
      run(
        create(ActionDefinitionSchema, {
          type: ActionType.FRAME_SWITCH,
          params: {
            case: 'frameSwitch',
            value: create(FrameSwitchParamsSchema, { action, selector, timeoutMs: 1000 }),
          },
        })
      );
    const click = () =>
      run(
        create(ActionDefinitionSchema, {
          type: ActionType.CLICK,
          params: {
            case: 'click',
            value: create(ClickParamsSchema, { selector: '#button', timeoutMs: 1000 }),
          },
        })
      );
    await switchFrame(FrameSwitchAction.ENTER, '#left');
    await click();
    expect({
      frames: await page.evaluate('window.frameEffects'),
      mainClicks: (await events()).filter((event: { type: string }) => event.type === 'click')
        .length,
    }).toEqual({ frames: ['left'], mainClicks: 0 });
    const left = session.frameStack[0];
    if (!left) throw new Error('Frame switch did not select the left frame');
    await left.evaluate(() => {
      document.body.insertAdjacentHTML(
        'beforeend',
        '<input id="input" value="child-original"><input id="file" type="file">' +
          '<select id="select"><option value="a">A</option><option value="b">B</option></select>' +
          '<p id="child-only">child sentinel</p><div id="pane" style="width:100px;height:50px;overflow:auto"><div style="height:400px">space</div></div>'
      );
      const nested = document.createElement('iframe');
      nested.id = 'nested';
      nested.srcdoc = `<button id="button" onclick="top.postMessage({fixtureFrame:'nested'},'*')">Nested</button>`;
      document.body.append(nested);
      (window as unknown as { childKeys: string[] }).childKeys = [];
      window.addEventListener('keydown', (event) =>
        (window as unknown as { childKeys: string[] }).childKeys.push(event.key)
      );
    });
    const typed = (type: string, params: Record<string, unknown>) => {
      const instruction = createTypedInstruction(type, params);
      if (!instruction.action) throw new Error(`Typed instruction ${type} has no action`);
      return run(instruction.action);
    };
    await typed('input', { selector: '#input', value: 'child' });
    await typed('focus', { selector: '#input' });
    await page.focus('#input'); // Physical keyboard must restore the selected document's focus.
    await run(
      create(ActionDefinitionSchema, {
        type: ActionType.KEYBOARD,
        params: { case: 'keyboard', value: create(KeyboardParamsSchema, { key: 'End' }) },
      })
    );
    await run(
      create(ActionDefinitionSchema, {
        type: ActionType.KEYBOARD,
        params: { case: 'keyboard', value: create(KeyboardParamsSchema, { key: 'x' }) },
      })
    );
    expect(await left.evaluate('window.childKeys')).toEqual(['End', 'x']);
    expect(await left.inputValue('#input')).toBe('child');
    expect(await page.inputValue('#input')).toBe('original');
    await typed('blur', { selector: '#input' });
    expect(await left.evaluate('document.activeElement.id')).not.toBe('input');
    await typed('wait', { selector: '#child-only', timeoutMs: 1000 });
    await typed('assert', { selector: '#child-only', mode: AssertionMode.EXISTS, timeoutMs: 1000 });
    await typed('extract', { selector: '#child-only', timeoutMs: 1000 });
    await typed('evaluate', { expression: 'window.childEvaluation=42' });
    expect(await left.evaluate('window.childEvaluation')).toBe(42);
    expect(await page.evaluate('window.childEvaluation')).toBeUndefined();
    await run(
      create(ActionDefinitionSchema, {
        type: ActionType.SELECT,
        params: {
          case: 'selectOption',
          value: create(SelectParamsSchema, {
            selector: '#select',
            selectBy: { case: 'value', value: 'b' },
          }),
        },
      })
    );
    expect(await left.inputValue('#select')).toBe('b');
    await run(
      create(ActionDefinitionSchema, {
        type: ActionType.SCROLL,
        params: {
          case: 'scroll',
          value: create(ScrollParamsSchema, { selector: '#pane', y: 100 }),
        },
      })
    );
    expect(await left.locator('#pane').evaluate((element) => element.scrollTop)).toBe(100);
    expect(await page.locator('#pane').evaluate((element) => element.scrollTop)).toBe(0);
    await typed('uploadfile', { selector: '#file', filePaths: [__filename] });
    expect(
      await left.locator('#file').evaluate((element: HTMLInputElement) => element.files?.length)
    ).toBe(1);
    await switchFrame(FrameSwitchAction.ENTER, '#nested');
    await click();
    await switchFrame(FrameSwitchAction.PARENT);
    await click();
    await switchFrame(FrameSwitchAction.ENTER, '#nested');
    await switchFrame(FrameSwitchAction.EXIT); // EXIT skips all ancestors.
    expect(session.frameStack).toHaveLength(0);
    await switchFrame(FrameSwitchAction.ENTER, '#right');
    await click();
    await switchFrame(FrameSwitchAction.EXIT);
    await click();
    expect(await page.evaluate('window.frameEffects')).toEqual(['left', 'nested', 'left', 'right']);
    expect(
      (await events()).filter((event: { type: string }) => event.type === 'click')
    ).toHaveLength(1);
    const ambiguous = await run(
      create(ActionDefinitionSchema, {
        type: ActionType.FRAME_SWITCH,
        params: {
          case: 'frameSwitch',
          value: create(FrameSwitchParamsSchema, {
            action: FrameSwitchAction.ENTER,
            frameUrl: 'about:srcdoc',
          }),
        },
      }),
      false
    );
    expect(ambiguous.failure.message).toMatch(/ambiguous/);
    expect(session.frameStack).toHaveLength(0);
    await switchFrame(FrameSwitchAction.ENTER, '#left');
    await run(
      create(ActionDefinitionSchema, {
        type: ActionType.TAB_SWITCH,
        params: {
          case: 'tabSwitch',
          value: create(TabSwitchParamsSchema, {
            action: TabSwitchAction.OPEN,
            url: `data:text/html,${encodeURIComponent(fixture)}`,
          }),
        },
      })
    );
    expect(session.frameStack).toHaveLength(0);
    expect(session.page).not.toBe(page);
    await click();
    expect(
      await session.page.evaluate("window.fixtureEvents.filter(e=>e.type==='click').length")
    ).toBe(1);
    expect(
      (await events()).filter((event: { type: string }) => event.type === 'click')
    ).toHaveLength(1);
    await run(
      create(ActionDefinitionSchema, {
        type: ActionType.TAB_SWITCH,
        params: {
          case: 'tabSwitch',
          value: create(TabSwitchParamsSchema, { action: TabSwitchAction.CLOSE }),
        },
      })
    );
    expect(session.page).toBe(page);
    expect(session.context.pages()).toEqual([page]);
    await switchFrame(FrameSwitchAction.ENTER, '#left');
    const detached = page.waitForEvent('framedetached', { predicate: (frame) => frame === left });
    await page.locator('#left').evaluate((element) => element.remove());
    await detached;
    const refused = await run(
      create(ActionDefinitionSchema, {
        type: ActionType.CLICK,
        params: { case: 'click', value: create(ClickParamsSchema, { selector: '#button' }) },
      }),
      false,
      403
    );
    expect(refused.error.message).toMatch(/Selected frame is detached/);
    expect(
      (await events()).filter((event: { type: string }) => event.type === 'click')
    ).toHaveLength(1);
    await switchFrame(FrameSwitchAction.EXIT);
  }, 20000);

  it('keeps storage, drag effects and repeated downloads in their selected document', async () => {
    const downloads: string[] = [];
    await browserContext.route('**/*', (route) => {
      const url = new URL(route.request().url());
      if (url.pathname === '/download')
        return route.fulfill({
          contentType: 'text/plain',
          headers: { 'content-disposition': `attachment; filename="${url.hostname}.txt"` },
          body: url.hostname,
        });
      const body =
        '<a id="download" href="/download">Download</a>' +
        '<div id="source" draggable="true" style="width:80px;height:30px">Drag</div>' +
        '<div id="target" style="width:80px;height:30px" ondragover="event.preventDefault()" ondrop="window.drops=(window.drops||0)+1">Drop</div>';
      return route.fulfill({
        contentType: 'text/html',
        body:
          body +
          (url.hostname === 'parent.test'
            ? '<iframe id="child" src="http://child.test/"></iframe>'
            : ''),
      });
    });
    await page.goto('http://parent.test/');
    const child = page.frames().find((frame) => frame.url() === 'http://child.test/');
    if (!child) throw new Error('Child frame did not load');
    context.frameStack = [child];
    const cookie = await new CookieStorageHandler().execute(
      instruction(
        create(ActionDefinitionSchema, {
          type: ActionType.COOKIE_STORAGE,
          params: {
            case: 'cookieStorage',
            value: create(CookieStorageParamsSchema, {
              operation: CookieOperation.SET,
              storageType: StorageType.LOCAL_STORAGE,
              key: 'fixture-key',
              value: 'child',
            }),
          },
        })
      ),
      context
    );
    expect(cookie.success).toBe(true);
    expect(await child.evaluate('localStorage.getItem("fixture-key")')).toBe('child');
    expect(await page.evaluate('localStorage.getItem("fixture-key")')).toBeNull();
    const drag = await new GestureHandler().execute(
      instruction(
        create(ActionDefinitionSchema, {
          type: ActionType.DRAG_DROP,
          params: {
            case: 'dragDrop',
            value: create(DragDropParamsSchema, {
              sourceSelector: '#source',
              targetSelector: '#target',
              timeoutMs: 1000,
            }),
          },
        })
      ),
      context
    );
    expect(drag.error).toBeUndefined();
    expect(drag.success).toBe(true);
    expect(await child.evaluate('window.drops')).toBe(1);
    expect(await page.evaluate('window.drops')).toBeUndefined();
    const download = new DownloadHandler();
    const action = instruction(
      create(ActionDefinitionSchema, {
        type: ActionType.DOWNLOAD,
        params: {
          case: 'download',
          value: create(DownloadParamsSchema, { selector: '#download', timeoutMs: 1000 }),
        },
      })
    );
    try {
      for (const host of ['child.test', 'parent.test']) {
        if (host === 'parent.test') context.frameStack.length = 0;
        const result = await download.execute(action, context);
        expect(result.error).toBeUndefined();
        expect(result.success).toBe(true);
        const data = result.extracted_data as { download_path: string; filename: string };
        downloads.push(data.download_path);
        expect(data.filename).toBe(`${host}.txt`);
        expect(await readFile(data.download_path, 'utf8')).toBe(host);
      }
      expect(new Set(downloads).size).toBe(2);
    } finally {
      await Promise.all([...new Set(downloads)].map((path) => rm(path, { force: true })));
      await cleanupSession(context.sessionId);
    }
  });

  it('[REQ:BAS-RH-J07] close keeps a completed click uncertain while denying retry admission', async () => {
    const startedAt = performance.now();
    const config = createTestConfig();
    let release!: () => void;
    let entered!: () => void;
    const settling = new Promise<void>((resolve) => {
      entered = resolve;
    });
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    const manager = new SessionManager(config, undefined, {
      onInstructionEnd: async () => {
        entered();
        await gate;
      },
    });
    const session = createTestSessionState(browserOwner.browser, browserContext, page, {
      id: 'browser-admission-fixture',
      ownerExecutionId: 'fixture-execution',
      leaseId: 'fixture-lease',
      spec: { execution_id: 'fixture-execution', reuse_mode: 'fresh' },
    });
    Reflect.set(manager, 'sessions', new Map([[session.id, session]]));
    const registry = new HandlerRegistry();
    registry.register(interaction);
    const action = toJson(
      ActionDefinitionSchema,
      create(ActionDefinitionSchema, {
        type: ActionType.CLICK,
        params: { case: 'click', value: create(ClickParamsSchema, { selector: '#button' }) },
      })
    );
    const run = (index: number) => {
      const res = createMockHttpResponse();
      const done = handleSessionRun(
        createMockHttpRequest({
          body: {
            execution_id: 'fixture-execution',
            lease_id: 'fixture-lease',
            operation_sequence: index + 1,
            invocation_id: `visit-${index}`,
            attempt: 1,
            instruction: { index, nodeId: `click-${index}`, action },
          },
        }),
        res,
        session.id,
        manager,
        registry,
        config,
        logger,
        metrics
      );
      return { res, done };
    };
    const first = run(0);
    let closeSettled = false;
    let closeStartedAt = 0;
    let closing: Promise<unknown> | undefined;
    try {
      await Promise.race([
        settling,
        first.done.then(() => {
          throw new Error('First click completed before its settlement gate');
        }),
      ]);
      await manager.startSession(session.spec);
      const competing = run(1);
      await competing.done;
      expect(competing.res.statusCode).toBe(409);
      const observedClicks = (await events()).filter((e: { type: string }) => e.type === 'click');
      expect(observedClicks).toHaveLength(1);
      closeStartedAt = performance.now();
      closing = manager.closeSession(session.id).then((result) => {
        closeSettled = true;
        return result;
      });
      await Promise.resolve();
      expect(closeSettled).toBe(false);
      const resourcesBeforeClose = manager.getSessionCount();
      expect(resourcesBeforeClose).toBe(1);
      release();
      await first.done;
      await closing;
      expect(first.res.statusCode).toBe(200);
      expect(first.res.getJSON().failure.code).toBe('INSTRUCTION_OUTCOME_UNCERTAIN');
      expect(first.res.getJSON().failure.retryable).not.toBe(true);
      expect(closeSettled).toBe(true);
      expect(manager.getSessionCount()).toBe(0);
      expect(observedClicks).toHaveLength(1);
      const observationsPath = process.env.BAS_J07_OBSERVATIONS?.trim();
      if (observationsPath) {
        const cleanupMs = performance.now() - closeStartedAt;
        const observation = {
          case: 'retriedStart',
          observation: {
            ownerTest: 'close keeps a completed click uncertain while denying retry admission',
            observed: true,
            passed: true,
            externalEffects: observedClicks.length,
            terminalStatus: 'failed',
            liveResourcesBeforeClose: resourcesBeforeClose,
            liveResourcesAfterClose: manager.getSessionCount(),
            inputStoppedMs: closeStartedAt - startedAt,
            cleanupMs,
            recoveryMs: 0,
            uncertainEffect: first.res.getJSON().failure.code === 'INSTRUCTION_OUTCOME_UNCERTAIN',
            retryAdmitted: competing.res.statusCode !== 409,
          },
        };
        await appendFile(observationsPath, `${JSON.stringify(observation)}\n`, { mode: 0o600 });
      }
    } finally {
      release();
      await first.done;
      await closing;
    }
  }, 15000);

  it('[REQ:BAS-RH-J07] close interrupts a pending browser wait and retains an uncertain receipt', async () => {
    const manager = new SessionManager(createTestConfig());
    const session = createTestSessionState(browserOwner.browser, browserContext, page, {
      id: 'browser-close-pending-action',
      ownerExecutionId: 'fixture-execution',
      leaseId: 'fixture-lease',
      spec: { execution_id: 'fixture-execution', reuse_mode: 'fresh' },
      frameStack: [],
    });
    Reflect.set(manager, 'sessions', new Map([[session.id, session]]));
    const registry = new HandlerRegistry();
    registry.register(new WaitHandler());
    const action = toJson(
      ActionDefinitionSchema,
      create(ActionDefinitionSchema, {
        type: ActionType.WAIT,
        params: {
          case: 'wait',
          value: create(WaitParamsSchema, {
            waitFor: { case: 'selector', value: '#never-appears' },
            timeoutMs: 15000,
          }),
        },
      })
    );
    let waiting!: () => void;
    const waitStarted = new Promise<void>((resolve) => {
      waiting = resolve;
    });
    const originalWaitForSelector = page.waitForSelector.bind(page);
    const waitSpy = jest.spyOn(page, 'waitForSelector').mockImplementation((selector, options) => {
      waiting();
      return originalWaitForSelector(selector, options);
    });
    const response = createMockHttpResponse();
    const run = handleSessionRun(
      createMockHttpRequest({
        body: {
          execution_id: 'fixture-execution',
          lease_id: 'fixture-lease',
          operation_sequence: 1,
          invocation_id: 'pending-wait',
          attempt: 1,
          instruction: { index: 0, nodeId: 'wait-for-missing', action },
        },
      }),
      response,
      session.id,
      manager,
      registry,
      createTestConfig(),
      logger,
      metrics
    );
    let closing: Promise<unknown> | undefined;
    let recoveredSessionId: string | undefined;
    try {
      await waitStarted;
      expect(session.instructionInFlight).toBe(true);
      const closeStartedAt = performance.now();
      closing = manager.closeSession(session.id);
      expect(manager.canAcceptInstructions(session.id)).toBe(false);
      let deadline: NodeJS.Timeout | undefined;
      const closedPromptly = await Promise.race([
        closing.then(() => true),
        new Promise<boolean>((resolve) => {
          deadline = setTimeout(() => resolve(false), 4500);
        }),
      ]);
      if (deadline) clearTimeout(deadline);
      expect(closedPromptly).toBe(true);
      const closeElapsedMs = performance.now() - closeStartedAt;
      await run;
      expect(closeElapsedMs).toBeLessThan(1000);
      expect(response.statusCode).toBe(200);
      expect(response.getJSON().failure).toMatchObject({
        code: 'INSTRUCTION_OUTCOME_UNCERTAIN',
      });
      expect(response.getJSON().failure.retryable).not.toBe(true);
      expect(session.instructionInFlight).toBe(false);
      expect(manager.getSessionCount()).toBe(0);

      const recoveryStartedAt = performance.now();
      const recovered = await manager.startSession({
        execution_id: 'fixture-recovery',
        workflow_id: 'cancellation-recovery',
        base_url: 'about:blank',
        viewport: { width: 800, height: 600 },
        reuse_mode: 'fresh',
        required_capabilities: {},
      });
      recoveredSessionId = recovered.sessionId;
      expect(performance.now() - recoveryStartedAt).toBeLessThan(10000);
      expect(manager.getSessionCount()).toBe(1);
      await manager.closeSession(recovered.sessionId);
      recoveredSessionId = undefined;
      expect(manager.getSessionCount()).toBe(0);
    } finally {
      waitSpy.mockRestore();
      if (!page.isClosed()) await page.close();
      await run;
      await closing;
      if (recoveredSessionId) await manager.closeSession(recoveredSessionId).catch(() => undefined);
      await manager.shutdown();
    }
  }, 12000);

  it('only the current unreleased lease can execute or retrieve cached browser effects', async () => {
    const config = createTestConfig();
    const manager = new SessionManager(config);
    const session = createTestSessionState(browserOwner.browser, browserContext, page, {
      id: 'lease-effect-fixture',
      ownerExecutionId: 'owner-1',
      leaseId: 'lease-1',
      spec: { execution_id: 'owner-1', reuse_mode: 'fresh' },
      leaseReleasedAt: undefined,
    });
    Reflect.set(manager, 'sessions', new Map([[session.id, session]]));
    const registry = new HandlerRegistry();
    registry.register(interaction);
    const action = toJson(
      ActionDefinitionSchema,
      create(ActionDefinitionSchema, {
        type: ActionType.CLICK,
        params: { case: 'click', value: create(ClickParamsSchema, { selector: '#button' }) },
      })
    );
    const run = async (execution_id: string, lease_id: string, index: number, key: string) => {
      const response = createMockHttpResponse();
      await handleSessionRun(
        createMockHttpRequest({
          headers: { 'x-idempotency-key': `${lease_id}:${index + 1}` },
          body: {
            execution_id,
            lease_id,
            operation_sequence: index + 1,
            invocation_id: key,
            attempt: 1,
            instruction: { index, nodeId: `leased-click-${index}`, action },
          },
        }),
        response,
        session.id,
        manager,
        registry,
        config,
        logger,
        metrics
      );
      return response;
    };
    const count = async () =>
      (await events()).filter((event: { type: string }) => event.type === 'click').length;
    expect((await run('owner-1', 'lease-1', 0, 'first')).statusCode).toBe(200);
    expect(await count()).toBe(1);
    expect((await run('previous-owner', 'lease-1', 0, 'first')).statusCode).toBe(404);
    expect((await run('owner-1', 'previous-lease', 1, 'new')).statusCode).toBe(404);
    expect(await count()).toBe(1);
    expect(manager.releaseExecutionLease(session.id, 'owner-1', 'lease-1')).toBe(true);
    expect((await run('owner-1', 'lease-1', 1, 'released')).statusCode).toBe(404);
    expect(await count()).toBe(1);
    session.ownerExecutionId = 'owner-2';
    session.leaseId = 'lease-2';
    session.leaseReleasedAt = undefined;
    expect((await run('owner-1', 'lease-1', 0, 'first')).statusCode).toBe(404);
    expect((await run('owner-2', 'lease-2', 1, 'second')).statusCode).toBe(200);
    expect(await count()).toBe(2);
  }, 15000);

  it('repeats logical loop effects while retransmissions remain the same operation', async () => {
    const config = createTestConfig();
    const manager = new SessionManager(config);
    const session = createTestSessionState(browserOwner.browser, browserContext, page, {
      id: 'operation-effect-fixture',
      ownerExecutionId: 'owner',
      leaseId: 'lease',
      spec: { execution_id: 'owner', reuse_mode: 'fresh' },
    });
    Reflect.set(manager, 'sessions', new Map([[session.id, session]]));
    const registry = new HandlerRegistry();
    registry.register(interaction);
    const action = toJson(
      ActionDefinitionSchema,
      create(ActionDefinitionSchema, {
        type: ActionType.CLICK,
        params: { case: 'click', value: create(ClickParamsSchema, { selector: '#button' }) },
      })
    );
    const run = async (operation_sequence: number, invocation_id: string, index = 0) => {
      const response = createMockHttpResponse();
      await handleSessionRun(
        createMockHttpRequest({
          body: {
            execution_id: 'owner',
            lease_id: 'lease',
            operation_sequence,
            invocation_id,
            attempt: 1,
            instruction: { index, nodeId: 'same-loop-node', action },
          },
        }),
        response,
        session.id,
        manager,
        registry,
        config,
        logger,
        metrics
      );
      return response;
    };
    const count = async () =>
      (await events()).filter((event: { type: string }) => event.type === 'click').length;
    expect((await run(1, 'iteration-one')).statusCode).toBe(200);
    const second = await run(2, 'iteration-two');
    expect(second.statusCode).toBe(200);
    expect(await count()).toBe(2);
    const replay = await run(2, 'iteration-two');
    expect(replay.statusCode).toBe(200);
    expect(replay.getJSON()).toEqual(second.getJSON());
    expect(await count()).toBe(2);
    expect((await run(2, 'iteration-two', 1)).statusCode).toBe(409);
    expect(await count()).toBe(2);
  }, 15000);

  it.each(['handler', 'audio-decoration'] as const)(
    'retains uncertainty after a real click and %s failure',
    async (failureSite) => {
      const config = createTestConfig();
      const manager = new SessionManager(config);
      const session = createTestSessionState(browserOwner.browser, browserContext, page, {
        id: 'uncertain-effect-fixture',
        ownerExecutionId: 'owner',
        leaseId: 'lease',
        spec: { execution_id: 'owner', reuse_mode: 'fresh' },
      });
      Reflect.set(manager, 'sessions', new Map([[session.id, session]]));
      const registry = new HandlerRegistry();
      registry.register(interaction);
      await page.evaluate(
        "document.querySelector('#button').setAttribute('onclick', `console.error('diagnostic after effect')`)"
      );
      const originalExecute = interaction.execute.bind(interaction);
      const attached: CDPSession[] = [];
      const attach = browserContext.newCDPSession.bind(browserContext);
      const attachSpy = jest
        .spyOn(browserContext, 'newCDPSession')
        .mockImplementation(async (target) => {
          const cdp = await attach(target);
          attached.push(cdp);
          return cdp;
        });
      const executeSpy = jest.spyOn(interaction, 'execute');
      if (failureSite === 'handler')
        executeSpy.mockImplementationOnce(async (...args) => {
          await originalExecute(...args);

          throw new Error('failure after click');
        });
      else
        session.audioPlaybackFailure = () => {
          throw new Error('decoration after click');
        };
      const action = toJson(
        ActionDefinitionSchema,
        create(ActionDefinitionSchema, {
          type: ActionType.CLICK,
          params: { case: 'click', value: create(ClickParamsSchema, { selector: '#button' }) },
        })
      );
      const run = async () => {
        const response = createMockHttpResponse();
        await handleSessionRun(
          createMockHttpRequest({
            body: {
              execution_id: 'owner',
              lease_id: 'lease',
              operation_sequence: 1,
              invocation_id: 'uncertain-visit',
              attempt: 2,
              instruction: { index: 0, nodeId: 'uncertain-node', action },
            },
          }),
          response,
          session.id,
          manager,
          registry,
          config,
          logger,
          metrics
        );
        return response;
      };
      try {
        const first = await run();
        const repeated = await run();
        expect(first.statusCode).toBe(200);
        expect(first.getJSON().failure.code).toBe('INSTRUCTION_OUTCOME_UNCERTAIN');
        expect(first.getJSON().failure.retryable).not.toBe(true);
        expect(first.getJSON().attempt).toBe(2);
        expect(first.getJSON().notes).toMatchObject({
          invocation_id: 'uncertain-visit',
          operation_sequence: '1',
        });
        expect(repeated.getJSON()).toEqual(first.getJSON());
        expect(
          (await events()).filter((event: { type: string }) => event.type === 'click')
        ).toHaveLength(1);
        expect(executeSpy).toHaveBeenCalledTimes(1);
        expect(attached).toHaveLength(1);
        const attachedSession = attached[0];
        if (!attachedSession) throw new Error('Expected a captured CDP session');
        await expect(attachedSession.send('Runtime.evaluate', { expression: '1' })).rejects.toThrow();
        if (failureSite === 'handler') {
          expect(first.getJSON().consoleLogs).toEqual(
            expect.arrayContaining([expect.objectContaining({ text: 'diagnostic after effect' })])
          );
          expect(first.getJSON().dom_html).toContain('Event target');
          expect(
            Buffer.from(first.getJSON().screenshot_base64, 'base64').subarray(1, 4).toString()
          ).toBe('PNG');
        }
      } finally {
        executeSpy.mockRestore();
        attachSpy.mockRestore();
      }
    },
    15000
  );
});

// [REQ:BAS-RH-J03] Evaluate through the installed SDK with its default runtime fix.
describe.each([false, true])('native frame contexts (site isolation: %s)', (isolated) => {
  itWithBrowser('preserves document identity through concurrency, nested frames and navigation', {
      headless: true,
      args: isolated ? ['--site-per-process'] : [],
    }, async (browser) => {
      const context = await browser.newContext();
      await context.route('**/*', (route) => {
        const url = new URL(route.request().url());
        if (url.pathname === '/worker.js') {
          return route.fulfill({ contentType: 'text/javascript', body: 'self.answer=42' });
        }
        const body =
          url.pathname === '/root'
            ? '<iframe id="left" src="/child"></iframe><iframe id="right" src="/child"></iframe>' +
              '<iframe id="cross" src="http://child.test/child"></iframe>' +
              '<iframe id="opaque" sandbox="allow-scripts" src="http://opaque.test/child"></iframe>'
            : url.pathname === '/child'
              ? '<p>Child</p><iframe src="/leaf"></iframe>'
              : '<p>Leaf</p>';
        return route.fulfill({ contentType: 'text/html', body });
      });
      const page = await context.newPage();
      await page.goto('http://parent.test/root');
      const cross = page.frames().find((frame) => frame.url() === 'http://child.test/child');
      if (!cross) throw new Error('Cross-origin frame did not load');
      if (isolated) {
        const session = await context.newCDPSession(cross);
        expect((await session.send('Target.getTargetInfo')).targetInfo.type).toBe('iframe');
        await session.detach();
      }
      for (const frame of page.frames()) {
        const expected = frame.url();
        expect(
          await Promise.all(Array.from({ length: 3 }, () => frame.evaluate('location.href')))
        ).toEqual([expected, expected, expected]);
        expect(
          await frame.locator('html').evaluate((element) => element.ownerDocument.location.href)
        ).toBe(expected);
      }
      const leftElement = await page.$('#left');
      const rightElement = await page.$('#right');
      const left = await leftElement?.contentFrame();
      const right = await rightElement?.contentFrame();
      if (!left || !right) throw new Error('Nested frame did not load');
      await left.evaluate('window.localSentinel="left"');
      await right.evaluate('window.localSentinel="right"');
      expect(await left.evaluate('window.localSentinel')).toBe('left');
      expect(await right.evaluate('window.localSentinel')).toBe('right');
      for (const destination of ['http://parent.test/changed', 'http://child.test/changed']) {
        await left.goto(destination);
        expect(await left.evaluate('location.href')).toBe(destination);
      }
      const detached = page.waitForEvent('framedetached', {
        predicate: (frame) => frame === cross,
      });
      await page.locator('#cross').evaluate((element) => element.remove());
      await detached;
      await expect(cross.evaluate('location.href')).rejects.toThrow(/detached/);
      const workerCreated = page.waitForEvent('worker');
      await page.evaluate('window.worker=new Worker("/worker.js")');
      expect(await (await workerCreated).evaluate('self.answer')).toBe(42);
      expect(
        await page.evaluate(() => {
          let detected = false;
          const error = new Error();
          Object.defineProperty(error, 'stack', {
            get() {
              detected = true;
              return '';
            },
          });
          globalThis.console.debug(error);
          return detected;
        })
      ).toBe(false);
  });
});

// The patched SDK owns protocol discovery; simulate legal asynchronous delivery
// separately from the native browser matrix, without changing the installed SDK.
describe('SDK context acknowledgement', () => {
  it('keeps context discovery usable across fresh contexts and scriptless navigations', async () => {
    let effects = 0;
    const server = createServer((request, response) => {
      if (request.method === 'POST') {
        effects++;
        response.writeHead(204).end();
      } else {
        response
          .writeHead(200, { 'content-type': 'text/html' })
          .end('<title>Next document</title>');
      }
    });
    await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
    const { port } = server.address() as { port: number };
    try {
      await withBrowser({ headless: true }, async (browser) => {
      for (let trial = 0; trial < 20; trial++) {
        const context = await browser.newContext();
        try {
          const page = await context.newPage();
          await page.goto('data:text/html,<script>window.fixtureReady=true</script>');
          await page.goto(`http://127.0.0.1:${port}/first`);
          const error = await page
            .evaluate(
              `(async () => {
            await fetch('/effect', { method: 'POST' });
            location.href = '/next';
            await new Promise(() => {});
          })()`
            )
            .then(
              () => null,
              (error: Error) => error.message
            );
          expect({ trial, effects, error }).toEqual({
            trial,
            effects: trial + 1,
            error: expect.stringMatching(/Execution context was destroyed/),
          });
          await page.waitForURL(`http://127.0.0.1:${port}/next`);
          expect(await page.evaluate('document.title')).toBe('Next document');
        } finally {
          await context.close();
        }
      }
      });
    } finally {
      await Promise.all([
        new Promise<void>((resolve, reject) =>
          server.close((error) => (error ? reject(error) : resolve()))
        ),
      ]);
    }
  });

  it.each([false, true])(
    'joins only the matching delayed binding receipt (initially absent: %s)',
    async (initiallyAbsent) => {
      const requireModule = createRequire(__filename);
      const playwrightRoot = dirname(requireModule.resolve('rebrowser-playwright'));
      const coreRoot = dirname(requireModule.resolve('playwright-core', { paths: [playwrightRoot] }));
      type InternalCRSession = {
        prototype: {
          __re__getMainWorld: (this: unknown, params: { client: unknown; frameId: string; isWorker: boolean }) => Promise<number>;
        };
      };
      const { CRSession } = requireModule(join(coreRoot, 'lib/server/chromium/crConnection.js')) as unknown as {
        CRSession: InternalCRSession;
      };
      const client = new EventEmitter() as EventEmitter & {
        send: jest.Mock;
        _sendMayFail: jest.Mock;
      };
      let binding = '';
      let absent = initiallyAbsent;
      const payloads: string[] = [];
      client.send = jest.fn(
        (method: string, params: { name?: string; expression?: string }): Promise<{ result?: { value?: unknown } }> => {
          if (method === 'Runtime.addBinding') {
            if (!params.name) throw new Error('Expected a binding name');
            binding = params.name;
          }
          if (method === 'Runtime.evaluate') {
            const world: Record<string, unknown> = absent
              ? {}
              : {
                  [binding]: (payload: string): void => {
                    payloads.push(payload);
                    setImmediate((): void => {
                      client.emit('Runtime.bindingCalled', {
                        name: binding,
                        payload: 'wrong-receipt',
                        executionContextId: 999,
                      });
                      client.emit('Runtime.bindingCalled', {
                        name: binding,
                        payload,
                        executionContextId: 17,
                      });
                    });
                  },
                };
            absent = false;
            const value: unknown = new Script(params.expression ?? '').runInNewContext(world) as unknown;
            return Promise.resolve({ result: { value } });
          }
          return Promise.resolve({});
        }
      );
      client._sendMayFail = jest.fn().mockResolvedValue({});
      for (let discovery = 0; discovery < 2; discovery++) {
        await expect(
          CRSession.prototype.__re__getMainWorld.call(client, {
            client,
            frameId: 'fixture-worker',
            isWorker: true,
          })
        ).resolves.toBe(17);
      }
      expect(client.listenerCount('Runtime.bindingCalled')).toBe(0);
      const registrations = (client.send.mock.calls as Array<[string, { name?: string }]>).filter(
        ([method]) => method === 'Runtime.addBinding'
      );
      expect(registrations).toHaveLength(initiallyAbsent ? 3 : 2);
      expect(new Set(registrations.map(([, params]) => params.name)).size).toBe(1);
      expect(new Set(payloads).size).toBe(2);
      expect(client._sendMayFail).not.toHaveBeenCalledWith(
        'Runtime.removeBinding',
        expect.anything()
      );
    }
  );
});

// [REQ:BAS-RH-J22] SDK mutation must respect the existing capture queue.
describe('SDK viewport and screenshot ordering', () => {
  it.each([false, true])(
    'waits for an admitted capture (capture fails=%s) before applying viewport',
    async (fails) => {
      const requireModule = createRequire(__filename);
      const playwrightRoot = dirname(requireModule.resolve('rebrowser-playwright'));
      const coreRoot = dirname(requireModule.resolve('playwright-core', { paths: [playwrightRoot] }));
      type InternalPage = {
        prototype: {
          setViewportSize: (this: unknown, size: { width: number; height: number }) => Promise<unknown>;
        };
      };
      type InternalScreenshotter = new (page: unknown) => {
        _queue: { postTask: (task: () => Promise<void>) => Promise<unknown> };
      };
      const { Page: SDKPage } = requireModule(join(coreRoot, 'lib/server/page.js')) as unknown as { Page: InternalPage };
      const { Screenshotter } = requireModule(join(coreRoot, 'lib/server/screenshotter.js')) as unknown as { Screenshotter: InternalScreenshotter };
      let release!: () => void;
      let entered!: () => void;
      const held = new Promise<void>((resolve) => {
        release = resolve;
      });
      const admitted = new Promise<void>((resolve) => {
        entered = resolve;
      });
      const prior = { viewport: { width: 640, height: 480 }, screen: { width: 640, height: 480 } };
      const page: {
        _emulatedSize: typeof prior;
        _delegate: { updateEmulatedViewportSize: jest.Mock };
        _screenshotter?: InstanceType<InternalScreenshotter>;
      } = {
        _emulatedSize: prior,
        _delegate: { updateEmulatedViewportSize: jest.fn().mockResolvedValue(undefined) },
      };
      const screenshotter = new Screenshotter(page);
      page._screenshotter = screenshotter;
      const capture = screenshotter._queue
        .postTask(async (): Promise<void> => {
          entered();
          await held;
          if (fails) throw new Error('controlled screenshot failure');
        })
        .catch((error: Error) => error.message);
      await admitted;
      const resize = SDKPage.prototype.setViewportSize.call(page, { width: 800, height: 600 });
      try {
        await new Promise((resolve) => setImmediate(resolve));
        expect(page._delegate.updateEmulatedViewportSize).not.toHaveBeenCalled();
        expect(page._emulatedSize).toBe(prior);
      } finally {
        release();
        await capture;
        await resize;
      }
      expect(page._delegate.updateEmulatedViewportSize).toHaveBeenCalledTimes(1);
      expect(page._emulatedSize.viewport).toEqual({ width: 800, height: 600 });
    }
  );
});
