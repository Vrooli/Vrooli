import {
  createMockHttpRequest,
  createMockHttpResponse,
  createTestConfig,
  createMockPage,
} from '../../helpers';
import type { SessionState } from '../../../src/types/session';

jest.mock('../../../src/ai/vision-agent', () => ({
  createVisionAgent: jest.fn(),
}));
jest.mock('../../../src/ai/vision-client/factory', () => ({
  createVisionClient: jest.fn(() => ({})),
  isModelSupported: jest.fn(() => true),
  getSupportedModelIds: jest.fn(() => ['fixture-model']),
}));
jest.mock('../../../src/ai/screenshot', () => ({
  captureScreenshot: jest.fn(),
}));
jest.mock('../../../src/ai/action', () => ({
  createActionExecutor: jest.fn(() => ({})),
}));
jest.mock('../../../src/ai/emitter', () => ({
  createCallbackEmitter: jest.fn(() => ({})),
  emitNavigationComplete: jest.fn().mockResolvedValue(undefined),
}));

import { createVisionAgent, type NavigationResult } from '../../../src/ai/vision-agent';
import { handleSessionAINavigate } from '../../../src/routes/session-ai-navigate';
import { createNoOpLogger, setLogger } from '../../../src/utils';

const ownerHeaders = {
  'x-bas-execution-id': 'execution-owner',
  'x-bas-session-lease-id': 'lease-token',
};

const mockCreateVisionAgent = createVisionAgent as jest.MockedFunction<typeof createVisionAgent>;

