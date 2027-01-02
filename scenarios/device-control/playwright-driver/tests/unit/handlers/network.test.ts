import { create, type MessageInitShape } from '@bufbuild/protobuf';
import { EventEmitter } from 'node:events';
import type { Page } from 'playwright-core';
import {
  ActionDefinitionSchema,
  ActionType,
  NetworkMockOperation as Op,
  NetworkMockParamsSchema,
} from '../../../src/proto';
import { NetworkHandler } from '../../../src/handlers/network';
import { NetworkMocks } from '../../../src/session/network-mocks';
import type { SessionSpec } from '../../../src/types/session';

const definition: SessionSpec = {
  execution_id: 'e',
  workflow_id: 'w',
  viewport: { width: 640, height: 480 },
  reuse_mode: 'fresh',
};

type Options = MessageInitShape<typeof NetworkMockParamsSchema>;

type Invocation = ReturnType<NetworkHandler['execute']>;
type CDPCall = [method: string, input?: object];
function fixture(spec: SessionSpec = definition): {
  run: (operation: Op, urlPattern?: string, settings?: Options) => Invocation;
  request: (url?: string, method?: string) => Promise<CDPCall | undefined>;
  cdp: EventEmitter;
  createSession: () => Promise<EventEmitter>;
  send: jest.Mock<Promise<object>, CDPCall>;
  detach: jest.Mock<Promise<void>, []>;
  networkMocks: NetworkMocks | undefined;
} {
  const handler = new NetworkHandler();
  const networkMocks = NetworkMocks.forSession({ spec });
  const send = jest.fn<Promise<object>, CDPCall>((method: string, _input?: object) =>
    Promise.resolve(method === 'Page.getFrameTree' ? { frameTree: { frame: { id: 'main' } } } : {})
  );
  const detach = jest.fn(() => Promise.resolve());
  const cdp = Object.assign(new EventEmitter(), { send, detach });
  const createSession = jest.fn(() => Promise.resolve(cdp));
  const page = Object.assign(new EventEmitter(), {
    context: () => ({ newCDPSession: createSession }),
    url: () => 'https://example.test/fixture',
    isClosed: () => false,
  }) as unknown as Page;
  const run = (
    operation: Op,
    urlPattern = '**/api',
    settings: Options = {}
  ): ReturnType<NetworkHandler['execute']> =>
    handler.execute(
      {
        index: 0,
        nodeId: 'n',
        action: create(ActionDefinitionSchema, {
          type: ActionType.NETWORK_MOCK,
          params: { case: 'networkMock', value: { operation, urlPattern, ...settings } },
        }),
      },
      { page, networkMocks }
    );
  const request = async (
    url = 'https://example.test/api',
    method = 'GET'
  ): Promise<Parameters<typeof send> | undefined> => {
    send.mockClear();
    cdp.emit('Fetch.requestPaused', {
      requestId: 'req',
      frameId: 'main',
      request: { url, method, headers: {} },
    });
    await new Promise<void>((resolve) => setImmediate(resolve));
    return send.mock.calls.at(-1);
  };
  return { run, request, cdp, createSession, send, detach, networkMocks };
}

