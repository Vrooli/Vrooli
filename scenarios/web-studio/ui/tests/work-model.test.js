import { expect, test } from 'vitest';
import { primaryVersion, quickVersions, traceFor, tracePromptText } from '../src/work-model.js';

test('[REQ:WS-P1-009] a curated presentation remains reachable alongside a selected option and its parent', () => {
  const versions = Array.from({length: 27}, (_, i) => ({label: 'option-' + i, revises: ''}));
  versions[20].revises = 'option-17';
  const work = { versions, primaryLabel: 'option-12' };
  expect(primaryVersion(work)).toBe(versions[12]);
  expect(quickVersions(work, versions[20])).toEqual([versions[12], versions[20], versions[17]]);
  expect(primaryVersion({versions, primaryLabel: 'missing'})).toBe(versions[0]);
  expect(primaryVersion({versions: []})).toBeNull();
  expect(primaryVersion(null)).toBeNull();
  expect(quickVersions({versions: versions.slice(0, 3)}, versions[0])).toEqual(versions.slice(0, 3));
});

test('[REQ:WS-P0-006] recorded prompts round trip with whitespace intact even when a block is only an excerpt', () => {
  const prompt = '  Study\n\nA sheet of paper.\n';
  const input = traceFor({}, {trace: { prompt, blocks: [null, {prompt: 'Study', linked: 'bad'}] }});
  expect(input.imported).toBe(false);
  expect(input.blocks[0].linked).toEqual([]);
  expect(tracePromptText(input)).toBe(prompt);
  expect(traceFor({}, {trace: {prompt}}).blocks[0].prompt).toBe(prompt);
});

test('[REQ:WS-P0-006] legacy imports are distinguished from generation and empty traces have no selectable blocks', () => {
  const t = traceFor({}, {trace: {agent: 'web-studio import', blocks: [{prompt: 'Imported files'}]}});
  expect(t.imported).toBe(true);
  expect(tracePromptText(t)).toContain('Imported files');
  expect(traceFor({}, {trace: {skills:['polish']}})).toBeNull();
  expect(traceFor({}, {})).toBeNull();
});
