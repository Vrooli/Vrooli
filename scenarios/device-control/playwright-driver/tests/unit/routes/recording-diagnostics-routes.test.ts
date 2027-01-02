import type { SessionManager } from '../../../src/session';
import { handleRecordDebug } from '../../../src/routes/record-mode/recording-diagnostics-routes';
import { handleStreamSettings } from '../../../src/routes/record-mode/recording-stream-settings-route';
import {
  createMockHttpRequest,
  createMockHttpResponse,
  createTestConfig,
} from '../../helpers';

const updateFrameStreamSettings = jest.fn();
const getFrameStreamSettings = jest.fn();
const ownedSession = { phase: 'ready', page: { url: () => 'https://example.com/' }, createdAt: new Date(), instructionCount: 0 };

jest.mock('../../../src/frame-streaming', () => ({
  updateFrameStreamSettings: (...args: unknown[]) => updateFrameStreamSettings(...args),
  getFrameStreamSettings: (...args: unknown[]) => getFrameStreamSettings(...args),
}));

describe('recording diagnostics routes', () => {
  const config = createTestConfig();

  beforeEach(() => {
    updateFrameStreamSettings.mockClear();
    getFrameStreamSettings.mockClear();
  });

  it.each([
    { quality: 'bad' }, { quality: 20.5 }, { fps: null }, { perfMode: 'true' }, { scale: 'invalid' },
  ])('rejects malformed stream settings before invoking capture: %j', async (body) => {
    getFrameStreamSettings.mockReset().mockReturnValue({ quality: 65, fps: 30, currentFps: 0, scale: 'css', isStreaming: true, perfMode: false });
    updateFrameStreamSettings.mockResolvedValue(true);
    const req = createMockHttpRequest({ method: 'POST', body: { ...body, execution_id: 'owner', lease_id: 'lease' } });
    const res = createMockHttpResponse();
    await handleStreamSettings(req, res, 'test', { getSessionForLease: () => ownedSession } as unknown as SessionManager, config);
    expect(res.statusCode).toBe(400);
    expect(updateFrameStreamSettings).not.toHaveBeenCalled();
  });

  it('returns default stream settings when no stream is active', async () => {
    getFrameStreamSettings.mockReturnValueOnce(null);

    const req = createMockHttpRequest({
      method: 'POST',
      url: '/session/test/record/stream-settings',
      body: { execution_id: 'owner', lease_id: 'lease', quality: 70, fps: 25 },
    });
    const res = createMockHttpResponse();
    const sessionManager: Pick<SessionManager, 'getSessionForLease'> = {
      getSessionForLease: () => ownedSession as ReturnType<SessionManager['getSession']>,
    };

    await handleStreamSettings(req, res, 'test', sessionManager as SessionManager, config);

    expect(res.statusCode).toBe(200);
    const payload = res.getJSON();
    expect(payload.is_streaming).toBe(false);
    expect(payload.updated).toBe(false);
    expect(updateFrameStreamSettings).not.toHaveBeenCalled();
  });

  it('denies out-of-scope stream control before updating the stream', async () => {
    const session = { ...ownedSession, spec: { permission_profile: {
      effect: 'act', approval: 'none', view: true, control: true, url_allow: ['https://other.example/*'],
    } } } as ReturnType<SessionManager['getSession']>;
    const manager: Pick<SessionManager, 'getSessionForLease'> = {
      getSessionForLease: () => session,
    };
    const req = createMockHttpRequest({ method: 'POST', body: { execution_id: 'owner', lease_id: 'lease', quality: 70 } });
    const res = createMockHttpResponse();
    await handleStreamSettings(req, res, 'test', manager as SessionManager, config);
    expect(res.statusCode).toBe(403);
    expect(updateFrameStreamSettings).not.toHaveBeenCalled();
  });

  it('updates stream settings and warns on scale changes', async () => {
    getFrameStreamSettings
      .mockReturnValueOnce({
        quality: 50,
        fps: 20,
        currentFps: 15,
        scale: 'css',
        isStreaming: true,
        perfMode: false,
      })
      .mockReturnValueOnce({
        quality: 60,
        fps: 30,
        currentFps: 28,
        scale: 'css',
        isStreaming: true,
        perfMode: true,
      });
    updateFrameStreamSettings.mockReturnValue(true);

    const req = createMockHttpRequest({
      method: 'POST',
      url: '/session/test/record/stream-settings',
      body: { execution_id: 'owner', lease_id: 'lease', quality: 60, fps: 30, scale: 'device', perfMode: true },
    });
    const res = createMockHttpResponse();
    const sessionManager: Pick<SessionManager, 'getSessionForLease'> = {
      getSessionForLease: () => ownedSession as ReturnType<SessionManager['getSession']>,
    };

    await handleStreamSettings(req, res, 'test', sessionManager as SessionManager, config);

    const payload = res.getJSON();
    expect(payload.updated).toBe(true);
    expect(payload.scale_warning).toContain('Scale cannot be changed');
    expect(payload.quality).toBe(60);
    expect(payload.perf_mode).toBe(true);
  });

  const headers = { 'x-bas-execution-id': 'owner', 'x-bas-session-lease-id': 'lease' };
  const snapshot = jest.fn(() => ({
    hasHandler: true,
    delivery: { eventsReceived: 9, eventsProcessed: 8 },
    injection: { attempted: 2, successful: 2 },
  }));
  const pipelineManager = {
    snapshot,
    getState: () => ({
      phase: 'capturing',
      recording: { generation: 2, recordingId: 'private', actionCount: 8, lastUrl: 'private' },
      error: { code: 'SCRIPT_NOT_READY', recoverable: true, message: 'private' },
    }),
  };

  it('inspects the recording owner without evaluating page code or returning raw values', () => {
    const session = { ...ownedSession, pipelineManager, page: { evaluate: jest.fn() } };
    const res = createMockHttpResponse();
    handleRecordDebug(createMockHttpRequest({ headers }), res, 'test', {
      getSessionForLease: () => session,
    } as unknown as SessionManager);
    const response = res.getJSON();
    expect(res.statusCode).toBe(200);
    expect(response).toMatchObject({
      server: { is_recording: true, has_event_handler: true },
      delivery: { eventsReceived: 9, eventsProcessed: 8 },
      injection: { attempted: 2, successful: 2 },
      pipeline: { phase: 'capturing', action_count: 8, generation: 2, error: { recoverable: true } },
    });
    expect(JSON.stringify(response)).not.toContain('private');
    expect(session.page.evaluate).not.toHaveBeenCalled();
  });

  it.each([false, true])('refuses diagnostics without both the lease and view permission (lease=%s)', leased => {
    const session = { ...ownedSession, pipelineManager, spec: { permission_profile: {
      effect: 'act', approval: 'none', view: true, control: true, url_allow: ['https://other.example/*'],
    } } };
    snapshot.mockClear();
    const res = createMockHttpResponse();
    handleRecordDebug(createMockHttpRequest({ headers: leased ? headers : {} }), res, 'test', {
      getSessionForLease: () => session,
    } as unknown as SessionManager);
    expect(res.statusCode).toBe(leased ? 403 : 404);
    expect(snapshot).not.toHaveBeenCalled();
  });
});
