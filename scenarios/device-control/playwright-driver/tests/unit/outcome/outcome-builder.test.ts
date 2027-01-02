import { create, fromBinary, toBinary } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { BoundingBoxSchema } from '@vrooli/proto-types/browser-automation-studio/v1/base/geometry_pb';
import { ElementMetaSchema } from '@vrooli/proto-types/browser-automation-studio/v1/domain/selectors_pb';
import {
  FailureKind, FailureSource, StepOutcomeSchema, type StepOutcome,
} from '@vrooli/proto-types/browser-automation-studio/v1/execution/driver_pb';
import { buildStepOutcome, type BuildOutcomeParams } from '../../../src/outcome';
import { jsonValueToPlain } from '../../../src/proto';
import { createTypedInstruction } from '../../helpers';

const startedAt = new Date('2024-01-01T00:00:00.000Z');
const completedAt = new Date('2024-01-01T00:00:01.000Z');
const timestamp = timestampFromDate(completedAt);

function receipt(input: Partial<BuildOutcomeParams>): StepOutcome {
  const outcome = buildStepOutcome({
    instruction: createTypedInstruction('click', { selector: '#target' }, { index: 5, nodeId: 'target' }),
    result: { success: true },
    startedAt, completedAt, finalUrl: 'https://fixture.test/page',
    ...input,
  });
  return fromBinary(StepOutcomeSchema, toBinary(StepOutcomeSchema, outcome));
}

