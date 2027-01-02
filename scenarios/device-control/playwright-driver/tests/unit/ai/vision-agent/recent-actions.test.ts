import { createActionContext, createHistoryEntry } from '../../../../src/ai/vision-agent/loop-detection';
import { recentActions, type ExecutedAction } from '../../../../src/ai/vision-agent/recent-actions';
import type { BrowserAction } from '../../../../src/ai/action/types';

function executed(action: BrowserAction, step: number, success = true): ExecutedAction {
  const context = createActionContext(action, 'private-before', 'private-after');
  return { ...createHistoryEntry(action, context, step), success };
}

describe('inference history', () => {
  const history = [
    executed({ type: 'navigate', url: 'private-destination' }, 1),
    executed({ type: 'type', text: '🚀'.repeat(8192) }, 2, false),
    executed({ type: 'scroll', direction: 'up', amount: 20 }, 3),
  ];

  it('retains recent outcomes without copied text, URLs, screenshots or stale element references', () => {
    expect(recentActions(history, 2)).toStrictEqual([
      { step: 2, type: 'type', success: false, pageChanged: true },
      { step: 3, type: 'scroll', direction: 'up', success: true, pageChanged: true },
    ]);
    expect(JSON.stringify(recentActions(history, 10))).not.toContain('private');
    expect(history).toHaveLength(3);
  });

  it.each([0, -1, NaN])('returns no earlier steps when the allowance is %s', limit => {
    expect(recentActions(history, limit)).toEqual([]);
  });
});
