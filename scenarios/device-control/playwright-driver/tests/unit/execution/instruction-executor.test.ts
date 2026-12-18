import { create } from '@bufbuild/protobuf';
import { ScreenshotCapturePolicy, StepTelemetryDirectiveSchema } from '@vrooli/proto-types/browser-automation-studio/v1/execution/driver_pb';
import type { HandlerInstruction } from '../../../src/proto';
import type { HandlerRegistry } from '../../../src/handlers';
import type { InstructionHandler } from '../../../src/handlers/base';
import type { HandlerResult } from '../../../src/outcome';
import type { Metrics } from '../../../src/utils/metrics';
import type { ExecutionContext } from '../../../src/execution';
import type { Page, BrowserContext } from 'playwright-core';
import type { Logger } from '../../../src/utils/logger';

jest.mock('../../../src/telemetry', () => ({
  TelemetryOrchestrator: jest.fn(),
}));

jest.mock('../../../src/outcome', () => ({
  buildStepOutcome: jest.fn(jest.requireActual<typeof import('../../../src/outcome')>('../../../src/outcome').buildStepOutcome),
}));

jest.mock('../../../src/proto', () => ({
  ...jest.requireActual<typeof import('../../../src/proto')>('../../../src/proto'),
	CompiledInstructionSchema: {},
	parseProtoLenient: jest.fn(),
	toHandlerInstruction: jest.fn(),
	getActionType: jest.fn().mockReturnValue('click'),
}));

import { TelemetryOrchestrator } from '../../../src/telemetry';
import { buildStepOutcome } from '../../../src/outcome';
import { parseProtoLenient, toHandlerInstruction } from '../../../src/proto';
import { executeInstruction, validateInstruction } from '../../../src/execution';
import { createTestConfig } from '../../helpers/test-config';

const typedAction = {} as HandlerInstruction['action'];

const createTestRegistry = (execute: InstructionHandler['execute']): HandlerRegistry => {
  const handler: InstructionHandler = {
    getSupportedTypes: (): string[] => ['click'],
    execute,
  };
  return { getHandler: (): InstructionHandler => handler } as unknown as HandlerRegistry;
};

