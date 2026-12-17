import { create, type MessageInitShape } from '@bufbuild/protobuf';
import {
  ActionDefinitionSchema,
  ActionType,
  DragDropParamsSchema,
  GestureParamsSchema,
  GestureType,
  SwipeDirection,
} from '@vrooli/proto-types/browser-automation-studio/v1/actions/action_pb';
import { createMockContext, createMockPage, createTestConfig } from '../../helpers';
import { GestureHandler } from '../../../src/handlers/gesture';
import { logger, metrics } from '../../../src/utils';

function setup() {
  const source = {
    scrollIntoViewIfNeeded: jest.fn().mockResolvedValue(undefined),
    boundingBox: jest.fn().mockResolvedValue({ x: 10, y: 20, width: 40, height: 20 }),
    dragTo: jest.fn().mockResolvedValue(undefined),
  };
  const canvas = {
    scrollIntoViewIfNeeded: jest.fn().mockResolvedValue(undefined),
    boundingBox: jest.fn().mockResolvedValue({ x: 100, y: 100, width: 400, height: 300 }),
    evaluate: jest.fn().mockResolvedValue({ x: 4, y: 2 }),
  };
  const mouse = {
    move: jest.fn().mockResolvedValue(undefined),
    down: jest.fn().mockResolvedValue(undefined),
    up: jest.fn().mockResolvedValue(undefined),
    click: jest.fn(),
    wheel: jest.fn().mockResolvedValue(undefined),
    dblclick: jest.fn(),
  };
  const keyboard = {
    down: jest.fn().mockResolvedValue(undefined),
    up: jest.fn().mockResolvedValue(undefined),
    press: jest.fn().mockResolvedValue(undefined),
    insertText: jest.fn(),
    type: jest.fn(),
  };
  const page = createMockPage({ mouse, keyboard });
  page.locator.mockImplementation(
    (selector) => (selector === '#canvas' ? canvas : source) as ReturnType<typeof page.locator>
  );
  const context = {
    page,
    browserContext: createMockContext(),
    config: createTestConfig(),
    logger,
    metrics,
    sessionId: 'gesture',
  };
  const run = (input: MessageInitShape<typeof ActionDefinitionSchema>) =>
    new GestureHandler().execute(
      { index: 0, nodeId: 'first', action: create(ActionDefinitionSchema, input) },
      context
    );
  const drag = (value: MessageInitShape<typeof DragDropParamsSchema>) =>
    run({ type: ActionType.DRAG_DROP, params: { case: 'dragDrop', value } });
  const gesture = (value: MessageInitShape<typeof GestureParamsSchema>) =>
    run({ type: ActionType.GESTURE, params: { case: 'gesture', value } });
  return { source, canvas, mouse, keyboard, page, drag, gesture, run };
}