describe('NetworkHandler', () => {
  it('uses typed params, synthesizes JSON and returns no private pattern, headers or body', async () => {
    const { run, request } = fixture();
    const source = {
      method: 'post',
      body: '{"fixture":"private body"}',
      headers: { 'X-Test': 'private header' },
      statusCode: 201,
    };
    const result = await run(Op.MOCK, '**/api?key=private', source);
    expect(result).toEqual({
      success: true,
      extracted_data: { network: { operation: 'mock', method: 'POST', statusCode: 201 } },
    });
    expect(await request('https://example.test/api?key=private', 'POST')).toEqual([
      'Fetch.fulfillRequest',
      expect.objectContaining({
        responseCode: 201,
        body: Buffer.from(source.body).toString('base64'),
        responseHeaders: [
          { name: 'content-type', value: 'application/json' },
          { name: 'x-test', value: 'private header' },
          { name: 'cache-control', value: 'no-store' },
        ],
      }),
    ]);
  });

  it('matches a literal substring without treating dots as regular expressions', async () => {
    const { run, request } = fixture();
    expect(await run(Op.BLOCK, 'example.test/api')).toMatchObject({ success: true });
    expect((await request('https://example.test/api/child'))?.[0]).toBe('Fetch.failRequest');
    expect((await request('https://exampleXtest/api'))?.[0]).toBe('Fetch.continueRequest');
  });

  it('refuses a single star used as an HTTP origin before an intended mock can miss', async () => {
    const { run, request, createSession } = fixture();
    const path = '/api/v1/ai/generate';
    const invalid = await run(Op.MOCK, '*' + path, { method: 'POST' });
    expect(invalid.success).toBe(false);
    expect(invalid.error?.message).toContain('**/');
    expect(createSession).not.toHaveBeenCalled();
    expect(await run(Op.MOCK, '**' + path, { method: 'POST' })).toMatchObject({ success: true });
    expect((await request('http://127.0.0.1:4000' + path, 'POST'))?.[0]).toBe(
      'Fetch.fulfillRequest'
    );
  });

  it.each([
    ['**/folder/*', '/folder/file', true],
    ['**/folder/*', '/folder/sub/file', false],
    ['**/folder/**', '/folder/sub/file', true],
    ['**/*.{jpg,png}', '/a.png', true],
    ['**/*.{jpg,png}', '/a.gif', false],
    ['**/jobs?*', '/jobs?batch=one', true],
    ['**/jobs?*', '/jobsX', false],
    ['**/a*b*c*d*e*f', '/a'.repeat(1000), false],
  ] as const)(
    'matches URL glob %s case %# without interpreting arbitrary regular expressions',
    async (pattern, path, matched) => {
      const { run, request } = fixture();
      await run(Op.BLOCK, pattern);
      expect((await request('https://example.test' + path))?.[0]).toBe(
        matched ? 'Fetch.failRequest' : 'Fetch.continueRequest'
      );
    }
  );

  it('keeps personal and external contexts outside workflow interception', () => {
    expect(NetworkMocks.forSession({ spec: definition, externalTarget: true })).toBeUndefined();
    expect(
      NetworkMocks.forSession({ spec: { ...definition, browser_backend: 'installed' } })
    ).toBeUndefined();
    expect(
      NetworkMocks.forSession({
        spec: {
          ...definition,
          permission_profile: { effect: 'act', approval: 'none', profile_mode: 'user_attached' },
        },
      })
    ).toBeUndefined();
  });

  it('keeps one listener and detaches only the owner after its last rule', async () => {
    const { run, request, cdp, createSession, detach } = fixture();
    await run(Op.MOCK, '**/api', { method: 'GET' });
    await run(Op.BLOCK, '**/api', { method: 'POST' });
    expect(createSession).toHaveBeenCalledTimes(1);
    expect(cdp.listenerCount('Fetch.requestPaused')).toBe(1);
    expect(await run(Op.CLEAR, '**/api', { method: 'post' })).toMatchObject({
      extracted_data: { network: { clearedRouteCount: 1 } },
    });
    expect((await request())?.[0]).toBe('Fetch.fulfillRequest');
    expect(detach).not.toHaveBeenCalled();
    expect(await run(Op.CLEAR)).toMatchObject({
      extracted_data: { network: { clearedRouteCount: 1 } },
    });
    expect(await run(Op.CLEAR)).toMatchObject({
      extracted_data: { network: { clearedRouteCount: 0 } },
    });
    expect(detach).toHaveBeenCalledTimes(1);
    expect(cdp.listenerCount('Fetch.requestPaused')).toBe(0);
  });

  it.each([Op.MOCK, Op.BLOCK, Op.MODIFY_REQUEST, Op.MODIFY_RESPONSE])(
    'treats an identical operation %i as idempotent',
    async (operation) => {
      const { run, createSession } = fixture();
      expect(await run(operation, '**/api', { method: 'post' })).toMatchObject({ success: true });
      expect(await run(operation, '**/api', { method: 'POST' })).toMatchObject({
        success: true,
        extracted_data: { network: { idempotent: true } },
      });
      expect(createSession).toHaveBeenCalledTimes(1);
      expect(await run(Op.CLEAR)).toMatchObject({
        extracted_data: { network: { clearedRouteCount: 1 } },
      });
    }
  );

  it('never reports an altered fixture as a replay or silently replaces the first one', async () => {
    const { run, request } = fixture();
    await run(Op.MOCK, '**/api', { statusCode: 202 });
    expect(await run(Op.MOCK, '**/api', { statusCode: 500 })).toMatchObject({
      success: false,
      error: { retryable: false },
    });
    expect((await request())?.[1]).toMatchObject({ responseCode: 202 });
    await run(Op.CLEAR);
    await run(Op.MOCK, '**/api', { statusCode: 500 });
    expect((await request())?.[1]).toMatchObject({ responseCode: 500 });
  });

  it('declines a profile-denied request before any synthetic or real response', async () => {
    const { run, request } = fixture({
      ...definition,
      permission_profile: {
        effect: 'act',
        approval: 'none',
        control: true,
        url_allow: ['https://example.test/*'],
        url_deny: ['https://example.test/private*'],
      },
    });
    await run(Op.MOCK, '**/*');
    expect((await request())?.[0]).toBe('Fetch.fulfillRequest');
    expect((await request('https://example.test/private'))?.[0]).toBe('Fetch.failRequest');
    expect((await request('https://outside.test/api'))?.[0]).toBe('Fetch.failRequest');
  });

  it.each<Options>([
    { operation: Op.UNSPECIFIED },
    { operation: 999 as Op },
    { urlPattern: '' },
    { urlPattern: '   ' },
    { method: 'CONNECT' },
    { headers: { 'Set-Cookie': 'sensitive' } },
    { headers: { 'x-vrooli-test-lease-id': 'sensitive' } },
    { headers: { 'X-Test': 'a', 'x-test': 'b' } },
    { headers: { 'x-test': 'invalid\nvalue' } },
    { headers: { Location: 'private' } },
    { headers: { Authorization: 'private' } },
    { headers: { 'Content-Length': '1' } },
    { statusCode: 307 },
    { statusCode: 600 },
    { delayMs: -1 },
    { delayMs: 60001 },
  ])('rejects an invalid or reserved rule %# before touching the browser', async (options) => {
    const { run, createSession } = fixture();
    const result = await run(Op.MOCK, '**/api', options);
    expect(result).toMatchObject({
      success: false,
      error: { code: 'INVALID_OPERATION', retryable: false },
    });
    expect(JSON.stringify(result)).not.toMatch(/private|sensitive/);
    expect(createSession).not.toHaveBeenCalled();
  });

  it('bounds retained rules and bytes without evicting earlier behavior', async () => {
    const { run, createSession, request } = fixture();
    expect(await run(Op.MOCK, '**/large', { body: 'x'.repeat(5 * 1024 * 1024) })).toMatchObject({
      success: false,
    });
    expect(createSession).not.toHaveBeenCalled();
    for (let index = 0; index < 64; index++)
      expect(await run(Op.BLOCK, '**/' + index)).toMatchObject({ success: true });
    expect(await run(Op.BLOCK, '**/extra')).toMatchObject({ success: false });
    expect((await request('https://example.test/0'))?.[0]).toBe('Fetch.failRequest');
    await run(Op.CLEAR, '**/0');
    expect(await run(Op.BLOCK, '**/extra')).toMatchObject({ success: true });
  });

  it('removes a failed installation and suppresses browser error contents', async () => {
    const { run, cdp, send, detach } = fixture();
    send
      .mockResolvedValueOnce({ frameTree: { frame: { id: 'main' } } })
      .mockRejectedValueOnce(new Error('fixture-private'));
    const result = await run(Op.MOCK);
    expect(result).toMatchObject({ success: false });
    expect(JSON.stringify(result)).not.toContain('fixture-private');
    expect(detach).toHaveBeenCalledTimes(1);
    expect(cdp.listenerCount('Fetch.requestPaused')).toBe(0);
    expect(await run(Op.MOCK)).toMatchObject({ success: true });
  });

  it('keeps a failed teardown inert and retryable', async () => {
    const { run, request, detach, networkMocks } = fixture();
    await run(Op.MOCK);
    detach.mockRejectedValueOnce(new Error('fixture-private'));
    const result = await run(Op.CLEAR);
    expect(result).toMatchObject({ success: false });
    expect(JSON.stringify(result)).not.toContain('fixture-private');
    expect((await request())?.[0]).toBe('Fetch.failRequest');
    await networkMocks?.close();
    expect(detach).toHaveBeenCalledTimes(2);
    expect(await run(Op.MOCK)).toMatchObject({ success: false });
  });
});
