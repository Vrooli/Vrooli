import { streamRecordingEntry } from '../../../src/routes/record-mode/callback-streaming';
import { create } from '@bufbuild/protobuf';
import { TimelineEntrySchema } from '../../../src/proto/recording';
import { createNavigateTimelineEntry } from '../../../src/proto/recording';
import { initRecordingBuffer, bufferTimelineEntry, getTimelineEntries, acknowledgeTimelineEntries, removeRecordingBuffer } from '../../../src/recording';
import { handleRecordTraverse, handleRecordNavigate, handleRecordReload, handleRecordGoBack, handleRecordGoForward, handleRecordActions, handleRecordActionsAck, handleRecordStop } from '../../../src/routes/record-mode';
import { handleRecordNavigationState, handleRecordNavigationStack } from '../../../src/routes/record-mode/recording-navigation';
import * as frameCache from '../../../src/session/frame-cache';
import * as pages from '../../../src/routes/record-mode/recording-pages';
import { createMockHttpRequest, createMockHttpResponse, createTestConfig } from '../../helpers';
import { SessionManager } from '../../../src/session/manager';
import { enqueuePageMutation } from '../../../src/session/live-input';
import type { Page } from 'playwright-core';
import { DriverPageBindings } from '../../../src/session/page-bindings';

const mockHistoryCDP = { send: jest.fn(() => Promise.resolve({ currentIndex: 0, entries: [{ id: 1, url: 'https://example.com', title: 'Example' }] })), detach: jest.fn(() => Promise.resolve()) };

type NavigationHistory = { currentIndex: number; entries: Array<{ id: number; url: string; title: string }> };
type NavigationPage = { context: () => { newCDPSession: jest.Mock }; goto: jest.Mock; reload: jest.Mock; goBack: jest.Mock; goForward: jest.Mock; url: jest.Mock<string, []>; title: jest.Mock; screenshot: jest.Mock };
type RecordOperation = 'navigate' | 'reload' | 'go-back' | 'go-forward';
type NavigationFixture = { id: string; page: NavigationPage; session: { page: NavigationPage; pageBindings: DriverPageBindings; phase: string; ownerExecutionId: string; leaseId: string; leaseReleasedAt: Date | undefined }; manager: SessionManager; call: (operation: RecordOperation, body?: Record<string, unknown>) => { response: ReturnType<typeof createMockHttpResponse>; pending: Promise<void> }; read: (stack?: boolean, query?: Record<string, string>) => Promise<ReturnType<typeof createMockHttpResponse>>; history: NavigationHistory; cdp: { send: jest.Mock; detach: jest.Mock }; attach: jest.Mock };

// Minimal session manager stub to avoid spinning up Playwright
const mockPage = {
  context: (): { newCDPSession: () => Promise<typeof mockHistoryCDP> } => ({ newCDPSession: () => Promise.resolve(mockHistoryCDP) }),
  on: jest.fn(),
  goto: jest.fn().mockResolvedValue(undefined),
  screenshot: jest.fn().mockResolvedValue(Buffer.from('image-bytes')),
  url: jest.fn().mockReturnValue('https://example.com'),
  title: jest.fn().mockResolvedValue('Example'),
};
const mockReadSession = { phase: 'ready', createdAt: new Date(), instructionCount: 0, page: mockPage } as unknown as ReturnType<SessionManager['getSession']>;
const mockSessionManager: Pick<SessionManager, 'getSession' | 'getSessionForLease'> = {
  getSession: () => mockReadSession,
  getSessionForLease: () => mockReadSession,
};