describe('AI navigation lifecycle ownership', () => {
  beforeEach(() => {
    jest.clearAllMocks();
  });

  it('rejects account-backed navigation without a signed session header', async () => {
    const session = {
      id: 'session-ai-no-token',
      phase: 'ready',
      page: createMockPage(),
      context: {},
    } as unknown as SessionState;
    const sessionManager = { getSessionForLease: jest.fn().mockReturnValue(session) } as never;
    const response = createMockHttpResponse();

    await handleSessionAINavigate(
      createMockHttpRequest({
        method: 'POST',
        headers: ownerHeaders,
        body: {
          prompt: 'fixture task',
          model: 'fixture-model',
          callback_url: 'http://callback.test',
          root_operation_id: 'd'.repeat(32),
          ai_source: 'vrooli-credits',
        },
      }),
      response,
      session.id,
      sessionManager,
      createTestConfig()
    );

    expect(response.statusCode).toBe(401);
    expect(mockCreateVisionAgent).not.toHaveBeenCalled();
  });

  it('uses the active lease and shared policy for isolated input and approval decisions', async () => {
    const approvalProfile = {
      effect: 'act' as const, approval: 'safety_pass' as const, view: true, control: true,
      url_allow: ['https://fixture.test/*'],
    };
    const page = createMockPage({ url: () => 'https://fixture.test/path' });
    const session = {
      id: 'session-ai-control', phase: 'ready', page, context: {}, instructionCount: 0,
      spec: {}, createdAt: new Date(),
    } as unknown as SessionState;
    const lookup = jest.fn(() => session);
    const account = jest.fn(() => session.instructionCount++);
    const manager = { getSessionForLease: lookup, incrementInstructionCount: account } as never;
    const response = createMockHttpResponse();
    const agent = { navigate: jest.fn().mockResolvedValue({ status: 'completed' }), abort: jest.fn() };
    mockCreateVisionAgent.mockReturnValueOnce(agent as never);
    await handleSessionAINavigate(createMockHttpRequest({
      method: 'POST', headers: ownerHeaders,
      body: {
        prompt: 'Open', model: 'fixture-model', callback_url: 'http://callback.test',
        root_operation_id: 'a'.repeat(32), ai_source: 'local',
      },
    }), response, session.id, manager, createTestConfig());
    expect(response.statusCode).toBe(202);
    const admit = mockCreateVisionAgent.mock.calls[0]?.[0].admit;
    if (!admit) throw new Error('Missing admission check');
    admit(page, { type: 'click', elementId: 1 });
    session.spec.permission_profile = approvalProfile;
    admit(page, { type: 'click', elementId: 1 });
    expect(() => admit(page, { type: 'type', text: 'example' })).toThrow('approval');
    expect(() => admit(page, { type: 'keypress', key: 'Enter' })).toThrow('approval');
    session.spec.permission_profile = { ...approvalProfile, approval: 'none', require_approval_for: ['control'] };
    expect(() => admit(page, { type: 'click', elementId: 1 })).toThrow('approval');
    session.spec.permission_profile = { ...approvalProfile, max_actions: 2 };
    expect(() => admit(page, { type: 'click', elementId: 1 })).toThrow('budget');
    session.spec.permission_profile = { ...approvalProfile, view: false };
    expect(() => admit(page)).toThrow('viewing');
    lookup.mockImplementationOnce(() => { throw new Error('lease released'); });
    expect(() => admit(page)).toThrow('lease released');
    expect(account).toHaveBeenCalledTimes(2);
  });

  it('registers one session cleanup owner and joins navigation settlement', async () => {
    let settleNavigation!: (result: NavigationResult) => void;
    const navigation = new Promise<NavigationResult>((resolve) => {
      settleNavigation = resolve;
    });
    const agent = {
      navigate: jest.fn().mockReturnValue(navigation),
      abort: jest.fn(),
      isNavigating: jest.fn().mockReturnValue(true),
      resume: jest.fn(),
      isPaused: jest.fn().mockReturnValue(false),
    };
    mockCreateVisionAgent.mockReturnValueOnce(agent as never);
    const session = {
      id: 'session-ai-lifecycle',
      phase: 'ready',
      page: createMockPage(),
      context: {},
    } as unknown as SessionState;
    const sessionManager = { getSessionForLease: jest.fn().mockReturnValue(session) } as never;
    const response = createMockHttpResponse();

    await handleSessionAINavigate(
      createMockHttpRequest({
        method: 'POST',
        headers: ownerHeaders,
        body: {
          prompt: 'fixture task',
          model: 'fixture-model',
          callback_url: 'http://callback.test',
          root_operation_id: 'd'.repeat(32),
          ai_source: 'local',
        },
      }),
      response,
      session.id,
      sessionManager,
      createTestConfig()
    );

    expect(response.statusCode).toBe(202);
    expect(session.aiNavigationCleanup).toBeDefined();
    const cleanup = session.aiNavigationCleanup;
    if (!cleanup) throw new Error('AI navigation cleanup was not registered');
    const waiting = cleanup();
    await Promise.resolve();
    expect(agent.abort).toHaveBeenCalledTimes(1);

    settleNavigation({
      navigationId: 'fixture-navigation',
      status: 'aborted',
      totalSteps: 0,
      totalTokens: 0,
      totalDurationMs: 0,
      finalUrl: '',
    });
    await waiting;
    expect(session.aiNavigationCleanup).toBeUndefined();
  });

  it('does not write the task prompt into route logs', async () => {
    const privatePrompt = 'Check the account recovery email address';
    const info = jest.fn();
    setLogger({ info } as never);
    const agent = {
      navigate: jest.fn().mockReturnValue(new Promise(() => undefined)),
      abort: jest.fn(),
      isNavigating: jest.fn().mockReturnValue(true),
      resume: jest.fn(),
      isPaused: jest.fn().mockReturnValue(false),
    };
    mockCreateVisionAgent.mockReturnValueOnce(agent as never);
    const session = {
      id: 'session-ai-private-prompt',
      phase: 'ready',
      page: createMockPage(),
      context: {},
    } as unknown as SessionState;
    const sessionManager = { getSessionForLease: jest.fn().mockReturnValue(session) } as never;
    const response = createMockHttpResponse();

    await handleSessionAINavigate(
      createMockHttpRequest({
        method: 'POST',
        headers: ownerHeaders,
        body: {
          prompt: privatePrompt,
          model: 'fixture-model',
          callback_url: 'http://callback.test',
          root_operation_id: 'd'.repeat(32),
          ai_source: 'local',
        },
      }),
      response,
      session.id,
      sessionManager,
      createTestConfig()
    );

    expect(response.statusCode).toBe(202);
    expect(info).toHaveBeenCalledWith(
      'Starting AI navigation',
      expect.objectContaining({ promptLength: privatePrompt.length })
    );
    expect(JSON.stringify(info.mock.calls)).not.toContain(privatePrompt);
    setLogger(createNoOpLogger());
  });

  it('denies AI navigation for a missing or stale execution lease before touching the page', async () => {
    const session = {
      id: 'session-ai-foreign-lease',
      phase: 'ready',
      page: createMockPage(),
      context: {},
    } as unknown as SessionState;
    const sessionManager = { getSessionForLease: jest.fn(() => { throw new Error('session not found'); }) } as never;
    const response = createMockHttpResponse();

    await handleSessionAINavigate(
      createMockHttpRequest({
        method: 'POST',
        headers: ownerHeaders,
        body: {
          prompt: 'fixture task',
          model: 'fixture-model',
          callback_url: 'http://callback.test',
          root_operation_id: 'd'.repeat(32),
          ai_source: 'local',
        },
      }),
      response,
      session.id,
      sessionManager,
      createTestConfig()
    );

    expect(response.statusCode).toBe(404);
    expect(mockCreateVisionAgent).not.toHaveBeenCalled();
  });
});
