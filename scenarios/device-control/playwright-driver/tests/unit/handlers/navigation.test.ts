import { createTypedInstruction, createTestInstruction } from '../../helpers/instruction-factory';
import { createMockPage, createMockContext } from '../../helpers/playwright-mocks';
import { createTestConfig } from '../../helpers/test-config';
import { NavigationHandler } from '../../../src/handlers/navigation';
import type { HandlerContext } from '../../../src/handlers/base';
import { logger } from '../../../src/utils';
import { FailureKind } from '../../../src/proto';

const isRecord = (value: unknown): value is Record<string, unknown> =>
  typeof value === 'object' && value !== null;

const isUnknownArray = (value: unknown): value is unknown[] => Array.isArray(value);

const getGotoCall = (
  page: ReturnType<typeof createMockPage>
): { url: string; options: Record<string, unknown> } => {
  const call: unknown = page.goto.mock.calls[0];
  if (!isUnknownArray(call)) {
    throw new Error('Expected page.goto to be called');
  }

  const urlValue = call[0];
  const optionsValue = call[1];
  if (typeof urlValue !== 'string') {
    throw new Error('Expected page.goto to be called with a URL string');
  }

  return {
    url: urlValue,
    options: isRecord(optionsValue) ? optionsValue : {},
  };
};

