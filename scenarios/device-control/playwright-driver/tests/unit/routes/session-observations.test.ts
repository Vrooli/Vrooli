import { handleSessionObservations } from '../../../src/routes/session-observations';
import {
  parseObservationModalities,
  projectCDPEvent,
  startPageObservations,
} from '../../../src/session/cdp-observations';
import type { SessionManager } from '../../../src/session';
import type { SessionState } from '../../../src/types/session';

function fixture(options: { url?: string; view?: boolean; allow?: string[]; phase?: string } = {}) {
  const session = {
    id: 'session-1',
    ownerExecutionId: 'owner-1',
    leaseId: 'lease-1',
    createdAt: new Date(),
    instructionCount: 0,
    phase: options.phase ?? 'ready',
    spec: {
      permission_profile: {
        effect: 'observe',
        approval: 'none',
        view: options.view ?? true,
        url_allow: options.allow ?? ['https://allowed.example/*'],
      },
    },
    page: {
      url: () => options.url ?? 'https://allowed.example/current',
      isClosed: () => false,
      context: () => ({ newCDPSession: async () => ({}) }),
      once: () => {},
      off: () => {},
    },
    pageBindings: { getId: () => 'page-1' },
  } as unknown as SessionState;
  const manager = {
    getSessionForLease: (sessionId: string, executionId: string, leaseId: string) => {
      if (sessionId !== 'session-1' || executionId !== 'owner-1' || leaseId !== 'lease-1')
        throw new Error('not found');
      return session;
    },
  } as unknown as SessionManager;
  const headers: Record<string, string> = {
    'x-bas-execution-id': 'owner-1',
    'x-bas-session-lease-id': 'lease-1',
  };
  const req = {
    headers,
    url: '/session/session-1/observations/stream?modality=console&modality=network',
  };
  const listeners = new Map<string, Array<() => void>>();
  const res = {
    statusCode: 200,
    headers: {} as Record<string, string>,
    chunks: [] as string[],
    body: '',
    writableEnded: false,
    destroyed: false,
    writableLength: 0,
    socket: { setTimeout: jest.fn() },
    setHeader(name: string, value: string) {
      this.headers[name] = value;
    },
    writeHead(status: number, headers: Record<string, string>) {
      this.statusCode = status;
      Object.assign(this.headers, headers);
    },
    flushHeaders() {},
    write(chunk: string) {
      this.chunks.push(chunk);
      this.body += chunk;
      return true;
    },
    end(body = '') {
      this.body += body;
      this.writableEnded = true;
      this.emit('close');
    },
    once(name: string, listener: () => void) {
      const list = listeners.get(name) ?? [];
      list.push(listener);
      listeners.set(name, list);
    },
    off(name: string, listener: () => void) {
      const list = listeners.get(name) ?? [];
      listeners.set(
        name,
        list.filter(candidate => candidate !== listener),
      );
    },
    emit(name: string) {
      for (const listener of listeners.get(name) ?? []) listener();
    },
  };
  return { req, res, manager, headers, session };
}

