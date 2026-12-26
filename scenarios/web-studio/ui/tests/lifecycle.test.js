import { expect, test } from 'vitest';
import { workStatus, nextAction, handoffPrompt, statusChip, statusChoices } from '../src/lifecycle.js';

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

test('the Work status dialog offers Archived alongside the stages', () => {
  const keys = statusChoices().map(s => s.key);
  expect(keys).toContain('archived');
  for (const stage of ['draft', 'in_review', 'revising', 'implementing', 'partially_delivered', 'complete']) {
    expect(keys).toContain(stage);
  }
});

test('an archived work reports Archived and its chip is not interactive', () => {
  const archived = { ...w, archived: true };
  expect(workStatus(archived).key).toBe('archived');
  expect(statusChip(archived, true)).not.toContain('<button');
});
