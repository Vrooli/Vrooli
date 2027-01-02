import { toJson } from '@bufbuild/protobuf';
import {
  acknowledgeTimelineEntries,
  bufferTimelineEntry,
  initRecordingBuffer,
  removeRecordingBuffer,
} from '../../../src/recording/io/buffer';
import {
  createNavigateTimelineEntry,
  rawBrowserEventToTimelineEntry,
  timelineEntryToJson,
  TimelineEntrySchema,
  type RawBrowserEvent,
} from '../../../src/proto/recording';

function createRawInputEvent(attributes: Record<string, string>, secret: string): RawBrowserEvent {
  return {
    actionType: 'input',
    timestamp: Date.now(),
    selector: { primary: '#credential', candidates: [] },
    elementMeta: {
      tagName: 'INPUT',
      innerText: secret,
      attributes: { ...attributes, value: secret, 'data-secret': secret },
      isVisible: true,
      isEnabled: true,
    },
    url: 'https://example.test/login',
    payload: { text: secret, value: secret },
  };
}

describe('recording timeline sensitive-value redaction', () => {
  it.each([Number.NaN, Number.POSITIVE_INFINITY, Number.NEGATIVE_INFINITY])(
    'converts invalid event time %s to the same retry-stable sentinel',
    (timestamp) => {
      const raw = {
        ...createRawInputEvent({ type: 'text' }, 'ordinary value'),
        id: 'invalid-time-retry',
        timestamp,
      };
      const context = { sessionId: 'synthetic-session', sequenceNum: 3 };

      const first = rawBrowserEventToTimelineEntry(raw, context);
      const retry = rawBrowserEventToTimelineEntry(raw, context);

      expect(timelineEntryToJson(retry)).toEqual(timelineEntryToJson(first));
      expect(first.timestamp?.seconds).toBe(0n);
      expect(first.action?.metadata?.capturedAt?.seconds).toBe(0n);
      const sessionId = `invalid-time-${String(timestamp)}`;
      initRecordingBuffer(sessionId);
      try {
        expect(bufferTimelineEntry(sessionId, first)).toBe(true);
        expect(bufferTimelineEntry(sessionId, retry)).toBe(false);
      } finally {
        acknowledgeTimelineEntries(sessionId, [first.id]);
        removeRecordingBuffer(sessionId);
      }
    }
  );

  it.each([
    ['https://shop.example', 'https://shop.example/', false],
    ['https://shop.example/cart', 'https://shop.example/cart', false],
    ['https://shop.example/cart?key=private#code', 'https://shop.example/cart', true],
    ['https://shop.example/%6fauth/private', 'https://shop.example', true],
    ['https://shop.example/password/private', 'https://shop.example', true],
    ['https://name:private@shop.example/cart', '', true],
    ['data:text/html,private', '', true],
    ['https://shop.example/%zzprivate', '', true],
  ] as const)('keeps only reviewable evidence for %s', (url, safe, needsReview) => {
    const entry = createNavigateTimelineEntry(url, { sessionId: 'private', sequenceNum: 0 });
    expect(entry.action?.params).toMatchObject({ case: 'navigate', value: { url: safe } });
    expect(entry.telemetry?.url).toBe(safe);
    expect(!!entry.context?.needsConfirmation).toBe(needsReview);
  });

  it('preserves observed cursor position separately from click position', () => {
    const base = createRawInputEvent({ type: 'text' }, 'value');
    const observed = rawBrowserEventToTimelineEntry(
      {
        ...base,
        actionType: 'hover',
        cursorPos: { x: 31, y: 47 },
      },
      { sessionId: 'synthetic-session', sequenceNum: 3 }
    );
    expect(observed.telemetry?.cursorPosition).toMatchObject({ x: 31, y: 47 });
    expect(observed.telemetry?.clickPosition).toBeUndefined();

    const clicked = rawBrowserEventToTimelineEntry(
      {
        ...base,
        actionType: 'click',
        cursorPos: { x: 53, y: 71 },
      },
      { sessionId: 'synthetic-session', sequenceNum: 4 }
    );
    expect(clicked.telemetry?.cursorPosition).toMatchObject({ x: 53, y: 71 });
    expect(clicked.telemetry?.clickPosition).toMatchObject({ x: 53, y: 71 });
  });

  it.each([
    ['password type', { type: 'password' }],
    ['hidden type', { type: 'hidden' }],
    ['one-time-code autocomplete', { type: 'text', autocomplete: 'section-login one-time-code' }],
  ])('omits sensitive values for %s even when raw events contain them', (_label, attributes) => {
    const secret = 'BAS_SYNTHETIC_CONVERTER_SECRET_8c21';
    const entry = rawBrowserEventToTimelineEntry(createRawInputEvent(attributes, secret), {
      sessionId: 'synthetic-session',
      sequenceNum: 1,
    });
    const serialized = JSON.stringify(toJson(TimelineEntrySchema, entry));

    expect(serialized).not.toContain(secret);
    expect(entry.action?.params?.case).toBe('input');
    if (entry.action?.params?.case === 'input') {
      expect(entry.action.params.value.value).toBe('');
    }
    expect(entry.action?.metadata?.elementSnapshot?.innerText).toBe('');
    expect(entry.action?.metadata?.elementSnapshot?.attributes).not.toHaveProperty('value');
    expect(entry.action?.metadata?.elementSnapshot?.attributes).not.toHaveProperty('data-secret');
  });

  it('keeps ordinary text input as an unresolved parameter', () => {
    const value = 'ordinary workflow input';
    const entry = rawBrowserEventToTimelineEntry(createRawInputEvent({ type: 'text' }, value), {
      sessionId: 'synthetic-session',
      sequenceNum: 1,
    });

    expect(entry.action?.params?.case).toBe('input');
    if (entry.action?.params?.case === 'input') {
      expect(entry.action.params.value.value).toBe('');
      expect(entry.context?.needsConfirmation).toBe(true);
      expect(JSON.stringify(timelineEntryToJson(entry))).not.toContain(value);
    }
  });

  it('preserves the emitting tab identity in timeline telemetry', () => {
    const entry = rawBrowserEventToTimelineEntry(
      {
        ...createRawInputEvent({ type: 'text' }, 'value'),
        driverPageId: 'recorded-tab-two',
      },
      {
        sessionId: 'synthetic-session',
        sequenceNum: 2,
      }
    );

    expect(entry.telemetry?.driverPageId).toBe('recorded-tab-two');
    expect(timelineEntryToJson(entry).telemetry).toMatchObject({
      driverPageId: 'recorded-tab-two',
    });
  });
});
