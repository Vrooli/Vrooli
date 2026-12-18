import { handleValidateSelector } from '../../../src/routes/record-mode/recording-validation';
import type { SessionManager } from '../../../src/session';
import { createMockHttpRequest, createMockHttpResponse, createTestConfig } from '../../helpers';

type PipelineManagerStub = {
  validateSelector: jest.Mock;
};

function createSessionManager(pipelineManager: PipelineManagerStub): SessionManager {
  const session = { phase: 'ready', page: { url: () => 'https://example.com/' }, createdAt: new Date(), instructionCount: 0, spec: {}, pipelineManager } as unknown as ReturnType<SessionManager['getSession']>;
  return {
    getSession: jest.fn(() => session),
    getSessionForLease: jest.fn((sessionId: string, executionID: string, leaseID: string) => {
      if (sessionId !== 'session-123' || executionID !== 'owner' || leaseID !== 'lease') throw new Error('session not found');
      return session;
    }),
  } as unknown as SessionManager;
}

const owner = { execution_id: 'owner', lease_id: 'lease' };

describe('recording validation routes', () => {
  const config = createTestConfig();

  afterEach(() => {
    jest.clearAllMocks();
  });

  describe('handleValidateSelector', () => {
    it('requires a selector before calling the pipeline manager', async () => {
      const pipelineManager = {
        validateSelector: jest.fn(),
      };
      const req = createMockHttpRequest({
        method: 'POST',
        url: '/session/session-123/record/validate-selector',
        body: owner,
      });
      const res = createMockHttpResponse();

      await handleValidateSelector(req, res, 'session-123', createSessionManager(pipelineManager), config);

      expect(res.statusCode).toBe(400);
      expect(res.getJSON()).toEqual({
        error: 'MISSING_SELECTOR',
        message: 'selector field is required',
      });
      expect(pipelineManager.validateSelector).not.toHaveBeenCalled();
    });

    it('maps pipeline validation results to the public API response', async () => {
      const pipelineManager = {
        validateSelector: jest.fn().mockResolvedValue({
          valid: false,
          matchCount: 0,
          selector: '#missing',
          error: 'No elements matched selector',
        }),
      };
      const req = createMockHttpRequest({
        method: 'POST',
        url: '/session/session-123/record/validate-selector',
        body: { ...owner, selector: '#missing' },
      });
      const res = createMockHttpResponse();

      await handleValidateSelector(req, res, 'session-123', createSessionManager(pipelineManager), config);

      expect(pipelineManager.validateSelector).toHaveBeenCalledWith('#missing');
      expect(res.statusCode).toBe(200);
      expect(res.getJSON()).toEqual({
        valid: false,
        match_count: 0,
        selector: '#missing',
        error: 'No elements matched selector',
      });
    });
  });
});
