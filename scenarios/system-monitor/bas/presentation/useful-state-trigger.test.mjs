import assert from 'node:assert/strict';
import test from 'node:test';
import { runUsefulStateAction } from './useful-state-trigger.mjs';

test('starts useful-state timing before an asynchronous action begins', async () => {
  const events = [];
  await runUsefulStateAction(
    () => { events.push('clock-started'); },
    async () => {
      events.push('action-started');
      await Promise.resolve();
      events.push('action-finished');
    },
  );
  assert.deepEqual(events, ['clock-started', 'action-started', 'action-finished']);
});

test('records the trigger even when the action fails', async () => {
  const events = [];
  await assert.rejects(runUsefulStateAction(
    () => { events.push('clock-started'); },
    async () => { events.push('action-started'); throw new Error('navigation failed'); },
  ), /navigation failed/);
  assert.deepEqual(events, ['clock-started', 'action-started']);
});
