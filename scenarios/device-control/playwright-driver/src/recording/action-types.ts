import { ActionType } from '@vrooli/proto-types/browser-automation-studio/v1/actions/action_pb';
import { actionTypeToString } from '../proto/action-name';
import type { RawSelectorSet } from '../proto/recording';
import { adjustConfidenceForStrongType } from './validation/selector-config';

// Only these observations can originate in a document. Navigation comes
// directly from Playwright, never from a page asking the driver to visit a URL.
const observations = new Map(
  [
    ActionType.CLICK,
    ActionType.INPUT,
    ActionType.SELECT,
    ActionType.SCROLL,
    ActionType.HOVER,
    ActionType.DRAG_DROP,
    ActionType.GESTURE,
    ActionType.FOCUS,
    ActionType.BLUR,
    ActionType.KEYBOARD,
  ].map((type) => [actionTypeToString(type), type] as const)
);

export function recordedActionType(name: string): ActionType {
  return observations.get(name) ?? ActionType.UNSPECIFIED;
}

export function recordedActionName(name?: string | null): string {
  return name && observations.has(name) ? name : 'unknown';
}

export function calculateActionConfidence(
  type: ActionType,
  selector?: Pick<RawSelectorSet, 'primary'> & {
    candidates?: Array<{ type: string; value: string; confidence?: number }>;
  }
): number {
  if (type === ActionType.SCROLL || type === ActionType.KEYBOARD || type === ActionType.NAVIGATE)
    return 1;
  const primary = selector?.candidates?.find((candidate) => candidate.value === selector.primary);
  if (!primary) return 0.5;
  const confidence = primary.confidence;
  const bounded =
    typeof confidence === 'number' && Number.isFinite(confidence)
      ? Math.max(0, Math.min(1, confidence))
      : 0.5;
  return adjustConfidenceForStrongType(primary.type, bounded);
}
