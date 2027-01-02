import { expect, test } from 'vitest';
import { versionRows, decisionSummary, primaryVersion, quickVersions, traceFor, tracePromptText } from '../src/work-model.js';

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

test('decision evidence uses the recorded source, groups arbitrary fields and preserves seed zero', () => {
  const fields = [
    {id: 'ink', group: 'Style', origin: 'Inherited', source: 'guide-v1', value: {label: 'Pine'}},
    {id: 'replay', group: 'Experiment', value: {seed: 0}},
    {id: 'glow', group: 'Style', origin: 'Seeded', value: false},
  ];
  const trace = {designDecisions: {fields}};
  const summary = decisionSummary(trace);
  expect(summary.seed).toBe(0);
  expect(summary.count).toBe(3);
  expect(summary.groups.get('Style')).toEqual([fields[0], fields[2]]);
  expect(decisionSummary({...trace, imported: true})).toBeNull();
  expect(decisionSummary({})).toBeNull();
});

test('named variants sort by creation, break ties by insertion, and branch from the recorded parent', () => {
  const versions = [
    {label:'z', createdAt:'2026-12-20T00:00:00Z',sequence:1},
    {label:'first', revises:'z', createdAt:'2026-12-20T00:01:00Z',sequence:2},
    {label:'second', revises:'z', createdAt:'2026-12-20T00:01:00Z',sequence:3},
    {label:'child', revises:'first', createdAt:'2026-12-20T00:02:00Z',sequence:4},
  ];
  expect(versionRows(versions).map(r => r.version.label)).toEqual(['child','second','first','z']);
  expect(versionRows(versions,true).map(r => [r.version.label,r.depth])).toEqual([['z',0],['second',1],['first',1],['child',2]]);
  expect(versions[0].label).toBe('z');
});

test('an orphan and cyclic metadata leave every version reachable once', () => {
  const rows = versionRows([{label:'a',revises:'b'},{label:'b',revises:'a'},{label:'solo',revises:'unknown'}], true);
  expect(rows.map(r=>r.version.label)).toEqual(['solo','a','b']);
});
