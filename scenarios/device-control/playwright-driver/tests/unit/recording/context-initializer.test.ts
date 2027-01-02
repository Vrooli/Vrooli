import type { BrowserContext, Frame, Page } from 'playwright-core';
import { createRecordingContextInitializer } from '../../../src/recording/io/context-initializer';
import type { RawBrowserEvent } from '../../../src/recording/types';
import { rawBrowserEventToTimelineEntry } from '../../../src/proto/recording';
import {
  acknowledgeTimelineEntries,
  bufferTimelineEntry,
  getTimelineEntries,
  removeRecordingBuffer,
} from '../../../src/recording/io/buffer';

const event: RawBrowserEvent = {
  id: 'event-1',
  recordingId: 'recording-1',
  timestamp: 1234,
  actionType: 'click',
  selector: { primary: '#open', candidates: [] },
  elementMeta: { tagName: 'button', isVisible: true, isEnabled: true },
  url: 'https://example.test/',
  payload: { text: 'Open' },
};
const root = { parentFrame: () => null } as unknown as Frame;

function fixture() {
  const page = {} as Page;
  const binding = { dispose: jest.fn() };
  const script = { dispose: jest.fn() };
  const expose = jest.fn().mockResolvedValue(binding);
  const register = jest.fn().mockResolvedValue(script);
  const context = {
    pages: () => [],
    on: jest.fn(),
    off: jest.fn(),
    exposeBinding: expose,
    addInitScript: register,
  } as unknown as BrowserContext;
  const recorder = createRecordingContextInitializer();
  const submit = (raw = event, frame = root): Promise<string> =>
    (
      expose.mock.calls[0]?.[1] as (
        source: { page: Page; frame: Frame },
        raw: RawBrowserEvent
      ) => Promise<string>
    )({ page, frame }, raw);
  return { recorder, context, expose, register, binding, script, submit };
}