describe('GestureHandler', () => {
  it('moves from the source center by the signed displacement', async () => {
    const { drag, mouse } = setup();
    const result = await drag({ sourceSelector: '#source', offsetX: 20, offsetY: -10 });
    expect(result.success).toBe(true);
    expect(mouse.down).toHaveBeenCalledTimes(1);
    expect(mouse.up).toHaveBeenCalledTimes(1);
    expect(result.extracted_data).toMatchObject({ target: { position: { x: 50, y: 20 } } });
  });

  it('attempts pointer release without replaying a drag on an uncertain failure', async () => {
    const { drag, mouse } = setup();
    mouse.up.mockRejectedValueOnce(new Error('synthetic drag release failure'));
    const result = await drag({ sourceSelector: '#source', offsetX: 20, offsetY: -10 });
    expect(result.error?.retryable).toBe(false);
    expect(mouse.down).toHaveBeenCalledTimes(1);
    expect(mouse.up).toHaveBeenCalledTimes(2);
  });

  it('uses one native drag between strict locators', async () => {
    const { drag, source, canvas } = setup();
    const result = await drag({ sourceSelector: '#palette-card', targetSelector: '#canvas' });
    expect(result.success).toBe(true);
    expect(source.dragTo).toHaveBeenCalledTimes(1);
    expect(source.dragTo).toHaveBeenCalledWith(
      canvas,
      expect.objectContaining({ targetPosition: undefined })
    );
  });

  it('preserves center offsets on a bordered canvas', async () => {
    const { drag, source, canvas } = setup();
    const result = await drag({
      sourceSelector: '#palette-card',
      targetSelector: '#canvas',
      targetOffsetX: 100,
      targetOffsetY: 50,
    });
    expect(result.extracted_data).toMatchObject({ dragDrop: { target: { x: 400, y: 300 } } });
    expect(source.dragTo).toHaveBeenCalledWith(
      canvas,
      expect.objectContaining({ targetPosition: { x: 296, y: 198 } })
    );
  });

  it('rejects an offset outside the target and refuses a missing target', async () => {
    const { drag, source, mouse } = setup();
    const invalid = await drag({
      sourceSelector: '#source',
      targetSelector: '#canvas',
      targetOffsetX: 201,
    });
    expect(invalid.error?.code).toBe('INVALID_TARGET_OFFSET');
    expect((await drag({ sourceSelector: '#source' })).error?.code).toBe('MISSING_PARAMS');
    expect(source.dragTo).not.toHaveBeenCalled();
    expect(mouse.down).not.toHaveBeenCalled();
  });

  it('rejects a missing direction, absent gesture, mismatched action and unsupported contact', async () => {
    const { gesture, run, mouse } = setup();
    expect((await gesture({ gestureType: GestureType.SWIPE })).error?.code).toBe(
      'INVALID_DIRECTION'
    );
    expect((await gesture({ direction: SwipeDirection.UP })).error?.code).toBe('INVALID_GESTURE');
    expect(
      (
        await run({
          type: ActionType.DRAG_DROP,
          params: { case: 'gesture', value: { gestureType: GestureType.ZOOM } },
        })
      ).success
    ).toBe(false);
    expect((await gesture({ gestureType: GestureType.DOUBLE_TAP })).error?.code).toBe(
      'TOUCH_UNAVAILABLE'
    );
    expect(mouse.down).not.toHaveBeenCalled();
    expect(mouse.wheel).not.toHaveBeenCalled();
  });

  it('applies wheel zoom to the page when no selector is provided', async () => {
    const { gesture, mouse } = setup();
    const result = await gesture({
      gestureType: GestureType.ZOOM,
      scale: 1.2,
      steps: 3,
      wheelDeltaY: -120,
    });
    expect(result.success).toBe(true);
    expect(mouse.wheel).toHaveBeenCalledTimes(3);
    expect(result.extracted_data).toMatchObject({ zoom: { applied: 'wheel' } });
  });

  it('wraps sustained gestures with trace markers and cadence', async () => {
    const { gesture, page, mouse } = setup();
    const result = await gesture({
      gestureType: GestureType.SWIPE,
      direction: SwipeDirection.LEFT,
      selector: '#canvas',
      distance: 100,
      steps: 4,
      stepDelayMs: 2,
      traceLabel: 'graph-pan',
    });
    expect(result.success).toBe(true);
    expect(page.locator).toHaveBeenCalledWith('#canvas');
    expect(page.evaluate).toHaveBeenCalledWith(expect.any(Function), 'bas.gesture.graph-pan.start');
    expect(page.evaluate).toHaveBeenCalledWith(expect.any(Function), 'bas.gesture.graph-pan.end');
    expect(mouse.move).toHaveBeenCalledTimes(5);
    expect(result.extracted_data).toMatchObject({ swipe: { steps: 4, traceLabel: 'graph-pan' } });
  });

  it('keeps Control held for a two-step wheel zoom', async () => {
    const { gesture, mouse, keyboard, page } = setup();
    const result = await gesture({
      gestureType: GestureType.ZOOM,
      selector: '#canvas',
      steps: 2,
      wheelDeltaY: -240,
      ctrlKey: true,
      traceLabel: 'graph-wheel-zoom',
    });
    expect(result.success).toBe(true);
    expect(keyboard.down).toHaveBeenCalledWith('Control');
    expect(mouse.wheel).toHaveBeenCalledTimes(2);
    expect(mouse.wheel).toHaveBeenCalledWith(0, -240);
    expect(keyboard.up).toHaveBeenCalledWith('Control');
    expect(page.evaluate).toHaveBeenCalledWith(
      expect.any(Function),
      'bas.gesture.graph-wheel-zoom.start'
    );
    expect(page.evaluate).toHaveBeenCalledWith(
      expect.any(Function),
      'bas.gesture.graph-wheel-zoom.end'
    );
  });

  it('releases Control even if the wheel fails', async () => {
    const { gesture, mouse, keyboard } = setup();
    mouse.wheel.mockRejectedValueOnce(new Error('lost input'));
    const result = await gesture({ gestureType: GestureType.ZOOM, steps: 2, ctrlKey: true });
    expect(result.success).toBe(false);
    expect(mouse.wheel).toHaveBeenCalledTimes(1);
    expect(keyboard.up).toHaveBeenCalledWith('Control');
  });
});