describe('recording navigation ownership and browser history [REQ:BAS-RH-J17] [REQ:BAS-RH-J04]', () => {
  const handlers = { navigate: handleRecordNavigate, reload: handleRecordReload, 'go-back': handleRecordGoBack, 'go-forward': handleRecordGoForward };
  const methods = { navigate: 'goto', reload: 'reload', 'go-back': 'goBack', 'go-forward': 'goForward' } as const;
  type Operation = RecordOperation;
  const operations = Object.keys(handlers) as Operation[];
  const config = createTestConfig({ history: { callbackUrl: '', thumbnailEnabled: false } });
  let clearCache: jest.SpyInstance, historyCallback: jest.SpyInstance;
  beforeEach(() => {
    clearCache = jest.spyOn(frameCache, 'clearFrameCache');
    historyCallback = jest.spyOn(pages, 'emitHistoryCallback');
  });
  afterEach(() => jest.restoreAllMocks());

  function fixture(operation: Operation = 'navigate'): NavigationFixture {
    const id = `navigation-${operation}`;
    // Browser-created entries exist before any recording navigation command.
    const history: NavigationHistory = { currentIndex: operation === 'go-forward' ? 0 : 1, entries: [
      { id: 11, url: 'https://a.test', title: '' }, { id: 12, url: 'https://b.test', title: '' },
    ] };
    const cdp = {
      send: jest.fn((_method: string) => Promise.resolve(structuredClone(history))),
      detach: jest.fn(() => Promise.resolve()),
    };
    const attach = jest.fn(() => Promise.resolve(cdp));
    const page = {
      context: (): { newCDPSession: jest.Mock } => ({ newCDPSession: attach }),
      goto: jest.fn((next: string) => {
        history.entries.splice(history.currentIndex + 1, Infinity, { id: 13, url: next, title: '' });
        history.currentIndex++; return Promise.resolve({});
      }),
      reload: jest.fn(() => Promise.resolve({})),
      goBack: jest.fn((): Promise<object | null> => { history.currentIndex--; return Promise.resolve(null); }),
      goForward: jest.fn((): Promise<object | null> => { history.currentIndex++; return Promise.resolve(null); }),
      url: (): string => history.entries[history.currentIndex].url,
      title: jest.fn(() => Promise.resolve('fixture title')),
      screenshot: jest.fn(() => Promise.resolve(Buffer.from('fixture screenshot'))),
    };
    const pageBindings = new DriverPageBindings(); pageBindings.register(page as unknown as Page, 'original-driver-page');
    const session = { page, pageBindings, context: { pages: () => [page] }, phase: 'ready', ownerExecutionId: 'owner', leaseId: 'lease', leaseReleasedAt: undefined as Date | undefined };
    const activity = jest.fn();
    const manager = {
      getSession: (): typeof session => { activity(); return session; }, peekSession: (): typeof session => session,
      getSessionForLease: SessionManager.prototype.getSessionForLease,
      updateActivity: activity,
    } as unknown as SessionManager;
    const call = (op: Operation, body: Record<string, unknown> = {}): ReturnType<NavigationFixture['call']> => {
      const response = createMockHttpResponse();
      const pending = handlers[op](createMockHttpRequest({ method: 'POST', body: { execution_id: 'owner', lease_id: 'lease', url: 'https://c.test', ...body } }), response, id, manager, config);
      return { response, pending };
    };
    const read = async (stack = false, query: Record<string, string> = {}): Promise<ReturnType<typeof createMockHttpResponse>> => {
      const response = createMockHttpResponse();
      const search = new URLSearchParams({ execution_id: 'owner', lease_id: 'lease', expected_page_id: session.pageBindings.getId(session.page as unknown as Page) ?? '', ...query }).toString();
      await (stack ? handleRecordNavigationStack : handleRecordNavigationState)(createMockHttpRequest({url: `/session/${id}/record/navigation-${stack ? 'stack' : 'state'}?${search}`}), response, id, manager, config);
      return response;
    };
    return { id, page, session, manager, call, read, history, cdp, attach };
  }

  it('jumps to a specific duplicate URL and rejects a stale entry without navigating', async () => {
    const f = fixture();
    f.history.entries.push({ ...f.history.entries[0], id: 13 });
    f.history.currentIndex = 2;
    Object.assign(f.page, { waitForNavigation: jest.fn().mockResolvedValue(null) });
    f.cdp.send.mockImplementation((method: string, params?: {entryId: number}) => {
      if (method === 'Page.navigateToHistoryEntry') {
        f.history.currentIndex = f.history.entries.findIndex(entry => entry.id === params?.entryId);
      }
      return Promise.resolve(structuredClone(f.history));
    });
    const traverse = async (entry_id: string): Promise<number> => {
      const response = createMockHttpResponse();
      await handleRecordTraverse(createMockHttpRequest({ method: 'POST', body: { execution_id: 'owner', lease_id: 'lease', entry_id } }), response, f.id, f.manager, config);
      return response.statusCode;
    };
    expect(await traverse('11')).toBe(200);
    expect(f.history.currentIndex).toBe(0);
    expect(await traverse('999')).toBe(409);
    expect(f.history.currentIndex).toBe(0);
    expect(f.page.goto).not.toHaveBeenCalled();
    expect(f.page.goBack).not.toHaveBeenCalled();
  });

  it('commits a workspace reload once without waiting for a CDP history attachment', async () => {
    const operation = 'reload';
    const f = fixture(operation);
    Object.assign(f.session, { spec: { labels: { purpose: 'managed-browser-target' } } });
    f.cdp.send.mockRejectedValue(new Error('Page.getNavigationHistory: Not attached to an active page'));
    const call = f.call(operation, { wait_until: 'commit' });
    await call.pending;
    expect(call.response.statusCode).toBe(200);
    expect(call.response.getJSON()).toMatchObject({
      session_id: f.id, driver_page_id: 'original-driver-page', url: f.page.url(),
      title: '', can_go_back: false, can_go_forward: false,
    });
    expect(f.page[methods[operation]]).toHaveBeenCalledTimes(1);
    expect(f.attach).not.toHaveBeenCalled();
    expect(f.page.title).not.toHaveBeenCalled();
    expect(historyCallback).not.toHaveBeenCalled();
  });

  it('reopens a retained target when Chromium cannot attach history to a network error page', async () => {
    const f = fixture();
    Object.assign(f.session, { spec: { labels: { purpose: 'managed-browser-target' } } });
    f.cdp.send.mockRejectedValue(new Error('Page.getNavigationHistory: Not attached to an active page'));
    const response = await f.read();
    expect(response.statusCode).toBe(200);
    expect(response.getJSON()).toMatchObject({
      session_id: f.id, url: 'https://b.test', title: 'fixture title',
    });
    expect(f.attach).not.toHaveBeenCalled();
    expect((await f.read(false, { expected_page_id: 'other' })).statusCode).toBe(409);
    expect(f.page.goto).not.toHaveBeenCalled();
  });

  it('checks input URL and page ownership without renderer or history work', async () => {
    const f = fixture();
    const title = jest.spyOn(f.session.page, 'title');
    expect((await f.read(false, { url_only: 'true' })).getJSON()).toMatchObject({ url: 'https://b.test', title: '' });
    expect((await f.read(false, { url_only: 'true', expected_page_id: 'other' })).statusCode).toBe(409);
    expect(title).not.toHaveBeenCalled();
    expect(f.attach).not.toHaveBeenCalled();
  });

  it('permits current-page observation without reading or exposing the history stack', async () => {
    const f = fixture();
    Object.assign(f.session, {
      createdAt: new Date(), instructionCount: 0,
      spec: { permission_profile: { view: true, effect: 'observe', approval: 'none', url_allow: ['https://b.test/*'] } },
    });
    const result = await f.read();
    expect(result.statusCode).toBe(200);
    expect(result.getJSON()).toEqual({
      session_id: f.id, url: 'https://b.test', title: 'fixture title', can_go_back: false, can_go_forward: false,
    });
    expect((await f.read(true)).statusCode).toBe(403);
    f.history.currentIndex = 0;
    expect((await f.read()).statusCode).toBe(403);
    expect(f.attach).not.toHaveBeenCalled();
  });

  function deferred(): { promise: Promise<void>; resolve: () => void } {
    let resolve!: () => void;
    const promise = new Promise<void>(done => { resolve = done; });
    return { promise, resolve };
  }

  it('returns a managed target commit without capturing a recording thumbnail or waiting for DOM metadata', async () => {
    const f = fixture();
    Object.assign(f.session, { spec: { labels: { purpose: 'managed-browser-target' } } });
    const response = createMockHttpResponse();
    const request = createMockHttpRequest({ method: 'POST', body: {
      execution_id: 'owner', lease_id: 'lease', expected_page_id: 'original-driver-page',
      url: 'https://c.test', wait_until: 'commit',
    } });
    f.cdp.send.mockRejectedValue(new Error('Page.getNavigationHistory: Not attached to an active page'));
    await handleRecordNavigate(request, response, f.id, f.manager, createTestConfig({
      history: { callbackUrl: 'https://callback.test', thumbnailEnabled: true },
    }));
    expect(response.statusCode).toBe(200);
    expect(response.getJSON()).toMatchObject({ url: 'https://c.test', can_go_back: false, can_go_forward: false });
    expect(f.page.goto).toHaveBeenCalledTimes(1);
    expect(f.attach).not.toHaveBeenCalled();
    expect(f.page.title).not.toHaveBeenCalled();
    expect(f.page.screenshot).not.toHaveBeenCalled();
    expect(historyCallback).not.toHaveBeenCalled();
  });

  describe.each(operations)('%s', operation => {
    it('carries the loaded document icon before recording callbacks exist', async () => {
      const f = fixture(operation);
      Object.assign(f.page, {evaluate: jest.fn().mockResolvedValue('https://fixture.test/custom.svg')});
      const call = f.call(operation);
      await call.pending;
      expect(call.response.statusCode).toBe(200);
      expect(call.response.getJSON().favicon_url).toBe('https://fixture.test/custom.svg');
    });

    it('rejects a tab switch while the command body is being admitted', async () => {
      const f = fixture(operation);
      const call = f.call(operation, { expected_page_id: 'original-driver-page' });
      f.session.page = { ...f.page };
      f.session.pageBindings.register(f.session.page as unknown as Page, 'new-driver-page');
      await call.pending;
      expect(call.response.statusCode).toBe(409);
      expect(f.page[methods[operation]]).not.toHaveBeenCalled();
      expect(f.attach).not.toHaveBeenCalled();
    });

    it.each(['old-driver-page', '', 123, null])('rejects page precondition %s before any effects', async expectedPage => {
      const f = fixture(operation), before = structuredClone(f.history);
      const call = f.call(operation, { expected_page_id: expectedPage });
      await call.pending;
      expect(call.response.statusCode).toBe(409);
      expect(f.page[methods[operation]]).not.toHaveBeenCalled();
      expect(f.manager.updateActivity).not.toHaveBeenCalled();
      expect(f.attach).not.toHaveBeenCalled();
      expect(f.history).toEqual(before);
    });

    it('preserves an explicit matching page precondition', async () => {
      const f = fixture(operation);
      const call = f.call(operation, { expected_page_id: 'original-driver-page' });
      await call.pending;
      expect(call.response.statusCode).toBe(200);
      expect(f.page[methods[operation]]).toHaveBeenCalledTimes(1);
      expect(call.response.getJSON().driver_page_id).toBe('original-driver-page');
    });

    it.each(['missing', 'stale', 'released', 'closing', 'body handoff'])('rejects %s ownership before browser or history effects', async kind => {
      const f = fixture(operation), before = structuredClone(f.history);
      if (kind === 'released') f.session.leaseReleasedAt = new Date();
      if (kind === 'closing') f.session.phase = 'closing';
      const body = kind === 'missing' ? { execution_id: undefined, lease_id: undefined }
        : kind === 'stale' ? { execution_id: 'old', lease_id: 'old' } : {};
      const call = f.call(operation, body);
      if (kind === 'body handoff') f.session.leaseId = 'replacement';
      await call.pending;
      expect(call.response.statusCode).toBe(kind === 'missing' ? 400 : 404);
      expect(f.page[methods[operation]]).not.toHaveBeenCalled();
      expect(f.manager.updateActivity).not.toHaveBeenCalled();
      expect(f.attach).not.toHaveBeenCalled();
      expect(f.history).toEqual(before);
    });

    it('rejects an unregistered browser page before effects', async () => {
      const f = fixture(operation);
      f.session.pageBindings.remove(f.page as unknown as Page);
      const call = f.call(operation); await call.pending;
      expect(call.response.statusCode).toBe(500);
      expect(f.page[methods[operation]]).not.toHaveBeenCalled();
      expect(f.attach).not.toHaveBeenCalled();
    });

    it.each(['lease during navigation', 'page during navigation', 'page registration during navigation', 'lease during title'])('does not publish completion after %s changes', async kind => {
      const f = fixture(operation), entered = deferred(), proceed = deferred();
      const method = kind.endsWith('title') ? 'title' : methods[operation];
      if (method === 'title') f.page.title.mockImplementationOnce(async () => { entered.resolve(); await proceed.promise; return 'late title'; });
      else f.page[method].mockImplementationOnce(async () => { entered.resolve(); await proceed.promise; return {}; });
      try {
        const call = f.call(operation, { capture: true });
        await entered.promise;
        if (kind.startsWith('page registration')) {
          f.session.pageBindings.remove(f.page as unknown as Page);
          f.session.pageBindings.register(f.page as unknown as Page, 'replacement-page');
        }
        else if (kind.startsWith('page')) f.session.page = { ...f.page };
        else f.session.leaseId = 'replacement';
        proceed.resolve(); await call.pending;
        expect(call.response.statusCode).toBe(404);
        expect(f.page.screenshot).not.toHaveBeenCalled();
        expect(clearCache).toHaveBeenCalledWith(f.id);
        expect(historyCallback).not.toHaveBeenCalled();
      } finally { proceed.resolve(); }
    });

    it.each(['attachment', 'query', 'detach'])('detaches history and rejects ownership lost during %s', async stage => {
      const f = fixture(operation), entered = deferred(), proceed = deferred();
      if (stage === 'attachment') f.attach.mockImplementationOnce(async () => { entered.resolve(); await proceed.promise; return f.cdp; });
      else if (stage === 'query') f.cdp.send.mockImplementationOnce(async () => { entered.resolve(); await proceed.promise; return structuredClone(f.history); });
      else f.cdp.detach.mockImplementationOnce(async () => { entered.resolve(); await proceed.promise; });
      try {
        const call = f.call(operation);
        await entered.promise; f.session.leaseId = 'replacement'; proceed.resolve(); await call.pending;
        expect(call.response.statusCode).toBe(404);
        expect(f.cdp.detach).toHaveBeenCalledTimes(1);
        if (operation === 'navigate' || operation === 'reload') expect(clearCache).toHaveBeenCalledWith(f.id);
        else expect(clearCache).not.toHaveBeenCalled();
        expect(historyCallback).not.toHaveBeenCalled();
        if (operation.startsWith('go-')) expect(f.page[methods[operation]]).not.toHaveBeenCalled();
      } finally { proceed.resolve(); }
    });

    it('preserves owned wait options and reports actual browser history including null responses', async () => {
      const f = fixture(operation);
      const call = f.call(operation, { wait_until: 'domcontentloaded', timeout_ms: 1234, capture: operation === 'navigate' });
      await call.pending;
      expect(call.response.statusCode).toBe(200);
      const args = operation === 'navigate' ? ['https://c.test', { waitUntil: 'domcontentloaded', timeout: 1234 }] : [{ waitUntil: 'domcontentloaded', timeout: 1234 }];
      expect(f.page[methods[operation]]).toHaveBeenCalledWith(...args);
      expect(call.response.getJSON()).toMatchObject({ session_id: f.id, driver_page_id: 'original-driver-page', url: f.page.url(), title: 'fixture title', can_go_back: operation !== 'go-back', can_go_forward: operation === 'go-back' });
      expect(f.manager.updateActivity).toHaveBeenCalledTimes(1);
      expect(f.cdp.send).toHaveBeenCalledWith('Page.getNavigationHistory');
      expect(f.cdp.detach.mock.calls.length).toBe(f.attach.mock.calls.length);
      if (operation === 'navigate') expect(call.response.getJSON().screenshot).toBe(`data:image/jpeg;base64,${Buffer.from('fixture screenshot').toString('base64')}`);
    });
  });

  it('retires the frame epoch before a same-URL reload starts [REQ:BAS-RH-J22]', async () => {
    const f = fixture('reload');
    const entered = deferred();
    const proceed = deferred();
    f.page.reload.mockImplementationOnce(async () => {
      entered.resolve();
      await proceed.promise;
      return {};
    });
    const call = f.call('reload');
    try {
      await entered.promise;
      expect(clearCache).toHaveBeenCalledWith(f.id);
      proceed.resolve();
      await call.pending;
      expect(call.response.statusCode).toBe(200);
    } finally {
      proceed.resolve();
    }
  });

  it('waits behind an admitted page mutation before navigating [REQ:BAS-RH-J17]', async () => {
    const f = fixture('reload');
    const entered = deferred();
    const proceed = deferred();
    const pendingMutation = enqueuePageMutation(f.page as unknown as Page, async () => {
      entered.resolve();
      await proceed.promise;
    });
    await entered.promise;

    const admitted = deferred();
    f.manager.updateActivity = jest.fn(() => admitted.resolve()) as typeof f.manager.updateActivity;
    const call = f.call('reload');
    await admitted.promise;
    await new Promise<void>(resolve => setImmediate(resolve));
    expect(f.page.reload).not.toHaveBeenCalled();

    proceed.resolve();
    await pendingMutation;
    await call.pending;
    expect(call.response.statusCode).toBe(200);
    expect(f.page.reload).toHaveBeenCalledTimes(1);
  });

  it.each(['go-back', 'go-forward'] as const)('rejects %s when the browser did not move', async operation => {
    const f = fixture(operation), before = structuredClone(f.history);
    f.page[methods[operation]].mockResolvedValueOnce(null);
    const call = f.call(operation); await call.pending;
    expect(call.response.statusCode).toBe(400);
    expect(f.history).toEqual(before);
    expect(clearCache).toHaveBeenCalledWith(f.id);
    expect(f.cdp.detach).toHaveBeenCalledTimes(2);
  });

  it.each(['go-back', 'go-forward'] as const)('rejects %s beyond browser bounds without another navigation', async operation => {
    const f = fixture(operation);
    const valid = f.call(operation); await valid.pending;
    expect(valid.response.statusCode).toBe(200);
    const before = structuredClone(f.history);
    const rejected = f.call(operation); await rejected.pending;
    expect(rejected.response.statusCode).toBe(400);
    expect(f.page[methods[operation]]).toHaveBeenCalledTimes(1);
    expect(f.history).toEqual(before);
  });

  it('recognizes distinct same-URL entries without inferring movement from the URL', async () => {
    const f = fixture('go-back');
    f.history.entries[1].url = f.history.entries[0].url;
    const call = f.call('go-back'); await call.pending;
    expect(call.response.statusCode).toBe(200);
    expect(call.response.getJSON()).toMatchObject({ can_go_back: false, can_go_forward: true });
  });

  it('reads untitled browser-created entries and the newly selected tab without a parallel map', async () => {
    const f = fixture();
    expect((await f.read(true)).getJSON()).toEqual({ session_id: f.id, back_stack: [{ entry_id: '11', url: 'https://a.test', title: '' }], current: { entry_id: '12', url: 'https://b.test', title: '' }, forward_stack: [] });
    const tab = fixture('go-forward');
    f.session.page = tab.page;
    f.session.pageBindings.register(tab.page as unknown as Page, 'selected-driver-page');
    expect((await f.read()).getJSON()).toMatchObject({ url: 'https://a.test', can_go_back: false, can_go_forward: true });
    expect((await f.read(true)).getJSON()).toMatchObject({ back_stack: [], current: { url: 'https://a.test' }, forward_stack: [{ url: 'https://b.test', title: '' }] });
    expect(f.attach).toHaveBeenCalledTimes(1);
    expect(tab.cdp.detach).toHaveBeenCalledTimes(2);
  });

  it.each([false, true])('rejects a page replacement during history read (stack=%s)', async stack => {
    const f = fixture();
    f.cdp.send.mockImplementationOnce(() => { f.session.page = { ...f.page }; return Promise.resolve(structuredClone(f.history)); });
    const response = await f.read(stack);
    expect(response.statusCode).toBe(404);
    expect(f.cdp.detach).toHaveBeenCalledTimes(1);
  });

  describe.each([false, true])('history read admission, stack=%s', stack => {
    it.each(['missing lease', 'stale lease', 'released', 'closing', 'stale page'])('rejects %s before reading browser data', async kind => {
      const f = fixture();
      if (kind === 'released') f.session.leaseReleasedAt = new Date();
      if (kind === 'closing') f.session.phase = 'closing';
      const query = kind === 'missing lease' ? {execution_id: '', lease_id: ''}
        : kind === 'stale lease' ? {lease_id: 'old'}
        : kind === 'stale page' ? {expected_page_id: 'old-page'} : {};
      const response = await f.read(stack, query);
      expect(response.statusCode).toBe(kind === 'missing lease' ? 400 : kind === 'stale page' ? 409 : 404);
      expect(f.page.title).not.toHaveBeenCalled();
      expect(f.attach).not.toHaveBeenCalled();
      expect(f.manager.updateActivity).not.toHaveBeenCalled();
    });
    it('discards a lease handoff during the CDP read and detaches', async () => {
      const f = fixture();
      f.cdp.send.mockImplementationOnce(() => { f.session.leaseId = 'replacement'; return Promise.resolve(structuredClone(f.history)); });
      const response = await f.read(stack);
      expect(response.statusCode).toBe(404);
      expect(response.getJSON().url).toBeUndefined();
      expect(response.getJSON().current).toBeUndefined();
      expect(f.cdp.detach).toHaveBeenCalledTimes(1);
    });
  });

  it('detaches even when the browser history query fails', async () => {
    const f = fixture('go-back');
    f.cdp.send.mockRejectedValueOnce(new Error('history query failed'));
    const call = f.call('go-back'); await call.pending;
    expect(call.response.statusCode).toBe(500);
    expect(f.cdp.detach).toHaveBeenCalledTimes(1);
    expect(f.page.goBack).not.toHaveBeenCalled();
  });
});

