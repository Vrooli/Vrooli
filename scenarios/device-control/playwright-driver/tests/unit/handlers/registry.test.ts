import { ActionType } from '../../../src/proto';
import { actionTypeToString } from '../../../src/proto/action-name';
import { createHandlerRegistry } from '../../../src/handlers/defaults';
import { logger, metrics } from '../../../src/utils';
import {
  createMockPage,
  createMockContext,
  createTestConfig,
  createTypedInstruction,
} from '../../helpers';
import { HandlerRegistry } from '../../../src/handlers/registry';
import { NavigationHandler, InteractionHandler, WaitHandler } from '../../../src/handlers';
import { UnsupportedInstructionError } from '../../../src/utils/errors';

describe('driver instruction registry', () => {
  it('serves every typed browser action without claiming workflow orchestration steps', () => {
    const registry = createHandlerRegistry();
    const orchestration = new Set([ActionType.SUBFLOW, ActionType.SET_VARIABLE, ActionType.LOOP]);
    for (const type of Object.values(ActionType)) {
      if (typeof type !== 'number' || type === ActionType.UNSPECIFIED) continue;
      expect([type, registry.isSupported(actionTypeToString(type))]).toEqual([
        type,
        !orchestration.has(type),
      ]);
    }
  });

  it('preserves concurrent session deadlines and typed overrides on the same handler', async () => {
    const registry = createHandlerRegistry();
    const navigate = async (budget: number, timeoutMs?: number) => {
      const page = createMockPage();
      const instruction = createTypedInstruction('navigate', {
        url: 'http://localhost/',
        timeoutMs,
      });
      const config = createTestConfig({ execution: { navigationTimeoutMs: budget } });
      const result = await registry.getHandler(instruction).execute(instruction, {
        page,
        browserContext: createMockContext(),
        config,
        logger,
        metrics,
        sessionId: String(budget),
      });
      expect(result.success).toBe(true);
      return page.goto.mock.calls[0]?.[1]?.timeout;
    };
    await expect(
      Promise.all([navigate(4234), navigate(302), navigate(4234, 107)])
    ).resolves.toEqual([4234, 302, 107]);
  });
});

describe('HandlerRegistry', () => {
  let handlerRegistry: HandlerRegistry;
  beforeEach(() => {
    handlerRegistry = new HandlerRegistry();
  });

  describe('register', () => {
    it('should register a handler', () => {
      const handler = new NavigationHandler();

      handlerRegistry.register(handler);

      const types = handlerRegistry.getSupportedTypes();
      expect(types).toContain('navigate');
    });

    it('should register multiple handlers', () => {
      const navHandler = new NavigationHandler();
      const waitHandler = new WaitHandler();

      handlerRegistry.register(navHandler);
      handlerRegistry.register(waitHandler);

      const types = handlerRegistry.getSupportedTypes();
      expect(types).toContain('navigate');
      expect(types).toContain('wait');
    });

    it('should register handler supporting multiple types', () => {
      const interactionHandler = new InteractionHandler();

      handlerRegistry.register(interactionHandler);

      const types = handlerRegistry.getSupportedTypes();
      expect(types).toContain('click');
      expect(types).toContain('hover');
      expect(types).toContain('type');
    });

    it('should update count after registration', () => {
      expect(handlerRegistry.getHandlerCount()).toBe(0);

      handlerRegistry.register(new NavigationHandler());
      expect(handlerRegistry.getHandlerCount()).toBe(1);

      handlerRegistry.register(new WaitHandler());
      expect(handlerRegistry.getHandlerCount()).toBe(2);
    });

    it('should replace existing handler for same type', () => {
      const handler1 = new NavigationHandler();
      const handler2 = new NavigationHandler();

      handlerRegistry.register(handler1);
      handlerRegistry.register(handler2);

      // Should still have only 1 handler count for navigate
      const types = handlerRegistry.getSupportedTypes();
      expect(types.filter((t) => t === 'navigate')).toHaveLength(1);
    });
  });

  describe('getHandler', () => {
    beforeEach(() => {
      handlerRegistry.register(new NavigationHandler());
      handlerRegistry.register(new InteractionHandler());
      handlerRegistry.register(new WaitHandler());
    });

    it('should return handler for navigate instruction', () => {
      const instruction = createTypedInstruction('navigate', {}, { nodeId: 'node-1' });

      const handler = handlerRegistry.getHandler(instruction);

      expect(handler).toBeInstanceOf(NavigationHandler);
    });

    it('should return handler for click instruction', () => {
      const instruction = createTypedInstruction('click', {}, { nodeId: 'node-1' });

      const handler = handlerRegistry.getHandler(instruction);

      expect(handler).toBeInstanceOf(InteractionHandler);
    });

    it('should return handler for wait instruction', () => {
      const instruction = createTypedInstruction('wait', {}, { nodeId: 'node-1' });

      const handler = handlerRegistry.getHandler(instruction);

      expect(handler).toBeInstanceOf(WaitHandler);
    });

    it('should throw error for unsupported instruction type', () => {
      const instruction = createTypedInstruction('gesture', {}, { nodeId: 'node-1' });

      expect(() => handlerRegistry.getHandler(instruction)).toThrow(UnsupportedInstructionError);
      expect(() => handlerRegistry.getHandler(instruction)).toThrow(
        'Unsupported instruction type: unknown'
      );
    });
  });

  describe('getSupportedTypes', () => {
    it('should return empty array when no handlers registered', () => {
      const types = handlerRegistry.getSupportedTypes();

      expect(types).toEqual([]);
    });

    it('should return all supported types', () => {
      handlerRegistry.register(new NavigationHandler());
      handlerRegistry.register(new InteractionHandler());
      handlerRegistry.register(new WaitHandler());

      const types = handlerRegistry.getSupportedTypes();

      expect(types).toContain('navigate');
      expect(types).toContain('click');
      expect(types).toContain('hover');
      expect(types).toContain('type');
      expect(types).toContain('wait');
    });

    it('should return unique types', () => {
      handlerRegistry.register(new NavigationHandler());
      handlerRegistry.register(new NavigationHandler()); // Register again

      const types = handlerRegistry.getSupportedTypes();

      expect(types.filter((t) => t === 'navigate')).toHaveLength(1);
    });
  });

  describe('getHandlerCount', () => {
    it('should return 0 when no handlers registered', () => {
      expect(handlerRegistry.getHandlerCount()).toBe(0);
    });

    it('should count unique instruction types', () => {
      handlerRegistry.register(new NavigationHandler()); // 1 type
      expect(handlerRegistry.getHandlerCount()).toBe(1);

      handlerRegistry.register(new InteractionHandler()); // 6 types (click, hover, type, input, focus, blur)
      expect(handlerRegistry.getHandlerCount()).toBe(7);

      handlerRegistry.register(new WaitHandler()); // 1 type
      expect(handlerRegistry.getHandlerCount()).toBe(8);
    });
  });
});
