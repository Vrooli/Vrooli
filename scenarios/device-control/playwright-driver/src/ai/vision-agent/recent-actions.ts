import type { ActionOutcome } from '../vision-client/types';
import type { ActionHistoryEntry } from './loop-detection';

export type ExecutedAction = ActionHistoryEntry & { success: boolean };

// Select from the same history used for loop detection. Each outcome has
// constant size, independent of typed data, page length and image resolution.
export function recentActions(history: readonly ExecutedAction[], limit: number): ActionOutcome[] {
  if (!Number.isSafeInteger(limit) || limit < 1) return [];
  return history.slice(-limit).map(({ stepNumber, action, context, success }) => ({
    step: stepNumber,
    type: action.type,
    success,
    pageChanged: context.urlChanged,
    ...(action.type === 'scroll' ? { direction: action.direction } : {}),
  }));
}