describe('NavigationHandler', () => {
  let handler: NavigationHandler;
  let mockPage: ReturnType<typeof createMockPage>;
  let context: HandlerContext;

  beforeEach(() => {
    handler = new NavigationHandler();
    mockPage = createMockPage();

    const config = createTestConfig();
    context = {
      page: mockPage,
      browserContext: createMockContext(),
      config,
      logger,
      sessionId: 'test-session',
    };
  });

  describe('getSupportedTypes', () => {
    it('should support navigate instruction', () => {
      const types = handler.getSupportedTypes();

      expect(types).toEqual(['navigate']);
    });
  });

  describe('execute', () => {
    it('applies the declared interaction state after navigation', async () => {
      const target = {
        isVisible: jest.fn().mockResolvedValue(true),
        boundingBox: jest.fn().mockResolvedValue({ x: 0, y: 0, width: 100, height: 40 }),
        waitFor: jest.fn().mockResolvedValue(undefined),
        hover: jest.fn().mockResolvedValue(undefined),
        evaluate: jest.fn().mockResolvedValue(true),
      };
      const candidates = {
        count: jest.fn().mockResolvedValue(1),
        nth: jest.fn().mockReturnValue(target),
        first: jest.fn().mockReturnValue(target),
      };
      mockPage.locator = jest.fn().mockReturnValue(candidates) as typeof mockPage.locator;
      context.interactionState = 'hover';

      const instruction = createTypedInstruction(
        'navigate',
        { url: 'https://example.com' },
        { nodeId: 'node-1' }
      );

      const result = await handler.execute(instruction, context);

      expect(result.success).toBe(true);
      expect(mockPage.goto).toHaveBeenCalled();
      expect(target.hover).toHaveBeenCalled();
      expect(target.evaluate).toHaveBeenCalled();
    });

    it('should navigate to URL from params', async () => {
      const instruction = createTypedInstruction(
        'navigate',
        { url: 'https://example.com' },
        { nodeId: 'node-1' }
      );

      const result = await handler.execute(instruction, context);

      // Note: URL is normalized (trailing slash added by URL.href)
      const { url, options } = getGotoCall(mockPage);
      expect(url).toBe('https://example.com/');
      expect(options).toEqual(expect.objectContaining({ waitUntil: 'domcontentloaded' }));
      expect(result.success).toBe(true);
    });

    it('should return error when url not provided', async () => {
      const instruction = createTypedInstruction('navigate', {}, { nodeId: 'node-1' });

      const result = await handler.execute(instruction, context);

      expect(result.success).toBe(false);
      expect(result.error?.code).toBe('MISSING_PARAM');
    });

    it('should use custom timeout when provided', async () => {
      const instruction = createTypedInstruction(
        'navigate',
        { url: 'https://example.com', timeoutMs: 60000 },
        { nodeId: 'node-1' }
      );

      await handler.execute(instruction, context);

      // Note: URL is normalized (trailing slash added by URL.href)
      const { url, options } = getGotoCall(mockPage);
      expect(url).toBe('https://example.com/');
      expect(options).toEqual(expect.objectContaining({ timeout: 60000 }));
    });

    it('should use custom waitUntil when provided', async () => {
      const instruction = createTypedInstruction(
        'navigate',
        { url: 'https://example.com', waitUntil: 'load' },
        { nodeId: 'node-1' }
      );

      await handler.execute(instruction, context);

      // Note: URL is normalized (trailing slash added by URL.href)
      const { url, options } = getGotoCall(mockPage);
      expect(url).toBe('https://example.com/');
      expect(options).toEqual(expect.objectContaining({ waitUntil: 'domcontentloaded' }));
      expect(typeof options?.timeout).toBe('number');
      expect(mockPage.waitForLoadState).toHaveBeenCalledWith(
        'load',
        expect.objectContaining({ timeout: options?.timeout })
      );
    });

    it('should support domcontentloaded waitUntil', async () => {
      const instruction = createTypedInstruction(
        'navigate',
        { url: 'https://example.com', waitUntil: 'domcontentloaded' },
        { nodeId: 'node-1' }
      );

      await handler.execute(instruction, context);

      // Note: URL is normalized (trailing slash added by URL.href)
      const { url, options } = getGotoCall(mockPage);
      expect(url).toBe('https://example.com/');
      expect(options).toEqual(expect.objectContaining({ waitUntil: 'domcontentloaded' }));
    });

    it('waits for a selector only after navigation completes', async () => {
      const sequence: string[] = [];
      mockPage.goto.mockImplementation(() => {
        sequence.push('goto');
        return Promise.resolve(null);
      });
      mockPage.waitForSelector.mockImplementation(() => {
        sequence.push('selector');
        return Promise.resolve(null);
      });
      const instruction = createTypedInstruction(
        'navigate',
        { url: 'https://example.com', waitForSelector: '[data-testid=ready]' },
        { nodeId: 'node-1' }
      );

      await handler.execute(instruction, context);

      expect(sequence).toEqual(['goto', 'selector']);
      expect(mockPage.waitForSelector).toHaveBeenCalledWith(
        '[data-testid=ready]',
        expect.objectContaining({ state: 'visible' })
      );
    });

    it.each(['ERR_EMPTY_RESPONSE', 'ERR_CONNECTION_REFUSED', 'ERR_CONNECTION_RESET'])(
      'marks only a transient page.goto rejection as eligible for an authored retry (%s)',
      async (code) => {
        const marker = 'private-navigation-detail';
        const url = `http://127.0.0.1:1234/${marker}?query=${marker}`;
        mockPage.goto.mockRejectedValue(
          new Error(`page.goto: net::${code} at ${url}\nCall log:\n - navigating to "${url}"`)
        );
        const details: unknown[] = [];
        const log = jest.fn((...parts: unknown[]) => details.push(parts));
        context.logger = {
          ...context.logger,
          debug: log,
          info: log,
          warn: log,
        } as typeof context.logger;
        const result = await handler.execute(createTypedInstruction('navigate', { url }), context);
        expect(result.error).toEqual({
          code: 'NAVIGATION_ERROR',
          kind: FailureKind.ENGINE,
          retryable: true,
          message: `Navigation failed (${code})`,
        });
        expect(mockPage.goto).toHaveBeenCalledTimes(1);
        expect(JSON.stringify(details)).not.toContain(marker);
      }
    );

    it.each([
      'page.goto: net::ERR_ABORTED at https://fixture.invalid/secret',
      'page.goto: net::ERR_NAME_NOT_RESOLVED at https://fixture.invalid/navigate',
      'page.goto: net::ERR_CERT_AUTHORITY_INVALID at https://fixture.invalid/timeout',
      'page.goto: net::ERR_EMPTY_RESPONSE_IGNORED at https://fixture.invalid',
      'page.click: net::ERR_EMPTY_RESPONSE at https://fixture.invalid/',
      'interrupted after navigation to https://fixture.invalid/',
      'page.goto: Timeout 100ms exceeded at https://fixture.invalid/',
    ])(
      'fails without retry for an ambiguous, interrupted or permanent failure (%s)',
      async (message) => {
        mockPage.goto.mockRejectedValue(new Error(message));
        const result = await handler.execute(
          createTypedInstruction('navigate', { url: 'https://fixture.invalid/' }),
          context
        );
        expect(result.error?.retryable).toBe(false);
        expect(result.error?.message).not.toContain('fixture.invalid');
      }
    );

    it('does not replay a committed navigation after a readiness failure', async () => {
      mockPage.waitForLoadState.mockRejectedValue(
        new Error('page.goto: net::ERR_EMPTY_RESPONSE at https://fixture.invalid/private')
      );
      const result = await handler.execute(
        createTypedInstruction('navigate', { url: 'https://fixture.invalid/', waitUntil: 'load' }),
        context
      );
      expect(result.error).toMatchObject({
        retryable: false,
        message: 'Document readiness failed',
      });
      expect(mockPage.goto).toHaveBeenCalledTimes(1);
    });

    it('should handle navigation errors', async () => {
      mockPage.goto.mockRejectedValue(new Error('Navigation failed'));

      const instruction = createTypedInstruction(
        'navigate',
        { url: 'https://example.com' },
        { nodeId: 'node-1' }
      );

      const result = await handler.execute(instruction, context);

      expect(result.success).toBe(false);
      expect(result.error).toBeDefined();
      expect(result.error?.message).toContain('Navigation failed');
    });

    it('should handle timeout errors', async () => {
      mockPage.goto.mockRejectedValue(new Error('Timeout 30000ms exceeded'));

      const instruction = createTypedInstruction(
        'navigate',
        { url: 'https://example.com' },
        { nodeId: 'node-1' }
      );

      const result = await handler.execute(instruction, context);

      expect(result.success).toBe(false);
      expect(result.error?.kind).toBe(FailureKind.TIMEOUT);
    });

    it('rejects an instruction without a typed action', async () => {
      const instruction = createTestInstruction({ nodeId: 'node-1', action: undefined });
      const result = await handler.execute(instruction, context);

      expect(result.success).toBe(false);
      expect(result.error).toBeDefined();
    });

    it('should use default timeout when not provided', async () => {
      const instruction = createTypedInstruction(
        'navigate',
        { url: 'https://example.com' },
        { nodeId: 'node-1' }
      );

      await handler.execute(instruction, context);

      // Note: URL is normalized (trailing slash added by URL.href)
      const { url, options } = getGotoCall(mockPage);
      expect(url).toBe('https://example.com/');
      const timeout = options.timeout;
      expect(typeof timeout).toBe('number');
    });

    it('should use default waitUntil when not provided', async () => {
      const instruction = createTypedInstruction(
        'navigate',
        { url: 'https://example.com' },
        { nodeId: 'node-1' }
      );

      await handler.execute(instruction, context);

      // Note: URL is normalized (trailing slash added by URL.href)
      // Default is 'domcontentloaded' - 'networkidle' times out on ad-heavy sites
      const { url, options } = getGotoCall(mockPage);
      expect(url).toBe('https://example.com/');
      expect(options).toEqual(expect.objectContaining({ waitUntil: 'domcontentloaded' }));
    });
  });
});