describe('Record Mode Routes', () => {
  const config = createTestConfig();

  afterEach(() => {
    jest.clearAllMocks();
  });

  it('handles navigate requests without crashing when parsing body', async () => {
    const sessionId = 'session-123';
    const pageBindings = new DriverPageBindings(); pageBindings.register(mockPage as unknown as Page, 'original-driver-page');
    const session = { phase: 'ready', page: mockPage, pageBindings };
    const manager = { ...mockSessionManager, getSessionForLease: () => session, updateActivity: jest.fn() } as unknown as SessionManager;

    const mockReq = createMockHttpRequest({
      method: 'POST',
      url: `/session/${sessionId}/record/navigate`,
      body: { execution_id: 'owner', lease_id: 'lease', url: 'https://example.com', capture: true },
    });
    const mockRes = createMockHttpResponse();

    await handleRecordNavigate(mockReq, mockRes, sessionId, manager, config);

    expect(mockRes.statusCode).toBe(200);
    const payload = mockRes.getJSON();
    expect(payload.url).toBe('https://example.com');
    expect(payload.screenshot).toContain('data:image/jpeg;base64,');
    expect(mockPage.goto).toHaveBeenCalledWith('https://example.com', { waitUntil: 'load', timeout: config.execution.navigationTimeoutMs });
  });
  it('retains distinct same-sequence observations across navigation until each exact ID is acknowledged', async () => {
    const sessionId = 'same-tick-navigation';
    const pageBindings = new DriverPageBindings(); pageBindings.register(mockPage as unknown as Page, 'original-driver-page');
    const session = { phase: 'ready', page: mockPage, pageBindings };
    const manager = { ...mockSessionManager, getSessionForLease: () => session, updateActivity: jest.fn() } as unknown as SessionManager;
    const first = create(TimelineEntrySchema, { id: 'same-tick-a', sequenceNum: 7 });
    const second = create(TimelineEntrySchema, { id: 'same-tick-b', sequenceNum: 7 });
    initRecordingBuffer(sessionId);
    bufferTimelineEntry(sessionId, first);
    bufferTimelineEntry(sessionId, second);
    try {
      const response = createMockHttpResponse();
      await handleRecordNavigate(createMockHttpRequest({
        method: 'POST', url: `/session/${sessionId}/record/navigate`,
        body: { execution_id: 'owner', lease_id: 'lease', url: 'https://example.com', capture: false },
      }), response, sessionId, manager, config);

      expect(response.statusCode).toBe(200);
      expect(getTimelineEntries(sessionId).map(entry => entry.id)).toEqual(['same-tick-a', 'same-tick-b']);
      acknowledgeTimelineEntries(sessionId, [first.id], true);
      expect(getTimelineEntries(sessionId).map(entry => entry.id)).toEqual(['same-tick-b']);
    } finally {
      acknowledgeTimelineEntries(sessionId, getTimelineEntries(sessionId).map(entry => entry.id), true);
      removeRecordingBuffer(sessionId);
    }
  });
  it('requires an explicit acknowledgement after non-destructive reads', async () => {
    const sessionId = 'pull-actions';
    const pageBindings = new DriverPageBindings(); pageBindings.register(mockPage as unknown as Page, 'original-driver-page');
    const session = { phase: 'ready', page: mockPage, pageBindings };
    const manager = { ...mockSessionManager, getSessionForLease: jest.fn(() => session), updateActivity: jest.fn() } as unknown as SessionManager;
    const body = { execution_id: 'owner', lease_id: 'lease', entry_ids: ['pending'] };
    initRecordingBuffer(sessionId);
    bufferTimelineEntry(sessionId, create(TimelineEntrySchema, { id: 'pending', sequenceNum: 0 }));
    try {
      const read = (query = ''): ReturnType<typeof createMockHttpResponse> => {
        const res = createMockHttpResponse();
        handleRecordActions(createMockHttpRequest({ url: `/session/${sessionId}/record/actions${query}`, headers: { 'x-bas-execution-id': 'owner', 'x-bas-session-lease-id': 'lease' } }), res, sessionId, mockSessionManager as SessionManager);
        return res;
      };
      expect(read().getJSON().count).toBe(1);
      expect(read('?clear=true').statusCode).toBeGreaterThanOrEqual(400);
      expect(read().getJSON().count).toBe(1);
      const ack = createMockHttpResponse();
      await handleRecordActionsAck(createMockHttpRequest({ method: 'POST', body }), ack, sessionId, manager, config);
      expect(ack.statusCode).toBe(200);
      expect(ack.getJSON().entry_ids).toEqual(['pending']);
      expect(read().getJSON().count).toBe(0);
      const retry = createMockHttpResponse();
      await handleRecordActionsAck(createMockHttpRequest({ method: 'POST', body }), retry, sessionId, manager, config);
      expect(retry.statusCode).toBe(200);
      expect(manager.getSessionForLease).toHaveBeenCalledWith(sessionId, 'owner', 'lease');
    } finally {
      acknowledgeTimelineEntries(sessionId, getTimelineEntries(sessionId).map((entry) => entry.id));
      removeRecordingBuffer(sessionId);
    }
  });

  it('denies returning recorded history with an out-of-scope navigation URL', () => {
    const sessionId = 'history-scope-deny';
    const session = { phase: 'ready', createdAt: new Date(), instructionCount: 0, page: { url: () => 'https://allowed.example/app' }, spec: { permission_profile: {
      effect: 'observe', approval: 'none', view: true, control: false, history_read: true, url_allow: ['https://allowed.example/*'],
    } } };
    const manager = { getSessionForLease: () => session } as unknown as SessionManager;
    initRecordingBuffer(sessionId);
    bufferTimelineEntry(sessionId, createNavigateTimelineEntry('https://outside.example/path', { sessionId, sequenceNum: 1 }));
    const res = createMockHttpResponse();
    try {
      handleRecordActions(createMockHttpRequest({ url: `/session/${sessionId}/record/actions`, headers: { 'x-bas-execution-id': 'owner', 'x-bas-session-lease-id': 'lease' } }), res, sessionId, manager);
      expect(res.statusCode).toBe(403);
      expect(res.getJSON().error.code).toBe('BROWSER_PERMISSION_DENIED');
    } finally {
      acknowledgeTimelineEntries(sessionId, getTimelineEntries(sessionId).map(entry => entry.id), true);
      removeRecordingBuffer(sessionId);
    }
  });

  it.each([
    [503, { status: 'ok', entry_id: 'delivery' }],
    [200, { status: 'ok', entry_id: 'another-observation' }],
    [200, { status: 'ok' }],
  ])('requires the callback to acknowledge this exact observation (%s)', async (status, receipt) => {
    const entry = create(TimelineEntrySchema, { id: 'delivery' });
    const fetch = jest.spyOn(globalThis, 'fetch');
    try {
      fetch.mockImplementation(() => Promise.resolve(new Response(JSON.stringify(receipt), { status })));
      await expect(streamRecordingEntry('http://fixture.test/commit', entry)).rejects.toThrow();
      fetch.mockImplementation(() => Promise.resolve(new Response(JSON.stringify({ status: 'ok', entry_id: entry.id }), { status: 200 })));
      await expect(streamRecordingEntry('http://fixture.test/commit', entry)).resolves.toBeUndefined();
      expect(fetch).toHaveBeenCalledTimes(2);
    } finally { fetch.mockRestore(); }
  });

  it('returns the retained terminal receipt when stop is retried', async () => {
    const stoppedAt = '2026-09-22T00:00:00.000Z';
    const stop = jest.fn();
    const session = {
      phase: 'ready', page: mockPage,
      pipelineManager: {
        isRecording: (): boolean => false, getRecordingId: (): string => 'recording', getGeneration: (): number => 1,
        getRecordingData: (): { actionCount: number; stoppedAt: string } => ({ actionCount: 7, stoppedAt }), stopRecording: stop,
      },
    };
    const manager = { getSession: () => session, getSessionForLease: () => session, updateActivity: jest.fn(), setSessionPhase: jest.fn() } as unknown as SessionManager;
    const response = createMockHttpResponse();
    await handleRecordStop(createMockHttpRequest({ method: 'POST', body: { execution_id: 'owner', lease_id: 'lease' } }), response, 'stopped', manager);
    expect(response.statusCode).toBe(200);
    expect(response.getJSON()).toMatchObject({ action_count: 7, recording_id: 'recording', stopped_at: stoppedAt });
    expect(stop).not.toHaveBeenCalled();
  });

});
