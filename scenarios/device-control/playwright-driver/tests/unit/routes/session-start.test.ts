import { chromium } from 'playwright-core';
import { handleSessionStart } from '../../../src/routes/session-start';
import * as frameStreaming from '../../../src/frame-streaming';
import { SessionManager } from '../../../src/session/manager';
import {
  createMockHttpRequest,
  createMockHttpResponse,
  createTestConfig,
  createMockBrowser,
} from '../../helpers';

// Exercise the actual configured provider through the existing fixture seam.
let launchSpy: jest.SpiedFunction<typeof chromium.launch>;
beforeEach(() => {
  launchSpy = jest
    .spyOn(chromium, 'launch')
    .mockResolvedValue(createMockBrowser());
});
afterEach(() => launchSpy.mockRestore());

function readSession(response: ReturnType<typeof createMockHttpResponse>): Record<string, unknown> & { session_id: string; lease_id: string } {
  const { session_id, lease_id, ...rest } = response.getJSON();
  if (typeof session_id !== 'string' || !session_id || typeof lease_id !== 'string' || !lease_id) {
    throw new Error('Session start did not supply both session and lease identities');
  }
  return { ...rest, session_id, lease_id };
}

describe('Session Start Route', () => {
  let sessionManager: SessionManager;
  let config: ReturnType<typeof createTestConfig>;

  beforeEach(() => {
    config = createTestConfig();
    sessionManager = new SessionManager(config);
  });

  afterEach(async () => {
    await sessionManager.shutdown();
  });

  it('should create new session', async () => {
    const body = {
      execution_id: 'exec-123',
      workflow_id: 'workflow-123',
      session_options: {
        base_url: 'https://example.com',
        viewport: { width: 1280, height: 720 },
        reuse_mode: 'fresh',
        frame_scale: 'css',
        required_capabilities: {},
      },
    };

    const mockReq = createMockHttpRequest({ method: 'POST', url: '/session/start', body });
    const mockRes = createMockHttpResponse();

    await handleSessionStart(mockReq, mockRes, sessionManager, config);

    expect(mockRes.statusCode).toBe(200);
    const json = readSession(mockRes);
    expect(json.session_id).toBeDefined();
    expect(typeof json.session_id).toBe('string');
    expect(typeof json.lease_id).toBe('string');
    const created = sessionManager.peekSession(json.session_id);
    expect(json.active_page_id).toBe(created.pageBindings.getId(created.page));
    expect(typeof json.active_page_id).toBe('string');
    expect(json.last_instruction_sequence).toBe(0);
    // New response fields from signal improvements
    expect(json.phase).toBe('ready');
    expect(json.created_at).toBeDefined();
    // reused should be undefined for fresh sessions
    expect(json.reused).toBeUndefined();
  });

  it('rejects caller supplied browser executable path overrides', async () => {
    const startSession = jest.spyOn(sessionManager, 'startSession');
    const response = createMockHttpResponse();
    await handleSessionStart(createMockHttpRequest({
      body: {
        execution_id: 'caller-path-override',
        workflow_id: 'workflow',
        session_options: {
          viewport: { width: 1280, height: 720 },
          reuse_mode: 'fresh',
          frame_scale: 'css',
          browser_backend: 'installed',
          browser_executable_path: '/tmp/attacker-chrome',
        },
      },
    }), response, sessionManager, config);
    expect(response.statusCode).toBe(400);
    expect(response.getJSON()).toMatchObject({
      error: { message: expect.stringContaining('driver configuration') },
    });
    expect(startSession).not.toHaveBeenCalled();
  });

  it('returns the current operation highwater on a repeated start', async () => {
    const body = {
      execution_id: 'same-owner',
      workflow_id: 'workflow',
      session_options: {
        reuse_mode: 'fresh',
        viewport: { width: 1280, height: 720 },
        frame_scale: 'css' as const,
      },
    };
    const first = createMockHttpResponse();
    await handleSessionStart(createMockHttpRequest({ body }), first, sessionManager, config);
    const session = sessionManager.peekSession(readSession(first).session_id);
    session.lastInstructionSequence = 27;
    const repeated = createMockHttpResponse();
    await handleSessionStart(createMockHttpRequest({ body }), repeated, sessionManager, config);
    expect(repeated.statusCode).toBe(200);
    expect(repeated.getJSON().last_instruction_sequence).toBe(27);
    expect(repeated.getJSON().lease_id).toBe(readSession(first).lease_id);
    expect(repeated.getJSON().active_page_id).toBe(readSession(first).active_page_id);
  });

  it('closes the admitted lease when the response disconnects during session creation', async () => {
    const body = {
      execution_id: 'disconnected-start-owner',
      workflow_id: 'workflow',
      session_options: {
        viewport: { width: 1280, height: 720 },
        reuse_mode: 'fresh',
        frame_scale: 'css',
      },
    };
    let beginAdmission!: () => void;
    let finishAdmission!: () => void;
    const admissionStarted = new Promise<void>((resolve) => {
      beginAdmission = resolve;
    });
    const admissionGate = new Promise<void>((resolve) => {
      finishAdmission = resolve;
    });
    const start = sessionManager.startSession.bind(sessionManager);
    jest.spyOn(sessionManager, 'startSession').mockImplementation(async (spec) => {
      beginAdmission();
      await admissionGate;
      return start(spec);
    });
    const closeLease = jest.spyOn(sessionManager, 'closeSessionForLease');
    const response = createMockHttpResponse();
    Object.defineProperty(response, 'writableFinished', { value: false, configurable: true });

    const route = handleSessionStart(
      createMockHttpRequest({ body }),
      response,
      sessionManager,
      config
    );
    await admissionStarted;
    response.emit('close');
    finishAdmission();
    await route;

    expect(closeLease).toHaveBeenCalledTimes(1);
    expect(closeLease).toHaveBeenCalledWith(
      expect.any(String),
      'disconnected-start-owner',
      expect.any(String)
    );
    expect(sessionManager.getSessionCount()).toBe(0);
    expect(response.getBody()).toBe('');
  });

  it('preserves an existing lease when a repeated start response disconnects', async () => {
    const body = {
      execution_id: 'repeated-disconnected-owner',
      workflow_id: 'workflow',
      session_options: {
        viewport: { width: 1280, height: 720 },
        reuse_mode: 'fresh',
        frame_scale: 'css',
      },
    };
    const initial = createMockHttpResponse();
    await handleSessionStart(createMockHttpRequest({ body }), initial, sessionManager, config);
    const sessionId = readSession(initial).session_id;
    const start = sessionManager.startSession.bind(sessionManager);
    const response = createMockHttpResponse();
    Object.defineProperty(response, 'writableFinished', { value: false, configurable: true });
    const closeLease = jest.spyOn(sessionManager, 'closeSessionForLease');
    jest.spyOn(sessionManager, 'startSession').mockImplementation(async (spec) => {
      const result = await start(spec);
      response.emit('close');
      return result;
    });

    await handleSessionStart(createMockHttpRequest({ body }), response, sessionManager, config);

    expect(closeLease).not.toHaveBeenCalled();
    expect(sessionManager.getSessionCount()).toBe(1);
    expect(sessionManager.peekSession(sessionId)).toBeDefined();
  });

  describe('immediate preview ownership', () => {
    let startPreview: jest.SpiedFunction<typeof frameStreaming.startFrameStreaming>;

    beforeEach(() => {
      startPreview = jest.spyOn(frameStreaming, 'startFrameStreaming').mockImplementation(() => {});
    });

    afterEach(() => {
      startPreview.mockRestore();
    });

    it('preserves the input-aware stream kind for a hybrid lease', async () => {
      const body = {
        execution_id: 'hybrid-preview',
        workflow_id: 'preview',
        session_options: {
          viewport: { width: 640, height: 480 },
          reuse_mode: 'fresh',
          frame_scale: 'css',
          frame_streaming: { url: 'http://127.0.0.1:65534/frames', stream_kind: 'recording', fps: 24 },
        },
      };
      const response = createMockHttpResponse();
      await handleSessionStart(createMockHttpRequest({ body }), response, sessionManager, config);
      expect(response.statusCode).toBe(200);
      expect(startPreview.mock.calls[0]?.[2]).toMatchObject({ streamKind: 'recording', fps: 24 });
    });

    it.each([undefined, 'css', 'device'] as const)(
      'retains the admitted %s scale for immediate preview and later recording [REQ:BAS-RH-J23]',
      async (scale) => {
        const body = {
          execution_id: `scale-${scale}`,
          workflow_id: 'preview',
          session_options: {
            viewport: { width: 640, height: 480 },
            reuse_mode: 'fresh',
            frame_scale: scale ?? 'css',
            frame_streaming: { url: 'http://127.0.0.1:65534/frames' },
          },
        };
        const response = createMockHttpResponse();
        await handleSessionStart(createMockHttpRequest({ body }), response, sessionManager, config);
        expect(response.statusCode).toBe(200);
        const id = readSession(response).session_id;
        expect(sessionManager.peekSession(id).spec.frame_scale).toBe(scale ?? 'css');
        expect(startPreview.mock.calls[0]?.[2]).toMatchObject({ scale: scale ?? 'css' });
      }
    );

    it('keeps scale on an admission retry and replaces it for a new lease [REQ:BAS-RH-J23]', async () => {
      const body = {
        execution_id: 'scale-owner',
        workflow_id: 'preview',
        session_options: {
          labels: { pool: 'scale' },
          viewport: { width: 640, height: 480 },
          reuse_mode: 'reuse',
          frame_scale: 'device',
          frame_streaming: { url: 'http://127.0.0.1:65534/frames' },
        },
      };
      const first = createMockHttpResponse();
      await handleSessionStart(createMockHttpRequest({ body }), first, sessionManager, config);
      expect(first.statusCode).toBe(200);
      const changed = {
        ...body,
        session_options: { ...body.session_options, frame_scale: 'css' as const },
      };
      const retry = createMockHttpResponse();
      await handleSessionStart(
        createMockHttpRequest({ body: changed }),
        retry,
        sessionManager,
        config
      );
      await new Promise((resolve) => setImmediate(resolve));
      expect(retry.statusCode).toBe(200);
      expect(retry.getJSON().lease_id).toBe(readSession(first).lease_id);
      expect(startPreview.mock.calls.at(-1)?.[2]).toMatchObject({ scale: 'device' });
      const id = readSession(first).session_id;
      expect(
        await sessionManager.releaseExecutionLease(id, body.execution_id, readSession(first).lease_id)
      ).toBe(true);
      const next = createMockHttpResponse();
      await handleSessionStart(
        createMockHttpRequest({ body: { ...changed, execution_id: 'next-scale-owner' } }),
        next,
        sessionManager,
        config
      );
      await new Promise((resolve) => setImmediate(resolve));
      expect(next.statusCode).toBe(200);
      expect(next.getJSON().session_id).toBe(id);
      expect(next.getJSON().lease_id).not.toBe(readSession(first).lease_id);
      expect(startPreview.mock.calls.at(-1)?.[2]).toMatchObject({ scale: 'css' });
    });

    it.each(['closed', 'released', 'reassigned', 'closing', 'ready'] as const)(
      'keeps the immediate preview bound to the admitted lease when %s',
      async (state) => {
        const body = {
          execution_id: 'preview-owner',
          workflow_id: 'preview',
          session_options: {
            viewport: { width: 640, height: 480 },
            reuse_mode: 'fresh',
            frame_scale: 'css' as const,
            labels: { pool: 'preview' },
            frame_streaming: { url: 'http://127.0.0.1:65534/frames' },
          },
        };
        const response = createMockHttpResponse();
        await handleSessionStart(createMockHttpRequest({ body }), response, sessionManager, config);
        expect(response.statusCode).toBe(200);
        expect(startPreview).toHaveBeenCalledTimes(1);
        const { session_id: id, lease_id: lease } = readSession(response);
        if (state === 'closed') await sessionManager.closeSession(id);
        if (state === 'closing') sessionManager.peekSession(id).phase = 'closing';
        if (state === 'released' || state === 'reassigned') {
          expect(await sessionManager.releaseExecutionLease(id, body.execution_id, lease)).toBe(true);
        }
        if (state === 'reassigned') {
          const reused = await sessionManager.startSession({
            ...body.session_options,
            execution_id: 'replacement',
            workflow_id: body.workflow_id,
            reuse_mode: 'reuse',
          });
          expect(reused.sessionId).toBe(id);
          expect(reused.leaseId).not.toBe(lease);
        }
        const provider = startPreview.mock.calls[0]?.[1];
        if (!provider) throw new Error('Missing owned preview provider');
        if (state === 'ready') {
          const current = sessionManager.peekSession(id);
          expect(provider.getSession(id).page).toBe(current.page);
          expect(current.pipelineManager?.getPhase()).toBe('uninitialized');
          await sessionManager.releaseExecutionLease(id, body.execution_id, lease);
        }
        expect(() => provider.getSession(id)).toThrow();
      }
    );
  });

  it('should return error for invalid body', async () => {
    const mockReq = createMockHttpRequest({
      method: 'POST',
      url: '/session/start',
      body: { invalid: 'data' },
    });
    const mockRes = createMockHttpResponse();

    await handleSessionStart(mockReq, mockRes, sessionManager, config);

    expect(mockRes.statusCode).toBeGreaterThanOrEqual(400);
  });

  it('should handle resource limit errors', async () => {
    const limitedConfig = createTestConfig({
      session: { maxConcurrent: 1, idleTimeoutMs: 300000, cleanupIntervalMs: 60000 },
    });
    const limitedManager = new SessionManager(limitedConfig);

    // Create first session (max reached)
    await limitedManager.startSession({
      execution_id: 'exec-1',
      workflow_id: 'workflow-1',
      base_url: 'https://example.com',
      viewport: { width: 1280, height: 720 },
      reuse_mode: 'fresh',
      required_capabilities: {},
    });

    // Try to create second session
    const body = {
      execution_id: 'exec-2',
      workflow_id: 'workflow-2',
      session_options: {
        base_url: 'https://example.com',
        viewport: { width: 1280, height: 720 },
        reuse_mode: 'fresh',
        frame_scale: 'css',
        required_capabilities: {},
      },
    };

    const mockReq = createMockHttpRequest({ method: 'POST', url: '/session/start', body });
    const mockRes = createMockHttpResponse();

    await handleSessionStart(mockReq, mockRes, limitedManager, limitedConfig);

    expect(mockRes.statusCode).toBe(429);

    await limitedManager.shutdown();
  });
});
