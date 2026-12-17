import { ActionType } from '@vrooli/proto-types/browser-automation-studio/v1/actions/action_pb';
import { actionTypeToString } from '../../../src/proto/action-name';
import {
  calculateActionConfidence,
  recordedActionType,
  recordedActionName,
} from '../../../src/recording/action-types';

describe('Recording action boundary', () => {
  it.each([
    'click',
    'input',
    'keyboard',
    'scroll',
    'drag-drop',
    'gesture',
    'select',
    'hover',
    'focus',
    'blur',
  ])('admits %s as a typed observation', (name) => {
    expect(actionTypeToString(recordedActionType(name))).toBe(name);
    expect(recordedActionName(name)).toBe(name);
  });

  it.each([
    'navigate',
    'evaluate',
    'private',
    '__proto__',
    'constructor',
    'type',
    'keyup',
    'dblclick',
    '',
  ])('denies unsupported actions and excludes unknown labels from telemetry (%s)', (name) => {
    expect(recordedActionType(name)).toBe(ActionType.UNSPECIFIED);
    expect(recordedActionName(name)).toBe('unknown');
  });

  describe('actionTypeToString', () => {
    it('returns stable names for enums', () => {
      // actionTypeToString returns lowercase names matching proto convention
      expect(actionTypeToString(ActionType.CLICK)).toBe('click');
      expect(actionTypeToString(ActionType.INPUT)).toBe('input');
      expect(actionTypeToString(ActionType.NAVIGATE)).toBe('navigate');
      expect(actionTypeToString(ActionType.UPLOAD_FILE)).toBe('uploadfile');
      expect(actionTypeToString(ActionType.FRAME_SWITCH)).toBe('frame-switch');
      expect(actionTypeToString(ActionType.NETWORK_MOCK)).toBe('network-mock');
    });
  });

  describe('calculateActionConfidence', () => {
    it('returns 1 for selector-optional actions', () => {
      expect(calculateActionConfidence(ActionType.SCROLL)).toBe(1);
      expect(calculateActionConfidence(ActionType.NAVIGATE)).toBe(1);
    });

    it('returns 0.5 when no selector is provided', () => {
      expect(calculateActionConfidence(ActionType.CLICK)).toBe(0.5);
      expect(calculateActionConfidence(ActionType.CLICK, undefined)).toBe(0.5);
    });

    it('returns 0.5 when selector has no candidates', () => {
      expect(calculateActionConfidence(ActionType.CLICK, { primary: 'div', candidates: [] })).toBe(
        0.5
      );
    });

    it('uses candidate confidence when available', () => {
      const selector = {
        primary: '[data-testid="submit"]',
        candidates: [{ type: 'data-testid', value: '[data-testid="submit"]', confidence: 0.98 }],
      };
      expect(calculateActionConfidence(ActionType.CLICK, selector)).toBeGreaterThanOrEqual(0.85);
    });

    it('boosts confidence for stable selector types', () => {
      const selector = {
        primary: '#main-button',
        candidates: [{ type: 'id', value: '#main-button', confidence: 0.7 }],
      };
      expect(calculateActionConfidence(ActionType.CLICK, selector)).toBeGreaterThanOrEqual(0.85);
    });
  });

  it.each([
    [Number.NaN, 0.5],
    [2, 1],
    [-1, 0],
  ])('bounds unstable selector confidence %s', (value, expected) => {
    expect(
      calculateActionConfidence(ActionType.CLICK, {
        primary: '.card',
        candidates: [{ type: 'css', value: '.card', confidence: value }],
      })
    ).toBe(expected);
  });
});