describe('CDP observation projection', () => {
  test('normalizes explicit modalities and rejects unknown selections', () => {
    expect(parseObservationModalities(['Console, network', 'console'])).toEqual(['console', 'network']);
    expect(() => parseObservationModalities([])).toThrow('modality must select');
    expect(() => parseObservationModalities(['cdp'])).toThrow('modality must select');
  });

  test('projects the same bounded console and network events as the Go observer', () => {
    expect(
      projectCDPEvent('Runtime.consoleAPICalled', {
        type: 'error',
        args: [{ type: 'string', value: 'boom' }, { type: 'number', value: 42 }],
      }),
    ).toEqual({ modality: 'console', kind: 'console', data: { type: 'error', values: ['boom', '42'] } });
    expect(
      projectCDPEvent('Runtime.exceptionThrown', {
        exceptionDetails: { text: 'Uncaught', url: 'https://a.test/x.js' },
      }),
    ).toEqual({
      modality: 'console',
      kind: 'exception',
      data: { text: 'Uncaught', url: 'https://a.test/x.js' },
    });
    expect(
      projectCDPEvent('Log.entryAdded', { entry: { level: 'warning', text: 'slow', url: 'https://a.test' } }),
    ).toEqual({ modality: 'console', kind: 'log', data: { level: 'warning', text: 'slow', url: 'https://a.test' } });
    expect(
      projectCDPEvent('Network.requestWillBeSent', {
        requestId: '7',
        type: 'XHR',
        request: { method: 'POST', url: 'https://a.test/api' },
      }),
    ).toEqual({
      modality: 'network',
      kind: 'request',
      data: { request_id: '7', method: 'POST', url: 'https://a.test/api', resource_type: 'XHR' },
    });
    expect(
      projectCDPEvent('Network.responseReceived', {
        requestId: '7',
        response: { status: 404, url: 'https://a.test/api', mimeType: 'text/plain' },
      }),
    ).toEqual({
      modality: 'network',
      kind: 'response',
      data: { request_id: '7', status: 404, url: 'https://a.test/api', mime_type: 'text/plain' },
    });
    expect(
      projectCDPEvent('Network.loadingFailed', { requestId: '7', errorText: 'net::ERR_FAILED', type: 'XHR' }),
    ).toEqual({
      modality: 'network',
      kind: 'failure',
      data: { request_id: '7', error_text: 'net::ERR_FAILED', resource_type: 'XHR' },
    });
    expect(projectCDPEvent('Page.frameNavigated', {})).toBeUndefined();
    expect(projectCDPEvent('', {})).toBeUndefined();
  });

  test('attaches a read-only CDP session, emits matching events and detaches on stop', async () => {
    const handlers = new Map<string, (params: unknown) => void>();
    const session = {
      on: (event: string, handler: (params: unknown) => void) => handlers.set(event, handler),
      send: jest.fn(async () => undefined),
      detach: jest.fn(async () => undefined),
    };
    const page = {
      context: () => ({ newCDPSession: async () => session }),
      isClosed: () => false,
      once: jest.fn(),
      off: jest.fn(),
    };
    const received: unknown[] = [];
    const ready = jest.fn();
    const handle = await startPageObservations(
      page as never,
      ['console', 'network'],
      observation => received.push(observation),
      { onReady: ready },
    );
    expect(ready).toHaveBeenCalledTimes(1);
    expect(session.send).toHaveBeenCalledWith('Runtime.enable');
    expect(session.send).toHaveBeenCalledWith('Log.enable');
    expect(session.send).toHaveBeenCalledWith('Network.enable');
    handlers.get('Runtime.consoleAPICalled')?.({
      type: 'log',
      args: [{ type: 'string', value: 'hello' }],
    });
    handlers.get('Network.requestWillBeSent')?.({
      requestId: '1',
      request: { method: 'GET', url: 'https://a.test/' },
    });
    expect(received).toHaveLength(2);
    await handle.stop();
    expect(session.detach).toHaveBeenCalledTimes(1);
    handlers.get('Runtime.consoleAPICalled')?.({
      type: 'log',
      args: [{ type: 'string', value: 'after-stop' }],
    });
    expect(received).toHaveLength(2);
  });
});

describe('handleSessionObservations', () => {
  test('refuses an unknown modality before streaming', async () => {
    const f = fixture();
    f.req.url = '/session/session-1/observations/stream?modality=cdp';
    await handleSessionObservations(f.req as never, f.res as never, 'session-1', f.manager);
    expect(f.res.statusCode).toBe(400);
    expect(f.res.body).toContain('INVALID_OBSERVATION_SELECTION');
  });

  test('requires a view-capable profile inside the allowed URL scope', async () => {
    const deniedView = fixture({ view: false });
    await handleSessionObservations(deniedView.req as never, deniedView.res as never, 'session-1', deniedView.manager);
    expect(deniedView.res.statusCode).toBe(403);

    const outside = fixture({ url: 'https://outside.example/private' });
    await handleSessionObservations(outside.req as never, outside.res as never, 'session-1', outside.manager);
    expect(outside.res.statusCode).toBe(403);
  });

  test('rejects a wrong lease without revealing the session', async () => {
    const f = fixture();
    f.headers['x-bas-session-lease-id'] = 'wrong-lease';
    await handleSessionObservations(f.req as never, f.res as never, 'session-1', f.manager);
    expect(f.res.statusCode).toBe(404);
    expect(f.res.body).toContain('session not found');
  });

  test('streams projected NDJSON events and stops on client disconnect', async () => {
    const f = fixture();
    await handleSessionObservations(f.req as never, f.res as never, 'session-1', f.manager, async (_page, modalities, emit, options) => {
      expect(modalities).toEqual(['console', 'network']);
      options.onReady?.();
      emit({ modality: 'console', kind: 'console', data: { type: 'log', values: ['streamed'] } });
      emit({ modality: 'network', kind: 'request', data: { method: 'GET', url: 'https://allowed.example/a' } });
      setImmediate(() => f.res.emit('close'));
      return { stop: async () => {} };
    });
    expect(f.res.statusCode).toBe(200);
    expect(f.res.headers['Content-Type']).toBe('application/x-ndjson');
    expect(f.res.chunks).toHaveLength(2);
    expect(JSON.parse(f.res.chunks[0]!)).toEqual({
      modality: 'console',
      kind: 'console',
      data: { type: 'log', values: ['streamed'] },
    });
    expect(f.res.body.endsWith('\n')).toBe(true);
  });
});
