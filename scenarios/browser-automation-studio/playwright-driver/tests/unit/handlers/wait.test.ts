import {
  createTypedInstruction,
  createMockPage,
  createMockContext,
  createTestConfig,
} from '../../helpers';
import { WaitHandler } from '../../../src/handlers/wait';
import type { HandlerContext } from '../../../src/handlers/base';
import { logger, metrics } from '../../../src/utils';
import { WaitState } from '@vrooli/proto-types/browser-automation-studio/v1/actions/action_pb';

describe('WaitHandler', () => {
  let handler: WaitHandler;
  let mockPage: ReturnType<typeof createMockPage>;
  let context: HandlerContext;

  beforeEach(() => {
    handler = new WaitHandler();
    mockPage = createMockPage();
    context = {
      page: mockPage,
      browserContext: createMockContext(),
      config: createTestConfig(),
      logger,
      metrics,
      sessionId: 'test-session',
    };
  });

  it('should wait for selector', async () => {
    const instruction = createTypedInstruction('wait', { selector: '#element' }, { nodeId: 'node-1' });

    const result = await handler.execute(instruction, context);

    const [selector, options] = mockPage.waitForSelector.mock.calls[0] ?? [];
    expect(selector).toBe('#element');
    expect(options).toEqual(expect.objectContaining({ state: 'visible' }));
    expect(result.success).toBe(true);
  });

  it('uses visibility only when the workflow requests it', async () => {
    const instruction = createTypedInstruction('wait', { selector: '#element', state: WaitState.ATTACHED }, { nodeId: 'node-1' });

    await handler.execute(instruction, context);

    expect(mockPage.waitForSelector).toHaveBeenCalledWith('#element', expect.objectContaining({ state: 'attached' }));
  });

  it('keeps a zero selector timeout finite and immediate', async () => {
    const instruction = createTypedInstruction('wait', { selector: '#element', timeoutMs: 0 }, { nodeId: 'node-1' });

    await handler.execute(instruction, context);

    expect(mockPage.waitForSelector).toHaveBeenCalledWith('#element', { timeout: 1, state: 'visible' });
  });

  it('exports the observed experience lifecycle state for selector waits', async () => {
    const instruction = createTypedInstruction('wait', { selector: '[data-experience-surface="results"]' }, { nodeId: 'node-1' });
    const locator = mockPage.locator('[data-experience-surface="results"]');
    const first = locator.first() as unknown as { evaluate: jest.Mock };
    first.evaluate = jest.fn().mockResolvedValue({
      tagName: 'section',
      attributes: {
        'data-experience-surface': 'results',
        'data-experience-state': 'partial',
      },
      isVisible: true,
      isEnabled: true,
    });

    const result = await handler.execute(instruction, context);

    expect(result.success).toBe(true);
    expect(result.extracted_data).toEqual({
      experience_surface_id: 'results',
      experience_surface_state: 'partial',
    });
  });

  it('should wait for timeout when no selector', async () => {
    const instruction = createTypedInstruction('wait', { ms: 1000 }, { nodeId: 'node-1' });

    const result = await handler.execute(instruction, context);

    const [ms] = mockPage.waitForTimeout.mock.calls[0] ?? [];
    expect(ms).toBe(1000);
    expect(result.success).toBe(true);
  });

  it('honors a zero duration as an immediate wait', async () => {
    const instruction = createTypedInstruction('wait', { ms: 0 }, { nodeId: 'node-1' });

    const result = await handler.execute(instruction, context);

    expect(mockPage.waitForTimeout).toHaveBeenCalledWith(0);
    expect(result.success).toBe(true);
  });
});