describe('Binary instruction receipt', () => {
  it.each([true, false])('retains a typed condition and false operands (%s)', outcome => {
    const { condition } = receipt({
      result: { success: true, condition: { type: 'expression', outcome, negated: true, actual: false, expected: true } },
    });
    expect(condition).toMatchObject({
      type: 'expression', outcome, negated: true,
      actual: { kind: { case: 'boolValue', value: false } },
      expected: { kind: { case: 'boolValue', value: true } },
    });
  });

  it('retains element context, a measured point, evidence timing and failure classification', () => {
    const elementMeta = create(ElementMetaSchema, { tagName: 'button', isVisible: true, isEnabled: true });
    const boundingBox = create(BoundingBoxSchema, { x: 10, y: 20, width: 100, height: 40 });
    const clickPosition = { x: 42.25, y: 25.5 };
    const data = Uint8Array.of(0, 255, 129, 77);
    const outcome = receipt({
      result: {
        success: false,
        error: { message: 'not ready', code: 'TIMED_OUT', kind: 'timeout', retryable: true },
        elementContext: { selector: '#target', confidence: 0.8, matchCount: 2, elementMeta, boundingBox },
        clickPosition,
      },
      screenshot: {
        data, width: 800, height: 600, mediaType: 'image/jpeg', captureTime: timestamp,
        requested_extent: 'full_page', actual_extent: 'full_page', degraded: true,
      },
      domSnapshot: { html: '<html></html>', preview: '<html>', collectedAt: timestamp },
      consoleLogs: [{ type: 'log', text: 'hello', timestamp }],
      networkEvents: [{ type: 'response', url: 'https://fixture.test/page', timestamp, status: 200, ok: true, resourceType: 'document' }],
    });
    expect(outcome).toMatchObject({
      stepIndex: 5, nodeId: 'target', stepType: 'click', success: false, durationMs: 1000,
      failure: {
        kind: FailureKind.TIMEOUT, source: FailureSource.ENGINE, code: 'TIMED_OUT',
        message: 'not ready', retryable: true, occurredAt: timestamp,
      },
      screenshot: { data, mediaType: 'image/jpeg', width: 800, height: 600, captureTime: timestamp },
      domSnapshot: { html: '<html></html>', preview: '<html>', collectedAt: timestamp },
      consoleLogs: [{ text: 'hello', timestamp }],
      networkEvents: [{ resourceType: 'document', status: 200, ok: true, timestamp }],
      notes: {
        screenshot_requested_extent: 'full_page', screenshot_actual_extent: 'full_page',
        screenshot_media_type: 'image/jpeg', screenshot_degraded: 'true',
      },
      clickPosition, elementBoundingBox: boundingBox, focusedElement: { selector: '#target', boundingBox },
      elementSnapshot: elementMeta, usedSelector: '#target', selectorConfidence: 0.8, selectorMatchCount: 2,
    });
  });

  it('keeps generated assertion evidence separate from similarly named user data', () => {
    const value = { boolValue: false, mixed: [null, 2.5, 'hello', true], empty: {}, nested: { text: 'ok' } };
    const outcome = receipt({
      result: {
        success: false,
        assertion: { mode: 'text_equals', success: false, actual: '', expected: false, caseSensitive: true },
        extracted_data: { assertion: value, count: 7, clickPosition: { x: 1, y: 2 } },
      },
    });
    expect(outcome.failure?.code).toBe('ASSERTION_FAILED');
    expect(outcome.assertion?.caseSensitive).toBe(true);
    expect(jsonValueToPlain(outcome.assertion?.actual)).toBe('');
    expect(jsonValueToPlain(outcome.assertion?.expected)).toBe(false);
    expect(jsonValueToPlain(outcome.extractedData.assertion)).toEqual(value);
    expect(outcome.extractedData.count?.kind).toEqual({ case: 'intValue', value: 7n });
    expect(outcome.clickPosition).toBeUndefined();
  });

  it.each([
    'Authorization: Bearer sentinel-on-wire',
    'Request failed at https://name:sentinel-on-wire@fixture.test/load?code=sentinel-on-wire',
    'Browser could not continue with valid cookie: session=sentinel-on-wire',
    'Error: {"password":"sentinel-on-wire"}',
  ])('suppresses credentials in both failure and assertion diagnostics (%#)', message => {
    const outcome = receipt({
      result: {
        success: false,
        error: { message, code: 'INSTRUCTION_FAILED', kind: 'engine' },
        assertion: { message, mode: 'text_equals', success: false, actual: 'Found', expected: 'Wanted' },
      },
    });
    expect(outcome.failure?.message).toBeTruthy();
    expect(outcome.assertion?.message).toBeTruthy();
    expect(outcome.failure?.message).not.toContain('sentinel-on-wire');
    expect(outcome.assertion?.message).not.toContain('sentinel-on-wire');
    expect(jsonValueToPlain(outcome.assertion?.actual)).toBe('Found');
    expect(jsonValueToPlain(outcome.assertion?.expected)).toBe('Wanted');
  });

  it('retains the useful assertion explanation on both typed paths', () => {
    const message = 'Expected two browser tabs, found one';
    const outcome = receipt({ result: { success: false, assertion: { message, success: false } } });
    expect(outcome.failure?.message).toBe(message);
    expect(outcome.assertion?.message).toBe(message);
  });

  it('suppresses private input and captured page content even on failure', () => {
    const instruction = createTypedInstruction('input', { selector: '#field', value: 'marker' });
    if (instruction.action.params.case !== 'input') throw new Error('fixture is not an input');
    instruction.action.params.value.isSensitive = true;
    const outcome = receipt({
      instruction, finalUrl: 'https://fixture.test/?token=marker',
      result: {
        success: false, error: { message: 'marker', code: 'INPUT_FAILED', kind: 'engine' },
        elementContext: { selector: '#marker', confidence: 1, matchCount: 1 },
        extracted_data: { value: 'marker' },
      },
      screenshot: { data: Buffer.from('marker'), mediaType: 'image/png', width: 1, height: 1,
        requested_extent: 'viewport', actual_extent: 'viewport', degraded: false },
      domSnapshot: { html: '<input value="marker">' }, consoleLogs: [{ text: 'marker' }],
      networkEvents: [{ url: 'https://fixture.test/?token=marker' }],
    });
    expect(outcome.failure?.code).toBe('INPUT_FAILED');
    expect(Buffer.from(toBinary(StepOutcomeSchema, outcome)).includes('marker')).toBe(false);
    expect(outcome.screenshot).toBeUndefined();
    expect(outcome.domSnapshot).toBeUndefined();
  });

  it('bounds recursive values before receipt retention', () => {
    const cyclic: Record<string, unknown> = {};
    cyclic.self = cyclic;
    expect(() => receipt({ result: { success: true, extracted_data: cyclic } })).toThrow(/deeply nested/);
  });
});