describe('Recording context', () => {
  it('acquires exactly one binding, init script and listener and releases each on stop', async () => {
    const { recorder, context, expose, register, binding, script } = fixture();
    await Promise.all([recorder.initialize(context), recorder.initialize(context)]);
    await recorder.initialize(context);
    expect(expose).toHaveBeenCalledTimes(1);
    expect(register).toHaveBeenCalledTimes(1);
    expect(context.on).toHaveBeenCalledTimes(1);
    expect(recorder.hasBinding()).toBe(true);
    expect(() => recorder.initialize(fixture().context)).toThrow('another browser context');
    await recorder.dispose();
    await recorder.dispose();
    expect(script.dispose).toHaveBeenCalledTimes(1);
    expect(binding.dispose).toHaveBeenCalledTimes(1);
    expect(context.off).toHaveBeenCalledWith('page', (context.on as jest.Mock).mock.calls[0][1]);
    expect(recorder.isInitialized()).toBe(false);
  });

  it('rolls back incomplete installation so a retry can expose the binding', async () => {
    const { recorder, register, expose, context, binding } = fixture();
    register.mockRejectedValueOnce(new Error('page closed'));
    await expect(recorder.initialize(context)).rejects.toThrow('page closed');
    expect(binding.dispose).toHaveBeenCalledTimes(1);
    expect(recorder.hasBinding()).toBe(false);
    await recorder.initialize(context);
    expect(expose).toHaveBeenCalledTimes(2);
    expect(recorder.isInitialized()).toBe(true);
  });

  it('discards probes and unsupported actions without retaining page data in diagnostics', async () => {
    const { recorder, context, submit } = fixture();
    const consume = jest.fn();
    await recorder.initialize(context);
    await expect(submit()).rejects.toThrow('no active consumer');
    recorder.setEventHandler(consume);
    for (const actionType of ['diagnostic-test', 'private-event-name', 'evaluate', 'constructor']) {
      await expect(submit({ ...event, actionType })).rejects.toThrow('was not accepted');
    }
    expect(consume).not.toHaveBeenCalled();
    expect(recorder.getDeliveryStats()).toMatchObject({
      eventsReceived: 5,
      eventsWithErrors: 4,
      eventsProcessed: 0,
      lastEventType: 'unknown',
      eventsDroppedNoHandler: 1,
    });
    recorder.resetStats();
    expect(recorder.getDeliveryStats().eventsReceived).toBe(0);
    expect(recorder.hasEventHandler()).toBe(true);
    await recorder.dispose();
    expect(recorder.hasEventHandler()).toBe(false);
  });

  it('admits across frames in observation order while a receipt is pending', async () => {
    const { recorder, context, submit } = fixture();
    const order: string[] = [];
    let acknowledge!: () => void;
    const receipt = new Promise<void>((resolve) => {
      acknowledge = resolve;
    });
    let resolvePath!: (path: string) => void;
    const path = new Promise<string>((resolve) => {
      resolvePath = resolve;
    });
    const child = {
      parentFrame: () => root,
      frameElement: () => Promise.resolve({ evaluate: () => path, dispose: jest.fn() }),
    } as unknown as Frame;
    await recorder.initialize(context);
    recorder.setEventHandler((input) => {
      order.push(input.id ?? 'missing');
      if (input.id === event.id) return receipt;
    });
    const first = submit(event, child);
    const navigation = recorder.enqueueObservation('navigation', (id) => {
      order.push(id);
    });
    const next = submit({ ...event, id: 'top-level' });
    try {
      await new Promise((resolve) => setImmediate(resolve));
      expect(order).toEqual([]);
      resolvePath('#child');
      await next;
      expect(order).toEqual([event.id, 'navigation', 'top-level']);
    } finally {
      resolvePath('#child');
      acknowledge();
      await Promise.all([first, navigation, next]);
      await recorder.dispose();
    }
  });

  it('pins the actual frame and tab across a lost receipt, even after detachment', async () => {
    const { recorder, context, submit } = fixture();
    const sessionId = 'binding-retry';
    const element = { evaluate: jest.fn().mockResolvedValue('#panel'), dispose: jest.fn() };
    const frame = {
      parentFrame: () => root,
      frameElement: jest
        .fn()
        .mockResolvedValueOnce(element)
        .mockRejectedValue(new Error('detached')),
    } as unknown as Frame;
    const insertions: boolean[] = [];
    const accept = jest.fn((raw: RawBrowserEvent) => {
      const entry = rawBrowserEventToTimelineEntry(raw, { sessionId, sequenceNum: 0 });
      insertions.push(bufferTimelineEntry(sessionId, entry));
      if (insertions.length === 1) throw new Error('private journal failure');
    });
    recorder.setEventHandler(
      accept,
      jest.fn().mockReturnValueOnce('actual-tab').mockReturnValue('later-tab')
    );
    await recorder.initialize(context);
    const forged = { ...event, framePath: ['#other'], driverPageId: 'other-tab' };
    try {
      await expect(submit(forged, frame)).rejects.toThrow(/^Recording event was not accepted$/);
      await expect(submit(forged, frame)).resolves.toBe(event.id);
      await expect(submit({ ...forged, timestamp: 4000 }, frame)).rejects.toThrow(
        'was not accepted'
      );
      expect(insertions).toEqual([true, false]);
      expect(element.dispose).toHaveBeenCalledTimes(1);
      for (const [raw] of accept.mock.calls) {
        expect(raw).toMatchObject({ framePath: ['#panel'], driverPageId: 'actual-tab' });
      }
      expect(getTimelineEntries(sessionId)).toHaveLength(1);
      expect(getTimelineEntries(sessionId)[0].telemetry?.framePath).toEqual(['#panel']);
      expect(recorder.getDeliveryStats()).toMatchObject({
        eventsProcessed: 1,
        eventsWithErrors: 2,
      });
    } finally {
      acknowledgeTimelineEntries(
        sessionId,
        getTimelineEntries(sessionId).map((item) => item.id)
      );
      removeRecordingBuffer(sessionId);
    }
  });
});