describe('Instruction executor', () => {
  const observeInstructionDuration = jest.fn();
  const incrementInstructionErrors = jest.fn();
  const mockMetrics = {
    instructionDuration: { observe: observeInstructionDuration },
    instructionErrors: { inc: incrementInstructionErrors },
  } as unknown as Metrics;

  const mockPage = {
    url: jest.fn().mockReturnValue('https://example.com'),
  } as unknown as Page;

  const mockContext = {} as unknown as BrowserContext;

  const baseContext: ExecutionContext = {
    page: mockPage,
    browserContext: mockContext,
    config: createTestConfig(),
    logger: console as unknown as Logger,
    metrics: mockMetrics,
    sessionId: 'session-123',
  };

  const mockTelemetryInstance = {
    start: jest.fn(),
    collectForStep: jest.fn().mockResolvedValue({
      screenshot: { data: Buffer.from('abc'), mediaType: 'image/png', width: 100, height: 100, requested_extent: 'viewport', actual_extent: 'viewport', degraded: false },
      domSnapshot: { html: '<html></html>', preview: '<html></html>' },
    }),
    dispose: jest.fn(),
  };

  beforeEach(() => {
    jest.clearAllMocks();
    (TelemetryOrchestrator as jest.Mock).mockImplementation(() => mockTelemetryInstance);
  });

  describe('validateInstruction', () => {
    it('rejects invalid structures early', () => {
		const missingIndex = validateInstruction({ node_id: 'node-1', action: { type: 'ACTION_TYPE_CLICK' } });
      expect(missingIndex.valid).toBe(false);

		const missingNode = validateInstruction({ index: 0, action: { type: 'ACTION_TYPE_CLICK' } });
      expect(missingNode.valid).toBe(false);

		const missingType = validateInstruction({ index: 0, node_id: 'node-1' });
      expect(missingType.valid).toBe(false);

		const missingParams = validateInstruction({ index: 0, node_id: 'node-1', action: {} });
      expect(missingParams.valid).toBe(false);
    });

    it.each([-1, 1.25, 2 ** 31, Number.NaN])('rejects a non-int32 step index before dispatch (%s)', index => {
      expect(validateInstruction({ index, node_id: 'test', action: { type: 2 } })).toMatchObject({ valid: false });
      expect(parseProtoLenient).not.toHaveBeenCalled();
    });

    it('parses valid instructions and returns handler format', () => {
      const handlerInstruction: HandlerInstruction = {
        index: 1,
        nodeId: 'node-1',
			action: typedAction,
      };

      (parseProtoLenient as jest.Mock).mockReturnValue({
        index: 1,
        nodeId: 'node-1',
			action: typedAction,
      });
      (toHandlerInstruction as jest.Mock).mockReturnValue(handlerInstruction);

      const result = validateInstruction({
        index: 1,
        node_id: 'node-1',
			action: { type: 'ACTION_TYPE_CLICK' },
      });

      expect(result.valid).toBe(true);
      if (result.valid) {
        expect(result.instruction).toBe(handlerInstruction);
      }
    });
  });

  describe('executeInstruction', () => {
    it('acknowledges live input without starting page evidence collectors', async () => {
      const run = jest.fn().mockResolvedValue({ success: true });
      const result = await executeInstruction({
        index: 0, nodeId: 'live', action: typedAction,
        telemetry: create(StepTelemetryDirectiveSchema, { receiptOnly: true }),
      }, baseContext, createTestRegistry(run));
      expect(result.success).toBe(true);
      expect(run).toHaveBeenCalledTimes(1);
      expect(TelemetryOrchestrator).not.toHaveBeenCalled();
    });

    it('keeps a private Android step inside one app page without collecting page content', async () => {
      let origin = 'https://app.test';
      const page = { url: () => origin + '/private?account=hidden' } as Page;
      const context: ExecutionContext = {
        ...baseContext, page, browserContext: { pages: () => [page] } as BrowserContext,
        electronTarget: {
          target_kind: 'android-webview', target_id: 'app', cdp_endpoint: 'http://127.0.0.1:4000',
          renderer_id: 'only', renderer_url: origin, scenario_name: 'org.example.app',
          artifact_digest: '', context_id: 'lease', cdp_transport: 'loopback-authenticated',
        },
      };
      const instruction = {
        index: 0, nodeId: 'one', action: typedAction,
        telemetry: create(StepTelemetryDirectiveSchema, { screenshot: ScreenshotCapturePolicy.NEVER }),
      };
      const run = jest.fn().mockResolvedValue({ success: true });
      const result = await executeInstruction(instruction, context, createTestRegistry(run));
      expect(result.success).toBe(true);
      expect(result.finalUrl).toBe(origin + '/');
      expect(TelemetryOrchestrator).not.toHaveBeenCalled();
      run.mockImplementationOnce(() => { origin = 'https://next.test'; return Promise.resolve({ success: true }); });
      const changed = await executeInstruction(instruction, context, createTestRegistry(run));
      expect(changed.success).toBe(false);
      expect(changed.failure?.code).toBe('WEBVIEW_PAGE_CHANGED');
      expect(changed.failure?.retryable).toBe(false);
      expect(changed.finalUrl).toBe('https://app.test/');
      await expect(executeInstruction(instruction, context, createTestRegistry(run))).rejects.toThrow('approved app page');
      expect(run).toHaveBeenCalledTimes(2);
    });

    it('executes handler and returns outcomes on success', async () => {
      const instruction: HandlerInstruction = {
        index: 0,
        nodeId: 'node-1',
			action: typedAction,
      };

      const handlerResult: HandlerResult = { success: true };

      const executeHandler = jest.fn().mockResolvedValue(handlerResult);
      const handler: InstructionHandler = {
        getSupportedTypes: (): string[] => ['click'],
        execute: executeHandler,
      };
      const getHandler = jest.fn<InstructionHandler, [HandlerInstruction]>().mockReturnValue(handler);
      const handlerRegistry = { getHandler } as unknown as HandlerRegistry;


      const result = await executeInstruction(instruction, baseContext, handlerRegistry);

      expect(getHandler).toHaveBeenCalledWith(instruction);
      expect(executeHandler).toHaveBeenCalledWith(instruction, baseContext);
      expect(mockTelemetryInstance.start).toHaveBeenCalled();
      // This instruction carries no telemetry directive, so the capture policy
      // must resolve to "capture" — the pre-directive default.
      expect(mockTelemetryInstance.collectForStep).toHaveBeenCalledWith(handlerResult, {
        skipScreenshot: false,
      });
      expect(mockTelemetryInstance.dispose).toHaveBeenCalled();
      expect(result.success).toBe(true);
      expect(result.screenshot?.data).toEqual(Buffer.from('abc'));
      expect(observeInstructionDuration).toHaveBeenCalledWith(
        { type: 'click', success: 'true' },
        expect.any(Number)
      );
      expect(incrementInstructionErrors).not.toHaveBeenCalled();
    });

    it('records errors when handler fails', async () => {
      const instruction: HandlerInstruction = {
        index: 0,
        nodeId: 'node-1',
			action: typedAction,
      };

      const handlerResult: HandlerResult = {
        success: false,
        error: { code: 'TIMEOUT', message: 'timeout', kind: 'timeout' },
      };

      const executeHandler = jest.fn().mockResolvedValue(handlerResult);
      const handlerRegistry = createTestRegistry(executeHandler);


      await executeInstruction(instruction, baseContext, handlerRegistry);

      expect(incrementInstructionErrors).toHaveBeenCalledWith({
        type: 'click',
        error_kind: 'timeout',
      });
    });

    it('captures failure evidence before releasing a thrown handler operation', async () => {
      const instruction: HandlerInstruction = {
        index: 0,
        nodeId: 'node-1',
			action: typedAction,
      };

      const executeHandler = jest.fn().mockRejectedValue(new Error('boom'));
      const handlerRegistry = createTestRegistry(executeHandler);

      const result = await executeInstruction(instruction, baseContext, handlerRegistry);
      expect(result.success).toBe(false);
      expect(result.failure?.code).toBe('INSTRUCTION_OUTCOME_UNCERTAIN');
      expect(result.failure?.retryable).toBe(false);
      expect(result.failure?.message).not.toContain('boom');
      expect(mockTelemetryInstance.collectForStep).toHaveBeenCalledWith(expect.objectContaining({ success: false }), { skipScreenshot: false });
      expect(result.screenshot).toBeDefined();
      expect(executeHandler).toHaveBeenCalledTimes(1);
      expect(mockTelemetryInstance.dispose).toHaveBeenCalledTimes(1);
    });
    it.each(['start', 'collect', 'build'])('releases collectors after a %s failure', async (site) => {
      const instruction = { index: 0, nodeId: 'fault', action: typedAction };
      const execute = jest.fn().mockResolvedValue({ success: true });
      const registry = createTestRegistry(execute);
      const fail = (): never => { throw new Error(`${site} fault`); };
      if (site === 'start') mockTelemetryInstance.start.mockRejectedValueOnce(new Error('start fault'));
      if (site === 'collect') mockTelemetryInstance.collectForStep.mockImplementationOnce(fail);
      if (site === 'build') (buildStepOutcome as jest.Mock).mockImplementationOnce(fail);
      await expect(executeInstruction(instruction, baseContext, registry)).rejects.toThrow(`${site} fault`);
      expect(mockTelemetryInstance.dispose).toHaveBeenCalledTimes(1);
      expect(execute).toHaveBeenCalledTimes(site === 'start' ? 0 : 1);
    });

    it('retains capture and the known result when a metrics observer throws', async () => {
      observeInstructionDuration.mockImplementationOnce(() => { throw new Error('metrics unavailable'); });
      const execute = (): Promise<HandlerResult> => Promise.resolve({ success: true });
      const registry = createTestRegistry(execute);
      const result = await executeInstruction({ index: 0, nodeId: 'metrics', action: typedAction }, baseContext, registry);
      expect(result.success).toBe(true);
      expect(result.screenshot).toBeDefined();
      expect(mockTelemetryInstance.dispose).toHaveBeenCalledTimes(1);
    });

    it.each([true, false])('reports partial evidence while preserving a declared failure (handler success=%s)', async (success) => {
      const declaredError = { code: 'ASSERTION_FAILED', kind: 'engine', message: 'expected button absent', retryable: false };
      const execute = (): Promise<HandlerResult> =>
        Promise.resolve({ success, error: success ? undefined : declaredError });
      const registry = createTestRegistry(execute);
      mockTelemetryInstance.collectForStep.mockResolvedValueOnce({ captureErrors: ['dom'], consoleLogs: [{ text: 'available' }] });
      const result = await executeInstruction({ index: 0, nodeId: 'partial', action: typedAction }, baseContext, registry);
      expect(result.success).toBe(false);
      expect(result.failure).toMatchObject(success ? { code: 'INSTRUCTION_EVIDENCE_FAILED', retryable: false } : { code: declaredError.code, retryable: false });
      expect(result.consoleLogs).toMatchObject([{ text: 'available' }]);
      expect(result.notes.telemetry_errors).toBe('["dom"]');
      expect(mockTelemetryInstance.dispose).toHaveBeenCalledTimes(1);
    });

  });
});
