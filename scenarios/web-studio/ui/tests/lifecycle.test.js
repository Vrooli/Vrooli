import { expect, test } from 'vitest';
import { workStatus, nextAction, handoffPrompt, statusChip } from '../src/lifecycle.js';

const v = { label: 'v2', id: 'a--v2', status: 'reviewed', feedback: { recorded: true, verdict: 'Approve' } };
const w = { id: 'a', title: 'Example', versions: [v] };

test('verdict suggests an action independently of work status', () => {
  expect(workStatus(w).key).toBe('in_review');
  expect(nextAction(w, v)).toContain('Start implementation');
  expect(statusChip(w)).not.toContain('<button');
  expect(statusChip(w, true)).toContain('data-stage');
  expect(handoffPrompt(w, v)).toContain('v2 (a--v2)');
});

test('partial delivery and completion have distinct next actions', () => {
  expect(nextAction({ ...w, lifecycle: 'partially_delivered' }, v)).toContain('Finish delivery');
  expect(nextAction({ ...w, lifecycle: 'complete' }, v)).toBe('');
});
